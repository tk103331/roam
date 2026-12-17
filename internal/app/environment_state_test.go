package app

import (
	"testing"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/proto"
)

// TestWorkspaceRestoresPerEnvironment covers a client restart with two
// saved environments: each one comes back with its own draft, staged
// files, queued prompts and new-thread project, and neither sees the
// other's.
func TestWorkspaceRestoresPerEnvironment(t *testing.T) {
	m := newManagerForTest(&testPost{}, memoryStorage(nil))
	first := m.newSession(client.EnvironmentProfile{ID: "a", Name: "A"})
	t.Cleanup(first.disposeEnvironmentSession)
	first.selected = "thread-a"
	first.draft = "unfinished in A"
	first.attachments = []proto.Attachment{{ID: "file-a"}}
	first.queued["thread-a"] = []queuedPrompt{{Text: "waiting in A"}}
	first.persistView()
	_ = first.store.SetItem("lastThreadProject", "project-a")

	second := m.newSession(client.EnvironmentProfile{ID: "b", Name: "B"})
	t.Cleanup(second.disposeEnvironmentSession)
	second.selected = "thread-b"
	second.draft = "unfinished in B"
	second.persistView()
	_ = second.store.SetItem("lastThreadProject", "project-b")

	// Switching within the running client keeps each workspace in place.
	m.profiles = []client.EnvironmentProfile{first.profile, second.profile}
	m.sessions = map[string]*Session{"a": first, "b": second}
	m.current, m.active = "a", first
	m.activate("b")
	m.activate("a")
	if first.selected != "thread-a" || first.draft != "unfinished in A" ||
		len(first.attachments) != 1 || len(first.currentQueue()) != 1 {
		t.Fatalf("A's workspace changed while switched away: %+v", first)
	}
	if second.selected != "thread-b" || second.draft != "unfinished in B" || len(second.currentQueue()) != 0 {
		t.Fatalf("B's workspace changed while switched away: %+v", second)
	}

	restoredA := m.newSession(client.EnvironmentProfile{ID: "a", Name: "A"})
	t.Cleanup(restoredA.disposeEnvironmentSession)
	restoredB := m.newSession(client.EnvironmentProfile{ID: "b", Name: "B"})
	t.Cleanup(restoredB.disposeEnvironmentSession)

	if restoredA.drafts["thread-a"] != "unfinished in A" || restoredB.drafts["thread-b"] != "unfinished in B" {
		t.Fatalf("drafts = %v / %v", restoredA.drafts, restoredB.drafts)
	}
	if files := restoredA.attachmentDrafts["thread-a"]; len(files) != 1 || files[0].ID != "file-a" {
		t.Fatalf("A's staged files = %v", files)
	}
	if files := restoredB.attachmentDrafts["thread-b"]; len(files) != 0 {
		t.Fatalf("B kept A's staged files: %v", files)
	}
	if queue := restoredA.queued["thread-a"]; len(queue) != 1 || queue[0].Text != "waiting in A" || !restoredA.queuePaused {
		t.Fatalf("A's queue = %v, paused = %v", queue, restoredA.queuePaused)
	}
	if len(restoredB.queued) != 0 || restoredB.queuePaused {
		t.Fatalf("B inherited a queue: %v", restoredB.queued)
	}
	for session, want := range map[*Session]string{restoredA: "project-a", restoredB: "project-b"} {
		if project, _ := session.store.GetItem("lastThreadProject"); project != want {
			t.Fatalf("%s's new-thread project = %q, want %q", session.profile.ID, project, want)
		}
	}
}
