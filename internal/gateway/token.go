// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gateway

import (
	"context"
	"encoding/json"
	"errors"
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
//
// At most one token request runs at a time. It is not bound to the caller
// that started it, so one caller giving up does not fail the others; every
// caller waits for it only as long as its own context allows.
type tokenSource struct {
	client *Client

	mu        sync.Mutex
	token     string
	expiresAt time.Time
	// After the gateway rejected the credentials, further requests fail fast
	// for a while instead of asking the gateway again for every page view.
	denyUntil time.Time
	denied    Error
	inflight  *tokenCall
}

// tokenCall is a token request in progress; done is closed when it ends.
type tokenCall struct {
	done  chan struct{}
	token string
	err   error
}

// get returns a valid token, requesting one when none is cached.
func (ts *tokenSource) get(ctx context.Context) (string, error) {
	return ts.obtain(ctx, "")
}

// renew replaces a token the gateway rejected. When another request already
// renewed it, that token is returned, so a burst of 401s costs one request.
func (ts *tokenSource) renew(ctx context.Context, rejected string) (string, error) {
	return ts.obtain(ctx, rejected)
}

func (ts *tokenSource) obtain(ctx context.Context, rejected string) (string, error) {
	ts.mu.Lock()
	now := ts.client.now()
	if now.Before(ts.denyUntil) {
		denied := ts.denied
		denied.Attempts = 0 // this call sent no request
		ts.mu.Unlock()
		return "", &denied
	}
	if rejected != "" && ts.token == rejected {
		ts.token = ""
	}
	if ts.token != "" && now.Before(ts.expiresAt) {
		token := ts.token
		ts.mu.Unlock()
		return token, nil
	}
	call := ts.inflight
	if call == nil {
		call = &tokenCall{done: make(chan struct{})}
		ts.inflight = call
		// Detached from the caller's cancellation; every attempt still has
		// its own timeout, so the request ends on its own.
		go ts.run(context.WithoutCancel(ctx), call)
	}
	ts.mu.Unlock()

	select {
	case <-call.done:
		return call.token, call.err
	case <-ctx.Done():
		return "", &Error{Kind: contextKind(ctx), cause: ctx.Err()}
	}
}

func (ts *tokenSource) run(ctx context.Context, call *tokenCall) {
	token, expiresAt, err := ts.request(ctx)

	ts.mu.Lock()
	defer ts.mu.Unlock()
	if err == nil {
		ts.token, ts.expiresAt = token, expiresAt
	} else {
		var gwErr *Error
		if errors.As(err, &gwErr) && (gwErr.Kind == KindUnauthorized || gwErr.Kind == KindForbidden) {
			ts.denied = *gwErr
			ts.denyUntil = ts.client.now().Add(ts.client.authCooldown)
		}
	}
	call.token, call.err = token, err
	ts.inflight = nil
	close(call.done)
}

// deny remembers that the gateway rejected even a freshly issued token.
func (ts *tokenSource) deny(err *Error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.token = ""
	ts.denied = *err
	ts.denyUntil = ts.client.now().Add(ts.client.authCooldown)
}

// request asks the gateway for a token. The expiry is counted from the start
// of the request, so time spent on the request and its retries never makes
// the token look valid longer than it is.
func (ts *tokenSource) request(ctx context.Context) (string, time.Time, error) {
	c := ts.client
	start := c.now()
	// The token request is fast; a raised timeout of the read that started it
	// must not let it hold up every caller waiting for the token.
	ctx = withoutAttemptTimeout(ctx)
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
		return "", time.Time{}, err
	}
	if gwErr := statusError(resp, true); gwErr != nil {
		// The OAuth error code (RFC 6749 5.2) is a fixed keyword, safe to log;
		// error_description is not logged.
		oauthError := oauthErrorCode(resp)
		if oauthError == "invalid_scope" {
			// The client is known but may not use the read scope.
			gwErr.Kind = KindForbidden
		}
		c.logFailure("token", tokenPath, gwErr, c.now().Sub(start), "oauth_error", oauthError)
		return "", time.Time{}, gwErr
	}

	if mediaType, _, _ := mime.ParseMediaType(resp.header.Get("Content-Type")); !isJSON(mediaType) {
		gwErr := &Error{Kind: KindInvalid, Status: resp.status, Attempts: resp.attempts,
			cause: errors.New("token answer with content type " + mediaType)}
		c.logFailure("token", tokenPath, gwErr, c.now().Sub(start))
		return "", time.Time{}, gwErr
	}
	var answer struct {
		AccessToken string  `json:"access_token"`
		TokenType   string  `json:"token_type"`
		ExpiresIn   float64 `json:"expires_in"`
	}
	if err := json.Unmarshal(resp.body, &answer); err != nil || !validToken(answer.AccessToken) ||
		!strings.EqualFold(answer.TokenType, "Bearer") {
		gwErr := &Error{Kind: KindInvalid, Status: resp.status, Attempts: resp.attempts, cause: err}
		c.logFailure("token", tokenPath, gwErr, c.now().Sub(start))
		return "", time.Time{}, gwErr
	}

	ttl := defaultTokenTTL
	if answer.ExpiresIn > 0 {
		ttl = time.Duration(answer.ExpiresIn * float64(time.Second))
	}
	c.logger.Info("gateway token issued", "expires_in", ttl.Round(time.Second))
	return answer.AccessToken, start.Add(ttl - min(maxTokenSkew, ttl/4)), nil
}

// oauthErrorCode returns the "error" member of an OAuth error answer if it is
// a plain keyword, "" otherwise.
func oauthErrorCode(resp *response) string {
	var answer struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(resp.body, &answer) != nil || len(answer.Error) > 64 {
		return ""
	}
	for _, r := range answer.Error {
		if (r < 'a' || r > 'z') && r != '_' {
			return ""
		}
	}
	return answer.Error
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
