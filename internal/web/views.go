// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// PageMeta is what the app shell needs to know about a page.
type PageMeta struct {
	Title        string
	Nav          string
	Version      string
	AssetVersion string
	// TimeZone is the label of the status bar, e.g. "Europe/Vienna (UTC+01:00)".
	TimeZone string
	// The sign-in fields are filled from phase 2 on (Keycloak); without
	// sign-in the shell shows the "No sign-in" badge.
	AuthEnabled bool
	Username    string
	CSRFToken   string
	Role        string
	// Crumbs is the trail of a page below the second level; empty on the top level.
	Crumbs []Crumb
	// FitViewport lets a page fill the window height instead of scrolling.
	FitViewport bool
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

// ShowNav reports whether the page shows the navigation. Sign-in pages (no
// Nav key) show the brand and the theme only.
func (m PageMeta) ShowNav() bool { return m.Nav != "" }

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
