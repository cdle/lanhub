package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConfigRequiresExplicitSiteIDsAndLoadsReadOnly(t *testing.T) {
	store, path := configTestStore(t, configTestConfig())
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(path)
	if err != nil || !reflect.DeepEqual(store.Get(), reopened.Get()) {
		t.Fatalf("opening explicit IDs changed configuration: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("opening configuration wrote to disk: %v", err)
	}
	cfg := configTestConfig()
	cfg.Groups[0].Sites[0].ID = ""
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	missingPath := filepath.Join(t.TempDir(), "sites.json")
	if err := os.WriteFile(missingPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(missingPath); err == nil {
		t.Fatal("configuration without an explicit site ID accepted")
	}
	if after, err := os.ReadFile(missingPath); err != nil || !bytes.Equal(raw, after) {
		t.Fatalf("failed open modified missing-ID configuration: %v", err)
	}
}

func TestSiteIDsPersistAndSurviveEdits(t *testing.T) {
	store, path := configTestStore(t, configTestConfig())
	first := store.Get().Groups[0].Sites[0]
	if err := store.UpdateSiteGroups("Services", first.URL, Site{ID: "replacement", Name: "Moved", URL: "https://moved.example/"}, []string{"Other"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateSiteGroups("Other", "https://moved.example/", Site{Name: "Renamed", URL: "https://renamed.example/"}, []string{"Final", "Other"}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddSiteGroups([]string{"Services"}, Site{Name: "Recreated", URL: first.URL}); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, site := range reopened.Get().AllSites() {
		if !validSiteID(site.ID) || ids[site.ID] {
			t.Fatalf("invalid or duplicate saved ID: %q", site.ID)
		}
		ids[site.ID] = true
		if site.Name == "Renamed" && site.ID != first.ID {
			t.Fatal("editing a site changed its persistent ID")
		}
		if site.Name == "Recreated" && site.ID == first.ID {
			t.Fatal("a new site inherited the moved site's ID")
		}
	}
	if !reflect.DeepEqual(reopened.Get().SiteGroups(first.ID), []string{"Other", "Final"}) {
		t.Fatal("membership changes did not retain the saved ID")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var persisted Config
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(persisted, reopened.Get()) {
		t.Fatal("IDs were not persisted with configuration edits")
	}
}

func TestSiteIDValidationAndExplicitMemberships(t *testing.T) {
	for _, id := range []string{"", "with space", "slash/id", strings.Repeat("x", 65), "中文"} {
		cfg := configTestConfig()
		cfg.Groups[0].Sites[0].ID = id
		if err := cfg.validate(); err == nil {
			t.Errorf("invalid ID %q accepted", id)
		}
	}
	cfg := configTestConfig()
	cfg.Groups[0].Sites[0].ID = "same-id"
	cfg.Groups[0].Sites[1].ID = "same-id"
	if err := cfg.validate(); err == nil {
		t.Fatal("duplicate IDs inside a group accepted")
	}
	cfg = configTestConfig()
	cfg.Groups = append(cfg.Groups, Group{Name: "Other", Sites: []Site{cloneSite(cfg.Groups[0].Sites[0])}})
	if err := cfg.validate(); err != nil || len(cfg.AllSites()) != 2 {
		t.Fatalf("explicit shared memberships rejected or duplicated: %v", err)
	}
	cfg.Groups[1].Sites[0].ID = "independent-alpha"
	if err := cfg.validate(); err != nil || len(cfg.AllSites()) != 3 {
		t.Fatalf("distinct IDs with the same URL were linked or rejected: %v", err)
	}
}
