package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/editor"
	"github.com/tk103331/roam/internal/i18n"
)

const (
	workspaceCardWidth = 248
	workspaceCardInset = 14
)

// Keep enough room for the conversation when either split is dragged.
func (s *Session) workspaceCardFits(c *ui.Context) bool {
	width, height := c.Size()
	_, room, _ := s.desktopPaneWidths(width)
	return !s.focusMode && room >= 800 && height >= 480 && !s.showNewThread && s.selected != "" && s.detail.Thread.ID == s.selected
}

func (s *Session) toggleWorkspaceCard() {
	s.workspaceHidden = !s.workspaceHidden
	_ = s.store.SetItem("workspaceHidden", strconv.FormatBool(s.workspaceHidden))
}

func (s *Session) workspaceCardVisible(c *ui.Context) bool {
	return !s.workspaceHidden && s.workspaceCardFits(c)
}

// workspaceCard stays beside the thread as its messages scroll. Its Git
// actions use the same dialogs and working-tree view as the thread menu.
func (s *Session) workspaceCard(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).AlignSelf(ui.Start).Width(workspaceCardWidth).Shrink(0).
		Margin(12, workspaceCardInset, 0, 0).Padding(8, 7).Radius(15).
		Border(1, t.Border).Background(t.Background).Children(func() {
		row := func(icon *ui.SVG, label, title string, action func(), trailing func()) ui.Element {
			return toolbarButton(c, "").Label(label).Tooltip(title).FillWidth().MinHeight(33).
				Padding(6, 9).Gap(9).Children(func() {
				ui.Icon(c, icon).FontSize(15).TextColor(t.TextMuted).Shrink(0)
				text(c, title, 13, t.Text).SingleLine().Grow(1).MinWidth(0)
				if trailing != nil {
					trailing()
				}
			}).OnClick(action)
		}
		row(lucide.Laptop(), i18n.T("Browse the checkout"), s.envName(), func() { s.showSurface("files") }, func() {
			ui.Icon(c, lucide.Folder()).FontSize(15).TextColor(t.TextMuted)
		}).Tooltip(s.envName() + " · " + s.connectionLabel() + " · " + i18n.T("Browse the checkout"))
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			title := i18n.T("Open in editor")
			if s.editorChoice != "" && s.editorChoice != "auto" {
				title = i18n.T("Open in %s", editorLabel(s.editorChoice))
			}
			row(lucide.ExternalLink(), title, title, s.openInEditor, nil).Width(0).Grow(1)
			iconBtn(c, lucide.ChevronDown(), i18n.T("Choose editor"), nil).Shrink(0).PopoverMenuButton(func(m *ui.Menu) {
				for _, choice := range editor.Choices {
					if m.Item(editorLabel(choice)).Checked(s.editorChoice == choice).Chosen() {
						s.setEditor(choice)
					}
				}
			})
		})
		row(lucide.Terminal(), i18n.T("Open a shell"), i18n.T("Terminal"), func() { s.showSurface("terminal") }, nil)
		git := s.detail.Git
		if git == nil || !git.Repo {
			return
		}
		ui.Box(c).Height(1).Margin(7, 0).Background(t.Border)
		branch := s.currentBranchLabel()
		row(lucide.GitBranch(), i18n.T("Branch")+" "+branch, branch, s.showBranchPicker, func() {
			ui.Icon(c, lucide.ChevronDown()).FontSize(13).TextColor(t.TextMuted)
		})
		row(lucide.ArrowUp(), i18n.T("Git controls"), i18n.T("Commit & push")+"…", s.openDiff, func() {
			if git.Ahead > 0 {
				faint(c, i18n.T("%d ahead", git.Ahead), 11)
			}
		})
		row(lucide.GitCompare(), i18n.T("Review changes"), i18n.T("Changes"), func() { s.showSurface("diff") }, func() {
			// The checkpoint diff and working tree have different bases.
			// Only show line counts from the active working-tree diff.
			if s.rightOpen && s.surface == "diff" && len(s.workingFiles) > 0 {
				var added, removed int
				for _, file := range s.workingFiles {
					added += file.Additions
					removed += file.Deletions
				}
				text(c, "+"+strconv.Itoa(added), 12, t.Success).Font("monospace")
				text(c, "−"+strconv.Itoa(removed), 12, t.Danger).Font("monospace")
			} else if git.Dirty {
				ui.Box(c).Size(7, 7).Radius(4).Background(t.Warning).Tooltip(i18n.T("uncommitted changes"))
			} else if git.Error == "" {
				ui.Icon(c, lucide.Check()).FontSize(14).TextColor(t.TextMuted).Tooltip(i18n.T("Working tree clean."))
			}
		})
	})
}

func editorLabel(choice string) string {
	switch choice {
	case "zed":
		return "Zed"
	case "code":
		return "VS Code"
	case "cursor":
		return "Cursor"
	case "finder":
		return i18n.T("File manager")
	default:
		return i18n.T("Automatic")
	}
}
