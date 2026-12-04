package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCheckDoesNotLockProbeOrWriteData(t *testing.T) {
	_, path := configTestStore(t, configTestConfig())
	_, lock, err := lockDataDirectory(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	visits := filepath.Join(filepath.Dir(path), "visits.json")
	if err := os.WriteFile(visits, []byte("intentionally invalid visit data"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// A running instance can hold the lock. Invalid visits and listen address
	// must be irrelevant to checking only the configuration.
	if err := Run([]string{"-check", "-config", path, "-addr", "not a listen address"}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("configuration changed: %v", err)
	}
	if data, err := os.ReadFile(visits); err != nil || string(data) != "intentionally invalid visit data" {
		t.Fatalf("visit data changed: %v", err)
	}
	if _, second, err := lockDataDirectory(path); err == nil {
		second.Close()
		t.Fatal("check released another instance's lock")
	}
}

func TestRunCheckRejectsInvalidAndMissingConfigWithoutCreatingFiles(t *testing.T) {
	for _, tc := range []struct{ name, content string }{
		{"invalid JSON", "{"},
		{"unknown field", `{"unexpected":true}`},
		{"invalid interval", `{"interval":"1s"}`},
		{"too large", strings.Repeat(" ", (4<<20)+1)},
		{"missing", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "sites.json")
			if tc.content != "" {
				if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := Run([]string{"-check", "-config", path}); err == nil {
				t.Fatal("invalid configuration passed")
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			want := 1
			if tc.content == "" {
				want = 0
			}
			if len(entries) != want {
				t.Fatalf("check created files: %v", entries)
			}
		})
	}
}

func TestDataDirectoryLockHasOneOwnerAndReleases(t *testing.T) {
	_, path := configTestStore(t, configTestConfig())
	canonical, first, err := lockDataDirectory(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := lockDataDirectory(path); err == nil {
		t.Fatal("second owner acquired the same data directory")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	config, second, err := lockDataDirectory(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if config != canonical {
		t.Fatalf("canonical config path = %q, want %q", config, canonical)
	}
}

func runtimeTestServer(t *testing.T, token string, mcpWrite bool) (*server, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sites.json")
	raw, err := json.Marshal(configTestConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	visits, err := OpenVisitStore(filepath.Join(filepath.Dir(path), "visits.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &server{store: store, mon: NewMonitor(store), visits: visits, token: token, mcpWrite: mcpWrite, allowedHosts: map[string]bool{"lanhub.example.test": true}}
	h, err := s.handler(true)
	if err != nil {
		t.Fatal(err)
	}
	return s, h
}

func runtimeRequest(t *testing.T, h http.Handler, method, target string, body any, token, host, origin string) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, target, bytes.NewReader(raw))
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("X-LanHub-Token", token)
	}
	if host != "" {
		r.Host = host
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHTTPAdminAuthorizationAndHostOrigin(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", false)
	initial := s.store.Hash()
	payload := map[string]any{"groups": []string{"Services"}, "name": "Gamma", "url": "https://gamma.example/"}
	for _, tc := range []struct {
		name, token, host, origin string
		want                      int
	}{
		{"no token", "", "127.0.0.1", "", http.StatusUnauthorized},
		{"wrong token", "nope", "127.0.0.1", "", http.StatusUnauthorized},
		{"host injection", "secret", "evil.example", "", http.StatusForbidden},
		{"cross origin", "secret", "127.0.0.1", "https://evil.example", http.StatusForbidden},
		{"authorized", "secret", "127.0.0.1", "http://127.0.0.1", http.StatusOK},
		{"configured reverse proxy host", "secret", "lanhub.example.test", "", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := runtimeRequest(t, h, http.MethodPost, "/api/sites", payload, tc.token, tc.host, tc.origin)
			if w.Code != tc.want {
				t.Fatalf("status=%d body=%s, want %d", w.Code, w.Body, tc.want)
			}
		})
		if tc.want != http.StatusOK && s.store.Hash() != initial {
			t.Fatal("rejected request changed config")
		}
		// Restore the fixture after successful control cases.
		if tc.want == http.StatusOK {
			if err := s.store.DeleteSite("Services", "https://gamma.example/"); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestHTTPValidationCRUDAndPreciseSelectors(t *testing.T) {
	_, h := runtimeTestServer(t, "secret", false)
	post := func(raw string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/sites", strings.NewReader(raw))
		r.Host = "127.0.0.1"
		r.Header.Set("X-LanHub-Token", "secret")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, raw := range []string{`{`, `{"groups":["Services"],"name":"Gamma","url":"https://gamma.example/","extra":true}`, `{"groups":["Services"],"name":"Gamma","url":"https://gamma.example/"} {}`} {
		if code := post(raw); code != http.StatusBadRequest {
			t.Errorf("malformed payload status=%d for %s", code, raw)
		}
	}
	if code := post(`{"groups":["Services"],"name":"Alpha","url":"https://alpha-duplicate.example/"}`); code != http.StatusOK {
		t.Fatalf("same name at a distinct URL should be allowed: %d", code)
	}
	if code := runtimeRequest(t, h, http.MethodDelete, "/api/sites?name=Alpha", nil, "secret", "127.0.0.1", "").Code; code != http.StatusBadRequest {
		t.Fatalf("imprecise delete status=%d", code)
	}
	query := url.Values{"group": {"Services"}, "url": {"https://alpha-duplicate.example/"}}
	if code := runtimeRequest(t, h, http.MethodPut, "/api/sites?"+query.Encode(), map[string]any{"groups": []string{"Services"}, "name": "Changed", "url": "https://gamma.example/"}, "secret", "127.0.0.1", "").Code; code != http.StatusOK {
		t.Fatalf("precise update status=%d", code)
	}
	if code := runtimeRequest(t, h, http.MethodDelete, "/api/sites?group=Services&url=https%3A%2F%2Fgamma.example%2F", nil, "secret", "127.0.0.1", "").Code; code != http.StatusOK {
		t.Fatalf("precise delete status=%d", code)
	}
}

func TestHTTPNoTokenKeepsAdministrationReadOnly(t *testing.T) {
	_, h := runtimeTestServer(t, "", false)
	for _, request := range []struct{ method, path string }{
		{http.MethodPost, "/api/sites"}, {http.MethodPut, "/api/sites"},
		{http.MethodDelete, "/api/sites"}, {http.MethodPost, "/api/check"},
		{http.MethodDelete, "/api/visits"},
	} {
		if code := runtimeRequest(t, h, request.method, request.path, nil, "anything", "127.0.0.1", "").Code; code != http.StatusForbidden {
			t.Errorf("%s %s status=%d", request.method, request.path, code)
		}
	}
}

func TestHTTPVisitsArePublicToRecordAndProtectedToReset(t *testing.T) {
	s, h := runtimeTestServer(t, "secret", false)
	u := "https://alpha.example/"
	if code := runtimeRequest(t, h, http.MethodPost, "/api/visits", map[string]string{"url": u}, "", "127.0.0.1", "").Code; code != http.StatusOK {
		t.Fatalf("record status=%d", code)
	}
	if got := s.visits.Top(s.store.Get()); len(got) != 1 || got[0].Count != 1 {
		t.Fatalf("visits=%+v", got)
	}
	if code := runtimeRequest(t, h, http.MethodDelete, "/api/visits?url="+url.QueryEscape(u), nil, "", "127.0.0.1", "").Code; code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated reset status=%d", code)
	}
	if code := runtimeRequest(t, h, http.MethodDelete, "/api/visits?url="+url.QueryEscape(u), nil, "secret", "127.0.0.1", "").Code; code != http.StatusOK {
		t.Fatalf("authorized reset status=%d", code)
	}
	if got := s.visits.Top(s.store.Get()); len(got) != 0 {
		t.Fatalf("visits after reset=%+v", got)
	}
}
