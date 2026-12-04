package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func multigroupAPISite(cfg Config, group, name string) (Site, bool) {
	for _, g := range cfg.Groups {
		if g.Name == group {
			for _, site := range g.Sites {
				if site.Name == name {
					return site, true
				}
			}
		}
	}
	return Site{}, false
}

func requireMultigroupAPISite(t *testing.T, cfg Config, group, name string) Site {
	t.Helper()
	site, ok := multigroupAPISite(cfg, group, name)
	if !ok {
		t.Fatalf("site %q missing from group %q: %+v", name, group, cfg.Groups)
	}
	return site
}

func multigroupSelector(group, siteURL string) string {
	return "/api/sites?" + url.Values{"group": {group}, "url": {siteURL}}.Encode()
}

func requireMultigroupHTTP(t *testing.T, h http.Handler, method, target string, body any, token string, want int) {
	t.Helper()
	w := runtimeRequest(t, h, method, target, body, token, "127.0.0.1", "")
	if w.Code != want {
		t.Fatalf("%s %s = %d, want %d: %s", method, target, w.Code, want, w.Body.String())
	}
}

func TestMultigroupHTTPSelectionLifecycle(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", false)
	payload := map[string]any{
		"groups": []string{" Primary ", "Primary", "Secondary"},
		"name":   "Shared", "url": "https://shared.example/", "tags": []string{"one", "two"},
	}
	before := s.store.Get()
	beforeHash := s.store.Hash()
	for _, token := range []string{"", "wrong"} {
		requireMultigroupHTTP(t, h, http.MethodPost, "/api/sites", payload, token, http.StatusUnauthorized)
		if !reflect.DeepEqual(s.store.Get(), before) || s.store.Hash() != beforeHash {
			t.Fatal("unauthorized plural add changed the configuration")
		}
	}
	requireMultigroupHTTP(t, h, http.MethodPost, "/api/sites", payload, "secret", http.StatusOK)
	cfg := s.store.Get()
	shared := requireMultigroupAPISite(t, cfg, "Primary", "Shared")
	other := requireMultigroupAPISite(t, cfg, "Secondary", "Shared")
	if shared.ID == "" || !reflect.DeepEqual(shared, other) || !reflect.DeepEqual(cfg.SiteGroups(shared.ID), []string{"Primary", "Secondary"}) {
		t.Fatalf("plural add did not create one shared site: %+v / %+v", shared, other)
	}
	// A separate logical site with the same URL must contribute to statistics.
	requireMultigroupHTTP(t, h, http.MethodPost, "/api/sites", map[string]any{
		"groups": []string{"Independent"}, "name": "Independent", "url": shared.URL,
	}, "secret", http.StatusOK)
	independent := requireMultigroupAPISite(t, s.store.Get(), "Independent", "Independent")
	if independent.ID == shared.ID {
		t.Fatal("same-URL independent site was linked automatically")
	}
	s.mon.mu.Lock()
	s.mon.status["https://alpha.example/"] = Status{State: "up", CheckedAt: time.Now()}
	s.mon.status["https://beta.example/"] = Status{State: "down", CheckedAt: time.Now()}
	s.mon.status[shared.URL] = Status{State: "up", CheckedAt: time.Now()}
	s.mon.mu.Unlock()
	w := runtimeRequest(t, h, http.MethodGet, "/api/data", nil, "", "127.0.0.1", "")
	var view dataView
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &view) != nil {
		t.Fatalf("invalid data response: %d %s", w.Code, w.Body.String())
	}
	if view.Stats.Total != 4 || view.Stats.Up != 3 || view.Stats.Down != 1 || view.Stats.Unknown != 0 {
		t.Fatalf("statistics did not count unique logical sites: %+v", view.Stats)
	}
	cardCount := 0
	for _, group := range view.Groups {
		for _, site := range group.Sites {
			if site.ID == shared.ID {
				cardCount++
				if !reflect.DeepEqual(site.Groups, []string{"Primary", "Secondary"}) || site.Status == nil || site.Status.State != "up" {
					t.Fatalf("card missing memberships or shared status: %+v", site)
				}
			}
		}
	}
	if cardCount != 2 {
		t.Fatalf("shared site has %d cards, want one per membership", cardCount)
	}

	updatedURL := "https://updated.example/"
	requireMultigroupHTTP(t, h, http.MethodPut, multigroupSelector("Primary", shared.URL), map[string]any{
		"groups": []string{"Secondary", "Third"}, "name": "Updated", "url": updatedURL,
		"desc": "new description", "icon": "server", "tags": []string{"new"}, "monitor": false,
	}, "secret", http.StatusOK)
	cfg = s.store.Get()
	updated := requireMultigroupAPISite(t, cfg, "Secondary", "Updated")
	if updated.ID != shared.ID || updated.URL != updatedURL || updated.Monitored() || !reflect.DeepEqual(updated, requireMultigroupAPISite(t, cfg, "Third", "Updated")) {
		t.Fatalf("plural update lost ID or failed to synchronize: %+v", cfg.Groups)
	}
	if !reflect.DeepEqual(cfg.SiteGroups(shared.ID), []string{"Secondary", "Third"}) {
		t.Fatalf("membership replacement = %v", cfg.SiteGroups(shared.ID))
	}
	reopened, err := OpenStore(s.store.path)
	if err != nil || !reflect.DeepEqual(reopened.Get(), cfg) {
		t.Fatalf("plural HTTP update did not persist: %v", err)
	}
	requireMultigroupHTTP(t, h, http.MethodDelete, multigroupSelector("Secondary", updatedURL), nil, "secret", http.StatusOK)
	if groups := s.store.Get().SiteGroups(shared.ID); !reflect.DeepEqual(groups, []string{"Third"}) {
		t.Fatalf("category deletion removed another membership: %v", groups)
	}
	if got := requireMultigroupAPISite(t, s.store.Get(), "Third", "Updated"); got.ID != shared.ID {
		t.Fatal("remaining category lost the shared ID")
	}
	requireMultigroupHTTP(t, h, http.MethodDelete, multigroupSelector("Third", updatedURL), nil, "secret", http.StatusOK)
	if groups := s.store.Get().SiteGroups(shared.ID); len(groups) != 0 {
		t.Fatalf("last category deletion retained memberships: %v", groups)
	}
}

func TestMultigroupHTTPRejectsUnsupportedPayloadsAndSelectors(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", false)
	before, err := os.ReadFile(s.store.path)
	if err != nil {
		t.Fatal(err)
	}
	beforeCfg, beforeHash := s.store.Get(), s.store.Hash()
	assertUnchanged := func(t *testing.T) {
		t.Helper()
		after, readErr := os.ReadFile(s.store.path)
		if readErr != nil || !bytes.Equal(before, after) || !reflect.DeepEqual(s.store.Get(), beforeCfg) || s.store.Hash() != beforeHash {
			t.Fatal("rejected request changed disk or active configuration")
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		target := "/api/sites"
		if method == http.MethodPut {
			target = multigroupSelector("Services", "https://alpha.example/")
		}
		for _, shape := range []string{"missing groups", "null groups", "empty groups", "singular group", "singular and plural group", "string tags"} {
			t.Run(method+" "+shape, func(t *testing.T) {
				payload := map[string]any{"name": "Rejected", "url": "https://rejected.example/"}
				switch shape {
				case "null groups":
					payload["groups"] = nil
				case "empty groups":
					payload["groups"] = []string{}
				case "singular group":
					payload["group"] = "Fallback"
				case "singular and plural group":
					payload["group"], payload["groups"] = "Fallback", []string{"Services"}
				case "string tags":
					payload["groups"], payload["tags"] = []string{"Services"}, "one, two"
				}
				requireMultigroupHTTP(t, h, method, target, payload, "secret", http.StatusBadRequest)
				assertUnchanged(t)
			})
		}
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		for _, query := range []url.Values{
			{}, {"name": {"Alpha"}}, {"group": {"Services"}}, {"url": {"https://alpha.example/"}},
		} {
			var payload any
			if method == http.MethodPut {
				payload = map[string]any{"groups": []string{"Services"}, "name": "Rejected", "url": "https://rejected.example/"}
			}
			requireMultigroupHTTP(t, h, method, "/api/sites?"+query.Encode(), payload, "secret", http.StatusBadRequest)
			assertUnchanged(t)
		}
	}
}

func multigroupMCPResults(t *testing.T, result *mcp.CallToolResult) []siteResult {
	t.Helper()
	if result.IsError {
		t.Fatalf("MCP call failed: %+v", result.Content)
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Sites []siteResult `json:"sites"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode MCP result: %v: %s", err, raw)
	}
	return payload.Sites
}

func TestMultigroupMCPPluralAndLogicalReads(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", true)
	web := httptest.NewServer(h)
	defer web.Close()
	ctx, client := connectTestMCP(t, web.URL+"/mcp", "secret")
	added := callTestMCP(t, ctx, client, "add_site", map[string]any{
		"groups": []string{" First ", "First", "SecondaryCategory"},
		"site":   map[string]any{"name": "MCP shared", "url": "https://mcp-shared.example/"},
	})
	if added.IsError {
		t.Fatalf("groups-only MCP add rejected: %+v", added.Content)
	}
	id := requireMultigroupAPISite(t, s.store.Get(), "First", "MCP shared").ID
	if groups := s.store.Get().SiteGroups(id); !reflect.DeepEqual(groups, []string{"First", "SecondaryCategory"}) {
		t.Fatalf("MCP add memberships = %v", groups)
	}
	for _, tc := range []struct {
		tool  string
		args  map[string]any
		group string
	}{
		{"list_sites", map[string]any{"group": "SecondaryCategory"}, "SecondaryCategory"},
		{"search_sites", map[string]any{"query": "SecondaryCategory"}, "SecondaryCategory"},
		{"search_sites", map[string]any{"query": "mcp shared"}, "First"},
	} {
		sites := multigroupMCPResults(t, callTestMCP(t, ctx, client, tc.tool, tc.args))
		if len(sites) != 1 || sites[0].ID != id || sites[0].Group != tc.group || !reflect.DeepEqual(sites[0].Groups, []string{"First", "SecondaryCategory"}) {
			t.Fatalf("%s(%v) failed membership-aware deduplication: %+v", tc.tool, tc.args, sites)
		}
	}
	if sites := multigroupMCPResults(t, callTestMCP(t, ctx, client, "list_sites", map[string]any{})); len(sites) != 3 {
		t.Fatalf("MCP list returned %d sites, want 3 logical sites", len(sites))
	}
	independent := callTestMCP(t, ctx, client, "add_site", map[string]any{
		"groups": []string{"Independent"}, "site": map[string]any{"name": "Separate MCP", "url": "https://mcp-shared.example/"},
	})
	if independent.IsError {
		t.Fatalf("independent same-URL site rejected: %+v", independent.Content)
	}
	if sites := multigroupMCPResults(t, callTestMCP(t, ctx, client, "get_status", map[string]any{"url": "https://mcp-shared.example/"})); len(sites) != 2 || sites[0].ID == sites[1].ID {
		t.Fatalf("MCP get_status collapsed independent same-URL sites: %+v", sites)
	}
	before := s.store.Get()
	rejected, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "add_site", Arguments: map[string]any{
		"groups": []string{}, "site": map[string]any{"name": "Empty", "url": "https://empty.example/"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !rejected.IsError || !reflect.DeepEqual(s.store.Get(), before) {
		t.Fatal("MCP empty groups selection succeeded or changed configuration")
	}
	updated := callTestMCP(t, ctx, client, "update_site", map[string]any{
		"group": "First", "url": "https://mcp-shared.example/", "groups": []string{"SecondaryCategory", "Final"},
		"site": map[string]any{"id": "caller-replacement", "name": "MCP updated", "url": "https://mcp-updated.example/", "desc": "synced"},
	})
	if updated.IsError {
		t.Fatalf("plural MCP update failed: %+v", updated.Content)
	}
	cfg := s.store.Get()
	if groups := cfg.SiteGroups(id); !reflect.DeepEqual(groups, []string{"SecondaryCategory", "Final"}) {
		t.Fatalf("MCP update replaced wrong memberships or ID: %v", groups)
	}
	if !reflect.DeepEqual(requireMultigroupAPISite(t, cfg, "SecondaryCategory", "MCP updated"), requireMultigroupAPISite(t, cfg, "Final", "MCP updated")) {
		t.Fatal("MCP update did not synchronize all membership fields")
	}
	deleted := callTestMCP(t, ctx, client, "delete_site", map[string]any{"group": "SecondaryCategory", "url": "https://mcp-updated.example/"})
	if deleted.IsError {
		t.Fatalf("MCP detach failed: %+v", deleted.Content)
	}
	if groups := s.store.Get().SiteGroups(id); !reflect.DeepEqual(groups, []string{"Final"}) {
		t.Fatalf("MCP category deletion affected another membership: %v", groups)
	}
}

func TestMultigroupMCPRequiresCurrentMutationShape(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", true)
	web := httptest.NewServer(h)
	defer web.Close()
	ctx, client := connectTestMCP(t, web.URL+"/mcp", "secret")
	before := s.store.Get()
	beforeHash := s.store.Hash()
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"add_site", map[string]any{"site": map[string]any{"name": "Missing", "url": "https://missing.example/"}}},
		{"add_site", map[string]any{"groups": nil, "site": map[string]any{"name": "Null", "url": "https://null.example/"}}},
		{"add_site", map[string]any{"group": "Services", "site": map[string]any{"name": "Singular", "url": "https://singular.example/"}}},
		{"add_site", map[string]any{"group": "Services", "groups": []string{"Services"}, "site": map[string]any{"name": "Both", "url": "https://both.example/"}}},
		{"update_site", map[string]any{"group": "Services", "url": "https://alpha.example/", "site": map[string]any{"name": "Missing", "url": "https://missing.example/"}}},
		{"update_site", map[string]any{"group": "Services", "url": "https://alpha.example/", "new_group": "Moved", "groups": []string{"Moved"}, "site": map[string]any{"name": "Old move", "url": "https://old-move.example/"}}},
		{"update_site", map[string]any{"name": "Alpha", "groups": []string{"Moved"}, "site": map[string]any{"name": "By name", "url": "https://by-name.example/"}}},
		{"delete_site", map[string]any{"name": "Alpha"}},
	} {
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
		if err == nil && (result == nil || !result.IsError) {
			t.Errorf("unsupported %s arguments accepted: %v", tc.name, tc.args)
		}
		if !reflect.DeepEqual(s.store.Get(), before) || s.store.Hash() != beforeHash {
			t.Fatal("rejected MCP shape changed configuration")
		}
	}
}
