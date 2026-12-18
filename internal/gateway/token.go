// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gateway

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	tokenPath  = "/oauth/access"
	tokenScope = "read"

	// A token is renewed shortly before it expires so no request is sent with
	// a token that runs out on the way.
	maxTokenSkew = 30 * time.Second
	// The gateway's own default lifetime is 24 minutes; assume less if the
	// answer names none.
	defaultTokenTTL = 5 * time.Minute
)

// tokenSource requests the viewer's own gateway token with client_credentials
// and the read scope (spec 5.1, item 4). It is independent of the user's
// sign-in, caches the token for all sessions and never hands it to the
// browser.
type tokenSource struct {
	client *Client

	mu        sync.Mutex
	token     string
	expiresAt time.Time
	// After the gateway rejected the credentials, further requests fail fast
	// for a while instead of asking the gateway again for every page view.
	denyUntil time.Time
	denied    Error
}

// get returns a valid token, requesting one when none is cached.
func (ts *tokenSource) get(ctx context.Context) (string, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.getLocked(ctx)
}

func (ts *tokenSource) getLocked(ctx context.Context) (string, error) {
	now := ts.client.now()
	if now.Before(ts.denyUntil) {
		denied := ts.denied
		return "", &denied
	}
	if ts.token != "" && now.Before(ts.expiresAt) {
		return ts.token, nil
	}
	return ts.requestLocked(ctx)
}

// renew replaces a token the gateway rejected. When another request already
// renewed it, that token is returned, so a burst of 401s costs one request.
func (ts *tokenSource) renew(ctx context.Context, rejected string) (string, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.token != "" && ts.token != rejected {
		return ts.getLocked(ctx)
	}
	ts.token = ""
	return ts.getLocked(ctx)
}

// deny remembers that the gateway rejected even a freshly issued token.
func (ts *tokenSource) deny(err *Error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.token = ""
	ts.denied = *err
	ts.denyUntil = ts.client.now().Add(ts.client.authCooldown)
}

func (ts *tokenSource) requestLocked(ctx context.Context) (string, error) {
	c := ts.client
	start := c.now()
	resp, err := c.send(ctx, func(ctx context.Context) (*http.Request, error) {
		body := strings.NewReader("grant_type=client_credentials&scope=" + tokenScope)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+tokenPath, body)
		if err != nil {
			return nil, err
		}
		req.SetBasicAuth(c.clientID, c.clientSecret)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		return req, nil
	})
	if err != nil {
		c.logFailure("token", tokenPath, err, c.now().Sub(start))
		return "", err
	}
	if gwErr := statusError(resp, true); gwErr != nil {
		if gwErr.Kind == KindUnauthorized || gwErr.Kind == KindForbidden {
			ts.denied = *gwErr
			ts.denyUntil = c.now().Add(c.authCooldown)
		}
		c.logFailure("token", tokenPath, gwErr, c.now().Sub(start))
		return "", gwErr
	}

	var answer struct {
		AccessToken string  `json:"access_token"`
		TokenType   string  `json:"token_type"`
		ExpiresIn   float64 `json:"expires_in"`
	}
	if mediaType, _, _ := mime.ParseMediaType(resp.header.Get("Content-Type")); !isJSON(mediaType) {
		return "", &Error{Kind: KindInvalid, Status: resp.status, Attempts: resp.attempts}
	}
	if err := json.Unmarshal(resp.body, &answer); err != nil || !validToken(answer.AccessToken) ||
		!strings.EqualFold(answer.TokenType, "Bearer") {
		gwErr := &Error{Kind: KindInvalid, Status: resp.status, Attempts: resp.attempts, cause: err}
		c.logFailure("token", tokenPath, gwErr, c.now().Sub(start))
		return "", gwErr
	}

	ttl := defaultTokenTTL
	if answer.ExpiresIn > 0 {
		ttl = time.Duration(answer.ExpiresIn * float64(time.Second))
	}
	ts.token = answer.AccessToken
	ts.expiresAt = c.now().Add(ttl - min(maxTokenSkew, ttl/4))
	c.logger.Info("gateway token issued", "expires_in", ttl.Round(time.Second))
	return ts.token, nil
}

// validToken accepts what can safely go into an Authorization header.
func validToken(token string) bool {
	if token == "" || len(token) > 4096 {
		return false
	}
	for _, r := range token {
		if r <= ' ' || r >= 0x7f {
			return false
		}
	}
	return true
}

func isJSON(mediaType string) bool {
	return mediaType == "application/json" || mediaType == "application/vnd.api+json" || strings.HasSuffix(mediaType, "+json")
}
