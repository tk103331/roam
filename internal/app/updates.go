package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
)

// A client update belongs to the window, even when the environment that
// started the download is disconnected or removed.
type updateState struct {
	check      func(context.Context) (*mygo.Update, error) // nil on builds without self-update
	nextCheck  time.Time
	dismissed  string
	checking   bool
	installing bool
	available  *mygo.Update
	note       string
	err        string
	downloaded int64
	total      int64
}

// Check on the first frame and every six hours while the window is open.
// The window owns the wakeup, so there is no polling goroutine to stop.
func (m *Manager) scheduleUpdateCheck(c *ui.Context) {
	u := &m.updates
	if u.check == nil || u.installing || u.checking {
		return
	}
	if delay := u.nextCheck.Sub(c.Now()); delay > 0 {
		c.After(delay)
		return
	}
	m.checkForUpdates(c.Now())
}

// checkForUpdates asks the signed update feed for a newer version.
func (m *Manager) checkForUpdates(now time.Time) {
	u := &m.updates
	check := u.check
	if u.checking || u.installing || check == nil {
		return
	}
	u.nextCheck = now.Add(6 * time.Hour)
	u.checking = true
	if u.available == nil {
		u.note, u.err = "", ""
	}
	go func() {
		ctx, cancel := context.WithTimeout(m.lifetime, 30*time.Second)
		defer cancel()
		update, err := check(ctx)
		m.post(func() { u.finishCheck(update, err) })
	}()
}

func (u *updateState) finishCheck(update *mygo.Update, err error) {
	u.checking = false
	if u.installing {
		return
	}
	switch {
	case errors.Is(err, mygo.ErrUpdatesDisabled):
		u.check, u.available, u.err = nil, nil, ""
	case err != nil:
		// A transient feed error must not erase an existing offer.
		if u.available == nil {
			u.err = friendlyError(err)
		}
	case update == nil:
		u.available, u.err, u.note = nil, "", i18n.T("You're up to date.")
	default:
		if u.available == nil || u.available.Version != update.Version {
			u.err = ""
		}
		u.available, u.note = update, ""
	}
}

// installUpdate downloads and installs the update, then restarts the app.
func (m *Manager) installUpdate() {
	u := &m.updates
	if u.installing || u.available == nil {
		return
	}
	update := u.available
	u.installing, u.err, u.dismissed, u.downloaded, u.total = true, "", "", 0, 0
	go func() {
		ctx, cancel := context.WithTimeout(m.lifetime, 30*time.Minute)
		defer cancel()
		err := update.Install(ctx, func(downloaded, total int64) {
			m.post(func() {
				u.downloaded, u.total = downloaded, total
			})
		})
		m.post(func() {
			u.installing = false
			if err != nil {
				u.err = friendlyError(err)
				return
			}
			// On macOS the bundle is replaced once the app exits, which
			// Relaunch asks for; elsewhere the files are already in place.
			u.available, u.note = nil, i18n.T("Update installed. Restarting…")
			mygo.App.Relaunch()
		})
	}()
}

func (u *updateState) percent() int {
	return min(int(float64(u.downloaded)/float64(u.total)*100), 100)
}

// The banner opens the release notes. Only the explicit install action in
// About may replace and restart the running client.
func (s *Session) updateBanner(c *ui.Context) {
	if s.manager == nil {
		return
	}
	u := &s.manager.updates
	if u.available == nil || u.dismissed == u.available.Version {
		return
	}
	t := c.Theme()
	version := u.available.Version
	ui.Row(c.Key("client-update")).FillWidth().AlignItems(ui.Center).Gap(6).Padding(3, 8, 3, 12).
		Background(t.Accent.Alpha(0.08)).BorderWidth(0, 0, 1, 0).BorderColor(t.Accent.Alpha(0.18)).Children(func() {
		label := i18n.T("Roam %s is available.", version)
		switch {
		case u.installing:
			ui.Spinner(c).Size(14, 14).Label(i18n.T("Installing update…"))
			label = i18n.T("Installing update…")
			if u.total > 0 {
				label += fmt.Sprintf(" %d%%", u.percent())
			}
		case u.err != "":
			ui.Icon(c, lucide.RefreshCw()).FontSize(15).TextColor(t.Danger)
			label = i18n.T("Update failed")
		default:
			ui.Icon(c, lucide.Download()).FontSize(15).TextColor(t.Accent)
		}
		text(c, label, 12.5, t.Text, 500).Grow(1).MinWidth(0).MaxLines(2)
		toolbarButton(c, i18n.T("View update")).TextColor(t.Accent).Shrink(0).OnClick(func() {
			s.settingsSection = "about"
			s.openSettings()
			if s.narrow {
				s.openMobileSettingsSection("about")
			}
		})
		iconBtn(c, lucide.X(), i18n.T("Dismiss update reminder"), func() { u.dismissed = version }).Shrink(0)
	})
}

// updateCard is the Settings → About client update control.
func (m *Manager) updateCard(c *ui.Context) {
	t := c.Theme()
	u := &m.updates
	ui.Column(c).Gap(7).Padding(9, 11).Radius(8).Border(1, t.Border).
		Background(t.Surface).Children(func() {
		text(c, i18n.T("Client updates"), 12.5, t.Text, 600)
		switch {
		case u.installing:
			faint(c, i18n.T("Installing update…"), 11.5)
			if u.total > 0 {
				faint(c, fmt.Sprintf("%d%% · %s / %s", u.percent(), humanSize(u.downloaded), humanSize(u.total)), 11)
			}
		case u.available != nil:
			faint(c, i18n.T("Roam %s is available.", u.available.Version), 11.5)
			if notes := strings.TrimSpace(u.available.Notes); notes != "" {
				ui.Text(c, notes).FontSize(10.5).FixedLineHeight(15).TextColor(t.TextMuted).MaxLines(6)
			}
			ui.PrimaryButton(c, i18n.T("Install update")).MinHeight(controlMinHeight(c)).OnClick(m.installUpdate)
		default:
			ui.Button(c, i18n.T("Check for updates")).Disabled(u.checking || u.check == nil).
				OnClick(func() { m.checkForUpdates(c.Now()) })
			if u.checking {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(12, 12).Label(i18n.T("Checking for updates"))
					faint(c, i18n.T("Checking for updates…"), 11.5)
				})
			}
			if u.note != "" {
				faint(c, u.note, 11.5)
			}
		}
		if u.err != "" {
			errorNote(c, u.err)
		}
		if u.check == nil {
			faint(c, i18n.T("Updates are available in installed builds. Development builds update by rebuilding."), 11)
		}
	})
}
