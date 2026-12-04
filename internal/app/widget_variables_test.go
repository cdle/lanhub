package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestWidgetSystemVariablesUseSavedSiteAndLatestProbe(t *testing.T) {
	on, off := true, false
	site := Site{ID: "variables", Name: "A <literal> name", URL: "https://variables.example/", Desc: "Description", Icon: "V", Monitor: &on}
	checked := time.Date(2026, time.December, 3, 10, 15, 30, 123000000, time.FixedZone("offset", 3600))
	status := Status{State: "up", Code: 204, LatencyMs: 37, CheckedAt: checked, Error: "private probe detail"}
	want := map[string]any{
		"lan_id": site.ID, "lan_name": site.Name, "lan_url": site.URL,
		"lan_desc": site.Desc, "lan_icon": site.Icon, "lan_group": "Secondary",
		"lan_delay": int64(37), "lan_status": "up", "lan_status_code": 204,
		"lan_checked_at": "2026-12-03T09:15:30.123Z",
	}
	if got := widgetSystemVariables(site, "Secondary", status); !reflect.DeepEqual(got, want) {
		t.Fatalf("variables=%+v, want %+v", got, want)
	}
	for _, tc := range []struct {
		name   string
		site   Site
		status Status
		state  string
	}{
		{"not yet checked", site, Status{}, "unknown"},
		{"disabled", Site{URL: site.URL, Monitor: &off}, status, "none"},
		{"non HTTP", Site{URL: "smb://files.example/share", Monitor: &on}, status, "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := widgetSystemVariables(tc.site, "", tc.status)
			if got["lan_delay"] != nil || got["lan_status"] != tc.state || got["lan_status_code"] != 0 || got["lan_checked_at"] != "" {
				t.Fatalf("unavailable probe values=%+v", got)
			}
		})
	}
	status.State, status.Code, status.LatencyMs = "down", 503, 0
	got := widgetSystemVariables(site, "Primary", status)
	if got["lan_delay"] != int64(0) || got["lan_status"] != "down" || got["lan_status_code"] != 503 {
		t.Fatalf("zero delay or failed probe lost: %+v", got)
	}
}

func TestWidgetVariablesReachPreviewAndSharedCollector(t *testing.T) {
	s, handler := runtimeTestServer(t, "admin", false)
	site := s.store.Get().AllSites()[0]
	if err := s.store.UpdateSiteGroups("Services", site.URL, site, []string{"Services", "Secondary"}); err != nil {
		t.Fatal(err)
	}
	checked := time.Date(2026, time.December, 3, 10, 0, 0, 0, time.UTC)
	s.mon.mu.Lock()
	s.mon.status[site.URL] = Status{State: "up", Code: 200, LatencyMs: 42, CheckedAt: checked}
	s.mon.mu.Unlock()
	config := widgetTestConfig("emit({id: lan_id, name: lan_name, url: lan_url, group: lan_group, delay: lan_delay, state: lan_status, code: lan_status_code, checked: lan_checked_at, same: variables.lan_url === lan_url && lan.url === lan_url, text: `${lan_name} ${lan_delay} ms`});")
	preview := runtimeRequest(t, handler, http.MethodPost, "/api/widgets/test?id="+site.ID, config, "admin", "127.0.0.1", "")
	if preview.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", preview.Code, preview.Body.String())
	}
	var result struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Data["url"] != site.URL || result.Data["group"] != "Services" || result.Data["delay"] != float64(42) || result.Data["state"] != "up" || result.Data["checked"] != checked.Format(time.RFC3339) || result.Data["same"] != true {
		t.Fatalf("preview variables missing: %+v", result.Data)
	}
	if err := s.widgets.Save(site.ID, &config); err != nil {
		t.Fatal(err)
	}
	s.widgets.collect(context.Background(), true)
	views := s.widgets.Views(true)
	if len(views) != 1 {
		t.Fatalf("shared site created duplicate collectors: %+v", views)
	}
	var collected map[string]any
	if err := json.Unmarshal(views[site.ID].Data, &collected); err != nil || !reflect.DeepEqual(collected, result.Data) {
		t.Fatalf("preview and collector variables differ: %+v vs %+v (%v)", collected, result.Data, err)
	}
	s.mon.mu.Lock()
	s.mon.status[site.URL] = Status{State: "down", Code: 503, LatencyMs: 100, CheckedAt: checked.Add(time.Second)}
	s.mon.mu.Unlock()
	s.widgets.collect(context.Background(), true)
	if err := json.Unmarshal(s.widgets.Views(true)[site.ID].Data, &collected); err != nil || collected["delay"] != float64(100) || collected["state"] != "down" {
		t.Fatalf("collector retained old probe values: %+v (%v)", collected, err)
	}
}

func TestWidgetCollectionDiscardsResultAfterGroupChanges(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.Write([]byte(`{}`))
	}))
	defer upstream.Close()
	manager, site := widgetTestManager(t, upstream.URL)
	config := widgetTestConfig(`http.getJSON("/"); emit({text: lan_group});`)
	if err := manager.Save(site.ID, &config); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { manager.collect(context.Background(), true); close(done) }()
	<-entered
	if err := manager.store.UpdateSiteGroups("Services", site.URL, site, []string{"Moved"}); err != nil {
		close(release)
		<-done
		t.Fatal(err)
	}
	close(release)
	<-done
	if view := manager.Views(true)[site.ID]; len(view.Data) != 0 || !view.Stale {
		t.Fatalf("old group result exposed: %+v", view)
	}
}
