package app

import (
	_ "embed"
	"runtime"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
)

// touch reports whether the pointing device is a finger, so the layout
// gives targets the room a fingertip needs.
func touch(c *ui.Context) bool {
	// Native mobile backends can leave Pointer at its default (fine),
	// even when the window is operated entirely by touch.
	return runtime.GOOS == "ios" || runtime.GOOS == "android" || c.Preferences().Pointer == ui.PointerCoarse
}

// controlMinHeight is the smallest height of a tappable control.
func controlMinHeight(c *ui.Context) float32 {
	if touch(c) {
		return 44
	}
	return 30
}

// iconSize is the size of the glyphs in icon buttons.
func iconSize(c *ui.Context) float32 {
	if touch(c) {
		return 20
	}
	return 16
}

// compact reports the phone-ish layout the settings dialogs and headers
// switch to.
func compact(c *ui.Context) bool {
	w, _ := c.Size()
	return w < 760
}

// narrow reports the phone layout.
func narrow(c *ui.Context) bool {
	w, _ := c.Size()
	return w < 520
}

// text writes a line of text in one style: the size, the color and an
// optional weight.
func text(c *ui.Context, s string, size float32, color ui.Color, weight ...int) ui.Element {
	t := ui.Text(c, s).FontSize(size).TextColor(color)
	for _, w := range weight {
		if w > 0 {
			t.FontWeight(w)
		}
	}
	return t
}

// muted is the theme's secondary text color.
func muted(c *ui.Context) ui.Color { return c.Theme().TextMuted }

// faintText writes small, quiet text.
func faint(c *ui.Context, s string, size float32) ui.Element {
	return text(c, s, size, c.Theme().TextMuted)
}

// toolbarButton gives secondary actions a quiet face, with feedback on
// hover, press and keyboard focus instead of a permanent border.
func toolbarButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Padding(5, 8).Gap(6).Radius(7).
		MinHeight(controlMinHeight(c)).FontSize(12).TextColor(t.TextMuted)
	if b.Pressed() {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover).TextColor(t.Text)
	}
	if label != "" {
		b.Children(func() { ui.Text(c, label).SingleLine() })
	}
	return b
}

// iconBtn is a small button showing one icon, named for assistive
// technology and showing its action on hover.
func iconBtn(c *ui.Context, svg *ui.SVG, label string, clicked func()) ui.Element {
	size := touch(c) && compact(c)
	b := toolbarButton(c, "").Label(label).Children(func() {
		ui.Icon(c, svg).FontSize(iconSize(c))
	})
	b.Size(30, 30).Padding(0).Radius(7)
	if size {
		b.Size(44, 44)
	}
	b.Tooltip(label)
	if clicked != nil {
		b.OnClick(clicked)
	}
	return b
}

// iconBtnSel is an icon button that shows itself active.
func iconBtnSel(c *ui.Context, svg *ui.SVG, label string, selected bool, clicked func()) ui.Element {
	b := iconBtn(c, svg, label, clicked)
	if selected {
		b.Background(c.Theme().SurfacePressed)
	}
	return b
}

// The page header already names the section on both layouts. The Relay
// account heading distinguishes it from the rest of the Account page.
func settingsSectionTitle(c *ui.Context, title, note string) {
	if title != i18n.T("Relay account") {
		if note != "" {
			ui.Text(c, note).FontSize(12.5).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
		}
		return
	}
	ui.Column(c).Gap(3).Children(func() {
		text(c, title, 15, c.Theme().Text, 600)
		if note != "" {
			text(c, note, 12, c.Theme().TextMuted)
		}
	})
}

// errorNote is one line of danger-colored text.
func errorNote(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(12).TextColor(c.Theme().Danger).MaxLines(3)
}

//go:embed roam-mark.svg
var roamMarkSVG []byte

var roamMark = ui.MustParseSVG(roamMarkSVG)

// brandWordmark pairs the Roam symbol with its name on all clients.
func brandWordmark(c *ui.Context, size float32) ui.Element {
	return ui.Row(c).AlignItems(ui.Center).Gap(size * 0.3).Children(func() {
		ui.Image(c, roamMark).Size(max(size, 14), max(size, 14)).Shrink(0)
		ui.Text(c, "Roam").FontSize(size).Bold().TextColor(c.Theme().Text)
	})
}

// projectPalette colors the small tiles that name a project in the
// sidebar and the thread header.
var projectPalette = []ui.Color{
	ui.Hex("#2563eb"), ui.Hex("#7c3aed"), ui.Hex("#0891b2"),
	ui.Hex("#16a34a"), ui.Hex("#d97706"), ui.Hex("#db2777"),
	ui.Hex("#4f46e5"), ui.Hex("#0d9488"),
}

// projectColor picks a stable tile color from a project's name.
func projectColor(name string) ui.Color {
	hash := uint32(0)
	for _, r := range name {
		hash = hash*31 + uint32(r)
	}
	return projectPalette[hash%uint32(len(projectPalette))]
}

// projectTile is a project's initial on a colored rounded square, the
// mark the sidebar and the thread header share.
func projectTile(c *ui.Context, name string, size float32) ui.Element {
	label := strings.TrimSpace(name)
	initial := ""
	for _, r := range label {
		initial = string(unicode.ToUpper(r))
		break
	}
	if initial == "" {
		initial = "?"
	}
	return ui.Box(c).Size(size, size).Radius(size * 0.28).
		Background(projectColor(label)).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, initial).FontSize(size * 0.46).FontWeight(700).
			TextColor(ui.Hex("#ffffff")).SingleLine()
	})
}

// connectField is a labelled field the connect and project dialogs use.
func connectField(c *ui.Context, label string, value *string, placeholder string, password bool) {
	ui.Field(c, label, func() {
		in := ui.TextInput(c, value).Placeholder(placeholder)
		if password {
			in.Password()
		}
	})
}

// segmentChoice is a row of buttons choosing one value, as the language
// and theme pickers show.
func segmentChoice(c *ui.Context, choices []string, current string, choose func(string)) {
	ui.Row(c).Gap(6).Wrap().Children(func() {
		for _, choice := range choices {
			name := choice
			var b ui.Element
			if name == current {
				b = ui.PrimaryButton(c, name)
			} else {
				b = ui.Button(c, name)
			}
			b.MinHeight(controlMinHeight(c)).OnClick(func() { choose(name) })
		}
	})
}

var _ = lucide.X() // keep the import until the views fill in
var _ = i18n.T

// clickableRow is a row that acts on a click anywhere — a plain element
// in a dialog or a panel, not only a List's row. It draws like the other
// rows, keeps a label for assistive technology and the tests, and
// reports Clicked where a List row's RowClicked would.
func clickableRow(c *ui.Context, label string, build func()) ui.Element {
	return ui.ButtonBase(c).Label(label).FillWidth().AlignItems(ui.Center).
		Justify(ui.Start).Gap(8).Children(build)
}
