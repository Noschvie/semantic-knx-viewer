// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
)

// PageMeta is what the app shell needs to know about a page.
type PageMeta struct {
	Title        string
	Nav          string
	Version      string
	AssetVersion string
	// TimeZone is the label of the status bar, e.g. "Europe/Vienna (UTC+01:00)".
	TimeZone string
	// Without sign-in (OIDC_ISSUER_URL unset) the shell shows the "No
	// sign-in" badge; otherwise the signed-in user, role and CSRF token.
	AuthEnabled bool
	Username    string
	CSRFToken   string
	Role        string
	// Crumbs is the trail of a page below the second level; empty on the top level.
	Crumbs []Crumb
	// Status is the overall status for the status bar.
	Status dashboard.Status
	// PollSeconds is how often visible pages reload their live parts (D5).
	PollSeconds int
}

// NavItem is one page of the top bar.
type NavItem struct {
	Key   string
	Path  string
	Label string
}

// Crumb is one step of the breadcrumb trail; the last one has no Href.
type Crumb struct {
	Label string
	Href  string
}

// ShowNav reports whether the page shows the navigation. Sign-in and access
// denied pages (no Nav key) hide it; brand and user menu stay.
func (m PageMeta) ShowNav() bool { return m.Nav != "" }

// SignInView is the sign-in page.
type SignInView struct {
	Next  string
	Error string
}

// LoginURL starts the sign-in and returns to Next afterwards.
func (v SignInView) LoginURL() string {
	if v.Next == "" || v.Next == "/" {
		return "/auth/login"
	}
	return "/auth/login?" + url.Values{"next": {v.Next}}.Encode()
}

// ForbiddenView is the page for users without the client role.
type ForbiddenView struct {
	Username string
	Role     string
	ClientID string
}

// areaLabel is the title of the phone header: the name of the current area.
func areaLabel(nav string) string {
	for _, item := range navItems {
		if item.Key == nav {
			return item.Label
		}
	}
	return "Semantic KNX"
}

// accountLabel names the account button of the phone header for screen readers.
func accountLabel(meta PageMeta) string {
	if !meta.AuthEnabled {
		return "Account menu: no sign-in"
	}
	return "Account menu: " + meta.Username
}

// initial is the first letter of a name, upper-case, for the avatar.
func initial(name string) string {
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(name))
	if r == utf8.RuneError {
		return "?"
	}
	return string(unicode.ToUpper(r))
}

// zoneLabel names the time zone of all displayed times (D6): the IANA name
// and the offset to UTC at the given moment, e.g. "Europe/Vienna (UTC+01:00)".
func zoneLabel(location *time.Location, now time.Time) string {
	_, offset := now.In(location).Zone()
	sign := "+"
	if offset < 0 {
		sign, offset = "-", -offset
	}
	return fmt.Sprintf("%s (UTC%s%02d:%02d)", location, sign, offset/3600, offset%3600/60)
}
