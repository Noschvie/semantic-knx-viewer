// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gateway

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

const (
	health    = "GET /api/v2/health"
	datapoint = "GET /api/v2/datapoints"
	tokenPOST = "POST /oauth/access"
)

// harness is a client against a fake gateway with a controllable clock and
// no real waiting between attempts.
type harness struct {
	gw     *gatewaytest.Server
	client *Client
	logs   *bytes.Buffer

	mu     sync.Mutex
	now    time.Time
	sleeps []time.Duration
}

func newHarness(t *testing.T, configure ...func(*Config)) *harness {
	t.Helper()
	return newHarnessFor(t, gatewaytest.New(t), configure...)
}

func newHarnessFor(t *testing.T, gw *gatewaytest.Server, configure ...func(*Config)) *harness {
	t.Helper()
	h := &harness{gw: gw, logs: &bytes.Buffer{}, now: time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)}
	cfg := Config{
		BaseURL:      gw.URL,
		ClientID:     gatewaytest.ClientID,
		ClientSecret: gatewaytest.ClientSecret,
		Timeout:      2 * time.Second,
		Logger:       slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	for _, fn := range configure {
		fn(&cfg)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.now
	}
	c.sleep = func(ctx context.Context, d time.Duration) error {
		h.mu.Lock()
		h.sleeps = append(h.sleeps, d)
		h.mu.Unlock()
		return ctx.Err()
	}
	h.client = c
	return h
}

func (h *harness) advance(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now = h.now.Add(d)
}

func (h *harness) waits() []time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]time.Duration(nil), h.sleeps...)
}

// readHealth is the call most tests make: a plain JSON vendor extension.
func (h *harness) readHealth(t *testing.T) error {
	t.Helper()
	var out struct{ Status string }
	return h.client.GetJSON(context.Background(), "/health", nil, &out)
}

func wantKind(t *testing.T, err error, kind Kind) *Error {
	t.Helper()
	var gwErr *Error
	if !errors.As(err, &gwErr) || gwErr.Kind != kind {
		t.Fatalf("error = %v, want kind %s", err, kind)
	}
	return gwErr
}

func TestNewValidates(t *testing.T) {
	good := Config{BaseURL: "https://gateway.example.com", ClientID: "id", ClientSecret: "secret"}
	if _, err := New(good); err != nil {
		t.Fatalf("New(good) = %v", err)
	}
	for name, mutate := range map[string]func(*Config){
		"no scheme":        func(c *Config) { c.BaseURL = "gateway:3000" },
		"other scheme":     func(c *Config) { c.BaseURL = "ftp://gateway" },
		"credentials":      func(c *Config) { c.BaseURL = "https://u:p@gateway" },
		"query":            func(c *Config) { c.BaseURL = "https://gateway?x=1" },
		"no client id":     func(c *Config) { c.ClientID = "" },
		"no client secret": func(c *Config) { c.ClientSecret = "" },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := good
			mutate(&cfg)
			if _, err := New(cfg); err == nil {
				t.Fatal("New() accepted the configuration")
			}
		})
	}
}

func TestTokenRequestAndCaching(t *testing.T) {
	h := newHarness(t)
	for range 5 {
		if err := h.readHealth(t); err != nil {
			t.Fatal(err)
		}
	}

	if got := h.gw.TokensIssued(); got != 1 {
		t.Errorf("tokens issued = %d, want 1 for five calls", got)
	}
	requests := h.gw.Requests()
	token := requests[0]
	if token.Route() != tokenPOST || !token.Authorized {
		t.Fatalf("first request = %+v, want an authorized token request", token)
	}
	if token.Form.Get("grant_type") != "client_credentials" || token.Form.Get("scope") != "read" {
		t.Errorf("token form = %v, want client_credentials with scope read", token.Form)
	}
	for _, r := range requests[1:] {
		if r.Route() != health || !r.Authorized || r.Accept != "application/vnd.api+json" {
			t.Errorf("API request = %+v, want an authorized read with the JSON:API Accept header", r)
		}
	}
}

func TestTokenSharedByConcurrentCalls(t *testing.T) {
	h := newHarness(t)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := h.readHealth(t); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := h.gw.TokensIssued(); got != 1 {
		t.Errorf("tokens issued = %d, want 1 for 20 concurrent calls", got)
	}
}

func TestTokenRenewedBeforeItExpires(t *testing.T) {
	h := newHarnessFor(t, gatewaytest.New(t, gatewaytest.WithTokenTTL(60)))
	if err := h.readHealth(t); err != nil {
		t.Fatal(err)
	}
	h.advance(40 * time.Second)
	if err := h.readHealth(t); err != nil {
		t.Fatal(err)
	}
	if got := h.gw.TokensIssued(); got != 1 {
		t.Fatalf("tokens issued = %d after 40s of 60s, want 1", got)
	}
	h.advance(10 * time.Second) // inside the renewal margin
	if err := h.readHealth(t); err != nil {
		t.Fatal(err)
	}
	if got := h.gw.TokensIssued(); got != 2 {
		t.Errorf("tokens issued = %d after 50s of 60s, want 2", got)
	}
}

func TestRejectedTokenIsRenewedOnceAndTheReadRepeated(t *testing.T) {
	h := newHarness(t)
	if err := h.readHealth(t); err != nil {
		t.Fatal(err)
	}
	h.gw.RevokeTokens() // the gateway restarted and forgot its tokens

	if err := h.readHealth(t); err != nil {
		t.Fatalf("read after revocation = %v, want success after one renewal", err)
	}
	if got := h.gw.TokensIssued(); got != 2 {
		t.Errorf("tokens issued = %d, want 2", got)
	}
	if got := h.gw.Count(health); got != 3 {
		t.Errorf("health requests = %d, want 3 (ok, 401, repeated)", got)
	}
}

func TestBurstOf401sRenewsTheTokenOnce(t *testing.T) {
	h := newHarness(t)
	if err := h.readHealth(t); err != nil {
		t.Fatal(err)
	}
	h.gw.RevokeTokens()
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := h.readHealth(t); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := h.gw.TokensIssued(); got != 2 {
		t.Errorf("tokens issued = %d, want 2 (one renewal for ten rejected reads)", got)
	}
}

func TestStillUnauthorizedAfterRenewalFailsFast(t *testing.T) {
	h := newHarness(t)
	h.gw.Always(health, gatewaytest.Respond(http.StatusUnauthorized))

	err := h.readHealth(t)
	gwErr := wantKind(t, err, KindUnauthorized)
	if gwErr.Status != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", gwErr.Status)
	}
	if got, want := h.gw.Count(health), 2; got != want {
		t.Fatalf("health requests = %d, want %d (original and one repeat)", got, want)
	}
	if got := h.gw.TokensIssued(); got != 2 {
		t.Fatalf("tokens issued = %d, want 2 (initial and one renewal)", got)
	}

	// Within the cooldown the gateway is not asked again.
	wantKind(t, h.readHealth(t), KindUnauthorized)
	if h.gw.Count(health) != 2 || h.gw.TokensIssued() != 2 {
		t.Errorf("requests during the cooldown: health %d, tokens %d, want 2 and 2", h.gw.Count(health), h.gw.TokensIssued())
	}

	h.gw.Reset()
	h.advance(defaultAuthCooldown + time.Second)
	if err := h.readHealth(t); err != nil {
		t.Errorf("read after the cooldown = %v, want success", err)
	}
}

func TestWrongClientCredentials(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.ClientSecret = "wrong" })

	gwErr := wantKind(t, h.readHealth(t), KindUnauthorized)
	if gwErr.Status != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 from the token endpoint", gwErr.Status)
	}
	wantKind(t, h.readHealth(t), KindUnauthorized)
	if got := h.gw.Count(tokenPOST); got != 1 {
		t.Errorf("token requests = %d, want 1 (the second call fails fast)", got)
	}
	if got := h.gw.Count(health); got != 0 {
		t.Errorf("API requests = %d, want none without a token", got)
	}
}

func TestCooldownErrorReportsNoAttempts(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.ClientSecret = "wrong" })
	if gwErr := wantKind(t, h.readHealth(t), KindUnauthorized); gwErr.Attempts != 1 {
		t.Errorf("attempts = %d, want 1 for the token request", gwErr.Attempts)
	}
	if gwErr := wantKind(t, h.readHealth(t), KindUnauthorized); gwErr.Attempts != 0 {
		t.Errorf("attempts during the cooldown = %d, want 0", gwErr.Attempts)
	}
}

func TestScopeNotAllowedIsForbiddenAndLogged(t *testing.T) {
	h := newHarness(t)
	h.gw.Script(tokenPOST, gatewaytest.Raw(http.StatusBadRequest, "application/json",
		`{"error":"invalid_scope","error_description":"Requested scope is not allowed: read"}`))

	wantKind(t, h.readHealth(t), KindForbidden)
	logs := h.logs.String()
	if !strings.Contains(logs, "oauth_error=invalid_scope") {
		t.Errorf("logs do not name the OAuth error:\n%s", logs)
	}
	if strings.Contains(logs, "Requested scope") {
		t.Errorf("logs contain the error_description:\n%s", logs)
	}
}

func TestTokenFailureIsLoggedForTheRead(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.ClientSecret = "wrong" })
	wantKind(t, h.readHealth(t), KindUnauthorized)
	if !strings.Contains(h.logs.String(), "path=/health") {
		t.Errorf("the failed read is not logged:\n%s", h.logs.String())
	}
}

func TestFailedRenewedReadCountsAllAttempts(t *testing.T) {
	h := newHarness(t)
	if err := h.readHealth(t); err != nil {
		t.Fatal(err)
	}
	h.gw.Script(health, gatewaytest.Respond(http.StatusUnauthorized),
		gatewaytest.Respond(http.StatusInternalServerError),
		gatewaytest.Respond(http.StatusInternalServerError),
		gatewaytest.Respond(http.StatusInternalServerError))

	gwErr := wantKind(t, h.readHealth(t), KindServer)
	if gwErr.Attempts != 4 {
		t.Errorf("attempts = %d, want 4: the rejected read and three after renewal", gwErr.Attempts)
	}
}

func TestFailedRenewalCountsTheRejectedRead(t *testing.T) {
	h := newHarness(t)
	if err := h.readHealth(t); err != nil {
		t.Fatal(err)
	}
	h.gw.Script(health, gatewaytest.Respond(http.StatusUnauthorized))
	h.gw.Script(tokenPOST, gatewaytest.Respond(http.StatusUnauthorized))

	gwErr := wantKind(t, h.readHealth(t), KindUnauthorized)
	if gwErr.Attempts != 2 {
		t.Errorf("attempts = %d, want 2: the rejected read and the token request", gwErr.Attempts)
	}
	gwErr = wantKind(t, h.readHealth(t), KindUnauthorized)
	if gwErr.Attempts != 0 {
		t.Errorf("attempts during the cooldown = %d, want 0", gwErr.Attempts)
	}
}

func TestCanceledCallerDoesNotWaitForTheTokenRequest(t *testing.T) {
	h := newHarness(t)
	h.gw.Script(tokenPOST, gatewaytest.Slow(500*time.Millisecond))

	other := make(chan error, 1)
	go func() {
		var out struct{}
		other <- h.client.GetJSON(context.Background(), "/health", nil, &out)
	}()
	// Wait until the first call has started the token request.
	for deadline := time.Now().Add(2 * time.Second); h.gw.Count(tokenPOST) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the token request never reached the gateway")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	began := time.Now()
	var out struct{}
	wantKind(t, h.client.GetJSON(ctx, "/health", nil, &out), KindTimeout)
	if took := time.Since(began); took > 300*time.Millisecond {
		t.Errorf("canceled caller returned after %s, want right after its deadline", took)
	}

	if err := <-other; err != nil {
		t.Errorf("the caller that started the token request got %v, want success", err)
	}
	if got := h.gw.Count(tokenPOST); got != 1 {
		t.Errorf("token requests = %d, want 1", got)
	}
}

func TestCanceledStarterDoesNotFailTheTokenRequest(t *testing.T) {
	h := newHarness(t)
	h.gw.Script(tokenPOST, gatewaytest.Slow(200*time.Millisecond))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	var out struct{}
	wantKind(t, h.client.GetJSON(ctx, "/health", nil, &out), KindTimeout)

	if err := h.readHealth(t); err != nil {
		t.Fatalf("next read = %v, want success with the token requested before", err)
	}
	if got := h.gw.Count(tokenPOST); got != 1 {
		t.Errorf("token requests = %d, want 1", got)
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		wantKind     Kind
		wantAttempts int
	}{
		{"forbidden", http.StatusForbidden, KindForbidden, 1},
		{"not found", http.StatusNotFound, KindNotFound, 1},
		{"bad request", http.StatusBadRequest, KindInvalid, 1},
		{"unexpected client error", http.StatusTeapot, KindInvalid, 1},
		{"too many requests", http.StatusTooManyRequests, KindRateLimited, 3},
		{"internal error", http.StatusInternalServerError, KindServer, 3},
		{"bad gateway", http.StatusBadGateway, KindServer, 3},
		{"service unavailable", http.StatusServiceUnavailable, KindServer, 3},
		{"gateway timeout", http.StatusGatewayTimeout, KindServer, 3},
		{"not implemented is not retried", http.StatusNotImplemented, KindServer, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.gw.Always(health, gatewaytest.Respond(tt.status))

			err := h.readHealth(t)
			gwErr := wantKind(t, err, tt.wantKind)
			if gwErr.Status != tt.status || gwErr.Attempts != tt.wantAttempts {
				t.Errorf("status %d after %d attempts, want %d after %d", gwErr.Status, gwErr.Attempts, tt.status, tt.wantAttempts)
			}
			if got := h.gw.Count(health); got != tt.wantAttempts {
				t.Errorf("health requests = %d, want %d", got, tt.wantAttempts)
			}
			if len(h.waits()) != tt.wantAttempts-1 {
				t.Errorf("waits = %v, want %d", h.waits(), tt.wantAttempts-1)
			}
		})
	}
}

func TestRecoveryAfterTransientErrors(t *testing.T) {
	h := newHarness(t)
	h.gw.Script(health, gatewaytest.Respond(http.StatusServiceUnavailable), gatewaytest.RetryAfter(http.StatusTooManyRequests, 0))

	if err := h.readHealth(t); err != nil {
		t.Fatalf("read = %v, want success on the third attempt", err)
	}
	if got := h.gw.Count(health); got != 3 {
		t.Errorf("health requests = %d, want 3", got)
	}
	// After recovery the next call is a plain one (K6).
	if err := h.readHealth(t); err != nil {
		t.Errorf("renewed read = %v", err)
	}
}

func TestRetriesAreBoundedAndBackedOff(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.MaxAttempts = 5; c.MaxRetryWait = time.Second })
	h.gw.Always(health, gatewaytest.Respond(http.StatusServiceUnavailable))

	wantKind(t, h.readHealth(t), KindServer)
	if got := h.gw.Count(health); got != 5 {
		t.Fatalf("health requests = %d, want exactly MaxAttempts", got)
	}
	waits := h.waits()
	if len(waits) != 4 {
		t.Fatalf("waits = %v, want 4", waits)
	}
	for i, wait := range waits {
		if wait <= 0 || wait > time.Second {
			t.Errorf("wait %d = %s, want between 0 and MaxRetryWait", i, wait)
		}
	}
	if waits[0] > baseBackoff || waits[3] < baseBackoff {
		t.Errorf("waits = %v, want them to grow from about %s", waits, baseBackoff)
	}
}

func TestRetryAfterIsHonouredWithinTheCap(t *testing.T) {
	h := newHarness(t)
	h.gw.Script(health, gatewaytest.RetryAfter(http.StatusTooManyRequests, 2))

	if err := h.readHealth(t); err != nil {
		t.Fatal(err)
	}
	if waits := h.waits(); len(waits) != 1 || waits[0] < 2*time.Second {
		t.Errorf("waits = %v, want one wait of at least the 2s Retry-After", waits)
	}
}

func TestLongRetryAfterEndsTheCallWithoutRetry(t *testing.T) {
	h := newHarness(t)
	h.gw.Always(health, gatewaytest.RetryAfter(http.StatusTooManyRequests, 120))

	gwErr := wantKind(t, h.readHealth(t), KindRateLimited)
	if gwErr.RetryAfter != 2*time.Minute || gwErr.Attempts != 1 {
		t.Errorf("RetryAfter %s after %d attempts, want 2m after 1", gwErr.RetryAfter, gwErr.Attempts)
	}
	if len(h.waits()) != 0 {
		t.Errorf("waits = %v, want none", h.waits())
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)
	tests := []struct {
		value string
		want  time.Duration
	}{
		{"", 0},
		{"3", 3 * time.Second},
		{"0", 0},
		{"-5", 0},
		{"soon", 0},
		{now.Add(7 * time.Second).UTC().Format(http.TimeFormat), 7 * time.Second},
		{now.Add(-time.Hour).UTC().Format(http.TimeFormat), 0},
		{"99999999999", 24 * time.Hour},
	}
	for _, tt := range tests {
		if got := parseRetryAfter(tt.value, now); got != tt.want {
			t.Errorf("parseRetryAfter(%q) = %s, want %s", tt.value, got, tt.want)
		}
	}
}

func TestSlowAnswerTimesOutWithoutRetry(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Timeout = 50 * time.Millisecond })
	if err := h.readHealth(t); err != nil { // token and a warm connection
		t.Fatal(err)
	}
	h.gw.Always(health, gatewaytest.Slow(5*time.Second))

	gwErr := wantKind(t, h.readHealth(t), KindTimeout)
	if gwErr.Attempts != 1 {
		t.Errorf("attempts = %d, want 1: a timeout is not retried", gwErr.Attempts)
	}
}

func TestSlowAnswerWithinTheTimeoutSucceeds(t *testing.T) {
	h := newHarness(t)
	h.gw.Script(health, gatewaytest.Slow(100*time.Millisecond))
	if err := h.readHealth(t); err != nil {
		t.Errorf("slow read = %v, want success", err)
	}
}

func TestDroppedConnectionIsRetriedThenReported(t *testing.T) {
	h := newHarness(t)
	h.gw.Script(health, gatewaytest.Drop())
	if err := h.readHealth(t); err != nil {
		t.Fatalf("read after one dropped connection = %v, want success", err)
	}
	if got := h.gw.Count(health); got != 2 {
		t.Errorf("health requests = %d, want 2: the dropped one and its retry", got)
	}

	h.gw.Always(health, gatewaytest.Drop())
	gwErr := wantKind(t, h.readHealth(t), KindNetwork)
	if gwErr.Attempts != 3 {
		t.Errorf("attempts = %d, want 3", gwErr.Attempts)
	}
}

func TestUnreachableGateway(t *testing.T) {
	gw := gatewaytest.New(t)
	h := newHarnessFor(t, gw)
	gw.Close()
	wantKind(t, h.readHealth(t), KindNetwork)
}

func TestCallerCancelAndDeadline(t *testing.T) {
	h := newHarness(t)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	var out struct{}
	err := h.client.GetJSON(canceled, "/health", nil, &out)
	wantKind(t, err, KindCanceled)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v does not wrap context.Canceled", err)
	}

	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	wantKind(t, h.client.GetJSON(expired, "/health", nil, &out), KindTimeout)
}

func TestUnexpectedAnswersAreInvalid(t *testing.T) {
	tests := []struct {
		name string
		step gatewaytest.Step
	}{
		{"html instead of json", gatewaytest.Raw(200, "text/html", "<html>login</html>")},
		{"no content type", gatewaytest.Raw(200, "", `{"status":"ok"}`)},
		{"truncated json", gatewaytest.Raw(200, "application/json", `{"status":`)},
		{"oversized body", gatewaytest.Raw(200, "application/json", `{"status":"`+strings.Repeat("x", maxBodyBytes)+`"}`)},
		{"redirect", gatewaytest.Step{Status: http.StatusFound, Header: map[string]string{"Location": "http://127.0.0.1:1/elsewhere"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.gw.Script(health, tt.step)
			wantKind(t, h.readHealth(t), KindInvalid)
		})
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()

	h := newHarness(t)
	h.gw.Script(health, gatewaytest.Step{Status: http.StatusFound, Header: map[string]string{"Location": other.URL}})
	wantKind(t, h.readHealth(t), KindInvalid)
	if got := elsewhere.Load(); got != 0 {
		t.Errorf("a redirect target received %d requests, want none", got)
	}
}

func TestMalformedTokenAnswers(t *testing.T) {
	tests := []struct {
		name string
		step gatewaytest.Step
	}{
		{"not json", gatewaytest.Raw(200, "text/plain", "token")},
		{"no token", gatewaytest.Raw(200, "application/json", `{"token_type":"Bearer","expires_in":60}`)},
		{"wrong type", gatewaytest.Raw(200, "application/json", `{"access_token":"x","token_type":"mac"}`)},
		{"token with a space", gatewaytest.Raw(200, "application/json", `{"access_token":"a b","token_type":"Bearer"}`)},
		{"token with a line break", gatewaytest.Raw(200, "application/json", `{"access_token":"a\r\nX-Evil: 1","token_type":"Bearer"}`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.gw.Script(tokenPOST, tt.step)
			wantKind(t, h.readHealth(t), KindInvalid)
			if h.gw.Count(health) != 0 {
				t.Error("an API request was sent without a valid token")
			}
		})
	}
}

func TestTokenEndpointDownIsReportedAsServerError(t *testing.T) {
	// Without a TTL file the gateway answers everything, the token endpoint
	// included, with 503 (spec 4.3).
	h := newHarness(t)
	h.gw.Always(tokenPOST, gatewaytest.Respond(http.StatusServiceUnavailable))
	gwErr := wantKind(t, h.readHealth(t), KindServer)
	if gwErr.Attempts != 3 {
		t.Errorf("attempts = %d, want 3", gwErr.Attempts)
	}
}

func TestNothingSensitiveInErrorsOrLogs(t *testing.T) {
	h := newHarness(t)
	h.gw.Script(health, gatewaytest.Respond(http.StatusInternalServerError), gatewaytest.Respond(http.StatusInternalServerError),
		gatewaytest.Respond(http.StatusInternalServerError))
	err500 := h.readHealth(t)
	h.gw.RevokeTokens()
	h.gw.Always(health, gatewaytest.Respond(http.StatusUnauthorized))
	err401 := h.readHealth(t)

	for _, err := range []error{err500, err401} {
		if err == nil {
			t.Fatal("expected an error")
		}
		for _, secret := range []string{gatewaytest.ClientSecret, h.gw.URL, "127.0.0.1", "SQLITE", "event-store", "at-", "Bearer"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error text %q contains %q", err, secret)
			}
		}
	}

	logs := h.logs.String()
	if logs == "" {
		t.Fatal("no log output captured")
	}
	for _, secret := range []string{gatewaytest.ClientSecret, "at-", "Bearer", "Basic", "Authorization", "SQLITE", "event-store", "access_token"} {
		if strings.Contains(logs, secret) {
			t.Errorf("log contains %q:\n%s", secret, logs)
		}
	}
}

func TestPathEncodesSegments(t *testing.T) {
	tests := []struct {
		segments []string
		want     string
	}{
		{[]string{"datapoints"}, "/datapoints"},
		{[]string{"datapoints", "0c2f3e1a-7b64"}, "/datapoints/0c2f3e1a-7b64"},
		{[]string{"datapoints", "a/b"}, "/datapoints/a%2Fb"},
		{[]string{"datapoints", "a?b#c"}, "/datapoints/a%3Fb%23c"},
		{[]string{"datapoints", ".."}, "/datapoints/%2E%2E"},
		{[]string{"datapoints", "."}, "/datapoints/%2E"},
		{[]string{"datapoints", ""}, "/datapoints/"},
		{[]string{"datapoints", "x", "history-events"}, "/datapoints/x/history-events"},
	}
	for _, tt := range tests {
		if got := Path(tt.segments...); got != tt.want {
			t.Errorf("Path(%q) = %q, want %q", tt.segments, got, tt.want)
		}
	}
}

func TestRawPathsAreRejected(t *testing.T) {
	h := newHarness(t)
	var out struct{}
	for _, path := range []string{"datapoints", "/datapoints?x=1", "/datapoints#x", `/datapoints\x`} {
		err := h.client.GetJSON(context.Background(), path, nil, &out)
		wantKind(t, err, KindInvalid)
	}
	if len(h.gw.Requests()) != 0 {
		t.Error("a bad path reached the gateway")
	}
}

// WithAttemptTimeout gives one request more time per attempt; it never
// shortens the configured timeout.
func TestAttemptTimeoutCanBeRaisedPerRequest(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Timeout = time.Second; c.MaxAttempts = 1 })
	if err := h.readHealth(t); err != nil { // fetch the token first
		t.Fatal(err)
	}
	slow := func() { h.gw.Script(health, gatewaytest.Slow(1500*time.Millisecond)) }

	slow()
	wantKind(t, h.readHealth(t), KindTimeout)

	slow()
	var out struct{}
	if err := h.client.GetJSON(WithAttemptTimeout(context.Background(), 3*time.Second), "/health", nil, &out); err != nil {
		t.Errorf("with a raised attempt timeout: %v", err)
	}

	// 300ms is within the configured second: a shorter override is ignored.
	h.gw.Script(health, gatewaytest.Slow(300*time.Millisecond))
	if err := h.client.GetJSON(WithAttemptTimeout(context.Background(), 100*time.Millisecond), "/health", nil, &out); err != nil {
		t.Errorf("a shorter override shortened the timeout: %v", err)
	}
}

// A raised attempt timeout is for the slow read only: the token request it
// starts keeps the configured timeout, so it cannot hold up other callers.
func TestRaisedAttemptTimeoutDoesNotApplyToTheTokenRequest(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Timeout = time.Second; c.MaxAttempts = 1 })
	h.gw.Script(tokenPOST, gatewaytest.Slow(1500*time.Millisecond))

	var out struct{}
	err := h.client.GetJSON(WithAttemptTimeout(context.Background(), 3*time.Second), "/health", nil, &out)
	wantKind(t, err, KindTimeout)
}
