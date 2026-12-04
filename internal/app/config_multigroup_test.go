package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func multigroupConfig() Config {
	monitor := true
	shared := Site{ID: "shared", Name: "Shared", URL: "https://shared.example/", Desc: "Summary", Icon: "server", Tags: []string{"one", "two"}, Monitor: &monitor}
	return Config{Title: "Multigroup", Groups: []Group{
		{Name: "A", Icon: "folder-a", Note: "A note", Sites: []Site{
			{ID: "before", Name: "Before", URL: "https://before.example/"},
			cloneSite(shared),
			{ID: "after", Name: "After", URL: "https://after.example/"},
		}},
		{Name: "B", Icon: "folder-b", Note: "B note", Sites: []Site{cloneSite(shared), {ID: "stay", Name: "Stay", URL: "https://stay.example/"}}},
	}}
}

func multigroupSite(t *testing.T, cfg Config, group, siteURL string) Site {
	t.Helper()
	gi, si, err := findSite(cfg, group, siteURL)
	if err != nil {
		t.Fatalf("find %s/%s: %v", group, siteURL, err)
	}
	return cfg.Groups[gi].Sites[si]
}

func TestMultigroupValidationRequiresConsistentLogicalRecords(t *testing.T) {
	cfg := multigroupConfig()
	cfg.Groups[1].Sites[0].Name = " Shared "
	cfg.Groups[1].Sites[0].URL = " https://shared.example/ "
	cfg.Groups[1].Sites[0].Tags = []string{" one ", "two"}
	if err := cfg.validate(); err != nil {
		t.Fatalf("equivalent normalized memberships rejected: %v", err)
	}
	if len(cfg.AllSites()) != 4 || !reflect.DeepEqual(cfg.SiteGroups("shared"), []string{"A", "B"}) {
		t.Fatalf("incorrect logical sites/memberships: %+v", cfg)
	}
	changes := map[string]func(*Site){
		"name":            func(s *Site) { s.Name = "Different" },
		"url":             func(s *Site) { s.URL = "https://different.example/" },
		"description":     func(s *Site) { s.Desc = "Different" },
		"icon":            func(s *Site) { s.Icon = "different" },
		"tags":            func(s *Site) { s.Tags = []string{"different"} },
		"monitor":         func(s *Site) { value := false; s.Monitor = &value },
		"monitor default": func(s *Site) { s.Monitor = nil },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			candidate := multigroupConfig()
			change(&candidate.Groups[1].Sites[0])
			if err := candidate.validate(); err == nil {
				t.Fatal("conflicting records with the same ID accepted")
			}
		})
	}
	cfg = multigroupConfig()
	cfg.Groups[0].Sites = append(cfg.Groups[0].Sites, cloneSite(cfg.Groups[0].Sites[1]))
	if err := cfg.validate(); err == nil {
		t.Fatal("same ID repeated inside one group accepted")
	}
	cfg = multigroupConfig()
	cfg.Groups[1].Sites[0].ID = "independent"
	if err := cfg.validate(); err != nil || len(cfg.AllSites()) != 5 {
		t.Fatalf("separate IDs sharing a URL were linked or rejected: %v", err)
	}
	// AllSites returns independent values for explicitly identified sites.
	flat := cfg.AllSites()
	flat[1].Tags[0] = "caller"
	*flat[1].Monitor = false
	if cfg.Groups[0].Sites[1].Tags[0] != "one" || !cfg.Groups[0].Sites[1].Monitored() {
		t.Fatal("AllSites exposed caller-mutable data")
	}
}

func TestMultigroupUpdatePreservesOrderMetadataAndWidgetBinding(t *testing.T) {
	store, path := configTestStore(t, multigroupConfig())
	manager, err := OpenWidgetManager(filepath.Join(filepath.Dir(path), "widgets.json"), store)
	if err != nil {
		t.Fatal(err)
	}
	widget := widgetTestConfig(`emit({text:"shared"});`)
	widget.Headers = map[string]string{"Authorization": "private"}
	if err := manager.Save("shared", &widget); err != nil {
		t.Fatal(err)
	}
	beforeWidget, err := os.ReadFile(manager.path)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	replacement := Site{ID: "replacement-must-not-win", Name: "Changed", URL: "changed.example/", Tags: []string{"new"}, Monitor: &off}
	if err := store.UpdateSiteGroups("B", "https://shared.example/", replacement, []string{" A ", "C", "A"}); err != nil {
		t.Fatal(err)
	}
	replacement.Tags[0] = "caller"
	off = true
	cfg := store.Get()
	if !reflect.DeepEqual(cfg.SiteGroups("shared"), []string{"A", "C"}) || len(cfg.AllSites()) != 4 {
		t.Fatalf("unexpected memberships: %+v", cfg)
	}
	if cfg.Groups[0].Name != "A" || cfg.Groups[0].Icon != "folder-a" || cfg.Groups[0].Note != "A note" || cfg.Groups[0].Sites[0].ID != "before" || cfg.Groups[0].Sites[1].ID != "shared" || cfg.Groups[0].Sites[2].ID != "after" {
		t.Fatalf("retained group order or metadata changed: %+v", cfg.Groups[0])
	}
	if cfg.Groups[1].Name != "B" || cfg.Groups[1].Icon != "folder-b" || cfg.Groups[1].Note != "B note" || len(cfg.Groups[1].Sites) != 1 || cfg.Groups[1].Sites[0].ID != "stay" {
		t.Fatalf("removed membership affected its neighbors: %+v", cfg.Groups[1])
	}
	first := multigroupSite(t, cfg, "A", "http://changed.example/")
	second := multigroupSite(t, cfg, "C", first.URL)
	if !reflect.DeepEqual(first, second) || first.ID != "shared" || first.Name != "Changed" || first.Desc != "" || first.Icon != "" || first.Monitored() || first.Tags[0] != "new" {
		t.Fatalf("fields or stable ID did not sync: %+v / %+v", first, second)
	}
	first.Tags[0] = "snapshot"
	*first.Monitor = true
	if second.Tags[0] != "new" || second.Monitored() {
		t.Fatal("memberships shared mutable slice/pointer storage")
	}
	reopened, err := OpenStore(path)
	if err != nil || !reflect.DeepEqual(store.Get(), reopened.Get()) {
		t.Fatalf("memberships did not persist: %v", err)
	}
	for _, group := range []string{"A", "C"} {
		if err := store.DeleteSite(group, "http://changed.example/"); err != nil {
			t.Fatal(err)
		}
		if group == "A" && !reflect.DeepEqual(store.Get().SiteGroups("shared"), []string{"C"}) {
			t.Fatal("deleting one category removed the logical site")
		}
	}
	if len(store.Get().SiteGroups("shared")) != 0 {
		t.Fatal("last membership was not removed")
	}
	afterWidget, err := os.ReadFile(manager.path)
	if err != nil || !bytes.Equal(beforeWidget, afterWidget) {
		t.Fatalf("editing memberships duplicated or rewrote widget config: %v", err)
	}
	stored, ok := manager.Config("shared")
	if !ok || stored.Headers["Authorization"] != "private" {
		t.Fatal("widget binding was lost")
	}
	if _, exists := manager.Views(true)["shared"]; exists {
		t.Fatal("deleted logical site still exposed a widget")
	}
}

func TestMultigroupAddAndMembershipReplacement(t *testing.T) {
	store, _ := configTestStore(t, multigroupConfig())
	if err := store.AddSiteGroups([]string{" New ", "A", "New"}, Site{Name: "Added", URL: "https://added.example/", Tags: []string{"tag"}}); err != nil {
		t.Fatal(err)
	}
	cfg := store.Get()
	added := multigroupSite(t, cfg, "New", "https://added.example/")
	if !validSiteID(added.ID) || added.ID != multigroupSite(t, cfg, "A", added.URL).ID || !reflect.DeepEqual(cfg.SiteGroups(added.ID), []string{"A", "New"}) {
		t.Fatalf("add failed to create one shared ID: %+v", added)
	}
	if err := store.UpdateSiteGroups("A", "https://shared.example/", Site{Name: "Moved", URL: "https://moved.example/"}, []string{"B"}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.Get().SiteGroups("shared"), []string{"B"}) {
		t.Fatal("replacement retained an unselected membership")
	}
	if err := store.UpdateSiteGroups("B", "https://moved.example/", Site{Name: "Final", URL: "https://final.example/"}, []string{"C", "D"}); err != nil {
		t.Fatal(err)
	}
	cfg = store.Get()
	if !reflect.DeepEqual(cfg.SiteGroups("shared"), []string{"C", "D"}) || !reflect.DeepEqual(multigroupSite(t, cfg, "C", "https://final.example/"), multigroupSite(t, cfg, "D", "https://final.example/")) {
		t.Fatal("membership replacement failed to synchronize linked fields")
	}
	if err := store.AddSiteGroups([]string{"Separate"}, Site{Name: "Final", URL: "https://other.example/"}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteSite("C", "https://final.example/"); err != nil || !reflect.DeepEqual(store.Get().SiteGroups("shared"), []string{"D"}) {
		t.Fatalf("category deletion failed to retain another membership: %v", err)
	}
	if err := store.DeleteSite("D", "https://final.example/"); err != nil || len(store.Get().SiteGroups("shared")) != 0 {
		t.Fatalf("last category deletion retained memberships: %v", err)
	}
	if got := multigroupSite(t, store.Get(), "Separate", "https://other.example/"); got.Name != "Final" {
		t.Fatal("exact deletion changed another site with the same name")
	}
}

func TestMultigroupFailuresAreAtomic(t *testing.T) {
	operations := map[string]func(*Store) error{
		"add conflict in last group": func(s *Store) error {
			return s.AddSiteGroups([]string{"Early", "A"}, Site{Name: "Collision", URL: "https://before.example/"})
		},
		"update conflict in last group": func(s *Store) error {
			return s.UpdateSiteGroups("B", "https://shared.example/", Site{Name: "Collision", URL: "https://before.example/"}, []string{"Early", "A"})
		},
		"empty add": func(s *Store) error {
			return s.AddSiteGroups([]string{}, Site{Name: "New", URL: "https://new.example/"})
		},
		"empty update": func(s *Store) error {
			return s.UpdateSiteGroups("A", "https://shared.example/", Site{Name: "New", URL: "https://new.example/"}, []string{})
		},
		"blank member": func(s *Store) error {
			return s.AddSiteGroups([]string{"Early", " "}, Site{Name: "New", URL: "https://new.example/"})
		},
		"invalid URL": func(s *Store) error {
			return s.UpdateSiteGroups("A", "https://shared.example/", Site{Name: "New", URL: "javascript://bad"}, []string{"Early", "A"})
		},
		"existing ID": func(s *Store) error {
			return s.AddSiteGroups([]string{"Early"}, Site{ID: "shared", Name: "Shared", URL: "https://shared.example/"})
		},
		"missing selector": func(s *Store) error {
			return s.UpdateSiteGroups("Missing", "https://shared.example/", Site{Name: "New", URL: "https://new.example/"}, []string{"Early"})
		},
		"too many groups": func(s *Store) error {
			groups := make([]string, maxSiteGroups+1)
			for i := range groups {
				groups[i] = fmt.Sprintf("Group %d", i)
			}
			return s.AddSiteGroups(groups, Site{Name: "New", URL: "https://new.example/"})
		},
	}
	for name, operation := range operations {
		t.Run(name, func(t *testing.T) {
			store, path := configTestStore(t, multigroupConfig())
			before, hash := store.Snapshot()
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := operation(store); err == nil {
				t.Fatal("invalid operation accepted")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(raw, after) || store.Hash() != hash || !reflect.DeepEqual(before, store.Get()) {
				t.Fatalf("failed mutation changed file or memory: %v", err)
			}
		})
	}
}

func TestMultigroupMutationsPreserveExternalEdits(t *testing.T) {
	for name, operation := range map[string]func(*Store) error{
		"add": func(s *Store) error {
			return s.AddSiteGroups([]string{"A", "C"}, Site{Name: "New", URL: "https://new.example/"})
		},
		"update": func(s *Store) error {
			return s.UpdateSiteGroups("A", "https://shared.example/", Site{Name: "Changed", URL: "https://changed.example/"}, []string{"A", "C"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, path := configTestStore(t, multigroupConfig())
			external := multigroupConfig()
			external.Title = "External title"
			external.Groups[0].Sites = append(external.Groups[0].Sites, Site{ID: "external", Name: "External", URL: "https://external.example/"})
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
			if store.Get().Title != external.Title || len(store.Get().SiteGroups("external")) != 1 {
				t.Fatal("plural mutation lost external changes")
			}
			before, hash := store.Snapshot()
			if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := operation(store); err == nil {
				t.Fatal("invalid disk content overwritten")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != "{broken" || store.Hash() != hash || !reflect.DeepEqual(before, store.Get()) {
				t.Fatalf("failed refresh mutated state: %v", err)
			}
		})
	}
}
