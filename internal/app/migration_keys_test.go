package app

import (
	"testing"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/proto"
)

// TestMigrationKeysAreScoped keeps the adoption list from drifting away
// from the storage's scoped-key list: a key that is saved per environment
// but not listed here would be lost when a pairing adopts its identity.
func TestMigrationKeysAreScoped(t *testing.T) {
	for _, key := range migrationKeys {
		if !scopedKey(key) {
			t.Errorf("%q migrates but is not stored per environment", key)
		}
	}
	migrated := map[string]bool{}
	for _, key := range migrationKeys {
		migrated[key] = true
	}
	for key := range scopedKeys {
		if key == "token" || key == "serverUrl" {
			continue
		}
		if !migrated[key] {
			t.Errorf("%q is saved per environment but not migrated", key)
		}
	}
	for _, key := range []string{"token", "serverUrl"} {
		if migrated[key] {
			t.Errorf("%q must not move with a new identity", key)
		}
	}
}

// TestAdoptionCarriesScopedState pairs a scratch session with a stable
// identity and checks that its drafts, staged files, queue and new-thread
// project follow it, while the scratch copies are cleared.
func TestAdoptionCarriesScopedState(t *testing.T) {
	m := newManagerForTest(&testPost{}, memoryStorage(nil))
	s := m.newSession(client.EnvironmentProfile{})
	t.Cleanup(s.disposeEnvironmentSession)
	scratch := s.store

	s.selected = "thread"
	s.draft = "unfinished"
	s.attachments = []proto.Attachment{{ID: "file"}}
	s.queued["thread"] = []queuedPrompt{{Text: "waiting"}}
	s.persistDrafts()
	s.saveAttachmentDraft()
	_ = s.persistPendingMessages()
	_ = s.store.SetItem("lastThreadProject", "project-1")

	err := s.adoptEnvironment(client.EnvironmentProfile{}, client.New("http://127.0.0.1:1", ""),
		proto.State{EnvironmentID: "stable", IdentityKey: "key", Name: "Stable"}, true)
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if s.profile.ID != "stable" {
		t.Fatalf("identity = %q", s.profile.ID)
	}
	if s.drafts["thread"] != "unfinished" || len(s.attachmentDrafts["thread"]) != 1 ||
		len(s.queued["thread"]) != 1 || s.queued["thread"][0].Text != "waiting" {
		t.Fatalf("state did not follow the identity: drafts=%v files=%v queue=%v",
			s.drafts, s.attachmentDrafts, s.queued)
	}
	if project, _ := s.store.GetItem("lastThreadProject"); project != "project-1" {
		t.Fatalf("new-thread project = %q", project)
	}
	for _, key := range migrationKeys {
		if value, ok := scratch.GetItem(key); ok {
			t.Errorf("scratch kept %q: %q", key, value)
		}
	}
}
