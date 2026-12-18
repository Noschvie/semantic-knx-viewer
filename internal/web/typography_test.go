// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Ported from the Phylax Syslog Viewer (viewer/internal/web/typography_test.go),
// which took it from the PMSS API Tester. Keep the token table in sync.

package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The viewer follows the TasmoFleet design system (decision D7), so its type
// does too. This test holds app.css to these rules:
//
//  1. The type tokens in :root have the TasmoFleet values. A token that is not
//     in typeTokens is a new size and needs a row there first.
//  2. Every font size outside :root is a var(--fs-*) token, never a literal.
//  3. Font weights are 400, 500 and 600 only.
//  4. Font families use the sans or mono token with its matching generic fallback.
//  5. The dark theme does not redefine type tokens.

var typeTokens = map[string]string{
	"--font-sans":   `"Geist", ui-sans-serif, system-ui, sans-serif`,
	"--font-mono":   `"Geist Mono", ui-monospace, Menlo, monospace`,
	"--fs-base":     "14px",
	"--fs-h1":       "22px",
	"--fs-h2-lg":    "15px",
	"--fs-h2":       "14px",
	"--fs-h2-sm":    "13px",
	"--fs-body":     "13.5px",
	"--fs-ui":       "13px",
	"--fs-meta":     "12.5px",
	"--fs-small":    "12px",
	"--fs-badge":    "11.5px",
	"--lh-body":     "1.45",
	"--fs-title-sm": "16px",
	"--fs-word":     "18px",
	// Glyph sizes (drawer close button), not text.
	"--fs-icon":    "16px",
	"--fs-icon-lg": "20px",
}

var (
	commentRe   = regexp.MustCompile(`(?s)/\*.*?\*/`)
	fontFaceRe  = regexp.MustCompile(`(?s)@font-face\s*\{.*?\}`)
	declRe      = regexp.MustCompile(`([\w-]+)\s*:\s*([^;{}]+);`)
	tokenRefRe  = regexp.MustCompile(`var\((--(?:fs|lh|font)-[\w-]+)\)`)
	fontSizeRe  = regexp.MustCompile(`^(var\(--fs-[\w-]+\)|inherit)$`)
	fontShortRe = regexp.MustCompile(`^(inherit|(400|500|600) var\(--fs-[\w-]+\)( / ([\d.]+|var\(--lh-[\w-]+\)))? (var\(--font-sans\), sans-serif|var\(--font-mono\), monospace))$`)
	fontFamRe   = regexp.MustCompile(`^(var\(--font-sans\), sans-serif|var\(--font-mono\), monospace|inherit)$`)
	weightRe    = regexp.MustCompile(`^(400|500|600|inherit)$`)
	typeTokenRe = regexp.MustCompile(`^--(fs|lh|font)-`)
)

// ruleBody returns the declarations of the first rule whose selector is sel,
// and the stylesheet with that rule removed.
func ruleBody(t *testing.T, css, sel string) (body, rest string) {
	t.Helper()
	i := strings.Index(css, sel+" {")
	if i < 0 {
		t.Fatalf("no rule %q in app.css", sel)
	}
	j := strings.Index(css[i:], "}")
	if j < 0 {
		t.Fatalf("rule %q is not closed", sel)
	}
	return css[i : i+j], css[:i] + css[i+j+1:]
}

func normSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

func loadCSS(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	return commentRe.ReplaceAllString(string(b), "")
}

func TestTypographyTokensMatchTasmoFleet(t *testing.T) {
	css := loadCSS(t)
	root, _ := ruleBody(t, css, ":root")
	got := map[string]string{}
	for _, d := range declRe.FindAllStringSubmatch(root, -1) {
		if typeTokenRe.MatchString(d[1]) {
			got[d[1]] = normSpace(d[2])
		}
	}
	for name, want := range typeTokens {
		if got[name] != want {
			t.Errorf("%s = %q, want %q (TasmoFleet design system)", name, got[name], want)
		}
	}
	for name := range got {
		if _, ok := typeTokens[name]; !ok {
			t.Errorf("%s is not a known type token: add it to typeTokens first", name)
		}
	}

	dark, _ := ruleBody(t, css, `[data-theme="dark"]`)
	for _, d := range declRe.FindAllStringSubmatch(dark, -1) {
		if typeTokenRe.MatchString(d[1]) {
			t.Errorf("dark theme redefines %s: type is the same in both themes", d[1])
		}
	}
}

func TestTypographyUsesOnlyTokens(t *testing.T) {
	css := fontFaceRe.ReplaceAllString(loadCSS(t), "")
	_, css = ruleBody(t, css, ":root")

	for _, d := range declRe.FindAllStringSubmatch(css, -1) {
		prop, val := d[1], normSpace(d[2])
		var re *regexp.Regexp
		switch prop {
		case "font-size":
			re = fontSizeRe
		case "font":
			re = fontShortRe
		case "font-family":
			re = fontFamRe
		case "font-weight":
			re = weightRe
		default:
			continue
		}
		if !re.MatchString(val) {
			t.Errorf("%s: %s: use the type tokens", prop, val)
		}
		for _, ref := range tokenRefRe.FindAllStringSubmatch(val, -1) {
			if _, ok := typeTokens[ref[1]]; !ok {
				t.Errorf("%s: %s refers to unknown token %s", prop, val, ref[1])
			}
		}
	}
}

// Counts and dates in the status bar use the page font with tabular numerals,
// so they do not jump when the values change.
func TestStatusDetailUsesPageFontAndTabularNumerals(t *testing.T) {
	body, _ := ruleBody(t, loadCSS(t), ".status-segment .status-detail")
	if !strings.Contains(normSpace(body), "var(--font-sans), sans-serif") {
		t.Error("the status detail does not use the page font")
	}
	if !strings.Contains(body, "font-variant-numeric: tabular-nums") {
		t.Error("the status detail does not use tabular numerals")
	}
}

func TestTechnicalContentKeepsMonospace(t *testing.T) {
	css := loadCSS(t)
	for _, selector := range []string{".status-version", ".um-role"} {
		body, _ := ruleBody(t, css, selector)
		if !strings.Contains(normSpace(body), "var(--font-mono), monospace") {
			t.Errorf("%s does not use Geist Mono", selector)
		}
	}
}

func TestTemplatesHaveNoInlineStyles(t *testing.T) {
	files, err := filepath.Glob("*.templ")
	if err != nil || len(files) == 0 {
		t.Fatalf("no templates found: %v", err)
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if regexp.MustCompile(`\sstyle\s*=`).Match(b) {
			t.Errorf("%s has a style attribute: type and colour come from app.css tokens only (and the CSP forbids inline styles)", file)
		}
	}
}
