package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
)

// Thread filtering is local across environments. Only an explicit switch
// to Messages sends the query to the environment named above the results.
func (s *Session) setMobileMessageSearch(messages bool) {
	s.mobileResultsScroll.Y = 0
	s.mobileSearchMessages = messages
	if messages {
		s.searchMessages(&s.mobileSearch, s.mobileQuery)
	} else {
		s.mobileSearch.reset()
	}
}

func (s *Session) mobileSearchHeader(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(6).Padding(6, 12, 0, 8).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
			iconBtn(c, lucide.ChevronLeft(), i18n.T("Close search"), s.closeMobileThreadSearch).Size(44, 44)
			label := i18n.T("Search threads")
			if s.mobileSearchMessages {
				label = i18n.T("Search messages")
			}
			ui.Row(c).AlignItems(ui.Center).Grow(1).MinWidth(0).Radius(13).Background(t.Surface).Padding(0, 0, 0, 12).Children(func() {
				ui.Icon(c, lucide.Search()).FontSize(17).TextColor(t.TextMuted)
				field := ui.TextInputBase(c, &s.mobileQuery).Label(label).Placeholder(label).FontSize(16).
					Padding(6, 8).MinHeight(44).Grow(1).MinWidth(0).Autocorrect(false)
				if s.mobileSearchFocus {
					field.Focus()
					s.mobileSearchFocus = false
				}
				if field.Changed() {
					s.setMobileMessageSearch(s.mobileSearchMessages)
				}
				if s.mobileQuery != "" {
					iconBtn(c, lucide.X(), i18n.T("Clear thread search"), func() {
						s.mobileQuery = ""
						s.setMobileMessageSearch(s.mobileSearchMessages)
						s.mobileSearchFocus = true
					}).Size(44, 44)
				}
			})
		})
		ui.Row(c).Gap(4).Padding(0, 4).Children(func() {
			for _, messages := range []bool{false, true} {
				label := i18n.T("Threads")
				if messages {
					label = i18n.T("Messages")
				}
				selected := messages == s.mobileSearchMessages
				button := ui.ButtonBase(c).Label(label).Selected(selected).Grow(1).Basis(0).Height(44).Radius(12).KeepFocus().
					AlignItems(ui.Center).Justify(ui.Center).FontSize(14).FontWeight(600).TextColor(t.TextMuted)
				if selected {
					button.Background(t.Accent.Alpha(0.10)).TextColor(t.Accent)
				}
				button.Children(func() { ui.Text(c, label) })
				if button.Clicked() && !selected {
					s.setMobileMessageSearch(messages)
				}
			}
		})
	})
}

func (s *Session) mobileMessageResults(c *ui.Context) {
	t := c.Theme()
	r := &s.mobileSearch
	ui.Scroll(c.Key("mobile-messages")).TrackScroll(&s.mobileResultsScroll).Fill().Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Padding(8, 16).Children(func() {
			ui.Icon(c, lucide.Laptop()).FontSize(14).TextColor(t.TextMuted)
			faint(c, s.envName(), 12).SingleLine().MinWidth(0).Grow(1)
		})
		switch {
		case strings.TrimSpace(s.mobileQuery) == "":
			faint(c, i18n.T("Enter a word or phrase to find messages."), 14).Padding(16)
		case r.busy:
			ui.Row(c).AlignItems(ui.Center).Padding(16).Gap(8).Children(func() {
				ui.Spinner(c).Size(16, 16)
				faint(c, i18n.T("Searching messages…"), 14)
			})
		case r.err != "" || s.client() == nil:
			ui.Column(c).Padding(16).Gap(8).Children(func() {
				if r.err != "" {
					errorNote(c, r.err)
				} else {
					faint(c, s.connectionLabel(), 14)
				}
				ui.Button(c, i18n.T("Retry")).MinHeight(44).Disabled(s.client() == nil).OnClick(func() { s.setMobileMessageSearch(true) })
			})
		case len(r.hits) == 0:
			faint(c, i18n.T("No messages match your search."), 14).Padding(16)
		default:
			for _, hit := range r.hits {
				row := clickableRow(c.Key(hit.MessageID), hit.Snippet, func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
							text(c, hit.ThreadTitle, 15, t.Text, 600).SingleLine().Grow(1).MinWidth(0)
							faint(c, relativeTime(hit.CreatedAt), 12).Shrink(0)
						})
						text(c, hit.Snippet, 14, t.Text).MaxLines(3).FixedLineHeight(20)
						faint(c, hit.ProjectName, 12).SingleLine()
					})
					ui.Icon(c, lucide.ChevronRight()).FontSize(16).TextColor(t.TextMuted)
				}).Padding(12, 16).MinHeight(64).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
				if row.Clicked() {
					s.openMessageHit(hit.ThreadID, hit.MessageID, s.mobileQuery)
				}
			}
		}
	})
}
