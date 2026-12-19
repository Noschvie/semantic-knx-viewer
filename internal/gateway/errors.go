// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gateway

import (
	"errors"
	"fmt"
	"time"
)

// Kind classifies a failed gateway request into the states of spec 3.7 and
// K6. Pages decide what to show from the kind alone; nothing of the gateway's
// answer reaches the browser.
type Kind int

const (
	// KindUnauthorized: the gateway did not accept the viewer's credentials
	// or token, even after the token was renewed once (401).
	KindUnauthorized Kind = iota + 1
	// KindForbidden: the viewer's client lacks the read scope (403).
	KindForbidden
	// KindNotFound: the resource does not exist (404).
	KindNotFound
	// KindRateLimited: the gateway answered 429 and the retries are used up,
	// or at once without retries when its Retry-After is longer than
	// MaxRetryWait.
	KindRateLimited
	// KindServer: 5xx after the retries.
	KindServer
	// KindTimeout: no answer within the time limit.
	KindTimeout
	// KindNetwork: the gateway could not be reached (refused, reset, DNS, TLS).
	KindNetwork
	// KindInvalid: the request was rejected (other 4xx) or the answer is not
	// what the contract promises (wrong content type, broken JSON, too large).
	KindInvalid
	// KindCanceled: the caller gave up, e.g. the browser closed the connection.
	KindCanceled
)

// String names the kind for logs.
func (k Kind) String() string {
	switch k {
	case KindUnauthorized:
		return "unauthorized"
	case KindForbidden:
		return "forbidden"
	case KindNotFound:
		return "not_found"
	case KindRateLimited:
		return "rate_limited"
	case KindServer:
		return "server_error"
	case KindTimeout:
		return "timeout"
	case KindNetwork:
		return "network"
	case KindInvalid:
		return "invalid_response"
	case KindCanceled:
		return "canceled"
	}
	return "unknown"
}

// Message is the text a page may show for the kind. It never contains
// gateway details, hosts, tokens or secrets.
func (k Kind) Message() string {
	switch k {
	case KindUnauthorized:
		return "The gateway did not accept the viewer's credentials."
	case KindForbidden:
		return "The viewer is not allowed to read this from the gateway."
	case KindNotFound:
		return "The gateway does not have this item."
	case KindRateLimited:
		return "The gateway is busy. Try again in a moment."
	case KindServer:
		return "The gateway reported an error."
	case KindTimeout:
		return "The gateway did not answer in time."
	case KindNetwork:
		return "The gateway cannot be reached."
	case KindInvalid:
		return "The gateway sent an unexpected answer."
	case KindCanceled:
		return "The request was canceled."
	}
	return "The gateway request failed."
}

// Retryable reports whether trying again later can succeed, so a page offers
// a manual retry. Configuration and contract errors are not retryable.
func (k Kind) Retryable() bool {
	switch k {
	case KindRateLimited, KindServer, KindTimeout, KindNetwork:
		return true
	}
	return false
}

// Error is a failed gateway request. Error() is safe to log and to show: it
// holds only the kind and the status code. The underlying cause, which may
// name the gateway host, is reachable with Unwrap for diagnostics only.
type Error struct {
	Kind Kind
	// Status is the HTTP status of the last answer, 0 without one.
	Status int
	// RetryAfter is the wait the gateway asked for in Retry-After with the
	// last answer, whatever its status; 0 if none.
	RetryAfter time.Duration
	// Attempts is how many requests were sent for this call; 0 when it failed
	// without one, e.g. during the cooldown after rejected credentials.
	Attempts int
	cause    error
}

func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("gateway: %s (status %d)", e.Kind, e.Status)
	}
	return "gateway: " + e.Kind.String()
}

func (e *Error) Unwrap() error { return e.cause }

// KindOf returns the kind of a gateway error, and 0 for any other error.
func KindOf(err error) Kind {
	var gwErr *Error
	if errors.As(err, &gwErr) {
		return gwErr.Kind
	}
	return 0
}
