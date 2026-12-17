package main

import "testing"

// TestValidateServe keeps --relay-only from silently starting a full
// environment, and keeps relay modes from running without authentication.
func TestValidateServe(t *testing.T) {
	cases := []struct {
		name                              string
		relayHub, relayOnly, connectRelay bool
		noAuth                            bool
		want                              string
	}{
		{"plain environment", false, false, false, false, ""},
		{"relay hub", true, false, false, false, ""},
		{"relay only", true, true, false, false, ""},
		{"relay only without relay", false, true, false, false, "--relay-only needs --relay"},
		{"relay only connecting out", true, true, true, false, "--relay-only cannot connect to another relay"},
		{"relay without auth", true, false, false, true, "relay requires authentication"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateServe(tc.relayHub, tc.relayOnly, tc.connectRelay, tc.noAuth)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("validateServe = %v, want nil", err)
				}
				return
			}
			if err == nil || err.Error() != tc.want {
				t.Fatalf("validateServe = %v, want %q", err, tc.want)
			}
		})
	}
}
