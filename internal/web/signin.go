// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"

	"github.com/a-h/templ"

	"github.com/noschvie/semantic-knx-viewer/internal/auth"
)

type sessionKey struct{}

// Redirects to viewer paths are written without the base path: mount adds it
// to every redirect (prefixRedirects). Absolute provider URLs are left alone.

// sessionFrom returns the session the middleware put into the request.
func sessionFrom(r *http.Request) *auth.Session {
	session, _ := r.Context().Value(sessionKey{}).(*auth.Session)
	return session
}

func (h *handler) authEnabled() bool {
	return h.Auth != nil && h.Auth.Enabled()
}

// requireSession lets requests with a session that carries the client role
// through. Others get the sign-in page (401) or, signed in without the role,
// the access-denied page (403). A boosted navigation (hx-boost) gets
// HX-Redirect to its page, and a reload of a live part (not boosted) gets
// HX-Refresh: in both cases the browser loads the page in full and shows the
// sign-in page, for the live part the page it belongs to, not the fragment.
func (h *handler) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.authEnabled() {
			next.ServeHTTP(w, r)
			return
		}
		pollRequest(r)
		session := h.Auth.Session(r)
		if session == nil {
			if h.Auth.HasSessionCookie(r) {
				http.SetCookie(w, h.Auth.ClearCookie()) // expired, or the viewer restarted
			}
			if r.Header.Get("HX-Request") == "true" {
				if r.Header.Get("HX-Boosted") == "true" {
					w.Header().Set("HX-Redirect", string(appURL(r.Context(), r.URL.RequestURI())))
				} else {
					w.Header().Set("HX-Refresh", "true")
				}
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			h.renderStatus(w, r, http.StatusUnauthorized, SignInPage(h.meta(r, "Sign in", ""), SignInView{Next: r.URL.RequestURI()}))
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, session))
		if !session.Authorized {
			h.renderStatus(w, r, http.StatusForbidden, ForbiddenPage(h.meta(r, "Access denied", ""), ForbiddenView{
				Username: session.Username, Role: h.Auth.RequiredRole(), ClientID: h.Auth.ClientID(),
			}))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.authEnabled() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	location, state, err := h.Auth.BeginLogin(r.Context(), r.URL.Query().Get("next"))
	if err != nil {
		h.Logger.Error("sign-in could not start", "error", err)
		h.renderStatus(w, r, http.StatusBadGateway, SignInPage(h.meta(r, "Sign in", ""), SignInView{
			Next: auth.SafeNext(r.URL.Query().Get("next")), Error: "Sign-in could not start: Keycloak is not reachable or not configured correctly.",
		}))
		return
	}
	http.SetCookie(w, h.Auth.StateCookie(state))
	http.Redirect(w, r, location, http.StatusFound)
}

func (h *handler) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// The URL carries the authorization code: do not pass it on as referrer.
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !h.authEnabled() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	failed := func(status int, message string) {
		h.renderStatus(w, r, status, SignInPage(h.meta(r, "Sign in", ""), SignInView{Next: "/", Error: message}))
	}
	query := r.URL.Query()
	// The state is checked first: an unsolicited callback (also one with an
	// error) must not cancel a sign-in in progress.
	state := query.Get("state")
	if !h.Auth.StateCookieMatches(r, state) {
		failed(http.StatusBadRequest, "The sign-in has expired or was started in another browser. Please sign in again.")
		return
	}
	http.SetCookie(w, h.Auth.ClearStateCookie(state))
	if query.Get("error") != "" {
		failed(http.StatusUnauthorized, "Keycloak did not sign you in ("+query.Get("error")+").")
		return
	}
	sessionID, session, next, err := h.Auth.CompleteLogin(r.Context(), state, query.Get("code"))
	if err != nil {
		h.Logger.Warn("sign-in failed", "error", err)
		failed(http.StatusUnauthorized, "Sign-in failed. Please try again; if it keeps failing, check the viewer log.")
		return
	}
	h.Logger.Info("signed in", "user", session.Username, "authorized", session.Authorized)
	http.SetCookie(w, h.Auth.Cookie(sessionID, session.ExpiresAt))
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.authEnabled() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid logout request", http.StatusBadRequest)
		return
	}
	idToken, result := h.Auth.Logout(h.Auth.SessionID(r), r.PostForm.Get("csrf_token"))
	if result == auth.LogoutInvalidCSRF {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return
	}
	// Without an ID token Keycloak asks the user to confirm, so a forged
	// request cannot end the Keycloak session.
	http.SetCookie(w, h.Auth.ClearCookie())
	http.Redirect(w, r, h.Auth.EndSessionURL(r.Context(), idToken, h.Auth.PostLogoutURL()), http.StatusSeeOther)
}

func (h *handler) renderStatus(w http.ResponseWriter, r *http.Request, status int, component templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := component.Render(r.Context(), w); err != nil {
		h.Logger.Error("render failed", "path", r.URL.Path, "error", err)
	}
}
