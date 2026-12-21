package app

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

// inboxThread is one thread row of the sidebar, carrying its environment
// session, since one inbox shows every connected environment.
type inboxThread struct {
	owner   *Session
	thread  proto.Thread
	project string
	pinned  bool
}

type inboxProject struct {
	owner   *Session
	project proto.Project
}

// sidebar is the client's left pane: the search field, one inbox of
// every environment's threads grouped by state, its projects, and the
// footer's actions.
func sidebar(c *ui.Context, s *Session) {
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Surface).Children(func() {
		ui.Row(c).Height(windowTitleBarHeight(c)).Shrink(0).AlignItems(ui.Center).
			Padding(6, 12, 6, c.TitleBar().Left+12).DragWindow().Children(func() {
			brandWordmark(c, 16)
			ui.Spacer(c)
			s.sidebarToggle(c)
		})
		var search ui.Element
		ui.Row(c).AlignItems(ui.Center).Gap(2).Padding(4, 8, 6, 8).Children(func() {
			box := ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(5).Padding(0, 6).Radius(7)
			box.Children(func() {
				ui.Icon(c, lucide.Search()).FontSize(14).TextColor(t.TextMuted)
				search = ui.TextInputBase(c, &s.sidebarQuery).Label(i18n.T("Search threads")).
					Bind(&s.sidebarSearch).KeyShortcuts(ui.Cmd|ui.Shift, ui.KeyF).
					Placeholder(i18n.T("Search")).Grow(1).MinWidth(0).MinHeight(30).FontSize(13)
				if s.sidebarQuery != "" {
					iconBtn(c, lucide.X(), i18n.T("Clear thread search"), func() {
						s.sidebarQuery = ""
					}).Size(20, 20).MinHeight(0).KeepFocus()
				}
				if search.Shortcut(0, ui.KeyEscape) {
					s.sidebarQuery = ""
				}
			})
			if search.Focused() || box.Hovered() {
				box.Background(t.Background)
			}
			iconBtn(c, lucide.FolderPlus(), i18n.T("New project"), s.openNewProject).KeyShortcuts(ui.Cmd|ui.Shift, ui.KeyN)
			iconBtn(c, lucide.SquarePen(), i18n.T("New thread"), s.openNewThread).KeyShortcuts(ui.Cmd, ui.KeyN)
		})
		ui.Box(c).Grow(1).FillWidth().ClipY().Children(func() {
			s.sidebarInbox(c, search)
		})
		s.sidebarFooter(c)
	})
}

func (s *Session) sidebarToggle(c *ui.Context) {
	iconBtn(c, lucide.PanelLeft(), i18n.T("Toggle sidebar"), func() {
		s.setSidebarOpen(!s.sidebarOpen)
	}).Shrink(0).KeyShortcuts(ui.Cmd, ui.KeyB)
}

// sidebarInbox is the thread list itself, grouped the way the old client
// grouped it: recent first, then Working, then Settled, then Projects.
func (s *Session) sidebarInbox(c *ui.Context, search ui.Element) {
	t := c.Theme()
	query := strings.ToLower(strings.TrimSpace(s.sidebarQuery))
	showArchived := s.showArchived
	sessions := []*Session{s}
	if s.manager != nil && len(s.manager.profiles) > 0 {
		sessions = nil
		for _, p := range s.manager.profiles {
			if session := s.manager.sessions[p.ID]; session != nil {
				sessions = append(sessions, session)
			}
		}
	}

	var recent, working, settled []inboxThread
	var projects []inboxProject
	for _, session := range sessions {
		envMatch := query != "" && strings.Contains(strings.ToLower(session.envName()), query)
		projectNames := make(map[string]string)
		for _, project := range session.projects {
			projectNames[project.ID] = project.Name
			projects = append(projects, inboxProject{owner: session, project: project})
		}
		for _, thread := range session.threads {
			if !showArchived && thread.Archived {
				continue
			}
			if query != "" && !envMatch && !threadMatches(thread, query) && !strings.Contains(strings.ToLower(projectNames[thread.ProjectID]), query) {
				continue
			}
			entry := inboxThread{
				owner: session, thread: thread, project: projectNames[thread.ProjectID],
				pinned: session.pinned[thread.ID],
			}
			switch {
			case query != "":
				// A collapsed group must not hide a search result.
				recent = append(recent, entry)
			case thread.Status == proto.ThreadRunning:
				working = append(working, entry)
			case thread.Settled:
				settled = append(settled, entry)
			default:
				recent = append(recent, entry)
			}
		}
	}
	sortInboxThreads := func(threads []inboxThread) {
		sort.SliceStable(threads, func(i, j int) bool {
			if threads[i].pinned != threads[j].pinned {
				return threads[i].pinned
			}
			return threads[i].thread.UpdatedAt.After(threads[j].thread.UpdatedAt)
		})
	}
	sortInboxThreads(recent)
	sortInboxThreads(working)
	sortInboxThreads(settled)
	if query == "" || !search.Focused() || len(recent) == 0 {
		s.sidebarMatch = ""
	} else {
		s.navigateSidebarSearch(c, search, recent)
	}

	type section = sidebarSection
	var sections []section
	toRows := func(threads []inboxThread) []inboxRow {
		rows := make([]inboxRow, 0, len(threads))
		for i := range threads {
			rows = append(rows, inboxRow{thread: &threads[i], owner: threads[i].owner})
		}
		return rows
	}
	if rows := toRows(recent); len(rows) > 0 {
		sections = append(sections, section{rows: rows})
	}
	for _, group := range []struct {
		name    string
		threads []inboxThread
	}{
		{name: "Working", threads: working},
		{name: "Settled", threads: settled},
	} {
		rows := toRows(group.threads)
		if len(rows) == 0 {
			continue
		}
		sections = append(sections, section{
			title: i18n.T(group.name), rows: rows, status: strings.ToLower(group.name),
		})
	}
	if len(projects) > 0 && query == "" {
		rows := make([]inboxRow, 0, len(projects))
		for _, entry := range projects {
			rows = append(rows, inboxRow{project: &entry, owner: entry.owner})
		}
		sections = append(sections, section{
			title: i18n.T("Projects"), rows: rows, status: "projects",
		})
	}
	if len(sections) == 0 && query != "" {
		ui.Column(c).FillWidth().Padding(12, 10).Gap(4).Children(func() {
			text(c, i18n.T("Threads"), 12, t.TextMuted, 500)
			faint(c, i18n.T("No threads match your search."), 12)
		})
		return
	}

	// One virtualized list of rows; headers are rows of their own, pinned
	// by the list while their rows scroll under them.
	s.sidebarList.Key = func(i int) any { return s.sidebarKey(i) }
	s.sidebarList.Header = func(i int) bool { return i < len(s.sidebarRows) && s.sidebarRows[i].header }
	s.sidebarList.Label = func(i int) string { return s.sidebarLabel(i) }
	s.sidebarRows = s.buildSidebarRows(sections)
	ui.List(c, &s.sidebarList, len(s.sidebarRows), func(i int) {
		s.sidebarRow(c, i)
	}).Grow(1).FillWidth().Gap(3).Padding(4, 8, 8, 8).Justify(ui.Start)
}

// Follow the selected thread by key even when activity reorders the list.
func (s *Session) navigateSidebarSearch(c *ui.Context, field ui.Element, results []inboxThread) {
	index := slices.IndexFunc(results, func(r inboxThread) bool {
		return r.owner.threadKey(r.thread.ID) == s.sidebarMatch
	})
	switch {
	case index < 0 || field.Changed():
		index = 0
	case field.Shortcut(0, ui.KeyDown):
		index = (index + 1) % len(results)
	case field.Shortcut(0, ui.KeyUp):
		index = (index + len(results) - 1) % len(results)
	case field.Submitted():
		s.selectSidebarThread(s.sidebarMatch)
		results[index].owner.composerHandle.Focus(c)
		return
	default:
		return
	}
	s.sidebarMatch = results[index].owner.threadKey(results[index].thread.ID)
	s.sidebarList.ScrollIntoView(index)
}

// inboxRow is one line of the sidebar: a header, a thread, or a project.
// Threads and projects carry the session they belong to, since one inbox
// shows every connected environment.
type inboxRow struct {
	header  bool
	count   int
	title   string
	status  string // for a collapsible header
	thread  *inboxThread
	project *inboxProject
	owner   *Session
}

// sidebarSection is one titled group of rows.
type sidebarSection struct {
	title  string
	rows   []inboxRow
	status string // collapsible status groups carry one
}

// buildSidebarRows flattens the sections, honouring their collapse state.
func (s *Session) buildSidebarRows(sections []sidebarSection) []inboxRow {
	rows := make([]inboxRow, 0, 32)
	for _, sec := range sections {
		if sec.title != "" {
			collapsed := false
			if sec.status != "" {
				collapsed = s.statusSectionCollapsed(sec.status)
			}
			rows = append(rows, inboxRow{header: true, title: sec.title, status: sec.status, count: len(sec.rows)})
			if collapsed {
				continue
			}
		}
		rows = append(rows, sec.rows...)
	}
	return rows
}

// sidebarKey identifies a row, so its state follows its item.
func (s *Session) sidebarKey(i int) any {
	row := s.sidebarRows[i]
	switch {
	case row.header:
		return "header:" + row.title
	case row.thread != nil:
		return row.owner.threadKey(row.thread.thread.ID)
	case row.project != nil:
		return row.owner.sidebarID("project:" + row.project.project.ID)
	}
	return i
}

// sidebarLabel names a row for typing its first letters and for screen
// readers.
func (s *Session) sidebarLabel(i int) string {
	row := s.sidebarRows[i]
	switch {
	case row.header:
		return row.title
	case row.thread != nil:
		return row.thread.thread.Title
	case row.project != nil:
		return row.project.project.Name
	}
	return ""
}

// sidebarRow draws one row of the inbox.
func (s *Session) sidebarRow(c *ui.Context, i int) {
	t := c.Theme()
	row := s.sidebarRows[i]
	switch {
	case row.header:
		head := ui.Row(c).AlignItems(ui.Center).Gap(6).FillWidth().
			Padding(9, 6, 5, 6).Background(t.Surface)
		head.Children(func() {
			text(c, row.title, 12, t.TextMuted, 500)
			ui.Spacer(c)
			faint(c, strconv.Itoa(row.count), 11.5)
			arrow := ui.Icon(c, lucide.ChevronDown()).FontSize(12).TextColor(t.TextMuted)
			if row.status != "" && s.statusSectionCollapsed(row.status) {
				arrow.Rotate(-90)
			}
		})
		if row.status != "" && head.RowClicked() {
			s.setStatusSectionCollapsed(row.status, !s.statusSectionCollapsed(row.status))
		}
	case row.thread != nil:
		s.threadRow(c, *row.thread)
	case row.project != nil:
		s.projectRow(c, *row.project)
	}
}

// threadRow is one thread's card: the project it belongs to, its state
// and title, the environment or draft under it, and when it changed.
func (s *Session) threadRow(c *ui.Context, entry inboxThread) {
	t := c.Theme()
	thread := entry.thread
	owner := entry.owner
	title := thread.Title
	if strings.TrimSpace(title) == "" {
		title = i18n.T("Untitled thread")
	}
	titleColor := t.Text
	if thread.Archived || thread.Settled {
		titleColor = t.TextMuted
	}
	row := ui.Column(c).FillWidth().MinWidth(0).Gap(5).Padding(9, 10).Radius(8).Border(1, ui.Transparent)
	active := s == owner
	if s.manager != nil {
		active = s.manager.active == owner
	}
	selected := active && owner.selected == thread.ID && !owner.showNewThread
	if s.sidebarMatch != "" && s.sidebarMatch == owner.threadKey(thread.ID) {
		row.Background(t.Background).BorderColor(t.Accent)
	} else if selected {
		row.Background(t.Background).BorderColor(t.Border).
			Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.05))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		project := strings.TrimSpace(entry.project)
		ui.Row(c).AlignItems(ui.Center).Gap(6).FillWidth().MinWidth(0).Children(func() {
			if project != "" {
				projectTile(c, project, 16)
				ui.Text(c, project).FontSize(12).FontWeight(500).TextColor(t.TextMuted).
					SingleLine().MinWidth(0).MaxWidth(150)
			}
			ui.Spacer(c)
			if owner.threadPinned(thread.ID) {
				ui.Icon(c, lucide.Pin()).FontSize(10).TextColor(t.TextMuted)
			}
			faint(c, relativeTime(thread.UpdatedAt), 11.5).Shrink(0)
		})
		ui.Row(c).AlignItems(ui.Center).Gap(6).FillWidth().MinWidth(0).Children(func() {
			switch {
			case thread.Status == proto.ThreadRunning:
				ui.Spinner(c).Size(11, 11).Label(i18n.T("Running"))
			case thread.Status == proto.ThreadFailed:
				ui.Icon(c, lucide.CircleAlert()).FontSize(12).TextColor(t.Danger)
			case owner.threadUnread(thread):
				ui.Box(c).Size(6, 6).Radius(3).Background(t.Accent)
			case thread.Archived:
				ui.Icon(c, lucide.Archive()).FontSize(11).TextColor(t.TextMuted)
			}
			label := ui.Text(c, title).FontSize(13.5).FontWeight(500).TextColor(titleColor).
				SingleLine().Grow(1).MinWidth(0).Tooltip(title)
			if selected || owner.threadUnread(thread) {
				label.FontWeight(600).TextColor(t.Text)
			}
		})
		draft := strings.TrimSpace(owner.draftFor(thread.ID))
		preview := ""
		if draft != "" {
			preview = i18n.T("Draft: ") + oneLine(draft, 72)
		} else {
			preview = projectEnvironmentLabel(owner)
		}
		if strings.TrimSpace(preview) != "" {
			previewColor := t.TextMuted
			if draft != "" {
				previewColor = t.Accent
			}
			ui.Row(c).AlignItems(ui.Center).Gap(4).FillWidth().MinWidth(0).Children(func() {
				switch {
				case draft != "":
					ui.Icon(c, lucide.SquarePen()).FontSize(10).TextColor(t.Accent)
				case thread.WorktreePath != "":
					ui.Icon(c, lucide.GitBranch()).FontSize(10).TextColor(t.TextMuted)
				default:
					ui.Icon(c, lucide.Laptop()).FontSize(12).TextColor(t.TextMuted)
				}
				tip := preview
				if summary := oneLine(thread.Summary, 120); draft == "" && summary != "" {
					tip += "\n" + summary
				}
				ui.Text(c, preview).FontSize(11.5).TextColor(previewColor).
					SingleLine().Grow(1).MinWidth(0).Tooltip(tip)
				if thread.Provider != "" {
					ui.Icon(c, lucide.Bot()).FontSize(13).TextColor(t.TextMuted).Tooltip(thread.Provider)
				}
			})
		}
	})
	if row.RowClicked() {
		s.selectSidebarThread(owner.threadKey(thread.ID))
	}
	row.ContextMenu(func(m *ui.Menu) {
		owner.threadMenu(m, thread)
	})
}

// threadMenu is a thread row's actions.
func (s *Session) threadMenu(m *ui.Menu, thread proto.Thread) {
	owner := s
	archiveText := i18n.T("Archive thread")
	if thread.Archived {
		archiveText = i18n.T("Unarchive thread")
	}
	pinText := i18n.T("Pin thread")
	if owner.threadPinned(thread.ID) {
		pinText = i18n.T("Unpin thread")
	}
	if m.Item(pinText).Chosen() {
		owner.togglePin(thread)
	}
	if m.Item(i18n.T("Rename thread…")).Chosen() {
		owner.inEnvironment(func() { owner.askRenameThread(thread) })()
	}
	if m.Item(archiveText).Chosen() {
		owner.setArchived(thread, !thread.Archived)
	}
	if m.Item(i18n.T("Delete thread")).Danger().Chosen() {
		owner.inEnvironment(func() { owner.askDeleteThread(thread) })()
	}
}

// projectRow is one project's row: its colored tile, its name and
// environment, and the actions that make a thread inside it.
func (s *Session) projectRow(c *ui.Context, entry inboxProject) {
	t := c.Theme()
	owner, project := entry.owner, entry.project
	row := ui.Row(c).AlignItems(ui.Center).Gap(8).FillWidth().MinWidth(0).
		Padding(7, 9).Radius(10)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		projectTile(c, project.Name, 22)
		ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, project.Name).FontSize(12.5).FontWeight(500).TextColor(t.Text).
				SingleLine().MinWidth(0)
			ui.Text(c, projectEnvironmentLabel(owner)).FontSize(10.5).TextColor(t.TextMuted).
				SingleLine().MinWidth(0)
		})
		iconBtn(c, lucide.Ellipsis(), i18n.T("Project actions"), nil).Shrink(0).
			PopoverMenuButton(func(m *ui.Menu) { owner.projectMenu(m, project) })
	})
	if row.RowClicked() {
		s.selectSidebarThread(owner.sidebarID("project:" + project.ID))
	}
}

func (s *Session) projectMenu(m *ui.Menu, project proto.Project) {
	if m.Item(i18n.T("New thread…")).Chosen() {
		s.inEnvironment(func() { s.openNewThreadIn(project.ID) })()
	}
	if m.Item(i18n.T("Rename project…")).Chosen() {
		s.inEnvironment(func() { s.askRenameProject(project) })()
	}
	if m.Item(i18n.T("Delete project")).Danger().Chosen() {
		s.inEnvironment(func() { s.askDeleteProject(project) })()
	}
}

// projectEnvironmentLabel names the project's environment and how it is
// reached.
func projectEnvironmentLabel(owner *Session) string {
	label := owner.envName()
	if owner.settingsConnectionReady() {
		return label
	}
	return label + " · " + owner.connectionLabel()
}

// sidebarFooter is the row of actions under the inbox.
func (s *Session) sidebarFooter(c *ui.Context) {
	ui.Row(c).AlignItems(ui.Center).Gap(4).FillWidth().Padding(10, 8).Children(func() {
		iconBtn(c, lucide.Settings(), i18n.T("Settings"), s.openSettings).KeyShortcuts(ui.Cmd, ui.KeyComma)
		archived := lucide.Archive()
		if s.showArchived {
			archived = lucide.ArchiveRestore()
		}
		iconBtnSel(c, archived, s.archivedLabel(), s.showArchived, s.toggleShowArchived)
		iconBtn(c, lucide.ChartColumn(), i18n.T("Usage"), func() {
			s.settingsSection = "usage"
			s.openSettings()
		})
		ui.Spacer(c)
		iconBtn(c, lucide.Search(), i18n.T("Search threads and actions"), s.openPalette).KeyShortcuts(ui.Cmd, ui.KeyK)
	})
}

// archivedLabel names the archived toggle's action.
func (s *Session) archivedLabel() string {
	if s.showArchived {
		return i18n.T("Hide archived")
	}
	return i18n.T("Archived")
}
