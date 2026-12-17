package app

import (
	"path/filepath"
	"testing"

	"github.com/tk103331/roam/internal/proto"
)

func TestAttachmentDraftRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "store.json")
	st := openFileStorage(p)
	s := &Session{store: environmentStorage{base: st, id: "a"}, selected: "thread", attachments: []proto.Attachment{{ID: "one"}}}
	s.saveAttachmentDraft()
	s.attachments[0].ID = "mutated"
	s.sideChat.ID = "side"
	s.sideAttachments = []proto.Attachment{{ID: "two"}}
	s.saveSideAttachmentDraft()
	s.selected = "other"
	s.addAttachmentDraft("thread", proto.Attachment{ID: "late"})
	s.saveAttachmentDraftFor("new", []proto.Attachment{{ID: "three"}})
	s.sideAttachments = nil
	s.saveSideAttachmentDraft()
	s.selected = ""
	s.saveAttachmentDraft()
	other := &Session{store: environmentStorage{base: st, id: "b"}, selected: "thread", attachments: []proto.Attachment{{ID: "four"}}}
	other.saveAttachmentDraft()
	st.Close()
	reopened := openFileStorage(p)
	defer reopened.Close()
	read := func(id string) map[string][]proto.Attachment {
		return storedValue[map[string][]proto.Attachment](environmentStorage{base: reopened, id: id}, "attachmentDrafts", nil)
	}
	a, b := read("a"), read("b")
	if len(a) != 2 || len(a["new"]) != 1 || a["new"][0].ID != "three" {
		t.Fatalf("unexpected drafts after side chat cleared: %v", a)
	}
	if files := a["thread"]; len(files) != 2 || files[0].ID != "one" || files[1].ID != "late" {
		t.Fatalf("original thread lost its draft or late upload: %v", files)
	}
	if len(b) != 1 || len(b["thread"]) != 1 || b["thread"][0].ID != "four" {
		t.Fatalf("other environment's draft changed: %v", b)
	}
}
