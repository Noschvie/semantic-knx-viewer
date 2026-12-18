// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package gateway is the viewer's read-only client of the semantic-knx-gateway
// REST API (spec 4, 5.1 item 4).
//
// It requests its own token with client_credentials and the read scope,
// renews it once on 401, retries 429 and 5xx a bounded number of times with
// backoff, decodes JSON:API collections and resources as well as the plain
// JSON of the vendor extensions, and maps every failure to a Kind that pages
// turn into the states of spec 3.7. Only GET requests exist, so every request
// is safe to repeat. Gateway answers, tokens and secrets are never logged
// and never part of an error text.
package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// APIPath is the REST API base below the gateway URL. The standard names
// /api/v1, the gateway serves /api/v2 (spec 4.1).
const APIPath = "/api/v2"

const (
	defaultTimeout      = 10 * time.Second
	defaultMaxAttempts  = 3
	defaultMaxRetryWait = 5 * time.Second
	baseBackoff         = 250 * time.Millisecond
	defaultAuthCooldown = 10 * time.Second

	// A page of 1000 datapoints or history events is well below this; it only
	// stops a misbehaving peer from filling the memory.
	maxBodyBytes = 32 << 20
)

// Config configures a Client.
type Config struct {
	// BaseURL is the gateway origin (GATEWAY_URL), optionally with a path
	// prefix, without trailing slash.
	BaseURL string
	// ClientID and ClientSecret are the gateway OAuth client (read scope).
	ClientID     string
	ClientSecret string
	// Timeout limits one attempt, default 10s.
	Timeout time.Duration
	// MaxAttempts is the number of requests per call including retries for
	// 429, 5xx and connection errors, default 3. 1 disables retries.
	MaxAttempts int
	// MaxRetryWait caps the wait between attempts and the Retry-After the
	// client is willing to honour, default 5s. A longer Retry-After ends the
	// call at once with the kind of its status (KindRateLimited for 429,
	// KindServer for 503), so a page can offer a manual retry.
	MaxRetryWait time.Duration
	// AuthCooldown is how long requests fail fast after the gateway rejected
	// the credentials or a fresh token, default 10s.
	AuthCooldown time.Duration
	// Logger receives one line per failed call and per retry; nil discards.
	Logger *slog.Logger
	// HTTPClient overrides the transport, e.g. for a private CA; nil uses a
	// default client with certificate verification. Redirects are never
	// followed: only the configured gateway origin is contacted.
	HTTPClient *http.Client
}

// Client reads from one gateway. It is safe for concurrent use and shares one
// token between all callers.
type Client struct {
	baseURL      string
	clientID     string
	clientSecret string
	timeout      time.Duration
	maxAttempts  int
	maxRetryWait time.Duration
	authCooldown time.Duration
	logger       *slog.Logger
	http         *http.Client
	tokens       *tokenSource

	// Replaced in tests.
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// New checks the configuration and returns a Client. It does not contact the
// gateway.
func New(cfg Config) (*Client, error) {
	parsed, err := url.Parse(cfg.BaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("gateway: the base URL must be an http(s) URL without credentials, query or fragment")
	}
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errors.New("gateway: the client ID and the client secret are required")
	}

	c := &Client{
		baseURL:      strings.TrimRight(cfg.BaseURL, "/"),
		clientID:     cfg.ClientID,
		clientSecret: cfg.ClientSecret,
		timeout:      cfg.Timeout,
		maxAttempts:  cfg.MaxAttempts,
		maxRetryWait: cfg.MaxRetryWait,
		authCooldown: cfg.AuthCooldown,
		logger:       cfg.Logger,
		now:          time.Now,
		sleep:        sleepContext,
	}
	if c.timeout <= 0 {
		c.timeout = defaultTimeout
	}
	if c.maxAttempts <= 0 {
		c.maxAttempts = defaultMaxAttempts
	}
	if c.maxRetryWait <= 0 {
		c.maxRetryWait = defaultMaxRetryWait
	}
	if c.authCooldown <= 0 {
		c.authCooldown = defaultAuthCooldown
	}
	if c.logger == nil {
		c.logger = slog.New(slog.DiscardHandler)
	}

	hc := &http.Client{}
	if cfg.HTTPClient != nil {
		copied := *cfg.HTTPClient
		hc = &copied
	}
	hc.Timeout = 0 // each attempt carries its own context deadline
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.http = hc
	c.tokens = &tokenSource{client: c}
	return c, nil
}

// Path joins path segments below APIPath into an escaped request path, e.g.
// Path("datapoints", id) for "/datapoints/<id>". Dot segments are encoded so
// an id from a URL cannot climb out of its collection.
func Path(segments ...string) string {
	var b strings.Builder
	for _, segment := range segments {
		if segment == "." || segment == ".." {
			segment = strings.ReplaceAll(segment, ".", "%2E")
		} else {
			segment = url.PathEscape(segment)
		}
		b.WriteByte('/')
		b.WriteString(segment)
	}
	return b.String()
}

// response is a finished HTTP answer with its body read.
type response struct {
	status     int
	header     http.Header
	body       []byte
	attempts   int
	retryAfter time.Duration
}

// get sends one authorized GET below APIPath. path comes from Path and starts
// with a slash.
func (c *Client) get(ctx context.Context, path string, query url.Values) (*response, error) {
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#\\") {
		return nil, &Error{Kind: KindInvalid, cause: fmt.Errorf("bad request path %q", path)}
	}
	target := c.baseURL + APIPath + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	start := c.now()
	token, err := c.tokens.get(ctx)
	if err != nil {
		c.logFailure("GET", path, err, c.now().Sub(start))
		return nil, err
	}
	resp, err := c.send(ctx, c.apiRequest(target, token))
	if err != nil {
		c.logFailure("GET", path, err, c.now().Sub(start))
		return nil, err
	}

	attempts := resp.attempts
	if resp.status == http.StatusUnauthorized {
		// The token may have expired early or the gateway restarted and lost
		// its tokens: renew once and repeat the read.
		c.logger.Info("gateway rejected the token, renewing it once", "path", path)
		fresh, err := c.tokens.renew(ctx, token)
		if err != nil {
			var shared *Error
			if errors.As(err, &shared) {
				// A copy: the token request hands the same error to every
				// caller waiting for it.
				own := *shared
				own.Attempts += attempts // count the rejected read as well
				err = &own
			}
			c.logFailure("GET", path, err, c.now().Sub(start))
			return nil, err
		}
		if resp, err = c.send(ctx, c.apiRequest(target, fresh)); err != nil {
			var gwErr *Error
			if errors.As(err, &gwErr) {
				gwErr.Attempts += attempts // count the first read as well
			}
			c.logFailure("GET", path, err, c.now().Sub(start))
			return nil, err
		}
		resp.attempts += attempts
		if resp.status == http.StatusUnauthorized {
			gwErr := statusError(resp, false)
			c.tokens.deny(gwErr)
			c.logFailure("GET", path, gwErr, c.now().Sub(start))
			return nil, gwErr
		}
	}

	if gwErr := statusError(resp, false); gwErr != nil {
		c.logFailure("GET", path, gwErr, c.now().Sub(start))
		return nil, gwErr
	}
	c.logger.Debug("gateway request", "method", "GET", "path", path, "status", resp.status,
		"attempts", resp.attempts, "duration", c.now().Sub(start).Round(time.Millisecond))
	return resp, nil
}

func (c *Client) apiRequest(target, token string) func(context.Context) (*http.Request, error) {
	return func(ctx context.Context) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.api+json")
		req.Header.Set("Authorization", "Bearer "+token)
		return req, nil
	}
}

// send runs one logical request: attempts with a timeout each, and a bounded,
// backed-off retry for 429, 502-504, 500 and connection errors. It returns
// the last answer whatever its status; statusError maps it.
func (c *Client) send(ctx context.Context, build func(context.Context) (*http.Request, error)) (*response, error) {
	for attempt := 1; ; attempt++ {
		resp, err := c.attempt(ctx, build)
		if err != nil {
			err.Attempts = attempt
			if err.Kind != KindNetwork || attempt >= c.maxAttempts {
				return nil, err
			}
			wait := c.backoff(attempt, 0)
			c.logger.Warn("gateway not reachable, retrying", "attempt", attempt, "wait", wait.Round(time.Millisecond))
			if sleepErr := c.sleep(ctx, wait); sleepErr != nil {
				return nil, &Error{Kind: contextKind(ctx), Attempts: attempt, cause: sleepErr}
			}
			continue
		}

		resp.attempts = attempt
		if !retryableStatus(resp.status) || attempt >= c.maxAttempts || resp.retryAfter > c.maxRetryWait {
			return resp, nil
		}
		wait := c.backoff(attempt, resp.retryAfter)
		c.logger.Warn("gateway answered with an error, retrying", "status", resp.status, "attempt", attempt,
			"wait", wait.Round(time.Millisecond))
		if sleepErr := c.sleep(ctx, wait); sleepErr != nil {
			return nil, &Error{Kind: contextKind(ctx), Status: resp.status, Attempts: attempt, cause: sleepErr}
		}
	}
}

// attemptTimeoutKey carries a longer attempt timeout for one request.
type attemptTimeoutKey struct{}

// WithAttemptTimeout lets the requests made with ctx take up to d per
// attempt, for a request known to be slow (the 31-day statistics). It never
// shortens the configured timeout and does not apply to the token request;
// the deadline of ctx still applies.
func WithAttemptTimeout(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, attemptTimeoutKey{}, d)
}

// withoutAttemptTimeout drops a raised attempt timeout from ctx, for requests
// that are not the slow one, such as the token request a slow read starts.
func withoutAttemptTimeout(ctx context.Context) context.Context {
	return context.WithValue(ctx, attemptTimeoutKey{}, time.Duration(0))
}

// attemptTimeout is the configured timeout, or the longer one of ctx.
func (c *Client) attemptTimeout(ctx context.Context) time.Duration {
	if d, ok := ctx.Value(attemptTimeoutKey{}).(time.Duration); ok && d > c.timeout {
		return d
	}
	return c.timeout
}

// attempt sends one request and reads its body within the attempt timeout.
func (c *Client) attempt(ctx context.Context, build func(context.Context) (*http.Request, error)) (*response, *Error) {
	attemptCtx, cancel := context.WithTimeout(ctx, c.attemptTimeout(ctx))
	defer cancel()

	req, err := build(attemptCtx)
	if err != nil {
		return nil, &Error{Kind: KindInvalid, cause: err}
	}
	httpResp, err := c.http.Do(req)
	if err != nil {
		return nil, c.transportError(ctx, err)
	}
	defer httpResp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(httpResp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, c.transportError(ctx, err)
	}
	if len(body) > maxBodyBytes {
		return nil, &Error{Kind: KindInvalid, Status: httpResp.StatusCode, cause: errors.New("response too large")}
	}
	return &response{
		status:     httpResp.StatusCode,
		header:     httpResp.Header,
		body:       body,
		retryAfter: parseRetryAfter(httpResp.Header.Get("Retry-After"), c.now()),
	}, nil
}

// transportError classifies a failure below HTTP. ctx is the caller's
// context, so a caller that gave up is told apart from a slow gateway.
func (c *Client) transportError(ctx context.Context, err error) *Error {
	if ctx.Err() != nil {
		return &Error{Kind: contextKind(ctx), cause: err}
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return &Error{Kind: KindTimeout, cause: err}
	}
	return &Error{Kind: KindNetwork, cause: err}
}

func contextKind(ctx context.Context) Kind {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return KindTimeout
	}
	return KindCanceled
}

func retryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// backoff is the wait before attempt+1: exponential with jitter, at least the
// Retry-After the gateway asked for, never above MaxRetryWait.
func (c *Client) backoff(attempt int, retryAfter time.Duration) time.Duration {
	wait := baseBackoff << min(attempt-1, 10)
	wait = wait/2 + time.Duration(rand.Int64N(int64(wait/2)+1))
	return min(max(wait, retryAfter), c.maxRetryWait)
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds <= 0 {
			return 0
		}
		if seconds > int64(24*time.Hour/time.Second) {
			return 24 * time.Hour
		}
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(at.Sub(now), 0)
	}
	return 0
}

// statusError maps a finished answer to an Error; nil for 2xx. For the token
// endpoint, a rejected request means the configured client is not accepted,
// not that something is missing.
func statusError(resp *response, tokenRequest bool) *Error {
	status := resp.status
	if status >= 200 && status < 300 {
		return nil
	}
	gwErr := &Error{Status: status, Attempts: resp.attempts, RetryAfter: resp.retryAfter}
	switch {
	case status == http.StatusTooManyRequests:
		gwErr.Kind = KindRateLimited
	case status >= 500:
		gwErr.Kind = KindServer
	case status == http.StatusUnauthorized:
		gwErr.Kind = KindUnauthorized
	case status == http.StatusForbidden:
		gwErr.Kind = KindForbidden
	case tokenRequest && status == http.StatusBadRequest:
		gwErr.Kind = KindUnauthorized
	case !tokenRequest && status == http.StatusNotFound:
		gwErr.Kind = KindNotFound
	default:
		gwErr.Kind = KindInvalid
	}
	return gwErr
}

func (c *Client) logFailure(op, path string, err error, took time.Duration, extra ...any) {
	level := slog.LevelWarn
	kind := KindOf(err)
	if kind == KindNotFound || kind == KindCanceled {
		level = slog.LevelDebug
	}
	attrs := []any{"op", op, "path", path, "kind", kind.String(), "duration", took.Round(time.Millisecond)}
	var gwErr *Error
	if errors.As(err, &gwErr) {
		attrs = append(attrs, "status", gwErr.Status, "attempts", gwErr.Attempts)
	}
	attrs = append(attrs, extra...)
	c.logger.Log(context.Background(), level, "gateway request failed", attrs...)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
