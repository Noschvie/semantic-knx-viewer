// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package gatewaytest is a fake semantic-knx-gateway for tests. It speaks the
// parts of the REST API the viewer uses (token endpoint, datapoints, devices,
// locations, functions, health) and the WebSocket for value changes (Emit),
// with answers shaped like the real gateway's, and can be scripted to fail,
// answer slowly or drop connections.
//
// The fixtures in testdata follow the gateway's own transformation code
// (src/api/routes/helpers/knx-iot-transform.js, v2026.12.18), including a
// mapping without current state, an object value and a changed DPT.
package gatewaytest

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// ClientID and ClientSecret are the credentials the fake accepts.
	ClientID     = "semantic-knx-viewer"
	ClientSecret = "fake-gateway-secret"

	tokenRoute = "POST /oauth/access"
)

//go:embed testdata/datapoints.json
var datapointFixture []byte

// Request is one request the fake received.
type Request struct {
	Method string
	Path   string
	Query  url.Values
	// Form holds the body of the token request.
	Form url.Values
	// Accept is the Accept header.
	Accept string
	// Authorized is true when the request carried a valid token (API) or
	// valid client credentials (token endpoint).
	Authorized bool
}

// Route is "METHOD /path", e.g. "GET /api/v2/datapoints".
func (r Request) Route() string { return r.Method + " " + r.Path }

// Step scripts one answer. A step with only Delay answers normally after the
// delay; Drop closes the connection without an answer.
type Step struct {
	Status int
	Header map[string]string
	Body   string
	Delay  time.Duration
	Drop   bool
	// Exact sends Body as it is, also when it is empty; otherwise an empty
	// Body becomes a gateway-style error body.
	Exact bool
}

// Respond answers with a gateway-style error body for the status. The body
// carries internal details on purpose, to show the viewer never passes them on.
func Respond(status int) Step { return Step{Status: status} }

// RetryAfter answers with the status and a Retry-After in seconds.
func RetryAfter(status, seconds int) Step {
	return Step{Status: status, Header: map[string]string{"Retry-After": strconv.Itoa(seconds)}}
}

// Slow answers normally, but only after d.
func Slow(d time.Duration) Step { return Step{Delay: d} }

// Drop closes the connection without an answer.
func Drop() Step { return Step{Drop: true} }

// Raw answers with exactly this status, content type and body.
func Raw(status int, contentType, body string) Step {
	return Step{Status: status, Header: map[string]string{"Content-Type": contentType}, Body: body, Exact: true}
}

// Option configures New.
type Option func(*Server)

// WithDatapoints sets how many datapoints the fake serves, default 7 (the
// fixtures). More are generated from the fixtures, with unique ids and group
// addresses.
func WithDatapoints(n int) Option { return func(s *Server) { s.datapoints = buildDatapoints(n) } }

// WithTokenTTL sets expires_in of issued tokens in seconds, default 1440 as
// the gateway's own default.
func WithTokenTTL(seconds int) Option { return func(s *Server) { s.tokenTTL = seconds } }

// WithRelations makes the fake a gateway with the relation routes of #119,
// #120 and #122: devices and functions of locations, the location and
// datapoints of a device, the device and functions of a datapoint, and the
// location of a function. Without it the fake answers as the released
// gateway: 404 for the new routes, an empty list of devices for every
// location and a null location of a function.
func WithRelations() Option { return func(s *Server) { s.relations = true } }

// Server is the fake gateway.
type Server struct {
	*httptest.Server

	mu         sync.Mutex
	relations  bool
	datapoints []map[string]any
	devices    []map[string]any
	locations  []map[string]any
	functions  []map[string]any
	history    map[string][]HistoryEvent
	ws         wsState
	tokenTTL   int
	tokens     map[string]time.Time
	issued     int
	queue      map[string][]Step
	always     map[string]Step
	requests   []Request
}

// New starts a fake gateway that stops with the test.
func New(t testing.TB, opts ...Option) *Server {
	t.Helper()
	s := &Server{
		datapoints: buildDatapoints(0),
		devices:    buildDevices(),
		locations:  buildLocations(),
		functions:  buildFunctions(),
		history:    map[string][]HistoryEvent{},
		tokenTTL:   1440,
		tokens:     map[string]time.Time{},
		queue:      map[string][]Step{},
		always:     map[string]Step{},
	}
	for _, opt := range opts {
		opt(s)
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Server.Close)
	return s
}

// Script queues steps for the route ("METHOD /path", or "*" for every
// request). Each matching request takes the next step; when the queue is
// empty requests are answered normally again.
func (s *Server) Script(route string, steps ...Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue[route] = append(s.queue[route], steps...)
}

// Always applies the step to every request of the route until Reset.
func (s *Server) Always(route string, step Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.always[route] = step
}

// Reset removes all scripted steps.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue = map[string][]Step{}
	s.always = map[string]Step{}
}

// RevokeTokens forgets all issued tokens, as a restarted gateway does: the
// next API call with an old token gets 401.
func (s *Server) RevokeTokens() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = map[string]time.Time{}
}

// Requests returns a copy of the requests received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Count returns how many requests the route received.
func (s *Server) Count(route string) int {
	n := 0
	for _, r := range s.Requests() {
		if r.Route() == route {
			n++
		}
	}
	return n
}

// TokensIssued returns how many tokens the fake issued.
func (s *Server) TokensIssued() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.issued
}

// DatapointIDs returns the ids the fake serves, in list order.
func (s *Server) DatapointIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, len(s.datapoints))
	for i, dp := range s.datapoints {
		ids[i] = dp["id"].(string)
	}
	return ids
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	rec := Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Accept: r.Header.Get("Accept")}
	route := rec.Route()
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		rec.Form = r.PostForm
	}

	step, scripted := s.nextStep(route)
	if !scripted {
		step = Step{}
	}

	s.mu.Lock()
	rec.Authorized = s.authorize(r, route)
	s.requests = append(s.requests, rec)
	s.mu.Unlock()

	if step.Delay > 0 {
		select {
		case <-time.After(step.Delay):
		case <-r.Context().Done():
			return
		}
	}
	if step.Drop {
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			conn.Close()
		}
		return
	}
	if step.Status != 0 {
		writeStep(w, step)
		return
	}

	switch {
	case route == tokenRoute:
		s.token(w, r, rec)
	case r.URL.Path == websocketPath:
		s.websocket(w, r, rec)
	case !rec.Authorized:
		w.Header().Set("WWW-Authenticate", `Bearer realm="KNX IoT", error="invalid_token"`)
		writeJSON(w, http.StatusUnauthorized, "application/vnd.api+json", errorBody(401, "Unauthorized", "The provided Bearer token is invalid or has expired."))
	case r.Method != http.MethodGet:
		writeJSON(w, http.StatusMethodNotAllowed, "application/vnd.api+json", errorBody(405, "Method Not Allowed", "read-only"))
	case r.URL.Path == "/api/v2/health":
		s.health(w)
	case r.URL.Path == "/api/v2/stats":
		s.stats(w)
	case r.URL.Path == "/api/v2/stats/events":
		s.eventStats(w, r)
	case r.URL.Path == "/api/v2/stats/top-active":
		s.topActive(w, r)
	case r.URL.Path == "/api/v2/datapoints":
		s.list(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/v2/datapoints/") && strings.HasSuffix(r.URL.Path, "/history-events"):
		s.historyEvents(w, r, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v2/datapoints/"), "/history-events"))
	case strings.HasPrefix(r.URL.Path, "/api/v2/datapoints/") && s.relations && s.datapointRelation(w, r):
	case strings.HasPrefix(r.URL.Path, "/api/v2/datapoints/"):
		s.detail(w, strings.TrimPrefix(r.URL.Path, "/api/v2/datapoints/"))
	case s.structureRoute(w, r):
	default:
		writeJSON(w, http.StatusNotFound, "application/vnd.api+json", errorBody(404, "Not Found", "no such route "+r.URL.Path))
	}
}

func (s *Server) nextStep(route string) (Step, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, key := range []string{route, "*"} {
		if q := s.queue[key]; len(q) > 0 {
			s.queue[key] = q[1:]
			return q[0], true
		}
		if step, ok := s.always[key]; ok {
			return step, true
		}
	}
	return Step{}, false
}

// authorize is called with s.mu held.
func (s *Server) authorize(r *http.Request, route string) bool {
	if route == tokenRoute {
		id, secret, ok := r.BasicAuth()
		return ok && id == ClientID && secret == ClientSecret
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false
	}
	expiry, ok := s.tokens[token]
	return ok && time.Now().Before(expiry)
}

func (s *Server) token(w http.ResponseWriter, r *http.Request, rec Request) {
	if !rec.Authorized {
		w.Header().Set("WWW-Authenticate", `Basic realm="KNX IoT Authorization Server"`)
		writeJSON(w, http.StatusUnauthorized, "application/json", `{"error":"invalid_client","error_description":"Client authentication failed"}`)
		return
	}
	if rec.Form.Get("grant_type") != "client_credentials" {
		writeJSON(w, http.StatusBadRequest, "application/json", `{"error":"unsupported_grant_type"}`)
		return
	}
	if scope := rec.Form.Get("scope"); scope != "read" {
		body, _ := json.Marshal(map[string]string{
			"error": "invalid_scope", "error_description": "Requested scope is not allowed: " + scope,
		})
		writeJSON(w, http.StatusBadRequest, "application/json", string(body))
		return
	}

	s.mu.Lock()
	s.issued++
	token := "at-" + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("fake-token-%d", s.issued)))
	s.tokens[token] = time.Now().Add(time.Duration(s.tokenTTL) * time.Second)
	ttl := s.tokenTTL
	s.mu.Unlock()

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, "application/json",
		fmt.Sprintf(`{"access_token":%q,"token_type":"Bearer","expires_in":%d,"scope":"read"}`, token, ttl))
}

func (s *Server) health(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, "application/json", `{
  "status": "degraded",
  "timestamp": "2026-12-18T07:30:00.000Z",
  "version": "2026.12.18",
  "checks": [
    { "name": "database", "status": "ok",    "detail": "connected" },
    { "name": "knx",      "status": "error", "detail": "tunnel disconnected since 2026-12-18T07:12:04.000Z" },
    { "name": "semantic", "status": "ok",    "detail": "loaded" }
  ]
}`)
}

// stats answers with plausible numbers relative to the current time: the
// oldest event is 40 days old, the newest 5 minutes.
func (s *Server) stats(w http.ResponseWriter) {
	s.mu.Lock()
	n := len(s.datapoints)
	states := 0
	for _, dp := range s.datapoints {
		if meta, _ := dp["meta"].(map[string]any); meta["hasCurrentState"] == true {
			states++
		}
	}
	s.mu.Unlock()
	now := time.Now().UTC()
	body, _ := json.Marshal(map[string]any{
		"timestampISO": now.Format(time.RFC3339Nano),
		"counts":       map[string]int{"events": 48210, "states": states, "datapointMappings": n, "semanticResources": 2 * n},
		"eventRange": map[string]string{
			"firstEventISO": now.Add(-40 * 24 * time.Hour).Format(time.RFC3339Nano),
			"lastEventISO":  now.Add(-5 * time.Minute).Format(time.RFC3339Nano),
		},
		"database": map[string]string{"size": "128 MB"},
	})
	writeJSON(w, http.StatusOK, "application/json", string(body))
}

// eventStats has a bucket for every hour of the period except each fifth
// hour of the day, which stays empty like a quiet hour on the real gateway;
// newest hour first.
func (s *Server) eventStats(w http.ResponseWriter, r *http.Request) {
	hours := intParam(r, "hours", 24, 1, 8760)
	now := time.Now().UTC()
	since := now.Add(-time.Duration(hours) * time.Hour)
	var hourly []map[string]any
	total := 0
	for hour := now.Truncate(time.Hour); hour.Add(time.Hour).After(since); hour = hour.Add(-time.Hour) {
		if hour.Hour()%5 == 0 {
			continue
		}
		count := 10 + hour.Hour()
		total += count
		hourly = append(hourly, map[string]any{"hourISO": hour.Format(time.RFC3339Nano), "count": count})
	}
	if hourly == nil {
		hourly = []map[string]any{}
	}

	// fields as in gateway #110: the parts to compute; without summary the
	// total is the sum of the hours and the unique_* counts are left out.
	fields := map[string]bool{"summary": true, "hourly": true, "byType": true}
	if raw, ok := r.URL.Query()["fields"]; ok {
		fields = map[string]bool{}
		for _, value := range strings.Split(strings.Join(raw, ","), ",") {
			if value != "summary" && value != "hourly" && value != "byType" {
				writeJSON(w, http.StatusBadRequest, "application/json", errorBody(400, "Bad Request", "Unknown fields value"))
				return
			}
			fields[value] = true
		}
	}
	out := map[string]any{"period": map[string]any{"hours": hours, "sinceISO": since.Format(time.RFC3339Nano)}}
	switch {
	case fields["summary"]:
		out["summary"] = map[string]int{"total_events": total, "unique_gas": 3, "unique_sources": 2, "unique_datapoints": 3}
	case fields["hourly"]:
		out["summary"] = map[string]int{"total_events": total}
	}
	if fields["hourly"] {
		out["hourly"] = hourly
	}
	if fields["byType"] {
		out["byType"] = []map[string]any{{"event_type": "GroupValue_Write", "count": strconv.Itoa(total)}}
	}
	body, _ := json.Marshal(out)
	writeJSON(w, http.StatusOK, "application/json", string(body))
}

// topActive lists the first datapoints of the fixture, the busiest first.
func (s *Server) topActive(w http.ResponseWriter, r *http.Request) {
	limit := intParam(r, "limit", 20, 1, 1000)
	s.mu.Lock()
	var rows []map[string]any
	for i, dp := range s.datapoints {
		if i >= limit {
			break
		}
		attrs, _ := dp["attributes"].(map[string]any)
		meta, _ := dp["meta"].(map[string]any)
		// The datapoint's own value; null without a current state.
		var value any
		if meta["hasCurrentState"] == true {
			value = attrs["value"]
		}
		rows = append(rows, map[string]any{
			"id": dp["id"], "ga": meta["ga"], "datapointId": meta["datapointId"],
			"eventCount": max(900-100*i, 1), "datapointName": attrs["title"], "currentValue": value,
		})
	}
	s.mu.Unlock()
	if rows == nil {
		rows = []map[string]any{}
	}
	body, _ := json.Marshal(map[string]any{"datapoints": rows})
	writeJSON(w, http.StatusOK, "application/json", string(body))
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	number := intParam(r, "page[number]", 0, 0, 1<<20)
	size := intParam(r, "page[size]", 100, 1, 1000)

	s.mu.Lock()
	total := len(s.datapoints)
	from := min(number*size, total)
	to := min(from+size, total)
	page := append([]map[string]any(nil), s.datapoints[from:to]...)
	s.mu.Unlock()

	body, _ := json.Marshal(map[string]any{
		"meta": map[string]any{"collection": map[string]int{"number": number, "size": size, "total": total}},
		"data": page,
	})
	writeJSON(w, http.StatusOK, "application/vnd.api+json", string(body))
}

func (s *Server) detail(w http.ResponseWriter, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, dp := range s.datapoints {
		if dp["id"] == id {
			body, _ := json.Marshal(map[string]any{"data": dp})
			writeJSON(w, http.StatusOK, "application/vnd.api+json", string(body))
			return
		}
	}
	writeJSON(w, http.StatusNotFound, "application/vnd.api+json", errorBody(404, "Not Found", "Datapoint "+id+" not found"))
}

func intParam(r *http.Request, name string, fallback, lo, hi int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return fallback
	}
	return min(max(n, lo), hi)
}

func writeStep(w http.ResponseWriter, step Step) {
	contentType := "application/vnd.api+json"
	if ct, ok := step.Header["Content-Type"]; ok {
		contentType = ct
	}
	for k, v := range step.Header {
		if k != "Content-Type" {
			w.Header().Set(k, v)
		}
	}
	body := step.Body
	if body == "" && !step.Exact {
		// Like the real gateway, which puts error.message into the detail.
		body = errorBody(step.Status, http.StatusText(step.Status),
			"SQLITE_ERROR: no such table: knx_events at /srv/gateway/src/db/event-store.js:88")
	}
	writeJSON(w, step.Status, contentType, body)
}

func writeJSON(w http.ResponseWriter, status int, contentType, body string) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func errorBody(status int, title, detail string) string {
	body, _ := json.Marshal(map[string]any{"errors": []map[string]string{{
		"title": title, "status": strconv.Itoa(status), "detail": detail,
	}}})
	return string(body)
}

func buildDatapoints(n int) []map[string]any {
	var templates []map[string]any
	if err := json.Unmarshal(datapointFixture, &templates); err != nil {
		panic("gatewaytest: bad fixture: " + err.Error())
	}
	if n <= 0 || n == len(templates) {
		return templates
	}
	if n < len(templates) {
		return templates[:n]
	}

	out := templates
	for i := len(templates); i < n; i++ {
		var clone map[string]any
		raw, _ := json.Marshal(templates[i%len(templates)])
		_ = json.Unmarshal(raw, &clone)

		id := fmt.Sprintf("%08x-0000-4000-8000-%012x", i+1, i+1)
		attrs := clone["attributes"].(map[string]any)
		meta := clone["meta"].(map[string]any)
		attrs["title"] = fmt.Sprintf("%v %d", attrs["title"], i+1)
		attrs["knx:groupAddress"] = i + 1
		meta["datapointId"] = fmt.Sprintf("GA-%d", i+1)
		meta["ga"] = fmt.Sprintf("%d/%d/%d", (i+1)/2048, (i+1)%2048/256, (i+1)%256)
		clone["id"] = id
		if rels, ok := clone["relationships"].(map[string]any); ok {
			for name, collection := range map[string]string{"datapointFunctions": "functions", "datapointDevice": "devices"} {
				if rel, ok := rels[name].(map[string]any); ok {
					rel["links"] = map[string]any{"related": "/" + collection + "?datapointId=" + id}
				}
			}
		}
		out = append(out, clone)
	}
	return out
}
