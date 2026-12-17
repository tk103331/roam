package app

import (
	"math"
	"testing"
	"time"

	"github.com/tk103331/roam/internal/i18n"
)

// TestMobileUsageMetricTabsAndRangeChips keeps the three usage metrics as
// equal tabs filling the row, visually apart from the smaller range chips.
func TestMobileUsageMetricTabsAndRangeChips(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startAppAt(t, ts, cfg, 390, 800, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "connect")
	session.mobilePage = "usage"
	tester.pump()

	cost, ok := tester.tt.Access(i18n.T("Cost"))
	if !ok {
		t.Fatalf("the Cost tab is missing: %v", tester.tt.Texts())
	}
	tokens, ok := tester.tt.Access(i18n.T("Tokens"))
	if !ok {
		t.Fatalf("the Tokens tab is missing: %v", tester.tt.Texts())
	}
	limits, ok := tester.tt.Access(i18n.T("Limits"))
	if !ok {
		t.Fatalf("the Limits tab is missing: %v", tester.tt.Texts())
	}
	if math.Abs(float64(cost.Bounds.W-tokens.Bounds.W)) > 1 ||
		math.Abs(float64(tokens.Bounds.W-limits.Bounds.W)) > 1 {
		t.Fatalf("metric tabs are not equal width: cost=%+v tokens=%+v limits=%+v", cost.Bounds, tokens.Bounds, limits.Bounds)
	}
	if cost.Bounds.W < 100 || cost.Bounds.H < 36 {
		t.Fatalf("metric tabs do not fill the row: %+v", cost.Bounds)
	}
	if !verticalOverlap(cost.Bounds, tokens.Bounds) || !verticalOverlap(tokens.Bounds, limits.Bounds) {
		t.Fatalf("metric tabs are not on one row: %+v %+v %+v", cost.Bounds, tokens.Bounds, limits.Bounds)
	}
	if span := limits.Bounds.X + limits.Bounds.W - cost.Bounds.X; span < 330 {
		t.Fatalf("metric tabs span only %.1f of the row", span)
	}

	week, ok := tester.tt.Access("7d")
	if !ok {
		t.Fatalf("the 7d range chip is missing: %v", tester.tt.Texts())
	}
	if week.Bounds.H >= cost.Bounds.H || week.Bounds.W >= cost.Bounds.W {
		t.Fatalf("range chips are not visually secondary: chip=%+v tab=%+v", week.Bounds, cost.Bounds)
	}
	if week.Bounds.Y+week.Bounds.H > 800 || week.Bounds.X < 0 {
		t.Fatalf("the range chip is outside the window: %+v", week.Bounds)
	}

	if err := tester.tt.Click(i18n.T("Tokens")); err != nil {
		t.Fatalf("click Tokens: %v", err)
	}
	tester.pump()
	if session.mobileUsageMetric != "tokens" {
		t.Fatalf("metric = %q, want tokens", session.mobileUsageMetric)
	}
	if err := tester.tt.Click("7d"); err != nil {
		t.Fatalf("click 7d: %v", err)
	}
	tester.pump()
	if session.mobileUsageDays != 7 {
		t.Fatalf("range = %d, want 7", session.mobileUsageDays)
	}

	// Limits says servers do not report quotas instead of showing cost as
	// if it were a quota, and the range chips do not apply there.
	if err := tester.tt.Click(i18n.T("Limits")); err != nil {
		t.Fatalf("click Limits: %v", err)
	}
	tester.pump()
	if session.mobileUsageMetric != "limits" {
		t.Fatalf("metric = %q, want limits", session.mobileUsageMetric)
	}
	if !tester.tt.HasText(i18n.T("Provider limits")) ||
		!tester.tt.HasText(i18n.T("The connected servers do not report account quotas or reset times. Cost and Tokens show usage recorded by Roam runs.")) {
		t.Fatalf("the Limits tab does not explain missing quotas: %v", tester.tt.Texts())
	}
	if tester.tt.HasText("7d") {
		t.Fatalf("the range chips still show on the Limits tab: %v", tester.tt.Texts())
	}
}
