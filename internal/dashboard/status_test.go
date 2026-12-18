// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

func okMetric[T any](v T, at time.Time) Metric[T] {
	return Metric[T]{Value: v, Fetched: at, LastOK: at}
}

func failed[T any](err error) Metric[T] { return Metric[T]{Err: err} }

func TestStatusDerivation(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	health := func(db, knx, semantic string) *gateway.Health {
		return &gateway.Health{Status: "healthy", Version: "9.9", Checks: []gateway.HealthCheck{
			{Name: "database", Status: db, Detail: "db detail"},
			{Name: "knx", Status: knx, Detail: "knx detail"},
			{Name: "semantic", Status: semantic, Detail: "semantic detail"},
		}}
	}
	stats := func(lastEventAge time.Duration) *gateway.Stats {
		return &gateway.Stats{LastEvent: now.Add(-lastEventAge), FirstEvent: now.Add(-time.Hour * 100)}
	}
	gwErr := func(kind gateway.Kind, status int) error { return &gateway.Error{Kind: kind, Status: status} }

	tests := []struct {
		name   string
		health Metric[*gateway.Health]
		stats  Metric[*gateway.Stats]
		want   Level
		checks map[string]State
	}{
		{
			"all checks ok", okMetric(health("ok", "ok", "ok"), now), okMetric(stats(5*time.Minute), now), LevelHealthy,
			map[string]State{"api": StateOK, "database": StateOK, "knx": StateOK, "semantic": StateOK, "last-event": StateOK},
		},
		{
			"knx disconnected", okMetric(health("ok", "error", "ok"), now), okMetric(stats(time.Minute), now), LevelDegraded,
			map[string]State{"knx": StateError, "api": StateOK},
		},
		{
			"knx disabled warns", okMetric(health("ok", "warn", "ok"), now), okMetric(stats(time.Minute), now), LevelDegraded,
			map[string]State{"knx": StateWarn},
		},
		{
			"semantic layer not loaded", okMetric(health("ok", "ok", "error"), now), okMetric(stats(time.Minute), now), LevelDegraded,
			map[string]State{"semantic": StateError},
		},
		{
			"last event too old", okMetric(health("ok", "ok", "ok"), now), okMetric(stats(3*time.Hour), now), LevelDegraded,
			map[string]State{"last-event": StateWarn},
		},
		{
			"no event stored", okMetric(health("ok", "ok", "ok"), now), okMetric(&gateway.Stats{}, now), LevelDegraded,
			map[string]State{"last-event": StateWarn},
		},
		{
			"statistics not available", okMetric(health("ok", "ok", "ok"), now), failed[*gateway.Stats](gwErr(gateway.KindServer, 500)), LevelDegraded,
			map[string]State{"last-event": StateUnknown, "api": StateOK},
		},
		{
			"database unreachable", okMetric(health("error", "ok", "ok"), now), okMetric(stats(time.Minute), now), LevelDown,
			map[string]State{"database": StateError, "api": StateOK},
		},
		{
			"gateway unreachable", failed[*gateway.Health](gwErr(gateway.KindNetwork, 0)), failed[*gateway.Stats](gwErr(gateway.KindNetwork, 0)), LevelDown,
			map[string]State{"api": StateError, "database": StateUnknown, "knx": StateUnknown},
		},
		{
			"gateway timeout", failed[*gateway.Health](gwErr(gateway.KindTimeout, 0)), failed[*gateway.Stats](gwErr(gateway.KindTimeout, 0)), LevelDown,
			map[string]State{"api": StateError},
		},
		{
			"detached retrieval timed out", failed[*gateway.Health](context.DeadlineExceeded), failed[*gateway.Stats](context.DeadlineExceeded), LevelDown,
			map[string]State{"api": StateError},
		},
		{
			"token rejected", failed[*gateway.Health](gwErr(gateway.KindUnauthorized, 401)), okMetric(stats(time.Minute), now), LevelDown,
			map[string]State{"api": StateError},
		},
		{
			"scope missing", failed[*gateway.Health](gwErr(gateway.KindForbidden, 403)), okMetric(stats(time.Minute), now), LevelDown,
			map[string]State{"api": StateError},
		},
		{
			"gateway without semantic data", failed[*gateway.Health](gwErr(gateway.KindServer, http.StatusServiceUnavailable)), okMetric(stats(time.Minute), now), LevelDown,
			map[string]State{"api": StateError},
		},
		{
			"older gateway without health endpoint", failed[*gateway.Health](gwErr(gateway.KindNotFound, 404)), okMetric(stats(time.Minute), now), LevelUnknown,
			map[string]State{"api": StateUnknown, "database": StateUnknown, "knx": StateUnknown, "last-event": StateOK},
		},
		{
			"health answers an error", failed[*gateway.Health](gwErr(gateway.KindServer, 500)), okMetric(stats(time.Minute), now), LevelUnknown,
			map[string]State{"api": StateUnknown},
		},
		{
			"health answers nonsense", failed[*gateway.Health](gwErr(gateway.KindInvalid, 200)), okMetric(stats(time.Minute), now), LevelUnknown,
			map[string]State{"api": StateUnknown},
		},
		{
			"health rate limited", failed[*gateway.Health](gwErr(gateway.KindRateLimited, 429)), okMetric(stats(time.Minute), now), LevelUnknown,
			map[string]State{"api": StateUnknown},
		},
		{
			"no gateway configured", failed[*gateway.Health](ErrNotConfigured), failed[*gateway.Stats](ErrNotConfigured), LevelUnknown,
			map[string]State{"api": StateUnknown},
		},
		{
			"first retrieval pending", Metric[*gateway.Health]{Pending: true}, Metric[*gateway.Stats]{Pending: true}, LevelUnknown,
			map[string]State{"api": StateUnknown},
		},
		{
			"gateway check missing", okMetric(&gateway.Health{Checks: []gateway.HealthCheck{{Name: "database", Status: "ok"}}}, now), okMetric(stats(time.Minute), now), LevelDegraded,
			map[string]State{"knx": StateUnknown, "semantic": StateUnknown},
		},
		{
			"unknown status word", okMetric(health("ok", "fine", "ok"), now), okMetric(stats(time.Minute), now), LevelDegraded,
			map[string]State{"knx": StateUnknown},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deriveStatus(tt.health, tt.stats, now, time.Hour)
			if got.Level != tt.want {
				t.Errorf("level = %s, want %s (checks %+v)", got.Level, tt.want, got.Checks)
			}
			for name, state := range tt.checks {
				if c := got.Check(name); c.State != state {
					t.Errorf("check %s = %s (%q), want %s", name, c.State, c.Detail, state)
				}
			}
			if got.Level == LevelHealthy && tt.name != "all checks ok" {
				t.Error("must not be healthy")
			}
		})
	}
}

func TestStatusAdoptsGatewayChecksUnchangedAndInOrder(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	h := &gateway.Health{Version: "2026.6", Checks: []gateway.HealthCheck{
		{Name: "semantic", Status: "ok", Detail: "loaded"},
		{Name: "disk", Status: "warn", Detail: "85 % full"},
		{Name: "knx", Status: "error", Detail: "tunnel disconnected"},
		{Name: "database", Status: "ok", Detail: "connected"},
	}}
	got := deriveStatus(okMetric(h, now), okMetric(&gateway.Stats{LastEvent: now}, now), now, time.Hour)
	var names []string
	for _, c := range got.Checks {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "api,database,knx,semantic,disk,last-event" {
		t.Errorf("order = %v", names)
	}
	for _, want := range []Check{
		{"database", StateOK, "connected"},
		{"knx", StateError, "tunnel disconnected"},
		{"semantic", StateOK, "loaded"},
		{"disk", StateWarn, "85 % full"},
	} {
		if c := got.Check(want.Name); c != want {
			t.Errorf("%s = %+v, want %+v", want.Name, c, want)
		}
	}
	if got.Version != "2026.6" || got.Level != LevelDegraded {
		t.Errorf("version %q, level %s", got.Version, got.Level)
	}
}

func TestMessagesNeverCarryGatewayDetails(t *testing.T) {
	err := &gateway.Error{Kind: gateway.KindNetwork}
	if got := Message(err); got != gateway.KindNetwork.Message() {
		t.Errorf("Message = %q", got)
	}
	if got := Message(errors.New("dial tcp 10.0.0.5:3000: refused")); strings.Contains(got, "10.0.0.5") {
		t.Errorf("Message leaks %q", got)
	}
	if CanRetry(&gateway.Error{Kind: gateway.KindUnauthorized}) || !CanRetry(&gateway.Error{Kind: gateway.KindTimeout}) {
		t.Error("retry advice is wrong")
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[time.Duration]string{
		10 * time.Second: "under a minute", 5 * time.Minute: "5 min", 3 * time.Hour: "3 h", 72 * time.Hour: "3 d",
	} {
		if got := Age(d); got != want {
			t.Errorf("Age(%s) = %q, want %q", d, got, want)
		}
	}
}

func TestLastEventWarnsFromTheThreshold(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	for age, want := range map[time.Duration]State{
		time.Hour - time.Second: StateOK, time.Hour: StateWarn, time.Hour + time.Second: StateWarn,
	} {
		stats := okMetric(&gateway.Stats{LastEvent: now.Add(-age)}, now)
		if got := lastEventCheck(stats, now, time.Hour).State; got != want {
			t.Errorf("age %s: %s, want %s", age, got, want)
		}
	}
}
