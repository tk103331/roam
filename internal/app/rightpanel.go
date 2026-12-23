package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/netimage"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

// surfaceShortcut binds one single-key desktop shortcut to a surface.
type surfaceShortcut struct {
	name  string
	label string
	key   ui.Key
}

// desktopSurfaceShortcuts are the quick keys shown on the surface
// picker and in the shortcuts settings page.
var desktopSurfaceShortcuts = []surfaceShortcut{
	{"browser", "B", ui.KeyB},
	{"terminal", "T", ui.KeyT},
	{"files", "F", ui.KeyF},
	{"diff", "D", ui.KeyD},
	{"graph", "G", ui.KeyG},
	{"pr", "P", ui.KeyP},
	{"preview", "V", ui.KeyV},
	{"device", "M", ui.KeyM},
	{"sidechat", "S", ui.KeyS},
}

// keycap draws a single keyboard key as a small rounded cap.
func keycap(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	return ui.Box(c).MinWidth(21).Height(21).Padding(0, 5).Radius(5).
		Background(t.SurfaceHover).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted).
			Font("monospace").SingleLine()
	})
}

// rightPanel is the surfaces panel on the right of the conversation: the
// files, the terminal, the pull requests and the other surfaces the
// thread works with.
func rightPanel(c *ui.Context, s *Session) {
	t := c.Theme()
	left, right := float32(8), c.TitleBar().Right+8
	if s.rightExpanded && !s.sidebarOpen {
		left += c.TitleBar().Left
	}
	width, _ := c.Size()
	_, _, panel := s.desktopPaneWidths(width)
	// On Windows a narrow tool pane can be almost entirely occupied by
	// native window buttons. Put the tabs below them in that case.
	secondRow := !s.rightExpanded && panel-right < 250
	stripWidth := panel - right - left - 102 // reserve the three panel buttons
	if secondRow {
		stripWidth = panel - 16
	}
	if len(s.tabs) > 1 {
		stripWidth -= 34 // tab menu
	}
	labelWidth := float32(145)
	if !s.rightExpanded {
		labelWidth = min(labelWidth, max(36, stripWidth-62))
	}
	activeOnly := !s.rightExpanded && (stripWidth < 180 || len(s.fileTabs) > 0 && stripWidth < 260)
	tabStrip := func() {
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
				tabs := s.tabs
				if len(tabs) == 0 {
					text(c, i18n.T("Surfaces"), 13, t.TextMuted, 500).MarginStart(6)
				}
				for _, name := range tabs {
					name := name
					selected := name == s.surface
					// Use the tab menu for overflow rather than leaving a
					// detached close button beside the active document.
					if !selected && activeOnly {
						continue
					}
					title := s.surfaceTitle(name)
					tab := ui.Row(c.Key(name)).AlignItems(ui.Center).Gap(0).Padding(0, 3, 0, 0).
						Radius(7).Shrink(0).Children(func() {
						b := toolbarButton(c, "").Label(title).Children(func() {
							color := t.TextMuted
							if selected {
								color = t.Text
							}
							ui.Icon(c, s.surfaceIcon(name)).FontSize(12).TextColor(color)
							ui.Text(c, title).FontSize(12).TextColor(color).SingleLine().MaxWidth(labelWidth)
						})
						if doc := s.fileTabs[name]; doc != nil {
							b.Tooltip(doc.file.Path).ContextMenu(s.fileTabMenu(name))
						}
						b.OnClick(func() { s.openSurface(name) })
						iconBtn(c, lucide.X(), i18n.T("Close ")+title, func() {
							s.closeSurface(name)
						}).Size(22, 22).MinHeight(0).Radius(5)
					})
					if selected {
						tab.Background(t.Accent.Alpha(0.09))
						if s.revealTab {
							tab.ScrollIntoView()
							s.revealTab = false
						}
					}
				}
			})
		})
		if len(s.tabs) > 1 {
			iconBtn(c, lucide.ChevronDown(), i18n.T("Open tabs"), nil).PopoverMenuButton(func(m *ui.Menu) {
				for _, name := range s.tabs {
					label := s.surfaceTitle(name)
					if tab := s.fileTabs[name]; tab != nil {
						label = tab.file.Path
					}
					if m.Item(label).Checked(name == s.surface).Chosen() {
						s.openSurface(name)
					}
				}
			})
		}
	}
	ui.Column(c).Bind(&s.panelHandle).Fill().Background(t.Background).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Height(windowTitleBarHeight(c)).Shrink(0).Gap(4).
			BorderWidth(0, 0, 1, 0).BorderColor(t.Border).
			Padding(5, right, 5, left).DragWindow().Children(func() {
			if s.rightExpanded && !s.sidebarOpen {
				s.sidebarToggle(c)
			}
			if secondRow {
				ui.Spacer(c)
			} else {
				tabStrip()
			}
			iconBtn(c, lucide.Plus(), i18n.T("Add surface"), nil).PopoverMenuButton(func(m *ui.Menu) {
				for _, shortcut := range desktopSurfaceShortcuts {
					if shortcut.name == s.surface {
						continue
					}
					item := m.Item(s.surfaceTitle(shortcut.name)).Shortcut(0, shortcut.key)
					if item.Chosen() {
						s.openSurface(shortcut.name)
					}
				}
			})
			if s.rightExpanded {
				iconBtn(c, lucide.Minimize(), i18n.T("Restore split view"), func() { s.rightExpanded, s.revealTab = false, true })
			} else {
				iconBtn(c, lucide.Maximize(), i18n.T("Expand right panel"), func() { s.rightExpanded = true })
			}
			iconBtn(c, lucide.PanelRight(), i18n.T("Close right panel"), func() { s.setRightOpen(false) }).KeyShortcuts(ui.Cmd|ui.Shift, ui.KeyB)
		})
		if secondRow && len(s.tabs) > 0 {
			ui.Row(c).AlignItems(ui.Center).Gap(4).Padding(4, 8).Shrink(0).Children(tabStrip)
		}
		ui.Box(c).Grow(1).FillWidth().Clip().Children(func() {
			s.surfaceView(c)
		})
	})
}

// surfaceTitle names a surface the way its tab does.
func (s *Session) surfaceTitle(name string) string {
	if tab := s.fileTabs[name]; tab != nil {
		base := path.Base(tab.file.Path)
		for _, other := range s.fileTabs {
			if other != tab && path.Base(other.file.Path) == base {
				return tab.file.Path
			}
		}
		return base
	}
	switch name {
	case "files":
		return i18n.T("Files")
	case "diff":
		return i18n.T("Diff")
	case "patch":
		if s.patchDiffShort != "" {
			return i18n.T("Diff") + " · " + s.patchDiffShort
		}
		return i18n.T("Diff")
	case "graph":
		return i18n.T("Git graph")
	case "pr":
		return i18n.T("Pull request")
	case "browser":
		return i18n.T("Browser")
	case "preview":
		return i18n.T("Preview")
	case "terminal":
		return i18n.T("Terminal")
	case "device":
		return i18n.T("Devices")
	case "sidechat":
		return i18n.T("Side chat")
	}
	return name
}

// surfaceIcon picks a surface tab's glyph.
func (s *Session) surfaceIcon(name string) *ui.SVG {
	if s.fileTabs[name] != nil {
		return lucide.FileText()
	}
	switch name {
	case "files":
		return lucide.Folder()
	case "diff", "patch":
		return lucide.GitCompare()
	case "graph":
		return lucide.GitBranch()
	case "pr":
		return lucide.GitPullRequest()
	case "browser":
		return lucide.Globe()
	case "preview":
		return lucide.MonitorPlay()
	case "device":
		return lucide.MonitorSmartphone()
	case "sidechat":
		return lucide.MessageCircleMore()
	case "terminal":
		return lucide.Terminal()
	}
	return lucide.PanelRight()
}

// surface draws the pane the tab strip chose.
func (s *Session) surfaceView(c *ui.Context) {
	if tab := s.fileTabs[s.surface]; tab != nil {
		s.fileTabSurface(c, s.surface, tab)
		return
	}
	switch s.surface {
	case "files":
		s.filesSurface(c)
	case "terminal":
		s.terminalSurface(c)
	case "pr":
		s.pullRequestSurface(c)
	case "preview":
		s.previewSurface(c)
	case "device":
		s.deviceSurface(c)
	case "sidechat":
		s.sideChatSurface(c)
	case "browser":
		s.browserSurface(c)
	case "diff":
		s.workingDiffSurface(c)
	case "patch":
		s.patchDiffSurface(c)
	case "graph":
		s.graphSurface(c)
	default:
		s.surfacePicker(c)
	}
}

// surfacePicker keeps an empty panel useful after its last tab closes.
func (s *Session) surfacePicker(c *ui.Context) {
	t := c.Theme()
	_, height := c.Size()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().MinHeight(height-windowTitleBarHeight(c)).Center().Padding(12, 20, 40, 20).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(312).Gap(2).Children(func() {
				text(c, i18n.T("Open a surface"), 15, t.Text, 600).AlignSelf(ui.Center).Margin(0, 0, 11, 0)
				if s.selected != "" && !s.showNewThread {
					label := i18n.T("Quick open file")
					toolbarButton(c, "").Label(label).FillWidth().MinHeight(36).Gap(9).Padding(6, 10).
						Border(1, t.Border).Margin(0, 0, 8, 0).KeyShortcuts(ui.Cmd, ui.KeyP).Children(func() {
						ui.Icon(c, lucide.Search()).FontSize(15)
						text(c, label, 13, t.TextMuted).SingleLine().Grow(1).MinWidth(0)
						keycap(c, ui.ShortcutText(ui.Cmd, ui.KeyP))
					}).OnClick(s.openFilePicker)
				}
				for _, shortcut := range desktopSurfaceShortcuts {
					title := s.surfaceTitle(shortcut.name)
					toolbarButton(c, "").Label(title).FillWidth().MinHeight(max(34, controlMinHeight(c))).
						Padding(6, 10).Gap(10).KeyShortcuts(0, shortcut.key).Children(func() {
						ui.Icon(c, s.surfaceIcon(shortcut.name)).FontSize(16).TextColor(t.Text)
						text(c, title, 14, t.Text).SingleLine().Grow(1).MinWidth(0)
						keycap(c, shortcut.label)
					}).OnClick(func() { s.openSurface(shortcut.name) })
				}
			})
		})
	})
}

// filesSurface lists the checkout's files, and shows the file chosen.
func (s *Session) filesSurface(c *ui.Context) {
	t := c.Theme()
	if s.selected == "" {
		ui.Column(c).Fill().Center().Padding(10).Children(func() {
			faint(c, i18n.T("Pick a thread to browse its files."), 12)
		})
		return
	}
	if s.fileSelected != "" {
		file := s.file
		ui.Column(c).Fill().Padding(10).Gap(6).Children(func() {
			s.filePreview(c, s.fileSelected, file, &s.treeView, filePosition{}, s.closeFilePreview, nil)
		})
		return
	}
	path := s.filesPath
	ui.Column(c).Fill().Padding(12).Gap(10).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
			up := iconBtn(c, lucide.ChevronUp(), i18n.T("Parent folder"), s.parentFolder)
			if path == "" {
				up.Disabled(true)
			}
			ui.Text(c, "/"+path).FontSize(11.5).Font("monospace").TextColor(t.TextMuted).
				SingleLine().Grow(1).MinWidth(0)
			if !compact(c) {
				iconBtn(c, lucide.Search(), i18n.T("Quick open file"), s.openFilePicker).KeyShortcuts(ui.Cmd, ui.KeyP)
			}
			iconBtn(c, lucide.Plus(), i18n.T("New file or folder"), nil).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item(i18n.T("New file")).Chosen() {
					s.openFileEntry("file", path, "")
				}
				if m.Item(i18n.T("New folder")).Chosen() {
					s.openFileEntry("folder", path, "")
				}
			})
			iconBtn(c, lucide.RefreshCw(), i18n.T("Refresh files"), func() { s.loadFiles(path) })
		})
		if s.rightBusy {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(14, 14).Label(i18n.T("Loading files"))
				faint(c, i18n.T("Loading files…"), 11.5)
			})
		}
		if s.rightErr != "" {
			errorNote(c, s.rightErr)
		}
		ui.Scroll(c).Grow(1).Gap(1).Children(func() {
			if len(s.filesEntries) == 0 && !s.rightBusy {
				faint(c, i18n.T("This folder is empty."), 12)
			}
			for _, entry := range s.filesEntries {
				entry := entry
				icon := lucide.FileText()
				if entry.Directory {
					icon = lucide.Folder()
				}
				row := clickableRow(c, entry.Name, func() {
					ui.Icon(c, icon).FontSize(15).TextColor(t.TextMuted)
					ui.Text(c, entry.Name).FontSize(13).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
					if !entry.Directory {
						faint(c, humanSize(entry.Size), 10.5)
					}
				}).AlignItems(ui.Center).Gap(8).Padding(6, 8).MinHeight(controlMinHeight(c)).Radius(6)
				if s.filesSelected == entry.Path {
					row.Background(t.Surface)
				} else if row.Hovered() {
					row.Background(t.SurfaceHover)
				}
				row.ContextMenu(s.fileTreeMenu(c, entry))
				openEntry := func() {
					if entry.Directory {
						s.loadFiles(entry.Path)
						return
					}
					s.openFileTab(entry.Path)
				}
				phone := compact(c) && touch(c)
				if row.DoubleClicked() || (phone && row.Clicked()) {
					openEntry()
				} else if row.Clicked() {
					s.filesSelected = entry.Path
				}
			}
		})
	})
}

// diffLayoutChoice switches the diff viewers between unified and
// side-by-side, keeping the choice.
func (s *Session) diffLayoutChoice(c *ui.Context) {
	if compact(c) {
		return
	}
	t := c.Theme()
	ui.Row(c).Gap(1).Shrink(0).Children(func() {
		for _, opt := range []struct {
			label, short string
			split        bool
		}{{i18n.T("Single column"), i18n.T("Single"), false},
			{i18n.T("Two columns"), i18n.T("Split"), true}} {
			opt := opt
			b := toolbarButton(c, "").Label(opt.label).Tooltip(opt.label).
				Padding(2, 6).MinHeight(22).Shrink(0).Children(func() {
				ui.Text(c, opt.short).FontSize(10.5)
			})
			if s.diffSplit == opt.split {
				b.Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
			}
			b.OnClick(func() { s.setDiffSplit(opt.split) })
		}
	})
}

// filePreview shows one file: an image, rendered markdown, or code. The
// Files surface and the file tab share it.
func (s *Session) filePreview(c *ui.Context, path string, file proto.WorkspaceFile, view *fileView, jump filePosition, back, reload func()) {
	t := c.Theme()
	kind := fileKind(path, file.Mime)
	canToggle := !compact(c) && !file.Binary && file.Content != "" && (kind != "text" || strings.EqualFold(filepath.Ext(path), ".json"))
	if canToggle && jump.line > 0 && !view.source {
		view.toggleSource()
	}
	if view.source {
		kind = "text"
	}
	if kind == "text" && !file.Binary && file.Content != "" {
		view.prepare(path, file.Content, s.fileWrap, !compact(c))
	}
	fileFocused := s.panelHandle.FocusWithin(c) || (s.rightExpanded && !s.sidebarSearch.Focused(c))
	if view.editor != nil && !compact(c) {
		switch {
		case jump.line > 0:
			jump.reveal(view.editor)
		case fileFocused && c.Shortcut(ui.Cmd, ui.KeyF):
			view.editor.Run(editor.Find)
		case fileFocused && c.Shortcut(ui.Ctrl, ui.KeyG):
			view.editor.Run(editor.GoToLine)
		}
	}
	s.fileViewerHeader(c, path, file, view, canToggle, back, reload)
	switch {
	case kind == "image":
		netimage.Image(c, s.rawFileURL(path)).FillWidth().AspectRatio(4.0 / 3.0).Radius(6)
	case kind == "markdown":
		ui.Scroll(c).TrackScroll(&view.scroll).Grow(1).Children(func() {
			markdown.View(c, s.markdownPreview(file.Content, path), &s.md).FillWidth()
		})
	case file.Binary:
		ui.Column(c).Grow(1).AlignItems(ui.Start).Gap(8).Children(func() {
			ui.Icon(c, lucide.FileText()).FontSize(24).TextColor(t.TextMuted)
			faint(c, i18n.T("No preview for this file."), 12)
			ui.Button(c, "").Label(i18n.T("Open outside Roam")).Children(func() {
				ui.Icon(c, lucide.ExternalLink()).FontSize(15)
				ui.Text(c, i18n.T("Open outside Roam"))
			}).OnClick(func() { c.OpenURL(s.rawFileURL(path)) })
		})
	case file.Content == "":
		faint(c, i18n.T("This file is empty."), 12)
	case view.editor != nil:
		e := editor.View(c, view.editor).Grow(1).FillWidth().MinHeight(0)
		if jump.line > 0 {
			// A jump is an explicit request to read the file, so keep the
			// focus here even when a closing quick-open dialog gave it back
			// to the composer.
			e.Focus()
		}
	default:
		ui.Scroll(c).TrackScroll(&view.scroll).Grow(1).Children(func() {
			ui.Text(c, view.text).FontSize(11.5).FixedLineHeight(16).Font("monospace").
				TextColor(t.Text).Selectable().FillWidth()
		})
	}
}

// setFileWrap switches the file viewer's soft wrap, and remembers it.
func (s *Session) setFileWrap(wrap bool) {
	if s.fileWrap == wrap {
		return
	}
	s.fileWrap = wrap
	if s.store != nil {
		_ = s.store.SetItem("fileWrap", strconv.FormatBool(wrap))
	}
}

// fileViewerHeader is a file preview's toolbar: back (when the file was
// opened inside Files), its path and size, and its actions. On a phone
// the actions gather into one menu so the path keeps its room.
func (s *Session) fileViewerHeader(c *ui.Context, path string, file proto.WorkspaceFile, view *fileView, canToggle bool, back, reload func()) {
	t := c.Theme()
	code := view.editor
	ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
		if back != nil {
			iconBtn(c, lucide.ChevronLeft(), i18n.T("Back to files"), back).Shrink(0)
		} else {
			ui.Icon(c, lucide.FileText()).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		}
		ui.Text(c, path).FontSize(13).FontWeight(500).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0).Tooltip(path)
		width, _ := c.Size()
		_, _, panel := s.desktopPaneWidths(width)
		if compact(c) || s.rightExpanded || panel >= 460 || code == nil {
			faint(c, humanSize(file.Size), 10.5)
		}
		if !compact(c) && code != nil {
			toolbarButton(c, cursorPosition(code).String()).Label(i18n.T("Go to line")).Tooltip(i18n.T("Go to line")+" · Ctrl G").
				KeyShortcuts(ui.Ctrl, ui.KeyG).Shrink(0).OnClick(func() { code.Run(editor.GoToLine) })
			iconBtn(c, lucide.Search(), i18n.T("Find in file"), func() { code.Run(editor.Find) }).KeyShortcuts(ui.Cmd, ui.KeyF)
			s.fileWrapButton(c)
		}
		if compact(c) || canToggle || (!s.rightExpanded && panel < 350) {
			iconBtn(c, lucide.Ellipsis(), i18n.T("File actions"), nil).Shrink(0).PopoverMenuButton(func(m *ui.Menu) {
				if canToggle && m.Item(i18n.T("Show source")).Checked(view.source).Chosen() {
					view.toggleSource()
				}
				if compact(c) && code != nil {
					if m.Item(i18n.T("Find in file")).Chosen() {
						code.Run(editor.Find)
					}
					if m.Item(i18n.T("Wrap")).Checked(s.fileWrap).Chosen() {
						s.setFileWrap(!s.fileWrap)
					}
				}
				if m.Item(i18n.T("Open file")).Chosen() {
					c.OpenURL(s.rawFileURL(path))
				}
				if reload != nil && m.Item(i18n.T("Reload file")).Chosen() {
					reload()
				}
			})
			return
		}
		iconBtn(c, lucide.ExternalLink(), i18n.T("Open file"), func() {
			c.OpenURL(s.rawFileURL(path))
		})
		if reload != nil {
			iconBtn(c, lucide.RefreshCw(), i18n.T("Reload file"), reload)
		}
	})
}

// fileWrapButton toggles soft wrap in the file viewer.
func (s *Session) fileWrapButton(c *ui.Context) {
	t := c.Theme()
	b := toolbarButton(c, "").Label(i18n.T("Wrap")).Padding(2, 6).MinHeight(22).Shrink(0).Children(func() {
		ui.Text(c, i18n.T("Wrap")).FontSize(10.5)
	})
	if s.fileWrap {
		b.Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
	}
	b.OnClick(func() { s.setFileWrap(!s.fileWrap) })
}

// fileTabSurface is the tab a file opened from the Files tree shows.
func (s *Session) fileTabSurface(c *ui.Context, key string, tab *fileTab) {
	reload := func() { s.loadFileTab(key) }
	if tab.busy {
		ui.Row(c).Padding(12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(14, 14).Label(i18n.T("Loading file"))
			faint(c, i18n.T("Loading file…"), 11.5)
		})
		return
	}
	if tab.err != "" {
		ui.Column(c).Fill().Padding(12).Gap(8).Children(func() {
			errorNote(c, tab.err)
			ui.Button(c, i18n.T("Retry")).MinHeight(controlMinHeight(c)).OnClick(reload)
		})
		return
	}
	ui.Column(c.Key(key)).Fill().Padding(10).Gap(6).Children(func() {
		// Consume a jump only after this tab has loaded and is visible.
		jump := tab.jump
		tab.jump = filePosition{}
		s.filePreview(c, tab.file.Path, tab.file, &tab.view, jump, nil, reload)
	})
}

// Build a read-only buffer once per document, including JSON formatting.
func (view *fileView) prepare(path, content string, wrap, desktop bool) {
	if view.text != "" || (view.editor != nil && view.editor.SoftWrap == wrap) {
		return
	}
	if !view.source && strings.EqualFold(filepath.Ext(path), ".json") {
		content = prettyFileJSON(content)
	}
	if language := editor.LanguageFor(path); desktop || (language != nil && len(content) < 400_000) {
		buf := editor.NewBuffer(strings.TrimSuffix(content, "\n"))
		if len(content) < 400_000 {
			buf.SetLanguage(language)
		}
		view.editor = &editor.State{Buffer: buf, ReadOnly: true, SoftWrap: wrap, RenderGoToLine: fileGoToLine}
		return
	}
	view.text = content
}

// Keep the field and range together even in the smallest split pane.
func fileGoToLine(c *ui.Context, bar ui.Element, g *editor.GoToLineBar) {
	t := c.Theme()
	bar.Row().FillWidth().MaxWidth(340).AlignItems(ui.Center).Gap(6).Padding(5, 6).
		Background(t.Surface).Border(1, t.Border).Radius(7).Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, 0.14)).Children(func() {
		g.Input(ui.TextInputBase(c, g.Text()).Label(i18n.T("Go to line")).Placeholder(i18n.T("Line:column")).
			Grow(1).MinWidth(0).Padding(5, 7).FontSize(12).Background(t.Background).Border(1, t.Border).Radius(5))
		faint(c, fmt.Sprintf("1–%d", g.LineCount()), 11).SingleLine().Shrink(0)
		iconBtn(c, lucide.X(), i18n.T("Close"), g.Close).Size(22, 22).Shrink(0)
	})
}

// workingDiffSurface shows the working tree against the thread's
// checkpoint, with staging and discarding per file.
func (s *Session) workingDiffSurface(c *ui.Context) {
	t := c.Theme()
	if s.selected == "" {
		ui.Column(c).Fill().Center().Padding(10).Children(func() {
			faint(c, i18n.T("Pick a thread to read its diff."), 12)
		})
		return
	}
	ui.Column(c).Fill().Padding(12).Gap(10).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
			text(c, i18n.T("Working tree"), 12, t.Text, 600).Grow(1).SingleLine().MinWidth(0)
			s.diffLayoutChoice(c)
			iconBtn(c, lucide.RefreshCw(), i18n.T("Refresh diff"), func() {
				s.loadWorkingDiff(s.selected)
			})
			controls := func() {
				s.showDiff = true
				s.loadDiff(s.selected, "")
				s.diffTitle = i18n.T("Git controls")
			}
			width, _ := c.Size()
			_, _, panel := s.desktopPaneWidths(width)
			if !compact(c) && !s.rightExpanded && panel < 340 {
				iconBtn(c, lucide.SlidersHorizontal(), i18n.T("Git controls…"), controls)
			} else {
				toolbarButton(c, i18n.T("Git controls…")).OnClick(controls)
			}
		})
		if s.rightErr != "" {
			errorNote(c, s.rightErr)
		}
		if len(s.workingFiles) > 0 {
			ui.Column(c).Gap(1).Padding(0, 0, 6, 0).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Padding(2, 4).Children(func() {
					text(c, i18n.T("%d changed files", len(s.workingFiles)), 10.5, t.TextMuted, 600)
					ui.Spacer(c)
					faint(c, i18n.T("stage or discard a file"), 9.5)
				})
				ui.Scroll(c).MaxHeight(150).Gap(1).Children(func() {
					for index, file := range s.workingFiles {
						file, index := file, index
						detail := fmt.Sprintf("+%d −%d", file.Additions, file.Deletions)
						if file.Staged {
							detail += i18n.T(" · staged")
						}
						ui.Row(c).AlignItems(ui.Center).Gap(2).Padding(2, 4).Children(func() {
							pathRow := clickableRow(c, file.Path, func() {
								ui.Icon(c, lucide.FileText()).FontSize(11).TextColor(t.TextMuted)
								ui.Text(c, file.Path).FontSize(10.5).Font("monospace").
									TextColor(t.Text).SingleLine().MinWidth(0)
							}).AlignItems(ui.Center).Gap(5).Grow(1).MinWidth(0).MinHeight(controlMinHeight(c))
							if pathRow.Clicked() {
								s.diffFileIndex, s.diffStateKey = index, ""
							}
							faint(c, detail, 9.5)
							if !compact(c) && index < len(s.workingPatches) {
								s.patchFileButton(c, s.workingPatches[index])
							}
							stage := iconBtn(c, lucide.Check(), i18n.T("Stage "+file.Path), func() {
								s.stagePath(file.Path, true)
							})
							if file.Staged {
								stage.Disabled(true)
							}
							iconBtn(c, lucide.Undo(), i18n.T("Discard "+file.Path), func() {
								s.diffDiscard = file.Path
							})
						})
					}
				})
			})
		}
		if len(s.workingFiles) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(20).Children(func() {
				ui.Box(c).Size(44, 44).Center().Radius(14).Background(t.Surface).Children(func() {
					ui.Icon(c, lucide.Check()).FontSize(22).TextColor(t.TextMuted)
				})
				text(c, i18n.T("Working tree clean."), 12, t.TextMuted, 500).TextAlign(ui.Center)
			})
			return
		}
		ui.Box(c).Grow(1).FillWidth().Radius(8).Background(t.Surface).Children(func() {
			s.diffPatchViewer(c, s.workingDiff)
		})
	})
}

// showFilePatch opens the Changes dialog on one file's changes.
func (s *Session) showFilePatch(path string) {
	// The dialog shows the whole patch; the file list filters by path.
	s.showDiff = true
	s.loadDiff(s.selected, "")
}

func (s *Session) terminalToolbar(c *ui.Context) {
	label := func(i int, term proto.TerminalSession) string {
		title := i18n.T("Terminal %d", i+1)
		if term.Exited || s.terminalHub.exited(term.ID) {
			title += " · " + i18n.T("Shell exited")
		}
		return title
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 8).Gap(4).Children(func() {
		toolbarButton(c, "").Label(i18n.T("Switch terminal")).Disabled(s.terminalBusy).
			Grow(1).MinWidth(0).Children(func() {
			for i, term := range s.terminals {
				if term.ID == s.terminalSession.ID {
					text(c, label(i, term), 12, c.Theme().Text).SingleLine().MinWidth(0).Tooltip(term.Cwd)
					break
				}
			}
			ui.Icon(c, lucide.ChevronDown()).FontSize(13)
		}).PopoverMenuButton(func(m *ui.Menu) {
			for i, term := range s.terminals {
				if m.Item(label(i, term)).Checked(term.ID == s.terminalSession.ID).Chosen() {
					s.terminalSession = term
					s.terminalErr = ""
				}
			}
			m.Separator()
			end := i18n.T("End shell")
			if s.terminalSession.Exited || s.terminalHub.exited(s.terminalSession.ID) {
				end = i18n.T("Remove exited terminal")
			}
			if m.Item(end).Chosen() {
				s.endTerminal(false)
			}
		})
		iconBtn(c, lucide.Plus(), i18n.T("New terminal"), s.newTerminal).Disabled(s.terminalBusy)
	})
}

// terminalSurface shows the thread's shell, drawn by the terminal
// plugin.
func (s *Session) terminalSurface(c *ui.Context) {
	if s.selected == "" {
		ui.Column(c).Fill().Center().Padding(10).Children(func() {
			faint(c, i18n.T("Pick a thread to open its terminal."), 12)
		})
		return
	}
	ui.Column(c).Fill().Children(func() {
		if !compact(c) && s.terminalSession.ID != "" {
			s.terminalToolbar(c)
		}
		session := s.terminalSession
		if s.terminalErr != "" {
			ui.Text(c, s.terminalErr).FontSize(11.5).TextColor(c.Theme().Danger).MaxLines(3).Padding(6, 10)
		}
		if session.ID != "" {
			term := s.terminalHub.get(session.ID)
			if cli := s.client(); term == nil && cli != nil {
				term = s.terminalHub.open(session.ID, cli.TerminalURL(session.ID), s.terminalInvalidate)
			}
			if term != nil {
				drawTerminal(c, term).Grow(1).FillWidth().Padding(6, 8, 8, 8).AutoFocus()
				if session.Exited || s.terminalHub.exited(session.ID) {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(4, 10).
						Background(c.Theme().Surface).Children(func() {
						faint(c, i18n.T("Shell exited"), 11.5)
						ui.Button(c, i18n.T("Restart")).Disabled(s.terminalBusy).OnClick(s.restartTerminal)
					})
				}
				return
			}
			faint(c, i18n.T("The terminal library is not available here."), 12)
			return
		}
		if len(s.terminals) == 0 && !s.terminalBusy {
			ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
				faint(c, i18n.T("No terminal open"), 12.5)
				ui.PrimaryButton(c, "").Label(i18n.T("New terminal")).Children(func() {
					ui.Icon(c, lucide.Plus()).FontSize(15)
					ui.Text(c, i18n.T("New terminal"))
				}).OnClick(s.newTerminal)
			})
			return
		}
		ui.Column(c).Grow(1).Center().Children(func() {
			faint(c, i18n.T("Starting shell…"), 12)
		})
	})
}

// fileKind names how a file previews: markdown, an image, or text.
func fileKind(path, mimeType string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdx":
		return "markdown"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico", ".svg", ".avif":
		return "image"
	}
	if strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		return "image"
	}
	return "text"
}

// prettyFileJSON indents JSON that parses, leaving anything else as it is.
func prettyFileJSON(content string) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(content), "", "  "); err != nil {
		return content
	}
	return buf.String()
}

// The first lines in a hunk are often unchanged context. A deletion
// points at the surviving line that takes its place in the checkout.
func firstChange(file editor.FilePatch) filePosition {
	for _, hunk := range file.Hunks {
		line := hunk.NewStart
		for _, row := range hunk.Lines {
			switch {
			case strings.HasPrefix(row, " "):
				line++
			case strings.HasPrefix(row, "+"), strings.HasPrefix(row, "-"):
				if hunk.NewLines == 0 {
					line++
				}
				return filePosition{max(1, line), 1}
			}
		}
	}
	return filePosition{}
}

func (s *Session) patchFileButton(c *ui.Context, file editor.FilePatch) {
	if file.NewName == "" {
		return
	}
	iconBtn(c, lucide.ExternalLink(), i18n.T("Open %s in workspace", file.NewName), func() {
		// A refreshed diff can be newer than a tab left open while an
		// external editor changed the working tree.
		if tab := s.fileTabs["file:"+file.NewName]; tab != nil && !tab.busy {
			tab.stale = true
		}
		s.openFileAt(file.NewName, firstChange(file))
	})
}

// patchDiffViewer shows every file a change made: the path and its diff,
// stacked in one scroll, so a multi-file change reads at once.
func (s *Session) patchDiffViewer(c *ui.Context, patch string) {
	if strings.TrimSpace(patch) == "" {
		faint(c, i18n.T("No changes."), 12)
		return
	}
	files, err := editor.ParsePatch(patch)
	if err != nil || len(files) == 0 {
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Padding(10).Children(func() {
				ui.Text(c, patch).FontSize(11.5).FixedLineHeight(16).Font("monospace").
					TextColor(c.Theme().Text).Selectable()
			})
		})
		return
	}
	split := s.diffSplit && !compact(c)
	layout := editor.DiffUnified
	if split {
		layout = editor.DiffSplit
	}
	wrap := compact(c)
	key := patch + "|" + strconv.FormatBool(split) + "|" + strconv.FormatBool(wrap)
	if s.patchDiffsKey != key {
		states := make([]*editor.DiffState, 0, len(files))
		for _, file := range files {
			diff := &editor.DiffState{FitContent: true, Layout: layout, Wrap: wrap}
			diff.SetPatch(file)
			states = append(states, diff)
		}
		s.patchDiffs, s.patchDiffsKey = states, key
	}
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Gap(16).Children(func() {
			for i, file := range files {
				name := file.NewName
				if name == "" {
					name = file.OldName
				}
				diff := s.patchDiffs[min(i, len(s.patchDiffs)-1)]
				ui.Column(c).Gap(4).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Icon(c, lucide.FileText()).FontSize(12).TextColor(t.TextMuted)
						ui.Text(c, name).FontSize(12).Font("monospace").TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
						if !compact(c) {
							s.patchFileButton(c, file)
						}
					})
					editor.DiffView(c, diff).FillWidth()
				})
			}
		})
	})
}

// patchDiffSurface is the Diff tab a commit graph opens: the commit it
// shows, and every file that commit changed.
func (s *Session) patchDiffSurface(c *ui.Context) {
	t := c.Theme()
	if s.patchDiffSubject == "" && s.patchDiffRev == "" && s.patchDiffRunID == "" {
		surfaceNotice(c, i18n.T("Pick a commit or run to see its diff."))
		return
	}
	if s.patchDiffPatch == "" && !s.patchDiffBusy && s.patchDiffErr == "" {
		s.loadPatchDiff()
	}
	ui.Column(c).Fill().Padding(10).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, s.patchDiffSubject).FontSize(12).FontWeight(600).TextColor(t.Text).
					SingleLine().MinWidth(0).Tooltip(s.patchDiffSubject)
				faint(c, s.patchDiffShort, 10)
			})
			s.diffLayoutChoice(c)
			iconBtn(c, lucide.RefreshCw(), i18n.T("Refresh diff"), s.loadPatchDiff)
		})
		if s.patchDiffBusy {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(14, 14).Label(i18n.T("Loading diff"))
				faint(c, i18n.T("Loading diff…"), 11.5)
			})
		}
		if s.patchDiffErr != "" {
			errorNote(c, s.patchDiffErr)
		}
		if s.patchDiffPatch != "" {
			ui.Box(c).Grow(1).FillWidth().Children(func() {
				s.patchDiffViewer(c, s.patchDiffPatch)
			})
		}
	})
}

// diffPatchViewer shows a unified patch in the diff viewer, falling back
// to plain text when the text is not a patch. The viewer's state keeps
// across frames, so its scroll and expansions survive a rebuild.
func (s *Session) diffPatchViewer(c *ui.Context, patch string) {
	if strings.TrimSpace(patch) == "" {
		faint(c, i18n.T("No changes."), 12)
		return
	}
	split := s.diffSplit && !compact(c)
	layout := editor.DiffUnified
	if split {
		layout = editor.DiffSplit
	}
	wrap := compact(c)
	key := patch + "|" + strconv.Itoa(s.diffFileIndex) + "|" + strconv.FormatBool(split) + "|" + strconv.FormatBool(wrap)
	if s.diffState == nil || s.diffStateKey != key {
		files := s.workingPatches
		if patch != s.workingDiff {
			files, _ = editor.ParsePatch(patch)
		}
		if len(files) == 0 {
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).Padding(10).Children(func() {
					ui.Text(c, patch).FontSize(11.5).FixedLineHeight(16).Font("monospace").
						TextColor(c.Theme().Text).Selectable()
				})
			})
			return
		}
		diff := &editor.DiffState{Layout: layout, Wrap: wrap}
		diff.SetPatch(files[min(s.diffFileIndex, len(files)-1)])
		s.diffState, s.diffStateKey = diff, key
	}
	editor.DiffView(c, s.diffState).Grow(1).FillWidth()
}
