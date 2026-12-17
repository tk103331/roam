package app

import "testing"

// TestAutoConnect keeps a fresh web client from dialing its own address
// without a token, where the only possible result is an authorization
// error, while a native client that was pointed at an address still
// connects on start.
func TestAutoConnect(t *testing.T) {
	cases := []struct {
		name          string
		url, token    string
		origin        string
		wantConnected bool
	}{
		{"no address", "", "", "", false},
		{"web without token", "http://192.0.2.10", "", "http://192.0.2.10", false},
		{"web with token", "http://192.0.2.10", "secret", "http://192.0.2.10", true},
		{"native with token", "http://192.0.2.10", "secret", "", true},
		{"native without token", "http://192.0.2.10", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := autoConnect(tc.url, tc.token, tc.origin); got != tc.wantConnected {
				t.Fatalf("autoConnect(%q, %q, %q) = %v, want %v", tc.url, tc.token, tc.origin, got, tc.wantConnected)
			}
		})
	}
}
