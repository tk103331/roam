package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
)

type threadVisit struct {
	env, thread string
}

// Record the thread actually shown. Activating an environment can briefly
// select its previous thread before a sidebar click selects the target.
func (m *Manager) recordThread() {
	s := m.active
	if s.selected == "" || s.showNewThread {
		return
	}
	visit := threadVisit{s.profile.ID, s.selected}
	if len(m.history) > 0 {
		if m.history[m.historyIndex] == visit {
			return
		}
		m.history = m.history[:m.historyIndex+1]
	}
	const limit = 100
	if len(m.history) == limit {
		m.history = m.history[1:]
	}
	m.history = append(m.history, visit)
	m.historyIndex = len(m.history) - 1
}

// Skip deleted threads and forgotten environments in both directions.
func (m *Manager) historyTarget(step int) (int, *Session) {
	for i := m.historyIndex + step; i >= 0 && i < len(m.history); i += step {
		visit := m.history[i]
		s := m.sessions[visit.env]
		if visit.env == m.active.profile.ID {
			s = m.active
		}
		if s == nil || (s == m.active && s.selected == visit.thread) {
			continue
		}
		for _, thread := range s.threads {
			if thread.ID == visit.thread {
				return i, s
			}
		}
	}
	return -1, nil
}

func (m *Manager) navigateThread(step int) {
	i, s := m.historyTarget(step)
	if s == nil {
		return
	}
	m.historyIndex = i
	if s != m.active {
		m.activate(s.profile.ID)
	}
	s.showNewThread, s.rightExpanded = false, false
	if id := m.history[i].thread; id != s.selected {
		s.selectThread(id)
	}
}

func (m *Manager) historyButtons(c *ui.Context) {
	button := func(step int, icon *ui.SVG, label string, key ui.Key) {
		_, target := m.historyTarget(step)
		iconBtn(c, icon, label, func() { m.navigateThread(step) }).
			Size(28, 28).Shrink(0).Disabled(target == nil).KeyShortcuts(ui.Cmd, key)
	}
	ui.Row(c).AlignItems(ui.Center).Shrink(0).Children(func() {
		button(-1, lucide.ArrowLeft(), i18n.T("Previous thread"), ui.KeyBracketLeft)
		button(1, lucide.ArrowRight(), i18n.T("Next thread"), ui.KeyBracketRight)
	})
}
