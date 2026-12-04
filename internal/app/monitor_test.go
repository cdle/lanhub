package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbeRedactsMalformedRedirectLocations(t *testing.T) {
	for _, location := range []string{
		"https://private.example/%zz?token=redirect-secret",
		"https://user:redirect-secret@private.example/%zz",
	} {
		t.Run(location, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", location)
				w.WriteHeader(http.StatusFound)
			}))
			defer server.Close()
			got := probe(context.Background(), server.URL, time.Second, false)
			if got.State != "down" || got.Error != "request failed" {
				t.Fatalf("redirect error was not redacted: %+v", got)
			}
		})
	}
}

func TestProbeErrorKeepsUsefulCategoriesWithoutTransportDetails(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.Canceled, "request canceled"},
		{context.DeadlineExceeded, "request timed out"},
		{&tls.CertificateVerificationError{Err: errors.New("private certificate details")}, "TLS certificate verification failed"},
		{&net.DNSError{Name: "private-host", Err: "private resolver details"}, "DNS lookup failed"},
		{&net.OpError{Op: "dial", Err: errors.New("private network address")}, "connection failed"},
		{errors.New("private redirect contents"), "request failed"},
	} {
		// The URL wrapper and nested errors must both be safe to publish.
		err := &url.Error{Op: "Get", URL: "https://user:private@example.test/?token=private", Err: tc.err}
		if got := probeError(err); got != tc.want {
			t.Errorf("error category = %q, want %q", got, tc.want)
		}
	}
}

func TestProbeTLSVerificationRequiresOptIn(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "LanHub-monitor/1.0" {
			t.Errorf("unexpected user agent: %s", r.Header.Get("User-Agent"))
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	if got := probe(context.Background(), server.URL, time.Second, false); got.State != "down" {
		t.Fatalf("self-signed certificate accepted by default: %+v", got)
	}
	if got := probe(context.Background(), server.URL, time.Second, true); got.State != "up" || got.Code != http.StatusNoContent {
		t.Fatalf("explicit opt-in failed: %+v", got)
	}
}

func TestProbeUsesCancellationAndHidesURLSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	target := strings.Replace(server.URL, "://", "://user:private-password@", 1) + "/?token=private-token"
	start := time.Now()
	got := probe(ctx, target, 30*time.Second, false)
	if got.State != "down" || time.Since(start) > time.Second {
		t.Fatalf("cancelled probe did not stop promptly: %+v", got)
	}
	if strings.Contains(got.Error, "private-") || strings.Contains(got.Error, server.URL) {
		t.Fatalf("probe error revealed requested URL: %s", got.Error)
	}
}

func TestProbeHTTPStatusesAndRedirectLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/unauthorized":
			w.WriteHeader(http.StatusUnauthorized)
		case "/failed":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			http.Redirect(w, r, "/loop", http.StatusFound)
		}
	}))
	defer server.Close()
	for _, test := range []struct {
		path, state string
		code        int
	}{{"/unauthorized", "up", http.StatusUnauthorized}, {"/failed", "down", http.StatusServiceUnavailable}, {"/loop", "up", http.StatusFound}} {
		got := probe(context.Background(), server.URL+test.path, time.Second, false)
		if got.State != test.state || got.Code != test.code {
			t.Errorf("probe(%s) = %+v, want %s/%d", test.path, got, test.state, test.code)
		}
	}
}

func TestMonitorBoundsConcurrentProbesAndStopsWorkers(t *testing.T) {
	var active, maximum atomic.Int32
	started := make(chan struct{}, 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := active.Add(1)
		defer active.Add(-1)
		for {
			old := maximum.Load()
			if current <= old || maximum.CompareAndSwap(old, current) {
				break
			}
		}
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer server.Close()
	cfg := Config{Title: "Monitor", Groups: []Group{{Name: "Services"}}}
	for i := 0; i < 100; i++ {
		cfg.Groups[0].Sites = append(cfg.Groups[0].Sites, Site{ID: fmt.Sprintf("site-%d", i), Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("%s/%d", server.URL, i)})
	}
	store, _ := configTestStore(t, cfg)
	monitor := NewMonitor(store)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan struct{})
	go func() { monitor.Run(ctx); close(stopped) }()
	for i := 0; i < 8; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("workers did not start")
		}
	}
	for i := 0; i < 100; i++ {
		monitor.Kick()
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("monitor did not cancel requests and workers")
	}
	if maximum.Load() > 8 {
		t.Fatalf("concurrent probes = %d, want at most 8", maximum.Load())
	}
	if len(monitor.Snapshot()) != 0 {
		t.Fatal("cancelled requests were published as failed statuses")
	}
}

func TestMonitorDeduplicatesAndPrunesRemovedURLs(t *testing.T) {
	store, _ := configTestStore(t, Config{Title: "Monitor", Groups: []Group{
		{Name: "First", Sites: []Site{{ID: "a", Name: "A", URL: "https://same.example/"}}},
		{Name: "Second", Sites: []Site{{ID: "b", Name: "B", URL: "https://same.example/"}}},
	}})
	monitor := NewMonitor(store)
	jobs := make(chan probeJob, 8)
	monitor.schedule(jobs)
	if len(jobs) != 1 {
		t.Fatalf("queued %d probes for shared URL, want 1", len(jobs))
	}
	monitor.status["https://same.example/"] = Status{State: "up"}
	if err := store.DeleteSite("First", "https://same.example/"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteSite("Second", "https://same.example/"); err != nil {
		t.Fatal(err)
	}
	monitor.schedule(jobs)
	if len(monitor.Snapshot()) != 0 {
		t.Fatal("removed URL retained stale status")
	}
}

func TestMonitorSchedulesLaterURLsBeforeRepeatingDueEntries(t *testing.T) {
	cfg := Config{Title: "Monitor", Groups: []Group{{Name: "Services"}}}
	for i := 0; i < 20; i++ {
		cfg.Groups[0].Sites = append(cfg.Groups[0].Sites, Site{
			ID: fmt.Sprintf("site-%d", i), Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("https://example.com/%d", i),
		})
	}
	store, _ := configTestStore(t, cfg)
	monitor := NewMonitor(store)
	jobs := make(chan probeJob, 8)
	seen := make(map[string]bool)
	for round := 0; round < 3; round++ {
		monitor.schedule(jobs)
		for len(jobs) > 0 {
			job := <-jobs
			seen[job.url] = true
			// Simulate a completed slow probe that is already due again.
			delete(monitor.running, job.url)
			monitor.lastStart[job.url] = time.Now().Add(-time.Hour)
		}
	}
	if len(seen) != 20 {
		t.Fatalf("scheduled %d distinct URLs after 24 opportunities, want all 20", len(seen))
	}
}
