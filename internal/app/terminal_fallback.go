package app

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
)

const (
	termFontSize = float32(12)
	termLineH    = float32(16)
	termCharW    = float32(7.2)
	termBg       = uint32(0x0d1512)
	termFg       = uint32(0xd6e2db)
	termCursor   = uint32(0x8af1ac)
)

// fallbackTerminal is the terminal used on the web and on phones, where
// the desktop libghostty-vt library is unavailable. It keeps a VT screen
// parsed on the client over the environment's terminal WebSocket and draws
// it as monospace text with a key bar; on touch screens an invisible text
// field over the screen brings up the soft keyboard directly.
type fallbackTerminal struct {
	conn       *terminalConn
	invalidate func()

	mu         sync.Mutex
	vt         *vtScreen
	cols, rows int
	closed     bool
	notified   bool
	done       chan struct{}

	out chan string

	// input is edited on the main thread through the keyboard sink.
	input string
	// inputFocused remembers that the phone keyboard was up, so a tap on a
	// key bar button hands the focus back and keeps it up.
	inputFocused bool
	refocusInput bool
}

func newFallbackTerminal(conn *terminalConn, invalidate func()) *fallbackTerminal {
	if invalidate == nil {
		invalidate = func() {}
	}
	t := &fallbackTerminal{
		conn: conn, invalidate: invalidate,
		vt: newVTScreen(80, 24), cols: 80, rows: 24,
		done: make(chan struct{}), out: make(chan string, 512),
	}
	t.vt.reply = func(v string) { t.send(v) }
	go t.writer()
	go t.reader()
	return t
}

func (t *fallbackTerminal) reader() {
	buf := make([]byte, 32*1024)
	for {
		n, err := t.conn.Read(buf)
		if n > 0 {
			t.mu.Lock()
			t.vt.write(buf[:n])
			t.mu.Unlock()
			t.wake()
		}
		if err != nil {
			close(t.done)
			t.wake()
			return
		}
	}
}

// wake asks for a frame once until the view has taken a snapshot, so a
// burst of output does not queue a rebuild for every chunk.
func (t *fallbackTerminal) wake() {
	t.mu.Lock()
	if t.notified {
		t.mu.Unlock()
		return
	}
	t.notified = true
	t.mu.Unlock()
	t.invalidate()
}

func (t *fallbackTerminal) writer() {
	for {
		select {
		case <-t.done:
			return
		case data := <-t.out:
			if data == "" {
				continue
			}
			_, _ = t.conn.Write([]byte(data))
		}
	}
}

// send queues bytes for the shell without blocking the UI thread.
func (t *fallbackTerminal) send(data string) {
	if data == "" {
		return
	}
	select {
	case t.out <- data:
	case <-t.done:
	default:
		go func() {
			select {
			case t.out <- data:
			case <-t.done:
			}
		}()
	}
}

func (t *fallbackTerminal) Done() <-chan struct{} { return t.done }

func (t *fallbackTerminal) Close() error {
	t.mu.Lock()
	first := !t.closed
	t.closed = true
	t.mu.Unlock()
	if first {
		_ = t.conn.Close()
	}
	return nil
}

// resize tells the emulator and the shell the new grid size.
func (t *fallbackTerminal) resize(cols, rows int) {
	if cols < 20 {
		cols = 20
	}
	if rows < 4 {
		rows = 4
	}
	t.mu.Lock()
	if cols == t.cols && rows == t.rows {
		t.mu.Unlock()
		return
	}
	t.cols, t.rows = cols, rows
	t.vt.resize(cols, rows)
	t.mu.Unlock()
	cols, rows = t.cols, t.rows
	go func() { _ = t.conn.Resize(cols, rows) }()
}

func (t *fallbackTerminal) snapshot() (lines [][]vtCell, cx, cy int, cursor, appCursor bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.notified = false
	return t.vt.snapshot()
}

func (t *fallbackTerminal) cursorAllowed() bool { return true }

// view draws the emulated screen and a row of common keys for touch
// screens. On touch screens a transparent text field fills the screen and
// takes the phone keyboard directly, with no separate input box. On the
// web the screen itself takes the physical keyboard.
func (t *fallbackTerminal) view(c *ui.Context) ui.Element {
	inputWasFocused := t.inputFocused
	root := ui.Column(c).FillWidth().Grow(1).Gap(6)
	w, h := root.Bounds().W, root.Bounds().H
	if w <= 0 || h <= 0 {
		sw, sh := c.Size()
		if compact(c) {
			sh -= 57 // the phone surface header
		} else {
			sh -= 72 // the right panel header
		}
		w, h = sw-40, sh-30
	}
	const panelPad = 16
	keyH := controlMinHeight(c)
	innerW := max(float32(80), w-16-panelPad)
	innerH := max(float32(48), h-14-keyH-6-panelPad)
	cols := min(240, max(20, int(innerW/termCharW)))
	rows := min(120, max(4, int(innerH/termLineH)))
	t.resize(cols, rows)

	lines, cx, cy, cursor, appCursor := t.snapshot()
	for len(lines) < rows {
		lines = append(lines, blankVTLine(cols))
	}

	root.Children(func() {
		if t.input != "" {
			data := t.input
			t.input = ""
			t.send(data)
		}
		ui.Box(c).Grow(1).FillWidth().Children(func() {
			panel := ui.Box(c).Grow(1).FillWidth().Clip().Radius(8).
				Background(vtUIColor(termBg)).Padding(8).Focusable().AutoFocus().KeepFocus()
			panel.HandleInput(func(ev ui.InputEvent) bool {
				switch ev.Kind {
				case ui.InputText:
					t.send(ev.Text)
					return true
				case ui.InputKeyDown:
					if seq, ok := terminalKeySequence(ev.Key, ev.Mods, appCursor); ok {
						t.send(seq)
						return true
					}
				}
				return false
			})
			panel.Children(func() {
				ui.Column(c).FillWidth().Gap(0).Children(func() {
					for y := 0; y < rows; y++ {
						line := lines[y]
						ui.Row(c).Height(termLineH).AlignItems(ui.Center).Children(func() {
							x := 0
							for x < cols && x < len(line) {
								if line[x].r == 0 {
									x++
									continue
								}
								st := line[x].style
								fg, bg := st.fg, st.bg
								cursorHere := cursor && y == cy && x == cx
								if cursorHere {
									fg, bg = termBg, termCursor
								} else {
									if fg == 0 {
										fg = termFg
									}
									if bg == 0 {
										bg = termBg
									}
									if st.inverse {
										fg, bg = bg, fg
									}
								}
								var glyph strings.Builder
								glyph.WriteRune(line[x].r)
								spanCells := vtRuneWidth(line[x].r)
								j := x + 1
								if !cursorHere {
									for j < cols && j < len(line) {
										if cursor && y == cy && j == cx {
											break
										}
										c2 := line[j]
										if c2.r == 0 {
											j++
											continue
										}
										s2 := c2.style
										f2, b2 := s2.fg, s2.bg
										if f2 == 0 {
											f2 = termFg
										}
										if b2 == 0 {
											b2 = termBg
										}
										if s2.inverse {
											f2, b2 = b2, f2
										}
										if f2 != fg || b2 != bg || s2.bold != st.bold || s2.underline != st.underline {
											break
										}
										glyph.WriteRune(c2.r)
										spanCells += vtRuneWidth(c2.r)
										j++
									}
								}
								text := glyph.String()
								if text != "" {
									// Text layout trims spaces at the edge of a span, which
									// would close up colored prompts and columns; a
									// no-break space keeps the cell width.
									shown := strings.ReplaceAll(text, " ", "\u00a0")
									if bg != termBg {
										width := termCharW * float32(spanCells)
										if cursorHere {
											width = termCharW
										}
										ui.Box(c).Height(termLineH).Width(width).Background(vtUIColor(bg)).Children(func() {
											ui.Text(c, shown).Font("monospace").FontSize(termFontSize).
												FixedLineHeight(termLineH).TextColor(vtUIColor(fg))
										})
									} else {
										e := ui.Text(c, shown).Font("monospace").FontSize(termFontSize).
											FixedLineHeight(termLineH).TextColor(vtUIColor(fg))
										if st.bold && !cursorHere {
											e.FontWeight(600)
										}
										_ = e
									}
								}
								x = j
							}
						})
					}
				})
			})

			// On a touch screen an invisible text field fills the terminal
			// itself: tapping the screen focuses it and raises the keyboard,
			// and keyboard input goes straight to the shell. It stays in the
			// same wrapper as the screen so it does not take a row of its own.
			if touch(c) {
				input := ui.TextInput(c, &t.input).Label(i18n.T("Terminal input")).
					Padding(0).BorderWidth(0).Background(ui.Color{}).FocusRing(false).
					Password().Autocorrect(false).Capitalize(ui.CapitalizeNone).Opacity(0).
					Absolute().Left(0).Top(0).Right(0).Bottom(0)
				if t.refocusInput {
					input.Focus()
				}
				input.OnTextKey(func(k ui.TextKey) bool {
					if seq, ok := terminalKeySequence(k.Key, k.Mods, appCursor); ok {
						// Text committed before the key has not been flushed by
						// the view yet; send it first so the shell sees what the
						// user typed before Enter or Backspace.
						if text := k.Text(); text != "" {
							t.send(text)
						}
						t.send(seq)
						k.SetText("")
						return true
					}
					return false
				})
				restore := t.refocusInput
				t.refocusInput = false
				t.inputFocused = input.Focused() || restore
			} else {
				t.refocusInput = false
				t.inputFocused = false
			}
		})

		// Key bar for touch screens and for keys a soft keyboard lacks.
		keys := []struct {
			label string
			seq   string
		}{
			{"Esc", "\x1b"},
			{"Tab", "\t"},
			{"^C", "\x03"},
			{"↑", "\x1b[A"},
			{"↓", "\x1b[B"},
			{"←", "\x1b[D"},
			{"→", "\x1b[C"},
		}
		keyBar := ui.ScrollHorizontal(c).FillWidth().Gap(4)
		keyBar.Children(func() {
			for _, k := range keys {
				k := k
				label := k.label
				toolbarButton(c, "").Label(label).MinHeight(keyH).Padding(4, 10).
					Children(func() {
						ui.Text(c, label).FontSize(12).SingleLine()
					}).OnClick(func() {
					if inputWasFocused {
						t.refocusInput = true
					}
					t.send(k.seq)
				}).KeepFocus()
			}
		})

	})
	return root
}

func vtUIColor(v uint32) ui.Color {
	return ui.RGB(uint8(v>>16), uint8(v>>8), uint8(v))
}
