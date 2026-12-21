package app

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"
)

// File links and the editor's Go to Line field count lines and characters
// from one. A zero line means to keep the current reading position.
type filePosition struct{ line, column int }

var fileSuffix = regexp.MustCompile(`(:|#L)([0-9]+)(:([0-9]+))?$`)

func splitFilePosition(name string) (string, filePosition) {
	m := fileSuffix.FindStringSubmatch(name)
	if m == nil || len(m[0]) == len(name) {
		return name, filePosition{}
	}
	line, err := strconv.Atoi(m[2])
	if err != nil || line < 1 {
		return name, filePosition{}
	}
	column := 1
	if m[4] != "" {
		column, err = strconv.Atoi(m[4])
		if err != nil || column < 1 {
			return name, filePosition{}
		}
	}
	return strings.TrimSuffix(name, m[0]), filePosition{line, column}
}

func (p filePosition) String() string {
	return strconv.Itoa(p.line) + ":" + strconv.Itoa(p.column)
}

func (p filePosition) reveal(code *editor.State) {
	line := min(p.line, code.Buffer.LineCount()) - 1
	text := code.Buffer.Line(line)
	// editor.Pos.Col is a byte offset. Stop at a rune boundary even if
	// the requested column falls beyond the end of this line.
	col := 0
	for n := 1; n < p.column && col < len(text); n++ {
		_, size := utf8.DecodeRuneInString(text[col:])
		col += size
	}
	code.GoTo(editor.Pos{Line: line, Col: col})
}

func cursorPosition(code *editor.State) filePosition {
	end := code.Cursor()
	p := code.Buffer.Pos(end)
	return filePosition{p.Line + 1, utf8.RuneCountInString(code.Buffer.Slice(end-p.Col, end)) + 1}
}
