// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

// ErrNotConfigured is the failure of every metric when no gateway is set up.
var ErrNotConfigured = errors.New("dashboard: no gateway configured")

// Level is the overall status of tile, Service page and status bar (spec 3.3).
type Level int

const (
	// LevelUnknown is the zero value on purpose: whatever is not determined
	// must never read as healthy.
	LevelUnknown Level = iota
	LevelHealthy
	LevelDegraded
	LevelDown
)

func (l Level) String() string {
	switch l {
	case LevelHealthy:
		return "Healthy"
	case LevelDegraded:
		return "Degraded"
	case LevelDown:
		return "Down"
	}
	return "Unknown"
}

// State is the result of one check.
type State string

const (
	StateOK      State = "ok"
	StateWarn    State = "warn"
	StateError   State = "error"
	StateUnknown State = "unknown"
)

// Label is the state as text; the Service page never relies on color alone.
func (s State) Label() string {
	switch s {
	case StateOK:
		return "OK"
	case StateWarn:
		return "Warning"
	case StateError:
		return "Error"
	}
	return "Unknown"
}

// Check is one row of the "Health checks" panel.
type Check struct {
	Name   string
	State  State
	Detail string
}

// Status is the overall status with its checks.
type Status struct {
	Level  Level
	Checks []Check
	// Version is the gateway version from the health endpoint; empty if unknown.
	Version string
	// Retrieved is when the health information was read; zero if the latest
	// retrieval failed or none has finished yet.
	Retrieved time.Time
	// LastOK is the latest successful health retrieval, also after a failure.
	LastOK time.Time
	// Pending means the first retrieval of health or statistics is still
	// running; the level is Unknown until both are in.
	Pending bool
	// Stats is the database statistics behind the last-event check and the
	// information on the Service page.
	Stats Metric[*gateway.Stats]
}

// Check returns the check with the name, or the zero Check in state unknown.
func (s Status) Check(name string) Check {
	for _, c := range s.Checks {
		if c.Name == name {
			return c
		}
	}
	return Check{Name: name, State: StateUnknown}
}

var gatewayChecks = []string{"database", "knx", "semantic"}

// deriveStatus applies the rules of spec 3.3. It is a pure function of the
// two metrics so that tile, Service page and status bar always agree.
func deriveStatus(health Metric[*gateway.Health], stats Metric[*gateway.Stats], now time.Time, warnAfter time.Duration) Status {
	st := Status{Stats: stats, Retrieved: health.Fetched, LastOK: health.LastOK, Pending: health.Pending || stats.Pending}
	api := apiCheck(health)
	st.Checks = append(st.Checks, api)

	if health.OK() {
		st.Version = health.Value.Version
	}
	for _, name := range gatewayChecks {
		st.Checks = append(st.Checks, gatewayCheck(health, name))
	}
	if health.OK() {
		for _, c := range health.Value.Checks {
			if !isOneOf(c.Name, gatewayChecks) && c.Name != "api" && c.Name != "last-event" {
				st.Checks = append(st.Checks, gatewayCheck(health, c.Name))
			}
		}
	}
	st.Checks = append(st.Checks, lastEventCheck(stats, now, warnAfter))

	database := st.Check("database")
	switch {
	// Down rests on the health information alone, so it is certain even
	// while the statistics still load: they can only add a warning.
	case api.State == StateError || database.State == StateError:
		st.Level = LevelDown
	case st.Pending:
		// A check that is still loading must not read as a warning.
		st.Level = LevelUnknown
	case api.State != StateOK:
		st.Level = LevelUnknown
	default:
		st.Level = LevelHealthy
		for _, c := range st.Checks {
			if c.State != StateOK {
				st.Level = LevelDegraded
			}
		}
	}
	return st
}

func apiCheck(health Metric[*gateway.Health]) Check {
	check := Check{Name: "api"}
	switch {
	case health.Pending:
		check.State, check.Detail = StateUnknown, "Waiting for the gateway."
	case health.OK():
		check.State, check.Detail = StateOK, "The gateway answers and accepts the viewer's token."
	case errors.Is(health.Err, ErrNotConfigured):
		check.State, check.Detail = StateUnknown, "No gateway is configured (GATEWAY_URL)."
	default:
		switch kind := gateway.KindOf(health.Err); kind {
		case gateway.KindUnauthorized, gateway.KindForbidden, gateway.KindNetwork, gateway.KindTimeout:
			check.State, check.Detail = StateError, kind.Message()
		case gateway.KindNotFound:
			check.State, check.Detail = StateUnknown, "The gateway has no health endpoint (older version?)."
		default:
			check.State, check.Detail = StateUnknown, Message(health.Err)
		}
		if errors.Is(health.Err, context.DeadlineExceeded) {
			check.State, check.Detail = StateError, gateway.KindTimeout.Message()
		}
		// 503 is the gateway's answer while it has no semantic data at all.
		var gwErr *gateway.Error
		if errors.As(health.Err, &gwErr) && gwErr.Kind == gateway.KindServer && gwErr.Status == 503 {
			check.State, check.Detail = StateError, "The gateway is not ready (503)."
		}
	}
	return check
}

// gatewayCheck adopts a check of the health endpoint unchanged.
func gatewayCheck(health Metric[*gateway.Health], name string) Check {
	check := Check{Name: name, State: StateUnknown, Detail: "Not available without the health information."}
	if !health.OK() {
		return check
	}
	check.Detail = "The gateway did not report this check."
	for _, c := range health.Value.Checks {
		if c.Name != name {
			continue
		}
		check.Detail = c.Detail
		switch c.Status {
		case "ok":
			check.State = StateOK
		case "warn":
			check.State = StateWarn
		case "error":
			check.State = StateError
		default:
			check.State = StateUnknown
		}
		break
	}
	return check
}

func lastEventCheck(stats Metric[*gateway.Stats], now time.Time, warnAfter time.Duration) Check {
	check := Check{Name: "last-event"}
	switch {
	case stats.Pending:
		check.State, check.Detail = StateUnknown, "Waiting for the statistics."
	case !stats.OK():
		check.State, check.Detail = StateUnknown, "The statistics are not available."
	case stats.Value.LastEvent.IsZero():
		check.State, check.Detail = StateWarn, "No event is stored yet."
	default:
		age := max(now.Sub(stats.Value.LastEvent), 0)
		if age >= warnAfter {
			check.State = StateWarn
			check.Detail = fmt.Sprintf("The last event is %s old; the warning starts at %s.", Age(age), Age(warnAfter))
		} else {
			check.State = StateOK
			check.Detail = fmt.Sprintf("The last event is %s old.", Age(age))
		}
	}
	return check
}

// Age words a duration coarsely: "under a minute", "5 min", "3 h", "2 d".
func Age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d/time.Hour))
	}
	return fmt.Sprintf("%d d", int(d/(24*time.Hour)))
}

// Message is the text a page may show for a failed retrieval. It holds no
// gateway details, hosts or secrets.
func Message(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrNotConfigured):
		return "No gateway is configured (GATEWAY_URL)."
	case errors.Is(err, context.DeadlineExceeded):
		return gateway.KindTimeout.Message()
	}
	if kind := gateway.KindOf(err); kind != 0 {
		return kind.Message()
	}
	return "The data is not available."
}

// CanRetry reports whether trying again can help, so a page offers "Retry".
func CanRetry(err error) bool {
	if err == nil || errors.Is(err, ErrNotConfigured) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	kind := gateway.KindOf(err)
	return kind == 0 || kind.Retryable()
}

func isOneOf(name string, names []string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}
