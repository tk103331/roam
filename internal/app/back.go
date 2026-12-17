package app

import "runtime"

// mobileBackKey reports whether the platform delivers the system back
// gesture as Escape, as Android and iOS do. Tests switch it on to exercise
// phone navigation on a computer.
var mobileBackKey = func() bool {
	return runtime.GOOS == "android" || runtime.GOOS == "ios"
}

// backAvailable reports whether the current screen has a previous level to
// return to. Android's back gesture and the mouse's back button use it so a
// subpage goes back instead of putting the whole app in the background.
func (s *Session) backAvailable() bool {
	switch {
	case s.showNewThread:
		return true
	case s.mobileSurface != "":
		return true
	case s.mobileThreadSearch:
		return true
	case s.mobilePage == "settings", s.mobilePage == "projects", s.mobilePage == "prs", s.mobilePage == "usage":
		return true
	case s.narrow && s.selected != "":
		return true
	}
	return false
}

// navigateBack moves one level back, in the same order as the on-screen
// back buttons: a phone surface, search or settings detail first, then the
// page itself, then the open thread.
func (s *Session) navigateBack() {
	switch {
	case s.showNewThread:
		s.showNewThread = false
	case s.mobileSurface != "":
		s.closeMobileSurface()
	case s.mobileThreadSearch:
		s.closeMobileThreadSearch()
	case s.mobilePage == "settings":
		if s.mobileSettingsDetail != "" {
			if s.mobileSettingsDetail == "environments" {
				s.setSettingsSection("environments")
			}
			s.mobileSettingsDetail = ""
			return
		}
		s.mobilePage = "threads"
	case s.mobilePage != "threads":
		s.mobilePage = "threads"
	case s.narrow && s.selected != "":
		s.persistView()
		s.selected = ""
	}
}
