// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package authtest is a minimal OpenID Connect provider for tests. It is a
// test double, not a Keycloak implementation: it issues RS256-signed ID and
// access tokens with Keycloak's claims (preferred_username, azp,
// resource_access) for a code it hands out directly.
package authtest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// User is what the provider puts into the tokens of the next sign-in.
type User struct {
	Username string
	// Roles are client roles of ClientID (resource_access).
	Roles []string
	// AuthorizedParty overrides azp; empty means ClientID.
	AuthorizedParty string
	// Nonce overrides the nonce of the ID token; empty means the one of the request.
	Nonce string
}

// Provider is a running test provider.
type Provider struct {
	Server       *httptest.Server
	Issuer       string
	ClientID     string
	ClientSecret string

	key *rsa.PrivateKey

	mu    sync.Mutex
	codes map[string]pendingCode
	// Logouts records the query of every end-session request.
	Logouts []url.Values
}

type pendingCode struct {
	user        User
	nonce       string
	challenge   string
	redirectURI string
}

// New starts a provider; it is closed with the test.
func New(t *testing.T) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &Provider{ClientID: "semantic-knx-viewer", ClientSecret: "test-secret", key: key, codes: map[string]pendingCode{}}
	mux := http.NewServeMux()
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Server.Close)
	p.Issuer = p.Server.URL + "/realms/test"

	mux.HandleFunc("GET /realms/test/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer":                                p.Issuer,
			"authorization_endpoint":                p.Issuer + "/protocol/openid-connect/auth",
			"token_endpoint":                        p.Issuer + "/protocol/openid-connect/token",
			"jwks_uri":                              p.Issuer + "/protocol/openid-connect/certs",
			"end_session_endpoint":                  p.Issuer + "/protocol/openid-connect/logout",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /realms/test/protocol/openid-connect/certs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "test", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /realms/test/protocol/openid-connect/token", p.token)
	mux.HandleFunc("GET /realms/test/protocol/openid-connect/logout", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.Logouts = append(p.Logouts, r.URL.Query())
		p.mu.Unlock()
		http.Redirect(w, r, r.URL.Query().Get("post_logout_redirect_uri"), http.StatusFound)
	})
	return p
}

// Authorize plays the Keycloak login page: it takes the authorization URL
// the viewer redirected to and returns the callback URL with code and state,
// as the browser would follow it after the user signed in as user.
func (p *Provider) Authorize(t *testing.T, authURL string, user User) string {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("client_id") != p.ClientID || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" ||
		q.Get("nonce") == "" || q.Get("state") == "" || !slices.Contains(strings.Fields(q.Get("scope")), "openid") {
		t.Fatalf("invalid authorization request: %s", authURL)
	}
	code := randomString()
	p.mu.Lock()
	p.codes[code] = pendingCode{user: user, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirectURI: q.Get("redirect_uri")}
	p.mu.Unlock()
	callback, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		t.Fatal(err)
	}
	callback.RawQuery = url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
	return callback.String()
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != p.ClientID || secret != p.ClientSecret {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	p.mu.Lock()
	pending, ok := p.codes[r.PostForm.Get("code")]
	delete(p.codes, r.PostForm.Get("code"))
	p.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if r.PostForm.Get("grant_type") != "authorization_code" || !ok ||
		base64.RawURLEncoding.EncodeToString(sum[:]) != pending.challenge ||
		r.PostForm.Get("redirect_uri") != pending.redirectURI {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	user := pending.user
	nonce := pending.nonce
	if user.Nonce != "" {
		nonce = user.Nonce
	}
	azp := p.ClientID
	if user.AuthorizedParty != "" {
		azp = user.AuthorizedParty
	}
	now := time.Now()
	common := map[string]any{"iss": p.Issuer, "sub": user.Username + "-id", "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix()}
	idClaims := map[string]any{"aud": p.ClientID, "azp": p.ClientID, "nonce": nonce, "preferred_username": user.Username}
	accessClaims := map[string]any{"aud": "account", "azp": azp, "typ": "Bearer", "preferred_username": user.Username,
		"resource_access": map[string]any{p.ClientID: map[string]any{"roles": user.Roles}, "account": map[string]any{"roles": []string{"view-profile"}}}}
	for k, v := range common {
		idClaims[k], accessClaims[k] = v, v
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": p.sign(accessClaims),
		"id_token":     p.sign(idClaims),
		"token_type":   "Bearer",
		"expires_in":   300,
	})
}

func (p *Provider) sign(claims map[string]any) string {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: p.key}, (&jose.SignerOptions{}).WithHeader("kid", "test").WithType("JWT"))
	if err != nil {
		panic(err)
	}
	payload, _ := json.Marshal(claims)
	object, err := signer.Sign(payload)
	if err != nil {
		panic(err)
	}
	token, err := object.CompactSerialize()
	if err != nil {
		panic(err)
	}
	return token
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

func randomString() string {
	b := make([]byte, 18)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
