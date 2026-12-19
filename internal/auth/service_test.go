// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/auth/authtest"
	"github.com/noschvie/semantic-knx-viewer/internal/config"
)

const (
	testMaxAge      = 8 * time.Hour
	testIdleTimeout = 30 * time.Minute
)

var viewerUser = authtest.User{Username: "alice", Roles: []string{"knx-viewer"}}

func newService(p *authtest.Provider) *Service {
	return New(config.OIDCConfig{
		IssuerURL:          p.Issuer,
		ClientID:           p.ClientID,
		ClientSecret:       p.ClientSecret,
		CallbackURL:        "http://viewer.test/auth/callback",
		RequiredRole:       "knx-viewer",
		CookieSecure:       true,
		SessionMaxAge:      testMaxAge,
		SessionIdleTimeout: testIdleTimeout,
	})
}

// signIn runs the whole flow and returns the result of CompleteLogin.
func signIn(t *testing.T, s *Service, p *authtest.Provider, user authtest.User, next string) (string, *Session, string, error) {
	t.Helper()
	authURL, state, err := s.BeginLogin(context.Background(), next)
	if err != nil {
		t.Fatal(err)
	}
	callback, _ := url.Parse(p.Authorize(t, authURL, user))
	if callback.Query().Get("state") != state {
		t.Fatalf("state %q in callback, %q returned", callback.Query().Get("state"), state)
	}
	return s.CompleteLogin(context.Background(), state, callback.Query().Get("code"))
}

func requestWithSession(s *Service, id string, session *Session) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(s.Cookie(id, session.ExpiresAt))
	return req
}

func TestDisabledWithoutIssuer(t *testing.T) {
	s := New(config.OIDCConfig{})
	if s.Enabled() {
		t.Fatal("enabled without issuer")
	}
	if _, _, err := s.BeginLogin(context.Background(), "/"); err == nil {
		t.Fatal("BeginLogin succeeded without configuration")
	}
}

func TestSignInWithRole(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	id, session, next, err := signIn(t, s, p, viewerUser, "/datapoints?q=lamp")
	if err != nil {
		t.Fatal(err)
	}
	if !session.Authorized || session.Username != "alice" || session.CSRFToken == "" || id == "" {
		t.Errorf("session = %+v", session)
	}
	if next != "/datapoints?q=lamp" {
		t.Errorf("next = %q", next)
	}
	if d := time.Until(session.ExpiresAt); d < testMaxAge-time.Minute || d > testMaxAge {
		t.Errorf("session expires in %s", d)
	}
	if got := s.Session(requestWithSession(s, id, session)); got != session {
		t.Errorf("Session() = %v", got)
	}
}

func TestEverySignInGetsANewSessionID(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	first, _, _, err := signIn(t, s, p, viewerUser, "/")
	if err != nil {
		t.Fatal(err)
	}
	second, _, _, err := signIn(t, s, p, viewerUser, "/")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Error("session ID reused across sign-ins")
	}
}

func TestSignInWithoutRoleIsNotAuthorized(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	for name, user := range map[string]authtest.User{
		"no roles":      {Username: "bob"},
		"other role":    {Username: "bob", Roles: []string{"admin"}},
		"role spelling": {Username: "bob", Roles: []string{"KNX-Viewer"}},
	} {
		_, session, _, err := signIn(t, s, p, user, "/")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if session.Authorized {
			t.Errorf("%s: authorized without the client role", name)
		}
	}
}

func TestSignInRejectsInvalidTokens(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	cases := map[string]authtest.User{
		"token for another client": {Username: "eve", Roles: []string{"knx-viewer"}, AuthorizedParty: "other-client"},
		"wrong nonce":              {Username: "eve", Roles: []string{"knx-viewer"}, Nonce: "replayed"},
	}
	for name, user := range cases {
		if _, _, _, err := signIn(t, s, p, user, "/"); err == nil {
			t.Errorf("%s: sign-in succeeded", name)
		}
	}
}

func TestCompleteLoginRejectsUnknownOrReusedState(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	authURL, state, err := s.BeginLogin(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	callback, _ := url.Parse(p.Authorize(t, authURL, viewerUser))
	code := callback.Query().Get("code")
	if _, _, _, err := s.CompleteLogin(context.Background(), "forged", code); err == nil {
		t.Error("unknown state accepted")
	}
	// The forged attempt does not consume the real flow; reusing it does.
	if _, _, _, err := s.CompleteLogin(context.Background(), state, code); err != nil {
		t.Fatalf("real state: %v", err)
	}
	if _, _, _, err := s.CompleteLogin(context.Background(), state, code); err == nil {
		t.Error("state accepted twice")
	}
}

func TestExpiredFlow(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	now := time.Now()
	s.now = func() time.Time { return now }
	authURL, state, err := s.BeginLogin(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	callback, _ := url.Parse(p.Authorize(t, authURL, viewerUser))
	now = now.Add(authFlowDuration + time.Second)
	if _, _, _, err := s.CompleteLogin(context.Background(), state, callback.Query().Get("code")); err == nil {
		t.Error("expired flow accepted")
	}
}

func TestSessionEndsAtMaxAge(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	now := time.Now()
	s.now = func() time.Time { return now }
	id, session, _, err := signIn(t, s, p, viewerUser, "/")
	if err != nil {
		t.Fatal(err)
	}
	req := requestWithSession(s, id, session)
	// Activity keeps the session alive past the idle timeout, but not past the maximum age.
	for elapsed := time.Duration(0); elapsed+testIdleTimeout/2 < testMaxAge; elapsed += testIdleTimeout / 2 {
		now = now.Add(testIdleTimeout / 2)
		if s.Session(req) == nil {
			t.Fatalf("session ended early, after %s", elapsed+testIdleTimeout/2)
		}
	}
	now = session.ExpiresAt
	if s.Session(req) != nil {
		t.Error("session still active at its maximum age")
	}
}

func TestSessionEndsAfterIdleTimeout(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	now := time.Now()
	s.now = func() time.Time { return now }
	id, session, _, err := signIn(t, s, p, viewerUser, "/")
	if err != nil {
		t.Fatal(err)
	}
	req := requestWithSession(s, id, session)
	now = now.Add(testIdleTimeout - time.Second)
	if s.Session(req) == nil {
		t.Fatal("session ended before the idle timeout")
	}
	now = now.Add(testIdleTimeout)
	if s.Session(req) != nil {
		t.Error("idle session still active")
	}
	// The ended session cannot be revived by a later request.
	now = now.Add(time.Second)
	if s.Session(req) != nil {
		t.Error("ended session revived")
	}
	if _, result := s.Logout(id, session.CSRFToken); result != LogoutNoSession {
		t.Errorf("logout of an ended session = %v", result)
	}
}

// pollFixture signs in at a controlled clock and returns the service, the
// clock, a user request, a request marked as a poll and the session.
func pollFixture(t *testing.T) (*Service, *time.Time, *http.Request, *http.Request, *Session) {
	t.Helper()
	p := authtest.New(t)
	s := newService(p)
	now := time.Now()
	s.now = func() time.Time { return now }
	id, session, _, err := signIn(t, s, p, viewerUser, "/")
	if err != nil {
		t.Fatal(err)
	}
	user := requestWithSession(s, id, session)
	poll := requestWithSession(s, id, session)
	poll.Header.Set(PollHeader, "1")
	return s, &now, user, poll, session
}

func TestPollRequestsDoNotRenewTheIdleTimeout(t *testing.T) {
	t.Run("polls alone end the session", func(t *testing.T) {
		s, now, user, poll, session := pollFixture(t)
		for i := 0; i < 3; i++ {
			*now = now.Add(testIdleTimeout / 4)
			if s.Session(poll) == nil {
				t.Fatalf("session ended early, poll %d", i+1)
			}
		}
		if !session.lastSeen.Before(*now) {
			t.Error("a poll moved lastSeen")
		}
		*now = now.Add(testIdleTimeout / 2)
		if s.Session(poll) != nil {
			t.Error("a poll got the session past the idle timeout")
		}
		if s.Session(user) != nil {
			t.Error("the ended session was revived by a user request")
		}
	})

	t.Run("a user request renews, polls after it count from there", func(t *testing.T) {
		s, now, user, poll, _ := pollFixture(t)
		*now = now.Add(testIdleTimeout - time.Minute)
		if s.Session(user) == nil {
			t.Fatal("user request refused")
		}
		*now = now.Add(testIdleTimeout - time.Minute)
		if s.Session(poll) == nil {
			t.Error("session ended although a user request renewed it")
		}
		*now = now.Add(2 * time.Minute)
		if s.Session(poll) != nil {
			t.Error("polls after the user request kept the session alive")
		}
	})

	t.Run("only the value 1 marks a poll", func(t *testing.T) {
		s, now, _, poll, _ := pollFixture(t)
		poll.Header.Set(PollHeader, "0")
		*now = now.Add(testIdleTimeout - time.Minute)
		if s.Session(poll) == nil {
			t.Fatal("request refused")
		}
		*now = now.Add(testIdleTimeout - time.Minute)
		if s.Session(poll) == nil {
			t.Error("a request without the poll mark did not renew the session")
		}
	})
}

func TestLogout(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	id, session, _, err := signIn(t, s, p, viewerUser, "/")
	if err != nil {
		t.Fatal(err)
	}
	if _, result := s.Logout(id, "wrong"); result != LogoutInvalidCSRF {
		t.Errorf("wrong CSRF: %v", result)
	}
	if _, result := s.Logout(id, ""); result != LogoutInvalidCSRF {
		t.Errorf("empty CSRF: %v", result)
	}
	idToken, result := s.Logout(id, session.CSRFToken)
	if result != LogoutDone || idToken == "" {
		t.Errorf("logout = %v, id token %q", result, idToken)
	}
	if s.Session(requestWithSession(s, id, session)) != nil {
		t.Error("session active after logout")
	}
	if _, result := s.Logout(id, session.CSRFToken); result != LogoutNoSession {
		t.Errorf("second logout = %v", result)
	}

	end, _ := url.Parse(s.EndSessionURL(context.Background(), idToken, s.PostLogoutURL()))
	q := end.Query()
	if !strings.HasPrefix(end.String(), p.Issuer+"/protocol/openid-connect/logout?") ||
		q.Get("id_token_hint") != idToken || q.Get("client_id") != p.ClientID ||
		q.Get("post_logout_redirect_uri") != "http://viewer.test/" {
		t.Errorf("end session URL = %s", end)
	}
	if s.ProviderOrigin() != p.Server.URL {
		t.Errorf("provider origin = %q", s.ProviderOrigin())
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                     "/",
		"/datapoints?q=lamp":   "/datapoints?q=lamp",
		"/gateway":             "/gateway",
		"//evil.example":       "/",
		"/\\evil.example":      "/",
		"https://evil.example": "/",
		"datapoints":           "/",
		"/auth/login":          "/",
		"/x\r\nSet-Cookie: a":  "/",
		"/\t/evil.example":     "/",
		"/x\x7f":               "/",
	} {
		if got := SafeNext(in); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInternalURLRewritesProviderRequests(t *testing.T) {
	p := authtest.New(t)
	s := New(config.OIDCConfig{
		IssuerURL:    p.Issuer,
		InternalURL:  p.Issuer,
		ClientID:     p.ClientID,
		ClientSecret: p.ClientSecret,
		CallbackURL:  "http://viewer.test/auth/callback",
		RequiredRole: "knx-viewer",
	})
	if _, _, _, err := signIn(t, s, p, viewerUser, "/"); err != nil {
		t.Fatal(err)
	}

	var seen string
	transport := issuerTransport{
		base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seen = r.URL.String()
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}, nil
		}),
		issuerURL:   "https://keycloak.example.org/realms/home",
		internalURL: "http://keycloak:8080/realms/home",
	}
	req := httptest.NewRequest(http.MethodGet, "https://keycloak.example.org/realms/home/protocol/openid-connect/certs", nil)
	if _, err := transport.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	if seen != "http://keycloak:8080/realms/home/protocol/openid-connect/certs" {
		t.Errorf("rewritten to %s", seen)
	}
	other := httptest.NewRequest(http.MethodGet, "https://keycloak.example.org/realms/Other/x", nil)
	transport.RoundTrip(other)
	if seen != "https://keycloak.example.org/realms/Other/x" {
		t.Errorf("other realm rewritten to %s", seen)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCookiePathsAndPostLogoutURL(t *testing.T) {
	root := New(config.OIDCConfig{CallbackURL: "https://knx.example.org/auth/callback"})
	below := New(config.OIDCConfig{CallbackURL: "https://server.example.com/knx/auth/callback", BasePath: "/knx"})
	for _, tc := range []struct {
		name                 string
		s                    *Service
		session, state, post string
	}{
		{"root", root, "/", "/auth", "https://knx.example.org/"},
		{"base path", below, "/knx", "/knx/auth", "https://server.example.com/knx/"},
	} {
		if got := tc.s.Cookie("id", time.Now().Add(time.Hour)).Path; got != tc.session {
			t.Errorf("%s: session cookie path %q, want %q", tc.name, got, tc.session)
		}
		if got := tc.s.ClearCookie().Path; got != tc.session {
			t.Errorf("%s: cleared session cookie path %q, want %q", tc.name, got, tc.session)
		}
		if got := tc.s.StateCookie("state").Path; got != tc.state {
			t.Errorf("%s: state cookie path %q, want %q", tc.name, got, tc.state)
		}
		if got := tc.s.ClearStateCookie("state").Path; got != tc.state {
			t.Errorf("%s: cleared state cookie path %q, want %q", tc.name, got, tc.state)
		}
		if got := tc.s.PostLogoutURL(); got != tc.post {
			t.Errorf("%s: post-logout URL %q, want %q", tc.name, got, tc.post)
		}
	}
}

func TestExpiredSessionsAreSweptOnAccess(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	now := time.Now()
	s.now = func() time.Time { return now }
	idleID, _, _, err := signIn(t, s, p, viewerUser, "/")
	if err != nil {
		t.Fatal(err)
	}
	activeID, active, _, err := signIn(t, s, p, viewerUser, "/")
	if err != nil {
		t.Fatal(err)
	}
	req := requestWithSession(s, activeID, active)
	// The active session is used regularly, the other one not at all.
	for elapsed := time.Duration(0); elapsed <= testIdleTimeout+2*pruneInterval; elapsed += pruneInterval / 2 {
		now = now.Add(pruneInterval / 2)
		if s.Session(req) == nil {
			t.Fatal("active session ended")
		}
	}
	s.mu.Lock()
	_, kept := s.sessions[idleID]
	s.mu.Unlock()
	if kept {
		t.Error("expired session still in memory without another sign-in")
	}
}
