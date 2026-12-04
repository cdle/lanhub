package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearerTransport struct {
	token string
	base  http.RoundTripper
}

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(r)
}

func connectTestMCP(t *testing.T, endpoint, token string) (context.Context, *mcp.ClientSession) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "lanhub-test", Version: "1"}, nil)
	httpClient := &http.Client{Transport: bearerTransport{token: token, base: http.DefaultTransport}}
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: httpClient, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return ctx, session
}

func callTestMCP(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	if result.IsError {
		t.Fatalf("call %s returned tool failure: %+v", name, result.Content)
	}
	if result.StructuredContent == nil {
		t.Fatalf("%s missing structured result", name)
	}
	return result
}

func TestMCPReadOnlyRoundTripAndResources(t *testing.T) {
	s, h := runtimeTestServer(t, "", false)
	web := httptest.NewServer(h)
	defer web.Close()
	ctx, session := connectTestMCP(t, web.URL+"/mcp", "")
	if got := session.InitializeResult().ServerInfo.Name; got != "lanhub" {
		t.Fatalf("server=%q", got)
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 3 {
		t.Fatalf("read-only tools=%d", len(tools.Tools))
	}
	for _, tool := range tools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("missing read-only annotation: %s", tool.Name)
		}
	}
	result := callTestMCP(t, ctx, session, "search_sites", map[string]any{"query": "alpha", "group": "Services"})
	raw, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(raw), "alpha.example") || strings.Contains(string(raw), "beta.example") {
		t.Fatalf("search=%s", raw)
	}
	callTestMCP(t, ctx, session, "list_sites", map[string]any{})
	callTestMCP(t, ctx, session, "get_status", map[string]any{"url": "https://alpha.example/"})
	resources, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resources.Resources) != 2 {
		t.Fatalf("resources=%d", len(resources.Resources))
	}
	for _, resource := range resources.Resources {
		result, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: resource.URI})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Contents) != 1 || !json.Valid([]byte(result.Contents[0].Text)) {
			t.Fatalf("invalid resource %+v", result)
		}
	}
	before := s.store.Hash()
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "add_site", Arguments: map[string]any{"group": "Services", "site": map[string]string{"name": "No", "url": "https://no.example/"}}})
	if err == nil && !result.IsError {
		t.Fatal("guessed mutation was accepted in read-only mode")
	}
	if s.store.Hash() != before {
		t.Fatal("read-only MCP changed configuration")
	}
}

func TestMCPAuthenticatedWriteRoundTrip(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", true)
	web := httptest.NewServer(h)
	defer web.Close()
	for _, token := range []string{"", "wrong"} {
		r, err := http.NewRequest(http.MethodPost, web.URL+"/mcp", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+token)
		response, err := web.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("MCP token=%q status=%d", token, response.StatusCode)
		}
	}
	ctx, session := connectTestMCP(t, web.URL+"/mcp", "secret")
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 14 {
		t.Fatalf("write tools=%d", len(tools.Tools))
	}
	callTestMCP(t, ctx, session, "add_site", map[string]any{"groups": []string{"MCP"}, "site": map[string]any{"name": "New", "url": "https://new.example/", "monitor": false}})
	callTestMCP(t, ctx, session, "update_site", map[string]any{"group": "MCP", "url": "https://new.example/", "groups": []string{"Moved"}, "site": map[string]any{"name": "Changed", "url": "https://changed.example/", "monitor": false}})
	if got := s.matchingSites("Moved", ""); len(got) != 1 || got[0].Name != "Changed" {
		t.Fatalf("updated site=%+v", got)
	}
	callTestMCP(t, ctx, session, "record_visit", map[string]any{"url": "https://changed.example/"})
	if got := s.visits.Top(s.store.Get()); len(got) != 1 || got[0].Count != 1 {
		t.Fatalf("visit=%+v", got)
	}
	callTestMCP(t, ctx, session, "reset_visits", map[string]any{"url": "https://changed.example/"})
	if len(s.visits.Top(s.store.Get())) != 0 {
		t.Fatal("reset did not persist")
	}
	callTestMCP(t, ctx, session, "check_sites", map[string]any{})
	callTestMCP(t, ctx, session, "delete_site", map[string]any{"group": "Moved", "url": "https://changed.example/"})
	if s.visitSiteExists("https://changed.example/") {
		t.Fatal("delete did not persist")
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "record_visit", Arguments: map[string]any{"url": "https://unconfigured.example/"}})
	if err != nil || !result.IsError {
		t.Fatalf("unconfigured visit result=%+v error=%v", result, err)
	}
}
