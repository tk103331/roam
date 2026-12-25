package app

import (
	_ "embed"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/proto"
)

// Built-in marks from https://github.com/lobehub/lobe-icons (MIT, see
// icons/providers/LICENSE). Keep them available without a network request.
var (
	//go:embed icons/providers/claude.svg
	claudeSVG []byte
	//go:embed icons/providers/codex.svg
	codexSVG []byte
	//go:embed icons/providers/opencode.svg
	openCodeSVG []byte

	claudeMark   = ui.MustParseSVG(claudeSVG)
	codexMark    = ui.MustParseSVG(codexSVG)
	openCodeMark = ui.MustParseSVG(openCodeSVG)
)

// A saved thread can outlive its provider or appear before detection finishes.
func (s *Session) displayProvider(id string) proto.Provider {
	for _, p := range s.providers {
		if p.ID == id {
			if p.Name == "" {
				p.Name = providerName(id)
			}
			return p
		}
	}
	return proto.Provider{ID: id, Name: providerName(id)}
}

func providerName(id string) string {
	switch strings.ToLower(id) {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "opencode":
		return "OpenCode"
	}
	return id
}

func (s *Session) threadProviderIcon(c *ui.Context, id string) {
	if id != "" {
		p := s.displayProvider(id)
		providerIcon(c, p, 14).Tooltip(p.Name)
	}
}

func providerIcon(c *ui.Context, p proto.Provider, size float32) ui.Element {
	t := c.Theme()
	color := t.Text
	var mark *ui.SVG
	switch strings.ToLower(p.ID) {
	case "claude", "claude-acp", "acp-claude-acp":
		mark, color = claudeMark, ui.Hex("#c55531")
		if t.Dark {
			color = ui.Hex("#f2936e")
		}
	case "codex", "codex-acp", "acp-codex-acp":
		mark, color = codexMark, ui.Hex("#2563eb")
		if t.Dark {
			color = ui.Hex("#79afff")
		}
	case "opencode", "acp-opencode":
		mark = openCodeMark
	case "":
		mark, color = lucide.Bot(), t.TextMuted
	}
	if mark != nil {
		return ui.Icon(c, mark).FontSize(size).TextColor(color).Shrink(0)
	}
	// Only load icons from the ACP registry, never arbitrary URLs supplied
	// by an environment. Reserve the same space while loading or offline.
	if strings.HasPrefix(p.Icon, "https://cdn.agentclientprotocol.com/registry/") {
		if src, _ := netimage.Load(c, p.Icon, netimage.Options{MaxSide: 96}); src != nil {
			return ui.Image(c, src).Fit(ui.Contain).Size(size, size).TextColor(t.Text).Shrink(0)
		}
	}
	name := strings.TrimSpace(p.Name)
	if name == "" || name == p.ID {
		name = strings.TrimPrefix(p.ID, "acp-")
	}
	initial, _ := utf8.DecodeRuneInString(projectInitials(name))
	return ui.Box(c).Size(size, size).Radius(size / 2).Shrink(0).Center().Background(projectColor(name)).Children(func() {
		text(c, string(initial), size*0.62, ui.Hex("#ffffff"), 700).SingleLine()
	})
}

// Keep the original menu label for keyboard navigation and screen readers.
func providerMenuItem(m *ui.Menu, p proto.Provider, label string) *ui.MenuItem {
	return m.Item(label).Content(func(item ui.MenuItemContent) {
		c := item.Context
		ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
			icon := providerIcon(c, p, 16)
			if item.Disabled {
				icon.Opacity(0.5)
			} else if item.Highlighted {
				icon.TextColor(item.Text)
			}
			ui.Text(c, label).SingleLine().MinWidth(0)
		})
	})
}
