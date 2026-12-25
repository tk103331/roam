package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"

	"github.com/tk103331/roam/internal/config"
)

// Manager owns every environment session: the saved profiles, which one
// is active, and the pending one a connection dialog fills in. Every
// field is read and written on the main thread; work on other goroutines
// reaches the manager through the window's Update.
type Manager struct {
	// post runs a function on the main thread, from any goroutine.
	post     func(func())
	win      *mygo.Window
	lifetime context.Context
	store    appStorage
	// appearance is the client's shared theme preference, copied into
	// every session it creates.
	appearance clientAppearance
	updates    updateState

	profiles  []client.EnvironmentProfile
	current   string
	defaultID string
	adding    bool

	sessions     map[string]*Session
	active       *Session
	history      []threadVisit
	historyIndex int
	pending      *Session
	pendingOpen  bool
	forgetID     string
	forgetOpen   bool

	// localStarting is set while the packaged environment server starts,
	// and localID names this machine's own environment once it answers.
	localStarting bool
	localErr      string
	localID       string
	// background keeps this machine's environment server running after the
	// client exits, so agent runs it owns finish. local is the handle to
	// the server this client started.
	background bool
	// lan controls whether the local server listens on this network. LAN
	// pairing uses the environment token and needs no Relay account.
	lan   bool
	local *localServer

	inboxCollapsed map[string]bool

	// showEnvironments opens the list of saved environments above the
	// workspace or the connection screen.
	showEnvironments bool
	credentialEnv    *Session
	routeEditor      *environmentRouteEditor
	environmentErr   string

	accountOpen      bool
	accountBusy      bool
	accountErr       string
	accountSession   proto.RelayUserSession
	accountEnvs      []client.RelayEnvironment
	accountRemoveID  string
	accountServer    string
	accountEmail     string
	accountPassword  string
	accountName      string
	accountMode      string
	accountAllowHTTP bool
}

// newManager loads the saved environments and prepares the manager. The
// session for the active profile is created in start.
func newManager(win *mygo.Window, store appStorage) *Manager {
	var post func(func())
	if win != nil {
		post = win.Update
	}
	return newManagerPost(win, post, store)
}

// newManagerPost builds the manager with an explicit main-thread poster,
// which tests give instead of a window.
func newManagerPost(win *mygo.Window, post func(func()), store appStorage) *Manager {
	account := loadRelayAccount(store)
	m := &Manager{
		post:             post,
		win:              win,
		lifetime:         managerLifetime,
		store:            store,
		appearance:       loadClientAppearance(store),
		inboxCollapsed:   storedValue(store, "inboxCollapsed", map[string]bool{}),
		sessions:         map[string]*Session{},
		localStarting:    false,
		background:       loadBackgroundServer(store),
		lan:              loadLANAccess(store),
		accountOpen:      false,
		accountBusy:      false,
		accountErr:       "",
		accountSession:   account.Session,
		accountEnvs:      []client.RelayEnvironment{},
		accountServer:    account.Server,
		accountEmail:     account.Session.User.Email,
		accountPassword:  "",
		accountName:      account.Session.User.Name,
		accountMode:      "login",
		accountAllowHTTP: account.AllowHTTP,
	}
	var saved savedEnvironments
	if raw, ok := m.store.GetItem("environments:v1"); ok && json.Unmarshal([]byte(raw), &saved) == nil && saved.Version == 1 {
		m.profiles = saved.Profiles
		m.current, m.defaultID = saved.Active, saved.Default
		if m.find(m.defaultID).ID == "" {
			m.defaultID = ""
		}
		if m.find(m.current).ID == "" {
			m.current = m.defaultID
		}
		if m.find(m.current).ID == "" {
			m.current = ""
		}
	}

	localID, _ := m.store.GetItem(localEnvironmentID)
	localID = strings.TrimSpace(localID)
	if localID != "" {
		m.localID = localID
		_ = m.store.SetItem(localEnvironmentID, localID)
		profiles := m.profiles
		next := append([]client.EnvironmentProfile(nil), profiles...)
		changed := false
		for i := range next {
			if next[i].ID == m.localID && next[i].Preference != "direct-only" {
				next[i].Preference = "direct-only"
				changed = true
			}
		}
		if changed {
			m.profiles = next
			_ = m.save()
		}
	}
	return m
}

func (m *Manager) find(id string) client.EnvironmentProfile {
	for _, p := range m.profiles {
		if p.ID == id {
			return p
		}
	}
	return client.EnvironmentProfile{}
}

func (m *Manager) save() error {
	return storeJSON(m.store, "environments:v1", savedEnvironments{Version: 1, Active: m.current, Default: m.defaultID, Profiles: m.profiles})
}

func (m *Manager) activate(id string) {
	if id == "" {
		m.addEnvironment()
		return
	}
	next := m.sessions[id]
	if next == nil || next == m.active {
		return
	}
	if m.active != nil {
		m.active.persistView()
		next.sidebarQuery = m.active.sidebarQuery
		next.sidebarFilter = m.active.sidebarFilter
		next.showArchived = m.active.showArchived
		next.sidebarOpen = m.active.sidebarOpen
		next.sidebarWidth = m.active.sidebarWidth
	}
	m.current, m.active = id, next
	_ = m.save()
}

// newSession creates the session for one profile on the main thread.
func (m *Manager) newSession(p client.EnvironmentProfile) *Session {
	return newSession(m.win, m.store, m, p)
}

func (m *Manager) start() {
	if mygo.Updater.Enabled() {
		m.updates.check = mygo.Updater.Check
	}
	for _, p := range m.profiles {
		m.sessions[p.ID] = m.newSession(p)
	}
	// A client pointed at an environment from outside (scripts/dev.sh, a
	// test harness) talks to that one, not to a saved environment whose
	// address may no longer answer.
	if config.Env("SERVER") != "" {
		m.current = ""
		m.active = m.newSession(client.EnvironmentProfile{})
	} else {
		m.active = m.sessions[m.current]
		if m.active == nil {
			for _, p := range m.profiles {
				m.active, m.current = m.sessions[p.ID], p.ID
				break
			}
		}
	}
	if m.active == nil {
		m.active = m.newSession(client.EnvironmentProfile{})
	}
	if m.defaultID == "" {
		m.defaultID = m.current
	}
	// TODO(view): the view applies the client appearance every frame
	// (themeFor); the old client's applyAppearance ran here.
	// The desktop package ships an environment server: start it so the
	// client works on a fresh install without one installed separately.
	m.startLocalEnvironment()
	m.startSavedRelayAccount()
}

func (m *Manager) addEnvironment() {
	if m.pending != nil {
		return
	}
	m.adding = true
	pending := m.newSession(client.EnvironmentProfile{})
	m.adding = false
	m.pending = pending
	m.pendingOpen = true
}

func (m *Manager) closePending() {
	pending := m.pending
	m.pending = nil
	m.pendingOpen = false
	if pending != nil {
		if m.sessions[pending.profile.ID] != pending && m.active != pending {
			pending.disposeEnvironmentSession()
		}
	}
}

// installProfile connects a local or account-discovered environment. Only
// replace the initial empty workspace, never an open conversation.
func (m *Manager) installProfile(profile client.EnvironmentProfile, activate bool) *Session {
	session := m.sessions[profile.ID]
	if session == nil {
		session = m.newSession(profile)
		m.sessions[profile.ID] = session
	} else {
		session.profile = profile
		session.connectProfile(profile)
	}
	profiles := append([]client.EnvironmentProfile(nil), m.profiles...)
	replaced := false
	for i := range profiles {
		if profiles[i].ID == profile.ID {
			profiles[i], replaced = profile, true
			break
		}
	}
	if !replaced {
		profiles = append(profiles, profile)
	}
	m.profiles = profiles
	if m.defaultID == "" {
		m.defaultID = profile.ID
	}
	if activate && (m.active == nil || m.active.profile.ID == "") {
		previous := m.active
		m.active, m.current = session, profile.ID
		if previous != nil {
			previous.disposeEnvironmentSession()
		}
	}
	_ = m.save()
	return session
}

func (m *Manager) register(s *Session, previous string) {
	if previous != s.profile.ID && m.sessions[previous] == s {
		delete(m.sessions, previous)
	}
	m.sessions[s.profile.ID] = s
	if m.active == s {
		m.current = s.profile.ID
	}
	if m.pending == s {
		// Keep the current conversation visible after adding an environment.
		m.pending = nil
		m.pendingOpen = false
		if m.active == nil || (m.active.profile.ID == "" && !m.active.connected) {
			previousApp := m.active
			m.active, m.current = s, s.profile.ID
			if previousApp != nil {
				previousApp.disposeEnvironmentSession()
			}
		}
	}
	_ = m.save()
}

func (m *Manager) remember(p client.EnvironmentProfile, previous string, keepSavedRoutes bool) error {
	all := append([]client.EnvironmentProfile(nil), m.profiles...)
	for _, old := range all {
		if old.ID == p.ID || old.ID == previous {
			if p.Alias == "" {
				p.Alias = old.Alias
			}
			if p.Preference == "" {
				p.Preference = old.Preference
			}
			// Preserve only routes already paired to this same identity.
			if keepSavedRoutes && old.PublicKey == p.PublicKey && p.PublicKey != "" {
				for _, route := range old.Routes {
					found := false
					for _, r := range p.Routes {
						if r.URL == route.URL {
							found = true
						}
					}
					if !found {
						p.Routes = append(p.Routes, route)
					}
				}
			}
		}
	}
	var next []client.EnvironmentProfile
	inserted := false
	for _, old := range all {
		if old.ID == p.ID || old.ID == previous {
			if !inserted {
				next = append(next, p)
				inserted = true
			}
		} else {
			next = append(next, old)
		}
	}
	if !inserted {
		next = append(next, p)
	}
	current, defaultID := m.current, m.defaultID
	if current == previous {
		current = p.ID
	}
	if defaultID == "" || defaultID == previous {
		defaultID = p.ID
	}
	if err := storeJSON(m.store, "environments:v1", savedEnvironments{Version: 1, Active: current, Default: defaultID, Profiles: next}); err != nil {
		return err
	}
	m.current, m.defaultID = current, defaultID
	m.profiles = next
	m.adding = false
	return nil
}

func (m *Manager) forget(id string) {
	profile := m.find(id)
	if profile.ID == "" || m.isLocalEnvironment(id) {
		return
	}
	if session := m.sessions[id]; session != nil {
		if m.credentialEnv == session {
			m.credentialEnv = nil
		}
		session.disposeEnvironmentSession()
	}
	delete(m.sessions, id)
	for i, saved := range m.profiles {
		if saved.ID == id {
			m.profiles = append(m.profiles[:i:i], m.profiles[i+1:]...)
			break
		}
	}
	storage := environmentStorage{base: m.store, id: profile.ID}
	storage.RemoveItem("token")
	storage.RemoveItem("serverUrl")
	if m.defaultID == id {
		m.defaultID = ""
		if len(m.profiles) > 0 {
			m.defaultID = m.profiles[0].ID
		}
	}
	if m.current == id {
		m.active = nil
		if m.defaultID != "" {
			m.activate(m.defaultID)
		}
		if m.active == nil {
			m.current = ""
			m.adding = true
			m.active = m.newSession(client.EnvironmentProfile{})
			m.adding = false
		}
	}
	_ = m.save()
}

func (m *Manager) update(profile client.EnvironmentProfile) {
	if m.isLocalEnvironment(profile.ID) {
		profile.Preference = "direct-only"
	}
	next := append([]client.EnvironmentProfile(nil), m.profiles...)
	for i, p := range next {
		if p.ID == profile.ID {
			next[i] = profile
			break
		}
	}
	m.profiles = next
	if session := m.sessions[profile.ID]; session != nil {
		session.profile = profile
	}
	_ = m.save()
}

// persistView records what a view keeps between frames: drafts, staged
// files, the selected thread and the pending messages.
func (s *Session) persistView() {
	if s.draftSave != nil {
		s.draftSave()
		s.draftSave = nil
	}
	s.persistDrafts()
	s.saveAttachmentDraft()
	_ = s.store.SetItem("selectedThread", s.selected)
	s.persistPendingMessages()
	// TODO(view): dictation (speech recognition) is not available in MyGo yet.
}

// disposeEnvironmentSession persists the session's data and cancels its
// IO. MyGo has no per-session scope to dispose: the view layer calls this
// when it closes the session's window.
func (s *Session) disposeEnvironmentSession() {
	if s.cancelLifetime != nil {
		s.cancelLifetime()
	}
	s.saveEnvironmentSession()
	if s.terminalHub != nil {
		s.terminalHub.close()
	}
}

func (s *Session) saveEnvironmentSession() {
	s.persistView()
	s.mu.Lock()
	if s.streamCancel != nil {
		s.streamCancel()
		s.streamCancel = nil
	}
	s.mu.Unlock()
}

func (s *Session) adoptEnvironment(p client.EnvironmentProfile, c *client.Client, st proto.State, keepSavedRoutes bool) error {
	old := s.profile.ID
	if st.EnvironmentID == "" {
		return errors.New("the environment did not report an identity")
	}
	p.ID, p.PublicKey = st.EnvironmentID, st.IdentityKey
	p.Name = st.Name
	p.Hostname = strings.TrimSpace(st.Hostname)
	p.System = st.System
	if p.Name == "" {
		p.Name = c.BaseURL
	}
	if s.manager != nil {
		if err := s.manager.remember(p, old, keepSavedRoutes); err != nil {
			return err
		}
		p = s.manager.find(p.ID)
		newStore := environmentStorage{base: s.manager.store, id: p.ID}
		// Copy only this session's execution-specific values when adopting
		// a stable identity; do not import another environment's global data.
		if old != p.ID {
			for _, key := range migrationKeys {
				if value, ok := s.store.GetItem(key); ok {
					if _, exists := newStore.base.GetItem(newStore.key(key)); !exists {
						if err := newStore.SetItem(key, value); err != nil {
							return err
						}
					}
				}
			}
		}
		previousStore := s.store
		s.store = newStore
		if old != p.ID {
			s.restoreEnvironmentData()
			if scratch, ok := previousStore.(environmentStorage); ok && scratch.id == "pending" {
				for _, key := range migrationKeys {
					scratch.base.RemoveItem(scratch.key(key))
				}
			}
		}
	}
	s.profile = p
	if s.newProjectEnv == old {
		s.newProjectEnv = p.ID
	}
	if s.manager != nil {
		s.manager.register(s, old)
	}
	return nil
}

// tryAlternateRoute changes transport only after verifying the same environment.
// It is called after a stream failure, never to replay a business mutation.
func (s *Session) tryAlternateRoute(failed *client.Client, preferDirect bool) {
	if s.routing || s.connecting || s.transportBlocked || len(s.profile.Routes) < 2 || s.profile.PublicKey == "" {
		return
	}
	now := time.Now()
	if !preferDirect {
		s.routeRecovery.failed(now, failed.BaseURL)
	}
	p := s.profile
	p.Routes = s.routeRecovery.candidates(now, p, failed.BaseURL, preferDirect)
	if len(p.Routes) == 0 {
		return
	}
	s.routing = true
	go func() {
		ctx, cancel := context.WithTimeout(s.lifetime, 10*time.Second)
		defer cancel()
		next, st, err := client.ConnectEnvironment(ctx, p)
		s.post(func() {
			s.routing = false
			if s.client() != failed || s.connecting || s.transportBlocked {
				return
			}
			if err != nil {
				for _, route := range p.Routes {
					s.routeRecovery.failed(time.Now(), route.URL)
				}
				if !preferDirect && client.IsAuthorizationError(err) {
					s.blockTransport(err)
				}
				return
			}
			if next.BaseURL == failed.BaseURL || (preferDirect && !s.routeRecovery.directReady(next.BaseURL)) {
				return
			}
			s.routeRecovery.enter(time.Now(), routeKind(s.profile.Routes, next.BaseURL))
			s.mu.Lock()
			s.cli = next
			s.mu.Unlock()
			s.serverURL = next.BaseURL
			_ = s.store.SetItem("serverUrl", next.BaseURL)
			s.applyState(st)
			// terminalHTML observes serverURL and reattaches the same session.
			s.restartStreams(next, st.Seq, true)
		})
	}()
}

func (s *Session) monitorDirect() {
	s.after(30*time.Second, func() {
		if c := s.client(); c != nil {
			for _, route := range s.profile.Routes {
				if route.URL == c.BaseURL && route.Kind == "relay" {
					s.tryAlternateRoute(c, true)
					break
				}
			}
		}
		s.monitorDirect()
	})
}

func (s *Session) persistPendingMessages() error {
	pending := make(map[string][]queuedPrompt, len(s.queued)+len(s.inflight))
	for thread, queue := range s.queued {
		pending[thread] = append([]queuedPrompt(nil), queue...)
	}
	for thread, prompt := range s.inflight {
		pending[thread] = append([]queuedPrompt{prompt}, pending[thread]...)
	}
	return storeJSON(s.store, "pendingMessages", pending)
}

func (s *Session) resyncEnvironment(c *client.Client) {
	if s.client() != c || s.transportBlocked {
		return
	}
	if s.routing {
		s.after(time.Second, func() { s.resyncEnvironment(c) })
		return
	}
	s.routing = true
	go func() {
		ctx, cancel := context.WithTimeout(s.lifetime, 10*time.Second)
		defer cancel()
		st, err := c.State(ctx)
		s.post(func() {
			s.routing = false
			if s.client() != c || s.transportBlocked {
				return
			}
			if err != nil {
				if client.IsAuthorizationError(err) {
					s.blockTransport(err)
					return
				}
				s.offline = true
				s.connErr = friendlyError(err)
				s.tryAlternateRoute(c, false)
				// A stopped resync stream needs a new attempt after connectivity returns.
				s.after(3*time.Second, func() { s.resyncEnvironment(c) })
				return
			}
			s.applyState(st)
			s.restartStreams(c, st.Seq, true)
		})
	}()
}

func (s *Session) blockTransport(err error) {
	s.transportBlocked = true
	s.queuePaused = true
	s.offline = true
	message := i18n.T("Environment access was rejected. Update the token to reconnect.")
	if s.profile.AccountServer != "" {
		message = i18n.T("Environment access was rejected. Check your Relay account.")
	}
	s.connErr = message + " " + friendlyError(err)
	s.mu.Lock()
	if s.streamCancel != nil {
		s.streamCancel()
	}
	s.mu.Unlock()
}

func (s *Session) markOnline() {
	wasOffline := s.offline
	s.offline = false
	if wasOffline && s.connected {
		s.connectionRecovered = true
		if s.recoveryNoticeCancel != nil {
			s.recoveryNoticeCancel()
		}
		s.recoveryNoticeCancel = s.after(4*time.Second, func() {
			s.connectionRecovered = false
			s.recoveryNoticeCancel = nil
		})
	}
}

func (s *Session) connectionLabel() string {
	_, label := s.connectionStatus()
	return label
}

// connectionStatus reports the connection's state and the label that
// shows it. The key stays the same in every language, so the interface
// can tell the states apart.
func (s *Session) connectionStatus() (string, string) {
	if s.connecting {
		return "connecting", i18n.T("Connecting…")
	}
	if s.transportBlocked {
		return "blocked", i18n.T("Authorization required")
	}
	if s.offline {
		return "reconnecting", i18n.T("Reconnecting…")
	}
	if !s.connected {
		return "offline", i18n.T("Not connected")
	}
	switch routeKind(s.profile.Routes, s.serverURL) {
	case "relay":
		return "relay", "Relay"
	case "direct":
		return "direct", i18n.T("Direct")
	default:
		return "connected", i18n.T("Connected")
	}
}

func (s *Session) openCredentials() {
	if s.connecting {
		return
	}
	if s.manager != nil {
		if current := s.manager.credentialEnv; current != nil && current != s {
			if current.connecting {
				return
			}
			current.closeCredentials()
		}
		s.manager.credentialEnv = s
	}
	s.credentialToken = ""
	s.credentialError = ""
	s.showCredentials = true
}

func (s *Session) closeCredentials() {
	if s.connecting {
		return
	}
	s.showCredentials = false
	s.credentialToken = ""
	s.credentialError = ""
	if s.manager != nil && s.manager.credentialEnv == s {
		s.manager.credentialEnv = nil
	}
}

func (s *Session) updateCredentials() {
	if s.connecting {
		return
	}
	token := strings.TrimSpace(s.credentialToken)
	if token == "" {
		s.credentialError = i18n.T("Enter the environment token.")
		return
	}
	s.credentialError = ""
	profile := s.profile
	profile.Token = token
	s.connectProfile(profile)
}

// openEnvironmentAlias names an environment of this client.
func (s *Session) openEnvironmentAlias(id string) {
	if s.manager == nil {
		return
	}
	profile := s.manager.find(id)
	if profile.ID == "" {
		return
	}
	s.aliasEnvID = id
	s.aliasValue = profile.Alias
	s.aliasOpen = true
}

// closeEnvironmentAlias leaves the alias editor.
func (s *Session) closeEnvironmentAlias() {
	s.aliasOpen = false
	s.aliasEnvID = ""
	s.aliasValue = ""
}

// saveEnvironmentAlias keeps the name the user gave an environment.
func (s *Session) saveEnvironmentAlias() {
	if s.manager == nil || s.aliasEnvID == "" {
		s.closeEnvironmentAlias()
		return
	}
	s.manager.setAlias(s.aliasEnvID, strings.TrimSpace(s.aliasValue))
	s.closeEnvironmentAlias()
}

// setAlias names an environment of this client and keeps the change.
func (m *Manager) setAlias(id, alias string) {
	profile := m.find(id)
	if profile.ID == "" {
		return
	}
	profile.Alias = alias
	m.update(profile)
}

func (m *Manager) setDefaultEnvironment(id string) error {
	if m.find(id).ID == "" || m.defaultID == id {
		return nil
	}
	previous := m.defaultID
	m.defaultID = id
	if err := m.save(); err != nil {
		m.defaultID = previous
		return err
	}
	return nil
}

// savedEnvironments is the storage record the client keeps.
type savedEnvironments struct {
	Version  int                         `json:"version"`
	Active   string                      `json:"active"`
	Default  string                      `json:"default,omitempty"`
	Profiles []client.EnvironmentProfile `json:"profiles"`
}
