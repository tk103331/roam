package app

import (
	"testing"

	"github.com/tk103331/roam/internal/proto"
)

// TestRelayAccessNeedsRegistration keeps Access offering "Connect Relay"
// after the account removed this computer, instead of showing only a route
// that retries forever. A route that is connecting or online is left alone.
func TestRelayAccessNeedsRegistration(t *testing.T) {
	cases := []struct {
		name   string
		status proto.RelayAccessStatus
		want   bool
	}{
		{"not configured", proto.RelayAccessStatus{}, false},
		{"connecting", proto.RelayAccessStatus{Configured: true, State: "connecting"}, false},
		{"online", proto.RelayAccessStatus{Configured: true, State: "active"}, false},
		{"retrying", proto.RelayAccessStatus{Configured: true, State: "retrying"}, true},
		{"error", proto.RelayAccessStatus{Configured: true, State: "error"}, true},
		{"mixed case", proto.RelayAccessStatus{Configured: true, State: " Retrying "}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := relayAccessNeedsRegistration(tc.status); got != tc.want {
				t.Fatalf("relayAccessNeedsRegistration(%+v) = %v, want %v", tc.status, got, tc.want)
			}
		})
	}
}
