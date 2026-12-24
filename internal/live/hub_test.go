// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

// idSet is a datapoint set that a test can change.
type idSet struct {
	mu  sync.Mutex
	ids []string
}

func (s *idSet) get(context.Context) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ids)
}

func (s *idSet) set(ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ids = ids
}

func newHub(t *testing.T, fake *gatewaytest.Server, ids *idSet, tweak func(*HubConfig)) *Hub {
	t.Helper()
	_, gw := newGatewayFor(t, fake)
	cfg := HubConfig{
		Gateway:      gw,
		IDs:          ids.get,
		Grace:        150 * time.Millisecond,
		MinBackoff:   10 * time.Millisecond,
		MaxBackoff:   40 * time.Millisecond,
		RefreshEvery: 20 * time.Millisecond,
		EmptyRetry:   20 * time.Millisecond,
	}
	if tweak != nil {
		tweak(&cfg)
	}
	h := NewHub(cfg)
	t.Cleanup(h.Close)
	return h
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// nextItem returns the next item of kind, skipping others.
func nextItem(t *testing.T, s *Subscription, kind ItemKind) Item {
	t.Helper()
	for {
		item, err := s.Next(ctx(t))
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if item.Kind == kind {
			return item
		}
	}
}

func nextState(t *testing.T, s *Subscription, kind StateKind) State {
	t.Helper()
	for {
		item := nextItem(t, s, ItemState)
		if item.State.Kind == kind {
			return item.State
		}
	}
}

func TestHubSharesOneConnection(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(8))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)

	var subs []*Subscription
	for range 5 {
		s := h.Subscribe()
		defer s.Close()
		subs = append(subs, s)
	}
	for _, s := range subs {
		nextState(t, s, StateConnected)
	}
	if n := fake.WebSocketClients(); n != 1 {
		t.Fatalf("gateway connections = %d, want 1 for 5 pages", n)
	}
	if got := fake.WebSocketSubscriptions(); !slices.Equal(got, sorted(ids.get(nil))) {
		t.Fatalf("subscribed = %v, want all datapoints", got)
	}
	if got := fake.WebSocketActions(); !slices.Equal(got, []string{"subscribe"}) {
		t.Errorf("actions = %v, want only subscribe", got)
	}

	fake.Emit(ids.get(nil)[2], "21.5")
	for i, s := range subs {
		e := nextItem(t, s, ItemEvent)
		if e.Event.ID != ids.get(nil)[2] || e.Received.IsZero() {
			t.Errorf("subscription %d got %+v", i, e)
		}
	}
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

func TestHubClosesAfterGraceAndKeepsDuringIt(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(3))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)

	first := h.Subscribe()
	nextState(t, first, StateConnected)
	first.Close()

	// A page that opens within the grace period reuses the connection.
	time.Sleep(50 * time.Millisecond)
	second := h.Subscribe()
	nextState(t, second, StateConnected)
	time.Sleep(200 * time.Millisecond)
	if n := fake.WebSocketClients(); n != 1 {
		t.Fatalf("connections = %d during the grace period and after a new page, want 1", n)
	}
	if n := fake.Count("GET /messaging/ws"); n != 1 {
		t.Errorf("upgrade requests = %d, want 1", n)
	}

	second.Close()
	waitFor(t, "the connection to close", func() bool { return fake.WebSocketClients() == 0 })
	if h.State().Kind != 0 || h.Subscriptions() != 0 {
		t.Errorf("idle hub: state %+v, subscriptions %d", h.State(), h.Subscriptions())
	}

	// The next page starts it again.
	third := h.Subscribe()
	defer third.Close()
	nextState(t, third, StateConnected)
	if n := fake.Count("GET /messaging/ws"); n != 2 {
		t.Errorf("upgrade requests = %d, want 2", n)
	}
}

func TestHubSubscribesAgainWhenTheSetGrows(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(6))
	all := fake.DatapointIDs()
	ids := &idSet{ids: all[:2]}
	h := newHub(t, fake, ids, nil)
	s := h.Subscribe()
	defer s.Close()
	nextState(t, s, StateConnected)
	waitFor(t, "2 subscriptions", func() bool { return len(fake.WebSocketSubscriptions()) == 2 })

	ids.set(all[:5])
	waitFor(t, "5 subscriptions", func() bool { return len(fake.WebSocketSubscriptions()) == 5 })
	fake.Emit(all[4], "1")
	if e := nextItem(t, s, ItemEvent); e.Event.ID != all[4] {
		t.Errorf("event for %s, want %s", e.Event.ID, all[4])
	}
}

func TestHubWaitsForTheDatapoints(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(3))
	ids := &idSet{}
	h := newHub(t, fake, ids, nil)
	s := h.Subscribe()
	defer s.Close()
	waitFor(t, "the connection", func() bool { return fake.WebSocketClients() == 1 })
	waitFor(t, "the reason", func() bool { return h.State().Reason != "" })
	time.Sleep(60 * time.Millisecond)
	if st := h.State(); st.Kind != StateConnecting {
		t.Fatalf("state without datapoints = %+v, want connecting", st)
	}
	if n := len(fake.WebSocketSubscriptions()); n != 0 {
		t.Fatalf("subscriptions = %d without datapoints", n)
	}
	ids.set(fake.DatapointIDs())
	if st := nextState(t, s, StateConnected); st.Reason != "" {
		t.Errorf("live with the reason %q", st.Reason)
	}
	waitFor(t, "the subscriptions", func() bool { return len(fake.WebSocketSubscriptions()) == 3 })
}

func TestHubReconnectsAndMarksTheGap(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(3))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, func(c *HubConfig) { c.MinBackoff, c.MaxBackoff = 50*time.Millisecond, 100*time.Millisecond })
	s := h.Subscribe()
	defer s.Close()
	live := nextState(t, s, StateConnected)

	fake.CloseWebSockets(1011, "test")
	if re := nextState(t, s, StateReconnecting); re.Reason == "" {
		t.Error("reconnecting state has no reason")
	}
	back := nextState(t, s, StateConnected)
	if back.Since.Before(live.Since) {
		t.Errorf("live since %v is before %v", back.Since, live.Since)
	}
	gap := nextItem(t, s, ItemGap)
	if gap.From.IsZero() || !gap.To.After(gap.From) {
		t.Errorf("gap = %v to %v", gap.From, gap.To)
	}
	waitFor(t, "the subscriptions again", func() bool { return len(fake.WebSocketSubscriptions()) == 3 })

	fake.Emit(ids.get(nil)[0], "1")
	nextItem(t, s, ItemEvent)
	if n := fake.WebSocketClients(); n != 1 {
		t.Errorf("connections = %d, want 1", n)
	}
}

func TestHubReconnectsAtOnceForAnExpiredToken(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(3))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, func(c *HubConfig) { c.MinBackoff, c.MaxBackoff = 2*time.Second, 2*time.Second })
	s := h.Subscribe()
	defer s.Close()
	nextState(t, s, StateConnected)

	fake.CloseWebSockets(CloseTokenExpired, "token expired")
	waitFor(t, "the second connection", func() bool { return fake.Count("GET /messaging/ws") == 2 })
	waitFor(t, "the subscriptions again", func() bool { return len(fake.WebSocketSubscriptions()) == 3 })
	fake.Emit(ids.get(nil)[0], "1")
	nextItem(t, s, ItemEvent)
}

func TestHubGapStartsAtThePageForALatecomer(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)
	early := h.Subscribe()
	defer early.Close()
	nextState(t, early, StateConnected)

	// The gateway refuses the next connections for a while.
	fake.Script("GET /messaging/ws", gatewaytest.Respond(503), gatewaytest.Respond(503), gatewaytest.Respond(503))
	fake.CloseWebSockets(1011, "test")
	nextState(t, early, StateReconnecting)
	time.Sleep(20 * time.Millisecond)
	late := h.Subscribe()
	defer late.Close()
	opened := time.Now()
	nextState(t, late, StateConnected)

	gap := nextItem(t, late, ItemGap)
	if gap.From.Before(opened.Add(-time.Second)) || gap.From.After(gap.To) {
		t.Errorf("late page's gap starts at %v, page opened %v", gap.From, opened)
	}
	if got := nextItem(t, early, ItemGap); !got.From.Before(gap.From) {
		t.Errorf("early page's gap starts at %v, not before the late page's %v", got.From, gap.From)
	}
}

func TestHubRetriesWithBackoffAfterServerErrors(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	fake.Script("GET /messaging/ws", gatewaytest.Respond(503), gatewaytest.Respond(503), gatewaytest.Respond(429))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)
	s := h.Subscribe()
	defer s.Close()

	re := nextState(t, s, StateReconnecting)
	if re.Reason == "" {
		t.Error("no reason for the retry")
	}
	nextState(t, s, StateConnected)
	if n := fake.Count("GET /messaging/ws"); n != 4 {
		t.Errorf("upgrade requests = %d, want 4", n)
	}
	// No gap: there was never a connection to lose.
	fake.Emit(ids.get(nil)[0], "1")
	for {
		item, err := s.Next(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		if item.Kind == ItemGap {
			t.Fatalf("gap before the first connection: %+v", item)
		}
		if item.Kind == ItemEvent {
			break
		}
	}
}

func TestHubDoesNotRetryAPermanentRefusal(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2), gatewaytest.WithManageOnlyWebSocket())
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)
	s := h.Subscribe()
	defer s.Close()

	st := nextState(t, s, StateUnavailable)
	if st.Reason == "" {
		t.Error("no reason for the refusal")
	}
	time.Sleep(200 * time.Millisecond)
	if n := fake.Count("GET /messaging/ws"); n != 1 {
		t.Fatalf("upgrade requests = %d, want 1: a refusal is not retried", n)
	}

	// A second page sees the state at once and does not start another try.
	other := h.Subscribe()
	defer other.Close()
	if item := nextItem(t, other, ItemState); item.State.Kind != StateUnavailable {
		t.Errorf("state for a new page = %+v", item.State)
	}
	if n := fake.Count("GET /messaging/ws"); n != 1 {
		t.Errorf("upgrade requests = %d after a second page, want 1", n)
	}

	// A page gets only the latest state, so "connecting" may be gone before it is
	// read. The new Since shows that it was there: a state keeps its Since as long
	// as its kind does not change.
	h.Retry()
	if again := nextState(t, s, StateUnavailable); !again.Since.After(st.Since) {
		t.Errorf("Since after Retry = %v, want later than %v", again.Since, st.Since)
	}
	if n := fake.Count("GET /messaging/ws"); n != 2 {
		t.Errorf("upgrade requests = %d after Retry, want 2", n)
	}
}

func TestHubRetryOnlyAfterARefusal(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)
	h.Retry()
	s := h.Subscribe()
	defer s.Close()
	nextState(t, s, StateConnected)
	h.Retry()
	time.Sleep(50 * time.Millisecond)
	if n := fake.Count("GET /messaging/ws"); n != 1 {
		t.Errorf("upgrade requests = %d, want 1", n)
	}
}

func TestHubRefusalAfterTheUpgradeWhenTheScopeIsMissing(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)
	fake.Script("GET /messaging/ws", gatewaytest.Respond(403))
	s := h.Subscribe()
	defer s.Close()
	nextState(t, s, StateUnavailable)
}

func TestHubSkipsForASlowSubscriberOnly(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, func(c *HubConfig) { c.QueueSize = 10 })
	slow := h.Subscribe()
	defer slow.Close()
	fast := h.Subscribe()
	defer fast.Close()
	nextState(t, fast, StateConnected)
	waitFor(t, "the subscription", func() bool { return len(fake.WebSocketSubscriptions()) == 2 })

	// The fast subscriber keeps up with each batch, the slow one never reads.
	const batch, batches = 10, 3
	total := batch * batches
	got := make(chan struct{}, total)
	go func() {
		for {
			item, err := fast.Next(context.Background())
			if err != nil {
				return
			}
			if item.Kind == ItemEvent {
				got <- struct{}{}
			}
		}
	}()
	for range batches {
		for range batch {
			fake.Emit(ids.get(nil)[0], "1")
		}
		for range batch {
			select {
			case <-got:
			case <-time.After(5 * time.Second):
				t.Fatal("the fast subscriber lost events")
			}
		}
	}

	// The hub may pass the last event to the fast subscriber first. It holds its
	// lock until every subscriber has the event, so State waits for the slow one.
	h.State()

	// The state item is delivered first and does not count against the queue.
	nextItem(t, slow, ItemState)
	events, skipped := 0, 0
	for skipped == 0 {
		item, err := slow.Next(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		switch item.Kind {
		case ItemEvent:
			events++
		case ItemSkipped:
			skipped = item.Skipped
		}
	}
	if events != batch || events+skipped != total {
		t.Errorf("slow subscriber: %d events and %d skipped, want %d events and %d together", events, skipped, batch, total)
	}
}

func TestHubCloseEndsSubscriptions(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)
	s := h.Subscribe()
	nextState(t, s, StateConnected)

	h.Close()
	waitFor(t, "the connection to close", func() bool { return fake.WebSocketClients() == 0 })
	for {
		_, err := s.Next(ctx(t))
		if err == ErrSubscriptionClosed {
			break
		}
		if err != nil {
			t.Fatalf("Next after Close: %v", err)
		}
	}
	s.Close()
}

// A gateway that accepts the connection but never answers a subscribe: the
// state says what is missing instead of "connecting" alone.
func TestHubSaysThatTheGatewayDoesNotConfirm(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2), gatewaytest.WithSilentWebSocket())
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, func(c *HubConfig) { c.AnswerWait = 30 * time.Millisecond })
	s := h.Subscribe()
	defer s.Close()
	waitFor(t, "the reason", func() bool { return h.State().Reason != "" })
	if st := h.State(); st.Kind != StateConnecting || st.Reason != "Waiting for the gateway to confirm the subscription." {
		t.Errorf("state = %+v", st)
	}
}

// eventAfterGap fails unless a gap comes before the next event.
func eventAfterGap(t *testing.T, s *Subscription) Item {
	t.Helper()
	var gap Item
	for {
		item, err := s.Next(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		switch item.Kind {
		case ItemGap:
			gap = item
		case ItemEvent:
			if gap.Kind == 0 {
				t.Fatal("event after the interruption without a gap")
			}
			return gap
		}
	}
}

func TestHubMarksTheGapAcrossARefusalAndRetry(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)
	s := h.Subscribe()
	defer s.Close()
	nextState(t, s, StateConnected)

	fake.Script("GET /messaging/ws", gatewaytest.Respond(404))
	fake.CloseWebSockets(1011, "test")
	refused := nextState(t, s, StateUnavailable)
	h.Retry()
	waitFor(t, "the subscriptions again", func() bool { return len(fake.WebSocketSubscriptions()) == 2 })
	fake.Emit(ids.get(nil)[0], "1")
	if gap := eventAfterGap(t, s); gap.From.After(refused.Since) {
		t.Errorf("gap starts at %v, after the refusal at %v", gap.From, refused.Since)
	}
}

// A page that is the first again after a refusal saw no earlier connection.
func TestHubNewFirstPageAfterARefusalHasNoGap(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, func(c *HubConfig) { c.Grace = time.Minute })
	s := h.Subscribe()
	nextState(t, s, StateConnected)
	fake.Script("GET /messaging/ws", gatewaytest.Respond(404))
	fake.CloseWebSockets(1011, "test")
	nextState(t, s, StateUnavailable)
	s.Close()

	s = h.Subscribe()
	defer s.Close()
	waitFor(t, "the subscriptions again", func() bool { return len(fake.WebSocketSubscriptions()) == 2 })
	fake.Emit(ids.get(nil)[0], "1")
	for {
		item, err := s.Next(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		if item.Kind == ItemGap {
			t.Fatalf("gap for a new page: %+v", item)
		}
		if item.Kind == ItemEvent {
			return
		}
	}
}

func TestHubGapOfASilentConnectionStartsAtTheLastMessage(t *testing.T) {
	const idle = 600 * time.Millisecond
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, func(c *HubConfig) { c.IdleTimeout, c.RefreshEvery = idle, time.Hour })
	s := h.Subscribe()
	defer s.Close()
	live := nextState(t, s, StateConnected)

	gap := nextItem(t, s, ItemGap)
	if d := gap.From.Sub(live.Since).Abs(); d > idle/2 {
		t.Errorf("gap starts %v after the last message, want about 0", d)
	}
	if d := gap.To.Sub(gap.From); d < idle*9/10 {
		t.Errorf("gap lasts %v, want at least the idle timeout", d)
	}
}

func TestHubDoesNotHammerWhenEveryTokenIsRejected(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, func(c *HubConfig) { c.MinBackoff, c.MaxBackoff = 200*time.Millisecond, time.Minute })
	s := h.Subscribe()
	defer s.Close()

	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		fake.CloseWebSockets(CloseTokenExpired, "token expired")
	}
	// The first, one at once, then after 200 ms and 400 ms more.
	if n := fake.Count("GET /messaging/ws"); n < 2 || n > 4 {
		t.Errorf("upgrade requests in 1 s = %d, want 2 to 4", n)
	}
}

func TestHubKeepsTheBeginOfAStateOverFailedAttempts(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(2))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, nil)
	s := h.Subscribe()
	defer s.Close()
	nextState(t, s, StateConnected)

	fake.Script("GET /messaging/ws", gatewaytest.Respond(503), gatewaytest.Respond(503), gatewaytest.Respond(503))
	fake.CloseWebSockets(1011, "test")
	since := nextState(t, s, StateReconnecting).Since
	for {
		st := nextItem(t, s, ItemState).State
		if st.Kind == StateConnected {
			return
		}
		if !st.Since.Equal(since) {
			t.Fatalf("reconnecting since %v, was %v", st.Since, since)
		}
	}
}

func TestHubSubscribesAgainAfterAnError(t *testing.T) {
	fake := gatewaytest.New(t, gatewaytest.WithDatapoints(3))
	ids := &idSet{ids: fake.DatapointIDs()}
	h := newHub(t, fake, ids, func(c *HubConfig) { c.RefreshEvery = time.Hour })
	s := h.Subscribe()
	defer s.Close()
	nextState(t, s, StateConnected)

	fake.EmitRaw(`{"type":"error","errors":[{"status":"500"}]}`)
	waitFor(t, "a second subscribe", func() bool { return len(fake.WebSocketActions()) == 2 })
	if n := fake.Count("GET /messaging/ws"); n != 1 {
		t.Errorf("upgrade requests = %d, want 1: the connection stays open", n)
	}
	if st := h.State(); st.Kind != StateConnected {
		t.Errorf("state = %+v, want connected", st)
	}
}

func TestSubscriptionReportsSkippedEventsBeforeTheGap(t *testing.T) {
	s := &Subscription{cap: 2, notify: make(chan struct{}, 1), done: make(chan struct{})}
	for range 5 {
		s.push(Item{Kind: ItemEvent})
	}
	s.push(Item{Kind: ItemGap})
	var got []ItemKind
	for range 4 {
		item, err := s.Next(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, item.Kind)
	}
	if want := []ItemKind{ItemEvent, ItemEvent, ItemSkipped, ItemGap}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}
