// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gatewaytest

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	websocketPath     = "/messaging/ws"
	websocketProtocol = "gw.knx.org"
)

// WithManageOnlyWebSocket makes the fake answer as a gateway before the scope
// correction of #138: the upgrade needs the scope manage, so a client with
// the read scope is refused with 403.
func WithManageOnlyWebSocket() Option { return func(s *Server) { s.ws.manageOnly = true } }

// WithSilentWebSocket makes the fake never answer a subscribe.
func WithSilentWebSocket() Option { return func(s *Server) { s.ws.silent = true } }

// WithWebSocketPing sets the interval of the heartbeat message, default 30s
// as the gateway's.
func WithWebSocketPing(d time.Duration) Option { return func(s *Server) { s.ws.ping = d } }

// wsState is the state of the WebSocket endpoint; its zero value works.
type wsState struct {
	manageOnly bool
	silent     bool
	ping       time.Duration

	mu      sync.Mutex
	clients map[*wsClient]struct{}
	actions []string
}

// wsClient is one open connection.
type wsClient struct {
	conn *websocket.Conn
	subs map[string]bool
	// order keeps an update from overtaking the answer to the subscribe it
	// belongs to: the gateway always sends the answer first.
	order sync.Mutex
}

// WebSocketClients returns the number of open WebSocket connections.
func (s *Server) WebSocketClients() int {
	s.ws.mu.Lock()
	defer s.ws.mu.Unlock()
	return len(s.ws.clients)
}

// WebSocketSubscriptions returns the resource IDs subscribed on all open
// connections, one entry per subscription, sorted.
func (s *Server) WebSocketSubscriptions() []string {
	s.ws.mu.Lock()
	defer s.ws.mu.Unlock()
	var ids []string
	for c := range s.ws.clients {
		for id := range c.subs {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// WebSocketActions returns the "action" of every request the WebSocket
// connections received, in order.
func (s *Server) WebSocketActions() []string {
	s.ws.mu.Lock()
	defer s.ws.mu.Unlock()
	return slices.Clone(s.ws.actions)
}

// Emit sends an update for the datapoint with this resource ID to every
// connection that subscribed to it and returns how many it reached.
func (s *Server) Emit(id, value string) int {
	s.mu.Lock()
	var dp map[string]any
	for _, candidate := range s.datapoints {
		if candidate["id"] == id {
			dp = candidate
		}
	}
	s.mu.Unlock()

	meta := map[string]any{}
	if dp != nil {
		meta, _ = dp["meta"].(map[string]any)
	}
	payload, _ := json.Marshal(map[string]any{
		"type": "update",
		"data": []map[string]any{{
			"id":   id,
			"type": "datapoint",
			"attributes": map[string]any{
				"value":     value,
				"valueType": "string",
				"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
			},
			"meta": map[string]any{"datapointId": meta["datapointId"], "ga": meta["ga"], "dpt": meta["dpt"]},
		}},
	})
	return s.send(string(payload), id)
}

// EmitRaw sends the text to every open connection, for messages the gateway
// would not normally send.
func (s *Server) EmitRaw(payload string) int { return s.send(payload, "") }

// send writes to the connections subscribed to id, or to all if id is "".
func (s *Server) send(payload, id string) int {
	s.ws.mu.Lock()
	var targets []*wsClient
	for c := range s.ws.clients {
		if id == "" || c.subs[id] {
			targets = append(targets, c)
		}
	}
	s.ws.mu.Unlock()

	n := 0
	for _, c := range targets {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		c.order.Lock()
		if c.conn.Write(ctx, websocket.MessageText, []byte(payload)) == nil {
			n++
		}
		c.order.Unlock()
		cancel()
	}
	return n
}

// CloseWebSockets closes every open connection with the code, as the gateway
// closes one whose token expired (4401). The connections count as closed at once,
// so a test that waits for the next one does not see their subscriptions.
func (s *Server) CloseWebSockets(code int, reason string) {
	s.ws.mu.Lock()
	var targets []*wsClient
	for c := range s.ws.clients {
		targets = append(targets, c)
	}
	clear(s.ws.clients)
	s.ws.mu.Unlock()
	for _, c := range targets {
		// Close waits for the peer's answer, which only comes when it reads.
		go c.conn.Close(websocket.StatusCode(code), reason)
	}
}

// websocket serves the upgrade like the gateway: protocol first, then token,
// then scope. The fake's tokens have the scope read.
func (s *Server) websocket(w http.ResponseWriter, r *http.Request, rec Request) {
	if !strings.Contains(r.Header.Get("Sec-WebSocket-Protocol"), websocketProtocol) {
		writeJSON(w, http.StatusBadRequest, "application/vnd.api+json",
			errorBody(400, "Bad Request", "Header Sec-WebSocket-Protocol must be "+websocketProtocol+"."))
		return
	}
	if !rec.Authorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="KNX IoT", error="invalid_token"`)
		writeJSON(w, http.StatusUnauthorized, "application/vnd.api+json",
			errorBody(401, "Unauthorized", "The provided Bearer token is invalid or has expired."))
		return
	}
	if s.ws.manageOnly {
		writeJSON(w, http.StatusForbidden, "application/vnd.api+json",
			errorBody(403, "Forbidden", "Insufficient scope. Required: manage"))
		return
	}

	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	expiry := s.tokens[token]
	s.mu.Unlock()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{websocketProtocol}})
	if err != nil {
		return
	}
	client := &wsClient{conn: conn, subs: map[string]bool{}}
	s.ws.mu.Lock()
	if s.ws.clients == nil {
		s.ws.clients = map[*wsClient]struct{}{}
	}
	s.ws.clients[client] = struct{}{}
	s.ws.mu.Unlock()
	defer func() {
		s.ws.mu.Lock()
		delete(s.ws.clients, client)
		s.ws.mu.Unlock()
		_ = conn.CloseNow()
	}()

	ctx := r.Context()
	write := func(v any) {
		data, _ := json.Marshal(v)
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_ = conn.Write(wctx, websocket.MessageText, data)
	}
	write(map[string]any{"type": "welcome", "data": map[string]any{"protocol": websocketProtocol, "path": websocketPath, "scope": "read"}})

	// The gateway accepts a token until the end of its last second.
	expire := time.AfterFunc(time.Until(expiry)+time.Second, func() { _ = conn.Close(4401, "Access token expired") })
	defer expire.Stop()

	ping := s.ws.ping
	if ping <= 0 {
		ping = 30 * time.Second
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(ping)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				write(map[string]any{"type": "ping", "data": map[string]any{"serverTime": time.Now().Format(time.DateTime)}})
			case <-done:
				return
			}
		}
	}()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var msg struct {
			Action string `json:"action"`
			Items  []struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			} `json:"items"`
		}
		if json.Unmarshal(data, &msg) != nil {
			write(wsError("400", "Message must be valid JSON."))
			continue
		}
		s.ws.mu.Lock()
		s.ws.actions = append(s.ws.actions, msg.Action)
		s.ws.mu.Unlock()

		if s.ws.silent {
			continue
		}
		switch msg.Action {
		case "subscribe":
			if len(msg.Items) == 0 {
				write(wsError("422", "items[] is required for subscribe."))
				continue
			}
			known := map[string]bool{}
			for _, id := range s.DatapointIDs() {
				known[id] = true
			}
			subscribed := []map[string]string{}
			client.order.Lock()
			s.ws.mu.Lock()
			for _, item := range msg.Items {
				if item.Type != "datapoint" || !known[item.ID] || client.subs[item.ID] {
					continue
				}
				client.subs[item.ID] = true
				subscribed = append(subscribed, map[string]string{"id": item.ID, "type": "datapoint"})
			}
			s.ws.mu.Unlock()
			write(map[string]any{"type": "subscribed", "data": subscribed})
			client.order.Unlock()
		case "write":
			write(wsError("403", "Insufficient scope. Required: write"))
		default:
			write(wsError("400", "Unsupported action \""+msg.Action+"\"."))
		}
	}
}

func wsError(status, detail string) map[string]any {
	return map[string]any{"type": "error", "errors": []map[string]string{{"status": status, "detail": detail}}}
}
