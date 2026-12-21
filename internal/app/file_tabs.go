package app

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

type fileView struct {
	editor *editor.State
	other  *editor.State // The inactive source or formatted JSON buffer.
	source bool
	scroll ui.ScrollState
	text   string
}

func (view *fileView) toggleSource() {
	view.source = !view.source
	view.editor, view.other = view.other, view.editor
	view.text = ""
}

type fileTab struct {
	file  proto.WorkspaceFile
	view  fileView
	jump  filePosition
	busy  bool
	stale bool
	err   string
}

// Desktop file tabs share the surface strip. The checkout-relative path
// identifies a file even when several open files have the same basename.
func (s *Session) openFileTab(filename string) {
	s.openFileAt(filename, filePosition{})
}

func (s *Session) openFileAt(filename string, pos filePosition) {
	if s.selected == "" || filename == "" {
		return
	}
	if s.narrow {
		s.showSurface("files")
		s.openFile(filename)
		return
	}
	if s.fileTabs == nil {
		s.fileTabs = make(map[string]*fileTab)
	}
	key := "file:" + filename
	if s.fileTabs[key] == nil {
		s.fileTabs[key] = &fileTab{file: proto.WorkspaceFile{Path: filename}, stale: true}
	}
	if pos.line > 0 {
		s.fileTabs[key].jump = pos
	}
	s.showSurface(key)
}

func (s *Session) loadFileTab(key string) {
	id, tab := s.selected, s.fileTabs[key]
	if id == "" || tab == nil || tab.busy {
		return
	}
	if s.client() == nil {
		tab.err = i18n.T("Not connected")
		return
	}
	filename := tab.file.Path
	tab.busy, tab.stale, tab.err = true, false, ""
	var file proto.WorkspaceFile
	s.call(func(ctx context.Context, c *client.Client) error {
		var err error
		file, err = c.File(ctx, id, filename)
		return err
	}, func(err error) {
		// A closed tab can be reopened at the same path before this returns.
		if s.fileTabs[key] != tab || s.selected != id {
			return
		}
		tab.busy = false
		if err != nil {
			tab.err = friendlyError(err)
			return
		}
		if tab.file.Content != file.Content {
			tab.view = fileView{source: tab.view.source}
		}
		file.Path = filename
		tab.file = file
	})
}

// A checkout update invalidates in-flight reads too. Recheck the visible
// document now and each other tab when opened, keeping unchanged views.
func (s *Session) checkoutChanged() {
	s.resetFileIndex()
	if _, _, active := activeMention(s.draft); active {
		s.ensureFileIndex()
	}
	for key, tab := range s.fileTabs {
		s.fileTabs[key] = &fileTab{file: tab.file, view: tab.view, jump: tab.jump, stale: true}
	}
	if s.rightOpen && s.fileTabs[s.surface] != nil {
		s.loadFileTab(s.surface)
	}
}

// Keep a renamed file in place, including descendants of a renamed folder.
// A deleted entry removes only tabs belonging to that entry.
func (s *Session) updateFileTabs(from, to string) {
	for _, key := range slices.Clone(s.tabs) {
		tab := s.fileTabs[key]
		if tab == nil {
			continue
		}
		filename := tab.file.Path
		if filename != from && !strings.HasPrefix(filename, from+"/") {
			continue
		}
		if to == "" {
			s.closeSurface(key)
			continue
		}
		next := to + filename[len(from):]
		newKey := "file:" + next
		if newKey == key {
			continue
		}
		if s.fileTabs[newKey] != nil {
			s.closeSurface(newKey)
		}
		delete(s.fileTabs, key)
		s.tabs[slices.Index(s.tabs, key)] = newKey
		if tab.busy || tab.err != "" || path.Ext(filename) != path.Ext(next) {
			tab = &fileTab{stale: true, jump: tab.jump}
		}
		tab.file.Path = next
		s.fileTabs[newKey] = tab
		if s.surface == key {
			s.openSurface(newKey)
		}
	}
}

func (s *Session) fileTabMenu(key string) func(*ui.Menu) {
	return func(m *ui.Menu) {
		tab := s.fileTabs[key]
		if tab == nil {
			return
		}
		if m.Item(i18n.T("Add to draft")).Chosen() {
			s.mentionFile(tab.file.Path)
		}
		if m.Item(i18n.T("Copy path")).Chosen() {
			s.copyFileTreePath(tab.file.Path)
		}
		formatted := !tab.view.source && strings.EqualFold(path.Ext(tab.file.Path), ".json")
		if code := tab.view.editor; code != nil && !formatted && !tab.busy && !tab.stale && tab.err == "" {
			if m.Item(i18n.T("Copy path with position")).Chosen() {
				s.copyFileTreePath(tab.file.Path + ":" + cursorPosition(code).String())
			}
		}
		if m.Item(i18n.T("Reload file")).Disabled(tab.busy).Chosen() {
			s.loadFileTab(key)
		}
		m.Separator()
		if m.Item(i18n.T("Close tab")).Chosen() {
			s.closeSurface(key)
		}
		if m.Item(i18n.T("Close other files")).Disabled(len(s.fileTabs) < 2).Chosen() {
			s.openSurface(key)
			for other := range s.fileTabs {
				if other != key {
					s.closeSurface(other)
				}
			}
		}
	}
}
