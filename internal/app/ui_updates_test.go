package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
)

// The About page offers client updates, and says where they apply when
// this is a development build.
func TestUISettingsAboutUpdates(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	_ = srv
	tester, session := startApp(t, ts, cfg, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "the environment to connect")
	session.openSettings()
	session.setSettingsSection("about")
	tester.pump()
	if !tester.tt.HasText(i18n.T("Client updates")) {
		t.Fatalf("the About page has no update card: %v", tester.tt.Texts())
	}
	if !tester.tt.HasText(i18n.T("Check for updates")) {
		t.Fatalf("the update card has no check action: %v", tester.tt.Texts())
	}
	if !tester.tt.HasText(i18n.T("Updates are available in installed builds. Development builds update by rebuilding.")) {
		t.Fatalf("the development-build note is missing: %v", tester.tt.Texts())
	}
}

func TestUpdateCheckSchedule(t *testing.T) {
	post := &testPost{}
	m := newManagerForTest(post, memoryStorage(nil))
	u := &m.updates
	u.check = func(context.Context) (*mygo.Update, error) { return nil, context.DeadlineExceeded }
	tt := ui.NewTester(m.scheduleUpdateCheck, 320, 480)
	tester := &Tester{tt: tt, post: post, manager: m}
	tester.wait(t, time.Second, func() bool { return u.err != "" }, "initial check")
	u.check = func(context.Context) (*mygo.Update, error) { return &mygo.Update{Version: "0.3.0"}, nil }
	tt.Advance(6*time.Hour - time.Second)
	if u.checking || u.available != nil {
		t.Fatal("retried before the next scheduled check")
	}
	tt.Advance(time.Second)
	if !u.checking {
		t.Fatal("the window did not wake to retry the failed check")
	}
	tester.wait(t, time.Second, func() bool { return u.available != nil && u.err == "" }, "update after retry")
}

func TestUIUpdateReminder(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h int
	}{{"desktop", 760, 480}, {"phone", 320, 568}} {
		t.Run(size.name, func(t *testing.T) {
			post := &testPost{}
			m := newManagerForTest(post, memoryStorage(nil))
			for _, id := range []string{"home", "work"} {
				s := m.newSession(client.EnvironmentProfile{ID: id})
				t.Cleanup(s.disposeEnvironmentSession)
				s.connected, s.rightOpen = true, true
				m.sessions[id] = s
				m.profiles = append(m.profiles, s.profile)
			}
			m.activate("home")
			u := &m.updates
			offer := &mygo.Update{Version: "0.3.0", Notes: "A new release"}
			u.check = func(context.Context) (*mygo.Update, error) { return offer, nil }
			tt := ui.NewTester((&clientApp{manager: m}).root, size.w, size.h)
			if size.w < 760 {
				tt.SetPreferences(ui.Preferences{Pointer: ui.PointerCoarse, NoHover: true})
			}
			tester := &Tester{tt: tt, post: post, manager: m}
			view := i18n.T("View update")
			tester.wait(t, time.Second, func() bool { return tt.HasText(view) }, "update reminder")
			if !tt.HasText(i18n.T("Roam %s is available.", offer.Version)) {
				t.Fatal("the reminder is missing the version")
			}
			if err := tt.Click(i18n.T("Dismiss update reminder")); err != nil {
				t.Fatal(err)
			}
			m.activate("work")
			u.finishCheck(offer, nil)
			tester.pump()
			if tt.HasText(view) || u.available == nil {
				t.Fatal("dismissal should hide the reminder across environments and keep the update available")
			}
			u.finishCheck(&mygo.Update{Version: "0.3.1", Notes: "Release notes"}, nil)
			u.finishCheck(nil, context.DeadlineExceeded)
			tester.pump()
			if err := tt.Click(view); err != nil {
				t.Fatal(err)
			}
			tester.pump()
			install, ok := tt.Access(i18n.T("Install update"))
			if !ok || install.Bounds.Y+install.Bounds.H > float32(size.h) || !tt.HasText("Release notes") || u.installing {
				t.Fatalf("expected notes and a visible install action: %+v %v", install.Bounds, tt.Texts())
			}
			m.active.closeSettings()
			u.installing, u.downloaded, u.total = true, 1, 4
			tester.pump()
			if !tt.HasText(i18n.T("Installing update…") + " 25%") {
				t.Fatal("missing install progress after closing settings")
			}
			u.installing, u.err = false, "download failed"
			tester.pump()
			if !tt.HasText(i18n.T("Update failed")) {
				t.Fatal("missing install failure")
			}
			u.finishCheck(nil, nil)
			tester.pump()
			if tt.HasText(view) {
				t.Fatal("an up-to-date client still shows a reminder")
			}
		})
	}
}
