package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func widgetTestManager(t *testing.T, target string) (*WidgetManager, Site) {
	t.Helper()
	cfg := configTestConfig()
	cfg.Groups[0].Sites[0].URL = target
	store, path := configTestStore(t, cfg)
	m, err := OpenWidgetManager(filepath.Join(filepath.Dir(path), "widgets.json"), store)
	if err != nil {
		t.Fatal(err)
	}
	return m, store.Get().AllSites()[0]
}

func widgetTestConfig(script string) WidgetConfig {
	c := defaultWidgetConfig()
	c.Enabled = true
	c.Script = script
	return c
}

func TestWidgetHTTPReadsAreBoundedAndSameOrigin(t *testing.T) {
	var externalCalls atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { externalCalls.Add(1); w.Write([]byte(`{}`)) }))
	defer external.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private-value" {
			t.Error("private header missing")
		}
		switch r.URL.Path {
		case "/data":
			w.Write([]byte(`{"count":7}`))
		case "/redirect":
			http.Redirect(w, r, external.URL, http.StatusFound)
		case "/large":
			w.Write([]byte(strings.Repeat("x", (1<<20)+1)))
		case "/fail":
			http.Error(w, "private server details", 500)
		}
	}))
	defer upstream.Close()
	site := Site{ID: "test", Name: "Test", URL: upstream.URL}
	c := widgetTestConfig(`emit({metrics:[{label:site.name,value:http.getJSON("/data").count}]});`)
	c.Headers = map[string]string{"Authorization": "Bearer private-value"}
	data, err := executeWidget(context.Background(), site, c, false)
	if err != nil || !strings.Contains(string(data), `"value":7`) {
		t.Fatalf("data=%s error=%v", data, err)
	}
	for _, script := range []string{
		`emit(http.getJSON("` + external.URL + `"));`,
		`emit(http.getJSON("/redirect"));`,
		`emit(http.getJSON("/large"));`,
		`emit(http.getJSON("/fail"));`,
		`for(var i=0;i<5;i++)http.getJSON("/data");emit({});`,
	} {
		c.Script = script
		if _, err := executeWidget(context.Background(), site, c, false); err == nil {
			t.Fatalf("script unexpectedly passed: %s", script)
		}
	}
	if externalCalls.Load() != 0 {
		t.Fatal("credentials could reach another origin")
	}
}

func TestWidgetScriptCancellationAndOutputValidation(t *testing.T) {
	site := Site{ID: "test", URL: "https://example.test/"}
	for _, script := range []string{
		`while(true){}`,
		`emit({toJSON:function(){while(true){}}});`,
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		start := time.Now()
		_, err := executeWidget(ctx, site, widgetTestConfig(script), false)
		cancel()
		if err == nil || time.Since(start) > time.Second {
			t.Fatalf("deadline was not enforced: %v", err)
		}
	}
	for _, script := range []string{
		`emit(null);`, `emit([1,2]);`, `emit(undefined);`, `emit(Promise.resolve({text:"later"}));`,
		`var x={};x.self=x;emit(x);`,
		`emit({text:"x".repeat(65537)});`,
		`emit({items:Array(129).fill(1)});`,
		`emit({text:"x".repeat(8193)});`,
		`var x={};for(var i=0;i<20;i++)x={child:x};emit(x);`,
	} {
		if data, err := executeWidget(context.Background(), site, widgetTestConfig(script), false); err == nil {
			t.Fatalf("unsupported output accepted for %s: %s", script, data)
		}
	}
}

func TestWidgetBacktrackingRegexpIsBounded(t *testing.T) {
	const childFlag = "LANHUB_WIDGET_REGEXP_TEST_CHILD"
	if os.Getenv(childFlag) == "1" {
		site := Site{ID: "regexp-test", URL: "https://example.test/"}
		pattern := `/^(a+)+(?=b)$/.test("a".repeat(32) + "!")`
		start := time.Now()
		_, err := executeWidget(context.Background(), site, widgetTestConfig(`emit({matched:`+pattern+`});`), false)
		if err != nil || time.Since(start) > 2*time.Second {
			t.Fatalf("native regexp did not finish promptly: %v", err)
		}
		// Repeated native calls must still yield to the overall VM deadline.
		start = time.Now()
		_, err = executeWidget(context.Background(), site, widgetTestConfig(`while (true) { `+pattern+`; }`), false)
		if err == nil || time.Since(start) > 5*time.Second {
			t.Fatalf("regexp loop escaped the collector deadline: %v", err)
		}
		return
	}
	// Run in a separate process so a regression cannot hang the test suite.
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, "-test.run=^TestWidgetBacktrackingRegexpIsBounded$")
	command.Env = append(os.Environ(), childFlag+"=1")
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("regexp subprocess exceeded deadline: %s", output)
	}
	if err != nil {
		t.Fatalf("regexp subprocess failed: %v\n%s", err, output)
	}
}

func TestWidgetNetworkRequestsHonorCancellation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := executeWidget(ctx, Site{URL: upstream.URL}, widgetTestConfig(`emit(http.getJSON("/"));`), false)
	if err == nil || time.Since(start) > time.Second {
		t.Fatalf("network deadline not enforced: %v", err)
	}
}

func TestWidgetCacheVisibilityFailureAndPersistence(t *testing.T) {
	var fail atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "secret upstream details", 500)
			return
		}
		w.Write([]byte(`{"text":"current"}`))
	}))
	defer upstream.Close()
	m, site := widgetTestManager(t, upstream.URL)
	c := widgetTestConfig(`emit(http.getJSON("/"));`)
	c.Headers = map[string]string{"Authorization": "secret-value"}
	if err := m.Save(site.ID, &c); err != nil {
		t.Fatal(err)
	}
	c.Headers["Authorization"] = "caller mutation"
	stored, _ := m.Config(site.ID)
	if stored.Headers["Authorization"] != "secret-value" {
		t.Fatal("Save retained caller's mutable headers")
	}
	stored.Headers["Authorization"] = "snapshot mutation"
	again, _ := m.Config(site.ID)
	if again.Headers["Authorization"] != "secret-value" {
		t.Fatal("Config exposed mutable headers")
	}
	info, err := os.Stat(m.path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private file mode %v: %v", info, err)
	}
	reopened, err := OpenWidgetManager(m.path, m.store)
	if err != nil {
		t.Fatal(err)
	}
	if persisted, ok := reopened.Config(site.ID); !ok || persisted.Script != c.Script {
		t.Fatal("private config was not persisted")
	}
	m.collect(context.Background(), true)
	view := m.Views(true)[site.ID]
	if view.Stale || view.UpdatedAt == nil || string(view.Data) != `{"text":"current"}` {
		t.Fatalf("unexpected success view: %+v", view)
	}
	locked := m.Views(false)[site.ID]
	if !locked.Locked || len(locked.Data) != 0 || locked.Error != "" || locked.UpdatedAt != nil {
		t.Fatalf("private result leaked: %+v", locked)
	}
	fail.Store(true)
	m.collect(context.Background(), true)
	stale := m.Views(true)[site.ID]
	if !stale.Stale || stale.Error == "" || string(stale.Data) != string(view.Data) || !stale.UpdatedAt.Equal(*view.UpdatedAt) {
		t.Fatalf("last success lost on failure: %+v", stale)
	}
	raw, _ := json.Marshal(stale)
	if strings.Contains(string(raw), "secret") {
		t.Fatal("upstream error or credentials leaked")
	}
	c.Public = true
	if err := m.Save(site.ID, &c); err != nil {
		t.Fatal(err)
	}
	fail.Store(false)
	m.collect(context.Background(), true)
	if public := m.Views(false)[site.ID]; public.Locked || len(public.Data) == 0 {
		t.Fatal("explicit public summary missing")
	}
	if err := m.store.DeleteSite("Services", site.URL); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Views(true)[site.ID]; ok {
		t.Fatal("deleted site left visible widget")
	}
}

func TestWidgetConfigChangesDiscardOldJobsIncludingABA(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.Write([]byte(`{"text":"old result"}`))
	}))
	defer upstream.Close()
	m, site := widgetTestManager(t, upstream.URL)
	original := widgetTestConfig(`emit(http.getJSON("/"));`)
	if err := m.Save(site.ID, &original); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { m.collect(context.Background(), true); close(done) }()
	<-entered
	changed := widgetTestConfig(`emit({text:"new result"});`)
	if err := m.Save(site.ID, &changed); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(site.ID, &original); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done
	if len(m.Views(true)[site.ID].Data) != 0 {
		t.Fatal("old job republished after config changed and changed back")
	}
	if err := m.Save(site.ID, nil); err != nil {
		t.Fatal(err)
	}
	if len(m.Views(true)) != 0 {
		t.Fatal("deleted widget remained visible")
	}
}

func TestWidgetEndpointsRequireAuthAndKeepScriptsPrivate(t *testing.T) {
	s, h := runtimeTestServer(t, "test-admin", false)
	site := s.store.Get().AllSites()[0]
	target := "/api/widgets/config?id=" + site.ID
	c := widgetTestConfig(`emit({text:"sensitive summary"});`)
	c.Headers = map[string]string{"Authorization": "private-credential"}
	for _, tc := range []struct {
		method, path string
		body         any
	}{{"GET", target, nil}, {"PUT", target, c}, {"DELETE", target, nil}, {"POST", "/api/widgets/test?id=" + site.ID, c}, {"POST", "/api/widgets/refresh?id=" + site.ID, nil}} {
		if rr := runtimeRequest(t, h, tc.method, tc.path, tc.body, "", "localhost", ""); rr.Code != 401 {
			t.Fatalf("%s %s allowed unauthenticated: %d", tc.method, tc.path, rr.Code)
		}
	}
	if rr := runtimeRequest(t, h, "PUT", target, c, "test-admin", "localhost", ""); rr.Code != 200 {
		t.Fatalf("save: %d %s", rr.Code, rr.Body.String())
	}
	s.widgets.collect(context.Background(), true)
	for _, path := range []string{"/api/data", "/api/widgets"} {
		rr := runtimeRequest(t, h, "GET", path, nil, "", "localhost", "")
		if rr.Code != 200 || strings.Contains(rr.Body.String(), "private-credential") || strings.Contains(rr.Body.String(), "sensitive summary") || strings.Contains(rr.Body.String(), "script") {
			t.Fatalf("public data leaked: %s", rr.Body.String())
		}
	}
	rr := runtimeRequest(t, h, "GET", target, nil, "test-admin", "localhost", "")
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "private-credential") {
		t.Fatal("authorized editor cannot retrieve saved private config")
	}
	c.Script = `throw new Error("private-credential");`
	rr = runtimeRequest(t, h, "POST", "/api/widgets/test?id="+site.ID, c, "test-admin", "localhost", "")
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "error") || strings.Contains(rr.Body.String(), "private-credential") {
		t.Fatalf("script error details leaked: %s", rr.Body.String())
	}
	s.widgets.slots <- struct{}{}
	s.widgets.slots <- struct{}{}
	rr = runtimeRequest(t, h, "POST", "/api/widgets/test?id="+site.ID, c, "test-admin", "localhost", "")
	<-s.widgets.slots
	<-s.widgets.slots
	if rr.Code != 429 {
		t.Fatal("test run exceeded shared worker bound")
	}
}

func TestWidgetConfigValidationAndAtomicSaveFailure(t *testing.T) {
	m, site := widgetTestManager(t, "https://example.test/")
	good := widgetTestConfig(`emit({text:"ok"});`)
	if err := m.Save(site.ID, &good); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*WidgetConfig){
		func(c *WidgetConfig) { c.IntervalSeconds = -1 }, func(c *WidgetConfig) { c.IntervalSeconds = 86401 },
		func(c *WidgetConfig) { c.Layout = "html" }, func(c *WidgetConfig) { c.Theme = "bad" },
		func(c *WidgetConfig) { c.Script = "emit({" }, func(c *WidgetConfig) { c.Headers = map[string]string{"Authorization": "x\r\nInjected: y"} },
		func(c *WidgetConfig) { c.Headers = map[string]string{"Host": "other.example"} },
	} {
		c := good
		mutate(&c)
		if err := m.Save(site.ID, &c); err == nil {
			t.Fatal("invalid config accepted")
		}
	}
	m.path = filepath.Join(t.TempDir(), "missing", "widgets.json")
	changed := good
	changed.Script = `emit({text:"changed"});`
	if err := m.Save(site.ID, &changed); err == nil {
		t.Fatal("save to unavailable directory passed")
	}
	saved, _ := m.Config(site.ID)
	if saved.Script != good.Script {
		t.Fatal("failed save changed active config")
	}
}
