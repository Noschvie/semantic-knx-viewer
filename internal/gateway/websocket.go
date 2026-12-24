// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gateway

import (
	"context"
	"net/http"
	"strings"
)

// WebSocketPath is the gateway's endpoint for live updates (spec 4.6). It lies
// outside APIPath.
const WebSocketPath = "/messaging/ws"

// WebSocketURL is the ws(s) URL of the live endpoint: the gateway URL with its
// scheme and path prefix, so a proxy that maps a prefix to the gateway serves
// the WebSocket as well.
func (c *Client) WebSocketURL() string {
	scheme, rest, _ := strings.Cut(c.baseURL, "://")
	if scheme == "https" {
		return "wss://" + rest + WebSocketPath
	}
	return "ws://" + rest + WebSocketPath
}

// Token returns the viewer's gateway token (scope read), the one the REST
// calls use. The WebSocket connection sends it in the upgrade request, which
// is the only place the gateway checks it.
func (c *Client) Token(ctx context.Context) (string, error) { return c.tokens.get(ctx) }

// RenewToken replaces a token the gateway rejected, like a REST call does
// after a 401.
func (c *Client) RenewToken(ctx context.Context, rejected string) (string, error) {
	return c.tokens.renew(ctx, rejected)
}

// HTTPClient is the client of the REST calls (certificate settings, no
// redirects), for the upgrade request of the WebSocket.
func (c *Client) HTTPClient() *http.Client { return c.http }
