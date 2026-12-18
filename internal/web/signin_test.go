// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/auth"
	"github.com/noschvie/semantic-knx-viewer/internal/auth/authtest"
	"github.com/noschvie/semantic-knx-viewer/internal/config"
)

const (
	overviewMarker   = "Live KNX data from the semantic-knx-gateway."
	datapointsMarker = "All datapoints with their current values."
)

var viewerUser = authtest.User{Username: "alice", Roles: []string{"knx-viewer"}}

// authServer runs the viewer with sign-in against the test provider, below
// basePath ("" for the root).
func authServer(t *testing.T, basePath string) (*httptest.Server, *authtest.Provider) {
	t.Helper()
	provider := authtest.New(t)
	viewer := httptest.NewUnstartedServer(nil)
	viewer.Start()
	t.Cleanup(viewer.Close)
	svc := auth.New(config.OIDCConfig{
		IssuerURL:    provider.Issuer,
		ClientID:     provider.ClientID,
		ClientSecret: provider.ClientSecret,
		CallbackURL:  viewer.URL + basePath + "/auth/callback",
		RequiredRole: "knx-viewer",
		CookieSecure: false,
		BasePath:     basePath,
	})
	viewer.Config.Handler = NewHandler(Dependencies{
		Auth:     svc,
		BasePath: basePath,
		Location: time.UTC,
		Version:  "test",
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:      func() time.Time { return fixtureNow },
	})
	return viewer, provider
}

// browser is an HTTP client with cookies that does not follow redirects.
func browser(t *testing.T) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func fetch(t *testing.T, client *http.Client, method, target string, form url.Values, header map[string]string) (*http.Response, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

// signInAt runs the browser through /auth/login, the provider and the
// callback of the viewer at baseURL (server URL and base path), and returns
// the answer of the callback.
func signInAt(t *testing.T, client *http.Client, baseURL string, provider *authtest.Provider, user authtest.User, next string) *http.Response {
	t.Helper()
	resp, _ := fetch(t, client, http.MethodGet, baseURL+"/auth/login?next="+url.QueryEscape(next), nil, nil)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("login: status %d", resp.StatusCode)
	}
	callback := provider.Authorize(t, resp.Header.Get("Location"), user)
	resp, body := fetch(t, client, http.MethodGet, callback, nil, nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("callback: status %d: %s", resp.StatusCode, body)
	}
	return resp
}

func TestPagesRequireSignIn(t *testing.T) {
	viewer, _ := authServer(t, "")
	client := browser(t)
	for _, path := range []string{"/", "/datapoints", "/service"} {
		resp, body := fetch(t, client, http.MethodGet, viewer.URL+path, nil, nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
		assertContains(t, body, "Sign in with Keycloak", `hx-boost="false"`)
		for _, shown := range []string{overviewMarker, datapointsMarker, "Status of the gateway", "No sign-in", "status-bar"} {
			if strings.Contains(body, shown) {
				t.Errorf("%s: %q shown without sign-in", path, shown)
			}
		}
	}
	_, body := fetch(t, client, http.MethodGet, viewer.URL+"/datapoints?q=lamp", nil, nil)
	assertContains(t, body, `href="/auth/login?next=%2Fdatapoints%3Fq%3Dlamp"`)

	// Unknown paths and wrong methods do not reveal anything either.
	if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/nothing", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("unknown path: status %d", resp.StatusCode)
	}

	// Not protected: health check, static files.
	for _, path := range []string{"/healthz", "/static/app.css"} {
		if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+path, nil, nil); resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
	}
	// htmx navigation: the browser reloads the page in full.
	resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/datapoints", nil, map[string]string{"HX-Request": "true", "HX-Boosted": "true"})
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("HX-Redirect") != "/datapoints" {
		t.Errorf("htmx: status %d, HX-Redirect %q", resp.StatusCode, resp.Header.Get("HX-Redirect"))
	}
	if resp.Header.Get("HX-Refresh") != "" {
		t.Errorf("boosted navigation got HX-Refresh %q", resp.Header.Get("HX-Refresh"))
	}
}

func TestSignInWithRoleShowsPagesAndReturnsToNext(t *testing.T) {
	viewer, provider := authServer(t, "")
	client := browser(t)

	resp := signInAt(t, client, viewer.URL, provider, viewerUser, "/datapoints?q=lamp")
	if loc := resp.Header.Get("Location"); loc != "/datapoints?q=lamp" {
		t.Errorf("redirect after sign-in = %q", loc)
	}
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "knx_viewer_session" {
			session = c
		}
	}
	if session == nil || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.Path != "/" {
		t.Fatalf("session cookie = %+v", session)
	}

	resp, body := fetch(t, client, http.MethodGet, viewer.URL+"/datapoints", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertContains(t, body, datapointsMarker, "alice", "knx-viewer", `action="/auth/logout"`, `name="csrf_token"`)
	if strings.Contains(body, "No sign-in") {
		t.Error("No sign-in badge shown although sign-in is enabled")
	}
	if strings.Contains(body, session.Value) {
		t.Error("session ID in the page")
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action 'self' "+provider.Server.URL) {
		t.Errorf("CSP form-action does not allow the provider: %s", csp)
	}
}

func TestSignInWithoutRoleIsForbidden(t *testing.T) {
	viewer, provider := authServer(t, "")
	client := browser(t)
	signInAt(t, client, viewer.URL, provider, authtest.User{Username: "bob", Roles: []string{"other"}}, "/")
	for _, path := range []string{"/", "/datapoints", "/service"} {
		resp, body := fetch(t, client, http.MethodGet, viewer.URL+path, nil, nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
		assertContains(t, body, "Access denied", "bob has no access", "<code>knx-viewer</code>", "Sign out")
		for _, shown := range []string{overviewMarker, datapointsMarker, "Status of the gateway"} {
			if strings.Contains(body, shown) {
				t.Errorf("%s: %q shown without the role", path, shown)
			}
		}
	}
}

func TestLogout(t *testing.T) {
	viewer, provider := authServer(t, "")
	client := browser(t)
	signInAt(t, client, viewer.URL, provider, viewerUser, "/")

	_, body := fetch(t, client, http.MethodGet, viewer.URL+"/", nil, nil)
	csrf := body[strings.Index(body, `name="csrf_token" value="`)+len(`name="csrf_token" value="`):]
	csrf = csrf[:strings.Index(csrf, `"`)]

	// A forged request without the token does not end the session.
	if resp, _ := fetch(t, client, http.MethodPost, viewer.URL+"/auth/logout", url.Values{"csrf_token": {"forged"}}, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("forged logout: status %d", resp.StatusCode)
	}
	if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/", nil, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("session ended by a forged logout: %d", resp.StatusCode)
	}
	// Logout is not reachable with GET.
	if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/auth/logout?csrf_token="+csrf, nil, nil); resp.StatusCode == http.StatusSeeOther {
		t.Error("logout with GET")
	}

	resp, _ := fetch(t, client, http.MethodPost, viewer.URL+"/auth/logout", url.Values{"csrf_token": {csrf}}, nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout: status %d", resp.StatusCode)
	}
	end, _ := url.Parse(resp.Header.Get("Location"))
	if !strings.HasPrefix(end.String(), provider.Issuer+"/protocol/openid-connect/logout") ||
		end.Query().Get("id_token_hint") == "" || end.Query().Get("client_id") != provider.ClientID ||
		end.Query().Get("post_logout_redirect_uri") != viewer.URL+"/" {
		t.Errorf("logout redirect = %s", end)
	}
	if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("after logout: status %d", resp.StatusCode)
	}
}

func TestCallbackRejectsForeignState(t *testing.T) {
	viewer, provider := authServer(t, "")
	attacker, victim := browser(t), browser(t)
	resp, _ := fetch(t, attacker, http.MethodGet, viewer.URL+"/auth/login", nil, nil)
	callback := provider.Authorize(t, resp.Header.Get("Location"), authtest.User{Username: "mallory", Roles: []string{"knx-viewer"}})
	// Login CSRF: the victim opens the attacker's callback link.
	resp, body := fetch(t, victim, http.MethodGet, callback, nil, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("foreign callback: status %d", resp.StatusCode)
	}
	assertContains(t, body, "started in another browser")
	if resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("callback Referrer-Policy = %q", resp.Header.Get("Referrer-Policy"))
	}
	if resp, _ := fetch(t, victim, http.MethodGet, viewer.URL+"/", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("victim got a session: %d", resp.StatusCode)
	}

	// An unsolicited callback with an error must not cancel a sign-in in progress.
	user := browser(t)
	resp, _ = fetch(t, user, http.MethodGet, viewer.URL+"/auth/login", nil, nil)
	authURL := resp.Header.Get("Location")
	if resp, _ := fetch(t, user, http.MethodGet, viewer.URL+"/auth/callback?error=access_denied", nil, nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unsolicited error callback: status %d", resp.StatusCode)
	}
	callback = provider.Authorize(t, authURL, authtest.User{Username: "alice", Roles: []string{"knx-viewer"}})
	if resp, _ := fetch(t, user, http.MethodGet, callback, nil, nil); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("sign-in after unsolicited callback: status %d", resp.StatusCode)
	}

	// A provider error for the browser's own sign-in is shown.
	other := browser(t)
	resp, _ = fetch(t, other, http.MethodGet, viewer.URL+"/auth/login", nil, nil)
	login, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	resp, body = fetch(t, other, http.MethodGet, viewer.URL+"/auth/callback?error=access_denied&state="+url.QueryEscape(login.Query().Get("state")), nil, nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "access_denied") {
		t.Errorf("provider error: status %d", resp.StatusCode)
	}
}

func TestCallbackRejectsInvalidTokens(t *testing.T) {
	viewer, provider := authServer(t, "")
	client := browser(t)
	resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/auth/login", nil, nil)
	callback := provider.Authorize(t, resp.Header.Get("Location"),
		authtest.User{Username: "eve", Roles: []string{"knx-viewer"}, AuthorizedParty: "other-client"})
	resp, body := fetch(t, client, http.MethodGet, callback, nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("token for another client: status %d", resp.StatusCode)
	}
	assertContains(t, body, "Sign-in failed")
	if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("session after a failed sign-in: %d", resp.StatusCode)
	}
}

func TestSignInBelowBasePath(t *testing.T) {
	viewer, provider := authServer(t, "/knx")
	client := browser(t)

	resp, body := fetch(t, client, http.MethodGet, viewer.URL+"/knx/datapoints", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertContains(t, body, `href="/knx/auth/login?next=%2Fdatapoints"`)
	resp, _ = fetch(t, client, http.MethodGet, viewer.URL+"/knx/datapoints", nil, map[string]string{"HX-Request": "true", "HX-Boosted": "true"})
	if resp.Header.Get("HX-Redirect") != "/knx/datapoints" {
		t.Errorf("HX-Redirect = %q", resp.Header.Get("HX-Redirect"))
	}

	resp = signInAt(t, client, viewer.URL+"/knx", provider, viewerUser, "/datapoints")
	if loc := resp.Header.Get("Location"); loc != "/knx/datapoints" {
		t.Errorf("redirect after sign-in = %q", loc)
	}
	for _, c := range resp.Cookies() {
		if c.Name == "knx_viewer_session" && c.Path != "/knx" {
			t.Errorf("session cookie path = %q", c.Path)
		}
	}
	resp, body = fetch(t, client, http.MethodGet, viewer.URL+"/knx/datapoints", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertContains(t, body, datapointsMarker, `action="/knx/auth/logout"`)
}

func TestWithoutSignInShowsNotice(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	resp, body := get(t, h, "/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertContains(t, body, "No sign-in")
	for _, path := range []string{"/auth/login", "/auth/callback"} {
		if resp, _ := get(t, h, path); resp.StatusCode != http.StatusSeeOther {
			t.Errorf("%s without sign-in: status %d", path, resp.StatusCode)
		}
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self';") && !strings.HasSuffix(csp, "form-action 'self'") {
		t.Errorf("CSP = %s", csp)
	}
}

func TestLoginShowsErrorWhenProviderUnreachable(t *testing.T) {
	h := NewHandler(Dependencies{
		Auth: auth.New(config.OIDCConfig{
			IssuerURL: "http://127.0.0.1:1/realms/x", ClientID: "c", ClientSecret: "s",
			CallbackURL: "http://v/auth/callback", RequiredRole: "knx-viewer",
		}),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	resp, body := get(t, h, "/auth/login?next=/datapoints")
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("status %d", resp.StatusCode)
	}
	assertContains(t, body, "Keycloak is not reachable", `href="/auth/login?next=%2Fdatapoints"`)
}

func TestSignInStartedInTwoTabs(t *testing.T) {
	viewer, provider := authServer(t, "")
	client := browser(t)
	// Two tabs start a sign-in; the first one finishes after the second started.
	resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/auth/login", nil, nil)
	first := resp.Header.Get("Location")
	resp, _ = fetch(t, client, http.MethodGet, viewer.URL+"/auth/login", nil, nil)
	second := resp.Header.Get("Location")

	user := authtest.User{Username: "alice", Roles: []string{"knx-viewer"}}
	if resp, _ := fetch(t, client, http.MethodGet, provider.Authorize(t, first, user), nil, nil); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("first tab: status %d", resp.StatusCode)
	}
	if resp, _ := fetch(t, client, http.MethodGet, provider.Authorize(t, second, user), nil, nil); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("second tab: status %d", resp.StatusCode)
	}
}
