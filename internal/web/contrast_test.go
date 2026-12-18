// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Contrast of the colour token pairs the shell draws: the light and dark
// values are read from app.css, so a token change fails here before a browser
// runs. The Playwright tests measure the pages as painted.

// themeTokens returns the colour tokens of the light theme (every :root
// block) and of the dark theme (the light ones, overridden by every
// [data-theme="dark"] block).
func themeTokens(t *testing.T) (light, dark map[string]string) {
	t.Helper()
	b, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	decl := regexp.MustCompile(`(?m)^\s*(--[a-z0-9-]+):\s*(#[0-9a-fA-F]{6})\s*;`)
	block := func(header string) map[string]string {
		out := map[string]string{}
		for rest := css; ; {
			i := strings.Index(rest, "\n"+header+" {")
			if i < 0 {
				return out
			}
			rest = rest[i+len(header)+3:]
			end := strings.Index(rest, "\n}")
			for _, m := range decl.FindAllStringSubmatch(rest[:end], -1) {
				out[m[1]] = m[2]
			}
		}
	}
	light = block(":root")
	dark = map[string]string{}
	for k, v := range light {
		dark[k] = v
	}
	for k, v := range block(`[data-theme="dark"]`) {
		dark[k] = v
	}
	if len(light) < 20 || len(block(`[data-theme="dark"]`)) < 20 {
		t.Fatalf("too few colour tokens read: light %d", len(light))
	}
	return light, dark
}

func luminance(hex string) float64 {
	var c [3]float64
	for i := range c {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		s := float64(v) / 255
		if s <= 0.03928 {
			c[i] = s / 12.92
		} else {
			c[i] = math.Pow((s+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

func contrastRatio(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// contrastPairs are what is drawn, on what, and the ratio it needs: text
// 4.5:1 (WCAG 1.4.3), boundaries and the focus ring 3:1 (WCAG 1.4.11).
var contrastPairs = []struct {
	what     string
	fg       string
	grounds  []string
	required float64
}{
	{"text", "--ink", []string{"--canvas", "--surface", "--surface-soft", "--surface-3"}, 4.5},
	{"secondary text", "--muted", []string{"--canvas", "--surface", "--surface-soft", "--surface-3"}, 4.5},
	{"subtle text, crumb separator", "--subtle", []string{"--canvas", "--surface", "--surface-soft"}, 4.5},
	{"links, accent text, current drawer entry", "--accent", []string{"--canvas", "--surface", "--accent-soft"}, 4.5},
	{"primary button label", "--on-accent", []string{"--accent"}, 4.5},
	{"error text", "--bad", []string{"--bad-soft", "--surface"}, 4.5},
	{"No sign-in badge", "--warn", []string{"--warn-soft", "--surface"}, 4.5},
	{"ok text", "--good", []string{"--surface"}, 4.5},
	{"control boundary", "--control-border", []string{"--surface", "--canvas", "--surface-soft"}, 3},
	{"focus ring", "--accent", []string{"--canvas", "--surface", "--surface-soft"}, 3},
	{"No sign-in badge outline", "--warn", []string{"--surface"}, 3},
}

func TestContrastOfTokenPairs(t *testing.T) {
	light, dark := themeTokens(t)
	for _, theme := range []struct {
		name   string
		tokens map[string]string
	}{{"light", light}, {"dark", dark}} {
		for _, p := range contrastPairs {
			fg, ok := theme.tokens[p.fg]
			if !ok {
				t.Fatalf("%s: no token %s", theme.name, p.fg)
			}
			for _, g := range p.grounds {
				bg, ok := theme.tokens[g]
				if !ok {
					t.Fatalf("%s: no token %s", theme.name, g)
				}
				if got := contrastRatio(fg, bg); got < p.required {
					t.Errorf("%s theme, %s: %s on %s is %.2f:1, needs %.1f:1", theme.name, p.what, p.fg, g, got, p.required)
				}
			}
		}
	}
}
