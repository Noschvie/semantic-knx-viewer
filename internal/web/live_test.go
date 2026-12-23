// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/auth"
	"github.com/noschvie/semantic-knx-viewer/internal/auth/authtest"
	"github.com/noschvie/semantic-knx-viewer/internal/config"
	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
	"github.com/noschvie/semantic-knx-viewer/internal/live"
)

// liveServer runs the viewer with a hub in front of the fake gateway on a real
// server whose timeouts are far shorter than a stream lives.
func liveServer(t *testing.T, gw *gatewaytest.Server, basePath string, withAuth bool) (*httptest.Server, *live.Hub, *authtest.Provider) {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	client, err := gateway.New(gateway.Config{
		BaseURL: gw.URL, ClientID: gatewaytest.ClientID, ClientSecret: gatewaytest.ClientSecret,
		Timeout: 5 * time.Second, MaxAttempts: 1, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	list := datapoints.New(client, datapoints.Config{TTL: time.Minute, Logger: logger})
	hub := live.NewHub(live.HubConfig{
		Gateway: client,
		IDs: func(ctx context.Context) []string {
			var ids []string
			for _, dp := range list.Snapshot(ctx, false).Items {
				ids = append(ids, dp.ID)
			}
			return ids
		},
		Grace: 50 * time.Millisecond, MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond,
	})
	viewer := httptest.NewUnstartedServer(nil)
	viewer.Config.ReadTimeout = 200 * time.Millisecond
	viewer.Config.WriteTimeout = 200 * time.Millisecond
	viewer.Start()
	t.Cleanup(viewer.Close)
	t.Cleanup(hub.Close) // before the server, which waits for the streams
	deps := Dependencies{
		Version: "test", BasePath: basePath, Location: time.FixedZone("CET", 3600), Logger: logger,
		Datapoints: list, Live: hub,
	}
	var provider *authtest.Provider
	if withAuth {
		provider = authtest.New(t)
		deps.Auth = auth.New(config.OIDCConfig{
			IssuerURL: provider.Issuer, ClientID: provider.ClientID, ClientSecret: provider.ClientSecret,
			CallbackURL: viewer.URL + "/auth/callback", RequiredRole: "knx-viewer",
		})
	}
	viewer.Config.Handler = NewHandler(deps)
	return viewer, hub, provider
}

type sseEvent struct{ name, data string }

type sseStream struct {
	t      *testing.T
	resp   *http.Response
	events chan sseEvent
	cancel context.CancelFunc
}

func openStream(t *testing.T, client *http.Client, target string) *sseStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	s := &sseStream{t: t, resp: resp, events: make(chan sseEvent, 100), cancel: cancel}
	go func() {
		defer close(s.events)
		defer resp.Body.Close()
		var e sseEvent
		for lines := bufio.NewScanner(resp.Body); lines.Scan(); {
			switch line := lines.Text(); {
			case strings.HasPrefix(line, "event: "):
				e.name = line[7:]
			case strings.HasPrefix(line, "data: "):
				e.data = line[6:]
			case line == "":
				s.events <- e
				e = sseEvent{}
			}
		}
	}()
	return s
}

// next returns the data of the next event with this name, skipping others.
func (s *sseStream) next(name string) map[string]any {
	s.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case e, ok := <-s.events:
			if !ok {
				s.t.Fatalf("the stream ended before a %q", name)
			}
			if e.name != name {
				continue
			}
			var out map[string]any
			if err := json.Unmarshal([]byte(e.data), &out); err != nil {
				out = map[string]any{"list": e.data}
			}
			return out
		case <-timeout:
			s.t.Fatalf("no %q event", name)
		}
	}
}

func (s *sseStream) state(kind string) map[string]any {
	s.t.Helper()
	for {
		if st := s.next("state"); st["kind"] == kind {
			return st
		}
	}
}

func (s *sseStream) waitEnd() {
	s.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-s.events:
			if !ok {
				return
			}
		case <-timeout:
			s.t.Fatal("the stream did not end")
		}
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestLivePageStartsEmpty(t *testing.T) {
	viewer, _, _ := liveServer(t, gatewaytest.New(t), "/knx", false)
	resp, body := fetch(t, browser(t), http.MethodGet, viewer.URL+"/knx/live?q=%3Cb%3E&dpt=9.001", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertContains(t, body, `<h1>Live</h1>`, `Waiting for events`, `data-live-url="/knx/live/events"`,
		`data-live-retry-url="/knx/live/retry"`, `value="&lt;b&gt;"`, `role="status"`)
}

func TestLivePageWithoutAGateway(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	_, body := get(t, h, "/live")
	assertContains(t, body, "Live updates not available", "No gateway is configured.")
	if strings.Contains(body, "data-live-url") {
		t.Error("a stream is offered without a gateway")
	}
	if resp, _ := get(t, h, "/live/events"); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("stream without a gateway: status %d", resp.StatusCode)
	}
}

func TestLiveStreamDeliversChanges(t *testing.T) {
	gw := gatewaytest.New(t)
	viewer, _, _ := liveServer(t, gw, "/knx", false)
	s := openStream(t, viewer.Client(), viewer.URL+"/knx/live/events")
	if got := s.resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Errorf("Content-Type = %q", got)
	}
	if s.resp.Header.Get("X-Accel-Buffering") != "no" || s.resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("headers = %v", s.resp.Header)
	}
	if text := s.state("live")["text"].(string); !strings.HasPrefix(text, "Live since ") {
		t.Errorf("state text = %q", text)
	}
	// Longer than the read and write timeout of the server.
	time.Sleep(500 * time.Millisecond)
	eventually(t, "the subscriptions", func() bool { return len(gw.WebSocketSubscriptions()) > 0 })
	gw.Emit(kitchenID, "21.5")
	c := s.next("change")
	if c["id"] != kitchenID || c["name"] == nil || c["href"] != "/knx/datapoints/"+kitchenID || c["ga"] == nil || c["dpt"] == nil {
		t.Errorf("change = %v", c)
	}
	if c["value"] != "21.5\u00a0°C" {
		t.Errorf("value = %q", c["value"])
	}
	if at, err := time.Parse(time.RFC3339, c["iso"].(string)); err != nil || time.Since(at) > time.Minute {
		t.Errorf("iso = %v", c["iso"])
	}

	s.cancel()
	eventually(t, "the gateway connection to close", func() bool { return gw.WebSocketClients() == 0 })
}

func TestLiveStreamListsTheDPTs(t *testing.T) {
	viewer, _, _ := liveServer(t, gatewaytest.New(t), "", false)
	s := openStream(t, viewer.Client(), viewer.URL+"/live/events")
	if now := s.next("ping")["now"].(float64); time.Since(time.UnixMilli(int64(now))).Abs() > time.Minute {
		t.Errorf("now = %v", now)
	}
	if list := s.next("dpts")["list"].(string); !strings.Contains(list, `{"dpt":"9.001","count":`) {
		t.Errorf("dpts = %s", list)
	}
}

func TestLiveStreamMarksInterruptions(t *testing.T) {
	gw := gatewaytest.New(t)
	viewer, _, _ := liveServer(t, gw, "", false)
	since := time.Now().Add(-90 * time.Second)
	s := openStream(t, viewer.Client(), fmt.Sprintf("%s/live/events?since=%d", viewer.URL, since.UnixMilli()))
	s.state("live")
	want := "Connection interrupted from " + since.In(time.FixedZone("CET", 3600)).Format("15:04:05")
	if text := s.next("marker")["text"].(string); !strings.HasPrefix(text, want) && !strings.Contains(text, "2026") {
		t.Errorf("marker = %q, want %q", text, want)
	}

	eventually(t, "the subscriptions", func() bool { return len(gw.WebSocketSubscriptions()) > 0 })
	gw.CloseWebSockets(1011, "test")
	if st := s.state("reconnecting"); st["lost"] == nil || st["reason"] == nil {
		t.Errorf("state = %v, want the time of the loss and a reason", st)
	}
	s.state("live")
	s.next("marker")
}

// A stream opened with "since" while the gateway connection is being made gets
// one marker, not one more from the hub.
func TestLiveStreamMarksAnInterruptionOnce(t *testing.T) {
	gw := gatewaytest.New(t)
	viewer, _, _ := liveServer(t, gw, "", false)
	first := openStream(t, viewer.Client(), viewer.URL+"/live/events")
	first.state("live")
	gw.Script("GET /messaging/ws", gatewaytest.Respond(503), gatewaytest.Respond(503), gatewaytest.Respond(503))
	gw.CloseWebSockets(1011, "test")
	lost := first.state("reconnecting")["lost"].(float64)
	second := openStream(t, viewer.Client(), fmt.Sprintf("%s/live/events?since=%d", viewer.URL, int64(lost)))
	second.state("live")
	second.next("marker")
	eventually(t, "the subscriptions", func() bool { return len(gw.WebSocketSubscriptions()) > 0 })
	gw.Emit(kitchenID, "20")
	for e := range second.events {
		if e.name == "marker" {
			t.Fatalf("a second marker: %s", e.data)
		}
		if e.name == "change" {
			return
		}
	}
}

func TestLiveRetryAfterARefusal(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Script("GET /messaging/ws", gatewaytest.Respond(403))
	viewer, _, _ := liveServer(t, gw, "", false)
	s := openStream(t, viewer.Client(), viewer.URL+"/live/events")
	st := s.state("unavailable")
	if st["text"] != "Live updates not available" || st["reason"] != "The gateway does not allow read-only live updates." {
		t.Errorf("state = %v", st)
	}

	resp, _ := fetch(t, viewer.Client(), http.MethodPost, viewer.URL+"/live/retry", nil, map[string]string{"Sec-Fetch-Site": "cross-site"})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Retry from another site: status %d, want 403", resp.StatusCode)
	}
	resp, _ = fetch(t, viewer.Client(), http.MethodPost, viewer.URL+"/live/retry", nil, map[string]string{"Sec-Fetch-Site": "same-origin"})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("Retry: status %d", resp.StatusCode)
	}
	s.state("live")
}

func TestLiveNeedsASession(t *testing.T) {
	gw := gatewaytest.New(t)
	viewer, hub, provider := liveServer(t, gw, "", true)
	client := browser(t)
	for _, target := range []string{"/live", "/live/events"} {
		if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+target, nil, nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without a session: status %d", target, resp.StatusCode)
		}
	}
	if resp, _ := fetch(t, client, http.MethodPost, viewer.URL+"/live/retry", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("Retry without a session: status %d", resp.StatusCode)
	}
	if hub.Subscriptions() != 0 {
		t.Fatal("a stream was opened without a session")
	}

	signInAt(t, client, viewer.URL, provider, viewerUser, "/live")
	_, page := fetch(t, client, http.MethodGet, viewer.URL+"/live", nil, nil)
	s := openStream(t, client, viewer.URL+"/live/events")
	s.state("live")
	eventually(t, "the subscriptions", func() bool { return len(gw.WebSocketSubscriptions()) > 0 })

	// Signing out ends the open stream before the next change is delivered.
	_, rest, _ := strings.Cut(page, `name="csrf_token" value="`)
	token, _, _ := strings.Cut(rest, `"`)
	resp, _ := fetch(t, client, http.MethodPost, viewer.URL+"/auth/logout", url.Values{"csrf_token": {token}}, nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout: status %d", resp.StatusCode)
	}
	time.Sleep(liveSessionCheck)
	gw.Emit(kitchenID, "20")
	ended := false
	for e := range s.events {
		if e.name == "change" {
			t.Error("a change after the sign-out")
		}
		ended = ended || e.name == "ended"
	}
	if !ended {
		t.Error("the page was not told that the session ended")
	}
}

func TestLiveStreamDoesNotRenewTheSession(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, liveEventsPath, nil)
	pollRequest(r)
	if r.Header.Get(auth.PollHeader) != "1" {
		t.Error("the stream counts as activity of the user")
	}
	r = httptest.NewRequest(http.MethodGet, "/live", nil)
	pollRequest(r)
	if r.Header.Get(auth.PollHeader) != "" {
		t.Error("opening the page does not count as activity")
	}
}

func TestLiveStreamsEndWithTheHub(t *testing.T) {
	viewer, hub, _ := liveServer(t, gatewaytest.New(t), "", false)
	s := openStream(t, viewer.Client(), viewer.URL+"/live/events")
	s.state("live")
	hub.Close()
	s.waitEnd()
	resp, err := viewer.Client().Get(viewer.URL + "/live/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); err != nil { // ends at once
		t.Fatal(err)
	}
}

func TestLiveChangeRows(t *testing.T) {
	now := time.Date(2026, 12, 23, 13, 3, 12, 0, time.UTC)
	loc := time.FixedZone("CET", 3600)
	event := func(value, dpt string) live.Item {
		return live.Item{Received: now, Event: live.Event{ID: "x", GA: "1/2/3", DPT: dpt, ValueType: "string", Value: json.RawMessage(value), Timestamp: now}}
	}
	known := datapoints.Datapoint{ID: "x", Title: "Hall", GA: "1/2/3", DPT: "9.001"}
	for _, tt := range []struct {
		name            string
		item            live.Item
		known, complete bool
		check           func(liveChange) bool
	}{
		{"interpreted", event(`"21"`, "9.001"), true, true, func(c liveChange) bool {
			return c.Value == "21\u00a0°C" && c.Time == "14:03:12.000" && c.Name == "Hall"
		}},
		{"another DPT", event(`"21"`, "9.004"), true, true, func(c liveChange) bool { return c.Value == "21" && c.Flag != "" && c.DPT == "9.004" }},
		{"no DPT", event(`"21"`, ""), true, true, func(c liveChange) bool { return c.Value == "21" && c.DPT == "" && c.Flag == "" }},
		{"no value", event(`null`, "9.001"), true, true, func(c liveChange) bool { return c.Value == "" }},
		{"unknown ID", event(`"1"`, "1.001"), false, true, func(c liveChange) bool {
			return c.Note == "Not in the datapoint list" && c.Value == "On" && c.Name == ""
		}},
		{"list not read", event(`"1"`, "1.001"), false, false, func(c liveChange) bool { return c.Note == "Name not available yet" }},
	} {
		if c := newLiveChange(tt.item, known, tt.known, tt.complete, loc, now); !tt.check(c) {
			t.Errorf("%s: %+v", tt.name, c)
		}
	}
	old := event(`"1"`, "1.001")
	old.Event.Timestamp = now.AddDate(0, 0, -1)
	if c := newLiveChange(old, known, true, true, loc, now); c.Time != c.Full {
		t.Errorf("a change of another day is shown without its date: %q", c.Time)
	}
}

func TestParseSince(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	for value, want := range map[string]bool{
		"":              false,
		"x":             false,
		"-5":            false,
		"1799999990000": true,
		"1800000000001": false, // later than now
		"1700000000000": false, // years ago
	} {
		if got := !parseSince(url.Values{"since": {value}}, now).IsZero(); got != want {
			t.Errorf("since=%q accepted = %v", value, got)
		}
	}
}
