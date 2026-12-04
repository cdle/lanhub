package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestOrderPersistsWithoutChangingSiteFieldsOrMemberships(t *testing.T) {
	store, path := configTestStore(t, multigroupConfig())
	original := store.Get()
	oldHash := store.Hash()
	hash, err := store.ReorderGroups(oldHash, []string{"B", "A"})
	if err != nil || hash == oldHash || hash != store.Hash() {
		t.Fatalf("reorder groups = %q, %v", hash, err)
	}
	expected := cloneConfig(original)
	expected.Groups[0], expected.Groups[1] = expected.Groups[1], expected.Groups[0]
	if !reflect.DeepEqual(store.Get(), expected) {
		t.Fatal("category sorting changed group metadata or site data")
	}
	oldHash = hash
	hash, err = store.ReorderSites(hash, "A", []string{"after", "before", "shared"})
	if err != nil || hash == oldHash || hash != store.Hash() {
		t.Fatalf("reorder sites = %q, %v", hash, err)
	}
	a := expected.Groups[1].Sites
	expected.Groups[1].Sites = []Site{a[2], a[0], a[1]}
	if !reflect.DeepEqual(store.Get(), expected) {
		t.Fatal("site sorting changed site fields, memberships, or another category")
	}
	if groups := store.Get().SiteGroups("shared"); !reflect.DeepEqual(groups, []string{"B", "A"}) {
		t.Fatalf("shared-site memberships lost: %v", groups)
	}
	reopened, err := OpenStore(path)
	if err != nil || !reflect.DeepEqual(reopened.Get(), expected) || reopened.Hash() != hash {
		t.Fatalf("saved order did not survive reopening: %v", err)
	}
}

func TestOrderRejectsInvalidPermutationsWithoutWriting(t *testing.T) {
	for _, tc := range []struct {
		name   string
		groups []string
		group  string
		sites  []string
	}{
		{name: "missing category", groups: []string{"A"}},
		{name: "extra category", groups: []string{"A", "B", "C"}},
		{name: "duplicate category", groups: []string{"A", "A"}},
		{name: "unknown category", groups: []string{"A", "C"}},
		{name: "blank category", groups: []string{"A", ""}},
		{name: "nonexact category", groups: []string{"A", " B "}},
		{name: "empty categories", groups: []string{}},
		{name: "missing site", group: "A", sites: []string{"before", "shared"}},
		{name: "extra site", group: "A", sites: []string{"before", "shared", "after", "stay"}},
		{name: "duplicate site", group: "A", sites: []string{"before", "shared", "shared"}},
		{name: "other category site", group: "A", sites: []string{"before", "shared", "stay"}},
		{name: "unknown site", group: "A", sites: []string{"before", "shared", "unknown"}},
		{name: "blank site", group: "A", sites: []string{"before", "shared", ""}},
		{name: "empty sites", group: "A", sites: []string{}},
		{name: "unknown selected category", group: "Missing", sites: []string{"shared", "stay"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, path := configTestStore(t, multigroupConfig())
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			cfg, hash := store.Snapshot()
			if tc.groups != nil {
				_, err = store.ReorderGroups(hash, tc.groups)
			} else {
				_, err = store.ReorderSites(hash, tc.group, tc.sites)
			}
			if err == nil {
				t.Fatal("invalid permutation accepted")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) || !reflect.DeepEqual(store.Get(), cfg) || store.Hash() != hash {
				t.Fatal("rejected order changed the file or active snapshot")
			}
		})
	}
}

func TestOrderNoOpPreservesConfigBytesAndHash(t *testing.T) {
	store, path := configTestStore(t, multigroupConfig())
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	hash := store.Hash()
	if result, err := store.ReorderGroups(hash, []string{"A", "B"}); err != nil || result != hash {
		t.Fatalf("no-op categories = %q, %v", result, err)
	}
	if result, err := store.ReorderSites(hash, "A", []string{"before", "shared", "after"}); err != nil || result != hash {
		t.Fatalf("no-op sites = %q, %v", result, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("no-op rewrote configuration")
	}
}

func TestOrderRequiresCurrentRevisionAndPreservesExternalEdits(t *testing.T) {
	store, path := configTestStore(t, multigroupConfig())
	hash := store.Hash()
	if _, err := store.ReorderGroups("", []string{"B", "A"}); err == nil {
		t.Fatal("missing hash accepted")
	}
	if _, err := store.ReorderSites("stale", "A", []string{"after", "shared", "before"}); !errors.Is(err, ErrOrderConflict) {
		t.Fatalf("stale site order error = %v", err)
	}
	newer := store.Get()
	newer.Groups[0].Note = "external update"
	newer.Groups[0].Sites = append(newer.Groups[0].Sites, Site{ID: "added", Name: "Added", URL: "https://added.example/"})
	raw, err := json.Marshal(newer)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReorderGroups(hash, []string{"B", "A"}); !errors.Is(err, ErrOrderConflict) {
		t.Fatalf("sorting over external update error = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, raw) || !reflect.DeepEqual(store.Get(), newer) {
		t.Fatal("stale category request overwrote an external edit")
	}
}

func TestOrderConcurrentRequestsAllowOneRevision(t *testing.T) {
	store, _ := configTestStore(t, multigroupConfig())
	hash := store.Hash()
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := store.ReorderSites(hash, "A", []string{"after", "shared", "before"})
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrOrderConflict):
			conflict++
		default:
			t.Fatalf("unexpected order error: %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("concurrent requests: %d success, %d conflict", success, conflict)
	}
}

func TestOrderHTTPAuthenticationPersistenceAndConflict(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", false)
	raw, err := json.Marshal(multigroupConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.store.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Reload(); err != nil {
		t.Fatal(err)
	}
	hash := s.store.Hash()
	payload := map[string]any{"hash": hash, "groups": []string{"B", "A"}}
	for _, token := range []string{"", "wrong"} {
		w := runtimeRequest(t, h, http.MethodPut, "/api/order", payload, token, "127.0.0.1", "")
		if w.Code != http.StatusUnauthorized || s.store.Hash() != hash {
			t.Fatalf("unauthorized sorting = %d, hash %q", w.Code, s.store.Hash())
		}
	}
	w := runtimeRequest(t, h, http.MethodPut, "/api/order", payload, "secret", "127.0.0.1", "http://evil.example")
	if w.Code != http.StatusForbidden || s.store.Hash() != hash {
		t.Fatal("cross-origin sorting accepted")
	}
	w = runtimeRequest(t, h, http.MethodPut, "/api/order", payload, "secret", "127.0.0.1", "")
	var result struct {
		OK   bool   `json:"ok"`
		Hash string `json:"hash"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.OK || result.Hash == hash || result.Hash != s.store.Hash() {
		t.Fatalf("sort response = %d %s", w.Code, w.Body.String())
	}
	w = runtimeRequest(t, h, http.MethodPut, "/api/order", payload, "secret", "127.0.0.1", "")
	if w.Code != http.StatusConflict || s.store.Hash() != result.Hash {
		t.Fatalf("stale HTTP order = %d %s", w.Code, w.Body.String())
	}
	w = runtimeRequest(t, h, http.MethodPut, "/api/order", map[string]any{
		"hash": result.Hash, "group": "A", "sites": []string{"after", "before", "shared"},
	}, "secret", "127.0.0.1", "")
	if w.Code != http.StatusOK {
		t.Fatalf("site HTTP order = %d %s", w.Code, w.Body.String())
	}
	reopened, err := OpenStore(s.store.path)
	if err != nil || !reflect.DeepEqual(reopened.Get(), s.store.Get()) || reopened.Get().Groups[1].Sites[0].ID != "after" {
		t.Fatalf("HTTP order was not persisted: %v", err)
	}
	_, readonly := runtimeTestServer(t, "", false)
	w = runtimeRequest(t, readonly, http.MethodPut, "/api/order", payload, "secret", "127.0.0.1", "")
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only sorting = %d", w.Code)
	}
}

func TestOrderHTTPRejectsMalformedAmbiguousAndInvalidPayloads(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", false)
	hash := s.store.Hash()
	before, err := os.ReadFile(s.store.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`null`, `[]`, `{`, `{}`, `{} {}`, `{"groups":null}`, `{"groups":[]}`, `{"group":"Services"}`,
		`{"hash":"` + hash + `","groups":["Services"],"sites":[]}`,
		`{"hash":"` + hash + `","groups":["Services"],"group":"Services"}`,
		`{"hash":"` + hash + `","groups":["Services"],"extra":true}`,
		`{"hash":"` + hash + `","groups":["Services","Services"]}`,
		`{"hash":"` + hash + `","sites":[]}`,
		`{"hash":"` + hash + `","group":"Services","sites":[]}`,
		`{"hash":"` + hash + `","group":"Services","sites":["unknown","unknown"]}`,
	} {
		r := httptest.NewRequest(http.MethodPut, "/api/order", strings.NewReader(raw))
		r.Host = "127.0.0.1"
		r.Header.Set("X-LanHub-Token", "secret")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("payload %s = %d, want 400: %s", raw, w.Code, w.Body.String())
		}
	}
	after, err := os.ReadFile(s.store.path)
	if err != nil || !bytes.Equal(before, after) || s.store.Hash() != hash {
		t.Fatal("invalid HTTP order changed configuration")
	}
}
