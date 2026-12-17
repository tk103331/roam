package app

import (
	"strings"
	"testing"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/proto"
)

// pendingWrites counts writes to the queue's storage key, which is scoped
// per environment.
type pendingWrites struct {
	appStorage
	count int
}

func (p *pendingWrites) SetItem(key, value string) error {
	if strings.HasSuffix(key, "pendingMessages") {
		p.count++
	}
	return p.appStorage.SetItem(key, value)
}

// TestQueueWritesOnlyOnChange pins the queue's single source: switching
// threads reads it, and only a real queue change writes it.
func TestQueueWritesOnlyOnChange(t *testing.T) {
	store := &pendingWrites{appStorage: memoryStorage(nil)}
	m := newManagerForTest(&testPost{}, store)
	s := m.newSession(client.EnvironmentProfile{ID: "env"})
	t.Cleanup(s.disposeEnvironmentSession)
	s.threads = []proto.Thread{{ID: "a"}, {ID: "b"}}

	s.selectThread("a")
	s.selectThread("b")
	if store.count != 0 {
		t.Fatalf("switching threads rewrote the queue %d times", store.count)
	}

	s.queued["a"] = append(s.queued["a"], queuedPrompt{Text: "waiting"})
	_ = s.persistPendingMessages()
	if store.count != 1 {
		t.Fatalf("a queue change wrote %d times, want 1", store.count)
	}

	restored := m.newSession(client.EnvironmentProfile{ID: "env"})
	t.Cleanup(restored.disposeEnvironmentSession)
	if queue := restored.queued["a"]; len(queue) != 1 || queue[0].Text != "waiting" || !restored.queuePaused {
		t.Fatalf("restored queue = %#v, paused = %v", queue, restored.queuePaused)
	}

	// Another environment's queue is its own.
	other := m.newSession(client.EnvironmentProfile{ID: "other"})
	t.Cleanup(other.disposeEnvironmentSession)
	if len(other.queued) != 0 || other.queuePaused {
		t.Fatalf("another environment inherited a queue: %#v", other.queued)
	}
}
