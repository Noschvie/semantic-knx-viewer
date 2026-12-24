// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	defaultGrace        = 30 * time.Second
	defaultMinBackoff   = time.Second
	defaultMaxBackoff   = 30 * time.Second
	defaultRefreshEvery = 30 * time.Second
	defaultEmptyRetry   = 2 * time.Second
	defaultQueueSize    = 1000
	defaultAnswerWait   = 5 * time.Second
)

// HubConfig configures a Hub.
type HubConfig struct {
	// Gateway is the gateway client; required.
	Gateway *gateway.Client
	// IDs returns the resource IDs of all datapoints to subscribe to, usually
	// from the cached datapoint set. An empty list means the set is not
	// known yet.
	IDs func(ctx context.Context) []string
	// Grace is how long the connection stays open after the last page has
	// gone, default 30s.
	Grace time.Duration
	// MinBackoff and MaxBackoff bound the delay between reconnects, which
	// doubles from the first to the second; default 1s and 30s.
	MinBackoff, MaxBackoff time.Duration
	// RefreshEvery is how often IDs is asked for datapoints that are new,
	// default 30s; EmptyRetry how soon again while it returns none, and after
	// the gateway answered a subscribe with an error (then doubling up to
	// RefreshEvery), default 2s.
	RefreshEvery, EmptyRetry time.Duration
	// AnswerWait is how long the gateway may take to confirm the subscription
	// before the state says that this is what is missing, default 5s.
	AnswerWait time.Duration
	// QueueSize is how many events a subscription holds for a reader that
	// is slow, default 1000; more are counted and dropped.
	QueueSize int
	// DialTimeout and IdleTimeout are those of Dial.
	DialTimeout, IdleTimeout time.Duration
	Logger                   *slog.Logger
	// Now is the clock; time.Now if nil.
	Now func() time.Time
}

// StateKind is the state of the connection to the gateway.
type StateKind int

const (
	// StateConnecting: the first connection is being made, or it is open and
	// no datapoint is subscribed yet.
	StateConnecting StateKind = iota + 1
	// StateConnected: the connection is open and the datapoints are subscribed.
	StateConnected
	// StateReconnecting: the connection was lost or could not be made, and
	// the hub tries again.
	StateReconnecting
	// StateUnavailable: the gateway does not allow the live updates; the hub
	// does not try again until Retry is called or a page is opened anew.
	StateUnavailable
)

// State is what a page shows about the connection.
type State struct {
	Kind StateKind
	// Since is when the state began; for StateConnected "live since".
	Since time.Time
	// Reason is a text that is safe to show, for StateReconnecting and
	// StateUnavailable, and while the hub waits for the datapoint list or for
	// the gateway to confirm the subscription.
	Reason string
	// LostAt is when the changes stopped arriving, for StateReconnecting and
	// StateUnavailable after a connection that was live; else zero.
	LostAt time.Time
}

// ItemKind is the kind of an Item.
type ItemKind int

const (
	// ItemState: the connection state changed.
	ItemState ItemKind = iota + 1
	// ItemEvent: a value change.
	ItemEvent
	// ItemGap: the connection was interrupted and changes in between are
	// not shown.
	ItemGap
	// ItemSkipped: this subscription fell behind and dropped events.
	ItemSkipped
)

// Item is what a subscription delivers, in order.
type Item struct {
	Kind  ItemKind
	State State
	Event Event
	// Received is when the hub received the event.
	Received time.Time
	// From and To are the times of an interruption.
	From, To time.Time
	// Skipped is the number of dropped events.
	Skipped int
}

// ErrSubscriptionClosed is returned by Next after Close.
var ErrSubscriptionClosed = errors.New("live: subscription closed")

// Hub holds the one connection to the gateway that all pages share (K20). It
// connects when the first Subscription is opened and disconnects Grace after
// the last one is closed.
type Hub struct {
	cfg HubConfig
	now func() time.Time

	mu    sync.Mutex
	subs  map[*Subscription]struct{}
	run   *runner
	grace *time.Timer
	state State
	// everConnected and lostAt outlive a runner, so a gap is also marked when
	// a refusal and Retry lie between the loss and the next connection.
	everConnected bool
	closed        bool
	lostAt        time.Time // when an open connection was lost, until it is back
}

// runner is one run of the connection loop. Calls from a runner that has been
// replaced are ignored.
type runner struct {
	cancel context.CancelFunc
}

// NewHub creates a Hub. It does not connect.
func NewHub(cfg HubConfig) *Hub {
	if cfg.Grace <= 0 {
		cfg.Grace = defaultGrace
	}
	if cfg.MinBackoff <= 0 {
		cfg.MinBackoff = defaultMinBackoff
	}
	if cfg.MaxBackoff < cfg.MinBackoff {
		cfg.MaxBackoff = max(defaultMaxBackoff, cfg.MinBackoff)
	}
	if cfg.RefreshEvery <= 0 {
		cfg.RefreshEvery = defaultRefreshEvery
	}
	if cfg.EmptyRetry <= 0 {
		cfg.EmptyRetry = defaultEmptyRetry
	}
	if cfg.AnswerWait <= 0 {
		cfg.AnswerWait = defaultAnswerWait
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = defaultQueueSize
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	h := &Hub{cfg: cfg, now: cfg.Now, subs: map[*Subscription]struct{}{}}
	if h.now == nil {
		h.now = time.Now
	}
	return h
}

// Subscribe opens a subscription for one page. The first one starts the
// connection, and also tries again after a permanent refusal, so opening the
// page is a retry. The subscription starts with the current state and then
// delivers only what happens afterwards. Close it when the page ends.
func (h *Hub) Subscribe() *Subscription {
	now := h.now()
	s := &Subscription{
		hub:     h,
		created: now,
		cap:     h.cfg.QueueSize,
		notify:  make(chan struct{}, 1),
		done:    make(chan struct{}),
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		s.closeLocked()
		return s
	}
	if h.grace != nil {
		h.grace.Stop()
		h.grace = nil
	}
	if len(h.subs) == 0 && h.run == nil {
		h.resetLocked()
		h.state = State{Kind: StateConnecting, Since: now}
		h.startLocked()
	}
	h.subs[s] = struct{}{}
	s.state, s.stateDirty = h.state, true
	return s
}

// State returns the current state of the connection.
func (h *Hub) State() State {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state
}

// Subscriptions returns the number of open subscriptions.
func (h *Hub) Subscriptions() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Retry tries again after the gateway refused the live updates. It does
// nothing in any other state.
func (h *Hub) Retry() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state.Kind != StateUnavailable || len(h.subs) == 0 || h.run != nil {
		return
	}
	h.setStateLocked(State{Kind: StateConnecting, Since: h.now()})
	h.startLocked()
}

// Close stops the connection at once and closes all subscriptions; one opened
// later is closed from the start.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	if h.grace != nil {
		h.grace.Stop()
		h.grace = nil
	}
	h.stopLocked()
	for s := range h.subs {
		s.mu.Lock()
		s.closeLocked()
		s.mu.Unlock()
	}
	h.subs = map[*Subscription]struct{}{}
}

func (h *Hub) release(s *Subscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[s]; !ok {
		return
	}
	delete(h.subs, s)
	if len(h.subs) == 0 && h.grace == nil {
		h.grace = time.AfterFunc(h.cfg.Grace, h.idle)
	}
}

// idle runs when the grace period after the last page has passed.
func (h *Hub) idle() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) > 0 || h.grace == nil {
		return
	}
	h.grace = nil
	h.stopLocked()
	h.resetLocked()
}

// resetLocked forgets the last connection; there is no page that saw it.
func (h *Hub) resetLocked() {
	h.state, h.everConnected, h.lostAt = State{}, false, time.Time{}
}

func (h *Hub) startLocked() {
	ctx, cancel := context.WithCancel(context.Background())
	r := &runner{cancel: cancel}
	h.run = r
	go h.loop(ctx, r)
}

func (h *Hub) stopLocked() {
	if h.run != nil {
		h.run.cancel()
		h.run = nil
	}
}

// current reports whether r is still the runner of the hub; mu must be held.
func (h *Hub) current(r *runner) bool { return h.run == r }

func (h *Hub) setState(r *runner, st State) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current(r) {
		h.setStateLocked(st)
	}
}

// setStateLocked passes a new state on. Since stays the begin of the state when
// only the reason changes, as for a further failed attempt to reconnect.
func (h *Hub) setStateLocked(st State) {
	if st.Kind != StateConnected {
		st.LostAt = h.lostAt
	}
	if st.Kind == h.state.Kind {
		st.Since = h.state.Since
		if st == h.state {
			return
		}
	}
	h.state = st
	for s := range h.subs {
		s.setState(st)
	}
}

// finish ends the runner after a permanent refusal.
func (h *Hub) finish(r *runner, st State) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current(r) {
		r.cancel()
		h.run = nil
		h.setStateLocked(st)
	}
}

func (h *Hub) broadcast(r *runner, item Item) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.current(r) {
		return
	}
	for s := range h.subs {
		s.push(item)
	}
}

// connected marks the connection as live and ends an interruption with a gap
// item: for each page from the loss, or from its opening if that was later.
func (h *Hub) connected(r *runner) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.current(r) {
		return
	}
	now := h.now()
	h.setStateLocked(State{Kind: StateConnected, Since: now})
	if h.everConnected && !h.lostAt.IsZero() {
		for s := range h.subs {
			from := h.lostAt
			if s.created.After(from) {
				from = s.created
			}
			if now.After(from) {
				s.push(Item{Kind: ItemGap, From: from, To: now})
			}
		}
	}
	h.everConnected, h.lostAt = true, time.Time{}
}

// lost notes when an open connection ended; a connection that never became
// live keeps the time of the earlier loss.
func (h *Hub) lost(r *runner, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current(r) && h.everConnected && h.lostAt.IsZero() {
		h.lostAt = at
	}
}

// waiting says what is missing while the connection is open but not live.
func (h *Hub) waiting(r *runner, reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current(r) && h.state.Kind != StateConnected {
		h.setStateLocked(State{Kind: h.state.Kind, Reason: reason})
	}
}

// loop keeps the connection open until the runner is stopped or the gateway
// refuses the live updates for good.
func (h *Hub) loop(ctx context.Context, r *runner) {
	log := h.cfg.Logger
	backoff := h.cfg.MinBackoff
	var atOnce time.Time // the last reconnect without a delay

	for ctx.Err() == nil {
		conn, err := Dial(ctx, Config{Gateway: h.cfg.Gateway, DialTimeout: h.cfg.DialTimeout, IdleTimeout: h.cfg.IdleTimeout})
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if st, permanent := h.refusal(err); permanent {
				log.Warn("gateway refuses live updates", "kind", gateway.KindOf(err).String())
				h.finish(r, st)
				return
			}
			log.Warn("live connection failed, retrying", "kind", gateway.KindOf(err).String(), "wait", backoff)
			h.setState(r, State{Kind: StateReconnecting, Since: h.now(), Reason: gateway.KindOf(err).Message()})
			if !sleep(ctx, backoff) {
				return
			}
			backoff = min(backoff*2, h.cfg.MaxBackoff)
			continue
		}

		opened := time.Now()
		err = h.session(ctx, r, conn)
		_ = conn.CloseNow()
		if ctx.Err() != nil {
			return
		}
		lostAt := h.now()
		if errors.Is(err, ErrIdle) {
			// The path was gone at some time since the last message, so
			// changes may be missing from then on, not only from now.
			lostAt = lostAt.Add(-conn.Quiet())
		}
		h.lost(r, lostAt)
		// Only a connection that lasted resets the delay; one that the
		// gateway drops again and again is retried ever more slowly.
		if time.Since(opened) >= h.cfg.MaxBackoff {
			backoff = h.cfg.MinBackoff
		}
		if st, permanent := h.refusal(err); permanent {
			log.Warn("gateway refuses live updates", "kind", gateway.KindOf(err).String())
			h.finish(r, st)
			return
		}
		reason := "The connection to the gateway was lost."
		if errors.Is(err, ErrTokenExpired) {
			reason = "The access token expired."
		}
		h.setState(r, State{Kind: StateReconnecting, Since: h.now(), Reason: reason})
		if errors.Is(err, ErrTokenExpired) && (atOnce.IsZero() || time.Since(atOnce) >= h.cfg.MaxBackoff) {
			// Routine: the token lives 24 minutes. Reconnect at once, unless
			// that was just done: then the gateway rejects new tokens too.
			log.Info("live connection closed for an expired token, reconnecting")
			atOnce = time.Now()
			continue
		}
		log.Warn("live connection lost, retrying", "reason", err.Error(), "wait", backoff)
		if !sleep(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, h.cfg.MaxBackoff)
	}
}

// refusal says whether err means the gateway does not allow the live updates
// at all, and the state to show then.
func (h *Hub) refusal(err error) (State, bool) {
	var gwErr *gateway.Error
	if !errors.As(err, &gwErr) || gwErr.Kind.Retryable() || gwErr.Kind == gateway.KindCanceled {
		return State{}, false
	}
	reason := gwErr.Kind.Message()
	switch gwErr.Kind {
	case gateway.KindForbidden:
		reason = "The gateway does not allow read-only live updates."
	case gateway.KindNotFound:
		reason = "The gateway does not offer live updates."
	}
	return State{Kind: StateUnavailable, Since: h.now(), Reason: reason}, true
}

// session runs one open connection: it subscribes to the datapoints, passes
// events on and subscribes to datapoints that appear later. The connection is
// live with the first answer to a subscribe. It returns why the connection
// ended; a *gateway.Error with a permanent kind means the gateway does not
// allow the subscription.
func (h *Hub) session(ctx context.Context, r *runner, conn *Conn) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	errc := make(chan error, 1)
	rejected := make(chan struct{}, 1)
	go func() { errc <- h.receive(ctx, r, conn, rejected) }()

	var unanswered *time.Timer
	defer func() {
		if unanswered != nil {
			unanswered.Stop()
		}
	}()
	sent := map[string]struct{}{}
	resend := h.cfg.EmptyRetry
	for {
		var fresh []string
		if h.cfg.IDs != nil {
			for _, id := range h.cfg.IDs(ctx) {
				if _, ok := sent[id]; !ok {
					fresh = append(fresh, id)
				}
			}
		}
		if len(fresh) > 0 {
			if err := conn.Subscribe(ctx, fresh); err != nil {
				cancel()
				<-errc
				return err
			}
			for _, id := range fresh {
				sent[id] = struct{}{}
			}
			if unanswered == nil {
				unanswered = time.AfterFunc(h.cfg.AnswerWait, func() {
					h.waiting(r, "Waiting for the gateway to confirm the subscription.")
				})
			}
			h.cfg.Logger.Debug("live subscription sent", "new", len(fresh), "total", len(sent))
		}
		wait := h.cfg.RefreshEvery
		if len(sent) == 0 {
			wait = h.cfg.EmptyRetry
			h.waiting(r, "Waiting for the list of datapoints.")
		}

		timer := time.NewTimer(wait)
		select {
		case err := <-errc:
			timer.Stop()
			return err
		case <-timer.C:
		case <-rejected:
			timer.Stop()
			// The error does not say which datapoints it is about, so all are
			// sent again; the gateway skips those it has.
			clear(sent)
			select {
			case err := <-errc:
				return err
			case <-time.After(resend):
			}
			resend = min(resend*2, max(h.cfg.RefreshEvery, h.cfg.EmptyRetry))
			select {
			case <-rejected: // another batch of the same request
			default:
			}
		}
	}
}

// receive passes the messages of the connection on until it ends, which it
// also does when ctx ends. An error message can only be the answer to a
// subscribe, the one request the viewer sends; rejected then gets a signal.
func (h *Hub) receive(ctx context.Context, r *runner, conn *Conn, rejected chan<- struct{}) error {
	live := false
	for {
		msg, err := conn.Next(ctx)
		if err != nil {
			return err
		}
		switch msg.Type {
		case MessageSubscribed:
			if !live {
				live = true
				h.connected(r)
				h.cfg.Logger.Info("live connection open")
			}
		case MessageUpdate:
			received := h.now()
			for _, e := range msg.Events {
				h.broadcast(r, Item{Kind: ItemEvent, Event: e, Received: received})
			}
		case MessageError:
			if msg.Status == 403 {
				return &gateway.Error{Kind: gateway.KindForbidden, Status: 403}
			}
			h.cfg.Logger.Warn("gateway rejected a live subscription, trying again", "status", msg.Status)
			select {
			case rejected <- struct{}{}:
			default:
			}
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// Subscription is one page's view of the hub. It holds a bounded queue, so a
// page that cannot keep up loses events (and is told) and never blocks the
// others.
type Subscription struct {
	hub     *Hub
	created time.Time
	cap     int
	notify  chan struct{}
	done    chan struct{}

	mu         sync.Mutex
	closed     bool
	state      State
	stateDirty bool
	queue      []Item
	skipped    int
}

func (s *Subscription) signal() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *Subscription) setState(st State) {
	s.mu.Lock()
	s.state, s.stateDirty = st, true
	s.mu.Unlock()
	s.signal()
}

// push queues an item. Events beyond the queue size are counted; gaps are
// always kept, as they are few and every one matters.
func (s *Subscription) push(item Item) {
	s.mu.Lock()
	switch {
	case s.closed:
	case item.Kind == ItemGap:
		s.flushSkippedLocked()
		s.queue = append(s.queue, item)
	case len(s.queue) >= s.cap:
		s.skipped++
	default:
		s.flushSkippedLocked()
		s.queue = append(s.queue, item)
	}
	s.mu.Unlock()
	s.signal()
}

// flushSkippedLocked queues the count of the events dropped so far, so it
// stands before what happened after them; s.mu must be held.
func (s *Subscription) flushSkippedLocked() {
	if s.skipped > 0 {
		s.queue = append(s.queue, Item{Kind: ItemSkipped, Skipped: s.skipped})
		s.skipped = 0
	}
}

// Next returns the next item: a change of state first, then what happened in
// order. It waits until there is one, ctx ends or the subscription is closed.
func (s *Subscription) Next(ctx context.Context) (Item, error) {
	for {
		s.mu.Lock()
		switch {
		case s.closed:
			s.mu.Unlock()
			return Item{}, ErrSubscriptionClosed
		case s.stateDirty:
			s.stateDirty = false
			item := Item{Kind: ItemState, State: s.state}
			s.mu.Unlock()
			return item, nil
		case len(s.queue) > 0:
			item := s.queue[0]
			s.queue = s.queue[1:]
			s.mu.Unlock()
			return item, nil
		case s.skipped > 0:
			item := Item{Kind: ItemSkipped, Skipped: s.skipped}
			s.skipped = 0
			s.mu.Unlock()
			return item, nil
		}
		s.mu.Unlock()

		select {
		case <-s.notify:
		case <-s.done:
		case <-ctx.Done():
			return Item{}, ctx.Err()
		}
	}
}

// Close ends the subscription; the hub closes the connection after the grace
// period when it was the last one.
func (s *Subscription) Close() {
	s.mu.Lock()
	s.closeLocked()
	s.mu.Unlock()
	s.hub.release(s)
}

// closeLocked marks the subscription closed; s.mu must be held.
func (s *Subscription) closeLocked() {
	if !s.closed {
		s.closed = true
		close(s.done)
	}
}
