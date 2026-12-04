package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func widgetStreamUntil(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(description)
}

func runWidgetManager(t *testing.T, manager *WidgetManager) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); manager.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("widget manager did not stop")
		}
	})
}

func widgetSubscriberCount(m *WidgetManager) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.subscribers)
}

type widgetStreamTestClient struct {
	conn   *websocket.Conn
	frames chan map[string]WidgetView
	errors chan error
	cancel context.CancelFunc
}

func openWidgetTestStream(t *testing.T, base, token string) *widgetStreamTestClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+"/api/widgets/ws", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{base}}})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	conn.SetReadLimit(4 << 20)
	client := &widgetStreamTestClient{conn: conn, frames: make(chan map[string]WidgetView, 32), errors: make(chan error, 1), cancel: cancel}
	t.Cleanup(client.close)
	if err := wsjson.Write(ctx, conn, map[string]any{"type": "subscribe", "token": token}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			var frame struct {
				Widgets map[string]WidgetView `json:"widgets"`
			}
			if err := wsjson.Read(ctx, conn, &frame); err != nil {
				client.errors <- err
				return
			}
			select {
			case client.frames <- frame.Widgets:
			case <-ctx.Done():
				return
			}
		}
	}()
	return client
}

func (client *widgetStreamTestClient) close() {
	client.cancel()
	_ = client.conn.CloseNow()
}

func (client *widgetStreamTestClient) until(t *testing.T, matches func(map[string]WidgetView) bool) map[string]WidgetView {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		select {
		case frame := <-client.frames:
			if matches(frame) {
				return frame
			}
		case err := <-client.errors:
			t.Fatalf("widget stream failed: %v", err)
		case <-timer.C:
			t.Fatal("timed out waiting for widget stream update")
		}
	}
}

func TestWidgetRefreshIntervalDefaultsAndOneSecondMinimum(t *testing.T) {
	if got := defaultWidgetConfig().IntervalSeconds; got != 30 {
		t.Fatalf("default interval = %d, want 30", got)
	}
	for _, interval := range []int{0, 1, 29, 30, 86400} {
		c := defaultWidgetConfig()
		c.IntervalSeconds = interval
		if err := validateWidgetConfig(&c); err != nil {
			t.Fatalf("interval %d rejected: %v", interval, err)
		}
		if interval == 0 && c.IntervalSeconds != 30 {
			t.Fatal("omitted interval did not normalize to 30")
		}
	}
}

func TestWidgetCollectorRequiresEmit(t *testing.T) {
	site := Site{ID: "emit-test", Name: "Emit test", URL: "https://example.test/"}
	for _, tc := range []struct {
		name, script, want string
		invalid            bool
	}{
		{"emit", `emit({text:"emitted"});`, `{"text":"emitted"}`, false},
		{"return without emit", `return {text:"returned"};`, "", true},
		{"no output", `const text = "unused";`, "", true},
		{"expression without emit", `({text:"expression"});`, "", true},
		{"last emission", `emit({text:"first"}); emit({text:"final"});`, `{"text":"final"}`, false},
		{"return value is ignored", `emit({text:"emitted"}); return {text:"returned"};`, `{"text":"emitted"}`, false},
		{"missing data", `emit();`, "", true},
		{"primitive", `emit("value");`, "", true},
		{"promise", `emit(Promise.resolve({text:"async"}));`, "", true},
		{"failed execution", `emit({text:"partial"}); throw new Error("failed");`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := executeWidget(context.Background(), site, widgetTestConfig(tc.script), false)
			if tc.invalid {
				if err == nil || len(data) != 0 {
					t.Fatalf("invalid emission succeeded: %s (%v)", data, err)
				}
				return
			}
			if err != nil || string(data) != tc.want {
				t.Fatalf("collector output = %s (%v), want %s", data, err, tc.want)
			}
		})
	}
}

func TestWidgetStreamSharesCollectionAndPausesWithoutViewers(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"count":%d}`, calls.Add(1))
	}))
	defer upstream.Close()
	store, _ := configTestStore(t, Config{Groups: []Group{{Name: "Services", Sites: []Site{{ID: "counter", Name: "Counter", URL: upstream.URL}}}}})
	s := &server{store: store, mon: NewMonitor(store), token: "secret"}
	h, err := s.handler(false)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(h)
	defer api.Close()
	id := store.Get().AllSites()[0].ID
	c := widgetTestConfig(`emit({text:String(http.getJSON("/").count)});`)
	c.IntervalSeconds = 1
	if err := s.widgets.Save(id, &c); err != nil {
		t.Fatal(err)
	}
	runWidgetManager(t, s.widgets)
	time.Sleep(1150 * time.Millisecond)
	if got := calls.Load(); got != 0 {
		t.Fatalf("startup/config save ran %d collectors without viewers", got)
	}
	first := openWidgetTestStream(t, api.URL, "secret")
	frame := first.until(t, func(v map[string]WidgetView) bool { return len(v[id].Data) > 0 })
	firstData := string(frame[id].Data)
	second := openWidgetTestStream(t, api.URL, "secret")
	second.until(t, func(v map[string]WidgetView) bool { return string(v[id].Data) == firstData })
	if got := calls.Load(); got != 1 {
		t.Fatalf("second viewer duplicated collection: %d calls", got)
	}
	next := first.until(t, func(v map[string]WidgetView) bool { return len(v[id].Data) > 0 && string(v[id].Data) != firstData })
	second.until(t, func(v map[string]WidgetView) bool { return string(v[id].Data) == string(next[id].Data) })
	if got := calls.Load(); got != 2 {
		t.Fatalf("one-second refresh was not shared: %d calls", got)
	}
	first.close()
	widgetStreamUntil(t, "first subscriber did not leave", func() bool { return widgetSubscriberCount(s.widgets) == 1 })
	second.until(t, func(v map[string]WidgetView) bool {
		return len(v[id].Data) > 0 && string(v[id].Data) != string(next[id].Data)
	})
	second.close()
	widgetStreamUntil(t, "last subscriber did not leave", func() bool { return widgetSubscriberCount(s.widgets) == 0 })
	before := calls.Load()
	time.Sleep(1150 * time.Millisecond)
	if got := calls.Load(); got != before {
		t.Fatalf("collector continued after last disconnect: %d -> %d", before, got)
	}
	// Saving a changed collector offline also leaves it dormant.
	c.Script = `emit({text:"changed-"+http.getJSON("/").count});`
	if err := s.widgets.Save(id, &c); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if calls.Load() != before {
		t.Fatal("configuration save forced offline collection")
	}
	third := openWidgetTestStream(t, api.URL, "secret")
	third.until(t, func(v map[string]WidgetView) bool { return strings.Contains(string(v[id].Data), "changed-") })
	third.close()
	widgetStreamUntil(t, "reconnected subscriber did not leave", func() bool { return widgetSubscriberCount(s.widgets) == 0 })
	before = calls.Load()
	response := runtimeRequest(t, h, "POST", "/api/widgets/refresh?id="+id, nil, "secret", "127.0.0.1", "")
	if response.Code != http.StatusAccepted {
		t.Fatalf("manual refresh = %d", response.Code)
	}
	widgetStreamUntil(t, "explicit refresh did not execute without viewers", func() bool { return calls.Load() > before })
}

func TestWidgetStreamLastDisconnectCancelsAutomaticRequest(t *testing.T) {
	started := make(chan struct{}, 1)
	cancelled := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		cancelled <- struct{}{}
	}))
	defer upstream.Close()
	store, _ := configTestStore(t, Config{Groups: []Group{{Name: "Services", Sites: []Site{{ID: "slow", Name: "Slow", URL: upstream.URL}}}}})
	s := &server{store: store, mon: NewMonitor(store)}
	h, err := s.handler(false)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(h)
	defer api.Close()
	id := store.Get().AllSites()[0].ID
	c := widgetTestConfig(`emit(http.getJSON("/"));`)
	if err := s.widgets.Save(id, &c); err != nil {
		t.Fatal(err)
	}
	runWidgetManager(t, s.widgets)
	client := openWidgetTestStream(t, api.URL, "")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("collector did not start with a viewer")
	}
	client.close()
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("last disconnect did not cancel the upstream request")
	}
	widgetStreamUntil(t, "subscriber retained after close", func() bool { return widgetSubscriberCount(s.widgets) == 0 })
	if view := s.widgets.Views(true)[id]; view.Error != "" || len(view.Data) != 0 {
		t.Fatalf("disconnect cancellation published a result/error: %+v", view)
	}
}

func TestWidgetStreamSlowCardDoesNotDelayAnotherCardsInterval(t *testing.T) {
	started := make(chan struct{}, 1)
	var fastCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case started <- struct{}{}:
			default:
			}
			<-r.Context().Done()
			return
		}
		fmt.Fprintf(w, `{"count":%d}`, fastCalls.Add(1))
	}))
	defer upstream.Close()
	store, _ := configTestStore(t, Config{Groups: []Group{{Name: "Services", Sites: []Site{{ID: "slow", Name: "Slow", URL: upstream.URL + "/slow"}, {ID: "fast", Name: "Fast", URL: upstream.URL + "/fast"}}}}})
	s := &server{store: store, mon: NewMonitor(store)}
	h, err := s.handler(false)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(h)
	defer api.Close()
	var fastID string
	for _, site := range store.Get().AllSites() {
		c := widgetTestConfig(`emit(http.getJSON(site.url));`)
		c.Public = true
		c.IntervalSeconds = 1
		if err := s.widgets.Save(site.ID, &c); err != nil {
			t.Fatal(err)
		}
		if site.Name == "Fast" {
			fastID = site.ID
		}
	}
	runWidgetManager(t, s.widgets)
	client := openWidgetTestStream(t, api.URL, "")
	first := client.until(t, func(v map[string]WidgetView) bool { return len(v[fastID].Data) > 0 })
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("slow collector did not start")
	}
	before := time.Now()
	client.until(t, func(v map[string]WidgetView) bool {
		return len(v[fastID].Data) > 0 && string(v[fastID].Data) != string(first[fastID].Data)
	})
	if elapsed := time.Since(before); elapsed > 1800*time.Millisecond {
		t.Fatalf("fast card waited for the slow collector: %s", elapsed)
	}
	client.close()
}

func TestWidgetStreamProjectsAuthorizationAndBroadcastsConfigChanges(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", false)
	api := httptest.NewServer(h)
	defer api.Close()
	id := s.store.Get().AllSites()[0].ID
	c := widgetTestConfig(`emit({text:"private-output"});`)
	c.Public = false
	c.Headers = map[string]string{"Authorization": "private-header-sentinel"}
	if err := s.widgets.Save(id, &c); err != nil {
		t.Fatal(err)
	}
	s.widgets.collect(context.Background(), true)
	admin := openWidgetTestStream(t, api.URL, "secret")
	visitor := openWidgetTestStream(t, api.URL, "")
	wrong := openWidgetTestStream(t, api.URL, "wrong")
	admin.until(t, func(v map[string]WidgetView) bool { return strings.Contains(string(v[id].Data), "private-output") })
	for _, client := range []*widgetStreamTestClient{visitor, wrong} {
		views := client.until(t, func(v map[string]WidgetView) bool { return v[id].Locked })
		encoded, _ := json.Marshal(views)
		if strings.Contains(string(encoded), "private-output") || strings.Contains(string(encoded), "private-header-sentinel") || strings.Contains(string(encoded), "emit(") || len(views[id].Data) != 0 {
			t.Fatalf("stream leaked private collector information: %s", encoded)
		}
	}
	c.Public = true
	if err := s.widgets.Save(id, &c); err != nil {
		t.Fatal(err)
	}
	s.widgets.collect(context.Background(), true)
	visitor.until(t, func(v map[string]WidgetView) bool {
		return !v[id].Locked && strings.Contains(string(v[id].Data), "private-output")
	})
	c.Public = false
	if err := s.widgets.Save(id, &c); err != nil {
		t.Fatal(err)
	}
	views := visitor.until(t, func(v map[string]WidgetView) bool { return v[id].Locked })
	if len(views[id].Data) != 0 {
		t.Fatal("making a card private retained public data in its new projection")
	}
	if err := s.widgets.Save(id, nil); err != nil {
		t.Fatal(err)
	}
	admin.until(t, func(v map[string]WidgetView) bool { return len(v) == 0 })
	visitor.until(t, func(v map[string]WidgetView) bool { return len(v) == 0 })
}

func TestWidgetStreamRequiresSubscriptionAndRejectsCrossOrigin(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", false)
	api := httptest.NewServer(h)
	defer api.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	target := "ws" + strings.TrimPrefix(api.URL, "http") + "/api/widgets/ws"
	conn, response, err := websocket.Dial(ctx, target, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{"https://elsewhere.example"}}})
	if err == nil {
		conn.CloseNow()
		t.Fatal("cross-origin WebSocket accepted")
	}
	if response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin handshake response: %+v (%v)", response, err)
	}
	conn, _, err = websocket.Dial(ctx, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if got := widgetSubscriberCount(s.widgets); got != 0 {
		t.Fatalf("uninitialized socket activated scheduling: %d", got)
	}
	if err := wsjson.Write(ctx, conn, map[string]any{"type": "subscribe", "token": "secret", "unexpected": true}); err != nil {
		t.Fatal(err)
	}
	_, _, err = conn.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("invalid subscription did not fail closed: %v", err)
	}
	if got := widgetSubscriberCount(s.widgets); got != 0 {
		t.Fatalf("invalid subscription activated scheduling: %d", got)
	}
}

func TestWidgetStreamCSPAllowsOnlySameAuthorityAndKeepsRendererIsolated(t *testing.T) {
	_, h := runtimeTestServer(t, "secret", false)
	for _, host := range []string{"lanhub.example.test:8443", "127.0.0.1:8080", "[::1]:8080"} {
		response := runtimeRequest(t, h, "GET", "/", nil, "", host, "")
		if response.Code != http.StatusOK {
			t.Fatalf("document for %s returned %d", host, response.Code)
		}
		policy := response.Header().Get("Content-Security-Policy")
		want := "connect-src 'self' ws://" + host + " wss://" + host + ";"
		if !strings.Contains(policy, want) || strings.Contains(policy, "ws://*") || strings.Contains(policy, "wss://*") {
			t.Fatalf("document CSP did not restrict WebSockets to its authority: %s", policy)
		}
		response = runtimeRequest(t, h, "GET", "/widget-frame.html", nil, "", host, "")
		policy = response.Header().Get("Content-Security-Policy")
		if !strings.Contains(policy, "connect-src 'none'") || strings.Contains(policy, "ws://") || strings.Contains(policy, "wss://") {
			t.Fatalf("custom renderer gained WebSocket access: %s", policy)
		}
	}
}
