// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The app shell follows TasmoFleet design v2: top bar, user menu, no sidebar.

var (
	navLinkRe     = regexp.MustCompile(`<a class="tb-group" href="([^"]*)"( aria-current="page")?>([^<]+)</a>`)
	mediaWidthRe  = regexp.MustCompile(`@media \((?:max|min)-width: ([^)]+)\)`)
	breakpointSet = map[string]bool{"44.99rem": true, "45rem": true, "56.25rem": true, "68.75rem": true, "74.99rem": true, "100rem": true}
	topPages      = []struct{ path, label string }{
		{"/", "Overview"}, {"/live", "Live"}, {"/datapoints", "Datapoints"}, {"/devices", "Devices"},
		{"/locations", "Locations"}, {"/functions", "Functions"}, {"/service", "Service"},
	}
)

func TestTopBarListsThePagesInOrder(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	for _, page := range topPages {
		_, body := get(t, h, page.path)
		links := navLinkRe.FindAllStringSubmatch(body, -1)
		if len(links) != len(topPages) {
			t.Fatalf("%s: %d navigation links, want %d", page.path, len(links), len(topPages))
		}
		current := 0
		for i, link := range links {
			if link[1] != topPages[i].path || link[3] != topPages[i].label {
				t.Errorf("%s: link %d = %s %q, want %s %q", page.path, i, link[1], link[3], topPages[i].path, topPages[i].label)
			}
			if link[2] != "" {
				current++
				if link[3] != page.label {
					t.Errorf("%s: current page is %q, want %q", page.path, link[3], page.label)
				}
			}
		}
		if current != 1 {
			t.Errorf("%s: %d current pages, want 1", page.path, current)
		}
		assertContains(t, body, `<nav class="tb-groups" aria-label="Main">`, `<header class="top">`, `<title>`+page.label+` · Semantic KNX Viewer</title>`)
	}
}

func TestPagesAreMarkedReadOnly(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	for _, page := range topPages {
		resp, body := get(t, h, page.path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", page.path, resp.StatusCode)
		}
		assertContains(t, body, `<h1>`+page.label+`</h1>`, `Read-only</div>`)
	}
}

func TestSkipLinkComesFirst(t *testing.T) {
	_, body := get(t, newTestHandler(t, "", time.UTC), "/datapoints")
	afterBody := body[strings.Index(body, "<body"):]
	first := regexp.MustCompile(`<a [^>]*>`).FindString(afterBody)
	if first != `<a class="skip sr-only" href="#main">` {
		t.Errorf("first link in body = %s", first)
	}
	assertContains(t, body, `<main id="main" tabindex="-1" class="main-content">`)
}

func TestUserMenuWithoutSignIn(t *testing.T) {
	_, body := get(t, newTestHandler(t, "", time.UTC), "/")
	assertContains(t, body,
		`<details class="usermenu" data-menu>`,
		`<span class="auth-badge open">No sign-in</span>`,
		// the explanation is text in the menu, not a title
		`everyone who reaches this port can read the KNX data`,
		`data-theme-choice="light"`, `data-theme-choice="dark"`, `data-theme-choice="auto"`,
	)
	if strings.Contains(body, "Sign out") {
		t.Error("Sign out without sign-in")
	}
}

func TestCrumbsOnlyBelowTheTopLevel(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	for _, page := range topPages {
		if _, body := get(t, h, page.path); strings.Contains(body, `class="crumbs"`) {
			t.Errorf("%s draws crumbs", page.path)
		}
	}

	var b strings.Builder
	trail := []Crumb{{Label: "Datapoints", Href: "/datapoints"}, {Label: "Living room light"}}
	if err := crumbs(trail).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	assertContains(t, b.String(),
		`<nav class="crumbs" aria-label="Breadcrumb">`,
		`<a href="/datapoints">Datapoints</a><span class="crumb-separator" aria-hidden="true">/</span>`,
		`<span id="crumb-current" aria-current="page">Living room light</span>`,
	)
}

// The top-level pages carry no eyebrow above the title, as in TasmoFleet: the
// brand and the active tab already name the app and the page.
func TestNoEyebrowOnTopLevelPages(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	for _, page := range topPages {
		_, body := get(t, h, page.path)
		heading := body[strings.Index(body, `class="page-heading"`):]
		heading = heading[:strings.Index(heading, "</h1>")]
		if strings.Contains(heading, `class="eyebrow"`) {
			t.Errorf("%s draws an eyebrow above the title", page.path)
		}
	}
}

// Media queries use the rem breakpoints, never px.
func TestMediaQueriesUseTheBreakpointList(t *testing.T) {
	css, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	matches := mediaWidthRe.FindAllStringSubmatch(string(css), -1)
	if len(matches) == 0 {
		t.Fatal("no width media queries found")
	}
	for _, m := range matches {
		if !breakpointSet[m[1]] {
			t.Errorf("media query width %s is not in the breakpoint list", m[1])
		}
	}
	js, err := os.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`matchMedia\("\((?:max|min)-width: ([^)]+)\)"\)`).FindAllStringSubmatch(string(js), -1) {
		if !breakpointSet[m[1]] {
			t.Errorf("app.js media query width %s is not in the breakpoint list", m[1])
		}
	}
}

// Below 45rem the phone header opens a navigation drawer and an account
// sheet; both are dialogs on every page.
func TestPhoneHeaderDrawerAndSheet(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	for _, page := range topPages {
		_, body := get(t, h, page.path)
		assertContains(t, body,
			`<button class="ph-btn ph-menu" type="button" data-dialog="nav-drawer" aria-label="Open navigation" aria-haspopup="dialog">`,
			`<span class="ph-title">`+page.label+`</span>`,
			`data-dialog="account-sheet" aria-haspopup="dialog" aria-label="Account menu: no sign-in"`,
			`<dialog id="nav-drawer" class="drawer" aria-label="Navigation">`,
			`<button class="dr-close" type="button" data-close aria-label="Close navigation">×</button>`,
			`<dialog id="account-sheet" class="sheet" aria-label="Account">`,
		)
		drawer := body[strings.Index(body, `<dialog id="nav-drawer"`):strings.Index(body, `<dialog id="account-sheet"`)]
		items := regexp.MustCompile(`<a class="dr-item" href="([^"]*)"( aria-current="page")?>([^<]+)</a>`).FindAllStringSubmatch(drawer, -1)
		if len(items) != len(topPages) {
			t.Fatalf("%s: %d drawer links, want %d", page.path, len(items), len(topPages))
		}
		current := ""
		for _, item := range items {
			if item[2] != "" {
				current += item[3]
			}
		}
		if current != page.label {
			t.Errorf("%s: current drawer entry %q, want %q", page.path, current, page.label)
		}
		if strings.Count(body, `data-theme-choice="auto"`) != 3 {
			t.Errorf("%s: theme control not in menu, drawer and sheet", page.path)
		}
	}
}

func TestStatusBar(t *testing.T) {
	tests := []struct {
		name     string
		location string
		want     string
	}{
		{"UTC", "UTC", "times in UTC (UTC+00:00)"},
		{"Vienna in winter", "Europe/Vienna", "times in Europe/Vienna (UTC+01:00)"},
		{"New York in winter", "America/New_York", "times in America/New_York (UTC-05:00)"},
		{"Kolkata with half hours", "Asia/Kolkata", "times in Asia/Kolkata (UTC+05:30)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			location, err := time.LoadLocation(tt.location)
			if err != nil {
				t.Skip("no time zone database:", err)
			}
			_, body := get(t, newTestHandler(t, "", location), "/")
			assertContains(t, body, `<footer class="status-bar" aria-label="Status">`, tt.want,
				`<strong>Gateway</strong><span class="status-detail">Unknown</span>`,
				`<strong>Database</strong><span class="status-detail">Unknown</span>`,
				`<span class="status-version" title="Semantic KNX Viewer">test</span>`)
		})
	}
}

func TestZoneLabelFollowsDaylightSaving(t *testing.T) {
	location, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Skip("no time zone database:", err)
	}
	summer := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	if got, want := zoneLabel(location, summer), "Europe/Vienna (UTC+02:00)"; got != want {
		t.Errorf("zoneLabel() = %q, want %q", got, want)
	}
}
