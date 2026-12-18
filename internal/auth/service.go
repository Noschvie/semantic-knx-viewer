// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package auth signs users in with Keycloak (OpenID Connect, authorization
// code flow with PKCE) and keeps the sessions on the server.
//
// Ported from the Phylax Syslog Viewer (internal/auth) and extended with an
// idle timeout and configurable session lifetimes (spec 5.2). Access is
// granted by a client role of the viewer's own client, read from the signed
// access token (spec 5.1). The user's tokens are never used to call another
// service.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/noschvie/semantic-knx-viewer/internal/config"
)

const (
	sessionCookieName = "knx_viewer_session"
	// stateCookiePrefix plus the start of the state names the cookie of one
	// sign-in flow, so sign-ins started in several tabs do not overwrite each
	// other's cookie.
	stateCookiePrefix = "knx_viewer_auth_state_"
	stateCookieKeyLen = 16
	authFlowDuration  = 5 * time.Minute
	// maxPendingFlows bounds the memory used by abandoned sign-in attempts.
	maxPendingFlows = 1000
	// Used when the config carries no session times, e.g. in tests.
	defaultSessionMaxAge     = 8 * time.Hour
	defaultSessionIdleTimout = time.Hour
	pruneInterval            = time.Minute
)

// Session is a signed-in user.
type Session struct {
	Username  string
	CSRFToken string
	// Authorized is true when the access token carries the required client role.
	Authorized bool
	// ExpiresAt is the absolute end of the session.
	ExpiresAt time.Time

	idToken  string
	lastSeen time.Time
}

type authFlow struct {
	nonce        string
	codeVerifier string
	next         string
	expiresAt    time.Time
}

// Service holds the provider configuration, the sign-in flows in progress
// and the sessions.
type Service struct {
	cfg config.OIDCConfig
	now func() time.Time

	maxAge      time.Duration
	idleTimeout time.Duration

	mu        sync.Mutex
	sessions  map[string]*Session
	flows     map[string]authFlow
	lastPrune time.Time

	providerMu     sync.Mutex
	provider       *oidc.Provider
	oauth          *oauth2.Config
	idVerifier     *oidc.IDTokenVerifier
	accessVerifier *oidc.IDTokenVerifier
	endSession     string
}

// New returns the service; it contacts the provider on the first sign-in.
func New(cfg config.OIDCConfig) *Service {
	s := &Service{
		cfg:         cfg,
		now:         time.Now,
		maxAge:      cfg.SessionMaxAge,
		idleTimeout: cfg.SessionIdleTimeout,
		sessions:    make(map[string]*Session),
		flows:       make(map[string]authFlow),
	}
	if s.maxAge <= 0 {
		s.maxAge = defaultSessionMaxAge
	}
	if s.idleTimeout <= 0 {
		s.idleTimeout = defaultSessionIdleTimout
	}
	return s
}

// Enabled reports whether sign-in is configured.
func (s *Service) Enabled() bool { return s.cfg.Enabled() }

// RequiredRole is the client role that grants access.
func (s *Service) RequiredRole() string { return s.cfg.RequiredRole }

// ClientID is the Keycloak client of the viewer.
func (s *Service) ClientID() string { return s.cfg.ClientID }

// BeginLogin starts a sign-in and returns the authorization URL and the
// state to store in the state cookie. next is the local path to return to.
func (s *Service) BeginLogin(ctx context.Context, next string) (string, string, error) {
	if !s.Enabled() {
		return "", "", errors.New("sign-in is not configured")
	}
	if err := s.ensureProvider(ctx); err != nil {
		return "", "", err
	}
	state, err := randomToken(32)
	if err != nil {
		return "", "", fmt.Errorf("create login state: %w", err)
	}
	nonce, err := randomToken(32)
	if err != nil {
		return "", "", fmt.Errorf("create OIDC nonce: %w", err)
	}
	verifier := oauth2.GenerateVerifier()

	now := s.now()
	s.mu.Lock()
	s.pruneLocked(now)
	if len(s.flows) >= maxPendingFlows {
		s.mu.Unlock()
		return "", "", errors.New("too many sign-in attempts in progress, try again in a few minutes")
	}
	s.flows[state] = authFlow{nonce: nonce, codeVerifier: verifier, next: SafeNext(next), expiresAt: now.Add(authFlowDuration)}
	s.mu.Unlock()

	return s.oauth.AuthCodeURL(state,
		oauth2.SetAuthURLParam("nonce", nonce),
		oauth2.S256ChallengeOption(verifier),
	), state, nil
}

// CompleteLogin exchanges the code, validates the tokens and creates a
// session with a new random ID. It returns the session id, the session and
// the path to return to.
func (s *Service) CompleteLogin(ctx context.Context, state, code string) (string, *Session, string, error) {
	if err := s.ensureProvider(ctx); err != nil {
		return "", nil, "", err
	}
	now := s.now()
	s.mu.Lock()
	flow, ok := s.flows[state]
	delete(s.flows, state)
	s.pruneLocked(now)
	s.mu.Unlock()
	if !ok || state == "" || now.After(flow.expiresAt) {
		return "", nil, "", errors.New("sign-in state is invalid or has expired")
	}

	ctx = s.clientContext(ctx)
	token, err := s.oauth.Exchange(ctx, code, oauth2.VerifierOption(flow.codeVerifier))
	if err != nil {
		return "", nil, "", fmt.Errorf("authorization code exchange failed: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return "", nil, "", errors.New("Keycloak did not return an ID token")
	}
	idToken, err := s.idVerifier.Verify(ctx, rawIDToken)
	if err != nil {
		return "", nil, "", fmt.Errorf("ID token validation failed: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(flow.nonce)) != 1 {
		return "", nil, "", errors.New("ID token nonce does not match the sign-in request")
	}
	var identity struct {
		Username string `json:"preferred_username"`
	}
	if err := idToken.Claims(&identity); err != nil {
		return "", nil, "", fmt.Errorf("read user identity: %w", err)
	}
	if identity.Username == "" {
		identity.Username = idToken.Subject
	}

	authorized, err := s.hasRole(ctx, token.AccessToken)
	if err != nil {
		return "", nil, "", err
	}

	csrfToken, err := randomToken(32)
	if err != nil {
		return "", nil, "", fmt.Errorf("create CSRF token: %w", err)
	}
	sessionID, err := randomToken(32)
	if err != nil {
		return "", nil, "", fmt.Errorf("create session: %w", err)
	}
	session := &Session{
		Username:   identity.Username,
		CSRFToken:  csrfToken,
		Authorized: authorized,
		ExpiresAt:  now.Add(s.maxAge),
		idToken:    rawIDToken,
		lastSeen:   now,
	}
	s.mu.Lock()
	s.sessions[sessionID] = session
	s.mu.Unlock()
	return sessionID, session, flow.next, nil
}

// hasRole verifies the access token (signature, issuer, expiry, issued to
// this client) and looks for the required client role:
// resource_access.<client id>.roles, as Keycloak writes it.
func (s *Service) hasRole(ctx context.Context, rawAccessToken string) (bool, error) {
	if rawAccessToken == "" {
		return false, errors.New("Keycloak did not return an access token")
	}
	accessToken, err := s.accessVerifier.Verify(ctx, rawAccessToken)
	if err != nil {
		return false, fmt.Errorf("access token validation failed: %w", err)
	}
	var claims struct {
		AuthorizedParty string `json:"azp"`
		ResourceAccess  map[string]struct {
			Roles []string `json:"roles"`
		} `json:"resource_access"`
	}
	if err := accessToken.Claims(&claims); err != nil {
		return false, fmt.Errorf("read access token: %w", err)
	}
	if claims.AuthorizedParty != s.cfg.ClientID {
		return false, fmt.Errorf("access token was issued to %q, not to %q", claims.AuthorizedParty, s.cfg.ClientID)
	}
	return slices.Contains(claims.ResourceAccess[s.cfg.ClientID].Roles, s.cfg.RequiredRole), nil
}

// SessionID returns the session id from the cookie, whether or not the
// session is still active.
func (s *Service) SessionID(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// HasSessionCookie reports whether the request carries a session cookie.
func (s *Service) HasSessionCookie(r *http.Request) bool { return s.SessionID(r) != "" }

// PollHeader marks a request the page sends on its own timer, not on behalf
// of the user. The value "1" means so.
const PollHeader = "X-Viewer-Poll"

// Session returns the active session of the request, or nil. A session ends
// at its absolute expiry or after the idle timeout without activity; every
// request that finds the session active renews the idle timeout, except one
// marked with PollHeader: an unattended page must not keep the session alive.
// A client can only use the header to let its own session end sooner.
func (s *Service) Session(r *http.Request) *Session {
	id := s.SessionID(r)
	if id == "" {
		return nil
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	// Expired sessions are also swept here, at most once a minute, not only
	// on the next sign-in, so their ID tokens do not stay in memory.
	if now.Sub(s.lastPrune) >= pruneInterval {
		s.pruneLocked(now)
	}
	session, ok := s.sessions[id]
	if !ok {
		return nil
	}
	if s.expiredLocked(session, now) {
		delete(s.sessions, id)
		return nil
	}
	if r.Header.Get(PollHeader) != "1" {
		session.lastSeen = now
	}
	return session
}

// LogoutResult tells the logout handler how to answer.
type LogoutResult int

const (
	// LogoutDone: the session existed and the CSRF token matched.
	LogoutDone LogoutResult = iota
	// LogoutNoSession: no active session for the cookie (expired, or the
	// viewer was restarted). Nothing to protect, so no CSRF check applies.
	LogoutNoSession
	// LogoutInvalidCSRF: an active session with a wrong CSRF token.
	LogoutInvalidCSRF
)

// Logout ends the session sessionID and returns its ID token as hint for
// the provider logout.
func (s *Service) Logout(sessionID, csrfToken string) (string, LogoutResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[sessionID]
	if !ok || sessionID == "" {
		return "", LogoutNoSession
	}
	if s.expiredLocked(session, s.now()) {
		delete(s.sessions, sessionID)
		return "", LogoutNoSession
	}
	if csrfToken != "" && subtle.ConstantTimeCompare([]byte(session.CSRFToken), []byte(csrfToken)) == 1 {
		delete(s.sessions, sessionID)
		return session.idToken, LogoutDone
	}
	return "", LogoutInvalidCSRF
}

// EndSessionURL returns the RP-initiated logout URL of the provider, or
// redirectURI when the provider advertises none. client_id is always sent:
// without id_token_hint, Keycloak needs it to accept post_logout_redirect_uri.
func (s *Service) EndSessionURL(ctx context.Context, idToken, redirectURI string) string {
	if !s.Enabled() || s.ensureProvider(ctx) != nil {
		return redirectURI
	}
	s.providerMu.Lock()
	endSession := s.endSession
	s.providerMu.Unlock()
	endpoint, err := url.Parse(endSession)
	if endSession == "" || err != nil {
		return redirectURI
	}
	query := endpoint.Query()
	if idToken != "" {
		query.Set("id_token_hint", idToken)
	}
	query.Set("client_id", s.cfg.ClientID)
	query.Set("post_logout_redirect_uri", redirectURI)
	endpoint.RawQuery = query.Encode()
	return endpoint.String()
}

// PostLogoutURL is the viewer's start page, derived from the callback URL:
// the callback without "/auth/callback", e.g. https://host/knx/.
func (s *Service) PostLogoutURL() string {
	u, err := url.Parse(s.cfg.CallbackURL)
	if err != nil {
		return s.cfg.BasePath + "/"
	}
	u.Path = strings.TrimSuffix(u.Path, "/auth/callback") + "/"
	u.RawPath, u.RawQuery, u.Fragment = "", "", ""
	return u.String()
}

// sessionCookiePath is the base path, or "/" at the root.
func (s *Service) sessionCookiePath() string {
	if s.cfg.BasePath == "" {
		return "/"
	}
	return s.cfg.BasePath
}

// stateCookiePath limits the state cookie to the sign-in routes.
func (s *Service) stateCookiePath() string { return s.cfg.BasePath + "/auth" }

// ProviderOrigin is the origin of the issuer (scheme://host), for the
// Content Security Policy: the logout form redirects there.
func (s *Service) ProviderOrigin() string {
	u, err := url.Parse(s.cfg.IssuerURL)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// Cookie returns the session cookie.
func (s *Service) Cookie(sessionID string, expiresAt time.Time) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     s.sessionCookiePath(),
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
		MaxAge:   max(int(expiresAt.Sub(s.now()).Seconds()), 1),
	}
}

// ClearCookie removes the session cookie.
func (s *Service) ClearCookie() *http.Cookie {
	return &http.Cookie{Name: sessionCookieName, Path: s.sessionCookiePath(), HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1}
}

// StateCookie binds a sign-in flow to the browser that started it.
func (s *Service) StateCookie(state string) *http.Cookie {
	return &http.Cookie{
		Name:     stateCookieName(state),
		Value:    state,
		Path:     s.stateCookiePath(),
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(authFlowDuration.Seconds()),
	}
}

// ClearStateCookie removes the state cookie of the flow state.
func (s *Service) ClearStateCookie(state string) *http.Cookie {
	return &http.Cookie{Name: stateCookieName(state), Path: s.stateCookiePath(), HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1}
}

// StateCookieMatches checks the state of the callback against the cookie of
// its flow.
func (s *Service) StateCookieMatches(r *http.Request, state string) bool {
	if len(state) < stateCookieKeyLen {
		return false
	}
	cookie, err := r.Cookie(stateCookieName(state))
	return err == nil && subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) == 1
}

// stateCookieName is the cookie name of a flow. The state is base64url, so
// its start is a valid cookie name character sequence.
func stateCookieName(state string) string {
	return stateCookiePrefix + state[:min(len(state), stateCookieKeyLen)]
}

// SafeNext keeps only local paths ("/datapoints?q=x"), so the sign-in
// cannot be abused as open redirect. Paths are relative to the base path;
// the caller adds it when redirecting.
func SafeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") ||
		strings.HasPrefix(next, "/auth/") {
		return "/"
	}
	// Browsers drop tabs and line breaks from a Location header, so
	// "/\t/evil.com" would become "//evil.com": no control characters at all.
	for _, r := range next {
		if r < 0x20 || r == 0x7f {
			return "/"
		}
	}
	return next
}

func (s *Service) ensureProvider(ctx context.Context) error {
	s.providerMu.Lock()
	defer s.providerMu.Unlock()
	if s.provider != nil {
		return nil
	}
	ctx = s.clientContext(ctx)
	provider, err := oidc.NewProvider(ctx, s.cfg.IssuerURL)
	if err != nil {
		return fmt.Errorf("load Keycloak metadata: %w", err)
	}
	var metadata struct {
		EndSessionEndpoint string `json:"end_session_endpoint"`
	}
	if err := provider.Claims(&metadata); err != nil {
		return fmt.Errorf("read Keycloak metadata: %w", err)
	}
	s.provider = provider
	s.oauth = &oauth2.Config{
		ClientID:     s.cfg.ClientID,
		ClientSecret: s.cfg.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  s.cfg.CallbackURL,
		Scopes:       []string{oidc.ScopeOpenID},
	}
	s.idVerifier = provider.Verifier(&oidc.Config{ClientID: s.cfg.ClientID, Now: s.now})
	// Keycloak access tokens carry audience "account" or none; the client is
	// checked through azp instead.
	s.accessVerifier = provider.Verifier(&oidc.Config{SkipClientIDCheck: true, Now: s.now})
	s.endSession = metadata.EndSessionEndpoint
	return nil
}

// clientContext makes go-oidc and oauth2 use an HTTP client with timeout
// that reaches the realm through OIDC_INTERNAL_URL when it is set.
func (s *Service) clientContext(ctx context.Context) context.Context {
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: issuerTransport{
			base:        http.DefaultTransport,
			issuerURL:   s.cfg.IssuerURL,
			internalURL: s.cfg.InternalURL,
		},
	}
	ctx = oidc.ClientContext(ctx, client)
	return context.WithValue(ctx, oauth2.HTTPClient, client)
}

func (s *Service) expiredLocked(session *Session, now time.Time) bool {
	return !now.Before(session.ExpiresAt) || !now.Before(session.lastSeen.Add(s.idleTimeout))
}

func (s *Service) pruneLocked(now time.Time) {
	s.lastPrune = now
	for state, flow := range s.flows {
		if !now.Before(flow.expiresAt) {
			delete(s.flows, state)
		}
	}
	for id, session := range s.sessions {
		if s.expiredLocked(session, now) {
			delete(s.sessions, id)
		}
	}
}

// issuerTransport rewrites requests to the public issuer URL to
// OIDC_INTERNAL_URL (e.g. Keycloak in the same Docker network).
type issuerTransport struct {
	base        http.RoundTripper
	issuerURL   string
	internalURL string
}

func (t issuerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.internalURL != "" {
		issuer, issuerErr := url.Parse(t.issuerURL)
		internal, internalErr := url.Parse(t.internalURL)
		if issuerErr == nil && internalErr == nil && req.URL.Scheme == issuer.Scheme && req.URL.Host == issuer.Host {
			issuerPath := strings.TrimRight(issuer.Path, "/")
			if req.URL.Path == issuerPath || strings.HasPrefix(req.URL.Path, issuerPath+"/") {
				rewritten := req.Clone(req.Context())
				rewritten.URL.Scheme = internal.Scheme
				rewritten.URL.Host = internal.Host
				rewritten.URL.Path = strings.TrimRight(internal.Path, "/") + strings.TrimPrefix(req.URL.Path, issuerPath)
				rewritten.Host = ""
				return t.base.RoundTrip(rewritten)
			}
		}
	}
	return t.base.RoundTrip(req)
}

func randomToken(size int) (string, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}
