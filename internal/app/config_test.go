package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func configTestStore(t *testing.T, cfg Config) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sites.json")
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	return store, path
}

func configTestConfig() Config {
	monitor := true
	return Config{Title: "Test", Groups: []Group{{Name: "Services", Sites: []Site{
		{Name: "Alpha", URL: "https://alpha.example/", Tags: []string{"alpha"}, Monitor: &monitor},
		{Name: "Beta", URL: "https://beta.example/"},
	}}}}
}

func TestConfigValidationAndDefaults(t *testing.T) {
	cfg, err := parseConfig([]byte(`{"groups":[{"name":" Services ","sites":[{"name":" NAS ","url":" nas.local:8080/ ","tags":[" nas "]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Title != "LanHub" || cfg.Interval.Duration() != 30*time.Second || cfg.Timeout.Duration() != 3*time.Second || cfg.InsecureSkipVerify {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	site := cfg.Groups[0].Sites[0]
	if cfg.Groups[0].Name != "Services" || site.Name != "NAS" || site.URL != "http://nas.local:8080/" || site.Tags[0] != "nas" {
		t.Fatalf("input was not normalized: %+v", cfg.Groups)
	}
	for _, invalid := range []string{
		`null`, `[]`, `{`, `{} {}`, `{} null`, `{"typo":true}`, `{"interval":"0s"}`, `{"timeout":0}`, `{"interval":"1s"}`,
		`{"interval":-1}`, `{"timeout":null}`, `{"timeout":"61s"}`, `{"groups":[{"name":"","sites":[]}]}`,
		`{"groups":[{"name":"A"},{"name":" A "}]}`,
		`{"groups":[{"name":"A","sites":[{"name":"","url":"https://example.com"}]}]}`,
		`{"groups":[{"name":"A","sites":[{"name":"A","url":"javascript://example.com"}]}]}`,
		`{"groups":[{"name":"A","sites":[{"name":"A","url":"file:///tmp/private"}]}]}`,
		`{"groups":[{"name":"A","sites":[{"name":"A","url":"https://example.com:99999"}]}]}`,
		`{"groups":[{"name":"A","sites":[{"name":"A","url":"https://example.com"},{"name":"B","url":"https://example.com"}]}]}`,
	} {
		if _, err := parseConfig([]byte(invalid)); err == nil {
			t.Errorf("accepted invalid config: %s", invalid)
		}
	}
}

func TestJSONDurationPreservesFractionalSeconds(t *testing.T) {
	var duration JSONDuration
	if err := json.Unmarshal([]byte(`0.25`), &duration); err != nil {
		t.Fatal(err)
	}
	if duration.Duration() != 250*time.Millisecond {
		t.Fatalf("duration = %s, want 250ms", duration.Duration())
	}
}

func TestStoreSnapshotsAndCallerInputAreIndependent(t *testing.T) {
	store, _ := configTestStore(t, configTestConfig())
	before := store.Get()
	snapshot := store.Get()
	snapshot.Title = "changed"
	snapshot.Groups[0].Name = "changed"
	snapshot.Groups[0].Sites[0].Name = "changed"
	snapshot.Groups[0].Sites[0].Tags[0] = "changed"
	*snapshot.Groups[0].Sites[0].Monitor = false
	if !reflect.DeepEqual(store.Get(), before) {
		t.Fatal("mutating a snapshot modified the active store")
	}
	monitor := true
	site := Site{Name: "Gamma", URL: "https://gamma.example/", Tags: []string{"gamma"}, Monitor: &monitor}
	if err := store.AddSite("Services", site); err != nil {
		t.Fatal(err)
	}
	site.Tags[0] = "changed"
	monitor = false
	added := store.Get().Groups[0].Sites[2]
	if added.Tags[0] != "gamma" || !added.Monitored() {
		t.Fatal("mutating caller-owned data modified the store")
	}
}

func TestFailedStoreWritesLeaveSnapshotAndDiskUnchanged(t *testing.T) {
	for _, operation := range []string{"add", "update", "delete"} {
		t.Run(operation, func(t *testing.T) {
			store, path := configTestStore(t, configTestConfig())
			before := store.Get()
			hash, loadedAt := store.Hash(), store.LoadedAt()
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// Use a missing directory rather than permissions, so this works as root.
			store.path = filepath.Join(filepath.Dir(path), "missing", "sites.json")
			switch operation {
			case "add":
				err = store.AddSite("Services", Site{Name: "Gamma", URL: "https://gamma.example/"})
			case "update":
				err = store.UpdateSite("Services", "https://alpha.example/", Site{Name: "Changed", URL: "https://changed.example/"}, "Moved")
			case "delete":
				err = store.DeleteSite("Services", "https://alpha.example/")
			}
			if err == nil {
				t.Fatal("write unexpectedly succeeded")
			}
			if !reflect.DeepEqual(store.Get(), before) || store.Hash() != hash || !store.LoadedAt().Equal(loadedAt) {
				t.Fatal("failed write changed the snapshot")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(original) {
				t.Fatal("failed write changed the original file")
			}
		})
	}
}

func TestStoreMutationsPersistAndRejectAmbiguousNames(t *testing.T) {
	store, path := configTestStore(t, configTestConfig())
	if err := store.AddSite("Other", Site{Name: "Alpha", URL: "https://other.example/"}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteSiteByName("Alpha"); !errors.Is(err, ErrAmbiguousSite) {
		t.Fatalf("DeleteSiteByName = %v, want ambiguity", err)
	}
	if err := store.UpdateSiteByName("Alpha", Site{Name: "New", URL: "https://new.example/"}, ""); !errors.Is(err, ErrAmbiguousSite) {
		t.Fatalf("UpdateSiteByName = %v, want ambiguity", err)
	}
	if err := store.UpdateSite("Services", "https://alpha.example/", Site{Name: "Renamed", URL: "https://renamed.example/"}, "Other"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteSiteByName("Beta"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteSite("Other", "https://other.example/"); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	want := store.Get()
	if !reflect.DeepEqual(want, reopened.Get()) || len(want.Groups) != 1 || len(want.Groups[0].Sites) != 1 || want.Groups[0].Sites[0].Name != "Renamed" {
		t.Fatalf("unexpected persisted edit: %+v", reopened.Get())
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	mode := info.Mode().Perm()
	if mode&0o077 != 0 || mode&0o600 != 0o600 {
		t.Fatalf("config mode = %v; want owner read/write and no group/other access", info.Mode())
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".lanhub-config-*"))
	if len(leftovers) != 0 {
		t.Fatalf("temporary config files left behind: %v", leftovers)
	}
}

func TestStoreReloadRejectsBadConfigAndWatchStops(t *testing.T) {
	store, path := configTestStore(t, configTestConfig())
	before, hash := store.Get(), store.Hash()
	if err := os.WriteFile(path, []byte(`{"timeout":"-1s"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Reload(); err == nil {
		t.Fatal("invalid reload succeeded")
	}
	if !reflect.DeepEqual(store.Get(), before) || store.Hash() != hash {
		t.Fatal("bad reload replaced the active config")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changed := make(chan struct{}, 1)
	stopped := make(chan struct{})
	go func() { store.Watch(ctx, 5*time.Millisecond, func() { changed <- struct{}{} }); close(stopped) }()
	if err := os.WriteFile(path, []byte(`{"title":"Updated","groups":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(time.Second):
		t.Fatal("watcher did not reload a file with an older mtime")
	}
	if store.Get().Title != "Updated" {
		t.Fatal("watcher did not publish the new config")
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("watcher did not stop")
	}
}

func TestConcurrentStoreReadersReloadsAndEdits(t *testing.T) {
	store, path := configTestStore(t, configTestConfig())
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				snapshot := store.Get()
				snapshot.Groups[0].Sites[0].Tags[0] = fmt.Sprintf("reader-%d", worker)
				if err := store.Reload(); err != nil {
					t.Errorf("Reload: %v", err)
				}
			}
		}(worker)
	}
	for i := 0; i < 20; i++ {
		if err := store.AddSite("Edits", Site{Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("https://example.com/%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(reopened.Get().AllSites()); got != 22 {
		t.Fatalf("persisted %d sites, want 22", got)
	}
	if reopened.Get().Groups[0].Sites[0].Tags[0] != "alpha" {
		t.Fatal("reader changed stored tags")
	}
}

func TestStoreMutationsPreserveExternalEditsAndRejectInvalidDisk(t *testing.T) {
	operations := map[string]func(*Store) error{
		"add": func(s *Store) error { return s.AddSite("Services", Site{Name: "Gamma", URL: "https://gamma.example/"}) },
		"update": func(s *Store) error {
			return s.UpdateSite("Services", "https://alpha.example/", Site{Name: "Changed", URL: "https://changed.example/"}, "")
		},
		"delete": func(s *Store) error { return s.DeleteSite("Services", "https://alpha.example/") },
		"update by name": func(s *Store) error {
			return s.UpdateSiteByName("Alpha", Site{Name: "Changed", URL: "https://changed.example/"}, "")
		},
		"delete by name": func(s *Store) error { return s.DeleteSiteByName("Alpha") },
	}
	for name, operation := range operations {
		t.Run(name, func(t *testing.T) {
			store, path := configTestStore(t, configTestConfig())
			external := configTestConfig()
			external.Title = "External edit"
			external.Groups[0].Sites = append(external.Groups[0].Sites, Site{Name: "External", URL: "https://external.example/"})
			raw, err := json.Marshal(external)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := operation(store); err != nil {
				t.Fatal(err)
			}
			current := store.Get()
			if current.Title != "External edit" {
				t.Fatal("mutation overwrote external title")
			}
			found := false
			for _, site := range current.AllSites() {
				found = found || site.URL == "https://external.example/"
			}
			if !found {
				t.Fatal("mutation discarded externally added site")
			}
			before, hash := store.Snapshot()
			if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := operation(store); err == nil {
				t.Fatal("mutation overwrote invalid external file")
			}
			if !reflect.DeepEqual(store.Get(), before) || store.Hash() != hash {
				t.Fatal("failed refresh changed active snapshot")
			}
			disk, err := os.ReadFile(path)
			if err != nil || string(disk) != "{broken" {
				t.Fatal("failed mutation changed invalid external file")
			}
		})
	}
}
