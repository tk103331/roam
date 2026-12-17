package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
)

func vtTrim(lines [][]vtCell) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		var b strings.Builder
		for _, c := range line {
			if c.r == 0 {
				continue
			}
			b.WriteRune(c.r)
		}
		out[i] = strings.TrimRight(b.String(), " ")
	}
	return out
}

func TestVTScreenTextCursorAndStyle(t *testing.T) {
	s := newVTScreen(20, 4)
	s.write([]byte("hello\r\n"))
	lines, cx, cy, cursor, _ := s.snapshot()
	if got := vtTrim(lines); got[0] != "hello" || got[1] != "" {
		t.Fatalf("lines = %q", got)
	}
	if cy != 1 || cx != 0 || !cursor {
		t.Fatalf("cursor = (%d,%d) shown=%v", cx, cy, cursor)
	}
	s.write([]byte("ab\bc\tX"))
	lines, cx, cy, _, _ = s.snapshot()
	if got := vtTrim(lines); got[1] != "ac      X" {
		t.Fatalf("line after editing = %q", got[1])
	}
	if cy != 1 || cx != 9 {
		t.Fatalf("cursor after tab = (%d,%d)", cx, cy)
	}
	s.write([]byte("\x1b[31mR\x1b[1;4mB\x1b[0m"))
	lines, _, _, _, _ = s.snapshot()
	r, b := lines[1][9], lines[1][10]
	if r.r != 'R' || r.style.fg != vtPalette[1] || r.style.bold {
		t.Fatalf("red cell = %+v", r)
	}
	if b.r != 'B' || b.style.fg != vtPalette[1] || !b.style.bold || !b.style.underline {
		t.Fatalf("bold underlined cell = %+v", b)
	}
}

func TestVTScreenScrollEraseAlternateScreenAndWide(t *testing.T) {
	s := newVTScreen(10, 3)
	s.write([]byte("1\r\n2\r\n3\r\n4"))
	lines, cx, cy, _, _ := s.snapshot()
	_ = cx
	if got := vtTrim(lines); got[0] != "2" || got[1] != "3" || got[2] != "4" {
		t.Fatalf("scrolled lines = %q", got)
	}
	if len(s.hist) != 1 || vtTrim(s.hist)[0] != "1" {
		t.Fatalf("history = %q", vtTrim(s.hist))
	}
	if cy != 2 {
		t.Fatalf("cursor row = %d", cy)
	}

	s.write([]byte("\x1b[?1049h"))
	lines, _, _, _, _ = s.snapshot()
	if got := vtTrim(lines); got[0] != "" {
		t.Fatalf("alternate screen not blank: %q", got)
	}
	s.write([]byte("\x1b[2;1Halt"))
	lines, _, _, _, _ = s.snapshot()
	if got := vtTrim(lines); got[1] != "alt" {
		t.Fatalf("alternate screen = %q", got)
	}
	s.write([]byte("\x1b[?1049l"))
	lines, _, _, _, _ = s.snapshot()
	if got := vtTrim(lines); got[0] != "2" || got[1] != "3" || got[2] != "4" {
		t.Fatalf("main screen not restored: %q", got)
	}

	var replies []string
	s.reply = func(v string) { replies = append(replies, v) }
	s.write([]byte("\x1b[2J\x1b[H\x1b[6n\x1b[5n"))
	if len(replies) != 2 || replies[0] != "\x1b[1;1R" || replies[1] != "\x1b[0n" {
		t.Fatalf("replies = %q", replies)
	}

	s.write([]byte("中a"))
	lines, cx, _, _, _ = s.snapshot()
	if lines[0][0].r != '中' || lines[0][1].r != 0 || lines[0][2].r != 'a' {
		t.Fatalf("wide cells = %+v", lines[0][:4])
	}
	if cx != 3 {
		t.Fatalf("cursor after wide rune = %d", cx)
	}
	s.resize(12, 4)
	lines, _, _, _, _ = s.snapshot()
	if got := vtTrim(lines); got[0] != "中a" || len(lines) != 4 || len(lines[0]) != 12 {
		t.Fatalf("after resize lines=%q size=%dx%d", got, len(lines[0]), len(lines))
	}
}

func TestTerminalKeySequenceMapping(t *testing.T) {
	cases := []struct {
		key   ui.Key
		mods  ui.Modifiers
		app   bool
		want  string
		valid bool
	}{
		{ui.KeyEnter, 0, false, "\r", true},
		{ui.KeyBackspace, 0, false, "\x7f", true},
		{ui.KeyEscape, 0, false, "\x1b", true},
		{ui.KeyTab, 0, false, "\t", true},
		{ui.KeyTab, ui.Shift, false, "\x1b[Z", true},
		{ui.KeyUp, 0, false, "\x1b[A", true},
		{ui.KeyUp, 0, true, "\x1bOA", true},
		{ui.KeyC, ui.Ctrl, false, "\x03", true},
		{ui.KeyD, ui.Ctrl, false, "\x04", true},
		{ui.KeySpace, 0, false, "", false},
		{ui.KeyA, 0, false, "", false},
	}
	for _, tc := range cases {
		got, ok := terminalKeySequence(tc.key, tc.mods, tc.app)
		if ok != tc.valid || got != tc.want {
			t.Fatalf("terminalKeySequence(%v,%v,%v) = %q,%v want %q,%v", tc.key, tc.mods, tc.app, got, ok, tc.want, tc.valid)
		}
	}
}

// TestFallbackTerminalOverWebSocket drives the client terminal used on the
// web and on phones against a real terminal WebSocket: output frames fill
// the VT screen, the view draws it, the key bar and input line send input,
// and the view reports its grid size to the shell.
func TestFallbackTerminalOverWebSocket(t *testing.T) {
	inputs := make(chan string, 32)
	resizes := make(chan [2]int, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"type":"output","data":"hello\r\n$ "}`))
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var msg struct {
				Type       string `json:"type"`
				Data       string `json:"data"`
				Cols, Rows int
			}
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "input":
				inputs <- msg.Data
			case "resize":
				resizes <- [2]int{msg.Cols, msg.Rows}
			}
		}
	}))
	defer server.Close()

	oldDial := terminalDialTimeout
	terminalDialTimeout = 60 * time.Millisecond
	t.Cleanup(func() { terminalDialTimeout = oldDial })
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	term := newFallbackTerminal(&terminalConn{url: wsURL}, func() {})
	defer term.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		lines, _, _, _, _ := term.snapshot()
		if got := vtTrim(lines); len(got) > 0 && strings.HasPrefix(got[0], "hello") {
			break
		}
		if time.Now().After(deadline) {
			lines, _, _, _, _ := term.snapshot()
			t.Fatalf("terminal output did not arrive: %q", vtTrim(lines))
		}
		time.Sleep(10 * time.Millisecond)
	}

	// The handshake timeout must not close the established connection.
	time.Sleep(160 * time.Millisecond)
	select {
	case <-term.Done():
		t.Fatal("the terminal closed after the handshake timeout")
	default:
	}

	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { term.view(c) })
	}, 390, 760)
	tester.SetPreferences(ui.Preferences{Pointer: ui.PointerCoarse})
	tester.Frame()

	select {
	case r := <-resizes:
		if r[0] < 20 || r[1] < 4 {
			t.Fatalf("resize sent unsupported grid %v", r)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the view did not tell the shell its size")
	}

	drawn := false
	for _, text := range tester.Texts() {
		if strings.Contains(text, "hello") {
			drawn = true
		}
	}
	if !drawn {
		t.Fatalf("the terminal screen did not draw the shell output: %v", tester.Texts())
	}
	if tester.HasText(i18n.T("Type into the terminal…")) {
		t.Fatal("the terminal still shows a separate input box")
	}
	if input, ok := tester.Access(i18n.T("Terminal input")); !ok || input.Bounds.H < 200 {
		t.Fatalf("the touch keyboard sink does not cover the terminal screen: %+v", input.Bounds)
	}

	// The screen takes the physical keyboard when it appears: typing goes
	// to the shell, and arrows become the cursor keys a full-screen tool
	// reads.
	tester.Type("echo hi")
	tester.Frame()
	select {
	case got := <-inputs:
		if got != "echo hi" {
			t.Fatalf("keyboard text sent %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("keyboard text was not sent to the shell")
	}
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	select {
	case got := <-inputs:
		if got != "\x1b[A" {
			t.Fatalf("arrow key sent %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("arrow key was not sent to the shell")
	}

	if err := tester.Click("Esc"); err != nil {
		t.Fatalf("press the Esc key chip: %v", err)
	}
	select {
	case got := <-inputs:
		if got != "\x1b" {
			t.Fatalf("Esc chip sent %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Esc chip sent nothing")
	}

	tester.ClickAt(100, 150)
	tester.Frame()
	if !tester.Focused(i18n.T("Terminal input")) {
		t.Fatal("tapping the terminal screen did not focus the touch keyboard sink")
	}
	tester.Type("ls")
	tester.Frame()
	select {
	case got := <-inputs:
		if got != "ls" {
			t.Fatalf("typed text sent %q, want ls", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("typed text was not sent to the shell")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	select {
	case got := <-inputs:
		if got != "\r" {
			t.Fatalf("Enter sent %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Enter was not sent to the shell")
	}

	// The field is emptied after every send, so a second command types
	// cleanly as well.
	if err := tester.Click(i18n.T("Terminal input")); err != nil {
		t.Fatalf("focus the terminal input again: %v", err)
	}
	tester.Type("pwd")
	tester.Frame()
	select {
	case got := <-inputs:
		if got != "pwd" {
			t.Fatalf("second typed command sent %q, want pwd", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second typed command was not sent to the shell")
	}

	// Tapping a key chip while typing keeps the field focused, so the
	// soft keyboard stays up on a phone.
	if !tester.Focused(i18n.T("Terminal input")) {
		t.Fatal("the input was not focused before tapping a key chip")
	}
	if err := tester.Click("Esc"); err != nil {
		t.Fatalf("press Esc while the input is focused: %v", err)
	}
	tester.Frame()
	if !tester.Focused(i18n.T("Terminal input")) {
		t.Fatal("the input lost focus after tapping a key chip")
	}
	select {
	case got := <-inputs:
		if got != "\x1b" {
			t.Fatalf("Esc after typing sent %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Esc after typing sent nothing")
	}
}
