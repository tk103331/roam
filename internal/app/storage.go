package app

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/tk103331/roam/internal/config"
)

// appStorage is the client's key-value storage for profiles, drafts and preferences.
type appStorage interface {
	GetItem(string) (string, bool)
	SetItem(string, string) error
	RemoveItem(string)
	// Close ends the storage, flushing what it holds.
	Close()
}

// fileStore keeps every entry in one JSON file, written through a single
// goroutine so bursts of changes cost one or two writes.
type fileStore struct {
	mu       sync.Mutex
	path     string
	entries  map[string]string
	loading  bool
	writes   chan struct{}
	done     chan struct{}
	finished chan struct{}
}

// storageDirs returns the platform-specific client data directory for the app ID.
func storageDirs(goos, id string) (data string) {
	// A dev script or test can point the client's storage at its own
	// directory.
	if dir := config.Env("CLIENT_DATA"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	switch goos {
	case "darwin":
		data = filepath.Join(home, "Library", "Application Support")
	case "windows":
		data = os.Getenv("APPDATA")
	default:
		data = os.Getenv("XDG_DATA_HOME")
		if data == "" {
			data = filepath.Join(home, ".local", "share")
		}
	}
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\\x00") {
		id = "default"
	}
	return filepath.Join(data, id)
}

func openFileStorage(path, source string) *fileStore {
	s := &fileStore{path: path, entries: map[string]string{}, writes: make(chan struct{}, 1), done: make(chan struct{}), finished: make(chan struct{})}
	imported := s.load(source) && source != path
	go s.flusher()
	if imported {
		s.schedule()
	}
	return s
}

// memoryStorage keeps entries in one map, for tests.
func memoryStorage(entries map[string]string) *fileStore {
	if entries == nil {
		entries = map[string]string{}
	}
	return &fileStore{entries: entries, writes: make(chan struct{}, 1), done: make(chan struct{})}
}

func (s *fileStore) load(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var entries map[string]string
	if json.Unmarshal(raw, &entries) != nil || entries == nil {
		return false
	}
	s.entries = entries
	return true
}

func (s *fileStore) GetItem(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.entries[key]
	return v, ok
}

func (s *fileStore) SetItem(key, value string) error {
	s.mu.Lock()
	s.entries[key] = value
	s.mu.Unlock()
	s.schedule()
	return nil
}

func (s *fileStore) RemoveItem(key string) {
	s.mu.Lock()
	delete(s.entries, key)
	s.mu.Unlock()
	s.schedule()
}

func (s *fileStore) schedule() {
	select {
	case s.writes <- struct{}{}:
	default:
	}
}

func (s *fileStore) flusher() {
	defer close(s.finished)
	for {
		select {
		case <-s.writes:
			s.write()
		case <-s.done:
			// One last write, then the writer stops: a pending change
			// runs first, so a close never drops one.
			for {
				select {
				case <-s.writes:
					s.write()
				default:
					return
				}
			}
		}
	}
}

func (s *fileStore) write() {
	s.mu.Lock()
	data, err := json.Marshal(s.entries)
	dir := filepath.Dir(s.path)
	s.mu.Unlock()
	if err != nil {
		log.Printf("app: the client's storage could not be encoded: %v", err)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("app: the client's storage could not be written: %v", err)
		return
	}
	tmp := s.path + ".tmp"
	file, err := os.Create(tmp)
	if err == nil {
		_, err = file.Write(data)
		if err == nil {
			err = file.Sync()
		}
		if cerr := file.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Rename(tmp, s.path)
		}
	}
	if err != nil {
		os.Remove(tmp)
		log.Printf("app: the client's storage could not be written: %v", err)
	}
}

// Close waits until the storage writer has flushed its last update.
func (s *fileStore) Close() {
	if s.finished == nil {
		return
	}
	s.schedule()
	close(s.done)
	<-s.finished
}

// environmentStorage isolates execution-specific UI data. A migrated first
// environment mirrors legacy keys so older app versions retain their profile.
type environmentStorage struct {
	base   appStorage
	id     string
	legacy bool
}

func scopedKey(key string) bool {
	switch key {
	case "serverUrl", "token", "customModels", "attachmentDrafts", "drafts", "pinnedThreads",
		"sidebarCollapsed", "selectedThread", "pendingMessages", "editorChoice", "lastThreadProject":
		return true
	}
	return false
}

func (s environmentStorage) key(key string) string {
	if s.id != "" && scopedKey(key) {
		return "env:" + s.id + ":" + key
	}
	return key
}

func (s environmentStorage) GetItem(key string) (string, bool) {
	if value, ok := s.base.GetItem(s.key(key)); ok {
		return value, true
	}
	if s.legacy && scopedKey(key) {
		return s.base.GetItem(key)
	}
	return "", false
}

func (s environmentStorage) SetItem(key, value string) error {
	if err := s.base.SetItem(s.key(key), value); err != nil {
		return err
	}
	if s.legacy && scopedKey(key) && s.id != "" {
		return s.base.SetItem(key, value)
	}
	return nil
}

func (s environmentStorage) RemoveItem(key string) {
	s.base.RemoveItem(s.key(key))
	if s.legacy && scopedKey(key) {
		s.base.RemoveItem(key)
	}
}

// Close ends the storage. The shared store behind it is closed by the
// client, not by one environment's view of it.
func (s environmentStorage) Close() {}

// sharedStore returns the storage every environment shares: the client's
// appearance preference and language live there, not in a session's own
// scoped keys.
func (s *Session) sharedStore() appStorage {
	if s.manager != nil {
		return s.manager.store
	}
	return s.store
}

// storedValue decodes the JSON entry key holds, or returns fallback.
func storedValue[T any](store appStorage, key string, fallback T) T {
	if raw, ok := store.GetItem(key); ok {
		var value T
		if json.Unmarshal([]byte(raw), &value) == nil && strings.TrimSpace(raw) != "null" {
			return value
		}
	}
	return fallback
}
