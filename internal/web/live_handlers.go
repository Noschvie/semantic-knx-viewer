// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/auth"
	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/live"
)

// LiveUpdates is the one gateway connection behind all Live pages; *live.Hub
// implements it.
type LiveUpdates interface {
	Subscribe() *live.Subscription
	Retry()
}

const (
	liveEventsPath = "/live/events"
	// liveBeat is how often the stream sends a heartbeat, checks the session
	// and looks at the datapoint list again. The page takes three missed
	// heartbeats for a lost connection (app.js).
	liveBeat = 15 * time.Second
	// liveWriteTimeout ends the stream of a browser that no longer reads. The
	// server's own WriteTimeout is for whole answers and does not fit here.
	liveWriteTimeout = 10 * time.Second
	// liveSessionCheck is how often at most the session is checked while
	// events arrive.
	liveSessionCheck = time.Second
	// liveNamesRetry is how soon the datapoint list is asked again while it is
	// not known or misses an ID.
	liveNamesRetry = 5 * time.Second
	// liveMaxGap bounds the interruption a page can ask to be marked.
	liveMaxGap = 31 * 24 * time.Hour
)

func (h *handler) live(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	meta := h.meta(r, "Live", "live")
	meta.Status = h.Dashboard.Status(ctx, false)
	h.render(w, r, LivePage(meta, LiveView{
		Query:      datapoints.NormalizeQuery(r.URL.Query().Get("q")),
		Configured: h.Live != nil,
	}))
}

// liveRetry asks the gateway again after it refused the live updates.
func (h *handler) liveRetry(w http.ResponseWriter, _ *http.Request) {
	if h.Live != nil {
		h.Live.Retry()
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// liveEvents is the stream of a Live page (Server-Sent Events). "since" is the
// time in Unix milliseconds from which the page missed events, because its tab
// was hidden or its stream broke; the stream then marks the gap.
func (h *handler) liveEvents(w http.ResponseWriter, r *http.Request) {
	if h.Live == nil {
		http.Error(w, "No gateway is configured", http.StatusServiceUnavailable)
		return
	}
	s := &liveStream{h: h, r: r, w: w, rc: http.NewResponseController(w), opened: h.Now()}
	s.missedFrom = parseSince(r.URL.Query(), s.opened)
	sub := h.Live.Subscribe()
	defer sub.Close()

	// The server's ReadTimeout would end the request while it is running.
	_ = s.rc.SetReadDeadline(time.Time{})
	header := w.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Accel-Buffering", "no") // nginx must not hold events back
	w.WriteHeader(http.StatusOK)

	if err := s.run(r.Context(), sub); err != nil && r.Context().Err() == nil {
		h.Logger.Debug("live stream ended", "error", err)
	}
}

// parseSince reads the begin of an interruption; anything implausible means
// none.
func parseSince(values url.Values, now time.Time) time.Time {
	ms, err := strconv.ParseInt(values.Get("since"), 10, 64)
	if err != nil || ms <= 0 {
		return time.Time{}
	}
	since := time.UnixMilli(ms)
	if !since.Before(now) || now.Sub(since) > liveMaxGap {
		return time.Time{}
	}
	return since
}

// liveStream is one open stream.
type liveStream struct {
	h  *handler
	r  *http.Request
	w  http.ResponseWriter
	rc *http.ResponseController

	opened time.Time
	// missedFrom is the begin of an interruption of this page that is not
	// marked yet; markedTo the end of the last one that is.
	missedFrom, markedTo time.Time

	checked time.Time // last check of the session
	names   liveNames
	dpts    string // the DPT list sent last, as JSON
}

var errLiveSession = errors.New("the session has ended")

func (s *liveStream) run(ctx context.Context, sub *live.Subscription) error {
	s.checked = time.Now()
	next := time.Now() // the first beat tells the page the time and the DPTs
	first := true
	for {
		wait, cancel := context.WithDeadline(ctx, next)
		item, err := sub.Next(wait)
		cancel()
		switch {
		case err == nil:
			if err := s.checkSession(liveSessionCheck); err != nil {
				return err
			}
			if err := s.item(ctx, item); err != nil {
				return err
			}
		case ctx.Err() != nil:
			return ctx.Err()
		case !errors.Is(err, context.DeadlineExceeded):
			return err // the hub was closed: the viewer stops
		}
		if time.Now().Before(next) {
			continue
		}
		if !first {
			if err := s.checkSession(0); err != nil {
				return err
			}
		}
		first = false
		if err := s.beat(ctx); err != nil {
			return err
		}
		next = time.Now().Add(liveBeat)
		if !s.names.known() {
			next = time.Now().Add(liveNamesRetry)
		}
	}
}

// checkSession ends the stream when the user signed out or the session
// expired. The stream itself never renews the session (requireSession).
func (s *liveStream) checkSession(minAge time.Duration) error {
	if !s.h.authEnabled() || time.Since(s.checked) < minAge {
		return nil
	}
	s.checked = time.Now()
	if session := s.h.Auth.Session(s.r); session != nil && session.Authorized {
		return nil
	}
	_ = s.send("ended", struct{}{})
	return errLiveSession
}

func (s *liveStream) beat(ctx context.Context) error {
	if err := s.send("ping", livePing{Now: s.h.Now().UnixMilli()}); err != nil {
		return err
	}
	s.names.refresh(ctx, s.h.Datapoints, 0)
	if !s.names.known() {
		return nil
	}
	list := s.names.dpts()
	encoded, err := json.Marshal(list)
	if err != nil || string(encoded) == s.dpts {
		return err
	}
	s.dpts = string(encoded)
	return s.send("dpts", list)
}

func (s *liveStream) item(ctx context.Context, item live.Item) error {
	loc := s.h.Location
	switch item.Kind {
	case live.ItemState:
		if err := s.send("state", newLiveState(item.State, loc)); err != nil {
			return err
		}
		if item.State.Kind == live.StateConnected && !s.missedFrom.IsZero() {
			from, to := s.missedFrom, s.opened
			if item.State.Since.After(to) {
				to = item.State.Since
			}
			s.missedFrom, s.markedTo = time.Time{}, to
			return s.send("marker", newLiveGap(from, to, loc))
		}
	case live.ItemGap:
		// The hub marks its part of an interruption that was just marked.
		if item.To.After(s.markedTo) {
			return s.send("marker", newLiveGap(item.From, item.To, loc))
		}
	case live.ItemSkipped:
		return s.send("marker", liveMarker{Text: plural(item.Skipped, "event") + " skipped"})
	case live.ItemEvent:
		dp, ok := s.names.lookup(item.Event.ID)
		if !ok {
			s.names.refresh(ctx, s.h.Datapoints, liveNamesRetry)
			dp, ok = s.names.lookup(item.Event.ID)
		}
		change := newLiveChange(item, dp, ok, s.names.complete(), loc, s.h.Now())
		if ok {
			change.Href = string(datapointURL(ctx, dp.ID))
		}
		return s.send("change", change)
	}
	return nil
}

// send writes one event. JSON has no line breaks, so one data line holds it.
func (s *liveStream) send(event string, data any) error {
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_ = s.rc.SetWriteDeadline(time.Now().Add(liveWriteTimeout))
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, encoded); err != nil {
		return err
	}
	return s.rc.Flush()
}

// pollRequest marks the request of a stream as one that is not the user's
// activity: a page that is left open must not keep the session alive.
func pollRequest(r *http.Request) {
	if r.URL.Path == liveEventsPath {
		r.Header.Set(auth.PollHeader, "1")
	}
}
