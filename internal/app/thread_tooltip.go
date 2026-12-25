package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
)

// Attach one preview to the whole row so moving between its labels and
// icons doesn't dismiss it or restart the hover delay.
func (entry inboxThread) threadTooltip(c *ui.Context, row ui.Element, title string) {
	if c.Preferences().NoHover {
		return
	}
	ui.TooltipBase(c, row, func(tip ui.Element) {
		owner, thread := entry.owner, entry.thread
		t := c.Theme()
		background := t.Background
		if t.Dark {
			background = t.Surface
		}
		tip.AttachTo(row, ui.AnchorTopEnd, ui.AnchorTopStart).MarginStart(10).
			MinWidth(224).MaxWidth(320).Padding(12, 13).Gap(8).Radius(8).
			Background(background).Border(1, t.Border).Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, 0.18))
		line := func(value string, icon func()) {
			if value == "" {
				return
			}
			ui.Row(c).AlignItems(ui.Center).Gap(8).MinWidth(0).Children(func() {
				ui.Box(c).Width(22).Center().Shrink(0).Children(icon)
				text(c, value, 12.5, t.TextMuted.Mix(t.Text, 0.25)).MinWidth(0).MaxLines(2)
			})
		}
		tip.Children(func() {
			text(c, title, 13.5, t.Text, 600).MaxLines(3).MarginBottom(2)
			if summary := oneLine(thread.Summary, 120); summary != "" && summary != title {
				faint(c, summary, 12).MaxLines(2)
			}
			line(entry.project, func() { projectTile(c, entry.project, 17) })
			line(projectEnvironmentLabel(owner), func() {
				ui.Icon(c, lucide.Laptop()).FontSize(16).TextColor(t.TextMuted)
			})
			branch := thread.Branch
			if owner.detail.Thread.ID == thread.ID && owner.detail.Git != nil && owner.detail.Git.Branch != "" {
				branch = owner.detail.Git.Branch
			}
			line(branch, func() {
				ui.Icon(c, lucide.GitBranch()).FontSize(16).TextColor(t.TextMuted)
			})
			line(thread.WorktreePath, func() {
				ui.Icon(c, lucide.Folder()).FontSize(16).TextColor(t.TextMuted)
			})
			provider := owner.displayProvider(thread.Provider)
			model := owner.modelDisplayName(thread.Provider, thread.Model)
			if model == "" {
				model = provider.Name
			} else if provider.Name != "" && !strings.EqualFold(model, provider.Name) {
				model += " · " + provider.Name
			}
			line(model, func() { providerIcon(c, provider, 16) })
			if n := owner.previewTerminalCount(tip, thread.ID); n > 0 {
				label := i18n.T("1 terminal running")
				if n > 1 {
					label = i18n.T("%d terminals running", n)
				}
				line(label, func() {
					ui.Icon(c, lucide.Terminal()).FontSize(16).TextColor(t.Success)
				})
			}
		})
	})
}

// Detached shells still run. Read the server's list once per visible tip
// without opening a terminal or changing the selected thread.
func (s *Session) previewTerminalCount(tip ui.Element, id string) int {
	if !s.settingsConnectionReady() {
		return 0
	}
	type preview struct {
		count  int
		cancel context.CancelFunc
	}
	state := ui.Local(tip, s.threadKey(id), func() preview { return preview{} })
	if state.cancel == nil {
		cli := s.client()
		ctx, cancel := context.WithTimeout(s.lifetime, 5*time.Second)
		state.cancel = cancel
		tip.OnUnmount(cancel)
		go func() {
			defer cancel()
			shells, err := cli.Terminals(ctx, id)
			if err != nil {
				return
			}
			count := 0
			for _, shell := range shells {
				if !shell.Exited {
					count++
				}
			}
			if count > 0 {
				s.post(func() { state.count = count })
			}
		}()
	}
	return state.count
}
