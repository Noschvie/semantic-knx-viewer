// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

// The 31-day request gets at least dailyAttemptTimeout per attempt: an answer
// that takes longer than GATEWAY_TIMEOUT still arrives, while the 24-hour
// request on the same route times out (real client against the fake gateway).
func TestTheDailyChartWaitsLongerThanGatewayTimeout(t *testing.T) {
	gw := gatewaytest.New(t)
	client, err := gateway.New(gateway.Config{
		BaseURL: gw.URL, ClientID: gatewaytest.ClientID, ClientSecret: gatewaytest.ClientSecret,
		Timeout: time.Second, MaxAttempts: 1, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	gw.Always("GET /api/v2/stats/events", gatewaytest.Slow(1500*time.Millisecond))
	svc := New(client, Config{TTL: time.Minute, TTLDaily: 15 * time.Minute, LastEventWarnAfter: time.Hour})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	o := svc.Overview(ctx, false)
	if !o.Daily.OK() {
		t.Errorf("daily chart = %+v, want it read despite the slow answer", o.Daily.Err)
	}
	var gwErr *gateway.Error
	if o.Events24.OK() || !errors.As(o.Events24.Err, &gwErr) || gwErr.Kind != gateway.KindTimeout {
		t.Errorf("24-hour figure = %+v, want a timeout after GATEWAY_TIMEOUT", o.Events24.Err)
	}
}

// Warm starts every retrieval and returns without waiting for the gateway.
func TestWarmStartsTheRetrievalsWithoutWaiting(t *testing.T) {
	c := newClock(t, "2026-06-15T10:30:00Z")
	src := newFakeSource(c)
	src.gate = make(chan struct{})
	svc := newService(t, src, c, time.UTC)

	began := time.Now()
	svc.Warm()
	if took := time.Since(began); took > 200*time.Millisecond {
		t.Errorf("Warm took %s, want it to return at once", took)
	}
	waitFor(t, "all five retrievals to start", func() bool { return src.total() == 5 })
	close(src.gate)

	// The first page view finds the figures without starting new requests.
	waitFor(t, "the figures", func() bool { return svc.Overview(context.Background(), false).Daily.OK() })
	if src.total() != 5 {
		t.Errorf("%d gateway requests, want the 5 of the warm-up", src.total())
	}
}

// The 31-day retrieval as a whole outlasts its first attempt by fetchTimeout,
// so neither the 30-second floor nor a longer GATEWAY_TIMEOUT is cut short;
// the other figures keep fetchTimeout.
func TestTheDailyRetrievalOutlastsItsFirstAttempt(t *testing.T) {
	for _, tc := range []struct{ gatewayTimeout, want time.Duration }{
		{0, 75 * time.Second},
		{10 * time.Second, 75 * time.Second},
		{90 * time.Second, 135 * time.Second},
	} {
		svc := New(nil, Config{TTL: time.Minute, TTLDaily: 15 * time.Minute, GatewayTimeout: tc.gatewayTimeout})
		if svc.daily.deadline != tc.want {
			t.Errorf("GATEWAY_TIMEOUT %s: 31-day deadline %s, want %s", tc.gatewayTimeout, svc.daily.deadline, tc.want)
		}
		for name, deadline := range map[string]time.Duration{
			"health":     svc.health.deadline,
			"statistics": svc.stats.deadline,
			"24-hour":    svc.events24.deadline,
			"top":        svc.top.deadline,
		} {
			if deadline != fetchTimeout {
				t.Errorf("GATEWAY_TIMEOUT %s: %s deadline %s, want %s", tc.gatewayTimeout, name, deadline, fetchTimeout)
			}
		}
	}
}
