package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectWidgetMCP(t *testing.T, write bool) (*server, *mcp.ClientSession, context.Context, string) {
	t.Helper()
	s, h := runtimeTestServer(t, "widget-admin", write)
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "widget-tests", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             ts.URL + "/mcp",
		HTTPClient:           &http.Client{Transport: bearerTransport{token: "widget-admin", base: http.DefaultTransport}},
		DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return s, session, ctx, ts.URL
}

func callWidgetMCP(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if result == nil || result.IsError {
		t.Fatalf("%s failed: %+v", name, result)
	}
	return result
}

func widgetToolJSON(t *testing.T, result *mcp.CallToolResult, out any) {
	t.Helper()
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("invalid structured result %s: %v", raw, err)
	}
}

func TestMCPWidgetsPartialEditingPreservesPrivateFieldsAndPersists(t *testing.T) {
	s, session, ctx, _ := connectWidgetMCP(t, true)
	site := s.store.Get().AllSites()[0]
	c := widgetTestConfig(`emit({text:"original"});`)
	c.Public, c.Layout, c.Theme, c.IntervalSeconds = false, "custom", "ocean", 180
	c.CustomHTML, c.CustomCSS, c.CustomJS = "<p>Original</p>", "p{color:green}", "render=()=>{};"
	c.Headers = map[string]string{"Authorization": "Bearer saved-header"}
	if err := s.widgets.Save(site.ID, &c); err != nil {
		t.Fatal(err)
	}
	var retrieved WidgetConfig
	widgetToolJSON(t, callWidgetMCP(t, ctx, session, "get_widget_config", map[string]any{"id": site.ID}), &retrieved)
	if !reflect.DeepEqual(retrieved, c) {
		t.Fatal("authenticated MCP could not read complete private configuration")
	}
	for _, patch := range []map[string]any{
		{"script": `emit({text:"changed"});`},
		{"custom_html": "<b>Changed</b>"},
		{"custom_css": "b{color:navy}"},
		{"custom_js": "render=(data)=>{};"},
		{"public": true},
		{"enabled": false},
		{"custom_html": ""},
	} {
		before, _ := s.widgets.Config(site.ID)
		callWidgetMCP(t, ctx, session, "update_widget_config", map[string]any{"id": site.ID, "config": patch})
		expectedRaw, err := json.Marshal(before)
		if err != nil {
			t.Fatal(err)
		}
		var expectedMap map[string]any
		if err := json.Unmarshal(expectedRaw, &expectedMap); err != nil {
			t.Fatal(err)
		}
		for key, value := range patch {
			expectedMap[key] = value
		}
		expectedRaw, _ = json.Marshal(expectedMap)
		var expected WidgetConfig
		if err := json.Unmarshal(expectedRaw, &expected); err != nil {
			t.Fatal(err)
		}
		after, _ := s.widgets.Config(site.ID)
		if !reflect.DeepEqual(after, expected) {
			t.Fatalf("partial update changed omitted fields: patch=%v", patch)
		}
		reopened, err := OpenWidgetManager(s.widgets.path, s.store)
		if err != nil {
			t.Fatal(err)
		}
		persisted, _ := reopened.Config(site.ID)
		if !reflect.DeepEqual(persisted, expected) {
			t.Fatal("MCP configuration did not survive reopening")
		}
	}
	callWidgetMCP(t, ctx, session, "update_widget_config", map[string]any{"id": site.ID, "config": map[string]any{"headers": map[string]string{}}})
	cleared, _ := s.widgets.Config(site.ID)
	if len(cleared.Headers) != 0 {
		t.Fatal("explicit empty headers did not clear them")
	}
	callWidgetMCP(t, ctx, session, "delete_widget_config", map[string]any{"id": site.ID})
	if _, ok := s.widgets.Config(site.ID); ok {
		t.Fatal("MCP delete retained card configuration")
	}
	if len(s.store.Get().AllSites()) != 2 {
		t.Fatal("deleting a card removed its navigation site")
	}
	var defaults WidgetConfig
	widgetToolJSON(t, callWidgetMCP(t, ctx, session, "get_widget_config", map[string]any{"id": site.ID}), &defaults)
	if defaults.Script != defaultWidgetConfig().Script || defaults.Enabled {
		t.Fatal("missing card did not return editor defaults")
	}
	callWidgetMCP(t, ctx, session, "update_widget_config", map[string]any{"id": site.ID, "config": map[string]any{"enabled": true, "custom_css": "p{color:blue}"}})
	created, ok := s.widgets.Config(site.ID)
	if !ok || !created.Enabled || created.Script != defaults.Script || created.CustomCSS != "p{color:blue}" {
		t.Fatal("new card did not use defaults for omitted fields")
	}
}

func TestMCPWidgetTestUsesSavedHeadersAndSystemVariablesWithoutSaving(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer kept-private" {
			t.Error("MCP test lost saved private headers")
			http.Error(w, "authentication failed", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"count":9}`))
	}))
	defer upstream.Close()
	s, session, ctx, _ := connectWidgetMCP(t, true)
	site := s.store.Get().AllSites()[0]
	originalURL := site.URL
	site.URL = upstream.URL
	if err := s.store.UpdateSiteGroups("Services", originalURL, site, []string{"Services"}); err != nil {
		t.Fatal(err)
	}
	status := Status{State: "up", Code: 200, LatencyMs: 17, CheckedAt: time.Now().UTC()}
	s.mon.mu.Lock()
	s.mon.status[site.URL] = status
	s.mon.mu.Unlock()
	c := widgetTestConfig(`emit({text:"saved"});`)
	c.Headers = map[string]string{"Authorization": "Bearer kept-private"}
	if err := s.widgets.Save(site.ID, &c); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(s.widgets.path)
	if err != nil {
		t.Fatal(err)
	}
	script := `emit({count:http.getJSON("/").count,name:lan_name,group:lan_group,status:lan_status,delay:lan_delay,variable:variables.lan_id,alias:lan.id});`
	result := callWidgetMCP(t, ctx, session, "test_widget", map[string]any{"id": site.ID, "config": map[string]any{"script": script}})
	var output struct {
		Data map[string]any `json:"data"`
	}
	widgetToolJSON(t, result, &output)
	if output.Data["count"] != float64(9) || output.Data["name"] != site.Name || output.Data["group"] != "Services" || output.Data["status"] != "up" || output.Data["delay"] != float64(17) || output.Data["variable"] != site.ID || output.Data["alias"] != site.ID {
		t.Fatalf("MCP test lost data or system variables: %+v", output.Data)
	}
	var savedOutput struct {
		Data map[string]any `json:"data"`
	}
	widgetToolJSON(t, callWidgetMCP(t, ctx, session, "test_widget", map[string]any{"id": site.ID}), &savedOutput)
	if savedOutput.Data["text"] != "saved" {
		t.Fatal("test without overrides did not use saved collector")
	}
	after, err := os.ReadFile(s.widgets.path)
	if err != nil || string(after) != string(saved) {
		t.Fatal("test_widget saved temporary overrides")
	}
	if _, exists := s.widgets.results[site.ID]; exists {
		t.Fatal("test_widget published a temporary result")
	}
	callWidgetMCP(t, ctx, session, "refresh_widgets", map[string]any{})
	select {
	case <-s.widgets.kick:
	default:
		t.Fatal("refresh_widgets did not request collection")
	}
}

func TestMCPWidgetErrorsAreBoundedAndDoNotWrite(t *testing.T) {
	s, session, ctx, _ := connectWidgetMCP(t, true)
	site := s.store.Get().AllSites()[0]
	c := widgetTestConfig(`emit({text:"saved"});`)
	c.Headers = map[string]string{"Authorization": "credential-sentinel"}
	if err := s.widgets.Save(site.ID, &c); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(s.widgets.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, patch := range []map[string]any{
		{"interval_seconds": -1}, {"layout": "invalid"}, {"script": "emit({"},
		{"headers": map[string]string{"Host": "other.example"}}, {"custom_css": strings.Repeat("x", (32<<10)+1)},
	} {
		for _, name := range []string{"update_widget_config", "test_widget"} {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{"id": site.ID, "config": patch}})
			if err == nil && (result == nil || !result.IsError) {
				t.Fatalf("%s accepted invalid config %v", name, patch)
			}
		}
	}
	for _, script := range []string{`throw new Error("credential-sentinel");`, `emit({text:"x".repeat(8193)});`, `while(true){}`} {
		start := time.Now()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "test_widget", Arguments: map[string]any{"id": site.ID, "config": map[string]any{"script": script}}})
		if err != nil || result == nil || !result.IsError || time.Since(start) > 5*time.Second {
			t.Fatalf("script limits not enforced: result=%+v err=%v", result, err)
		}
		raw, _ := json.Marshal(result)
		if strings.Contains(string(raw), "credential-sentinel") || !strings.Contains(string(raw), "Script failed, timed out, or emitted unsupported data") {
			t.Fatalf("MCP exposed script or credential details: %s", raw)
		}
	}
	s.widgets.slots <- struct{}{}
	s.widgets.slots <- struct{}{}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "test_widget", Arguments: map[string]any{"id": site.ID}})
	<-s.widgets.slots
	<-s.widgets.slots
	if err != nil || result == nil || !result.IsError {
		t.Fatal("MCP test exceeded shared worker slots")
	}
	after, err := os.ReadFile(s.widgets.path)
	if err != nil || string(before) != string(after) {
		t.Fatal("failed update or test wrote private configuration")
	}
	for _, name := range []string{"get_widget_config", "update_widget_config", "test_widget", "delete_widget_config"} {
		args := map[string]any{"id": "nonexistent"}
		if name == "update_widget_config" {
			args["config"] = map[string]any{}
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err == nil && (result == nil || !result.IsError) {
			t.Fatalf("%s accepted a missing site", name)
		}
	}
	s.widgets = nil
	for _, name := range []string{"get_widget_config", "update_widget_config", "test_widget", "delete_widget_config", "refresh_widgets"} {
		args := map[string]any{"id": site.ID}
		if name == "update_widget_config" {
			args["config"] = map[string]any{}
		}
		if name == "refresh_widgets" {
			args = map[string]any{}
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || result == nil || !result.IsError {
			t.Fatalf("%s accepted missing widget manager", name)
		}
	}
}

func TestMCPWidgetToolsAbsentFromReadModeAndRequireHTTPAuthentication(t *testing.T) {
	s, session, ctx, endpoint := connectWidgetMCP(t, false)
	tokens := []string{"", "wrong-token"}
	for _, token := range tokens {
		client := mcp.NewClient(&mcp.Implementation{Name: "anonymous", Version: "1"}, nil)
		_, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint:             endpoint + "/mcp",
			HTTPClient:           &http.Client{Transport: bearerTransport{token: token, base: http.DefaultTransport}},
			DisableStandaloneSSE: true, MaxRetries: -1,
		}, nil)
		if err == nil {
			t.Fatal("MCP endpoint accepted missing or invalid authentication")
		}
	}
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 3 {
		t.Fatalf("read mode tool list = %+v, %v", list, err)
	}
	for _, name := range []string{"get_widget_config", "update_widget_config", "test_widget", "delete_widget_config", "refresh_widgets"} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{"id": s.store.Get().AllSites()[0].ID, "config": map[string]any{}}})
		if err == nil && (result == nil || !result.IsError) {
			t.Fatalf("guessed private tool %s is available in read mode", name)
		}
	}
}
