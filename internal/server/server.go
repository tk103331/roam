// Package server exposes a Roam environment over HTTP, Server-Sent
// Events and WebSocket.
package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	pathpkg "path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tk103331/roam/internal/access"
	"github.com/tk103331/roam/internal/config"
	"github.com/tk103331/roam/internal/environment"
	"github.com/tk103331/roam/internal/events"
	"github.com/tk103331/roam/internal/git"
	"github.com/tk103331/roam/internal/hostinfo"
	"github.com/tk103331/roam/internal/id"
	"github.com/tk103331/roam/internal/orchestrator"
	"github.com/tk103331/roam/internal/proto"
	"github.com/tk103331/roam/internal/provider"
	"github.com/tk103331/roam/internal/relay"
	"github.com/tk103331/roam/internal/store"
	"github.com/tk103331/roam/internal/terminal"
)

// Server is one running Roam environment.
type Server struct {
	Config    config.Config
	Store     *store.Store
	Service   *orchestrator.Service
	Bus       *events.Bus
	Terminals *terminal.Manager
	Log       *log.Logger

	ID        string
	Hostname  string
	System    *proto.SystemInfo
	StartedAt time.Time
	Identity  *environment.Identity
	Relay     *relay.Hub

	mu       sync.Mutex
	http     *http.Server
	addr     string
	closing  chan struct{}
	stopOnce sync.Once
	ticketMu sync.Mutex
	tickets  map[string]wsTicket

	deviceMu   sync.Mutex
	deviceSeen map[string]time.Time

	streamMu  sync.Mutex
	streamSeq uint64
	streams   map[string]map[uint64]context.CancelFunc

	lifecycle       context.Context
	relayConnMu     sync.Mutex
	relayConnCancel context.CancelFunc
	relayConnGen    uint64
	relayState      string
	relayError      string
}

// New opens the environment's database and builds its services.
func New(cfg config.Config, logger *log.Logger) (*Server, error) {
	if logger == nil {
		logger = log.New(os.Stderr, "roam: ", log.LstdFlags)
	}
	st, err := store.Open(config.DBPath(cfg.Home))
	if err != nil {
		return nil, err
	}
	bus := events.New(st)
	identity, err := st.EnvironmentIdentity(context.Background())
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	providers := provider.NewRegistry()
	hostname, system := hostinfo.Collect()
	svc := orchestrator.New(st, providers, bus, cfg.Home, logger)
	svc.AgentDisabled = cfg.NoAgent
	providers.Configure(svc.Settings(context.Background()), cfg.Home)
	svc.ApprovalToken = cfg.Token
	s := &Server{Config: cfg, Store: st, Service: svc, Bus: bus, Terminals: terminal.NewManager(),
		Log: logger, ID: id.New("env"), Hostname: hostname, System: system, StartedAt: time.Now(),
		closing: make(chan struct{}), tickets: map[string]wsTicket{},
		deviceSeen: map[string]time.Time{}, Identity: identity}
	if cfg.Relay {
		if cfg.NoAuth {
			_ = st.Close()
			return nil, errors.New("relay cannot run without authentication")
		}
		s.Relay, err = relay.New(cfg.Home, cfg.Token)
		if err != nil {
			_ = st.Close()
			return nil, err
		}
	}
	s.Terminals.OnExit = func(session *terminal.Session) {
		s.Bus.Publish(context.Background(), proto.Event{Type: proto.EventTerminalExit,
			Data: map[string]string{"sessionId": session.ID, "threadId": session.ThreadID}})
	}
	if runs, threads, err := svc.RecoverInterrupted(context.Background()); err != nil {
		_ = st.Close()
		return nil, err
	} else if runs > 0 || threads > 0 {
		logger.Printf("recovered %d interrupted runs and %d threads", runs, threads)
	}
	return s, nil
}

// Addr returns the listener's address after Start.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

// Start listens and serves in a goroutine. listen is host:port; an empty
// host or ":0" chooses an available port.
func (s *Server) Start(listen string) error {
	if listen == "" {
		listen = s.Config.Listen
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("server: listen: %w", err)
	}
	s.mu.Lock()
	s.lifecycle = context.Background()
	s.addr = ln.Addr().String()
	s.Service.ApprovalURL = localURL(s.addr)
	s.http = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 15 * time.Second}
	httpServer := s.http
	addr := s.addr
	s.mu.Unlock()
	s.Log.Printf("listening on http://%s", addr)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.Log.Printf("server: %v", err)
		}
	}()
	s.Bus.Prune(context.Background(), 5000)
	return nil
}

// Serve serves on an existing listener until ctx ends.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	s.mu.Lock()
	s.lifecycle = ctx
	s.addr = ln.Addr().String()
	s.Service.ApprovalURL = localURL(s.addr)
	s.http = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 15 * time.Second}
	httpServer := s.http
	s.mu.Unlock()
	go func() {
		<-ctx.Done()
		s.stopStreaming()
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()
	if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// stopStreaming ends the live SSE and WebSocket handlers, which would
// otherwise hold Shutdown open until its deadline.
func (s *Server) stopStreaming() {
	s.stopOnce.Do(func() {
		s.stopRelayConnector()
		close(s.closing)
		if s.Relay != nil {
			s.Relay.Close()
		}
	})
}

// Close stops the HTTP server, the live runs and the database.
func (s *Server) Close() error {
	s.stopStreaming()
	s.Terminals.Shutdown()
	s.mu.Lock()
	h := s.http
	s.mu.Unlock()
	httpCtx, httpCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if h != nil {
		_ = h.Shutdown(httpCtx)
	}
	httpCancel()
	runCtx, runCancel := context.WithTimeout(context.Background(), 5*time.Second)
	s.Service.Shutdown(runCtx)
	runCancel()
	return s.Store.Close()
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	if s.Relay != nil {
		s.Relay.Mount(mux)
	}
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	if s.Config.RelayOnly {
		// A relay host owns no workspace. It serves the relay, its accounts
		// and the site; every environment route answers 403 instead of
		// pretending that projects, threads or terminals exist here.
		mux.HandleFunc("/api/", s.handleRelayOnly)
		mux.HandleFunc("/ws", s.handleRelayOnly)
		if s.Config.WebDir != "" {
			mux.HandleFunc("/", s.handleWeb)
		}
		return withLogging(withCORS(mux), s.Log)
	}
	mux.HandleFunc("POST /api/v1/local/shutdown", s.auth(s.handleLocalShutdown))
	mux.HandleFunc("GET /api/v1/environment", s.handleEnvironment)
	mux.HandleFunc("GET /api/v1/access/relay", s.auth(s.handleRelayAccess))
	mux.HandleFunc("POST /api/v1/access/relay", s.auth(s.handleConfigureRelayAccess))
	mux.HandleFunc("POST /api/v1/access/relay/register", s.auth(s.handleRegisterRelayUser))
	mux.HandleFunc("POST /api/v1/access/relay/login", s.auth(s.handleLoginRelayUser))
	mux.HandleFunc("GET /api/v1/access/devices", s.auth(s.handleDeviceGrants))
	mux.HandleFunc("POST /api/v1/access/devices", s.auth(s.handlePairDeviceGrant))
	mux.HandleFunc("DELETE /api/v1/access/devices/{id}", s.auth(s.handleRevokeDeviceGrant))
	// The bundled client checks its token before reusing a local server.
	mux.HandleFunc("GET /api/auth/session", s.auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
	}))
	mux.HandleFunc("POST /api/auth/websocket-ticket", s.auth(s.handleWebsocketTicket))
	mux.HandleFunc("GET /api/v1/state", s.auth(s.handleState))
	mux.HandleFunc("GET /api/v1/dirs", s.auth(s.handleHostDirs))
	mux.HandleFunc("POST /api/v1/dirs", s.auth(s.handleCreateHostDir))
	mux.HandleFunc("GET /api/v1/projects", s.auth(s.handleProjects))
	mux.HandleFunc("POST /api/v1/projects", s.auth(s.handleCreateProject))
	mux.HandleFunc("GET /api/v1/projects/{id}/branches", s.auth(s.handleProjectBranches))
	mux.HandleFunc("PATCH /api/v1/projects/{id}", s.auth(s.handleUpdateProject))
	mux.HandleFunc("DELETE /api/v1/projects/{id}", s.auth(s.handleDeleteProject))
	mux.HandleFunc("GET /api/v1/threads", s.auth(s.handleThreads))
	mux.HandleFunc("POST /api/v1/threads", s.auth(s.handleCreateThread))
	mux.HandleFunc("GET /api/v1/threads/{id}", s.auth(s.handleThread))
	mux.HandleFunc("PATCH /api/v1/threads/{id}", s.auth(s.handleUpdateThread))
	mux.HandleFunc("DELETE /api/v1/threads/{id}", s.auth(s.handleDeleteThread))
	mux.HandleFunc("POST /api/v1/threads/{id}/messages", s.auth(s.handleSend))
	mux.HandleFunc("GET /api/v1/threads/{id}/receipts/{requestId}", s.auth(s.handleMessageReceipt))
	mux.HandleFunc("POST /api/v1/threads/{id}/stop", s.auth(s.handleStop))
	mux.HandleFunc("POST /api/v1/threads/{id}/retry", s.auth(s.handleRetry))
	mux.HandleFunc("POST /api/v1/threads/{id}/fork", s.auth(s.handleFork))
	mux.HandleFunc("POST /api/v1/threads/{id}/side-chat", s.auth(s.handleSideChat))
	mux.HandleFunc("POST /api/v1/threads/{id}/open-editor", s.auth(s.handleOpenEditor))
	mux.HandleFunc("POST /api/v1/threads/{id}/runs/{runID}/restore", s.auth(s.handleRestoreRun))
	mux.HandleFunc("GET /api/v1/threads/{id}/diff", s.auth(s.handleDiff))
	mux.HandleFunc("POST /api/v1/threads/{id}/git", s.auth(s.handleGitAction))
	mux.HandleFunc("GET /api/v1/threads/{id}/working-diff", s.auth(s.handleWorkingDiff))
	mux.HandleFunc("POST /api/v1/threads/{id}/git/stage", s.auth(s.handleStageFiles))
	mux.HandleFunc("POST /api/v1/threads/{id}/git/discard", s.auth(s.handleDiscardFiles))
	mux.HandleFunc("POST /api/v1/threads/{id}/git/pull", s.auth(s.handleGitPull))
	mux.HandleFunc("GET /api/v1/threads/{id}/pull-requests", s.auth(s.handlePullRequests))
	mux.HandleFunc("GET /api/v1/threads/{id}/pull-requests/{number}", s.auth(s.handlePullRequestDetail))
	mux.HandleFunc("POST /api/v1/threads/{id}/pull-requests/{number}/merge", s.auth(s.handlePullRequestMerge))
	mux.HandleFunc("POST /api/v1/threads/{id}/pull-requests/{number}/action", s.auth(s.handlePullRequestAction))
	mux.HandleFunc("POST /api/v1/threads/{id}/pull-requests/{number}/review", s.auth(s.handlePullRequestReview))
	mux.HandleFunc("POST /api/v1/threads/{id}/pull-requests/{number}/comments", s.auth(s.handlePullRequestComment))
	mux.HandleFunc("GET /api/v1/threads/{id}/commits/{commit}", s.auth(s.handleCommitDiff))
	mux.HandleFunc("GET /api/v1/threads/{id}/branches", s.auth(s.handleBranches))
	mux.HandleFunc("GET /api/v1/threads/{id}/files", s.auth(s.handleThreadFiles))
	mux.HandleFunc("POST /api/v1/threads/{id}/files", s.auth(s.handleCreateWorkspaceEntry))
	mux.HandleFunc("POST /api/v1/threads/{id}/files/rename", s.auth(s.handleRenameWorkspaceEntry))
	mux.HandleFunc("DELETE /api/v1/threads/{id}/files", s.auth(s.handleDeleteWorkspaceEntry))
	mux.HandleFunc("GET /api/v1/threads/{id}/file", s.auth(s.handleThreadFile))
	mux.HandleFunc("GET /api/v1/threads/{id}/raw", s.auth(s.handleThreadRaw))
	mux.HandleFunc("GET /api/v1/threads/{id}/pull-request", s.auth(s.handlePullRequest))
	mux.HandleFunc("GET /api/v1/threads/{id}/graph", s.auth(s.handleThreadGraph))
	mux.HandleFunc("GET /api/v1/threads/{id}/commands", s.auth(s.handleAgentCommands))
	mux.HandleFunc("POST /api/v1/threads/{id}/terminal", s.auth(s.handleEnsureTerminal))
	mux.HandleFunc("POST /api/v1/threads/{id}/terminals", s.auth(s.handleCreateTerminal))
	mux.HandleFunc("GET /api/v1/threads/{id}/terminals", s.auth(s.handleListTerminals))
	mux.HandleFunc("DELETE /api/v1/terminals/{id}", s.auth(s.handleCloseTerminal))
	mux.HandleFunc("POST /api/v1/terminals/{id}/input", s.auth(s.handleTerminalInput))
	mux.HandleFunc("GET /api/v1/terminals/{id}/ws", s.auth(s.handleTerminalWS))
	mux.HandleFunc("POST /api/v1/threads/{id}/branches", s.auth(s.handleSwitchBranch))
	mux.HandleFunc("GET /api/v1/providers", s.auth(s.handleProviders))
	mux.HandleFunc("GET /api/v1/providers/registry", s.auth(s.handleACPRegistry))
	mux.HandleFunc("POST /api/v1/providers/registry/{id}/prepare", s.auth(s.handlePrepareACPRegistry))
	mux.HandleFunc("GET /api/v1/devices", s.auth(s.handleDevices))
	mux.HandleFunc("GET /api/v1/preview/servers", s.auth(s.handlePreviewServers))
	mux.HandleFunc("GET /api/v1/usage", s.auth(s.handleUsage))
	mux.HandleFunc("GET /api/v1/search/messages", s.auth(s.handleSearchMessages))
	mux.HandleFunc("POST /api/v1/devices/{id}/boot", s.auth(s.handleDeviceBoot))
	mux.HandleFunc("POST /api/v1/devices/{id}/shutdown", s.auth(s.handleDeviceShutdown))
	mux.HandleFunc("GET /api/v1/devices/{id}/screenshot", s.auth(s.handleDeviceScreenshot))
	mux.HandleFunc("GET /api/v1/devices/{id}/screenshot/{nonce}", s.auth(s.handleDeviceScreenshot))
	mux.HandleFunc("GET /api/v1/settings", s.auth(s.handleSettings))
	mux.HandleFunc("PATCH /api/v1/settings", s.auth(s.handleUpdateSettings))
	mux.HandleFunc("GET /api/v1/fs", s.auth(s.handleListDir))
	mux.HandleFunc("POST /api/v1/threads/{id}/approvals", s.auth(s.handleRequestApproval))
	mux.HandleFunc("GET /api/v1/approvals", s.auth(s.handleApprovals))
	mux.HandleFunc("POST /api/v1/approvals/{id}", s.auth(s.handleResolveApproval))
	mux.HandleFunc("POST /api/v1/uploads", s.auth(s.handleCreateUpload))
	mux.HandleFunc("GET /api/v1/uploads/{id}", s.auth(s.handleUpload))
	mux.HandleFunc("DELETE /api/v1/uploads/{id}", s.auth(s.handleDeleteUpload))
	mux.HandleFunc("GET /api/v1/events", s.auth(s.handleSSE))
	mux.HandleFunc("GET /ws", s.auth(s.handleWS))
	if s.Config.WebDir != "" {
		mux.HandleFunc("/", s.handleWeb)
	}
	return withLogging(withCORS(mux), s.Log)
}

// auth checks the bearer token, or the token query parameter for clients
// that cannot set a header.
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Config.NoAuth {
			next(w, r)
			return
		}
		if s.relayRequestAuthorized(r) {
			next(w, r)
			return
		}
		token := requestToken(r)
		if r.URL.Path == "/ws" {
			if raw := r.URL.Query().Get("wsTicket"); raw != "" {
				deviceID, ok := s.consumeTicket(raw)
				if !ok {
					writeError(w, http.StatusUnauthorized, "unauthorized", "that socket ticket is not valid")
					return
				}
				// A ticket issued to a device that has been revoked since
				// must not open a new stream.
				if deviceID != "" {
					if _, err := s.Store.ActiveDevice(r.Context(), deviceID); err != nil {
						writeError(w, http.StatusUnauthorized, "unauthorized", "a valid token is required")
						return
					}
					r = r.WithContext(context.WithValue(r.Context(), deviceContextKey{}, deviceID))
					s.recordDeviceSeen(deviceID)
				}
				next(w, r)
				return
			}
		}
		if !constantTimeEqual(token, s.Config.Token) {
			device, ok := s.deviceByToken(r.Context(), token)
			if !ok {
				writeError(w, http.StatusUnauthorized, "unauthorized", "a valid token is required")
				return
			}
			// The handler knows which grant it serves, so revoking that
			// device can cut its live streams.
			r = r.WithContext(context.WithValue(r.Context(), deviceContextKey{}, device.ID))
			s.recordDeviceSeen(device.ID)
		}
		next(w, r)
	}
}

// requestToken is the secret a request authenticates with: the bearer
// header, or a query parameter for clients that cannot set one.
func requestToken(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		if token := strings.TrimSpace(strings.TrimPrefix(h, "Bearer ")); token != "" {
			return token
		}
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

// deviceSeenInterval is how often one grant's last visit is written.
const deviceSeenInterval = time.Minute

// deviceContextKey carries the paired device a request authenticated as.
type deviceContextKey struct{}

// deviceFromRequest is the grant a request authenticated as, or empty for
// the environment token.
func deviceFromRequest(r *http.Request) string {
	id, _ := r.Context().Value(deviceContextKey{}).(string)
	return id
}

// deviceByToken returns the active grant a device token belongs to,
// recording the visit so the device list shows when it was last used.
func (s *Server) deviceByToken(ctx context.Context, token string) (store.Device, bool) {
	if !access.IsDevice(token) {
		return store.Device{}, false
	}
	device, err := s.Store.DeviceByDigest(ctx, access.Digest(token))
	if err != nil {
		return store.Device{}, false
	}
	return device, true
}

// deviceCheckInterval is how often a live stream re-checks that its grant
// still exists, which catches a revocation made from another process such
// as the CLI.
var deviceCheckInterval = 30 * time.Second

// watchDeviceStream keeps a live stream's cancel so revoking its device
// closes it, and returns the function that forgets the stream.
func (s *Server) watchDeviceStream(deviceID string, cancel context.CancelFunc) func() {
	if deviceID == "" {
		return func() {}
	}
	s.streamMu.Lock()
	if s.streams == nil {
		s.streams = map[string]map[uint64]context.CancelFunc{}
	}
	s.streamSeq++
	key := s.streamSeq
	if s.streams[deviceID] == nil {
		s.streams[deviceID] = map[uint64]context.CancelFunc{}
	}
	s.streams[deviceID][key] = cancel
	s.streamMu.Unlock()
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(deviceCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-s.closing:
				return
			case <-ticker.C:
				ctx, cancelCheck := context.WithTimeout(context.Background(), 5*time.Second)
				_, err := s.Store.ActiveDevice(ctx, deviceID)
				cancelCheck()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	return func() {
		close(done)
		s.streamMu.Lock()
		defer s.streamMu.Unlock()
		delete(s.streams[deviceID], key)
		if len(s.streams[deviceID]) == 0 {
			delete(s.streams, deviceID)
		}
	}
}

// cutDeviceStreams closes the live streams one grant still holds.
func (s *Server) cutDeviceStreams(deviceID string) {
	s.streamMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.streams[deviceID]))
	for _, cancel := range s.streams[deviceID] {
		cancels = append(cancels, cancel)
	}
	delete(s.streams, deviceID)
	s.streamMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// recordDeviceSeen keeps a grant's last visit, writing at most once per
// deviceSeenInterval so polls and streams do not write on every request.
func (s *Server) recordDeviceSeen(id string) {
	now := time.Now()
	s.deviceMu.Lock()
	if last := s.deviceSeen[id]; !last.IsZero() && now.Sub(last) < deviceSeenInterval {
		s.deviceMu.Unlock()
		return
	}
	s.deviceSeen[id] = now
	s.deviceMu.Unlock()
	_ = s.Store.TouchDevice(context.Background(), id, now)
}

// relayRequestAuthorized accepts a request signed by this environment's
// Relay after the hub verified that the caller owns the environment.
func (s *Server) relayRequestAuthorized(r *http.Request) bool {
	environmentID, timestampRaw, signature := relay.RelayRequestHeaders(r.Header)
	if environmentID == "" || timestampRaw == "" || signature == "" {
		return false
	}
	credentials, err := loadRelayCredentials(s.Config.Home)
	if err != nil || credentials.RelayKey == "" ||
		credentials.EnvironmentID != s.Identity.ID || environmentID != s.Identity.ID {
		return false
	}
	timestamp, err := strconv.ParseInt(timestampRaw, 10, 64)
	if err != nil {
		return false
	}
	now := time.Now().UTC().Unix()
	if timestamp < now-120 || timestamp > now+120 {
		return false
	}
	return relay.VerifyRelayRequest(credentials.RelayKey, r.Method, environmentID,
		timestamp, r.URL.RequestURI(), signature)
}

func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Flush lets streaming handlers see a real http.Flusher through the
// logging wrapper.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack lets the WebSocket handler take the connection through the
// logging wrapper.
func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("roam: hijacking is not supported")
	}
	return h.Hijack()
}

// Unwrap lets http.ResponseController reach the real response writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func withLogging(next http.Handler, logger *log.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if !strings.HasPrefix(r.URL.Path, "/api/v1/events") && !strings.HasPrefix(r.URL.Path, "/ws") {
			logger.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func decodeJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "name": "roam", "version": proto.ProtocolVersion, "serverId": s.ID,
		"listen": s.Addr(), "background": s.Config.ParentPID == 0,
		"time": time.Now(), "uptime": time.Since(s.StartedAt).Round(time.Second).String(),
	})
}

// handleRelayOnly refuses an environment operation on a host that only
// relays. Relay accounts, forwarding and the site stay available.
func (s *Server) handleRelayOnly(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusForbidden, "relay-only",
		"this host only relays; connect a Roam environment on your own computer")
}

// handleLocalShutdown lets the packaged desktop client replace a reusable
// background server when its listen mode changes. The environment token is
// required, so this does not create an unauthenticated remote stop control.
func (s *Server) handleLocalShutdown(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusAccepted, map[string]bool{"stopping": true})
	go func() {
		// Let the response leave before stopping the handler's HTTP server.
		time.Sleep(100 * time.Millisecond)
		s.stopStreaming()
		s.mu.Lock()
		h := s.http
		s.mu.Unlock()
		if h != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = h.Shutdown(ctx)
			cancel()
		}
	}()
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// The sequence goes before the reads: a client that streams after it
	// sees what changed while the snapshot was built, which is a repeat at
	// worst.
	seq := s.Bus.LastSeq(ctx)
	projects, err := s.Store.Projects(ctx)
	if err != nil {
		writeError(w, 500, "store", err.Error())
		return
	}
	fillProjectGitState(ctx, projects)
	threads, err := s.Store.Threads(ctx, "", false)
	if err != nil {
		writeError(w, 500, "store", err.Error())
		return
	}
	threads = visibleThreads(threads)
	providers := s.Service.Providers.Snapshot(ctx)
	settings := s.Service.Settings(ctx)
	serverVersion := strings.TrimSpace(s.Config.Version)
	if serverVersion == "" {
		serverVersion = "0.1.0-dev"
	}
	writeJSON(w, 200, proto.State{
		Version: proto.ProtocolVersion, Seq: seq, ServerID: s.ID, Name: settings.Title, Hostname: s.Hostname, System: s.System,
		EnvironmentID: s.Identity.ID, IdentityKey: s.Identity.PublicKey(),
		ServerVersion: serverVersion,
		Capabilities:  []string{proto.CapabilityIdempotentMessages},
		Projects:      nonNil(projects), Threads: nonNil(threads),
		Providers: providers, Models: s.Service.Providers.Models(ctx), Settings: settings, ServerTime: time.Now(),
	})
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.Store.Projects(r.Context())
	if err != nil {
		writeError(w, 500, "store", err.Error())
		return
	}
	fillProjectGitState(r.Context(), projects)
	writeJSON(w, 200, map[string]any{"projects": nonNil(projects)})
}

func fillProjectGitState(ctx context.Context, projects []proto.Project) {
	for i := range projects {
		projects[i].IsGit = git.IsRepo(ctx, projects[i].Path)
	}
}

func (s *Server) handleProjectBranches(w http.ResponseWriter, r *http.Request) {
	project, err := s.Store.Project(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, statusFor(err), "project", err.Error())
		return
	}
	refs, err := git.ListRefs(r.Context(), project.Path, false)
	if errors.Is(err, git.ErrNotRepo) {
		writeError(w, 400, "branches", "project is not a Git repository")
		return
	}
	if err != nil {
		writeError(w, statusFor(err), "branches", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"branches": nonNil(refs)})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	p, err := s.Service.CreateProject(r.Context(), in.Name, in.Path)
	if err != nil {
		writeError(w, 400, "project", err.Error())
		return
	}
	writeJSON(w, 201, p)
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	p, err := s.Service.UpdateProject(r.Context(), r.PathValue("id"), in.Name, in.Path)
	if err != nil {
		writeError(w, statusFor(err), "project", err.Error())
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	if err := s.Service.DeleteProject(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, statusFor(err), "project", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleThreads(w http.ResponseWriter, r *http.Request) {
	threads, err := s.Store.Threads(r.Context(), r.URL.Query().Get("projectId"), r.URL.Query().Get("archived") == "true")
	if err != nil {
		writeError(w, 500, "store", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"threads": nonNil(visibleThreads(threads))})
}

func (s *Server) handleCreateThread(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProjectID        string               `json:"projectId"`
		Title            string               `json:"title"`
		Provider         string               `json:"provider"`
		Model            string               `json:"model"`
		Permission       proto.PermissionMode `json:"permission"`
		Branch           string               `json:"branch"`
		Worktree         bool                 `json:"worktree"`
		BaseRef          string               `json:"baseRef"`
		ExistingWorktree string               `json:"existingWorktree"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	t, err := s.Service.CreateThread(r.Context(), orchestrator.CreateThreadInput{
		ProjectID: in.ProjectID, Title: in.Title, Provider: in.Provider, Model: in.Model,
		Permission: in.Permission, Branch: in.Branch, Worktree: in.Worktree, BaseRef: in.BaseRef,
		ExistingWorktree: in.ExistingWorktree,
	})
	if err != nil {
		writeError(w, statusFor(err), "thread", err.Error())
		return
	}
	writeJSON(w, 201, t)
}

func (s *Server) handleThread(w http.ResponseWriter, r *http.Request) {
	detail, err := s.Service.Detail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, statusFor(err), "thread", err.Error())
		return
	}
	writeJSON(w, 200, detail)
}

func (s *Server) handleUpdateThread(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title      *string               `json:"title"`
		Provider   *string               `json:"provider"`
		Model      *string               `json:"model"`
		Permission *proto.PermissionMode `json:"permission"`
		Plan       *bool                 `json:"plan"`
		Archived   *bool                 `json:"archived"`
		Settled    *bool                 `json:"settled"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	t, err := s.Service.UpdateThread(r.Context(), r.PathValue("id"), orchestrator.ThreadPatch{
		Title: in.Title, Provider: in.Provider, Model: in.Model, Permission: in.Permission, Plan: in.Plan, Archived: in.Archived, Settled: in.Settled,
	})
	if err != nil {
		writeError(w, statusFor(err), "thread", err.Error())
		return
	}
	writeJSON(w, 200, t)
}

func (s *Server) handleDeleteThread(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Service.DeleteThread(r.Context(), id); err != nil {
		writeError(w, statusFor(err), "thread", err.Error())
		return
	}
	s.Terminals.CloseThread(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRetry(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RunID string `json:"runId"`
	}
	_ = decodeJSON(r, &in)
	run, err := s.Service.Retry(r.Context(), r.PathValue("id"), in.RunID)
	if err != nil {
		writeError(w, statusFor(err), "run", err.Error())
		return
	}
	writeJSON(w, 200, run)
}

func (s *Server) handleFork(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MessageID string `json:"messageId"`
		Content   string `json:"content"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	thread, err := s.Service.Fork(r.Context(), r.PathValue("id"), in.MessageID, in.Content)
	if err != nil {
		writeError(w, statusFor(err), "thread", err.Error())
		return
	}
	writeJSON(w, 200, thread)
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Content       string   `json:"content"`
		AttachmentIDs []string `json:"attachmentIds"`
		RequestID     string   `json:"requestId,omitempty"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	run, err := s.Service.SendWithRequest(r.Context(), r.PathValue("id"), in.Content, in.AttachmentIDs, in.RequestID)
	if err != nil {
		code := "run"
		if errors.Is(err, orchestrator.ErrRequestConflict) {
			code = "request_conflict"
		} else if errors.Is(err, orchestrator.ErrAcceptedRunGone) {
			code = "accepted_run_removed"
		}
		writeError(w, statusFor(err), code, err.Error())
		return
	}
	writeJSON(w, 202, run)
}

func (s *Server) handleMessageReceipt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	requestID := r.PathValue("requestId")
	if !orchestrator.ValidRequestID(requestID) {
		writeError(w, 400, "invalid", orchestrator.ErrInvalidRequestID.Error())
		return
	}
	receipt, _, err := s.Store.MessageReceipt(r.Context(), r.PathValue("id"), requestID)
	if err != nil {
		writeError(w, statusFor(err), "receipt", err.Error())
		return
	}
	writeJSON(w, 200, receipt)
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	stopped := s.Service.Stop(r.PathValue("id"))
	writeJSON(w, 200, map[string]bool{"stopped": stopped})
}

func (s *Server) handleBranches(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.Thread(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, statusFor(err), "thread", err.Error())
		return
	}
	refs, err := git.ListRefs(r.Context(), s.Service.ThreadDir(r.Context(), t), false)
	if err != nil {
		writeError(w, statusFor(err), "branches", err.Error())
		return
	}
	if refs == nil {
		refs = []proto.Branch{}
	}
	writeJSON(w, 200, map[string]any{"branches": refs})
}

func (s *Server) handleSwitchBranch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		Create bool   `json:"create"`
		Switch *bool  `json:"switch"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || strings.HasPrefix(name, "-") || strings.Contains(name, "..") {
		writeError(w, 400, "invalid", "branch name is required")
		return
	}
	t, err := s.Store.Thread(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, statusFor(err), "thread", err.Error())
		return
	}
	dir := s.Service.ThreadDir(r.Context(), t)
	if in.Create {
		switchRef := true
		if in.Switch != nil {
			switchRef = *in.Switch
		}
		if err := git.CreateRef(r.Context(), dir, name, switchRef); err != nil {
			writeError(w, statusFor(err), "branches", err.Error())
			return
		}
	} else if err := git.SwitchRef(r.Context(), dir, name); err != nil {
		writeError(w, statusFor(err), "branches", err.Error())
		return
	}
	refs, _ := git.ListRefs(r.Context(), dir, false)
	writeJSON(w, 200, map[string]any{"branch": name, "branches": refs})
}

func (s *Server) handleGitAction(w http.ResponseWriter, r *http.Request) {
	var in proto.GitActionInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	switch in.Action {
	case proto.GitCommit, proto.GitPush, proto.GitCreatePR, proto.GitCommitPush, proto.GitCommitPR:
	default:
		writeError(w, 400, "invalid", "unknown git action")
		return
	}
	res, err := s.Service.GitAction(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeError(w, statusFor(err), "git", err.Error())
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request) {
	diff, err := s.Service.Diff(r.Context(), r.PathValue("id"), r.URL.Query().Get("runId"))
	if err != nil {
		writeError(w, statusFor(err), "diff", err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"diff": diff})
}

// handleWebsocketTicket mints the one-time ticket a socket URL carries.
func (s *Server) handleWebsocketTicket(w http.ResponseWriter, r *http.Request) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		writeError(w, 500, "ticket", err.Error())
		return
	}
	ticket := base64.RawURLEncoding.EncodeToString(raw)
	expires := time.Now().Add(time.Hour)
	s.ticketMu.Lock()
	s.tickets[ticket] = wsTicket{expires: expires, deviceID: deviceFromRequest(r)}
	s.ticketMu.Unlock()
	writeJSON(w, 200, map[string]any{"ticket": ticket, "expiresAt": expires.UTC().Format("2006-01-02T15:04:05.000Z")})
}

// wsTicket is a one-time socket credential. A ticket minted by a paired
// device carries its grant, so revoking the device also disables its
// pending tickets.
type wsTicket struct {
	expires  time.Time
	deviceID string
}

// consumeTicket redeems a ticket, returning the grant it was minted by.
func (s *Server) consumeTicket(ticket string) (string, bool) {
	s.ticketMu.Lock()
	held, ok := s.tickets[ticket]
	delete(s.tickets, ticket)
	s.ticketMu.Unlock()
	if !ok || time.Now().After(held.expires) {
		return "", false
	}
	return held.deviceID, true
}

// localURL is where a program on this machine reaches listen, with a
// wildcard host turned into loopback.
func localURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// handleRequestApproval publishes a provider's tool call and waits for a
// person, which the provider's helper calls.
func (s *Server) handleRequestApproval(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RunID string         `json:"runId"`
		Tool  string         `json:"tool"`
		Input map[string]any `json:"input"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	if strings.TrimSpace(in.Tool) == "" {
		writeError(w, 400, "invalid", "tool is required")
		return
	}
	decision := s.Service.RequestApproval(r.Context(), proto.ApprovalRequest{
		ThreadID: r.PathValue("id"), RunID: in.RunID, Tool: in.Tool, Input: in.Input,
	})
	writeJSON(w, 200, decision)
}

// handleApprovals lists the requests still waiting.
func (s *Server) handleApprovals(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"approvals": nonNil(s.Service.PendingApprovals(r.URL.Query().Get("threadId")))})
}

// handleResolveApproval answers a waiting request.
func (s *Server) handleResolveApproval(w http.ResponseWriter, r *http.Request) {
	var decision proto.ApprovalDecision
	if err := decodeJSON(r, &decision); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	if err := s.Service.ResolveApproval(r.Context(), r.PathValue("id"), decision); err != nil {
		writeError(w, statusFor(err), "approval", err.Error())
		return
	}
	writeJSON(w, 200, decision)
}

// handleWeb serves the project landing page and built web client. Directory
// requests resolve to index.html and never produce a listing.
func (s *Server) handleWeb(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rel := strings.TrimPrefix(pathpkg.Clean("/"+r.URL.Path), "/")
	if rel == "" || rel == "." {
		rel = "index.html"
	}
	full := filepath.Join(s.Config.WebDir, filepath.FromSlash(rel))
	st, err := os.Stat(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if st.IsDir() {
		if !strings.HasSuffix(r.URL.Path, "/") {
			target := r.URL.Path + "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusPermanentRedirect)
			return
		}
		rel = pathpkg.Join(rel, "index.html")
		full = filepath.Join(s.Config.WebDir, filepath.FromSlash(rel))
		st, err = os.Stat(full)
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Vary", "Accept-Encoding")
	if acceptsGzip(r.Header.Get("Accept-Encoding")) && compressibleWebFile(rel) {
		gzipFull := full + ".gz"
		if gzipStat, gzipErr := os.Stat(gzipFull); gzipErr == nil && !gzipStat.IsDir() {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Type", webContentType(rel))
			full = gzipFull
		}
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, full)
}

// acceptsGzip reports whether an Accept-Encoding value allows gzip. A gzip
// entry with q=0 explicitly disables it.
func acceptsGzip(header string) bool {
	for _, entry := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(entry), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		for _, param := range strings.Split(params, ";") {
			key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") {
				continue
			}
			quality, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			return err != nil || quality > 0
		}
		return true
	}
	return false
}

// compressibleWebFile limits precompressed responses to static text formats.
func compressibleWebFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".css", ".html", ".js", ".json", ".map", ".mjs", ".svg", ".txt", ".wasm":
		return true
	default:
		return false
	}
}

// webContentType keeps the original file's type when serving its .gz bytes.
func webContentType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".wasm":
		return "application/wasm"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	}
	if contentType := mime.TypeByExtension(ext); contentType != "" {
		return contentType
	}
	return "application/octet-stream"
}

// maxUploadSize is a prompt attachment's limit.
const maxUploadSize = 25 << 20

// handleCreateUpload stores one request body as an attachment.
func (s *Server) handleCreateUpload(w http.ResponseWriter, r *http.Request) {
	mimeType := r.Header.Get("Content-Type")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	body := http.MaxBytesReader(w, r.Body, maxUploadSize)
	attachment, err := s.Service.SaveUpload(r.Context(), r.URL.Query().Get("name"), mimeType, body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too-large", "attachments are limited to 25 MB")
			return
		}
		writeError(w, 500, "upload", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, attachment)
}

// handleUpload serves an attachment's bytes.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	attachment, err := s.Store.Upload(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, statusFor(err), "upload", err.Error())
		return
	}
	f, err := os.Open(s.Service.UploadPath(attachment.ID))
	if err != nil {
		writeError(w, 404, "upload", "the attachment is gone")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", attachment.MimeType)
	if disposition := mime.FormatMediaType("attachment", map[string]string{"filename": attachment.Name}); disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	http.ServeContent(w, r, attachment.Name, time.Time{}, f)
}

// handleDeleteUpload removes an attachment that was never sent.
func (s *Server) handleDeleteUpload(w http.ResponseWriter, r *http.Request) {
	if err := s.Service.DeleteUpload(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, statusFor(err), "upload", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	s.Service.Providers.Invalidate()
	writeJSON(w, 200, map[string]any{"providers": s.Service.Providers.Snapshot(r.Context()), "models": s.Service.Providers.Models(r.Context())})
}

func (s *Server) handleACPRegistry(w http.ResponseWriter, r *http.Request) {
	agents, err := provider.ACPRegistrySearch(r.Context(), s.Config.Home, r.URL.Query().Get("q"),
		r.URL.Query().Get("refresh") == "1")
	if err != nil {
		writeError(w, http.StatusBadGateway, "acp-registry", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": nonNil(agents)})
}

func (s *Server) handlePrepareACPRegistry(w http.ResponseWriter, r *http.Request) {
	path, err := provider.PrepareACPRegistryAgent(r.Context(), s.Config.Home, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "acp-registry", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.Service.Settings(r.Context()))
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	settings := s.Service.Settings(r.Context())
	if err := decodeJSON(r, &settings); err != nil {
		writeError(w, 400, "invalid", err.Error())
		return
	}
	if err := s.Service.SaveSettings(r.Context(), settings); err != nil {
		writeError(w, 500, "settings", err.Error())
		return
	}
	writeJSON(w, 200, settings)
}

func (s *Server) handleListDir(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		path, _ = os.UserHomeDir()
	}
	path = store.NormalizePath(path)
	entries, err := os.ReadDir(path)
	if err != nil {
		writeError(w, 400, "fs", err.Error())
		return
	}
	type entry struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	var dirs []entry
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, entry{Name: e.Name(), Path: filepath.Join(path, e.Name())})
		}
	}
	writeJSON(w, 200, map[string]any{"path": path, "parent": filepath.Dir(path), "dirs": nonNil(dirs)})
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return 404
	case errors.Is(err, orchestrator.ErrAgentDisabled):
		return http.StatusForbidden
	case errors.Is(err, orchestrator.ErrBusy), errors.Is(err, orchestrator.ErrRequestConflict), errors.Is(err, orchestrator.ErrAcceptedRunGone):
		return 409
	case errors.Is(err, orchestrator.ErrEmpty), errors.Is(err, orchestrator.ErrBadPath), errors.Is(err, orchestrator.ErrBadAttachment), errors.Is(err, orchestrator.ErrInvalidRequestID):
		return 400
	case errors.Is(err, git.ErrInvalidCommit):
		return 400
	case errors.Is(err, git.ErrUnknownCommit):
		return http.StatusNotFound
	case errors.Is(err, orchestrator.ErrArchived), errors.Is(err, orchestrator.ErrNoProvider):
		return 422
	default:
		return 500
	}
}
