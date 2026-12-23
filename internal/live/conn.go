// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package live is the viewer's client of the gateway's WebSocket for value
// changes (spec 3.11, 4.6, D15).
//
// The connection is read-only by construction: the only request this package
// can send is "subscribe", and the token is the viewer's gateway token with
// the read scope. There is no write action and no code path that builds one.
// Gateway messages are decoded defensively; text from the gateway is never
// part of an error.
package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	// Subprotocol is mandatory at the gateway.
	Subprotocol = "gw.knx.org"

	// CloseTokenExpired is the code with which the gateway closes a
	// connection whose access token has expired.
	CloseTokenExpired = 4401

	defaultDialTimeout = 10 * time.Second
	// The gateway pings every 30 seconds; three missed pings mean the peer or
	// the path to it is gone.
	defaultIdleTimeout = 90 * time.Second
	writeTimeout       = 10 * time.Second

	readLimit = 1 << 20
	// A subscribe request names this many datapoints at most, so a large
	// installation does not need one oversized frame.
	subscribeBatch = 500
)

var (
	// ErrTokenExpired: the gateway closed the connection because the access
	// token expired. Dial again with a new token at once.
	ErrTokenExpired = errors.New("live: the access token expired")
	// ErrIdle: the gateway sent nothing, not even a heartbeat, within the
	// idle timeout.
	ErrIdle = errors.New("live: no message from the gateway")
	// ErrClosed: the connection ended in any other way.
	ErrClosed = errors.New("live: connection closed")
)

// Config configures Dial.
type Config struct {
	// Gateway provides the URL, the token and the HTTP client.
	Gateway *gateway.Client
	// DialTimeout limits the upgrade request, default 10s.
	DialTimeout time.Duration
	// IdleTimeout is how long Next waits for any message, heartbeats
	// included, default 90s.
	IdleTimeout time.Duration
}

// Conn is an open connection to the gateway. Next must be called from one
// goroutine at a time; Subscribe and Close may be called concurrently with it.
type Conn struct {
	ws          *websocket.Conn
	idleTimeout time.Duration
	lastRead    atomic.Int64 // Unix nanoseconds
}

// Dial opens the connection. A failure is a *gateway.Error: unauthorized,
// forbidden and not-found answers to the upgrade are permanent (Retryable is
// false) and mean the gateway does not allow this client the live updates;
// network, timeout and server errors can be retried later.
func Dial(ctx context.Context, cfg Config) (*Conn, error) {
	gw := cfg.Gateway
	if gw == nil {
		return nil, errors.New("live: a gateway client is required")
	}
	dialTimeout := cfg.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}
	idle := cfg.IdleTimeout
	if idle <= 0 {
		idle = defaultIdleTimeout
	}

	token, err := gw.Token(ctx)
	if err != nil {
		return nil, err
	}
	ws, status, err := dialOnce(ctx, gw, token, dialTimeout)
	if status == http.StatusUnauthorized {
		// The token may have expired or the gateway forgot it: renew once,
		// as a REST call does.
		if token, err = gw.RenewToken(ctx, token); err != nil {
			return nil, err
		}
		ws, status, err = dialOnce(ctx, gw, token, dialTimeout)
	}
	if err != nil {
		return nil, upgradeError(ctx, err, status)
	}
	if ws.Subprotocol() != Subprotocol {
		_ = ws.Close(websocket.StatusProtocolError, "")
		return nil, &gateway.Error{Kind: gateway.KindInvalid}
	}
	ws.SetReadLimit(readLimit)
	c := &Conn{ws: ws, idleTimeout: idle}
	c.lastRead.Store(time.Now().UnixNano())
	return c, nil
}

// dialOnce sends one upgrade request. status is the HTTP status of a refused
// upgrade, 0 otherwise.
func dialOnce(ctx context.Context, gw *gateway.Client, token string, timeout time.Duration) (*websocket.Conn, int, error) {
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ws, resp, err := websocket.Dial(dialCtx, gw.WebSocketURL(), &websocket.DialOptions{
		HTTPClient:   gw.HTTPClient(),
		HTTPHeader:   http.Header{"Authorization": {"Bearer " + token}},
		Subprotocols: []string{Subprotocol},
	})
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		return nil, status, err
	}
	return ws, 0, nil
}

// upgradeError maps a failed upgrade to the kinds of the gateway package. The
// cause is dropped: it may name the gateway host.
func upgradeError(ctx context.Context, err error, status int) error {
	var kind gateway.Kind
	switch {
	case status == http.StatusUnauthorized:
		kind = gateway.KindUnauthorized
	case status == http.StatusForbidden:
		kind = gateway.KindForbidden
	case status == http.StatusNotFound:
		kind = gateway.KindNotFound
	case status == http.StatusTooManyRequests:
		kind = gateway.KindRateLimited
	case status >= 500:
		kind = gateway.KindServer
	case status != 0:
		kind = gateway.KindInvalid
	case ctx.Err() != nil:
		return &gateway.Error{Kind: contextKind(ctx)}
	case errors.Is(err, context.DeadlineExceeded):
		kind = gateway.KindTimeout
	default:
		kind = gateway.KindNetwork
	}
	return &gateway.Error{Kind: kind, Status: status}
}

func contextKind(ctx context.Context) gateway.Kind {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return gateway.KindTimeout
	}
	return gateway.KindCanceled
}

// subscribeRequest is the only request the viewer sends.
type subscribeRequest struct {
	Action string          `json:"action"`
	Items  []subscribeItem `json:"items"`
}

type subscribeItem struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// Subscribe asks for the value changes of the datapoints with these resource
// IDs. The gateway skips IDs it does not know and IDs already subscribed on
// this connection, so the whole list can be sent again after it changed. A
// subscription lasts as long as the connection.
func (c *Conn) Subscribe(ctx context.Context, ids []string) error {
	for len(ids) > 0 {
		batch := ids[:min(subscribeBatch, len(ids))]
		ids = ids[len(batch):]

		req := subscribeRequest{Action: "subscribe", Items: make([]subscribeItem, len(batch))}
		for i, id := range batch {
			req.Items[i] = subscribeItem{ID: id, Type: "datapoint"}
		}
		data, err := json.Marshal(req)
		if err != nil {
			return err
		}
		writeCtx, cancel := context.WithTimeout(ctx, writeTimeout)
		err = c.ws.Write(writeCtx, websocket.MessageText, data)
		cancel()
		if err != nil {
			return c.readError(ctx, err)
		}
	}
	return nil
}

// Next returns the next message the viewer uses. It fails with ErrTokenExpired
// when the gateway closes the connection for an expired token, ErrIdle when
// nothing arrives within the idle timeout, ctx.Err() when ctx ends, and
// ErrClosed otherwise. After an error the connection is unusable.
func (c *Conn) Next(ctx context.Context) (Message, error) {
	for {
		readCtx, cancel := context.WithTimeout(ctx, c.idleTimeout)
		_, data, err := c.ws.Read(readCtx)
		idle := readCtx.Err() != nil && ctx.Err() == nil
		cancel()
		if err != nil {
			if idle {
				_ = c.ws.CloseNow()
				return Message{}, ErrIdle
			}
			return Message{}, c.readError(ctx, err)
		}
		c.lastRead.Store(time.Now().UnixNano())
		if msg, ok := decodeMessage(data); ok {
			return msg, nil
		}
	}
}

// Quiet returns how long ago the last message, heartbeats included, arrived.
func (c *Conn) Quiet() time.Duration {
	return time.Since(time.Unix(0, c.lastRead.Load()))
}

func (c *Conn) readError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if websocket.CloseStatus(err) == CloseTokenExpired {
		return ErrTokenExpired
	}
	// The cause may name the gateway host; it stays out of the error text.
	return fmt.Errorf("%w (%s)", ErrClosed, closeReason(err))
}

func closeReason(err error) string {
	if code := websocket.CloseStatus(err); code != -1 {
		return fmt.Sprintf("close code %d", code)
	}
	return "connection error"
}

// Close ends the connection and releases it.
func (c *Conn) Close() error {
	return c.ws.Close(websocket.StatusNormalClosure, "")
}

// CloseNow drops the connection without the closing handshake, for a
// connection that is already broken or no longer wanted.
func (c *Conn) CloseNow() error {
	return c.ws.CloseNow()
}
