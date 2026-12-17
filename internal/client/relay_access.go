package client

import (
	"context"
	"net/http"

	"github.com/tk103331/roam/internal/proto"
)

// RelayAccess returns this environment's registered relay route without
// exposing its tunnel credential.
func (c *Client) RelayAccess(ctx context.Context) (proto.RelayAccessStatus, error) {
	var out proto.RelayAccessStatus
	err := c.do(ctx, http.MethodGet, "/api/v1/access/relay", nil, &out)
	return out, err
}

// ConfigureRelay registers this environment with a trusted relay hub. The
// administrator token is sent only to the local environment handler.
func (c *Client) ConfigureRelay(ctx context.Context, in proto.RelayAccessConfig) (proto.RelayAccessStatus, error) {
	var out proto.RelayAccessStatus
	err := c.do(ctx, http.MethodPost, "/api/v1/access/relay", in, &out)
	return out, err
}
