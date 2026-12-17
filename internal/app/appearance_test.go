package app

import (
	"encoding/json"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
)

// TestAppearanceSwitchAppliesToWindow changes the theme and accent from
// the settings page and checks the window repaints with them, not only
// the session that opened the page.
func TestAppearanceSwitchAppliesToWindow(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startAppAt(t, ts, cfg, 1280, 820, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "connect")
	app := &clientApp{manager: tester.manager}
	tt := ui.NewTester(app.root, 1280, 820)
	tt.SetDark(false)
	tt.Frame()

	session.openSettings()
	tt.Frame()
	if err := tt.Click(i18n.T("Appearance")); err != nil {
		t.Fatalf("open Appearance: %v", err)
	}
	tt.Frame()

	luminance := func(img *image.RGBA) float64 {
		b := img.Bounds()
		var sum, n float64
		for y := b.Min.Y; y < b.Max.Y; y += 16 {
			for x := b.Min.X; x < b.Max.X; x += 16 {
				r, g, bl, _ := img.At(x, y).RGBA()
				sum += (0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(bl)) / 257
				n++
			}
		}
		return sum / n
	}

	if err := tt.Click(i18n.T("Light")); err != nil {
		t.Fatalf("choose light: %v", err)
	}
	tt.Frame()
	if session.appearance.Theme != "light" || tester.manager.appearance.Theme != "light" {
		t.Fatalf("light theme not applied: session=%+v manager=%+v", session.appearance, tester.manager.appearance)
	}
	if light := luminance(tt.Image()); light < 150 {
		t.Fatalf("the window did not repaint light: average luminance %.1f", light)
	}

	if err := tt.Click(i18n.T("Dark")); err != nil {
		t.Fatalf("choose dark: %v", err)
	}
	tt.Frame()
	if session.appearance.Theme != "dark" || tester.manager.appearance.Theme != "dark" {
		t.Fatalf("dark theme not applied: session=%+v manager=%+v", session.appearance, tester.manager.appearance)
	}
	if dark := luminance(tt.Image()); dark > 120 {
		t.Fatalf("the window did not repaint dark: average luminance %.1f", dark)
	}

	if err := tt.Click("Accent blue"); err != nil {
		t.Fatalf("choose blue accent: %v", err)
	}
	tt.Frame()
	if tester.manager.appearance.Accent != "#007aff" || session.appearance.Accent != "#007aff" {
		t.Fatalf("blue accent not applied: session=%+v manager=%+v", session.appearance, tester.manager.appearance)
	}
	raw, ok := tester.manager.store.GetItem("appearance:v1")
	if !ok {
		t.Fatal("appearance was not saved to the shared store")
	}
	var saved clientAppearance
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatalf("decode saved appearance: %v", err)
	}
	if saved.Theme != "dark" || saved.Accent != "#007aff" {
		t.Fatalf("saved appearance = %+v", saved)
	}
}
