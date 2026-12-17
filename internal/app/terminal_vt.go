package app

import (
	"fmt"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// vtScreen is a small VT100/xterm screen used by the web and phone
// terminals, where the desktop libghostty-vt library is unavailable. It
// understands the cursor motion, erasing, scroll regions, alternate
// screen, SGR colors and device queries that shells and full-screen tools
// send; the desktop keeps the ghostty-backed terminal.
type vtScreen struct {
	cols, rows  int
	lines       [][]vtCell
	hist        [][]vtCell
	cx, cy      int
	top, bottom int
	wrap        bool
	pendingWrap bool
	style       vtStyle
	alt         bool
	mainLines   [][]vtCell
	mainX       int
	mainY       int
	savedX      int
	savedY      int
	savedStyle  vtStyle
	appCursor   bool
	cursorShown bool
	reply       func(string)

	state   vtParserState
	params  []int
	cur     int
	haveCur bool
	prefix  byte
	oscEsc  bool
	utf8    []byte
	maxHist int
}

type vtStyle struct {
	fg, bg    uint32
	bold      bool
	underline bool
	inverse   bool
}

type vtCell struct {
	r     rune
	style vtStyle
}

type vtParserState uint8

const (
	vtGround vtParserState = iota
	vtEsc
	vtCSI
	vtOSC
	vtCharset
)

const vtMaxHistory = 2000

func newVTScreen(cols, rows int) *vtScreen {
	if cols < 2 {
		cols = 80
	}
	if rows < 2 {
		rows = 24
	}
	s := &vtScreen{cols: cols, rows: rows, wrap: true, cursorShown: true, maxHist: vtMaxHistory}
	s.lines = blankVTLines(cols, rows)
	s.top, s.bottom = 0, rows-1
	return s
}

func blankVTLines(cols, rows int) [][]vtCell {
	lines := make([][]vtCell, rows)
	for y := range lines {
		lines[y] = blankVTLine(cols)
	}
	return lines
}

func blankVTLine(cols int) []vtCell {
	line := make([]vtCell, cols)
	for x := range line {
		line[x] = vtCell{r: ' '}
	}
	return line
}

// snapshot copies the visible screen for the view to draw.
func (s *vtScreen) snapshot() (lines [][]vtCell, cx, cy int, cursor, appCursor bool) {
	lines = make([][]vtCell, s.rows)
	for y := 0; y < s.rows; y++ {
		row := make([]vtCell, s.cols)
		copy(row, s.lines[y])
		lines[y] = row
	}
	return lines, s.cx, s.cy, s.cursorShown, s.appCursor
}

func (s *vtScreen) size() (int, int) { return s.cols, s.rows }

// resize changes the screen grid, keeping the top-left content and
// clamping the cursor.
func (s *vtScreen) resize(cols, rows int) {
	if cols < 2 || rows < 2 || (cols == s.cols && rows == s.rows) {
		return
	}
	lines := make([][]vtCell, rows)
	for y := 0; y < rows; y++ {
		line := blankVTLine(cols)
		if y < len(s.lines) {
			copy(line, s.lines[y])
		}
		lines[y] = line
	}
	s.lines = lines
	s.cols, s.rows = cols, rows
	s.top, s.bottom = 0, rows-1
	s.cx = min(max(s.cx, 0), cols-1)
	s.cy = min(max(s.cy, 0), rows-1)
	s.pendingWrap = false
	if s.alt {
		if len(s.mainLines) > 0 {
			main := make([][]vtCell, rows)
			for y := 0; y < rows; y++ {
				line := blankVTLine(cols)
				if y < len(s.mainLines) {
					copy(line, s.mainLines[y])
				}
				main[y] = line
			}
			s.mainLines = main
		}
	} else {
		s.mainLines = s.lines
	}
}

func (s *vtScreen) write(p []byte) {
	for _, b := range p {
		s.feed(b)
	}
}

func (s *vtScreen) feed(b byte) {
	if s.state == vtGround {
		if b == 0x1b {
			s.state = vtEsc
			s.utf8 = s.utf8[:0]
			return
		}
		if b < 0x20 || b == 0x7f {
			s.utf8 = s.utf8[:0]
			s.control(b)
			return
		}
		if b < 0x80 {
			s.utf8 = s.utf8[:0]
			s.print(rune(b))
			return
		}
		s.utf8 = append(s.utf8, b)
		if !utf8.FullRune(s.utf8) {
			return
		}
		r, size := utf8.DecodeRune(s.utf8)
		if r == utf8.RuneError && size <= 1 {
			s.utf8 = s.utf8[:0]
			return
		}
		s.utf8 = append(s.utf8[:0], s.utf8[size:]...)
		s.print(r)
		return
	}
	switch s.state {
	case vtEsc:
		s.escape(b)
	case vtCSI:
		s.csiByte(b)
	case vtOSC:
		if b == 0x07 {
			s.state = vtGround
		} else if s.oscEsc && b == '\\' {
			s.state = vtGround
		}
		s.oscEsc = b == 0x1b
	case vtCharset:
		s.state = vtGround
	}
}

func (s *vtScreen) control(b byte) {
	switch b {
	case '\b':
		if s.cx > 0 {
			s.cx--
		}
		s.pendingWrap = false
	case '\t':
		s.cx = min(s.cols-1, (s.cx/8+1)*8)
		s.pendingWrap = false
	case '\n', '\v', '\f':
		s.lineFeed()
		s.pendingWrap = false
	case '\r':
		s.cx = 0
		s.pendingWrap = false
	}
}

func (s *vtScreen) escape(b byte) {
	s.state = vtGround
	switch b {
	case '[':
		s.state = vtCSI
		s.params = s.params[:0]
		s.cur, s.haveCur, s.prefix = 0, false, 0
	case ']':
		s.state = vtOSC
		s.oscEsc = false
	case '(', ')', '*', '+':
		s.state = vtCharset
	case '7':
		s.saveCursor()
	case '8':
		s.restoreCursor()
	case 'D':
		s.lineFeed()
	case 'M':
		s.reverseIndex()
	case 'E':
		s.cx = 0
		s.lineFeed()
	case 'c':
		s.reset()
	case 'N', 'O':
		// single shift, ignored
	}
}

func (s *vtScreen) saveCursor() {
	s.savedX, s.savedY, s.savedStyle = s.cx, s.cy, s.style
}

func (s *vtScreen) restoreCursor() {
	s.cx = min(max(s.savedX, 0), s.cols-1)
	s.cy = min(max(s.savedY, 0), s.rows-1)
	s.style = s.savedStyle
	s.pendingWrap = false
}

func (s *vtScreen) reset() {
	s.lines = blankVTLines(s.cols, s.rows)
	s.alt = false
	s.mainLines = nil
	s.cx, s.cy = 0, 0
	s.style = vtStyle{}
	s.top, s.bottom = 0, s.rows-1
	s.wrap = true
	s.pendingWrap = false
	s.cursorShown = true
	s.appCursor = false
}

func (s *vtScreen) csiByte(b byte) {
	if b < 0x20 {
		s.control(b)
		return
	}
	switch {
	case b >= '0' && b <= '9':
		s.cur = s.cur*10 + int(b-'0')
		s.haveCur = true
	case b == ';' || b == ':':
		s.params = append(s.params, s.cur)
		s.cur, s.haveCur = 0, false
	case (b == '?' || b == '>' || b == '!') && len(s.params) == 0 && !s.haveCur:
		s.prefix = b
	case b >= 0x40 && b <= 0x7e:
		if s.haveCur || len(s.params) > 0 {
			s.params = append(s.params, s.cur)
		} else {
			s.params = append(s.params, 0)
		}
		s.state = vtGround
		s.csiDispatch(b)
	case b == ' ' || (b >= 0x30 && b <= 0x3f):
		// intermediate bytes; ignore
	default:
		s.state = vtGround
	}
}

func (s *vtScreen) param(i, def int) int {
	if i < len(s.params) && s.params[i] != 0 {
		return s.params[i]
	}
	return def
}

func (s *vtScreen) csiDispatch(final byte) {
	switch final {
	case 'A':
		s.cy = max(s.top, s.cy-s.param(0, 1))
		s.pendingWrap = false
	case 'B':
		s.cy = min(s.bottom, s.cy+s.param(0, 1))
		s.pendingWrap = false
	case 'C':
		s.cx = min(s.cols-1, s.cx+s.param(0, 1))
		s.pendingWrap = false
	case 'D':
		s.cx = max(0, s.cx-s.param(0, 1))
		s.pendingWrap = false
	case 'E':
		s.cy = min(s.bottom, s.cy+s.param(0, 1))
		s.cx = 0
		s.pendingWrap = false
	case 'F':
		s.cy = max(s.top, s.cy-s.param(0, 1))
		s.cx = 0
		s.pendingWrap = false
	case 'G', '`':
		s.cx = min(max(s.param(0, 1)-1, 0), s.cols-1)
		s.pendingWrap = false
	case 'd':
		s.cy = min(max(s.param(0, 1)-1, 0), s.rows-1)
		s.pendingWrap = false
	case 'H', 'f':
		s.cy = min(max(s.param(0, 1)-1, 0), s.rows-1)
		s.cx = min(max(s.param(1, 1)-1, 0), s.cols-1)
		s.pendingWrap = false
	case 'J':
		s.eraseDisplay(s.param(0, 0))
	case 'K':
		s.eraseLine(s.param(0, 0))
	case 'L':
		s.insertLines(s.param(0, 1))
	case 'M':
		s.deleteLines(s.param(0, 1))
	case 'P':
		s.deleteChars(s.param(0, 1))
	case '@':
		s.insertChars(s.param(0, 1))
	case 'X':
		s.eraseChars(s.param(0, 1))
	case 'S':
		s.scrollUp(s.param(0, 1))
	case 'T':
		s.scrollDown(s.param(0, 1))
	case 'm':
		s.sgr()
	case 'h':
		s.setMode(true)
	case 'l':
		s.setMode(false)
	case 'r':
		top := s.param(0, 1) - 1
		bottom := s.param(1, s.rows) - 1
		if top < 0 {
			top = 0
		}
		if bottom >= s.rows {
			bottom = s.rows - 1
		}
		if top <= bottom {
			s.top, s.bottom = top, bottom
		}
		s.cx, s.cy = 0, 0
		s.pendingWrap = false
	case 's':
		s.saveCursor()
	case 'u':
		s.restoreCursor()
	case 'n':
		switch s.param(0, 0) {
		case 5:
			s.sendReply("\x1b[0n")
		case 6:
			s.sendReply(fmt.Sprintf("\x1b[%d;%dR", s.cy+1, s.cx+1))
		}
	case 'c':
		if s.prefix == '>' {
			s.sendReply("\x1b[>0;1;0c")
		} else {
			s.sendReply("\x1b[?1;2c")
		}
	}
}

func (s *vtScreen) sendReply(v string) {
	if s.reply != nil && v != "" {
		s.reply(v)
	}
}

func (s *vtScreen) setMode(on bool) {
	for _, p := range s.params {
		if s.prefix == '?' {
			switch p {
			case 25:
				s.cursorShown = on
			case 7:
				s.wrap = on
			case 1:
				s.appCursor = on
			case 47, 1047, 1049:
				s.setAltScreen(on, p == 1049)
			}
		}
	}
}

func (s *vtScreen) setAltScreen(on bool, saveCursor bool) {
	if on == s.alt {
		return
	}
	if on {
		if saveCursor {
			s.saveCursor()
		}
		s.mainLines, s.mainX, s.mainY = s.lines, s.cx, s.cy
		s.lines = blankVTLines(s.cols, s.rows)
		s.cx, s.cy = 0, 0
		s.top, s.bottom = 0, s.rows-1
		s.alt = true
		return
	}
	if s.mainLines != nil && len(s.mainLines) == s.rows {
		s.lines = s.mainLines
		s.cx, s.cy = min(max(s.mainX, 0), s.cols-1), min(max(s.mainY, 0), s.rows-1)
	} else {
		s.lines = blankVTLines(s.cols, s.rows)
		s.cx, s.cy = 0, 0
	}
	s.mainLines = nil
	s.alt = false
	s.top, s.bottom = 0, s.rows-1
	s.pendingWrap = false
}

func (s *vtScreen) eraseDisplay(mode int) {
	switch mode {
	case 0:
		s.eraseLine(0)
		for y := s.cy + 1; y < s.rows; y++ {
			s.lines[y] = blankVTLine(s.cols)
		}
	case 1:
		s.eraseLine(1)
		for y := 0; y < s.cy; y++ {
			s.lines[y] = blankVTLine(s.cols)
		}
	case 2, 3:
		for y := 0; y < s.rows; y++ {
			s.lines[y] = blankVTLine(s.cols)
		}
	}
}

func (s *vtScreen) eraseLine(mode int) {
	line := s.lines[s.cy]
	switch mode {
	case 0:
		for x := s.cx; x < s.cols; x++ {
			line[x] = vtCell{r: ' '}
		}
	case 1:
		for x := 0; x <= s.cx && x < s.cols; x++ {
			line[x] = vtCell{r: ' '}
		}
	case 2:
		for x := 0; x < s.cols; x++ {
			line[x] = vtCell{r: ' '}
		}
	}
}

func (s *vtScreen) eraseChars(n int) {
	line := s.lines[s.cy]
	for x := s.cx; x < min(s.cols, s.cx+n); x++ {
		line[x] = vtCell{r: ' '}
	}
}

func (s *vtScreen) scrollUp(n int) {
	if n <= 0 {
		n = 1
	}
	if s.top < 0 || s.bottom >= s.rows || s.top >= s.bottom {
		return
	}
	for i := 0; i < n; i++ {
		if s.top == 0 && !s.alt {
			row := make([]vtCell, s.cols)
			copy(row, s.lines[0])
			s.hist = append(s.hist, row)
			if len(s.hist) > s.maxHist {
				s.hist = append(s.hist[:0], s.hist[len(s.hist)-s.maxHist:]...)
			}
		}
		copy(s.lines[s.top:s.bottom], s.lines[s.top+1:s.bottom+1])
		s.lines[s.bottom] = blankVTLine(s.cols)
	}
}

func (s *vtScreen) scrollDown(n int) {
	if n <= 0 {
		n = 1
	}
	if s.top < 0 || s.bottom >= s.rows || s.top >= s.bottom {
		return
	}
	for i := 0; i < n; i++ {
		copy(s.lines[s.top+1:s.bottom+1], s.lines[s.top:s.bottom])
		s.lines[s.top] = blankVTLine(s.cols)
	}
}

func (s *vtScreen) insertLines(n int) {
	if s.cy < s.top || s.cy > s.bottom {
		return
	}
	for i := 0; i < n; i++ {
		copy(s.lines[s.cy+1:s.bottom+1], s.lines[s.cy:s.bottom])
		s.lines[s.cy] = blankVTLine(s.cols)
	}
	s.cx = 0
}

func (s *vtScreen) deleteLines(n int) {
	if s.cy < s.top || s.cy > s.bottom {
		return
	}
	for i := 0; i < n; i++ {
		copy(s.lines[s.cy:s.bottom], s.lines[s.cy+1:s.bottom+1])
		s.lines[s.bottom] = blankVTLine(s.cols)
	}
	s.cx = 0
}

func (s *vtScreen) insertChars(n int) {
	line := s.lines[s.cy]
	if n <= 0 {
		return
	}
	for x := s.cols - 1; x >= s.cx+n; x-- {
		line[x] = line[x-n]
	}
	for x := s.cx; x < min(s.cols, s.cx+n); x++ {
		line[x] = vtCell{r: ' '}
	}
}

func (s *vtScreen) deleteChars(n int) {
	line := s.lines[s.cy]
	if n <= 0 {
		return
	}
	for x := s.cx; x < s.cols; x++ {
		if x+n < s.cols {
			line[x] = line[x+n]
		} else {
			line[x] = vtCell{r: ' '}
		}
	}
}

func (s *vtScreen) sgr() {
	if len(s.params) == 0 {
		s.style = vtStyle{}
		return
	}
	for i := 0; i < len(s.params); i++ {
		p := s.params[i]
		switch {
		case p == 0:
			s.style = vtStyle{}
		case p == 1:
			s.style.bold = true
		case p == 4:
			s.style.underline = true
		case p == 7:
			s.style.inverse = true
		case p == 22:
			s.style.bold = false
		case p == 24:
			s.style.underline = false
		case p == 27:
			s.style.inverse = false
		case p >= 30 && p <= 37:
			s.style.fg = vtPalette[uint32(p-30)]
		case p == 39:
			s.style.fg = 0
		case p >= 40 && p <= 47:
			s.style.bg = vtPalette[uint32(p-40)]
		case p == 49:
			s.style.bg = 0
		case p >= 90 && p <= 97:
			s.style.fg = vtPalette[uint32(p-90+8)]
		case p >= 100 && p <= 107:
			s.style.bg = vtPalette[uint32(p-100+8)]
		case p == 38 || p == 48:
			set := p == 38
			if i+1 >= len(s.params) {
				return
			}
			mode := s.params[i+1]
			switch mode {
			case 5:
				if i+2 < len(s.params) {
					c := vtAnsi256(s.params[i+2])
					if set {
						s.style.fg = c
					} else {
						s.style.bg = c
					}
				}
				i += 2
			case 2:
				if i+4 < len(s.params) {
					c := uint32(s.params[i+2]&255)<<16 | uint32(s.params[i+3]&255)<<8 | uint32(s.params[i+4]&255)
					if set {
						s.style.fg = c
					} else {
						s.style.bg = c
					}
				}
				i += 4
			default:
				return
			}
		}
	}
}

func vtAnsi256(n int) uint32 {
	if n < 16 {
		return vtPalette[uint32(n)]
	}
	if n < 232 {
		n -= 16
		levels := []uint32{0, 95, 135, 175, 215, 255}
		return levels[n/36]<<16 | levels[(n/6)%6]<<8 | levels[n%6]
	}
	g := uint32(8 + (n-232)*10)
	return g<<16 | g<<8 | g
}

var vtPalette = [16]uint32{
	0x1c1c1c, 0xcd3131, 0x0dbc79, 0xe5e510,
	0x2472c8, 0xbc3fbc, 0x11a8cd, 0xe5e5e5,
	0x666666, 0xf14c4c, 0x23d18b, 0xf5f543,
	0x3b8eea, 0xd670d6, 0x29b8db, 0xffffff,
}

func (s *vtScreen) lineFeed() {
	if s.cy == s.bottom {
		s.scrollUp(1)
	} else if s.cy < s.rows-1 {
		s.cy++
	}
}

func (s *vtScreen) reverseIndex() {
	if s.cy == s.top {
		s.scrollDown(1)
	} else if s.cy > 0 {
		s.cy--
	}
}

func (s *vtScreen) print(r rune) {
	if r < ' ' || r == 0x7f {
		return
	}
	w := vtRuneWidth(r)
	if w == 0 {
		return
	}
	if s.pendingWrap {
		s.pendingWrap = false
		s.cx = 0
		s.lineFeed()
	}
	if w == 2 && s.cx == s.cols-1 {
		s.cx = 0
		s.lineFeed()
	}
	line := s.lines[s.cy]
	line[s.cx] = vtCell{r: r, style: s.style}
	if w == 2 && s.cx+1 < s.cols {
		line[s.cx+1] = vtCell{r: 0, style: s.style}
	}
	s.cx += w
	if s.cx >= s.cols {
		if s.wrap {
			s.cx = s.cols - 1
			s.pendingWrap = true
		} else {
			s.cx = s.cols - 1
		}
	}
}

func vtRuneWidth(r rune) int {
	if r == 0 {
		return 0
	}
	if r < 32 || (r >= 0x7f && r < 0xa0) {
		return 0
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	switch {
	case r >= 0x1100 && r <= 0x115f,
		r >= 0x2e80 && r <= 0xa4cf && r != 0x303f,
		r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1faff,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

// terminalKeySequence maps a key press to the bytes a shell expects.
func terminalKeySequence(key ui.Key, mods ui.Modifiers, appCursor bool) (string, bool) {
	if mods&(ui.Ctrl|ui.Alt) != 0 {
		if key >= ui.KeyA && key <= ui.KeyZ {
			if mods&ui.Ctrl != 0 {
				return string(rune(1 + int(key-ui.KeyA))), true
			}
		}
		if mods&ui.Alt != 0 {
			switch key {
			case ui.KeyBackspace:
				return "\x1b\x7f", true
			case ui.KeyB:
				return "\x1bB", true
			case ui.KeyF:
				return "\x1bF", true
			case ui.KeyD:
				return "\x1bD", true
			}
		}
	}
	up, down, right, left := "\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D"
	if appCursor {
		up, down, right, left = "\x1bOA", "\x1bOB", "\x1bOC", "\x1bOD"
	}
	switch key {
	case ui.KeyEnter:
		return "\r", true
	case ui.KeyBackspace:
		return "\x7f", true
	case ui.KeyTab:
		if mods&ui.Shift != 0 {
			return "\x1b[Z", true
		}
		return "\t", true
	case ui.KeyEscape:
		return "\x1b", true
	case ui.KeyUp:
		return up, true
	case ui.KeyDown:
		return down, true
	case ui.KeyRight:
		return right, true
	case ui.KeyLeft:
		return left, true
	case ui.KeyHome:
		return "\x1b[H", true
	case ui.KeyEnd:
		return "\x1b[F", true
	case ui.KeyPageUp:
		return "\x1b[5~", true
	case ui.KeyPageDown:
		return "\x1b[6~", true
	case ui.KeyDelete:
		return "\x1b[3~", true
	}
	return "", false
}
