package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/app/icons/lucide"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

// mobileEnvironmentMenu picks the environments a phone page aggregates.
func (s *Session) mobileEnvironmentMenu(c *ui.Context, chosen *string, reload func()) {
	label := i18n.T("All environments")
	if *chosen != "" {
		if s.manager != nil {
			label = s.manager.environmentNames()[*chosen]
		}
		if label == "" {
			label = *chosen
		}
	}
	ui.Button(c, "").Label("").Label(i18n.T("Environments")).MinHeight(controlMinHeight(c)).Children(func() {
		ui.Icon(c, lucide.Network()).FontSize(14)
		ui.Text(c, label).SingleLine().MaxWidth(180)
	}).PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(i18n.T("All environments")).Checked(*chosen == "").Chosen() {
			*chosen = ""
			reload()
		}
		if s.manager != nil {
			names := s.manager.environmentNames()
			for _, p := range s.manager.profiles {
				p := p
				if m.Item(names[p.ID]).Checked(*chosen == p.ID).Chosen() {
					*chosen = p.ID
					reload()
				}
			}
		}
	})
}

// mobilePullRequestsPage is the phone's pull request list: an
// environment filter and a state filter above the rows.
func (s *Session) mobilePullRequestsPage(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(10, 14, 8, 14).Gap(6).Children(func() {
			s.mobileEnvironmentMenu(c, &s.mobilePREnv, s.loadMobilePullRequests)
			stateLabel := map[string]string{"OPEN": i18n.T("Open"), "CLOSED": "Closed", "MERGED": "Merged", "": i18n.T("All PRs")}[s.mobilePRState]
			ui.Button(c, "").Label("").Label(i18n.T("PR state")).MinHeight(controlMinHeight(c)).Children(func() {
				ui.Text(c, stateLabel).SingleLine()
				ui.Icon(c, lucide.ChevronDown()).FontSize(14)
			}).PopoverMenuButton(func(m *ui.Menu) {
				for _, value := range []string{"OPEN", "CLOSED", "MERGED", ""} {
					value := value
					text := map[string]string{"OPEN": i18n.T("Open"), "CLOSED": "Closed", "MERGED": "Merged", "": i18n.T("All PRs")}[value]
					if m.Item(text).Checked(s.mobilePRState == value).Chosen() {
						s.mobilePRState = value
					}
				}
			})
			ui.Text(c, i18n.T("Pull requests associated with your project threads.")).
				FontSize(12).TextColor(t.TextMuted)
		})
		ui.Column(c).Padding(0, 14, 24, 14).Gap(4).Children(func() {
			if s.mobilePRBusy {
				ui.Row(c).Padding(32).Center().Children(func() {
					ui.Spinner(c).Size(22, 22).Label(i18n.T("Loading pull requests"))
				})
			} else if s.mobilePRErr != "" {
				ui.Column(c).Padding(18).Gap(8).Children(func() {
					text(c, i18n.T("Some projects could not be checked"), 14, t.Text, 600)
					ui.Text(c, s.mobilePRErr).FontSize(12).TextColor(t.Danger)
				})
			}
			count := 0
			for _, row := range s.mobilePRRows {
				row := row
				if state := s.mobilePRState; state != "" && strings.ToUpper(row.PR.State) != state {
					continue
				}
				count++
				rowEl := clickableRow(c, row.PR.Title, func() {
					ui.Text(c, fmt.Sprintf("#%d  %s", row.PR.Number, row.PR.Title)).FontSize(16).FontWeight(500).TextColor(t.Text)
					faint(c, row.Project+" · "+row.Environment, 12)
					ui.Text(c, row.PR.HeadBranch+" → "+row.PR.BaseBranch+" · "+row.PR.State).
						FontSize(12).TextColor(t.TextMuted).SingleLine()
				}).Padding(18).MinHeight(84).Gap(8)
				if rowEl.Clicked() {
					c.OpenURL(row.PR.URL)
				}
			}
			if count == 0 && !s.mobilePRBusy && s.mobilePRErr == "" {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(24, 28).Gap(10).Children(func() {
					ui.Box(c).Size(52, 52).Center().Radius(16).Background(t.Surface).Children(func() {
						ui.Icon(c, lucide.GitPullRequest()).FontSize(26).TextColor(t.TextMuted)
					})
					ui.Text(c, i18n.T("No matching pull requests")).FontSize(18).FontWeight(600).
						TextColor(t.Text).TextAlign(ui.Center)
					ui.Text(c, i18n.T("Pull requests from the selected environments' project threads appear here.")).
						FontSize(13.5).FixedLineHeight(19).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(280)
				})
			}
		})
	})
}

// mobileUsagePage is the phone's usage summary: the metric and range
// pickers above the totals, the daily bars, and the providers.
func (s *Session) mobileUsagePage(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(4, 16, 24, 16).Gap(10).Children(func() {
			// Metric is the primary switch: three equal tabs fill the row.
			ui.Row(c).FillWidth().Gap(2).Padding(3).Radius(12).
				Background(t.Surface).Border(1, t.Border).Children(func() {
				for _, option := range []struct {
					value, label string
				}{{"cost", i18n.T("Cost")}, {"tokens", i18n.T("Tokens")}, {"limits", i18n.T("Limits")}} {
					option := option
					selected := s.mobileUsageMetric == option.value
					color := t.TextMuted
					if selected {
						color = t.AccentText
					}
					b := ui.ButtonBase(c).Label(option.label).Grow(1).MinWidth(0).MinHeight(38).
						AlignItems(ui.Center).Justify(ui.Center).Radius(9).Children(func() {
						ui.Text(c, option.label).FontSize(13.5).FontWeight(600).TextColor(color).SingleLine()
					})
					if selected {
						b.Background(t.Accent)
					} else if b.Hovered() {
						b.Background(t.SurfaceHover)
					}
					b.OnClick(func() { s.mobileUsageMetric = option.value })
				}
			})
			// Range is the secondary filter: small tinted chips, not tabs.
			// It applies to recorded cost and tokens, not to provider limits.
			if s.mobileUsageMetric != "limits" {
				ui.Row(c).Gap(6).Children(func() {
					for _, option := range []struct {
						days  int
						label string
					}{{1, i18n.T("Today")}, {7, "7d"}, {30, "30d"}, {90, "90d"}} {
						option := option
						selected := s.mobileUsageDays == option.days
						color := t.TextMuted
						if selected {
							color = t.Accent
						}
						b := toolbarButton(c, "").Label(option.label).MinHeight(32).Padding(5, 12).Radius(16).
							Children(func() {
								ui.Text(c, option.label).FontSize(12).FontWeight(500).TextColor(color).SingleLine()
							})
						if selected {
							b.Background(t.Accent.Alpha(0.13))
						} else if b.Hovered() {
							b.Background(t.SurfaceHover)
						}
						b.OnClick(func() {
							s.mobileUsageDays = option.days
							s.loadMobileUsage()
						})
					}
				})
			}
			s.mobileEnvironmentMenu(c, &s.mobileUsageEnv, s.loadMobileUsage)
			if s.mobileUsageMetric == "limits" {
				s.mobileUsageLimits(c)
				return
			}

			// The report: every selected environment's usage summed.
			var report proto.UsageReport
			byDay := map[string]proto.UsageDay{}
			byProvider := map[string]proto.UsageProvider{}
			providerInfo := map[string]proto.Provider{}
			busy, available, unavailable := false, 0, 0
			for _, session := range s.mobileSessions(s.mobileUsageEnv) {
				if !session.settingsConnectionReady() {
					unavailable++
					continue
				}
				if session.usageBusy {
					busy = true
					continue
				}
				if session.usageErr != "" {
					unavailable++
					continue
				}
				if session.usageDays != s.mobileUsageDays {
					continue
				}
				current := session.usageReport
				available++
				report.Totals.Runs += current.Totals.Runs
				report.Totals.Tokens += current.Totals.Tokens
				report.Totals.Cost += current.Totals.Cost
				if report.Since == "" || current.Since < report.Since {
					report.Since = current.Since
				}
				for _, day := range current.Days {
					sum := byDay[day.Date]
					sum.Date, sum.Runs, sum.Tokens, sum.Cost = day.Date, sum.Runs+day.Runs, sum.Tokens+day.Tokens, sum.Cost+day.Cost
					byDay[day.Date] = sum
				}
				for _, provider := range current.Providers {
					if _, ok := providerInfo[provider.Provider]; !ok {
						providerInfo[provider.Provider] = session.displayProvider(provider.Provider)
					}
					sum := byProvider[provider.Provider]
					sum.Provider, sum.Runs, sum.Tokens, sum.Cost = provider.Provider, sum.Runs+provider.Runs, sum.Tokens+provider.Tokens, sum.Cost+provider.Cost
					byProvider[provider.Provider] = sum
				}
			}
			if busy {
				ui.Row(c).Padding(24).Gap(12).Center().Children(func() {
					ui.Spinner(c).Size(24, 24).Label(i18n.T("Loading usage"))
					faint(c, i18n.T("Loading usage…"), 14)
				})
				return
			}
			if unavailable > 0 {
				label := i18n.T("environments")
				if available == 1 {
					label = i18n.T("environment")
				}
				faint(c, i18n.T("Showing %d available %s · %d unavailable", available, label, unavailable), 12)
			}
			if available == 0 {
				ui.Column(c).Gap(8).Children(func() {
					faint(c, i18n.T("Usage is unavailable. Reconnect an environment or try again."), 14)
					ui.Button(c, "").Label(i18n.T("Try again")).MinHeight(controlMinHeight(c)).Children(func() {
						ui.Icon(c, lucide.RefreshCw()).FontSize(15)
						ui.Text(c, i18n.T("Try again"))
					}).OnClick(s.loadMobileUsage)
				})
				return
			}
			metric := s.mobileUsageMetric
			title, total, note := i18n.T("Recorded cost"), fmt.Sprintf("$%.2f", report.Totals.Cost),
				i18n.T("Cost reported by runs in the selected environments.")
			if metric == "tokens" {
				title, total, note = i18n.T("Recorded tokens"), humanTokens(report.Totals.Tokens),
					i18n.T("Token usage reported by runs in the selected environments.")
			}
			var dates []string
			var peak float64
			for date, day := range byDay {
				dates = append(dates, date)
				value := day.Cost
				if metric == "tokens" {
					value = float64(day.Tokens)
				}
				if value > peak {
					peak = value
				}
			}
			sort.Strings(dates)
			rangeLabel := i18n.T("Last %d days", s.mobileUsageDays)
			if s.mobileUsageDays == 1 {
				rangeLabel = i18n.T("Today")
			}
			chart := func() {
				if peak == 0 {
					ui.Row(c).Padding(18, 0).Gap(8).Children(func() {
						ui.Icon(c, lucide.ChartColumn()).FontSize(24).TextColor(t.TextMuted)
						faint(c, i18n.T("No ")+metric+i18n.T(" reported in this range."), 13)
					})
					return
				}
				ui.Row(c).AlignItems(ui.End).Gap(3).Height(174).Children(func() {
					for _, date := range dates {
						day := byDay[date]
						value := day.Cost
						if metric == "tokens" {
							value = float64(day.Tokens)
						}
						height := float32(2)
						if peak > 0 {
							height += 166 * float32(value) / float32(peak)
						}
						ui.Box(c).Grow(1).MinWidth(1).Height(height).Radius(3).Background(t.Accent)
					}
				})
			}
			ui.Column(c).Padding(18).Radius(18).Border(1, t.Border).Background(t.Surface).Gap(10).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					faint(c, title, 13)
					ui.Spacer(c)
					faint(c, rangeLabel, 12)
				})
				ui.Text(c, total).FontSize(36).Bold().TextColor(t.Text)
				ui.Text(c, i18n.T("%d runs · %s tokens", report.Totals.Runs, humanTokens(report.Totals.Tokens))).
					FontSize(12).TextColor(t.TextMuted)
				chart()
				ui.Row(c).Children(func() {
					faint(c, report.Since, 11)
					ui.Spacer(c)
					faint(c, i18n.T("Today"), 11)
				})
				faint(c, note, 12)
			})
			if report.Totals.Runs == 0 {
				faint(c, i18n.T("No usage recorded in this range."), 14)
			}
			var providers []proto.UsageProvider
			for _, provider := range byProvider {
				providers = append(providers, provider)
			}
			sort.Slice(providers, func(i, j int) bool {
				if metric == "tokens" && providers[i].Tokens != providers[j].Tokens {
					return providers[i].Tokens > providers[j].Tokens
				}
				if metric == "cost" && providers[i].Cost != providers[j].Cost {
					return providers[i].Cost > providers[j].Cost
				}
				return providers[i].Provider < providers[j].Provider
			})
			if len(providers) > 0 {
				faint(c, i18n.T("Providers"), 14)
				ui.Column(c).Radius(18).Border(1, t.Border).Background(t.Surface).Children(func() {
					for _, provider := range providers {
						provider := provider
						amount, share := fmt.Sprintf("$%.2f", provider.Cost), 0.0
						if metric == "cost" && report.Totals.Cost > 0 {
							share = provider.Cost / report.Totals.Cost
						}
						if metric == "tokens" {
							amount = humanTokens(provider.Tokens)
							if report.Totals.Tokens > 0 {
								share = float64(provider.Tokens) / float64(report.Totals.Tokens)
							}
						}
						ui.Column(c).Padding(16).Gap(10).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								p := providerInfo[provider.Provider]
								providerIcon(c, p, 20)
								ui.Text(c, p.Name).FontSize(16).FontWeight(500).TextColor(t.Text).SingleLine().MinWidth(0).Grow(1)
								ui.Text(c, amount).FontSize(16).TextColor(t.Text)
							})
							ui.Column(c).Height(4).Radius(2).Background(t.Border).Children(func() {
								ui.Box(c).WidthPercent(float32(min(1, share) * 100)).Height(4).Radius(2).Background(t.Accent)
							})
							faint(c, i18n.T("%.1f%% · %s tokens · %d runs", share*100, humanTokens(provider.Tokens), provider.Runs), 12)
						})
					}
				})
			}
			ui.Button(c, "").Label(i18n.T("Refresh")).MinHeight(controlMinHeight(c)).Children(func() {
				ui.Icon(c, lucide.RefreshCw()).FontSize(15)
				ui.Text(c, i18n.T("Refresh"))
			}).OnClick(s.loadMobileUsage)
		})
	})
}

// mobileUsageLimits is the Limits tab: environments report recorded usage
// but not account quotas or reset times, so it says that plainly rather
// than showing cost numbers under a limits heading.
func (s *Session) mobileUsageLimits(c *ui.Context) {
	t := c.Theme()
	sessions := s.mobileSessions(s.mobileUsageEnv)
	available, unavailable := 0, 0
	for _, session := range sessions {
		if session.settingsConnectionReady() {
			available++
		} else {
			unavailable++
		}
	}
	if unavailable > 0 {
		label := i18n.T("environments")
		if available == 1 {
			label = i18n.T("environment")
		}
		faint(c, i18n.T("Showing %d available %s · %d unavailable", available, label, unavailable), 12)
	}
	ui.Column(c).FillWidth().Padding(18).Radius(18).Border(1, t.Border).Background(t.Surface).Gap(12).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Box(c).Size(38, 38).Radius(11).Background(t.Background).Center().Children(func() {
				ui.Icon(c, lucide.Clock()).FontSize(20).TextColor(t.TextMuted)
			})
			ui.Text(c, i18n.T("Provider limits")).FontSize(16).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0)
		})
		ui.Text(c, i18n.T("The connected servers do not report account quotas or reset times. Cost and Tokens show usage recorded by Roam runs.")).
			FontSize(13).FixedLineHeight(19).TextColor(t.TextMuted)
	})
	ui.Button(c, "").Label(i18n.T("Refresh")).MinHeight(controlMinHeight(c)).Children(func() {
		ui.Icon(c, lucide.RefreshCw()).FontSize(15)
		ui.Text(c, i18n.T("Refresh"))
	}).OnClick(s.loadMobileUsage)
}

// settingsSectionSaves is whether a section's page shows a save button.
func settingsSectionSaves(section string) bool {
	switch section {
	case "providers", "access":
		return true
	}
	return false
}

// mobileSettingsPage is the phone's settings: an index of the sections,
// or the section's page with a save footer.
func (s *Session) mobileSettingsPage(c *ui.Context) {
	t := c.Theme()
	if s.mobileSettingsDetail != "" {
		ui.Column(c).Fill().Children(func() {
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).Padding(16, 18, 24, 18).Children(func() {
					s.settingsSectionView(c)
				})
			})
			if settingsSectionSaves(s.settingsSection) {
				target := s.settingsTarget()
				if target != nil && target.settingsConnectionReady() {
					ui.Row(c).Gap(8).Padding(10, 18).AlignItems(ui.Center).
						Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
						ui.Spacer(c)
						save := ui.PrimaryButton(c, "").Label(i18n.T("Save")).MinHeight(controlMinHeight(c)).Children(func() {
							ui.Icon(c, lucide.Check()).FontSize(15)
							ui.Text(c, i18n.T("Save"))
						})
						if s.settingsSaveBusy {
							save.Disabled(true)
						}
						save.OnClick(func() { s.saveTargetSettings(target) })
					})
				}
			}
		})
		return
	}
	row := func(title, detail string, icon *ui.SVG, press func()) {
		r := clickableRow(c, title, func() {
			ui.Column(c).Size(36, 36).Radius(10).Background(t.Background).Center().Shrink(0).Children(func() {
				ui.Icon(c, icon).FontSize(20).TextColor(t.TextMuted)
			})
			ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(16).FontWeight(500).TextColor(t.Text)
				ui.Text(c, detail).FontSize(12).FixedLineHeight(17).TextColor(t.TextMuted).MaxLines(2)
			})
			ui.Icon(c, lucide.ChevronRight()).FontSize(18).TextColor(t.TextMuted).Shrink(0)
		}).AlignItems(ui.Center).Gap(12).MinHeight(64).Padding(10, 12)
		if r.Clicked() {
			press()
		}
	}
	count := 1
	if s.manager != nil {
		count = len(s.manager.profiles)
	}
	items := []struct {
		title, detail string
		icon          *ui.SVG
		press         func()
	}{
		{i18n.T("Account"), i18n.T("Use one Relay account to find your computers across networks."),
			lucide.UserRound(), func() { s.openMobileSettingsSection("account") }},
		{i18n.T("Environments"), i18n.T("%d saved · manage connections and names", count),
			lucide.Network(), func() { s.openMobileSettingsSection("environments") }},
		{i18n.T("Appearance"), i18n.T("Theme and accent on this client"),
			lucide.Sparkles(), func() { s.openMobileSettingsSection("appearance") }},
		{i18n.T("General"), i18n.T("The environment's name and defaults for new threads."),
			lucide.Settings(), func() { s.openMobileSettingsSection("general") }},
		{i18n.T("Providers"), i18n.T("CLI status, models and sign in by environment"),
			lucide.Bot(), func() { s.openMobileSettingsSection("providers") }},
		{i18n.T("Worktrees"), i18n.T("Checkouts used by your threads"),
			lucide.GitBranch(), func() { s.openMobileSettingsSection("worktrees") }},
		{i18n.T("Projects"), i18n.T("Folders and conversations across environments"),
			lucide.Folder(), func() { s.mobilePage = "projects" }},
		{i18n.T("About"), i18n.T("Server and protocol information"),
			lucide.Info(), func() { s.openMobileSettingsSection("about") }},
	}
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(16, 18, 24, 18).Gap(22).Children(func() {
			ui.Column(c).Radius(18).Background(t.Surface).Clip().Children(func() {
				for i, item := range items {
					item := item
					if i > 0 {
						ui.Row(c).Padding(0, 16).Children(func() {
							ui.Box(c).Grow(1).Height(1).Background(t.Border)
						})
					}
					row(item.title, item.detail, item.icon, item.press)
				}
			})
		})
	})
}

// openMobileSettingsSection opens the phone's settings on one section.
func (s *Session) openMobileSettingsSection(section string) {
	s.setSettingsSection(section)
	s.mobileSettingsDetail = section
}
