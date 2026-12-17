//go:build android || ios || js

package app

import "github.com/egoist/mygo/ui"

// newTerminalSession opens a terminal over the connection to the
// environment's shell. The web and phones draw the shell with the client's
// own VT emulator, since libghostty-vt ships with desktop apps only.
func newTerminalSession(conn *terminalConn, invalidate func()) (terminalSession, error) {
	return newFallbackTerminal(conn, invalidate), nil
}

// drawTerminal shows the shell of a session.
func drawTerminal(c *ui.Context, session terminalSession) ui.Element {
	t, ok := session.(*fallbackTerminal)
	if !ok || t == nil {
		return ui.Spacer(c)
	}
	return t.view(c)
}
