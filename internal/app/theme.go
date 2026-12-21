package app

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// clientAppearance is the appearance the client keeps of its own, across
// every environment: the theme it follows and its accent color.
type clientAppearance struct {
	Theme  string `json:"theme"`
	Accent string `json:"accent,omitempty"`
}

var accentChoices = []struct{ name, hex string }{
	{"default", ""}, {"blue", "#007aff"}, {"violet", "#7c3aed"},
	{"green", "#16a34a"}, {"orange", "#ea580c"}, {"pink", "#db2777"}, {"teal", "#0d9488"},
}

func loadClientAppearance(store appStorage) clientAppearance {
	prefs := clientAppearance{Theme: "system"}
	if raw, ok := store.GetItem("appearance:v1"); ok {
		_ = json.Unmarshal([]byte(raw), &prefs)
	}
	switch prefs.Theme {
	case "system", "light", "dark":
	default:
		prefs.Theme = "system"
	}
	if prefs.Accent != "" && !validAccent(prefs.Accent) {
		prefs.Accent = ""
	}
	return prefs
}

func validAccent(hex string) bool {
	for _, choice := range accentChoices {
		if choice.hex == hex {
			return true
		}
	}
	return false
}

// saveClientAppearance writes the appearance to the shared store, the one
// all environments share, and applies it to the manager and every session:
// the window theme is rebuilt from the manager's copy on each frame, so
// changing only the session that opened Settings would never show.
func (s *Session) saveClientAppearance(prefs clientAppearance) {
	store := s.sharedStore()
	if err := storeJSON(store, "appearance:v1", prefs); err != nil {
		s.settingsSaveErr = friendlyError(err)
		return
	}
	s.appearance = prefs
	if s.manager != nil {
		s.manager.appearance = prefs
		for _, other := range s.manager.sessions {
			if other != nil {
				other.appearance = prefs
			}
		}
	}
}

// themeFor builds the window theme from the client's appearance: the
// theme it follows, and the accent it chose. Themes are rebuilt every
// frame, so a change of the setting, or of the desktop's light or dark,
// shows at once.
func themeFor(prefs clientAppearance, system *ui.Theme) *ui.Theme {
	var base ui.Theme
	switch prefs.Theme {
	case "light":
		base = *ui.LightTheme()
	case "dark":
		base = *ui.DarkTheme()
	default:
		if system != nil {
			base = *system
		} else {
			base = *ui.LightTheme()
		}
	}
	t := &base
	if prefs.Accent != "" {
		t = t.WithAccent(ui.Hex(prefs.Accent))
	}
	t.Radius = 7
	return t
}

// applyRoamPalette sets the base colors for compact layouts.
func applyRoamPalette(t *ui.Theme) {
	if t.Spacing <= 0 {
		t.Spacing = 4
	}
	if t.Dark {
		t.Background = ui.Hex("#181715")
		t.Surface = ui.Hex("#22211e")
		t.SurfaceHover = ui.Hex("#2c2a27")
		t.SurfacePressed = ui.Hex("#37342f")
		t.Border = ui.Hex("#3a3732")
		t.Text = ui.Hex("#f3f0ea")
		t.TextMuted = ui.Hex("#a39c92")
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.32)
	} else {
		t.Background = ui.Hex("#ffffff")
		t.Surface = ui.Hex("#f7f6f3")
		t.SurfaceHover = ui.Hex("#eeebe6")
		t.SurfacePressed = ui.Hex("#e4e0d9")
		t.Border = ui.Hex("#e6e2dc")
		t.Text = ui.Hex("#1c1917")
		t.TextMuted = ui.Hex("#78716c")
		t.Scrollbar = ui.RGBA(0, 0, 0, 0.28)
	}
}

func applyDesktopPalette(t *ui.Theme) {
	if t.Dark {
		t.Background = ui.Hex("#191a1c")
		t.Surface = ui.Hex("#212225")
		t.SurfaceHover = ui.Hex("#2b2d30")
		t.SurfacePressed = ui.Hex("#383a3e")
		t.Border = ui.Hex("#36383c")
		t.Text = ui.Hex("#f1f2f3")
		t.TextMuted = ui.Hex("#aaaeb5")
	} else {
		t.Background = ui.Hex("#fdfdfd")
		t.Surface = ui.Hex("#f7f8f9")
		t.SurfaceHover = ui.Hex("#edeef0")
		t.SurfacePressed = ui.Hex("#e3e5e7")
		t.Border = ui.Hex("#e4e6e9")
		t.Text = ui.Hex("#242629")
		t.TextMuted = ui.Hex("#6b7078")
	}
}

// markdownTheme colors a Markdown view with the window's theme, in the
// sizes the conversation used.
func markdownTheme(t ui.Theme) *markdown.Theme {
	return &markdown.Theme{
		FontSize: 13.5,
		Link:     t.Accent,
	}
}

// terminalThemeColors maps the window's theme onto the terminal's: the
// terminal follows the window when the client follows its setting.
func terminalThemeColors(t ui.Theme) (background, foreground ui.Color) {
	return t.Background, t.Text
}

// hexColor parses an #rrggbb color, or the theme's text color when the
// value is empty.
func hexColor(value string, fallback ui.Color) ui.Color {
	value = strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(value) != 6 {
		return fallback
	}
	n, err := strconv.ParseUint(value, 16, 32)
	if err != nil {
		return fallback
	}
	return ui.RGB(uint8(n>>16), uint8(n>>8), uint8(n))
}
