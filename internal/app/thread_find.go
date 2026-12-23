package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

// A match is a message, including an intermediate reply inside a folded turn.
// Keep its ID stable as earlier history arrives or a reply streams in.
type threadFind struct {
	open, focus, dirty, reveal bool
	returnToComposer           bool
	query, target              string
	matches                    []string
	index                      int
}

func (s *Session) openThreadFind() {
	s.rightExpanded = false
	s.find.open, s.find.focus = true, true
}

func (s *Session) openMessageHit(threadID, messageID, query string) {
	s.selectSidebarThread(threadID)
	// On a phone the keyboard would cover the result just opened.
	s.find = threadFind{open: true, focus: !s.narrow, dirty: true, query: strings.TrimSpace(query), target: messageID}
}

func (f *threadFind) current() string {
	if f.index < len(f.matches) {
		return f.matches[f.index]
	}
	return ""
}

func (f *threadFind) move(step int) {
	if n := len(f.matches); n > 0 {
		f.index = (f.index + step + n) % n
		f.reveal = true
	}
}

// An append-only delta cannot remove a match. Rebuild the list only if
// the streaming message has just become a candidate for the first time.
func (f *threadFind) appended(m proto.Message) {
	if !f.open || f.dirty || slices.Contains(f.matches, m.ID) {
		return
	}
	query := strings.TrimSpace(f.query)
	if query != "" && strings.Contains(strings.ToLower(m.Content), strings.ToLower(query)) {
		f.dirty = true
	}
}

func (f *threadFind) update(messages []proto.Message, changed bool) {
	if !changed && !f.dirty {
		return
	}
	f.dirty = false
	previous := f.current()
	if changed {
		f.target = ""
	}
	f.matches = f.matches[:0]
	query := strings.ToLower(strings.TrimSpace(f.query))
	if query == "" {
		return
	}
	for _, m := range messages {
		if m.Role != proto.RoleUser && m.Role != proto.RoleAssistant && m.Kind != proto.KindNotice && m.Kind != proto.KindError {
			continue
		}
		if strings.Contains(strings.ToLower(m.Content), query) || (m.Kind == proto.KindTool && strings.Contains(strings.ToLower(m.Title), query)) {
			f.matches = append(f.matches, m.ID)
		}
	}
	if len(f.matches) == 0 {
		return
	}
	if f.target != "" {
		if i := slices.Index(f.matches, f.target); i >= 0 {
			f.index, f.target, f.reveal = i, "", true
			return
		}
	}
	if !changed && previous != "" {
		if i := slices.Index(f.matches, previous); i >= 0 {
			f.index = i
			return
		}
	}
	f.index, f.reveal = len(f.matches)-1, true
}

func (s *Session) threadFindBar(c *ui.Context) {
	f := &s.find
	t := c.Theme()
	buttonSize, fontSize := float32(26), float32(13)
	if compact(c) {
		buttonSize, fontSize = 44, 16
	}
	closeFind := func() {
		if f.returnToComposer {
			s.composerHandle.Focus(c)
		}
		*f = threadFind{}
	}
	bar := ui.Row(c.Key("thread-find")).FillWidth().AlignItems(ui.Center).Padding(4, 8).Gap(3).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	bar.Children(func() {
		if !compact(c) {
			ui.Icon(c, lucide.Search()).FontSize(14).TextColor(t.TextMuted)
		}
		label := i18n.T("Find in thread")
		field := ui.TextInputBase(c, &f.query).Label(label).Placeholder(label).Grow(1).MinWidth(0).MinHeight(buttonSize).Padding(6).FontSize(fontSize)
		if f.focus {
			field.Focus().SetTextSelection(0, utf8.RuneCountInString(f.query))
			f.focus = false
		}
		f.update(s.messages, field.Changed())
		if field.Submitted() {
			if c.Modifiers()&ui.Shift != 0 {
				f.move(-1)
			} else {
				f.move(1)
			}
		}
		n := len(f.matches)
		if strings.TrimSpace(f.query) != "" {
			count := fmt.Sprintf("%d / %d", min(f.index+1, n), n)
			faint(c, count, 11).SingleLine().Shrink(0)
		}
		iconBtn(c, lucide.ChevronUp(), i18n.T("Previous matching message"), func() { f.move(-1) }).Disabled(n == 0).Size(buttonSize, buttonSize).Shrink(0)
		iconBtn(c, lucide.ChevronDown(), i18n.T("Next matching message"), func() { f.move(1) }).Disabled(n == 0).Size(buttonSize, buttonSize).Shrink(0)
		iconBtn(c, lucide.X(), i18n.T("Close search"), closeFind).Size(buttonSize, buttonSize).Shrink(0)
	})
	if bar.Shortcut(0, ui.KeyEscape) {
		closeFind()
	}
}

// Tool output normally shows the first 6000 characters. For a match
// beyond that preview, show the surrounding output at the same bound.
func (s *Session) toolOutput(m proto.Message) string {
	const limit = 6000
	if len(m.Content) <= limit || !s.find.open || s.find.current() != m.ID {
		return truncate(m.Content, limit)
	}
	query := strings.ToLower(strings.TrimSpace(s.find.query))
	lower := strings.ToLower(m.Content)
	at := strings.Index(lower, query)
	if at < 0 || utf8.RuneCountInString(lower[:at+len(query)]) <= limit {
		return truncate(m.Content, limit)
	}
	start := max(0, utf8.RuneCountInString(lower[:at])-100)
	return "…\n" + truncate(string([]rune(m.Content)[start:]), limit)
}

// Scroll the virtual list to the turn first. Once it has built that row,
// reveal the specific message, which may be far down a long turn.
func (s *Session) revealMatch(groups []turnGroup) {
	id := s.promptTarget
	if id == "" && s.find.reveal {
		id = s.find.current()
	}
	if id == "" {
		return
	}
	for i, group := range groups {
		for _, m := range group.Messages {
			if m.ID != id {
				continue
			}
			if id == s.promptTarget {
				s.transcriptState().ScrollTo(i, ui.Start)
				return
			}
			if m.Role == proto.RoleAssistant {
				content := splitTurn(group.Messages, s.turnRunning(group))
				if slices.ContainsFunc(content.Process, func(p proto.Message) bool { return p.ID == id }) {
					s.setExpanded("turn:"+group.ID, true)
				}
			}
			if m.Kind == proto.KindReasoning || m.Kind == proto.KindTool {
				s.setExpanded(string(m.Kind)+":"+id, true)
			}
			s.transcriptState().ScrollTo(i, ui.Center)
			return
		}
	}
	// A message may have been removed while the prompt list was open.
	s.promptTarget = ""
}
