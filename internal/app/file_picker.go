package app

import (
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/proto"
)

// Cache the filtered rows between frames, including while the agent streams.
type filePicker struct {
	query    string
	items    []paletteItem
	position filePosition
}

func (s *Session) openFilePicker() {
	if s.narrow || s.selected == "" || s.showNewThread {
		return
	}
	s.openPalette()
	s.filePicker = &filePicker{}
	s.ensureFileIndex()
}

func (s *Session) filePickerItems() []paletteItem {
	p := s.filePicker
	if s.fileIndexThread != s.selected {
		return nil
	}
	if p.items == nil || p.query != s.paletteQuery {
		p.query = s.paletteQuery
		query := strings.TrimSpace(p.query)
		if filepath.IsAbs(query) {
			if relative := toolFileRelative(s.fileRoot(), query); relative != "" {
				query = relative
			}
		}
		name, pos := splitFilePosition(query)
		// A literal checkout path takes precedence over a numeric suffix.
		if pos.line != 0 {
			for _, entry := range s.fileIndex {
				if !entry.Directory && entry.Path == strings.TrimPrefix(query, "./") {
					name, pos = query, filePosition{}
					break
				}
			}
		}
		p.position = pos
		p.items = matchFiles(s.fileIndex, name)
	}
	return p.items
}

// Prefer exact paths and filenames over fragments. Within each rank keep
// the server's path order, so identically named files stay predictable.
func matchFiles(entries []proto.WorkspaceEntry, query string) []paletteItem {
	query = strings.ToLower(strings.TrimSpace(query))
	query = strings.TrimPrefix(strings.ReplaceAll(query, `\`, "/"), "./")
	var ranks [5][]paletteItem
	for _, entry := range entries {
		if entry.Directory || entry.Path == "" {
			continue
		}
		full := strings.ToLower(entry.Path)
		name := path.Base(full)
		rank := 0
		switch {
		case query == "" || full == query:
		case name == query:
			rank = 1
		case strings.HasPrefix(name, query):
			rank = 2
		case strings.Contains(name, query):
			rank = 3
		case strings.Contains(full, query):
			rank = 4
		default:
			continue
		}
		dir, base := path.Split(entry.Path)
		ranks[rank] = append(ranks[rank], paletteItem{
			id: "file:" + entry.Path, label: base, description: dir,
			group: humanSize(entry.Size), icon: lucide.FileText(),
		})
	}
	items := ranks[0]
	for _, rank := range ranks[1:] {
		items = append(items, rank...)
	}
	if items == nil {
		return []paletteItem{}
	}
	return items
}

// Add a reference without submitting the draft or replacing any typed text.
func (s *Session) mentionFile(file string) {
	draft := s.draft
	if last, _ := utf8.DecodeLastRuneInString(draft); draft != "" && !unicode.IsSpace(last) {
		draft += " "
	}
	s.setDraft(draft + fileMention(file) + " ")
	s.rightExpanded = false
	s.focusDraftEnd = true
}
