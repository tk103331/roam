package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
)

// connectScreen is the entry point before the first environment is connected.
func connectScreen(c *ui.Context, s *Session, m *Manager) {
	t := c.Theme()
	ui.Scroll(c).Fill().Center().Padding(16).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(440).Gap(16).
			Padding(20).Radius(14).Border(1, t.Border).Background(t.Surface).Children(func() {
			brandWordmark(c, 24)
			text(c, i18n.T("Connect to an environment"), 17, t.Text, 600)
			if m != nil && m.localStarting {
				faint(c, i18n.T("Starting the local environment…"), 12)
			}
			if m != nil && m.localErr != "" {
				errorNote(c, m.localErr)
			}
			if s != nil {
				environmentConnectionForm(c, s)
			}
			if m != nil {
				ui.Row(c).Wrap().Gap(8).Children(func() {
					relayAccountButton(c, m)
					if len(m.profiles) > 0 {
						ui.Button(c, i18n.T("Saved environments")).MinHeight(controlMinHeight(c)).OnClick(func() { m.showEnvironments = true })
					}
				})
			}
		})
	})
	if m != nil {
		if s != nil {
			environmentAliasDialog(c, s)
		}
		m.dialogs(c)
	}
}

func relayAccountButton(c *ui.Context, m *Manager) {
	label := i18n.T("Sign in to Relay")
	if m.accountSessionValid() {
		label = i18n.T("Relay account")
	}
	ui.Button(c, label).MinHeight(controlMinHeight(c)).OnClick(func() { m.accountOpen = true })
}

func environmentConnectionForm(c *ui.Context, s *Session) {
	busy := s.connecting || s.pairingImageBusy
	submit := func() { s.connect(s.serverURL, s.token) }
	ui.Field(c, i18n.T("Server address"), func() {
		ui.TextInput(c, &s.serverURL).Placeholder(i18n.T("Server, e.g. http://127.0.0.1:4870")).
			MinHeight(controlMinHeight(c)).Disabled(busy).OnSubmit(submit)
	})
	ui.Field(c, i18n.T("Token"), func() {
		ui.TextInput(c, &s.token).Placeholder(i18n.T("Token, or paste a roam:// pair link")).
			Password().MinHeight(controlMinHeight(c)).Disabled(busy).OnSubmit(submit)
	})
	hint := i18n.T("Find the token in the environment data directory, or run `roam pair`.")
	if compact(c) {
		hint = i18n.T("Scan the pairing QR code on your computer's Access page, or paste its pairing link.")
	}
	faint(c, hint, 11)
	if s.connErr != "" {
		errorNote(c, s.connErr)
	}
	connectButton := func(primary bool) {
		label := i18n.T("Connect")
		if s.connecting {
			label = i18n.T("Connecting…")
		}
		if primary {
			ui.PrimaryButton(c, label).MinHeight(controlMinHeight(c)).Disabled(busy).OnClick(submit)
		} else {
			ui.Button(c, label).MinHeight(controlMinHeight(c)).Disabled(busy).OnClick(submit)
		}
	}
	qrButton := func(primary bool) {
		if jsRuntime {
			return
		}
		label := i18n.T("Import pairing QR")
		if cameraQR() {
			label = i18n.T("Scan pairing QR")
		}
		if s.pairingImageBusy {
			label = i18n.T("Reading QR code…")
		}
		var b ui.Element
		if primary {
			b = ui.PrimaryButton(c, "")
		} else {
			b = ui.Button(c, "")
		}
		b.Label(label).MinHeight(controlMinHeight(c)).Children(func() {
			ui.Icon(c, lucide.QrCode()).FontSize(15)
			ui.Text(c, label)
		}).Disabled(busy).OnClick(s.scanEnvironmentQR)
	}
	ui.Row(c).Wrap().Gap(8).Children(func() {
		// On a phone scanning the computer's QR code is the short way in,
		// so it leads; a computer keeps Connect first and imports an image.
		if compact(c) {
			qrButton(true)
			connectButton(false)
		} else {
			connectButton(true)
			qrButton(false)
		}
	})
}

func addEnvironmentDialog(c *ui.Context, m *Manager) {
	if m.pending == nil {
		return
	}
	if !m.pendingOpen {
		m.closePending()
		return
	}
	modal(c, &m.pendingOpen, func() {
		dialogPanel(c, 440).Children(func() {
			text(c, i18n.T("Add environment"), 16, c.Theme().Text, 600)
			environmentConnectionForm(c, m.pending)
			dialogFooter(c, func() {
				relayAccountButton(c, m)
				ui.Button(c, i18n.T("Cancel")).MinHeight(controlMinHeight(c)).OnClick(m.closePending)
			})
		})
	})
}

// dangerWash is the translucent wash an error card sits on.
func (s *Session) dangerWash(c *ui.Context) ui.Color {
	return c.Theme().Danger.Alpha(0.1)
}

// dialogs draws the environment management and Relay overlays.
func (m *Manager) dialogs(c *ui.Context) {
	environmentsDialog(c, m)
	addEnvironmentDialog(c, m)
	forgetEnvironmentDialog(c, m)
	relayAccountDialog(c, m)
	environmentRoutesDialog(c, m)
	if target := m.credentialEnv; target != nil {
		if target.showCredentials {
			credentialsDialog(c, target)
		} else if !target.connecting {
			target.closeCredentials()
		}
	}
}

func environmentsDialog(c *ui.Context, m *Manager) {
	modal(c, &m.showEnvironments, func() {
		dialogPanel(c, 500).Children(func() {
			text(c, i18n.T("Environments"), 16, c.Theme().Text, 600)
			m.environmentList(c, func() { m.showEnvironments = false })
			dialogFooter(c, func() {
				ui.Button(c, i18n.T("Close")).MinHeight(controlMinHeight(c)).OnClick(func() { m.showEnvironments = false })
				ui.PrimaryButton(c, i18n.T("Add environment")).MinHeight(controlMinHeight(c)).OnClick(func() {
					m.showEnvironments = false
					m.addEnvironment()
				})
			})
		})
	})
}

func forgetEnvironmentDialog(c *ui.Context, m *Manager) {
	modal(c, &m.forgetOpen, func() {
		dialogPanel(c, 420).Children(func() {
			text(c, i18n.T("Forget environment"), 16, c.Theme().Text, 600)
			text(c, m.environmentNames()[m.forgetID], 13, c.Theme().Text, 600)
			faint(c, i18n.T("Forget this connection? Local drafts and queued messages are kept. Remote projects and running tasks are not deleted."), 12)
			dialogFooter(c, func() {
				ui.Button(c, i18n.T("Cancel")).MinHeight(controlMinHeight(c)).OnClick(func() { m.forgetOpen = false })
				ui.PrimaryButton(c, i18n.T("Forget")).MinHeight(controlMinHeight(c)).OnClick(func() {
					m.forgetOpen = false
					m.forget(m.forgetID)
				})
			})
		})
	})
}

// relayAccountDialog signs in, registers, and signs out of a Relay
// account, which discovers the environments it owns.
func relayAccountDialog(c *ui.Context, m *Manager) {
	modal(c, &m.accountOpen, func() {
		t := c.Theme()
		dialogPanel(c, 400).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, lucide.UserRound()).FontSize(16).TextColor(t.TextMuted)
				text(c, i18n.T("Relay account"), 16, t.Text, 600)
				ui.Spacer(c)
			})
			_, height := c.Size()
			ui.Scroll(c).FillWidth().MaxHeight(min(600, height-140)).Children(func() {
				relayAccountView(c, m)
			})
			ui.Button(c, i18n.T("Close")).MinHeight(controlMinHeight(c)).OnClick(func() { m.accountOpen = false })
		})
	})
}
