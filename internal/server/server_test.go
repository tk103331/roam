package server

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/tk103331/roam/internal/config"
	"github.com/tk103331/roam/internal/git"
	"github.com/tk103331/roam/internal/hostinfo"
	"github.com/tk103331/roam/internal/proto"
	"github.com/tk103331/roam/internal/provider"
)

type testEnv struct {
	server *Server
	http   *httptest.Server
	token  string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	cfg, err := config.Load(t.TempDir(), "127.0.0.1:0", false)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	srv, err := New(cfg, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
	})
	return &testEnv{server: srv, http: ts, token: cfg.Token}
}

func (e *testEnv) request(t *testing.T, method, path string, body any, token string, out any) int {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = strings.NewReader(string(raw))
	}
	req, err := http.NewRequest(method, e.http.URL+path, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode < 400 {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
	}
	return resp.StatusCode
}

func (e *testEnv) project(t *testing.T) proto.Project {
	t.Helper()
	var p proto.Project
	if code := e.request(t, http.MethodPost, "/api/v1/projects", map[string]string{"name": "demo", "path": t.TempDir()}, e.token, &p); code != http.StatusCreated {
		t.Fatalf("create project: %d", code)
	}
	return p
}

func (e *testEnv) thread(t *testing.T, projectID string) proto.Thread {
	t.Helper()
	var th proto.Thread
	body := map[string]any{"projectId": projectID, "title": "Test thread", "provider": "claude", "model": "test-model", "permission": "full-access"}
	if code := e.request(t, http.MethodPost, "/api/v1/threads", body, e.token, &th); code != http.StatusCreated {
		t.Fatalf("create thread: %d", code)
	}
	return th
}

func (e *testEnv) threadWithProvider(t *testing.T, projectID, providerID, model string) proto.Thread {
	t.Helper()
	var th proto.Thread
	body := map[string]any{"projectId": projectID, "title": "Side parent", "provider": providerID,
		"model": model, "permission": "full-access"}
	if code := e.request(t, http.MethodPost, "/api/v1/threads", body, e.token, &th); code != http.StatusCreated {
		t.Fatalf("create thread: %d", code)
	}
	return th
}

func TestHealthAndAuth(t *testing.T) {
	e := newTestEnv(t)
	var health struct {
		OK         bool `json:"ok"`
		Background bool `json:"background"`
		Listen     string
	}
	if code := e.request(t, http.MethodGet, "/api/v1/health", nil, "", &health); code != http.StatusOK {
		t.Fatalf("health = %d", code)
	}
	if !health.OK || !health.Background {
		t.Fatalf("health = %+v, want an OK background-capable server", health)
	}
	if code := e.request(t, http.MethodGet, "/api/auth/session", nil, "wrong", nil); code != http.StatusUnauthorized {
		t.Fatalf("invalid local server token = %d", code)
	}
	var session struct{ Authenticated bool }
	if code := e.request(t, http.MethodGet, "/api/auth/session", nil, e.token, &session); code != http.StatusOK || !session.Authenticated {
		t.Fatalf("local server token check = %d, %+v", code, session)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/projects", nil, "", nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthorized projects = %d", code)
	}
	if code := e.request(t, http.MethodPost, "/api/v1/local/shutdown", nil, "", nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthorized shutdown = %d", code)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/projects?token="+e.token, nil, "", nil); code != http.StatusOK {
		t.Fatalf("query token projects = %d", code)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/projects", nil, e.token, nil); code != http.StatusOK {
		t.Fatalf("authorized projects = %d", code)
	}
}

// TestStateCarriesLastSeq pins the snapshot's sequence: a client that
// streams after it sees only what changed since, not the whole history.
func TestStateCarriesLastSeq(t *testing.T) {
	e := newTestEnv(t)
	e.project(t)

	var st proto.State
	if code := e.request(t, http.MethodGet, "/api/v1/state", nil, e.token, &st); code != http.StatusOK {
		t.Fatalf("state = %d", code)
	}
	if want := e.server.Bus.LastSeq(context.Background()); st.Seq != want {
		t.Fatalf("state seq = %d, want %d", st.Seq, want)
	}
	if st.Seq == 0 {
		t.Fatal("state seq is 0 after a project's event")
	}
	if st.ServerVersion == "" {
		t.Fatal("state did not report the server version")
	}
}

func TestStateReportsExecutionHostname(t *testing.T) {
	e := newTestEnv(t)
	hostname, _ := hostinfo.Collect()
	if code := e.request(t, http.MethodGet, "/api/v1/state", nil, "", nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous state = %d", code)
	}
	var st proto.State
	if code := e.request(t, http.MethodGet, "/api/v1/state", nil, e.token, &st); code != http.StatusOK {
		t.Fatalf("state = %d", code)
	}
	if st.Hostname != strings.TrimSpace(hostname) {
		t.Fatalf("hostname = %q, want %q", st.Hostname, hostname)
	}
	if st.System == nil || st.System.OS == "" || st.System.Arch == "" || st.System.LogicalCPUs == 0 {
		t.Fatalf("missing execution system information: %+v", st.System)
	}
	if st.Name != proto.DefaultSettings().Title || st.Settings.Title != st.Name {
		t.Fatalf("hostname changed the configured title: name=%q title=%q", st.Name, st.Settings.Title)
	}
}

func TestProjectThreadAndDetail(t *testing.T) {
	e := newTestEnv(t)
	p := e.project(t)
	th := e.thread(t, p.ID)

	var detail proto.ThreadDetail
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+th.ID, nil, e.token, &detail); code != http.StatusOK {
		t.Fatalf("detail = %d", code)
	}
	if detail.Thread.ID != th.ID || detail.Messages == nil || detail.Runs == nil {
		t.Fatalf("detail = %#v", detail)
	}
	var updated proto.Thread
	if code := e.request(t, http.MethodPatch, "/api/v1/threads/"+th.ID, map[string]string{"title": "Renamed"}, e.token, &updated); code != http.StatusOK {
		t.Fatalf("patch = %d", code)
	}
	if updated.Title != "Renamed" {
		t.Fatalf("title = %q", updated.Title)
	}
	if code := e.request(t, http.MethodDelete, "/api/v1/threads/"+th.ID, nil, e.token, nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+th.ID, nil, e.token, nil); code != http.StatusNotFound {
		t.Fatalf("missing thread = %d", code)
	}
}

func TestThreadSettlementAPI(t *testing.T) {
	e := newTestEnv(t)
	project := e.project(t)
	thread := e.thread(t, project.ID)
	for _, settled := range []bool{true, false} {
		var updated proto.Thread
		if code := e.request(t, http.MethodPatch, "/api/v1/threads/"+thread.ID,
			map[string]bool{"settled": settled}, "", nil); code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated settlement = %d", code)
		}
		if code := e.request(t, http.MethodPatch, "/api/v1/threads/"+thread.ID,
			map[string]bool{"settled": settled}, e.token, &updated); code != http.StatusOK || updated.Settled != settled {
			t.Fatalf("settlement patch = %d, %+v", code, updated)
		}
		var detail proto.ThreadDetail
		if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID, nil, e.token, &detail); code != http.StatusOK ||
			detail.Thread.Settled != settled || detail.Thread.Status != proto.ThreadIdle || detail.Thread.Archived {
			t.Fatalf("settlement was not durable or changed activity/archive: %+v", detail.Thread)
		}
	}
}

func TestSSEStreamsAndReplays(t *testing.T) {
	e := newTestEnv(t)
	p := e.project(t)
	e.thread(t, p.ID) // events exist before the stream opens

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, e.http.URL+"/api/v1/events?after=0", nil)
	req.Header.Set("Authorization", "Bearer "+e.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sse: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sse status = %d", resp.StatusCode)
	}
	reader := bufio.NewReader(resp.Body)
	var sawCreated bool
	for !sawCreated {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("sse read: %v", err)
		}
		if strings.TrimSpace(line) == "event: "+proto.EventThreadCreated {
			sawCreated = true
		}
	}
}

func TestWebSocketHelloAndEvent(t *testing.T) {
	e := newTestEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, e.http.URL+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + e.token}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.CloseNow()

	var hello proto.WSFrame
	if err := wsjson.Read(ctx, c, &hello); err != nil {
		t.Fatalf("hello: %v", err)
	}
	if hello.Type != proto.WSHello || hello.ServerID != e.server.ID {
		t.Fatalf("hello = %#v", hello)
	}

	p := e.project(t)
	e.thread(t, p.ID)
	for {
		var frame proto.WSFrame
		if err := wsjson.Read(ctx, c, &frame); err != nil {
			t.Fatalf("event: %v", err)
		}
		if frame.Type == proto.WSEvent && frame.Event != nil && frame.Event.Type == proto.EventThreadCreated {
			if frame.Event.ThreadID == "" {
				t.Fatal("thread.created without a thread id")
			}
			return
		}
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	e := newTestEnv(t)
	var settings proto.Settings
	if code := e.request(t, http.MethodGet, "/api/v1/settings", nil, e.token, &settings); code != http.StatusOK {
		t.Fatalf("get settings = %d", code)
	}
	settings.Title = "Test Environment"
	if code := e.request(t, http.MethodPatch, "/api/v1/settings", settings, e.token, nil); code != http.StatusOK {
		t.Fatalf("patch settings = %d", code)
	}
	if got := e.server.Service.Settings(context.Background()); got.Title != "Test Environment" {
		t.Fatalf("title = %q", got.Title)
	}
}

func TestListDir(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Path string `json:"path"`
		Dirs []struct {
			Name string `json:"name"`
		} `json:"dirs"`
	}
	if code := e.request(t, http.MethodGet, "/api/v1/fs?path="+dir, nil, e.token, &out); code != http.StatusOK {
		t.Fatalf("fs = %d", code)
	}
	if len(out.Dirs) != 1 || out.Dirs[0].Name != "alpha" {
		t.Fatalf("dirs = %#v", out.Dirs)
	}
}

// TestCloseEndsStreams checks that closing the environment ends an open
// SSE stream instead of waiting out the HTTP shutdown deadline.
func TestCloseEndsStreams(t *testing.T) {
	e := newTestEnv(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, e.http.URL+"/api/v1/events?after=0", nil)
	req.Header.Set("Authorization", "Bearer "+e.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sse: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sse status = %d", resp.StatusCode)
	}

	drained := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, resp.Body)
		drained <- err
	}()

	start := time.Now()
	if err := e.server.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case <-drained:
	case <-time.After(3 * time.Second):
		t.Fatalf("the stream stayed open %v after Close", time.Since(start))
	}
}

// TestUploadRoundTrip stores a file, reads it back and deletes it.
func TestUploadRoundTrip(t *testing.T) {
	e := newTestEnv(t)
	const body = "hello attachment"

	req, _ := http.NewRequest(http.MethodPost, e.http.URL+"/api/v1/uploads?name=note.txt", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+e.token)
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d", resp.StatusCode)
	}
	var attachment proto.Attachment
	if err := json.NewDecoder(resp.Body).Decode(&attachment); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if attachment.ID == "" || attachment.Name != "note.txt" || attachment.MimeType != "text/plain" || attachment.Size != int64(len(body)) {
		t.Fatalf("attachment = %#v", attachment)
	}

	req, _ = http.NewRequest(http.MethodGet, e.http.URL+"/api/v1/uploads/"+attachment.ID, nil)
	req.Header.Set("Authorization", "Bearer "+e.token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("download status = %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(raw) != body {
		t.Fatalf("download = %q", raw)
	}
	if disposition := resp.Header.Get("Content-Disposition"); !strings.Contains(disposition, "note.txt") {
		t.Fatalf("content disposition = %q", disposition)
	}

	if code := e.request(t, http.MethodGet, "/api/v1/uploads/"+attachment.ID, nil, "", nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthorized download = %d", code)
	}
	if code := e.request(t, http.MethodDelete, "/api/v1/uploads/"+attachment.ID, nil, e.token, nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/uploads/"+attachment.ID, nil, e.token, nil); code != http.StatusNotFound {
		t.Fatalf("missing upload = %d", code)
	}
}

// TestWebClientServed serves the landing page and web client without auth,
// resolves directory indexes, and never lists a directory or serves outside it.
func TestWebClientServed(t *testing.T) {
	cfg, err := config.Load(t.TempDir(), "127.0.0.1:0", false)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	webDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(webDir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(webDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>roam home</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "app", "index.html"), []byte("<html>roam web</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "app", "app.js"), []byte("console.log('roam')"), 0o644); err != nil {
		t.Fatal(err)
	}
	wasm := bytes.Repeat([]byte("wasm payload "), 256)
	if err := os.WriteFile(filepath.Join(webDir, "app", "app.wasm"), wasm, 0o644); err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write(wasm); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "app", "app.wasm.gz"), compressed.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.WebDir = webDir
	srv, err := New(cfg, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer func() {
		ts.CloseClientConnections()
		ts.Close()
		srv.Close()
	}()

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("get /: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "roam home") {
		t.Fatalf("get / = %d %q", resp.StatusCode, raw)
	}
	resp, err = http.Get(ts.URL + "/app/")
	if err != nil {
		t.Fatalf("get /app/: %v", err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "roam web") {
		t.Fatalf("get /app/ = %d %q", resp.StatusCode, raw)
	}
	resp, err = http.Get(ts.URL + "/app")
	if err != nil {
		t.Fatalf("get /app: %v", err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "roam web") {
		t.Fatalf("get /app after redirect = %d %q", resp.StatusCode, raw)
	}
	if code := status(t, http.MethodGet, ts.URL+"/app/app.js"); code != http.StatusOK {
		t.Fatalf("web asset = %d", code)
	}
	gzipRequest, _ := http.NewRequest(http.MethodGet, ts.URL+"/app/app.wasm", nil)
	gzipRequest.Header.Set("Accept-Encoding", "gzip")
	gzipResponse, err := http.DefaultClient.Do(gzipRequest)
	if err != nil {
		t.Fatalf("get compressed wasm: %v", err)
	}
	compressedBody, _ := io.ReadAll(gzipResponse.Body)
	gzipResponse.Body.Close()
	if gzipResponse.Header.Get("Content-Encoding") != "gzip" || gzipResponse.Header.Get("Vary") != "Accept-Encoding" {
		t.Fatalf("compressed wasm headers = %v", gzipResponse.Header)
	}
	if contentType := gzipResponse.Header.Get("Content-Type"); contentType != "application/wasm" {
		t.Fatalf("compressed wasm content type = %q", contentType)
	}
	zr, err := gzip.NewReader(bytes.NewReader(compressedBody))
	if err != nil {
		t.Fatalf("read compressed wasm: %v", err)
	}
	uncompressed, _ := io.ReadAll(zr)
	zr.Close()
	if !bytes.Equal(uncompressed, wasm) {
		t.Fatal("compressed wasm body did not round trip")
	}
	identityRequest, _ := http.NewRequest(http.MethodGet, ts.URL+"/app/app.wasm", nil)
	identityRequest.Header.Set("Accept-Encoding", "gzip;q=0")
	identityResponse, err := http.DefaultClient.Do(identityRequest)
	if err != nil {
		t.Fatalf("get identity wasm: %v", err)
	}
	identityResponse.Body.Close()
	if encoding := identityResponse.Header.Get("Content-Encoding"); encoding != "" {
		t.Fatalf("gzip;q=0 was compressed as %q", encoding)
	}
	if code := status(t, http.MethodGet, ts.URL+"/missing.js"); code != http.StatusNotFound {
		t.Fatalf("missing = %d", code)
	}
	if code := status(t, http.MethodGet, ts.URL+"/assets/"); code != http.StatusNotFound {
		t.Fatalf("directory without index = %d", code)
	}
	if code := status(t, http.MethodGet, ts.URL+"/../token"); code != http.StatusNotFound {
		t.Fatalf("traversal = %d", code)
	}
	if code := status(t, http.MethodPost, ts.URL+"/"); code != http.StatusMethodNotAllowed {
		t.Fatalf("post / = %d", code)
	}
}

func status(t *testing.T, method, url string) int {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// TestApprovalEndpoints lets a helper wait for an approval and answers it
// from the REST API.
func TestApprovalEndpoints(t *testing.T) {
	e := newTestEnv(t)
	p := e.project(t)
	th := e.thread(t, p.ID)

	type answered struct {
		decision proto.ApprovalDecision
		status   int
	}
	done := make(chan answered, 1)
	go func() {
		var decision proto.ApprovalDecision
		code := e.request(t, http.MethodPost, "/api/v1/threads/"+th.ID+"/approvals",
			map[string]any{"runId": "run_x", "tool": "Bash", "input": map[string]any{"command": "ls"}}, e.token, &decision)
		done <- answered{decision: decision, status: code}
	}()

	var approval proto.ApprovalRequest
	deadline := time.Now().Add(5 * time.Second)
	for {
		var list struct {
			Approvals []proto.ApprovalRequest `json:"approvals"`
		}
		if code := e.request(t, http.MethodGet, "/api/v1/approvals?threadId="+th.ID, nil, e.token, &list); code != http.StatusOK {
			t.Fatalf("list = %d", code)
		}
		if len(list.Approvals) == 1 {
			approval = list.Approvals[0]
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the approval never became pending")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if approval.Tool != "Bash" || approval.RunID != "run_x" {
		t.Fatalf("approval = %#v", approval)
	}
	if code := e.request(t, http.MethodPost, "/api/v1/approvals/"+approval.ID, proto.ApprovalDecision{Allow: true}, e.token, nil); code != http.StatusOK {
		t.Fatalf("resolve = %d", code)
	}
	select {
	case got := <-done:
		if got.status != http.StatusOK || !got.decision.Allow {
			t.Fatalf("helper answer = %#v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the helper never got an answer")
	}
	if code := e.request(t, http.MethodPost, "/api/v1/approvals/"+approval.ID, proto.ApprovalDecision{Allow: true}, e.token, nil); code != http.StatusNotFound {
		t.Fatalf("second resolve = %d", code)
	}
}

func testGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "main")
	run("config", "user.email", "roam@example.com")
	run("config", "user.name", "Roam")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "initial")
	return dir
}

func TestGitActionEndpoint(t *testing.T) {
	e := newTestEnv(t)
	repo := testGitRepo(t)
	var project proto.Project
	if code := e.request(t, http.MethodPost, "/api/v1/projects",
		map[string]string{"name": "repo", "path": repo}, e.token, &project); code != http.StatusCreated {
		t.Fatalf("project = %d", code)
	}
	thread := e.thread(t, project.ID)
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("endpoint\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var result proto.GitActionResult
	path := "/api/v1/threads/" + thread.ID + "/git"
	if code := e.request(t, http.MethodPost, path, map[string]string{
		"action": "commit", "message": "From the endpoint",
	}, e.token, &result); code != http.StatusOK {
		t.Fatalf("git action = %d", code)
	}
	if result.CommitSHA == "" || result.CommitSubject != "From the endpoint" || result.Status.Dirty {
		t.Fatalf("result = %#v", result)
	}
	if code := e.request(t, http.MethodPost, path, map[string]string{"action": "nope"}, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("bad action = %d", code)
	}
	if code := e.request(t, http.MethodPost, path, map[string]string{"action": "commit"}, "", nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthorized action = %d", code)
	}
}

// fakeServerGH puts a gh that reports and creates pull request 7 on PATH.
func fakeServerGH(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "pr-open")
	script := `#!/bin/sh
case "$1 $2" in
"pr view")
  if [ -f "$PR_STATE" ]; then
    echo '{"url":"https://github.com/acme/repo/pull/7","number":7,"title":"Add feature","baseRefName":"main","headRefName":"feature","state":"OPEN","isDraft":false,"body":"Body","author":{"login":"tk"},"reviewDecision":"APPROVED","mergeable":"MERGEABLE","additions":3,"deletions":1,"changedFiles":2,"statusCheckRollup":[{"__typename":"CheckRun","name":"test","conclusion":"SUCCESS","detailsUrl":"https://ci/1"}],"reviews":[{"author":{"login":"reviewer"},"state":"APPROVED","body":"LGTM","url":"https://github.com/acme/repo/pull/7#pullrequestreview-1"}],"comments":[{"author":{"login":"tk"},"body":"Please add tests","url":"https://github.com/acme/repo/pull/7#issuecomment-1","createdAt":"2026-11-10T10:00:00Z"}]}'
  else
    echo "no pull requests found" >&2
    exit 1
  fi
  ;;
"pr create")
  touch "$PR_STATE"
  echo "https://github.com/acme/repo/pull/7"
  ;;
"pr list")
  echo '[{"number":7,"title":"Add feature","url":"https://github.com/acme/repo/pull/7","state":"OPEN","isDraft":false,"baseRefName":"main","headRefName":"feature"}]'
  ;;
"pr merge"|"pr ready"|"pr close"|"pr reopen"|"pr review"|"pr comment")
  echo "ok"
  ;;
*)
  echo "unexpected gh $*" >&2
  exit 2
  ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PR_STATE", state)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return state
}

func TestBranchEndpoints(t *testing.T) {
	e := newTestEnv(t)
	repo := testGitRepo(t)
	cmd := exec.Command("git", "branch", "feature")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("branch: %v\n%s", err, out)
	}
	var project proto.Project
	if code := e.request(t, http.MethodPost, "/api/v1/projects",
		map[string]string{"name": "repo", "path": repo}, e.token, &project); code != http.StatusCreated {
		t.Fatalf("project = %d", code)
	}
	thread := e.thread(t, project.ID)
	path := "/api/v1/threads/" + thread.ID + "/branches"
	var list struct {
		Branches []proto.Branch `json:"branches"`
	}
	if code := e.request(t, http.MethodGet, path, nil, e.token, &list); code != http.StatusOK {
		t.Fatalf("branches = %d", code)
	}
	if len(list.Branches) != 2 || !list.Branches[0].Current {
		t.Fatalf("branches = %#v", list.Branches)
	}
	if code := e.request(t, http.MethodPost, path, map[string]string{"name": "feature"}, e.token, &list); code != http.StatusOK {
		t.Fatalf("switch = %d", code)
	}
	if len(list.Branches) == 0 || list.Branches[0].Name != "feature" || !list.Branches[0].Current {
		t.Fatalf("switched branches = %#v", list.Branches)
	}
	if code := e.request(t, http.MethodPost, path, map[string]string{"name": "--force"}, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("bad branch = %d", code)
	}
	if code := e.request(t, http.MethodPost, path, map[string]any{"name": "toolbar", "create": true, "switch": true}, e.token, &list); code != http.StatusOK {
		t.Fatalf("create branch = %d", code)
	}
	if len(list.Branches) == 0 || list.Branches[0].Name != "toolbar" || !list.Branches[0].Current {
		t.Fatalf("created branches = %#v", list.Branches)
	}
}

// TestWorkspaceFilesAndPullRequest browses a checkout and reads its pull
// request through the right panel's endpoints.
func TestWorkspaceFilesAndPullRequest(t *testing.T) {
	e := newTestEnv(t)
	repo := testGitRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "src", "app.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "blob.bin"), []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "pic.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var project proto.Project
	if code := e.request(t, http.MethodPost, "/api/v1/projects",
		map[string]string{"name": "repo", "path": repo}, e.token, &project); code != http.StatusCreated {
		t.Fatalf("project = %d", code)
	}
	thread := e.thread(t, project.ID)
	filesPath := "/api/v1/threads/" + thread.ID + "/files"

	var listing struct {
		Path    string                 `json:"path"`
		Entries []proto.WorkspaceEntry `json:"entries"`
	}
	if code := e.request(t, http.MethodGet, filesPath, nil, e.token, &listing); code != http.StatusOK {
		t.Fatalf("files = %d", code)
	}
	if len(listing.Entries) < 2 || listing.Entries[0].Name != "src" || !listing.Entries[0].Directory {
		t.Fatalf("entries = %#v", listing.Entries)
	}
	for _, entry := range listing.Entries {
		if entry.Name == ".git" {
			t.Fatalf(".git is listed: %#v", listing.Entries)
		}
	}
	if code := e.request(t, http.MethodGet, filesPath+"?path=src", nil, e.token, &listing); code != http.StatusOK {
		t.Fatalf("src files = %d", code)
	}
	if len(listing.Entries) != 1 || listing.Entries[0].Path != "src/app.go" {
		t.Fatalf("src entries = %#v", listing.Entries)
	}
	if err := os.MkdirAll(filepath.Join(repo, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "node_modules", "pkg", "index.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.request(t, http.MethodGet, filesPath+"?recursive=1", nil, e.token, &listing); code != http.StatusOK {
		t.Fatalf("recursive files = %d", code)
	}
	foundSource := false
	for _, entry := range listing.Entries {
		if entry.Path == "src/app.go" {
			foundSource = true
		}
		if strings.Contains(entry.Path, "node_modules") {
			t.Fatalf("recursive files include node_modules: %#v", entry)
		}
	}
	if !foundSource {
		t.Fatalf("recursive files = %#v", listing.Entries)
	}

	var file proto.WorkspaceFile
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/file?path=src/app.go", nil, e.token, &file); code != http.StatusOK {
		t.Fatalf("file = %d", code)
	}
	if file.Binary || file.Content != "package main\n" || !strings.Contains(file.Mime, "text/plain") {
		t.Fatalf("file = %#v", file)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/file?path=blob.bin", nil, e.token, &file); code != http.StatusOK || !file.Binary {
		t.Fatalf("binary file = %d, %#v", code, file)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/file?path=../../etc/passwd", nil, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("traversal = %d", code)
	}
	rawResp, err := http.Get(e.http.URL + "/api/v1/threads/" + thread.ID + "/raw?path=pic.png&token=" + e.token)
	if err != nil {
		t.Fatalf("raw: %v", err)
	}
	defer rawResp.Body.Close()
	if rawResp.StatusCode != http.StatusOK || rawResp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("raw = %d, %q", rawResp.StatusCode, rawResp.Header.Get("Content-Type"))
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/raw?path=../../etc/passwd", nil, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("raw traversal = %d", code)
	}

	prPath := "/api/v1/threads/" + thread.ID + "/pull-request"
	var prResult struct {
		PullRequest *proto.PullRequest `json:"pullRequest"`
		Detail      string             `json:"detail"`
	}
	oldPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	if code := e.request(t, http.MethodGet, prPath, nil, e.token, &prResult); code != http.StatusOK {
		t.Fatalf("no gh pull request = %d", code)
	}
	if prResult.PullRequest != nil || !strings.Contains(prResult.Detail, "not installed") {
		t.Fatalf("no gh result = %#v", prResult)
	}
	t.Setenv("PATH", oldPath)
	state := fakeServerGH(t)
	if err := os.WriteFile(state, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.request(t, http.MethodGet, prPath, nil, e.token, &prResult); code != http.StatusOK {
		t.Fatalf("pull request = %d", code)
	}
	if prResult.PullRequest == nil || prResult.PullRequest.Number != 7 {
		t.Fatalf("pull request = %#v", prResult)
	}
	var listResult struct {
		PullRequests []proto.PullRequest `json:"pullRequests"`
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/pull-requests", nil, e.token, &listResult); code != http.StatusOK {
		t.Fatalf("pull requests = %d", code)
	}
	if len(listResult.PullRequests) != 1 || listResult.PullRequests[0].Number != 7 {
		t.Fatalf("pull requests = %#v", listResult.PullRequests)
	}
	var prDetail proto.PullRequestDetail
	detailPath := "/api/v1/threads/" + thread.ID + "/pull-requests/7"
	if code := e.request(t, http.MethodGet, detailPath, nil, e.token, &prDetail); code != http.StatusOK {
		t.Fatalf("pull request detail = %d", code)
	}
	if prDetail.PullRequest.Number != 7 || len(prDetail.Checks) != 1 || prDetail.Checks[0].Status != "success" ||
		len(prDetail.Reviews) != 1 || prDetail.Reviews[0].Author != "reviewer" ||
		len(prDetail.Comments) != 1 || prDetail.Comments[0].Body != "Please add tests" {
		t.Fatalf("pull request detail = %#v", prDetail)
	}
	if code := e.request(t, http.MethodPost, detailPath+"/merge", map[string]any{"method": "squash"}, e.token, nil); code != http.StatusOK {
		t.Fatalf("merge = %d", code)
	}
	if code := e.request(t, http.MethodPost, detailPath+"/action", map[string]any{"action": "close"}, e.token, nil); code != http.StatusOK {
		t.Fatalf("pr action = %d", code)
	}
	if code := e.request(t, http.MethodPost, detailPath+"/review", map[string]any{"verdict": "approve", "body": "LGTM"}, e.token, nil); code != http.StatusOK {
		t.Fatalf("pr review = %d", code)
	}
	if code := e.request(t, http.MethodPost, detailPath+"/comments", map[string]any{"body": "One more thing"}, e.token, nil); code != http.StatusOK {
		t.Fatalf("pr comment = %d", code)
	}
	if code := e.request(t, http.MethodPost, detailPath+"/review", map[string]any{"verdict": "nope"}, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("bad verdict = %d", code)
	}
	if code := e.request(t, http.MethodPost, detailPath+"/comments", map[string]any{"body": " "}, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("empty comment = %d", code)
	}

	var graph struct {
		Commits []proto.GraphCommit `json:"commits"`
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/graph", nil, e.token, &graph); code != http.StatusOK {
		t.Fatalf("graph = %d", code)
	}
	if len(graph.Commits) == 0 || !graph.Commits[0].Head || graph.Commits[0].Short == "" {
		t.Fatalf("graph = %#v", graph.Commits)
	}
}

func TestTerminalSession(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	e := newTestEnv(t)
	project := e.project(t)
	thread := e.thread(t, project.ID)

	var session proto.TerminalSession
	path := "/api/v1/threads/" + thread.ID + "/terminal"
	if code := e.request(t, http.MethodPost, path, map[string]any{}, e.token, &session); code != http.StatusOK {
		t.Fatalf("terminal = %d", code)
	}
	if session.ID == "" || session.Cwd == "" || session.Shell == "" || session.Title == "" {
		t.Fatalf("session = %#v", session)
	}
	var listed struct {
		Sessions []proto.TerminalSession `json:"sessions"`
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/terminals", nil, e.token, &listed); code != http.StatusOK || len(listed.Sessions) != 1 {
		t.Fatalf("terminal list = %d, %#v", code, listed.Sessions)
	}
	var extra proto.TerminalSession
	if code := e.request(t, http.MethodPost, "/api/v1/threads/"+thread.ID+"/terminals", map[string]any{}, e.token, &extra); code != http.StatusOK {
		t.Fatalf("new terminal = %d", code)
	}
	if extra.ID == "" || extra.ID == session.ID || extra.Title == "" {
		t.Fatalf("extra = %#v", extra)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/terminals", nil, e.token, &listed); code != http.StatusOK || len(listed.Sessions) != 2 {
		t.Fatalf("terminal list after new = %d, %#v", code, listed.Sessions)
	}
	if code := e.request(t, http.MethodDelete, "/api/v1/terminals/"+extra.ID, nil, e.token, nil); code != http.StatusOK {
		t.Fatalf("close extra = %d", code)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/terminals", nil, e.token, &listed); code != http.StatusOK || len(listed.Sessions) != 1 {
		t.Fatalf("terminal list after close = %d, %#v", code, listed.Sessions)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(e.http.URL, "http") + "/api/v1/terminals/" + session.ID + "/ws?token=" + e.token
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.CloseNow()
	_ = wsjson.Write(ctx, conn, map[string]any{"type": "resize", "cols": 100, "rows": 30})
	if err := wsjson.Write(ctx, conn, map[string]any{"type": "input", "data": "echo ROAM_TERM_OK\n"}); err != nil {
		t.Fatalf("input: %v", err)
	}
	var output strings.Builder
	deadline := time.Now().Add(15 * time.Second)
	for !strings.Contains(output.String(), "ROAM_TERM_OK") && time.Now().Before(deadline) {
		var frame struct {
			Type string `json:"type"`
			Data string `json:"data"`
		}
		if err := wsjson.Read(ctx, conn, &frame); err != nil {
			t.Fatalf("read: %v, output %q", err, output.String())
		}
		if frame.Type == "output" {
			output.WriteString(frame.Data)
		}
	}
	if !strings.Contains(output.String(), "ROAM_TERM_OK") {
		t.Fatalf("shell output = %q", output.String())
	}
	if code := e.request(t, http.MethodDelete, "/api/v1/terminals/"+session.ID, nil, e.token, nil); code != http.StatusOK {
		t.Fatalf("close = %d", code)
	}
}

func TestWorkingDiffStageAndDiscard(t *testing.T) {
	e := newTestEnv(t)
	repo := testGitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	untracked := filepath.Join(repo, "scratch.txt")
	if err := os.WriteFile(untracked, []byte("scratch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var project proto.Project
	if code := e.request(t, http.MethodPost, "/api/v1/projects",
		map[string]string{"name": "repo", "path": repo}, e.token, &project); code != http.StatusCreated {
		t.Fatalf("project = %d", code)
	}
	thread := e.thread(t, project.ID)
	path := "/api/v1/threads/" + thread.ID + "/working-diff"
	var diff proto.WorkingDiff
	if code := e.request(t, http.MethodGet, path, nil, e.token, &diff); code != http.StatusOK {
		t.Fatalf("working diff = %d", code)
	}
	if !strings.Contains(diff.Patch, "+changed") || len(diff.Files) != 2 {
		t.Fatalf("diff = %#v", diff)
	}
	stage := "/api/v1/threads/" + thread.ID + "/git/stage"
	if code := e.request(t, http.MethodPost, stage, map[string]any{"paths": []string{"README.md"}}, e.token, nil); code != http.StatusOK {
		t.Fatalf("stage = %d", code)
	}
	if !git.StagedPaths(context.Background(), repo)["README.md"] {
		t.Fatal("README.md was not staged")
	}
	discard := "/api/v1/threads/" + thread.ID + "/git/discard"
	if code := e.request(t, http.MethodPost, discard, map[string]any{"paths": []string{"scratch.txt"}}, e.token, nil); code != http.StatusOK {
		t.Fatalf("discard = %d", code)
	}
	if _, err := os.Stat(untracked); !os.IsNotExist(err) {
		t.Fatalf("untracked file still exists: %v", err)
	}
	if code := e.request(t, http.MethodPost, discard, map[string]any{"paths": []string{"../escape"}}, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("escape = %d", code)
	}
}

func TestAgentCommands(t *testing.T) {
	e := newTestEnv(t)
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".claude", "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".claude", "commands", "review.md"),
		[]byte("---\nname: review\ndescription: Review the change\n---\n\nLook closely.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".opencode", "skills", "audit"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".opencode", "skills", "audit", "SKILL.md"),
		[]byte("---\ndescription: Audit a change\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mcp := filepath.Join(repo, "mcp.sh")
	script := `#!/bin/sh
while IFS= read -r line; do
case "$line" in
*'"method":"initialize"'*) printf '%s\n' '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"prompts":{}},"serverInfo":{"name":"fake","version":"1"}}}';;
*'"method":"prompts/list"'*) printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"prompts":[{"name":"summarize","description":"Summarize with MCP","arguments":[{"name":"topic","description":"What to summarize","required":true},{"name":"style"}]}]}}';;
esac
done
`
	if err := os.WriteFile(mcp, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		w.Header().Set("Content-Type", "application/json")
		switch request.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "sess-1")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"prompts":{}},"serverInfo":{"name":"remote","version":"1"}}}`))
		case "prompts/list":
			if r.Header.Get("Mcp-Session-Id") != "sess-1" {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"prompts\":[{\"name\":\"inspect\",\"description\":\"Inspect with remote MCP\"}]}}\n\n"))
		default:
			w.WriteHeader(202)
		}
	}))
	t.Cleanup(remote.Close)
	if err := os.WriteFile(filepath.Join(repo, ".mcp.json"),
		[]byte(`{"mcpServers":{"fake":{"command":"`+mcp+`"},"remote":{"type":"http","url":"`+remote.URL+`"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var project proto.Project
	if code := e.request(t, http.MethodPost, "/api/v1/projects",
		map[string]string{"name": "repo", "path": repo}, e.token, &project); code != http.StatusCreated {
		t.Fatalf("project = %d", code)
	}
	thread := e.thread(t, project.ID)
	var result struct {
		Commands []proto.AgentCommand `json:"commands"`
	}
	if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/commands", nil, e.token, &result); code != http.StatusOK {
		t.Fatalf("commands = %d", code)
	}
	var review, audit, prompt, remotePrompt bool
	for _, command := range result.Commands {
		if command.Name == "review" && command.Source == "claude" && command.Kind == "command" {
			review = command.Description == "Review the change"
		}
		if command.Name == "audit" && command.Source == "opencode" && command.Kind == "skill" {
			audit = command.Description == "Audit a change"
		}
		if command.Name == "mcp__fake__summarize" && command.Source == "mcp" && command.Kind == "prompt" {
			prompt = command.Description == "Summarize with MCP" && len(command.Arguments) == 2 &&
				command.Arguments[0].Name == "topic" && command.Arguments[0].Required && !command.Arguments[1].Required
		}
		if command.Name == "mcp__remote__inspect" && command.Source == "mcp" {
			remotePrompt = command.Description == "Inspect with remote MCP"
		}
	}
	if !review || !audit || !prompt || !remotePrompt {
		t.Fatalf("commands = %#v", result.Commands)
	}

	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	config := "[mcp_servers.codexfake]\ncommand = \"" + mcp + "\"\n"
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	var codexPrompt bool
	for _, command := range discoverMCPPromptsAt(repo, home) {
		if command.Name == "mcp__codexfake__summarize" && command.Source == "mcp" {
			codexPrompt = true
		}
	}
	if !codexPrompt {
		t.Fatalf("codex MCP prompt missing")
	}
}

func TestAgentCommandsLegacySSE(t *testing.T) {
	messages := make(chan []byte, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			_, _ = w.Write([]byte("event: endpoint\ndata: /messages\n\n"))
			if flusher != nil {
				flusher.Flush()
			}
			for {
				select {
				case message := <-messages:
					_, _ = w.Write([]byte("event: message\ndata: " + string(message) + "\n\n"))
					if flusher != nil {
						flusher.Flush()
					}
				case <-r.Context().Done():
					return
				}
			}
		case "/messages":
			var request struct {
				ID     int    `json:"id"`
				Method string `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&request)
			switch request.Method {
			case "initialize":
				messages <- []byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"prompts":{}},"serverInfo":{"name":"sse","version":"1"}}}`)
			case "prompts/list":
				messages <- []byte(`{"jsonrpc":"2.0","id":2,"result":{"prompts":[{"name":"legacy","description":"Legacy SSE prompt"}]}}`)
			}
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, ".mcp.json"),
		[]byte(`{"mcpServers":{"legacy":{"type":"sse","url":"`+server.URL+`/sse"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, command := range discoverMCPPromptsAt(repo, t.TempDir()) {
		if command.Name == "mcp__legacy__legacy" && command.Description == "Legacy SSE prompt" {
			found = true
		}
	}
	if !found {
		t.Fatal("legacy SSE prompt missing")
	}
}

func TestTerminalInput(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	e := newTestEnv(t)
	project := e.project(t)
	thread := e.thread(t, project.ID)
	var session proto.TerminalSession
	if code := e.request(t, http.MethodPost, "/api/v1/threads/"+thread.ID+"/terminal", map[string]any{}, e.token, &session); code != http.StatusOK {
		t.Fatalf("terminal = %d", code)
	}
	if code := e.request(t, http.MethodPost, "/api/v1/terminals/"+session.ID+"/input",
		map[string]any{"data": "exit\n"}, e.token, nil); code != http.StatusOK {
		t.Fatalf("input = %d", code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var listed struct {
			Sessions []proto.TerminalSession `json:"sessions"`
		}
		if code := e.request(t, http.MethodGet, "/api/v1/threads/"+thread.ID+"/terminals", nil, e.token, &listed); code == http.StatusOK {
			for _, item := range listed.Sessions {
				if item.ID == session.ID && item.Exited {
					return
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the shell did not exit after its input")
}

func TestDeviceEndpoints(t *testing.T) {
	dir := t.TempDir()
	for _, tool := range []string{"adb", "emulator"} {
		if err := os.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	state := filepath.Join(dir, "booted")
	logPath := filepath.Join(dir, "device.log")
	script := `#!/bin/sh
case "$2" in
list)
  if [ -f "$DEVICE_STATE" ]; then state=Booted; else state=Shutdown; fi
  printf '{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-17-0":[{"udid":"7E99F39F-299A-4E23-A2D0-7948BC3EE5F4","name":"iPhone 15 Pro","state":"%s","isAvailable":true}]}}\n' "$state"
  ;;
boot) touch "$DEVICE_STATE"; echo "boot $3" >> "$DEVICE_LOG" ;;
shutdown) rm -f "$DEVICE_STATE"; echo "shutdown $3" >> "$DEVICE_LOG" ;;
io) printf 'PNGDATA' > "$5" ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "xcrun"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEVICE_STATE", state)
	t.Setenv("DEVICE_LOG", logPath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	e := newTestEnv(t)
	var listed struct {
		Devices []proto.Device `json:"devices"`
	}
	if code := e.request(t, http.MethodGet, "/api/v1/devices", nil, e.token, &listed); code != http.StatusOK {
		t.Fatalf("devices = %d", code)
	}
	if len(listed.Devices) != 1 || listed.Devices[0].Name != "iPhone 15 Pro" || listed.Devices[0].State != "shutdown" {
		t.Fatalf("devices = %#v", listed.Devices)
	}
	id := listed.Devices[0].ID
	if code := e.request(t, http.MethodPost, "/api/v1/devices/"+id+"/boot", map[string]any{}, e.token, nil); code != http.StatusOK {
		t.Fatalf("boot = %d", code)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/devices", nil, e.token, &listed); code != http.StatusOK ||
		len(listed.Devices) != 1 || listed.Devices[0].State != "booted" {
		t.Fatalf("devices after boot = %d, %#v", code, listed.Devices)
	}
	resp, err := http.Get(e.http.URL + "/api/v1/devices/" + id + "/screenshot?token=" + e.token)
	if err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" || string(body) != "PNGDATA" {
		t.Fatalf("screenshot = %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	if code := e.request(t, http.MethodPost, "/api/v1/devices/"+id+"/shutdown", map[string]any{}, e.token, nil); code != http.StatusOK {
		t.Fatalf("shutdown = %d", code)
	}
	raw, _ := os.ReadFile(logPath)
	if !strings.Contains(string(raw), "boot "+id) || !strings.Contains(string(raw), "shutdown "+id) {
		t.Fatalf("device log = %q", raw)
	}
}

// recordingRunner answers at once and keeps the prompt it saw.
type recordingRunner struct{ prompts chan string }

func (recordingRunner) ID() string   { return "record-fake" }
func (recordingRunner) Name() string { return "Recording Fake" }

func (recordingRunner) Snapshot(context.Context) proto.Provider {
	return proto.Provider{ID: "record-fake", Name: "Recording Fake", Installed: true, Version: "1",
		Models: []proto.Model{{ID: "record-fake-1", Name: "One", Provider: "record-fake", Default: true}}}
}

func (r recordingRunner) Run(ctx context.Context, turn provider.Turn, sink provider.Sink) error {
	select {
	case r.prompts <- turn.Prompt:
	default:
	}
	sink.Text("side reply")
	return nil
}

func TestSideChatContextAndVisibility(t *testing.T) {
	e := newTestEnv(t)
	prompts := make(chan string, 4)
	e.server.Service.Providers.Register(recordingRunner{prompts: prompts})
	parent := e.threadWithProvider(t, e.project(t).ID, "record-fake", "record-fake-1")
	ctx := context.Background()
	if _, err := e.server.Store.AppendMessage(ctx, proto.Message{ID: "msg_parent", ThreadID: parent.ID,
		Role: proto.RoleUser, Kind: proto.KindText, Content: "the parent secret", CreatedAt: time.Now()}); err != nil {
		t.Fatalf("parent message: %v", err)
	}

	var side proto.Thread
	if code := e.request(t, http.MethodPost, "/api/v1/threads/"+parent.ID+"/side-chat", map[string]any{}, e.token, &side); code != http.StatusOK {
		t.Fatalf("side chat = %d", code)
	}
	if !side.SideChat || side.ParentID != parent.ID || side.Branch != parent.Branch {
		t.Fatalf("side chat = %#v", side)
	}
	var again proto.Thread
	if code := e.request(t, http.MethodPost, "/api/v1/threads/"+parent.ID+"/side-chat", map[string]any{}, e.token, &again); code != http.StatusOK {
		t.Fatalf("side chat again = %d", code)
	}
	if again.ID != side.ID {
		t.Fatalf("side chat is not reused: %s then %s", side.ID, again.ID)
	}

	var state proto.State
	if code := e.request(t, http.MethodGet, "/api/v1/state", nil, e.token, &state); code != http.StatusOK {
		t.Fatalf("state = %d", code)
	}
	for _, thread := range state.Threads {
		if thread.ID == side.ID {
			t.Fatal("the side chat is in the thread list")
		}
	}

	body := map[string]any{"content": "what did we discuss?"}
	if code := e.request(t, http.MethodPost, "/api/v1/threads/"+side.ID+"/messages", body, e.token, nil); code != http.StatusAccepted {
		t.Fatalf("side message = %d", code)
	}
	select {
	case prompt := <-prompts:
		for _, want := range []string{"the parent secret", "what did we discuss?", "side question"} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("provider prompt is missing %q: %q", want, prompt)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the side chat did not run")
	}
}

func TestPreviewServers(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
printf 'p123\ncnode\nn127.0.0.1:3000\np456\ncadmin\nn*:80\n'
`
	if err := os.WriteFile(filepath.Join(dir, "lsof"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	e := newTestEnv(t)
	var out struct {
		Servers []proto.PreviewServer `json:"servers"`
	}
	if code := e.request(t, http.MethodGet, "/api/v1/preview/servers", nil, e.token, &out); code != http.StatusOK {
		t.Fatalf("preview servers = %d", code)
	}
	if len(out.Servers) != 1 || out.Servers[0].Port != 3000 || out.Servers[0].Process != "node" ||
		out.Servers[0].URL != "http://localhost:3000" {
		t.Fatalf("servers = %#v", out.Servers)
	}
}

func TestRestoreRunCheckpoint(t *testing.T) {
	e := newTestEnv(t)
	repo := testGitRepo(t)
	before, err := os.ReadFile(filepath.Join(repo, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	var project proto.Project
	if code := e.request(t, http.MethodPost, "/api/v1/projects",
		map[string]string{"name": "repo", "path": repo}, e.token, &project); code != http.StatusCreated {
		t.Fatalf("project = %d", code)
	}
	thread := e.thread(t, project.ID)
	ctx := context.Background()
	const runID = "run_restore"
	ref, err := git.Checkpoint(ctx, repo, thread.ID, runID)
	if err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if err := e.server.Store.CreateRun(ctx, proto.Run{ID: runID, ThreadID: thread.ID, Status: proto.RunCompleted,
		Provider: "claude", Model: "test-model", Permission: proto.PermissionFullAccess, StartedAt: time.Now(),
		Checkpoint: ref}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Status proto.GitStatus `json:"status"`
		Backup string          `json:"backup"`
	}
	path := "/api/v1/threads/" + thread.ID + "/runs/" + runID + "/restore"
	if code := e.request(t, http.MethodPost, path, map[string]any{}, e.token, &out); code != http.StatusOK {
		t.Fatalf("restore = %d", code)
	}
	after, err := os.ReadFile(filepath.Join(repo, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("README = %q, want %q", after, before)
	}
	if out.Backup == "" || out.Status.Branch == "" {
		t.Fatalf("restore result = %#v", out)
	}
}

func TestUsageReport(t *testing.T) {
	e := newTestEnv(t)
	thread := e.thread(t, e.project(t).ID)
	now := time.Now()
	for _, run := range []proto.Run{
		{ID: "run_usage_1", ThreadID: thread.ID, Status: proto.RunCompleted, Provider: "claude", Model: "m",
			Permission: proto.PermissionFullAccess, StartedAt: now,
			Usage: &proto.Usage{InputTokens: 80, OutputTokens: 20, TotalTokens: 100, CostUSD: 0.02}},
		{ID: "run_usage_2", ThreadID: thread.ID, Status: proto.RunCompleted, Provider: "codex", Model: "m",
			Permission: proto.PermissionFullAccess, StartedAt: now.AddDate(0, 0, -1),
			Usage: &proto.Usage{InputTokens: 10, OutputTokens: 5}},
	} {
		if err := e.server.Store.CreateRun(context.Background(), run); err != nil {
			t.Fatalf("run: %v", err)
		}
	}
	var report proto.UsageReport
	if code := e.request(t, http.MethodGet, "/api/v1/usage?days=7", nil, e.token, &report); code != http.StatusOK {
		t.Fatalf("usage = %d", code)
	}
	if report.Totals.Runs != 2 || report.Totals.Tokens != 115 || report.Totals.Cost != 0.02 {
		t.Fatalf("totals = %#v", report.Totals)
	}
	if len(report.Days) != 7 || len(report.Providers) != 2 {
		t.Fatalf("report = %#v", report)
	}
	if report.Providers[0].Provider != "claude" || report.Providers[0].Tokens != 100 {
		t.Fatalf("providers = %#v", report.Providers)
	}
}

func TestOpenEditor(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "editor.log")
	script := `#!/bin/sh
echo "$@" >> "$EDITOR_LOG"
`
	if err := os.WriteFile(filepath.Join(dir, "zed"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR_LOG", logPath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	e := newTestEnv(t)
	repo := testGitRepo(t)
	var project proto.Project
	if code := e.request(t, http.MethodPost, "/api/v1/projects",
		map[string]string{"name": "repo", "path": repo}, e.token, &project); code != http.StatusCreated {
		t.Fatalf("project = %d", code)
	}
	thread := e.thread(t, project.ID)
	path := "/api/v1/threads/" + thread.ID + "/open-editor"
	if code := e.request(t, http.MethodPost, path, map[string]string{"editor": "zed"}, e.token, nil); code != http.StatusOK {
		t.Fatalf("open editor = %d", code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(logPath)
		if err == nil && strings.Contains(string(raw), repo) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	raw, _ := os.ReadFile(logPath)
	if !strings.Contains(string(raw), repo) {
		t.Fatalf("editor log = %q", raw)
	}
	if code := e.request(t, http.MethodPost, path, map[string]string{"editor": "nope"}, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("bad editor = %d", code)
	}
}

func TestSearchMessagesEndpoint(t *testing.T) {
	e := newTestEnv(t)
	project := e.project(t)
	thread := e.thread(t, project.ID)
	if _, err := e.server.Store.AppendMessage(context.Background(), proto.Message{ID: "msg_search",
		ThreadID: thread.ID, Role: proto.RoleUser, Kind: proto.KindText, Content: "the purple elephant", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Messages []proto.MessageHit `json:"messages"`
	}
	if code := e.request(t, http.MethodGet, "/api/v1/search/messages?q=purple", nil, e.token, &out); code != http.StatusOK {
		t.Fatalf("search = %d", code)
	}
	if len(out.Messages) != 1 || out.Messages[0].MessageID != "msg_search" ||
		out.Messages[0].ThreadTitle != thread.Title || !strings.Contains(out.Messages[0].Snippet, "purple elephant") {
		t.Fatalf("messages = %#v", out.Messages)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/search/messages?q=%25", nil, e.token, &out); code != http.StatusOK || len(out.Messages) != 0 {
		t.Fatalf("wildcard search = %d, %#v", code, out.Messages)
	}
}

// TestHostDirs lists folders on the environment's machine for a client
// that cannot see them.
func TestHostDirs(t *testing.T) {
	e := newTestEnv(t)
	root := t.TempDir()
	for _, name := range []string{"alpha", "alpha/nested", "Beta"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinked := true
	if err := os.Symlink(filepath.Join(root, "alpha"), filepath.Join(root, "link")); err != nil {
		t.Logf("symlink: %v", err)
		symlinked = false
	}
	var listing proto.HostDirs
	path := "/api/v1/dirs?path=" + url.QueryEscape(root)
	if code := e.request(t, http.MethodGet, path, nil, e.token, &listing); code != http.StatusOK {
		t.Fatalf("dirs = %d", code)
	}
	if listing.Path != root || listing.Parent != filepath.Dir(root) {
		t.Fatalf("listing path = %q parent = %q", listing.Path, listing.Parent)
	}
	names := make([]string, 0, len(listing.Entries))
	for _, entry := range listing.Entries {
		names = append(names, entry.Name)
		if !filepath.IsAbs(entry.Path) {
			t.Fatalf("entry path = %q", entry.Path)
		}
	}
	want := []string{"alpha", "Beta"}
	if symlinked {
		want = append(want, "link")
	}
	if len(names) != len(want) {
		t.Fatalf("entries = %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("entries = %v, want %v", names, want)
		}
	}
	var created proto.HostDirs
	if code := e.request(t, http.MethodPost, "/api/v1/dirs", map[string]string{"path": root, "name": "created"}, e.token, &created); code != http.StatusCreated {
		t.Fatalf("create dir = %d", code)
	}
	if info, err := os.Stat(filepath.Join(root, "created")); err != nil || !info.IsDir() {
		t.Fatalf("created dir = %v", err)
	}
	if code := e.request(t, http.MethodPost, "/api/v1/dirs", map[string]string{"path": root, "name": "../escape"}, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("traversal create dir = %d", code)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/dirs?path="+url.QueryEscape(filepath.Join(root, "file.txt")), nil, e.token, nil); code != http.StatusBadRequest {
		t.Fatalf("file dirs = %d", code)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/dirs", nil, e.token, &listing); code != http.StatusOK {
		t.Fatalf("home dirs = %d", code)
	}
	if home, err := os.UserHomeDir(); err == nil && listing.Path != home {
		t.Fatalf("home = %q, want %q", listing.Path, home)
	}
}
