package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
)

// narrowView is the phone layout: the list of threads, or the open
// thread with a way back to the list.
//
// The phone layout draws the same views as the desktop one, arranged
// for a narrow screen: a list of threads, the open conversation, and the
// pages in between.
func (s *Session) narrowView(c *ui.Context) {
	if s.showNewThread {
		s.mobileNewThread(c)
		return
	}
	if s.selected != "" {
		if s.mobileSurface != "" {
			s.mobileSurfaceView(c)
			return
		}
		ui.Column(c).Fill().Children(func() {
			if !s.find.open {
				s.mobileHeader(c)
			}
			ui.Box(c.Key("mobile-thread")).Grow(1).FillWidth().Clip().Children(func() {
				s.threadPane(c)
			})
			s.mobileStatus(c)
		})
		return
	}
	s.mobileHomeScreen(c)
}

// mobileHeader is the open thread's top bar on a phone: back, the title
// and the entries to its surfaces.
func (s *Session) mobileHeader(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).AlignItems(ui.Center).Gap(2).Padding(6, 6).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		iconBtn(c, lucide.ArrowLeft(), i18n.T("Back to the thread list"), s.leaveMobileThread)
		title := s.detail.Thread.Title
		if title == "" {
			title = i18n.T("Thread")
		}
		ui.Text(c, title).FontSize(16).FontWeight(600).TextColor(t.Text).MaxLines(2).FixedLineHeight(20).Grow(1).MinWidth(0)
		if s.detail.Thread.ID != "" {
			iconBtn(c, lucide.Folder(), i18n.T("Files"), func() {
				s.openMobileSurface("files")
			})
			// The git controls of the phone: the branch it works on, the
			// changes it has, and the commit that sends them.
			iconBtn(c, lucide.GitBranch(), i18n.T("Git controls"), nil).
				PopoverMenuButton(func(m *ui.Menu) {
					if m.Item(i18n.T("Branches")).Chosen() {
						s.showBranches = true
						s.loadBranches(s.selected)
					}
					if m.Item(i18n.T("Commit & push")).Chosen() {
						s.openMobileCommit(false)
					}
					if m.Item(i18n.T("Review changes")).Chosen() {
						s.openMobileSurface("diff")
					}
				})
			iconBtn(c, lucide.Terminal(), i18n.T("Terminal"), func() {
				s.openMobileSurface("terminal")
			})
			iconBtn(c, lucide.Ellipsis(), i18n.T("Thread actions"), nil).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item(i18n.T("Find in thread")).Chosen() {
					s.openThreadFind()
				}
				if m.Item(i18n.T("Rename thread…")).Chosen() {
					s.askRenameThread(s.detail.Thread)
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
				if m.Item(i18n.T("Delete thread")).Danger().Chosen() {
					s.askDeleteThread(s.detail.Thread)
				}
			})
		}
	})
}

// Keep the composer within thumb reach. When the keyboard opens, give
// the greeting's space to the draft before scrolling the controls.
func (s *Session) mobileNewThread(c *ui.Context) {
	t := c.Theme()
	target := s.newThreadTarget()
	if target == nil {
		target = s
	}
	create := func() { s.createPreparedThread(strings.TrimSpace(target.newThreadPrompt) != "") }
	disabled := target.threadBusy || target.newThreadProj == ""
	width, height := c.Size()
	top, right, bottom, left := c.SafeArea()
	const headerHeight = 56
	viewport := max(float32(0), height-top-bottom-headerHeight)
	// Reserve the workspace row, tool buttons and card padding first.
	lines := min(8, max(1, int((viewport-160)/22)))
	room := viewport
	if target.newThreadPrompt != "" {
		room -= float32(lines-1) * 22
	}
	inset := float32(16)
	if width-left-right < 370 {
		inset = 12
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(headerHeight).Shrink(0).AlignItems(ui.Center).Padding(6, inset-6).Children(func() {
			ui.Row(c).Width(74).Children(func() {
				ui.ButtonBase(c).Label(i18n.T("Cancel new thread")).Size(44, 44).Center().Children(func() {
					ui.Box(c).Size(32, 32).Radius(16).Background(t.Surface).Center().Children(func() {
						ui.Icon(c, lucide.X()).FontSize(18).TextColor(t.Text)
					})
				}).OnClick(func() { s.showNewThread = false })
			})
			text(c, i18n.T("New thread"), 17, t.Text, 600).Grow(1).TextAlign(ui.Center).SingleLine()
			ui.Row(c).Width(74).Justify(ui.End).Children(func() {
				toolbarButton(c, i18n.T("Create")).FontSize(15).FontWeight(600).MinHeight(44).
					TextColor(t.Accent).Disabled(disabled).OnClick(create)
			})
		})
		ui.Scroll(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().MinHeight(viewport).Padding(8, inset, 14, inset).Children(func() {
				focus := false
				ui.Box(c).Grow(1).FillWidth().Center().Children(func() {
					if room >= 340 {
						focus = target.mobileThreadGreeting(c, room >= 440)
					}
				})
				ui.Column(c.Key("thread-start")).FillWidth().Gap(10).Children(func() {
					target.newThreadContext(c, s.openNewProjectForThread)
					target.composerCard(c, composerSpec{
						Draft:        &target.newThreadPrompt,
						Label:        i18n.T("New thread message"),
						Placeholder:  i18n.T("Describe a task or ask a question…"),
						FocusEnd:     focus,
						FocusLines:   3,
						MaxLines:     lines,
						AllowEmpty:   true,
						SendDisabled: disabled,
						SendLabel:    i18n.T("Create thread"),
						OnSend:       create,
						Attachments:  target.newThreadAttachmentChips,
						Accessory:    target.pickNewThreadAttachments,
						Controls:     target.newThreadControls,
						OnDropFiles:  target.attachNewThreadPaths,
						OnPaste:      target.pasteNewThread,
					})
				})
			})
		})
		target.mobileStatus(c)
	})
}

// A starter only fills an empty draft. The reader can edit it before sending.
func (s *Session) mobileThreadGreeting(c *ui.Context, roomy bool) bool {
	t := c.Theme()
	project, _ := s.projectByID(s.newThreadProj)
	subtitle := i18n.T("Choose a project to get started.")
	if project.Name != "" {
		subtitle = i18n.T("Start a new thread in %s.", project.Name)
	}
	focus := false
	ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, 0, 20, 0).Gap(7).Children(func() {
		if roomy {
			ui.Box(c).Size(76, 76).Radius(38).Background(ui.Hex("#31b781").Alpha(0.08)).Center().Margin(0, 0, 10, 0).Children(func() {
				ui.Image(c, roamMark).Size(52, 52)
				ui.Icon(c, lucide.Sparkles()).Absolute().Top(1).Right(-9).FontSize(18).TextColor(ui.Hex("#46b68c"))
				ui.Box(c).Absolute().Left(-5).Bottom(12).Size(6, 6).Radius(3).Background(ui.Hex("#75d6ac"))
			})
		}
		text(c, i18n.T("What should we build?"), 25, t.Text, 650).TextAlign(ui.Center)
		text(c, subtitle, 14, t.TextMuted).TextAlign(ui.Center).MaxLines(2)
		if !roomy || s.newThreadPrompt != "" || s.threadBusy || project.ID == "" {
			return
		}
		ui.Row(c).Gap(8).Margin(16, 0, 0, 0).MaxWidthPercent(100).Children(func() {
			starter := func(icon *ui.SVG, label, prompt string) {
				b := toolbarButton(c, "").Label(label).MinHeight(44).MinWidth(0).Padding(6, 11).Gap(6).Radius(22).
					Border(1, t.Border).Children(func() {
					ui.Icon(c, icon).FontSize(15).TextColor(t.TextMuted).Shrink(0)
					text(c, label, 12.5, t.Text, 500).SingleLine().MinWidth(0)
				})
				if b.Clicked() {
					s.newThreadPrompt, focus = prompt, true
				}
			}
			starter(lucide.FolderOpen(), i18n.T("Explore project"), i18n.T("Explain how this project is organized and where to start reading the code."))
			starter(lucide.Lightbulb(), i18n.T("Plan a feature"), i18n.T("Help me plan this feature: "))
		})
	})
	return focus
}

// mobileSurfaceView is a phone surface shown over the thread.
//
// The phone shows a surface over the conversation, as the desktop
// shows it beside it.
func (s *Session) mobileSurfaceView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Padding(6, 10).
			BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			iconBtn(c, lucide.ArrowLeft(), i18n.T("Back to the thread"), func() {
				s.closeMobileSurface()
			})
			text(c, s.surfaceTitle(s.mobileSurface), 17, t.Text, 600).Grow(1)
		})
		ui.Box(c).Grow(1).FillWidth().Children(func() {
			s.surfaceView(c)
		})
		s.mobileStatus(c)
	})
}

// dialogs draws the shared desktop and mobile dialogs above the session view.
func (s *Session) dialogs(c *ui.Context) {
	newProjectDialog(c, s)
	approvalDialog(c, s)
	renameDeleteDialogs(c, s)
	paletteDialog(c, s)
	branchesDialog(c, s)
	runsDialog(c, s)
	diffDialog(c, s)
	editMessageDialog(c, s)
	promptArgsDialog(c, s)
	customModelDialog(c, s)
	dirsDialog(c, s)
	devicesDialog(c, s)
	restoreDialog(c, s)
	fileEntryDialog(c, s)
	settingsDialog(c, s)
	if s.manager == nil {
		credentialsDialog(c, s)
	}
	environmentAliasDialog(c, s)
	s.mobileCommitSheet(c)
}
