package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
)

// settingsEnvironmentSelector chooses the environment the settings are
// about. The old client showed it above every section that reads from
// an environment.
func (s *Session) settingsEnvironmentSelector(c *ui.Context) {
	if s.manager == nil || len(s.manager.profiles) <= 1 {
		return
	}
	t := c.Theme()
	names := s.manager.environmentNames()
	ui.Column(c).Gap(6).Children(func() {
		faint(c, i18n.T("Environment"), 12)
		ui.Scroll(c).MaxHeight(100).Children(func() {
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for _, p := range s.manager.profiles {
					p := p
					session := s.manager.sessions[p.ID]
					if session == nil {
						continue
					}
					label := names[p.ID]
					if label == "" {
						label = session.envName()
					}
					button := ui.Button(c, label).MaxWidthPercent(100).MinHeight(controlMinHeight(c))
					if p.ID == s.settingsEnv {
						button.Background(t.Accent.Alpha(0.12))
					}
					button.OnClick(func() { s.selectSettingsEnvironment(p.ID) })
				}
			})
		})
	})
}

// settingsTargetPage draws a section that reads from an environment: the
// environment picker, and the section itself when that environment
// answers. An environment that does not is named, with a way to bring it
// back, as the old client showed.
func (s *Session) settingsTargetPage(c *ui.Context, showSelector bool, render func(target *Session)) {
	t := c.Theme()
	ui.Column(c).Gap(12).Children(func() {
		if s.settingsSaveErr != "" {
			ui.Text(c, s.settingsSaveErr).FontSize(12).TextColor(t.Danger)
		}
		if showSelector {
			s.settingsEnvironmentSelector(c)
		}
		target := s.settingsTarget()
		if target == nil {
			if !showSelector {
				ui.Column(c).Gap(6).Children(func() {
					ui.Text(c, i18n.T("No local environment was found.")).FontSize(13).FontWeight(600).TextColor(t.Text)
					ui.Text(c, i18n.T("Connect to the Roam server running on this machine, then reopen settings.")).
						FontSize(12).TextColor(t.TextMuted)
				})
				return
			}
			ui.Text(c, i18n.T("This environment is no longer available. Select another environment.")).
				FontSize(12).TextColor(t.TextMuted)
			return
		}
		if !target.settingsConnectionReady() {
			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, target.envName()+" · "+target.connectionLabel()).
					FontSize(12).FontWeight(600).TextColor(t.TextMuted)
				ui.Text(c, i18n.T("Connect this environment to view or change its settings.")).
					FontSize(12).TextColor(t.TextMuted)
				if target.transportBlocked {
					target.authorizationAction(c)
					return
				}
				target.reconnectButton(c)
			})
			return
		}
		render(target)
	})
}

// projectEnvironmentSelector chooses the environment a new project
// belongs to. The old client named the connection state of each, so a
// machine that does not answer was visible before the folder was
// chosen.
func (s *Session) projectEnvironmentSelector(c *ui.Context) {
	if s.manager == nil {
		return
	}
	t := c.Theme()
	ui.Column(c).Gap(6).Children(func() {
		faint(c, i18n.T("Environment"), 12)
		ui.Scroll(c).MaxHeight(120).Children(func() {
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for _, p := range s.manager.profiles {
					p := p
					session := s.manager.sessions[p.ID]
					if session == nil {
						continue
					}
					label := session.envName()
					if !session.connected || session.offline || session.transportBlocked {
						label += " · " + session.connectionLabel()
					}
					button := ui.Button(c, label).MaxWidthPercent(100).MinHeight(controlMinHeight(c))
					if p.ID == s.newProjectEnv {
						button.Background(t.Accent.Alpha(0.12))
					}
					button.OnClick(func() { s.selectProjectEnvironment(p.ID) })
				}
			})
		})
	})
}

// environmentList serves settings and the saved-environments dialog.
func (m *Manager) environmentList(c *ui.Context, leave func()) {
	if len(m.profiles) == 0 {
		faint(c, i18n.T("No environments saved yet. Connect to one to add it."), 12)
		return
	}
	names := m.environmentNames()
	if m.environmentErr != "" {
		errorNote(c, m.environmentErr)
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		for _, profile := range m.profiles {
			m.environmentCard(c, profile, names[profile.ID], leave)
		}
	})
}

func (m *Manager) environmentCard(c *ui.Context, p client.EnvironmentProfile, name string, leave func()) {
	t := c.Theme()
	session := m.sessions[p.ID]
	active := m.current == p.ID
	border := t.Border
	if active {
		border = t.Accent.Alpha(0.6)
	}
	ui.Column(c).FillWidth().Gap(8).Padding(12, 14).Radius(12).Border(1, border).Background(t.Surface).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, lucide.Monitor()).FontSize(16).TextColor(t.TextMuted)
			ui.Text(c, name).FontSize(13).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine().Tooltip(name)
			if active {
				text(c, i18n.T("Active"), 11, t.Accent)
			}
		})
		status, color := i18n.T("Not connected"), t.TextMuted
		if session != nil {
			kind, label := session.connectionStatus()
			status = label
			switch kind {
			case "direct", "relay", "connected":
				color = t.Success
			case "blocked":
				color = t.Danger
			}
		}
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(color)
			text(c, status, 11.5, color)
			if m.defaultID == p.ID {
				faint(c, i18n.T("Default environment"), 11.5)
			}
			if m.isLocalEnvironment(p.ID) {
				faint(c, i18n.T("This machine"), 11.5)
			} else if p.AccountServer != "" {
				faint(c, i18n.T("Relay account"), 11.5)
			}
		})
		address := ""
		if len(p.Routes) > 0 {
			address = p.Routes[0].URL
		}
		if session != nil {
			if connected := session.client(); connected != nil {
				address = connected.BaseURL
			}
		}
		if address != "" {
			ui.Text(c, address).FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(address)
		}
		if session != nil && !session.connecting && !session.transportBlocked && session.connErr != "" {
			ui.Text(c, session.connErr).FontSize(11.5).TextColor(t.Danger).MaxLines(3)
		}
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
			if session != nil && !active {
				ui.Button(c, i18n.T("Open")).MinHeight(controlMinHeight(c)).OnClick(func() {
					leave()
					m.activate(p.ID)
				})
			}
			if session != nil && !session.connecting && !session.settingsConnectionReady() {
				if session.transportBlocked && p.AccountServer != "" {
					session.authorizationAction(c)
				} else if !session.transportBlocked {
					session.reconnectButton(c)
				}
			}
			if m.active != nil {
				iconBtn(c, lucide.Pencil(), i18n.T("Edit alias"), func() {
					m.showEnvironments = false
					m.active.openEnvironmentAlias(p.ID)
				})
			}
			if session != nil && p.AccountServer == "" && len(p.Routes) > 0 {
				iconBtn(c, lucide.KeyRound(), i18n.T("Update token"), session.openCredentials)
			}
			if session != nil && (len(p.Routes) > 0 || p.PublicKey != "") {
				ui.Button(c, i18n.T("Routes")).MinHeight(controlMinHeight(c)).OnClick(func() { m.openEnvironmentRoutes(session) })
			}
			if m.defaultID != p.ID {
				ui.Button(c, i18n.T("Set as default")).MinHeight(controlMinHeight(c)).OnClick(func() {
					m.environmentErr = ""
					if err := m.setDefaultEnvironment(p.ID); err != nil {
						m.environmentErr = i18n.T("Could not save environment: ") + err.Error()
					}
				})
			}
			if !m.isLocalEnvironment(p.ID) && p.AccountServer == "" {
				iconBtn(c, lucide.Trash(), i18n.T("Forget environment"), func() {
					m.forgetID, m.forgetOpen = p.ID, true
				})
			}
		})
	})
}

func (s *Session) authorizationAction(c *ui.Context) {
	if s.profile.AccountServer != "" && s.manager != nil {
		relayAccountButton(c, s.manager)
		return
	}
	ui.Button(c, i18n.T("Update token")).MinHeight(controlMinHeight(c)).OnClick(s.openCredentials)
}

func (s *Session) reconnectButton(c *ui.Context) {
	if len(s.profile.Routes) > 0 {
		ui.Button(c, i18n.T("Reconnect")).MinHeight(controlMinHeight(c)).Disabled(s.connecting).
			OnClick(func() { s.connectProfile(s.profile) })
	} else if s.manager != nil {
		ui.Button(c, i18n.T("Pair again")).MinHeight(controlMinHeight(c)).OnClick(s.manager.addEnvironment)
	}
}
