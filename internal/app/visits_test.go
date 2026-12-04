package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func visitsTestConfig() Config {
	return Config{Title: "Test", Groups: []Group{{Name: "Services", Sites: []Site{
		{ID: "alpha", Name: "Alpha", URL: "https://alpha.example/", Icon: "A"},
		{ID: "beta", Name: "Beta", URL: "https://beta.example/", Icon: "B"},
		{ID: "gamma", Name: "Gamma", URL: "https://gamma.example/", Icon: "G"},
	}}}}
}

func visitsTestStore(t *testing.T) (*VisitStore, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "visits.json")
	store, err := OpenVisitStore(path)
	if err != nil {
		t.Fatalf("OpenVisitStore: %v", err)
	}
	return store, path
}

func visitsTestRecord(t *testing.T, store *VisitStore, url string, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		if err := store.Record(url); err != nil {
			t.Fatalf("Record(%q): %v", url, err)
		}
	}
}

func visitsTestTop(t *testing.T, store *VisitStore, cfg Config, wantURL string, wantCount int) {
	t.Helper()
	value := store.Top(cfg)
	if wantURL == "" {
		if len(value) != 0 {
			t.Fatalf("Top() = %+v; want nil", value)
		}
		return
	}
	if len(value) == 0 {
		t.Fatal("Top() returned no entries")
	}
	encoded, err := json.Marshal(value[0])
	if err != nil {
		t.Fatalf("marshal Top: %v", err)
	}
	var got struct {
		Name  string `json:"name"`
		URL   string `json:"url"`
		Icon  string `json:"icon"`
		Count int    `json:"count"`
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("decode Top: %v", err)
	}
	if got.URL != wantURL || got.Count != wantCount {
		t.Fatalf("Top()[0] = %s; want URL %q with count %d", encoded, wantURL, wantCount)
	}
	for _, site := range cfg.AllSites() {
		if site.URL == wantURL && (got.Name != site.Name || got.Icon != site.Icon) {
			t.Fatalf("Top metadata = %s; want current configured name %q and icon %q", encoded, site.Name, site.Icon)
		}
	}
}

func TestVisitStoreTopReturnsAllVisitedURLsInOrder(t *testing.T) {
	store, _ := visitsTestStore(t)
	urls := []string{
		"https://alpha.example/",
		"https://beta.example/",
		"https://gamma.example/",
		"https://delta.example/",
		"https://epsilon.example/",
		"https://zeta.example/",
	}
	cfg := Config{Groups: []Group{{Name: "Services"}}}
	for _, url := range urls {
		cfg.Groups[0].Sites = append(cfg.Groups[0].Sites, Site{Name: url, URL: url})
	}
	cfg.Groups[0].Sites = append(cfg.Groups[0].Sites, Site{Name: "Alpha duplicate", URL: urls[0]})
	for _, visit := range []struct {
		url   string
		count int
	}{{urls[0], 2}, {urls[1], 5}, {urls[2], 5}, {urls[3], 4}, {urls[4], 3}, {urls[5], 1}} {
		visitsTestRecord(t, store, visit.url, visit.count)
	}

	got := store.Top(cfg)
	if len(got) != 6 {
		t.Fatalf("Top() returned %d entries; want 6: %+v", len(got), got)
	}
	wantURLs := []string{urls[1], urls[2], urls[3], urls[4], urls[0], urls[5]}
	for i, want := range wantURLs {
		if got[i].URL != want {
			t.Fatalf("Top()[%d].URL = %q; want %q", i, got[i].URL, want)
		}
	}
}

func TestVisitStorePersistsAcrossRestart(t *testing.T) {
	store, path := visitsTestStore(t)
	cfg := visitsTestConfig()
	visitsTestTop(t, store, cfg, "", 0)
	visitsTestRecord(t, store, cfg.Groups[0].Sites[0].URL, 3)
	visitsTestRecord(t, store, cfg.Groups[0].Sites[1].URL, 2)

	reopened, err := OpenVisitStore(path)
	if err != nil {
		t.Fatalf("reopen VisitStore: %v", err)
	}
	visitsTestTop(t, reopened, cfg, cfg.Groups[0].Sites[0].URL, 3)
	if err := reopened.Record(cfg.Groups[0].Sites[1].URL); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Record(cfg.Groups[0].Sites[1].URL); err != nil {
		t.Fatal(err)
	}
	visitsTestTop(t, reopened, cfg, cfg.Groups[0].Sites[1].URL, 4)
}

func TestVisitStoreResetOnlyClearsSelectedEntry(t *testing.T) {
	store, path := visitsTestStore(t)
	cfg := visitsTestConfig()
	alpha, beta := cfg.Groups[0].Sites[0].URL, cfg.Groups[0].Sites[1].URL
	visitsTestRecord(t, store, alpha, 3)
	visitsTestRecord(t, store, beta, 2)
	if err := store.Reset(alpha); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	visitsTestTop(t, store, cfg, beta, 2)

	reopened, err := OpenVisitStore(path)
	if err != nil {
		t.Fatal(err)
	}
	visitsTestTop(t, reopened, cfg, beta, 2)
	if err := reopened.Reset(beta); err != nil {
		t.Fatal(err)
	}
	visitsTestTop(t, reopened, cfg, "", 0)
	visitsTestRecord(t, reopened, alpha, 1)
	visitsTestTop(t, reopened, cfg, alpha, 1)
}

func TestVisitStoreTopUsesCurrentConfigAndDeterministicTies(t *testing.T) {
	store, _ := visitsTestStore(t)
	cfg := visitsTestConfig()
	alpha, beta := cfg.Groups[0].Sites[0].URL, cfg.Groups[0].Sites[1].URL
	visitsTestRecord(t, store, beta, 2)
	visitsTestRecord(t, store, alpha, 2)
	visitsTestTop(t, store, cfg, alpha, 2)

	// Configuration ordering must not make equal counts change winner.
	cfg.Groups[0].Sites[0], cfg.Groups[0].Sites[1] = cfg.Groups[0].Sites[1], cfg.Groups[0].Sites[0]
	visitsTestTop(t, store, cfg, alpha, 2)
	cfg.Groups[0].Sites = cfg.Groups[0].Sites[:1]
	cfg.Groups[0].Sites[0].Name = "Renamed Beta"
	cfg.Groups[0].Sites[0].Icon = "R"
	visitsTestTop(t, store, cfg, beta, 2)
	cfg.Groups = nil
	visitsTestTop(t, store, cfg, "", 0)
}

func TestVisitStoreConcurrentRecordsDoNotLoseCounts(t *testing.T) {
	store, path := visitsTestStore(t)
	cfg := visitsTestConfig()
	const count = 32
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- store.Record(cfg.Groups[0].Sites[0].URL)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Record: %v", err)
		}
	}
	visitsTestTop(t, store, cfg, cfg.Groups[0].Sites[0].URL, count)
	reopened, err := OpenVisitStore(path)
	if err != nil {
		t.Fatal(err)
	}
	visitsTestTop(t, reopened, cfg, cfg.Groups[0].Sites[0].URL, count)
}

func visitsTestServer(t *testing.T) (*server, string) {
	t.Helper()
	visits, path := visitsTestStore(t)
	cfgBytes, err := json.Marshal(visitsTestConfig())
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "sites.json")
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	cfgStore, err := OpenStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return &server{store: cfgStore, mon: NewMonitor(cfgStore), visits: visits}, path
}

func TestVisitHandlersRejectInvalidOrUnconfiguredURLs(t *testing.T) {
	srv, path := visitsTestServer(t)
	before, beforeErr := os.ReadFile(path)
	for _, tc := range []struct {
		name string
		body string
		code int
	}{
		{"malformed", "{", http.StatusBadRequest},
		{"trailing JSON", `{"url":"https://alpha.example/"} {}`, http.StatusBadRequest},
		{"unknown field", `{"url":"https://alpha.example/","unexpected":true}`, http.StatusBadRequest},
		{"missing URL", "{}", http.StatusBadRequest},
		{"wrong URL type", `{"url":42}`, http.StatusBadRequest},
		{"unconfigured URL", `{"url":"https://unknown.example/"}`, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/visits", bytes.NewBufferString(tc.body))
			res := httptest.NewRecorder()
			srv.handleVisitRecord(res, req)
			if res.Code != tc.code {
				t.Fatalf("status = %d, body %q; want %d", res.Code, res.Body.String(), tc.code)
			}
		})
	}
	after, afterErr := os.ReadFile(path)
	if (beforeErr == nil) != (afterErr == nil) || !bytes.Equal(before, after) {
		t.Fatalf("invalid requests changed persisted visits: before=%q (%v), after=%q (%v)", before, beforeErr, after, afterErr)
	}
	visitsTestTop(t, srv.visits, srv.store.Get(), "", 0)
}

func TestVisitHandlersExposeUpdatedQuickAccess(t *testing.T) {
	srv, _ := visitsTestServer(t)
	url := visitsTestConfig().Groups[0].Sites[0].URL
	req := httptest.NewRequest(http.MethodPost, "/api/visits", bytes.NewBufferString(`{"url":"`+url+`"}`))
	res := httptest.NewRecorder()
	srv.handleVisitRecord(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("record status = %d: %s", res.Code, res.Body)
	}
	var mutation struct {
		OK          bool            `json:"ok"`
		QuickAccess json.RawMessage `json:"quick_access"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &mutation); err != nil || !mutation.OK || len(mutation.QuickAccess) == 0 || string(mutation.QuickAccess) == "null" {
		t.Fatalf("record response = %s (error %v)", res.Body, err)
	}
	res = httptest.NewRecorder()
	srv.handleData(res, httptest.NewRequest(http.MethodGet, "/api/data", nil))
	var data map[string]json.RawMessage
	if err := json.Unmarshal(res.Body.Bytes(), &data); err != nil || !bytes.Equal(data["quick_access"], mutation.QuickAccess) {
		t.Fatalf("data quick_access = %s, want %s (error %v)", data["quick_access"], mutation.QuickAccess, err)
	}

	res = httptest.NewRecorder()
	srv.handleVisitReset(res, httptest.NewRequest(http.MethodDelete, "/api/visits?url=https%3A%2F%2Falpha.example%2F", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("reset status = %d: %s", res.Code, res.Body)
	}
	if err := json.Unmarshal(res.Body.Bytes(), &mutation); err != nil || !mutation.OK || string(mutation.QuickAccess) != "[]" {
		t.Fatalf("reset response = %s (error %v)", res.Body, err)
	}
	visitsTestTop(t, srv.visits, srv.store.Get(), "", 0)
}
