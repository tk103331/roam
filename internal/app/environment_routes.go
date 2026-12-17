package app

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
)

type environmentRouteEditor struct {
	target     *Session
	open       bool
	preference string
	address    string
	removed    map[string]bool
	saving     bool
	err        string
}

func (m *Manager) openEnvironmentRoutes(target *Session) {
	preference := target.profile.Preference
	if preference == "" {
		preference = "auto"
	}
	m.routeEditor = &environmentRouteEditor{target: target, open: true, preference: preference, removed: map[string]bool{}}
}

func environmentRoutesDialog(c *ui.Context, m *Manager) {
	editor := m.routeEditor
	if editor == nil {
		return
	}
	s := editor.target
	if !editor.open || m.sessions[s.profile.ID] != s {
		m.routeEditor = nil
		return
	}
	profile := s.profile
	editable := editor.canEdit()
	modal(c, &editor.open, func() {
		if editor.saving {
			editor.open = true
		}
		t := c.Theme()
		dialogPanel(c, 520).Children(func() {
			text(c, i18n.T("Connection routes"), 16, t.Text, 600)
			ui.Text(c, s.envName()).FontSize(13).FontWeight(600).TextColor(t.Text).SingleLine()
			active := ""
			if connection := s.client(); connection != nil && s.settingsConnectionReady() {
				active = connection.BaseURL
			}
			for _, route := range profile.Routes {
				label := i18n.T("Direct")
				if route.Kind == "relay" {
					label = "Relay"
				}
				ui.Column(c).FillWidth().Gap(4).Padding(8, 10).Radius(7).Background(t.Surface).Children(func() {
					ui.Row(c).Wrap().Gap(8).Children(func() {
						text(c, label, 12, t.Text, 600)
						if route.URL == active {
							text(c, i18n.T("In use"), 11, t.Success)
						}
					})
					ui.Text(c, route.URL).FontSize(12).TextColor(t.TextMuted).MaxLines(2).Selectable().Tooltip(route.URL)
					if editable && route.Kind == "direct" {
						removed := editor.removed[route.URL]
						action := i18n.T("Remove address")
						if removed {
							action = i18n.T("Keep address")
							faint(c, i18n.T("Marked for removal"), 11)
						}
						ui.Button(c, action).MinHeight(controlMinHeight(c)).Disabled(s.connecting).
							OnClick(func() { editor.removed[route.URL] = !removed })
					}
				})
			}
			if !editable {
				faint(c, i18n.T("Route preference")+" · "+routePreferenceLabel(editor.preference), 12)
				ui.Button(c, i18n.T("Close")).MinHeight(controlMinHeight(c)).OnClick(func() { editor.open = false })
				return
			}
			faint(c, i18n.T("Route preference"), 12)
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for _, preference := range []string{"auto", "direct-only", "relay-only"} {
					button := ui.Button(c, routePreferenceLabel(preference)).MinHeight(controlMinHeight(c)).
						Disabled(s.connecting || !allowsRoutePreference(editor.keptRoutes(), preference, editor.address))
					if preference == editor.preference {
						button.Background(t.Accent.Alpha(0.12))
					}
					button.OnClick(func() { editor.preference = preference })
				}
			})
			ui.Field(c, i18n.T("New direct address"), func() {
				ui.TextInput(c, &editor.address).Placeholder("https://workstation.example.com").
					MinHeight(controlMinHeight(c)).Disabled(s.connecting).OnSubmit(editor.save)
			})
			faint(c, i18n.T("Roam verifies that a new address belongs to this environment before saving it."), 11.5)
			if editor.err != "" {
				errorNote(c, editor.err)
			}
			dialogFooter(c, func() {
				ui.Button(c, i18n.T("Cancel")).MinHeight(controlMinHeight(c)).Disabled(s.connecting).OnClick(func() { editor.open = false })
				label := i18n.T("Save and reconnect")
				if s.connecting {
					label = i18n.T("Connecting…")
				}
				ui.PrimaryButton(c, label).MinHeight(controlMinHeight(c)).Disabled(s.connecting).OnClick(editor.save)
			})
		})
	})
}

func (e *environmentRouteEditor) canEdit() bool {
	p := e.target.profile
	return !e.target.manager.isLocalEnvironment(p.ID) && p.AccountServer == "" && p.PublicKey != ""
}

func (e *environmentRouteEditor) keptRoutes() []client.Route {
	var routes []client.Route
	for _, route := range e.target.profile.Routes {
		if !e.removed[route.URL] {
			routes = append(routes, route)
		}
	}
	return routes
}

func (e *environmentRouteEditor) save() {
	s := e.target
	if s.connecting || !e.canEdit() {
		return
	}
	e.err = ""
	profile := s.profile
	profile.Preference = e.preference
	profile.Routes = e.keptRoutes()
	newAddress := ""
	if address := strings.TrimSpace(e.address); address != "" {
		parsed, err := client.PairingProfile(address, "")
		_, _, pairingLink := client.ParsePairing(address)
		if err != nil || pairingLink || len(parsed.Routes) != 1 || parsed.Routes[0].Kind != "direct" {
			e.err = i18n.T("Enter a direct HTTP or HTTPS server address.")
			return
		}
		direct := parsed.Routes[0]
		newAddress = direct.URL
		routes := []client.Route{direct}
		for _, route := range profile.Routes {
			if route.URL != newAddress {
				routes = append(routes, route)
			}
		}
		profile.Routes = routes
	}
	if !allowsRoutePreference(profile.Routes, profile.Preference, "") {
		e.err = i18n.T("No saved address matches this route preference.")
		return
	}
	e.saving = true
	s.connectWithRoutes(profile, newAddress, func(err error) {
		e.saving = false
		if err != nil {
			e.err = friendlyError(err)
			if errors.Is(err, client.ErrIdentityMismatch) {
				e.err = i18n.T("This address belongs to a different environment.")
			}
			return
		}
		e.open = false
	})
}

func routePreferenceLabel(preference string) string {
	switch preference {
	case "direct-only":
		return i18n.T("Direct only")
	case "relay-only":
		return i18n.T("Relay only")
	default:
		return i18n.T("Automatic")
	}
}

func allowsRoutePreference(routes []client.Route, preference, proposedAddress string) bool {
	if preference != "relay-only" && strings.TrimSpace(proposedAddress) != "" {
		return true
	}
	for _, route := range routes {
		if preference == "auto" || preference == route.Kind+"-only" {
			return true
		}
	}
	return false
}
