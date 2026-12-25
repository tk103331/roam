package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

// A terminal surface owns the thread's shells. Expand it in the desktop
// tab strip so switching threads never carries shell IDs into another thread.
type panelTab struct {
	surface string
	term    proto.TerminalSession
	number  int
}

func (s *Session) openTerminalCount() int {
	return len(s.terminals) - len(s.detachedTerminals)
}

func (tab panelTab) key() string {
	if tab.term.ID != "" {
		return "terminal:" + tab.term.ID
	}
	return tab.surface
}

func (s *Session) panelTabs() []panelTab {
	tabs := make([]panelTab, 0, len(s.tabs)+max(0, s.openTerminalCount()-1))
	for _, name := range s.tabs {
		if name == "terminal" && s.terminalSession.ID != "" {
			for i, term := range s.terminals {
				if !s.detachedTerminals[term.ID] {
					tabs = append(tabs, panelTab{surface: name, term: term, number: i + 1})
				}
			}
		} else {
			tabs = append(tabs, panelTab{surface: name})
		}
	}
	return tabs
}

func (tab panelTab) selected(s *Session) bool {
	return tab.surface == s.surface && (tab.term.ID == "" || tab.term.ID == s.terminalSession.ID)
}

func (tab panelTab) title(s *Session) string {
	if tab.term.ID == "" {
		return s.surfaceTitle(tab.surface)
	}
	title := i18n.T("Terminal %d", tab.number)
	if tab.term.Exited || s.terminalHub.exited(tab.term.ID) {
		title += " · " + i18n.T("Shell exited")
	}
	return title
}

func (tab panelTab) open(s *Session) {
	if tab.term.ID != "" {
		delete(s.detachedTerminals, tab.term.ID)
		s.terminalSession, s.terminalErr = tab.term, ""
	}
	s.openSurface(tab.surface)
}

func (tab panelTab) close(s *Session) {
	if tab.term.ID != "" {
		s.detachTerminal(tab.term.ID)
		if s.terminalSession.ID != "" {
			return
		}
	}
	s.closeSurface(tab.surface)
}

func (s *Session) addTerminalItems(m *ui.Menu) {
	if s.terminalSession.ID == "" {
		return
	}
	if m.Item(i18n.T("New terminal")).Disabled(s.terminalBusy).Chosen() {
		s.openSurface("terminal")
		s.newTerminal()
	}
	for i, term := range s.terminals {
		if !s.detachedTerminals[term.ID] {
			continue
		}
		tab := panelTab{surface: "terminal", term: term, number: i + 1}
		if m.Item(i18n.T("Reopen") + " " + tab.title(s)).Chosen() {
			tab.open(s)
		}
	}
	m.Separator()
}

func (tab panelTab) terminalMenu(s *Session) func(*ui.Menu) {
	return func(m *ui.Menu) {
		s.addTerminalItems(m)
		if m.Item(i18n.T("Close tab")).Chosen() {
			tab.close(s)
		}
		m.Separator()
		end := i18n.T("End shell")
		if tab.term.Exited || s.terminalHub.exited(tab.term.ID) {
			end = i18n.T("Remove exited terminal")
		}
		if m.Item(end).Disabled(s.terminalBusy).Chosen() {
			s.endTerminal(tab.term.ID, false)
		}
	}
}

func (s *Session) cycleSurface(step int) {
	tabs := s.panelTabs()
	for i, tab := range tabs {
		if tab.selected(s) {
			tabs[(i+step+len(tabs))%len(tabs)].open(s)
			return
		}
	}
}
