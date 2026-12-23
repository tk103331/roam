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

// Project IDs are local to an environment, even for checkouts with the same name.
type inboxFilter struct {
	status, env, project string
}

func (s *Session) inboxSessions() []*Session {
	if s.manager == nil || len(s.manager.profiles) == 0 {
		return []*Session{s}
	}
	var sessions []*Session
	for _, p := range s.manager.profiles {
		if session := s.manager.sessions[p.ID]; session != nil {
			sessions = append(sessions, session)
		}
	}
	return sessions
}

func (s *Session) filteredProject() (*Session, proto.Project) {
	f := s.sidebarFilter
	if f.project != "" {
		for _, owner := range s.inboxSessions() {
			if owner.profile.ID == f.env {
				if project, ok := owner.projectByID(f.project); ok {
					return owner, project
				}
			}
		}
	}
	return nil, proto.Project{}
}

func (s *Session) filterInbox(f inboxFilter) {
	s.sidebarFilter, s.sidebarMatch = f, ""
	s.sidebarList.ScrollTo(0, ui.Start)
}

func (s *Session) showProjectThreads(owner *Session, projectID string) {
	s.setSidebarOpen(true)
	s.sidebarQuery = ""
	s.filterInbox(inboxFilter{env: owner.profile.ID, project: projectID})
}

func (s *Session) newSidebarThread() {
	if !s.narrow {
		if owner, project := s.filteredProject(); owner != nil {
			s.selectSidebarThread(owner.sidebarID("project:" + project.ID))
			return
		}
	}
	s.openNewThread()
}

func (s *Session) inboxFilterMenu(m *ui.Menu) {
	f := s.sidebarFilter
	if m.Item(i18n.T("All threads")).Checked(f == (inboxFilter{})).Chosen() {
		s.filterInbox(inboxFilter{})
	}
	for _, status := range []string{"Pinned", "Unread", "Working", "Drafts", "Settled"} {
		if m.Item(i18n.T(status)).Checked(f.status == status).Chosen() {
			if f.status == status {
				f.status = ""
			} else {
				f.status = status
			}
			s.filterInbox(f)
		}
	}
	m.Separator()
	m.Submenu(i18n.T("Projects"), func(menu *ui.Menu) {
		if menu.Item(i18n.T("All projects")).Checked(f.project == "").Chosen() {
			f.env, f.project = "", ""
			s.filterInbox(f)
		}
		sessions := s.inboxSessions()
		for _, owner := range sessions {
			for _, project := range owner.projects {
				label := project.Name
				if len(sessions) > 1 {
					label += " · " + owner.envName()
				}
				if menu.Item(label).Checked(f.env == owner.profile.ID && f.project == project.ID).Chosen() {
					f.env, f.project = owner.profile.ID, project.ID
					s.filterInbox(f)
				}
			}
		}
	})
}

func (f inboxFilter) matches(owner *Session, thread proto.Thread) bool {
	if f.project != "" && (f.env != owner.profile.ID || f.project != thread.ProjectID) {
		return false
	}
	switch f.status {
	case "Working":
		return thread.Status == proto.ThreadRunning
	case "Settled":
		return thread.Settled && thread.Status != proto.ThreadRunning
	case "Pinned":
		return owner.threadPinned(thread.ID)
	case "Unread":
		return owner.threadUnread(thread)
	case "Drafts":
		if thread.ID == owner.selected {
			return strings.TrimSpace(owner.draft) != "" || len(owner.attachments) > 0
		}
		return strings.TrimSpace(owner.drafts[thread.ID]) != "" || len(owner.attachmentDrafts[thread.ID]) > 0
	}
	return true
}

// sidebar is the client's left pane: the search field, one inbox of
// every environment's threads grouped by state, its projects, and the
// footer's actions.
func sidebar(c *ui.Context, s *Session) {
	t := c.Theme()
	owner, project := s.filteredProject()
	if owner == nil && s.sidebarFilter.project != "" {
		s.filterInbox(inboxFilter{status: s.sidebarFilter.status})
	}
	filtered := s.sidebarFilter != (inboxFilter{})
	ui.Column(c).Fill().Background(t.Surface).Children(func() {
		ui.Row(c).Height(windowTitleBarHeight(c)).Shrink(0).AlignItems(ui.Center).
			Padding(6, 12, 6, c.TitleBar().Left+12).DragWindow().Children(func() {
			width, _ := c.Size()
			shown, _, _ := s.desktopPaneWidths(width)
			if shown-c.TitleBar().Left < 160 {
				ui.Image(c, roamMark).Size(18, 18)
			} else {
				brandWordmark(c, 16)
			}
			ui.Spacer(c)
			iconBtnSel(c, lucide.ListFilter(), i18n.T("Filter threads"), filtered, nil).Shrink(0).PopoverMenuButton(s.inboxFilterMenu)
			s.sidebarToggle(c)
		})
		var search ui.Element
		ui.Row(c).AlignItems(ui.Center).Gap(3).Padding(4, 8, 6, 10).Children(func() {
			box := ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(5).Padding(0, 8).Radius(8).
				Background(t.Background).Border(1, t.Border)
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
					if s.sidebarQuery != "" {
						s.sidebarQuery = ""
					} else {
						s.filterInbox(inboxFilter{})
					}
				}
			})
			if search.Focused() {
				box.BorderColor(t.Accent)
			} else if box.Hovered() {
				box.BorderColor(t.TextMuted)
			}
			iconBtn(c, lucide.FolderPlus(), i18n.T("New project"), s.openNewProject).KeyShortcuts(ui.Cmd|ui.Shift, ui.KeyN)
			iconBtnSel(c, lucide.SquarePen(), i18n.T("New thread"), s.showNewThread, s.newSidebarThread).KeyShortcuts(ui.Cmd, ui.KeyN)
		})
		if filtered {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Padding(3, 6, 3, 8).Margin(0, 10, 4, 10).Radius(7).
				Background(t.Accent.Alpha(0.08)).Children(func() {
				label := ""
				if owner != nil {
					projectTile(c, project.Name, 15)
					label = project.Name
					if len(s.inboxSessions()) > 1 {
						label += " · " + owner.envName()
					}
				}
				if status := s.sidebarFilter.status; status != "" {
					text(c, i18n.T(status), 12, t.Text, 600).Shrink(0)
				}
				text(c, label, 12, t.Text, 500).SingleLine().Grow(1).MinWidth(0).Tooltip(label)
				iconBtn(c, lucide.X(), i18n.T("Clear filters"), func() { s.filterInbox(inboxFilter{}) }).Size(23, 23).MinHeight(0).Shrink(0)
			})
		}
		ui.Box(c).Grow(1).FillWidth().ClipY().Children(func() {
			s.sidebarInbox(c, search)
		})
		s.sidebarFooter(c)
	})
}

func (s *Session) sidebarToggle(c *ui.Context) {
	iconBtn(c, lucide.PanelLeft(), i18n.T("Toggle sidebar"), func() {
		s.setSidebarOpen(!s.sidebarVisible())
	}).Shrink(0).KeyShortcuts(ui.Cmd, ui.KeyB)
}

// Keep pinned and running work above the ordinary inbox. Searches and
// explicit filters flatten the list so a collapsed section cannot hide a hit.
func (s *Session) sidebarInbox(c *ui.Context, search ui.Element) {
	t := c.Theme()
	query := strings.ToLower(strings.TrimSpace(s.sidebarQuery))
	showArchived := s.showArchived
	flat := query != "" || s.sidebarFilter != (inboxFilter{})
	var recent, pinned, working, settled []inboxThread
	var projects []inboxProject
	for _, session := range s.inboxSessions() {
		envMatch := query != "" && strings.Contains(strings.ToLower(session.envName()), query)
		projectNames := make(map[string]string)
		for _, project := range session.projects {
			projectNames[project.ID] = project.Name
			if !flat {
				projects = append(projects, inboxProject{owner: session, project: project})
			}
		}
		for _, thread := range session.threads {
			if (!showArchived && thread.Archived) || !s.sidebarFilter.matches(session, thread) {
				continue
			}
			if query != "" && !envMatch && !threadMatches(thread, query) && !strings.Contains(strings.ToLower(projectNames[thread.ProjectID]), query) {
				if s.sidebarFilter.status != "Drafts" || !session.draftMatches(thread.ID, query) {
					continue
				}
			}
			entry := inboxThread{
				owner: session, thread: thread, project: projectNames[thread.ProjectID],
				pinned: session.pinned[thread.ID],
			}
			switch {
			case flat:
				recent = append(recent, entry)
			case entry.pinned:
				pinned = append(pinned, entry)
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
	sortInboxThreads(pinned)
	sortInboxThreads(working)
	sortInboxThreads(settled)
	if !flat || !search.Focused() || len(recent) == 0 {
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
	for _, group := range []struct {
		name    string
		threads []inboxThread
	}{
		{name: "Pinned", threads: pinned},
		{name: "Working", threads: working},
		{name: "Threads", threads: recent},
		{name: "Settled", threads: settled},
	} {
		rows := toRows(group.threads)
		if len(rows) == 0 {
			continue
		}
		if flat {
			sections = append(sections, section{rows: rows})
			break
		}
		sections = append(sections, section{
			title: i18n.T(group.name), rows: rows, status: strings.ToLower(group.name),
		})
	}
	if len(projects) > 0 {
		rows := make([]inboxRow, 0, len(projects))
		for _, entry := range projects {
			rows = append(rows, inboxRow{project: &entry, owner: entry.owner})
		}
		sections = append(sections, section{
			title: i18n.T("Projects"), rows: rows, status: "projects",
		})
	}
	if len(sections) == 0 && flat {
		s.sidebarRows = nil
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

func (s *Session) draftMatches(id, query string) bool {
	draft, files := s.drafts[id], s.attachmentDrafts[id]
	if id == s.selected {
		draft, files = s.draft, s.attachments
	}
	if strings.Contains(strings.ToLower(draft), query) {
		return true
	}
	return slices.ContainsFunc(files, func(file proto.Attachment) bool {
		return strings.Contains(strings.ToLower(file.Name), query)
	})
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
	row := ui.Column(c).FillWidth().MinWidth(0).Gap(5).Padding(8, 9).Radius(8).Border(1, ui.Transparent)
	active := s == owner
	if s.manager != nil {
		active = s.manager.active == owner
	}
	selected := active && owner.selected == thread.ID && !owner.showNewThread
	if s.sidebarMatch != "" && s.sidebarMatch == owner.threadKey(thread.ID) {
		row.Background(t.Background).BorderColor(t.Accent)
	} else if selected {
		row.Background(t.Accent.Alpha(0.09)).BorderColor(t.Accent.Alpha(0.16))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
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
			if entry.pinned {
				ui.Icon(c, lucide.Pin()).FontSize(11).TextColor(t.TextMuted).Shrink(0)
			}
			faint(c, relativeTime(thread.UpdatedAt), 11).Shrink(0)
		})
		ui.Row(c).AlignItems(ui.Center).Gap(5).FillWidth().MinWidth(0).Children(func() {
			if project := strings.TrimSpace(entry.project); project != "" {
				projectTile(c, project, 15)
				text(c, project, 11.5, t.TextMuted, 500).SingleLine().MinWidth(0).MaxWidthPercent(45).Tooltip(project)
				faint(c, "·", 11)
			}
			if thread.WorktreePath != "" {
				ui.Icon(c, lucide.GitBranch()).FontSize(11).TextColor(t.TextMuted).Tooltip(thread.WorktreePath)
			}
			env := projectEnvironmentLabel(owner)
			tip := strings.TrimSpace(env + "\n" + oneLine(thread.Summary, 120))
			faint(c, env, 11.5).SingleLine().Grow(1).MinWidth(0).Tooltip(tip)
			if thread.Provider != "" {
				ui.Icon(c, lucide.Bot()).FontSize(13).TextColor(t.TextMuted).Tooltip(thread.Provider).Shrink(0)
			}
		})
		draft := strings.TrimSpace(owner.draftFor(thread.ID))
		if draft == "" && !(active && owner.selected == thread.ID) && len(owner.attachmentDrafts[thread.ID]) > 0 {
			draft = attachmentSummary(owner.attachmentDrafts[thread.ID])
		}
		if draft != "" {
			ui.Row(c).AlignItems(ui.Center).Gap(5).FillWidth().Children(func() {
				ui.Icon(c, lucide.SquarePen()).FontSize(11).TextColor(t.Accent)
				text(c, i18n.T("Draft: ")+oneLine(draft, 72), 11.5, t.Accent).SingleLine().Grow(1).MinWidth(0)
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
	if !compactView && !thread.Archived && thread.Status != proto.ThreadRunning {
		label := i18n.T("Settle thread")
		if thread.Settled {
			label = i18n.T("Unsettle thread")
		}
		if m.Item(label).Chosen() {
			owner.setThreadSettled(thread.ID, !thread.Settled)
		}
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
			PopoverMenuButton(func(m *ui.Menu) {
				if m.Item(i18n.T("Show project threads")).Chosen() {
					s.showProjectThreads(owner, project.ID)
				}
				owner.projectMenu(m, project)
			})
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
	ui.Row(c).AlignItems(ui.Center).Gap(2).FillWidth().Padding(8).BorderWidth(1, 0, 0, 0).BorderColor(c.Theme().Border).Children(func() {
		toolbarButton(c, "").Label(i18n.T("Settings")).KeyShortcuts(ui.Cmd, ui.KeyComma).MinWidth(0).Children(func() {
			ui.Icon(c, lucide.Settings()).FontSize(16)
			text(c, i18n.T("Settings"), 12.5, c.Theme().Text, 500).SingleLine().MinWidth(0)
		}).OnClick(s.openSettings)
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
		label := i18n.T("Search threads and actions")
		toolbarButton(c, "").Label(label).Tooltip(label).KeyShortcuts(ui.Cmd, ui.KeyK).Padding(0, 4).Shrink(0).Children(func() {
			keycap(c, ui.ShortcutText(ui.Cmd, ui.KeyK))
		}).OnClick(s.openPalette)
	})
}

// archivedLabel names the archived toggle's action.
func (s *Session) archivedLabel() string {
	if s.showArchived {
		return i18n.T("Hide archived")
	}
	return i18n.T("Archived")
}
