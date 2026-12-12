package relay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
)

const (
	HeaderRelayEnvironment = "X-Roam-Relay-Environment"
	HeaderRelayTimestamp   = "X-Roam-Relay-Timestamp"
	HeaderRelaySignature   = "X-Roam-Relay-Signature"
)

// RelayRequestHeaders reads the current header set or the complete legacy set.
func RelayRequestHeaders(h http.Header) (environment, timestamp, signature string) {
	if h.Get(HeaderRelayEnvironment) != "" || h.Get(HeaderRelayTimestamp) != "" || h.Get(HeaderRelaySignature) != "" {
		return strings.TrimSpace(h.Get(HeaderRelayEnvironment)), strings.TrimSpace(h.Get(HeaderRelayTimestamp)), strings.TrimSpace(h.Get(HeaderRelaySignature))
	}
	return strings.TrimSpace(h.Get("X-T3Go-Relay-Environment")), strings.TrimSpace(h.Get("X-T3Go-Relay-Timestamp")), strings.TrimSpace(h.Get("X-T3Go-Relay-Signature"))
}

// SignRelayRequest authenticates a hub-originated request to its environment.
func SignRelayRequest(key, method, environmentID string, timestamp int64, requestURI string) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte(method + "\n" + environmentID + "\n" +
		strconv.FormatInt(timestamp, 10) + "\n" + requestURI))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// VerifyRelayRequest checks a hub-originated request without exposing the
// environment token to the Relay or account client.
func VerifyRelayRequest(key, method, environmentID string, timestamp int64, requestURI, signature string) bool {
	expected := SignRelayRequest(key, method, environmentID, timestamp, requestURI)
	return hmac.Equal([]byte(expected), []byte(signature))
}
