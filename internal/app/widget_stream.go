package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Each viewer gets at most one pending notification. It reads a fresh filtered
// snapshot when ready, so a slow client cannot queue old private values or block
// another client or the collector workers.
type widgetSubscriber struct {
	updates chan struct{}
	cancel  context.CancelFunc
}

func (m *WidgetManager) wakeAutomatic() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *WidgetManager) subscribe(cancel context.CancelFunc) *widgetSubscriber {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	sub := &widgetSubscriber{updates: make(chan struct{}, 1), cancel: cancel}
	m.subscribers[sub] = struct{}{}
	sub.updates <- struct{}{} // Every connection first receives current views.
	m.wakeAutomatic()
	return sub
}

func (m *WidgetManager) unsubscribe(sub *widgetSubscriber) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.subscribers, sub)
	if len(m.subscribers) == 0 && m.autoCancel != nil {
		m.autoCancel()
	}
}

func (m *WidgetManager) notifySubscribersLocked() {
	for sub := range m.subscribers {
		select {
		case sub.updates <- struct{}{}:
		default:
		}
	}
}

func (m *WidgetManager) notifySubscribers() {
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.notifySubscribersLocked()
}

func (m *WidgetManager) closeSubscribers() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	if m.autoCancel != nil {
		m.autoCancel()
	}
	for sub := range m.subscribers {
		sub.cancel()
	}
}

func (s *server) handleWidgetStream(w http.ResponseWriter, r *http.Request) {
	if s.widgets == nil {
		http.Error(w, "information cards unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	// The shared Host/Origin guard runs first, and Accept also enforces a
	// same-origin WebSocket handshake. No cross-origin exception is granted.
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(16 << 10)
	// Hijacked connections must not inherit net/http's request timeouts.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	initCtx, initCancel := context.WithTimeout(ctx, 5*time.Second)
	typ, raw, err := conn.Read(initCtx)
	initCancel()
	if err != nil {
		return
	}
	var init struct {
		Type  string `json:"type"`
		Token string `json:"token"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if typ != websocket.MessageText || dec.Decode(&init) != nil || dec.Decode(new(any)) != io.EOF || init.Type != "subscribe" {
		_ = conn.Close(websocket.StatusPolicyViolation, "expected subscription")
		return
	}
	// Browsers cannot set Authorization headers on WebSocket requests. Send
	// the token in the first frame instead of exposing it in a URL or logs.
	authRequest := r.Clone(ctx)
	authRequest.Header = make(http.Header)
	authRequest.Header.Set("X-LanHub-Token", init.Token)
	authorized := s.authorized(authRequest)
	ctx = conn.CloseRead(ctx) // Process close/ping/pong; reject more data frames.
	sub := s.widgets.subscribe(cancel)
	if sub == nil {
		return
	}
	defer s.widgets.unsubscribe(sub)
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sub.updates:
			writeCtx, writeCancel := context.WithTimeout(ctx, 5*time.Second)
			err := wsjson.Write(writeCtx, conn, map[string]any{"widgets": s.widgets.Views(authorized)})
			writeCancel()
			if err != nil {
				return
			}
		case <-heartbeat.C:
			pingCtx, pingCancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Ping(pingCtx)
			pingCancel()
			if err != nil {
				return
			}
		}
	}
}
