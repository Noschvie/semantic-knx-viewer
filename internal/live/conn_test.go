// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

func newGateway(t *testing.T, opts ...gatewaytest.Option) (*gatewaytest.Server, *gateway.Client) {
	t.Helper()
	return newGatewayFor(t, gatewaytest.New(t, opts...))
}

func newGatewayFor(t *testing.T, fake *gatewaytest.Server) (*gatewaytest.Server, *gateway.Client) {
	t.Helper()
	gw, err := gateway.New(gateway.Config{
		BaseURL:      fake.URL,
		ClientID:     gatewaytest.ClientID,
		ClientSecret: gatewaytest.ClientSecret,
		MaxAttempts:  1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return fake, gw
}

func dial(t *testing.T, gw *gateway.Client, idle time.Duration) *Conn {
	t.Helper()
	conn, err := Dial(context.Background(), Config{Gateway: gw, IdleTimeout: idle})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

func next(t *testing.T, conn *Conn, want MessageType) Message {
	t.Helper()
	msg, err := conn.Next(ctx(t))
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if msg.Type != want {
		t.Fatalf("message type = %d, want %d", msg.Type, want)
	}
	return msg
}

func TestSubscribeAndReceiveUpdates(t *testing.T) {
	fake, gw := newGateway(t)
	conn := dial(t, gw, 0)
	next(t, conn, MessageWelcome)

	ids := fake.DatapointIDs()
	if err := conn.Subscribe(ctx(t), ids[:3]); err != nil {
		t.Fatal(err)
	}
	if got := next(t, conn, MessageSubscribed).Subscribed; got != 3 {
		t.Fatalf("subscribed = %d, want 3", got)
	}

	if n := fake.Emit(ids[1], "21.5"); n != 1 {
		t.Fatalf("update reached %d connections, want 1", n)
	}
	if n := fake.Emit(ids[5], "1"); n != 0 {
		t.Fatalf("update of a datapoint that is not subscribed reached %d connections", n)
	}
	events := next(t, conn, MessageUpdate).Events
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	e := events[0]
	if e.ID != ids[1] || string(e.Value) != `"21.5"` || e.ValueType != "string" || e.GA == "" || e.Timestamp.IsZero() {
		t.Errorf("event = %+v", e)
	}
	if !e.HasValue() {
		t.Error("an event with a value has no value")
	}

	// A repeated subscribe of the whole list only adds what is new.
	if err := conn.Subscribe(ctx(t), ids[:4]); err != nil {
		t.Fatal(err)
	}
	if got := next(t, conn, MessageSubscribed).Subscribed; got != 1 {
		t.Fatalf("subscribed again = %d, want 1", got)
	}
}

func TestSubscribeSplitsLargeLists(t *testing.T) {
	fake, gw := newGateway(t, gatewaytest.WithDatapoints(1200))
	conn := dial(t, gw, 0)
	next(t, conn, MessageWelcome)

	if err := conn.Subscribe(ctx(t), fake.DatapointIDs()); err != nil {
		t.Fatal(err)
	}
	total := 0
	for range 3 {
		total += next(t, conn, MessageSubscribed).Subscribed
	}
	if total != 1200 {
		t.Errorf("subscribed %d datapoints, want 1200", total)
	}
	if err := conn.Subscribe(ctx(t), nil); err != nil {
		t.Fatal(err)
	}
	if got := fake.WebSocketActions(); !slices.Equal(got, []string{"subscribe", "subscribe", "subscribe"}) {
		t.Errorf("requests = %v, want three subscribe requests and nothing for an empty list", got)
	}
}

func TestOnlySubscribeIsEverSent(t *testing.T) {
	fake, gw := newGateway(t)
	conn := dial(t, gw, 0)
	next(t, conn, MessageWelcome)
	if err := conn.Subscribe(ctx(t), fake.DatapointIDs()); err != nil {
		t.Fatal(err)
	}
	next(t, conn, MessageSubscribed)

	for _, action := range fake.WebSocketActions() {
		if action != "subscribe" {
			t.Errorf("the viewer sent the action %q", action)
		}
	}
}

func TestDialRefused(t *testing.T) {
	tests := []struct {
		name      string
		opts      []gatewaytest.Option
		script    *gatewaytest.Step
		kind      gateway.Kind
		retryable bool
	}{
		{name: "gateway before #138 wants manage", opts: []gatewaytest.Option{gatewaytest.WithManageOnlyWebSocket()},
			kind: gateway.KindForbidden},
		{name: "no endpoint", script: stepOf(gatewaytest.Respond(404)), kind: gateway.KindNotFound},
		{name: "bad request", script: stepOf(gatewaytest.Respond(400)), kind: gateway.KindInvalid},
		{name: "server error", script: stepOf(gatewaytest.Respond(503)), kind: gateway.KindServer, retryable: true},
		{name: "busy", script: stepOf(gatewaytest.Respond(429)), kind: gateway.KindRateLimited, retryable: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake, gw := newGateway(t, tt.opts...)
			if tt.script != nil {
				fake.Script("GET /messaging/ws", *tt.script)
			}
			_, err := Dial(context.Background(), Config{Gateway: gw})
			var gwErr *gateway.Error
			if !errors.As(err, &gwErr) || gwErr.Kind != tt.kind {
				t.Fatalf("error = %v, want kind %v", err, tt.kind)
			}
			if gwErr.Kind.Retryable() != tt.retryable {
				t.Errorf("Retryable = %v, want %v", gwErr.Kind.Retryable(), tt.retryable)
			}
		})
	}
}

func stepOf(s gatewaytest.Step) *gatewaytest.Step { return &s }

func TestDialRenewsTheTokenOnce(t *testing.T) {
	fake, gw := newGateway(t)
	if _, err := gw.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	fake.RevokeTokens() // a restarted gateway forgot the token

	conn := dial(t, gw, 0)
	next(t, conn, MessageWelcome)
	if got := fake.TokensIssued(); got != 2 {
		t.Errorf("tokens issued = %d, want 2", got)
	}
}

func TestDialGivesUpAfterOneRenewal(t *testing.T) {
	fake, gw := newGateway(t)
	fake.Always("GET /messaging/ws", gatewaytest.Respond(401))

	_, err := Dial(context.Background(), Config{Gateway: gw})
	if gateway.KindOf(err) != gateway.KindUnauthorized {
		t.Fatalf("error = %v, want unauthorized", err)
	}
	if got := fake.Count("GET /messaging/ws"); got != 2 {
		t.Errorf("upgrade requests = %d, want 2", got)
	}
}

func TestDialNetworkErrorAndCancel(t *testing.T) {
	fake, gw := newGateway(t)
	if _, err := gw.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	fake.Close()
	_, err := Dial(context.Background(), Config{Gateway: gw})
	if gateway.KindOf(err) != gateway.KindNetwork {
		t.Fatalf("error = %v, want a network error", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Dial(canceled, Config{Gateway: gw}); gateway.KindOf(err) != gateway.KindCanceled {
		t.Errorf("error = %v, want canceled", err)
	}
}

func TestTokenExpiry(t *testing.T) {
	t.Run("close code 4401", func(t *testing.T) {
		fake, gw := newGateway(t)
		conn := dial(t, gw, 0)
		next(t, conn, MessageWelcome)
		fake.CloseWebSockets(CloseTokenExpired, "Access token expired")
		if _, err := conn.Next(ctx(t)); !errors.Is(err, ErrTokenExpired) {
			t.Fatalf("error = %v, want ErrTokenExpired", err)
		}
	})
	t.Run("another close", func(t *testing.T) {
		fake, gw := newGateway(t)
		conn := dial(t, gw, 0)
		next(t, conn, MessageWelcome)
		fake.CloseWebSockets(1001, "going away")
		if _, err := conn.Next(ctx(t)); !errors.Is(err, ErrClosed) || errors.Is(err, ErrTokenExpired) {
			t.Fatalf("error = %v, want ErrClosed", err)
		}
	})
	t.Run("the gateway closes at expiry", func(t *testing.T) {
		_, gw := newGateway(t, gatewaytest.WithTokenTTL(1))
		conn := dial(t, gw, 0)
		next(t, conn, MessageWelcome)
		if _, err := conn.Next(ctx(t)); !errors.Is(err, ErrTokenExpired) {
			t.Fatalf("error = %v, want ErrTokenExpired", err)
		}
	})
}

func TestIdleTimeout(t *testing.T) {
	t.Run("silence ends the connection", func(t *testing.T) {
		_, gw := newGateway(t, gatewaytest.WithWebSocketPing(time.Hour))
		conn := dial(t, gw, 150*time.Millisecond)
		next(t, conn, MessageWelcome)
		if _, err := conn.Next(ctx(t)); !errors.Is(err, ErrIdle) {
			t.Fatalf("error = %v, want ErrIdle", err)
		}
	})
	t.Run("heartbeats keep it open", func(t *testing.T) {
		_, gw := newGateway(t, gatewaytest.WithWebSocketPing(40*time.Millisecond))
		conn := dial(t, gw, 200*time.Millisecond)
		next(t, conn, MessageWelcome)
		c, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
		defer cancel()
		if _, err := conn.Next(c); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrIdle) {
			t.Fatalf("error = %v, want the end of the context, not an idle connection", err)
		}
	})
}

func TestServerErrorMessageKeepsTheConnection(t *testing.T) {
	fake, gw := newGateway(t)
	conn := dial(t, gw, 0)
	next(t, conn, MessageWelcome)

	fake.EmitRaw(`{"type":"error","errors":[{"status":"403","detail":"Insufficient scope for ids [secret]"}]}`)
	if msg := next(t, conn, MessageError); msg.Status != 403 {
		t.Errorf("status = %d, want 403", msg.Status)
	}
	fake.EmitRaw(`{"type":"mystery"}`)
	fake.EmitRaw(`not json`)
	fake.EmitRaw(`{"type":"update","data":[]}`)
	if msg := next(t, conn, MessageUpdate); len(msg.Events) != 0 {
		t.Errorf("events = %d, want none", len(msg.Events))
	}
}

func TestDecodeEvents(t *testing.T) {
	tests := []struct {
		name string
		json string
		want []Event
	}{
		{
			name: "string value",
			json: `{"type":"update","data":[{"id":"u1","type":"datapoint","attributes":{"value":"1","valueType":"string","timestamp":"2026-12-23T10:00:00.123Z"},"meta":{"datapointId":"GA-1","ga":"1/1/1","dpt":"1.001"}}]}`,
			want: []Event{{ID: "u1", GA: "1/1/1", DPT: "1.001", DatapointID: "GA-1", ValueType: "string", Value: []byte(`"1"`),
				Timestamp: time.Date(2026, 12, 23, 10, 0, 0, 123e6, time.UTC)}},
		},
		{
			name: "array value of an object type",
			json: `{"type":"update","data":[{"id":"u2","attributes":{"value":["3","1"],"valueType":"object"},"meta":{"ga":"2/0/1","dpt":"18.001"}}]}`,
			want: []Event{{ID: "u2", GA: "2/0/1", DPT: "18.001", ValueType: "object", Value: []byte(`["3","1"]`)}},
		},
		{
			name: "single resource instead of a list",
			json: `{"type":"update","data":{"id":"u3","type":"datapoint","attributes":{"value":"5"}}}`,
			want: []Event{{ID: "u3", Value: []byte(`"5"`)}},
		},
		{
			name: "no ID, other type and unreadable time",
			json: `{"type":"update","data":[{"attributes":{"value":"1"}},{"id":"x","type":"device"},{"id":"u4","attributes":{"timestamp":"yesterday"}}]}`,
			want: []Event{{ID: "u4"}},
		},
		{
			name: "control characters in text",
			json: `{"type":"update","data":[{"id":"u5","meta":{"ga":"1/1/1\n\u0007x"}}]}`,
			want: []Event{{ID: "u5", GA: "1/1/1  x"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg, ok := decodeMessage([]byte(tt.json))
			if !ok || msg.Type != MessageUpdate {
				t.Fatalf("decodeMessage = %+v, %v", msg, ok)
			}
			if len(msg.Events) != len(tt.want) {
				t.Fatalf("events = %+v, want %+v", msg.Events, tt.want)
			}
			for i, want := range tt.want {
				got := msg.Events[i]
				if got.ID != want.ID || got.GA != want.GA || got.DPT != want.DPT || got.DatapointID != want.DatapointID ||
					got.ValueType != want.ValueType || string(got.Value) != string(want.Value) || !got.Timestamp.Equal(want.Timestamp) {
					t.Errorf("event %d = %+v, want %+v", i, got, want)
				}
			}
		})
	}
}

func TestHasValue(t *testing.T) {
	for raw, want := range map[string]bool{"": false, "null": false, " null ": false, `"0"`: true, `""`: true, "0": true} {
		if got := (Event{Value: []byte(raw)}).HasValue(); got != want {
			t.Errorf("HasValue(%q) = %v, want %v", raw, got, want)
		}
	}
}
