// Package app is the Roam client, a MyGo native UI application. The same
// views run on the desktop, in a browser and on phones; the data layer
// they draw is one environment session per connection, every field of
// which lives on the main thread.
package app

import (
	"log"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

// appID identifies Roam packages and fresh client installations.
const appID = "dev.roam.app"

// clientApp is the running client: its storage and its environment
// manager, the root of the window's view. Tests build one of their own
// with a memory store.
type clientApp struct {
	store              appStorage
	manager            *Manager
	win                *mygo.Window
	windowButtonsTheme mygo.ThemeSource
}

// Main runs the client: it opens the storage, the language and the
// window, and starts every saved environment's session.
func Main() {
	a := &clientApp{store: openStorage(appID)}
	initClientLanguage(a.store)
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:                "Roam",
			Width:                1280,
			Height:               820,
			MinWidth:             480,
			MinHeight:            480,
			TitleBarStyle:        mygo.TitleBarHidden,
			TitleBarHeight:       44,
			TrafficLightPosition: &mygo.Point{X: 14, Y: 15},
			Content:              ui.View(a.root),
		})
		a.win.OnClosed(func() {
			if a.manager != nil {
				for _, s := range a.manager.sessions {
					if s != nil {
						s.disposeEnvironmentSession()
					}
				}
			}
			// A local environment server started for this client watches
			// the process and stops itself, unless it was started to
			// outlive the client.
			a.store.Close()
		})
		a.manager = newManager(a.win, a.store)
		a.manager.start()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// root draws the window: the theme, the shortcuts, and either the
// connection screen or the workspace.
func (a *clientApp) root(c *ui.Context) {
	if a.manager == nil {
		a.manager = newManager(a.win, a.store)
		a.manager.start()
	}
	compactView = compact(c)
	if active := a.manager.active; active != nil {
		active.narrow = compact(c)
	}
	t := themeFor(a.manager.appearance, c.Theme())
	if compactView {
		applyRoamPalette(t)
	} else if !c.Preferences().HighContrast {
		applyDesktopPalette(t)
	}
	c.SetTheme(t)
	if a.win != nil {
		source := mygo.ThemeLight
		if t.Dark {
			source = mygo.ThemeDark
		}
		if a.windowButtonsTheme != source {
			a.win.SetWindowButtonsTheme(source)
			a.windowButtonsTheme = source
		}
	}
	if active := a.manager.active; active != nil {
		active.md.Theme = markdownTheme(*t)
		if !compactView {
			active.md.Theme.FontSize = 14.5
		}
	}
	a.shortcuts(c)
	a.manager.view(c)
}

// shortcuts keeps navigation available while writing a draft. Editing
// shortcuts such as Cmd+B stay with a focused text field.
func (a *clientApp) shortcuts(c *ui.Context) {
	active := a.manager.active
	if active == nil {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		active.openPalette()
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		active.openSettings()
	}
	interactiveSurface := active.panelVisible() && (active.surface == "terminal" || active.surface == "browser")
	desktop := !compact(c) && !active.showPalette && !active.showSettings && !active.showNewThread
	if desktop && active.selected != "" && !active.rightExpanded && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyL) {
		if !c.ShortcutRepeated() {
			active.resumeDraft = active.composerHandle.Focused(c)
			active.toggleFocusMode()
		}
		return
	}
	if desktop && active.panelVisible() && (len(active.tabs) > 1 || active.openTerminalCount() > 1) {
		switch {
		case c.Shortcut(ui.Ctrl, ui.KeyTab):
			active.cycleSurface(1)
			return
		case c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab):
			active.cycleSurface(-1)
			return
		}
	}
	if desktop && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyF) {
		if !active.sidebarVisible() {
			active.setSidebarOpen(true)
		}
		active.sidebarSearch.SelectAll(c)
		return
	}
	if desktop && active.selected != "" && !interactiveSurface {
		if c.Shortcut(ui.Cmd, ui.KeyP) {
			active.openFilePicker()
			return
		}
		if c.Shortcut(ui.Cmd, ui.KeyL) {
			active.rightExpanded = false
			active.composerHandle.Focus(c)
			return
		}
	}
	if desktop && active.selected != "" && !active.rightExpanded && !active.panelHandle.FocusWithin(c) {
		if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyJ) {
			active.openPrompts()
			return
		}
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			if !active.find.open {
				active.find.returnToComposer = active.composerHandle.Focused(c)
			}
			active.openThreadFind()
			return
		}
		if active.find.open && c.Shortcut(ui.Cmd, ui.KeyG) {
			active.find.move(1)
			return
		}
		if active.find.open && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyG) {
			active.find.move(-1)
			return
		}
	}
	if desktop && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyB) {
		if !c.ShortcutRepeated() {
			active.resumeDraft = active.composerHandle.Focused(c)
			active.setRightOpen(!active.panelVisible())
		}
		return
	}
	if desktop && !interactiveSurface {
		if c.Shortcut(ui.Cmd, ui.KeyBracketLeft) {
			a.manager.navigateThread(-1)
			return
		}
		if c.Shortcut(ui.Cmd, ui.KeyBracketRight) {
			a.manager.navigateThread(1)
			return
		}
	}
	if (desktop || compact(c) && !c.FocusTakesText()) && c.Shortcut(ui.Cmd, ui.KeyN) {
		active.newSidebarThread()
		return
	}
	if c.FocusTakesText() {
		return
	}
	// A visible terminal or browser takes its own keystrokes, so surface
	// shortcuts step aside while either has the reader's focus.
	if desktop && active.selected != "" && !interactiveSurface {
		for _, shortcut := range desktopSurfaceShortcuts {
			if c.Shortcut(0, shortcut.key) {
				if !c.ShortcutRepeated() {
					active.showSurface(shortcut.name)
				}
				return
			}
		}
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyN) {
		active.openNewProject()
	}
	if c.Shortcut(ui.Cmd, ui.KeyB) {
		active.setSidebarOpen(!active.sidebarVisible())
	}
}

// view draws the manager's window: the connection screen until the
// active environment answers, then its workspace.
func (m *Manager) view(c *ui.Context) {
	m.scheduleUpdateCheck(c)
	a := m.active
	// Android and iOS deliver the system back gesture as Escape, which the
	// frame routes to an open menu or dialog first and to the window's
	// shortcuts only when no overlay took it. That makes back close a menu
	// without leaving the page, then return one level on the next press.
	if a != nil && mobileBackKey() && a.backAvailable() && c.Shortcut(0, ui.KeyEscape) {
		a.navigateBack()
	}
	if a == nil {
		windowScreen(c, func() { connectScreen(c, nil, m) })
		return
	}
	if !a.connected {
		if a.profile.ID == "" {
			windowScreen(c, func() { connectScreen(c, a, m) })
			return
		}
		if a.connecting && !anySessionReady(m) {
			windowScreen(c, func() { connectingScreen(c, m) })
			return
		}
	}
	m.workspace(c)
}

func anySessionReady(m *Manager) bool {
	for _, s := range m.sessions {
		if s != nil && (s.connected || s.offline) {
			return true
		}
	}
	return false
}

// connectingScreen is what shows while every saved environment tries to
// answer.
func connectingScreen(c *ui.Context, m *Manager) {
	ui.Column(c).Fill().Center().Gap(12).Background(c.Theme().Background).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Label(i18n.T("Connecting environments"))
			text(c, i18n.T("Connecting environments"), 13, c.Theme().TextMuted)
		})
		if m.localErr != "" {
			errorNote(c, m.localErr)
		}
		ui.Button(c, i18n.T("Saved environments")).OnClick(func() { m.showEnvironments = true })
	})
	m.dialogs(c)
}

// Focus mode temporarily hides both splits without changing their saved
// visibility, widths, selected tab or the workspace card preference.
func (s *Session) sidebarVisible() bool { return s.sidebarOpen && !s.focusMode }
func (s *Session) panelVisible() bool   { return s.rightOpen && !s.focusMode }

func (s *Session) toggleFocusMode() {
	s.focusMode = !s.focusMode
	s.rightExpanded = false
	s.revealTab = s.panelVisible()
}

func (s *Session) focusModeLabel() string {
	if s.focusMode {
		return i18n.T("Exit focus mode")
	}
	return i18n.T("Focus mode")
}

// workspace is the connected layout: the sidebar and the conversation,
// with the surfaces panel on the right when it is open.
func (m *Manager) workspace(c *ui.Context) {
	a := m.active
	if compact(c) {
		narrowLayout(c, a)
		return
	}
	m.recordThread()
	if a.sidebarVisible() {
		width, _ := c.Size()
		shown, _, _ := a.desktopPaneWidths(width)
		split := ui.Split(c, &shown, func() {
			sidebar(c, a)
		}, func() {
			a.mainPane(c)
		}).Fill().SplitReset(260)
		if split.Changed() {
			a.sidebarWidth = min(max(shown, 220), min(360, width-480))
			a.persistSplitWidths()
		}
	} else {
		a.mainPane(c)
	}

	// The dialogs and overlays of every session sit above the workspace.
	overlays(c, a, m)
}

// mainPane is the sidebar's other side: the conversation, and the
// surfaces panel when it is open.
func (s *Session) mainPane(c *ui.Context) {
	if s.panelVisible() && s.rightExpanded {
		rightPanel(c, s)
		return
	}
	if s.panelVisible() {
		width, _ := c.Size()
		sidebarWidth, conversationWidth, _ := s.desktopPaneWidths(width)
		if sidebarWidth > 0 {
			width -= sidebarWidth + 1
		}
		// Split sizes its first pane. Store the right pane's width so
		// resizing the window gives the extra room to the conversation.
		split := ui.Split(c, &conversationWidth, func() {
			conversation(c, s)
		}, func() {
			rightPanel(c, s)
		}).Fill().SplitReset(max(200, width-361))
		if split.Changed() {
			s.rightWidth = min(max(width-conversationWidth-1, 280), max(280, width-420))
			s.persistSplitWidths()
		}
		return
	}
	conversation(c, s)
}

// middleRoom is the conversation pane's width, the space the composer's
// controls have inside the window.
func (s *Session) middleRoom(c *ui.Context) float32 {
	width, _ := c.Size()
	_, room, _ := s.desktopPaneWidths(width)
	if s.workspaceCardVisible(c) {
		room -= workspaceCardWidth + workspaceCardInset
	}
	return room
}

// desktopPaneWidths keeps responsive controls in step with the split panes.
// Preferred widths stay saved when a smaller window temporarily limits them.
func (s *Session) desktopPaneWidths(width float32) (sidebar, conversation, panel float32) {
	if s.sidebarVisible() {
		limit := min(float32(360), width-480)
		if s.panelVisible() && !s.rightExpanded {
			// Shrink the inbox first when a 280px tool pane and a 420px
			// conversation no longer fit beside the preferred sidebar.
			limit = min(limit, max(220, width-702))
		}
		sidebar = min(max(s.sidebarWidth, 220), limit)
		width -= sidebar + 1
	}
	conversation = width
	if s.panelVisible() {
		panel = min(max(s.rightWidth, 280), max(280, width-420))
		conversation = max(200, width-panel-1)
	}
	return
}

// conversation is the right of the sidebar: the thread, or the welcome
// screen, under its header.
func conversation(c *ui.Context, a *Session) {
	ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
		a.header(c)
		a.updateBanner(c)
		a.banner(c)
		ui.Box(c).Fill().Clip().Children(func() {
			a.content(c)
		})
	})
}

// narrowLayout is the phone layout: one column. Connection notices sit at
// the bottom of each phone view instead of above its content.
func narrowLayout(c *ui.Context, a *Session) {
	ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
		windowTitleBar(c)
		ui.Box(c).Grow(1).FillWidth().Clip().Children(func() { a.narrowView(c) })
	})
	overlays(c, a, a.manager)
}

// overlays draws the dialogs and toasts above the workspace: the active
// session's, and the manager's own.
func overlays(c *ui.Context, a *Session, m *Manager) {
	if a != nil {
		a.dialogs(c)
	}
	if m != nil {
		m.dialogs(c)
	}
}

// banner draws the error line above the content, with a way to dismiss
// it, and the reconnected notice.
func (s *Session) banner(c *ui.Context) {
	if s.connectionRecovered {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(6, 12).
			Background(c.Theme().Surface).BorderWidth(0, 0, 1, 0).BorderColor(c.Theme().Border).
			Children(func() {
				ui.Icon(c, lucide.Check()).FontSize(13).TextColor(c.Theme().Success)
				text(c, i18n.T("Reconnected to the environment."), 12, c.Theme().TextMuted)
				ui.Spacer(c)
				if ui.Button(c, i18n.T("Dismiss")).Clicked() {
					s.connectionRecovered = false
				}
			})
	}
	if s.transportBlocked {
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Padding(6, 12).
			Background(c.Theme().Surface).Children(func() {
			text(c, s.connectionLabel(), 12, c.Theme().Danger)
			s.authorizationAction(c)
		})
	} else if s.profile.ID != "" && (s.offline || !s.connected || s.connecting) {
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Padding(6, 12).
			Background(c.Theme().Surface).Children(func() {
			text(c, s.connectionLabel(), 12, c.Theme().TextMuted)
			if s.connErr != "" {
				ui.Text(c, s.connErr).FontSize(12).TextColor(c.Theme().Danger).MaxLines(3)
			}
			s.reconnectButton(c)
		})
	} else if s.connErr != "" {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(6, 12).
			Background(c.Theme().Surface).BorderWidth(0, 0, 1, 0).BorderColor(c.Theme().Border).
			Children(func() {
				ui.Text(c, s.connErr).FontSize(12).TextColor(c.Theme().Danger).MaxLines(3).Grow(1)
				if ui.Button(c, i18n.T("Dismiss")).Clicked() {
					s.connErr = ""
				}
			})
	}
}

// hasConnectionNotice reports whether this session has a connection state
// or error worth showing.
func (s *Session) hasConnectionNotice() bool {
	if s.connectionRecovered || s.transportBlocked {
		return true
	}
	if s.profile.ID != "" && (s.offline || !s.connected || s.connecting) {
		return true
	}
	return s.connErr != ""
}

// mobileStatus is the phone's connection notice: a docked bar at the
// bottom of the view, above the bottom navigation or composer, so a
// reconnecting, rejected or reconnected environment never pushes the page
// down or covers its header.
func (s *Session) mobileStatus(c *ui.Context) {
	if !s.hasConnectionNotice() {
		return
	}
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(6).Padding(8, 12).
		Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		if s.connectionRecovered {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, lucide.Check()).FontSize(13).TextColor(t.Success)
				ui.Text(c, i18n.T("Reconnected to the environment.")).FontSize(12).TextColor(t.TextMuted).Grow(1)
				ui.Button(c, i18n.T("Dismiss")).MinHeight(controlMinHeight(c)).OnClick(func() {
					s.connectionRecovered = false
				})
			})
		}
		if s.transportBlocked {
			ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				text(c, s.connectionLabel(), 12, t.Danger)
				s.authorizationAction(c)
			})
		} else if s.profile.ID != "" && (s.offline || !s.connected || s.connecting) {
			ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				text(c, s.connectionLabel(), 12, t.TextMuted)
				if s.connErr != "" {
					ui.Text(c, s.connErr).FontSize(12).TextColor(t.Danger).MaxLines(3)
				}
				s.reconnectButton(c)
			})
		} else if s.connErr != "" {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, s.connErr).FontSize(12).TextColor(t.Danger).MaxLines(3).Grow(1)
				ui.Button(c, i18n.T("Dismiss")).MinHeight(controlMinHeight(c)).OnClick(func() {
					s.connErr = ""
				})
			})
		}
	})
}

// content draws what the header belongs to: the open thread, the
// new-thread page, or the welcome screen.
func (s *Session) content(c *ui.Context) {
	if s.showNewThread && !compact(c) {
		s.newThreadPage(c)
		return
	}
	if s.selected == "" {
		welcome(c, s)
		return
	}
	ui.Row(c).Fill().Children(func() {
		ui.Box(c).Grow(1).MinWidth(0).FillHeight().Clip().Children(func() { s.threadPane(c) })
		if s.workspaceCardVisible(c) {
			s.workspaceCard(c)
		}
	})
}

// welcome is what an environment with nothing open shows.
func welcome(c *ui.Context, s *Session) {
	t := c.Theme()
	_, height := c.Size()
	room := s.middleRoom(c)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().MinHeight(height - windowTitleBarHeight(c)).Center().Padding(16).Children(func() {
			ui.Column(c).MaxWidth(440).WidthPercent(100).AlignItems(ui.Center).Gap(14).Children(func() {
				ui.Image(c, roamMark).Size(42, 42)
				text(c, i18n.T("Welcome to ")+s.envName(), 20, t.Text, 600).TextAlign(ui.Center).MaxLines(2)
				if len(s.projects) == 0 {
					text(c, i18n.T("Create a project to get started."), 13, t.TextMuted).TextAlign(ui.Center)
					ui.PrimaryButton(c, i18n.T("New project")).MinHeight(34).OnClick(s.openNewProject)
					return
				}
				ui.Row(c).Wrap().Justify(ui.Center).Gap(8).FillWidth().Children(func() {
					ui.PrimaryButton(c, i18n.T("New thread")).MinHeight(34).OnClick(s.newSidebarThread)
					ui.Button(c, i18n.T("New project")).MinHeight(34).OnClick(s.openNewProject)
				})
				recent := s.recentThreads()
				if len(recent) == 0 {
					return
				}
				ui.Column(c).FillWidth().Gap(3).Margin(12, 0, 0, 0).Children(func() {
					text(c, i18n.T("Recent threads"), 12, t.TextMuted, 500).Margin(0, 8, 4, 8)
					for _, thread := range recent {
						project, _ := s.projectByID(thread.ProjectID)
						title := thread.Title
						if title == "" {
							title = i18n.T("Untitled thread")
						}
						toolbarButton(c.Key(thread.ID), "").Label(title).Tooltip(project.Name + " · " + title).FillWidth().MinHeight(36).Gap(8).Children(func() {
							projectTile(c, project.Name, 19)
							text(c, title, 13, t.Text, 500).SingleLine().Grow(1).MinWidth(0)
							if room >= 420 {
								faint(c, project.Name, 12).MaxWidth(104).SingleLine().MinWidth(0)
							}
							faint(c, relativeTime(thread.UpdatedAt), 11.5).Shrink(0)
							s.threadProviderIcon(c, thread.Provider)
						}).OnClick(func() { s.selectThread(thread.ID) })
					}
				})
			})
		})
	})
}

// Live updates arrive out of order. Keep only the three newest entries
// without sorting or changing the session's thread list on every frame.
func (s *Session) recentThreads() []*proto.Thread {
	recent := make([]*proto.Thread, 0, 4)
	for i := range s.threads {
		thread := &s.threads[i]
		if thread.Archived || thread.Settled {
			continue
		}
		at := 0
		for at < len(recent) && !thread.UpdatedAt.After(recent[at].UpdatedAt) {
			at++
		}
		if at < 3 {
			recent = slices.Insert(recent, at, thread)
			recent = recent[:min(3, len(recent))]
		}
	}
	return recent
}

// header is the conversation's top bar: the panel toggles, the thread's
// title and branch, and its actions.
func (s *Session) header(c *ui.Context) {
	t := c.Theme()
	if compact(c) {
		s.mobileHeader(c)
		return
	}
	bar := c.TitleBar()
	left, right := float32(16), float32(16)
	if !s.sidebarVisible() {
		left += bar.Left
	}
	if !s.panelVisible() {
		right += bar.Right
	}
	ui.Row(c).AlignItems(ui.Center).Gap(4).Height(windowTitleBarHeight(c)).Shrink(0).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).
		Padding(6, right, 6, left).DragWindow().Children(func() {
		if !s.sidebarVisible() {
			s.sidebarToggle(c)
		}
		width, _ := c.Size()
		_, room, _ := s.desktopPaneWidths(width)
		showHistory := s.manager != nil && !s.showNewThread && room-left-right >= 420
		if showHistory {
			s.manager.historyButtons(c)
		}
		s.headerTitle(c)
		if s.detail.Thread.ID != "" && !s.showNewThread {
			available := room - left - right
			if available >= 640 && !s.find.open {
				iconBtn(c, lucide.Search(), i18n.T("Find in thread"), s.openThreadFind).KeyShortcuts(ui.Cmd, ui.KeyF).Shrink(0)
			}
			if !s.workspaceCardVisible(c) && s.detail.Git != nil && s.detail.Git.Repo {
				s.branchMenuButton(c)
			}
			if s.workspaceCardFits(c) {
				iconBtnSel(c, lucide.FileText(), i18n.T("Toggle workspace details"), !s.workspaceHidden, s.toggleWorkspaceCard).Shrink(0)
			}
			showFocus := s.focusMode || available >= 520
			if showFocus {
				icon := lucide.Maximize()
				if s.focusMode {
					icon = lucide.Minimize()
				}
				iconBtnSel(c, icon, s.focusModeLabel(), s.focusMode, s.toggleFocusMode).Shrink(0).KeyShortcuts(ui.Cmd|ui.Shift, ui.KeyL)
			}
			toolbarButton(c, "").Label(i18n.T("Thread actions")).
				Size(30, 30).Padding(0).Shrink(0).Tooltip(i18n.T("Thread actions")).Children(func() {
				ui.Icon(c, lucide.Ellipsis()).FontSize(16)
			}).PopoverMenuButton(func(m *ui.Menu) {
				if !showHistory && s.manager != nil {
					_, prev := s.manager.historyTarget(-1)
					_, next := s.manager.historyTarget(1)
					if m.Item(i18n.T("Previous thread")).Shortcut(ui.Cmd, ui.KeyBracketLeft).Disabled(prev == nil).Chosen() {
						s.manager.navigateThread(-1)
					}
					if m.Item(i18n.T("Next thread")).Shortcut(ui.Cmd, ui.KeyBracketRight).Disabled(next == nil).Chosen() {
						s.manager.navigateThread(1)
					}
					m.Separator()
				}
				if m.Item(i18n.T("Find in thread")).Shortcut(ui.Cmd, ui.KeyF).Chosen() {
					s.openThreadFind()
				}
				if m.Item(i18n.T("Jump to prompt")).Shortcut(ui.Cmd|ui.Shift, ui.KeyJ).Chosen() {
					s.openPrompts()
				}
				if !showFocus && m.Item(s.focusModeLabel()).Shortcut(ui.Cmd|ui.Shift, ui.KeyL).Chosen() {
					s.toggleFocusMode()
				}
				if m.Item(i18n.T("Run history")).Chosen() {
					s.openRuns()
				}
				if m.Item(i18n.T("Open in editor")).Chosen() {
					s.openInEditor()
				}
				if m.Item(i18n.T("Changes in this thread")).Chosen() {
					s.openDiff()
				}
				m.Separator()
				s.threadMenu(m, s.detail.Thread)
			})
		}
		right := toolbarButton(c, "").Label(i18n.T("Toggle right panel")).KeyShortcuts(ui.Cmd|ui.Shift, ui.KeyB).
			Size(30, 30).Padding(0).Shrink(0).Tooltip(i18n.T("Toggle right panel")).Children(func() {
			ui.Icon(c, lucide.PanelRight()).FontSize(16)
		})
		if right.Clicked() {
			s.setRightOpen(!s.panelVisible())
		}
		if s.panelVisible() {
			right.Background(t.SurfaceHover)
		}
	})
}

// headerTitle names the open thread, or the page the workspace shows.
func (s *Session) headerTitle(c *ui.Context) {
	t := c.Theme()
	if s.showNewThread && !compact(c) {
		ui.Row(c).AlignItems(ui.Center).Gap(7).Grow(1).MinWidth(0).Children(func() {
			text(c, i18n.T("New thread"), 14, t.Text, 600).SingleLine().Grow(1).MinWidth(0)
			if toolbarButton(c, i18n.T("Cancel")).Clicked() {
				s.showNewThread = false
			}
		})
		return
	}
	d := s.detail
	if d.Thread.ID == "" {
		ui.Row(c).Gap(6).Grow(1).MinWidth(0).AlignItems(ui.Center).Children(func() {
			s.environmentStatus(c)
		})
		return
	}
	width, _ := c.Size()
	_, room, _ := s.desktopPaneWidths(width)
	projectName := ""
	if project, ok := s.projectByID(d.Thread.ProjectID); ok {
		projectName = project.Name
	}
	ui.Row(c).AlignItems(ui.Center).Gap(7).Grow(1).MinWidth(0).Children(func() {
		if projectName != "" && room >= 420 {
			projectTile(c, projectName, 17)
		}
		if projectName != "" && room >= 600 {
			ui.Text(c, projectName).FontSize(13.5).FontWeight(500).TextColor(t.TextMuted).
				SingleLine().MaxWidth(130).MinWidth(0).Tooltip(projectName)
			faint(c, "/", 12)
		}
		ui.Text(c, d.Thread.Title).FontSize(14).FontWeight(600).TextColor(t.Text).
			SingleLine().Grow(1).MinWidth(0).Tooltip(d.Thread.Title)
		if !s.workspaceCardVisible(c) {
			s.environmentStatus(c)
		}
	})
}

// projectByID finds one of the environment's projects.
func (s *Session) projectByID(id string) (proto.Project, bool) {
	if id == "" {
		return proto.Project{}, false
	}
	for _, project := range s.projects {
		if project.ID == id {
			return project, true
		}
	}
	return proto.Project{}, false
}

// environmentStatus is the quiet route chip beside the title: the
// environment and how it is reached. Narrow panes keep only its glyph.
func (s *Session) environmentStatus(c *ui.Context) {
	t := c.Theme()
	kind, label := s.connectionStatus()
	if label == "" {
		return
	}
	width, _ := c.Size()
	_, room, _ := s.desktopPaneWidths(width)
	showLabel := room >= 560
	chip := ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Tooltip(label)
	if showLabel {
		chip.Padding(2, 6).Radius(6).Background(t.Surface)
	}
	chip.Children(func() {
		// How the environment is reached is a route type: its glyph says
		// whether the client talks to it directly or through Relay, and
		// the label keeps the words when there is room.
		switch kind {
		case "direct", "connected":
			ui.Icon(c, lucide.Link()).FontSize(12).TextColor(t.TextMuted)
		case "relay":
			ui.Icon(c, lucide.Network()).FontSize(12).TextColor(t.TextMuted)
		default:
			if s.offline {
				ui.Icon(c, lucide.CloudOff()).FontSize(11).TextColor(t.TextMuted)
			}
		}
		if showLabel {
			text(c, label, 10.5, t.TextMuted).SingleLine()
		}
	})
}

func (s *Session) currentBranchLabel() string {
	branch := s.detail.Thread.Branch
	if s.detail.Git != nil && s.detail.Git.Branch != "" {
		branch = s.detail.Git.Branch
	}
	if branch == "" {
		branch = i18n.T("Detached HEAD")
	}
	return branch
}

func (s *Session) showBranchPicker() {
	s.showBranches = true
	s.loadBranches(s.selected)
}

// branchMenuButton shows and switches the thread's branch.
func (s *Session) branchMenuButton(c *ui.Context) {
	branch := s.currentBranchLabel()
	width, _ := c.Size()
	_, room, _ := s.desktopPaneWidths(width)
	toolbarButton(c, "").Label(i18n.T("Branch") + " " + branch).Shrink(0).Tooltip(branch).Children(func() {
		ui.Icon(c, lucide.GitBranch()).FontSize(14)
		if room >= 600 {
			ui.Text(c, branch).SingleLine().MaxWidth(140)
		}
	}).OnClick(s.showBranchPicker)
}
