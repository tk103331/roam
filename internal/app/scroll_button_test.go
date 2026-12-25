package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

// TestConversationJumpToLatestButton checks the floating button over the
// message stream: hidden at the end, shown after scrolling up, sized for
// touch, and returning the list to its end and FollowEnd when pressed.
func TestConversationJumpToLatestButton(t *testing.T) {
	s := &Session{}
	base := time.Now()
	for i := 0; i < 18; i++ {
		run := fmt.Sprintf("run-%d", i)
		s.messages = append(s.messages,
			proto.Message{ID: fmt.Sprintf("u-%d", i), RunID: run, Role: proto.RoleUser, Kind: proto.KindText,
				Content: fmt.Sprintf("Question %d: how does the long conversation scroll work?", i), CreatedAt: base.Add(time.Duration(i) * time.Minute)},
			proto.Message{ID: fmt.Sprintf("a-%d", i), RunID: run, Role: proto.RoleAssistant, Kind: proto.KindText,
				Content: fmt.Sprintf("Answer %d: the transcript keeps its place and offers a way back to the latest message.", i), CreatedAt: base.Add(time.Duration(i)*time.Minute + time.Second)},
		)
	}
	tt := ui.NewTester(func(c *ui.Context) { s.threadPane(c) }, 390, 640)
	tt.SetPreferences(ui.Preferences{Pointer: ui.PointerCoarse, NoHover: true})
	tt.Frame()
	for i := 0; i < 8 && !s.transcriptList.AtEnd(); i++ {
		tt.Frame()
	}
	if !s.transcriptList.AtEnd() {
		t.Fatal("a new conversation did not start at its end")
	}
	if _, ok := tt.Access(i18n.T("Jump to latest")); ok {
		t.Fatal("the jump button shows while already at the latest message")
	}

	s.transcriptList.ScrollTo(0, ui.Start)
	for i := 0; i < 8; i++ {
		tt.Frame()
	}
	if s.transcriptList.AtEnd() {
		t.Fatal("the list did not scroll away from its end")
	}
	button, ok := tt.Access(i18n.T("Jump to latest"))
	if !ok {
		t.Fatalf("scrolling up did not show the jump button: %v", tt.Texts())
	}
	if button.Bounds.W < 44 || button.Bounds.H < 44 {
		t.Fatalf("the jump button is too small to tap: %+v", button.Bounds)
	}
	if button.Bounds.X+button.Bounds.W/2 != 390/2 {
		t.Fatalf("the jump button is not centered in the transcript: %+v", button.Bounds)
	}
	if button.Bounds.X < 0 || button.Bounds.Y < 0 || button.Bounds.X+button.Bounds.W > 390 || button.Bounds.Y+button.Bounds.H > 640 {
		t.Fatalf("the jump button is outside the window: %+v", button.Bounds)
	}

	if err := tt.Click(i18n.T("Jump to latest")); err != nil {
		t.Fatalf("click jump button: %v", err)
	}
	for i := 0; i < 8; i++ {
		tt.Frame()
	}
	if !s.transcriptList.AtEnd() {
		t.Fatal("the jump button did not return the list to its end")
	}
	if _, ok := tt.Access(i18n.T("Jump to latest")); ok {
		t.Fatal("the jump button stays after returning to the latest message")
	}
}
