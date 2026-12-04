package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// WidgetConfig is private server configuration. Only renderer fields and approved
// output are copied into views; collector scripts and headers remain private.
type WidgetConfig struct {
	Enabled         bool              `json:"enabled"`
	Public          bool              `json:"public"`
	Layout          string            `json:"layout"`
	Theme           string            `json:"theme"`
	IntervalSeconds int               `json:"interval_seconds"`
	Script          string            `json:"script"`
	Headers         map[string]string `json:"headers,omitempty"`
	CustomHTML      string            `json:"custom_html,omitempty"`
	CustomCSS       string            `json:"custom_css,omitempty"`
	CustomJS        string            `json:"custom_js,omitempty"`
}

type WidgetView struct {
	Enabled         bool            `json:"enabled"`
	Public          bool            `json:"public"`
	Layout          string          `json:"layout"`
	Theme           string          `json:"theme"`
	IntervalSeconds int             `json:"interval_seconds"`
	Data            json.RawMessage `json:"data,omitempty"`
	Error           string          `json:"error,omitempty"`
	UpdatedAt       *time.Time      `json:"updated_at,omitempty"`
	Stale           bool            `json:"stale"`
	Locked          bool            `json:"locked"`
	CustomHTML      string          `json:"custom_html,omitempty"`
	CustomCSS       string          `json:"custom_css,omitempty"`
	CustomJS        string          `json:"custom_js,omitempty"`
}

type widgetResult struct {
	data      json.RawMessage
	updated   time.Time
	attempted time.Time
	failed    bool
	revision  string
}

type WidgetManager struct {
	mu          sync.RWMutex
	path        string
	store       *Store
	mon         *Monitor
	configs     map[string]WidgetConfig
	results     map[string]widgetResult
	kick        chan struct{}
	wake        chan struct{}
	slots       chan struct{}
	generation  map[string]uint64
	subscribers map[*widgetSubscriber]struct{}
	running     map[string]bool
	workers     sync.WaitGroup
	autoCtx     context.Context
	autoCancel  context.CancelFunc
	closed      bool
}

func defaultWidgetConfig() WidgetConfig {
	return WidgetConfig{Layout: "metrics", Theme: "paper", IntervalSeconds: 30, Script: `emit({ metrics: [{ label: "Status", value: "Ready" }] });`}
}

func validateWidgetConfig(c *WidgetConfig) error {
	if c.Layout == "" {
		c.Layout = "metrics"
	}
	if c.Theme == "" {
		c.Theme = "paper"
	}
	if c.IntervalSeconds == 0 {
		c.IntervalSeconds = 30
	}
	if c.Layout != "metrics" && c.Layout != "list" && c.Layout != "progress" && c.Layout != "summary" && c.Layout != "custom" {
		return errors.New("layout must be metrics, list, progress, summary or custom")
	}
	if c.Theme != "paper" && c.Theme != "ocean" && c.Theme != "night" {
		return errors.New("invalid theme")
	}
	if c.IntervalSeconds < 1 || c.IntervalSeconds > 86400 {
		return errors.New("interval_seconds must be between 1 and 86400")
	}
	if len(c.Script) > 64<<10 || (c.Enabled && strings.TrimSpace(c.Script) == "") {
		return errors.New("script must contain at most 64 KiB")
	}
	if len(c.CustomHTML) > 32<<10 || len(c.CustomCSS) > 32<<10 || len(c.CustomJS) > 32<<10 {
		return errors.New("custom HTML, CSS and JavaScript must each contain at most 32 KiB")
	}
	if len(c.Headers) > 16 {
		return errors.New("at most 16 private headers are allowed")
	}
	for name, value := range c.Headers {
		if !validHeaderName(name) || len(value) > 8192 || strings.ContainsAny(value, "\r\n\x00") {
			return errors.New("invalid private HTTP header")
		}
		switch strings.ToLower(name) {
		case "host", "connection", "proxy-authorization", "proxy-connection", "content-length", "transfer-encoding", "upgrade":
			return errors.New("unsupported private HTTP header")
		}
	}
	if _, err := goja.Compile("widget.js", "(function(){\n"+c.Script+"\n})", true); err != nil {
		return errors.New("invalid JavaScript syntax")
	}
	return nil
}

func validHeaderName(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, c := range []byte(s) {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c))) {
			return false
		}
	}
	return true
}

func cloneWidgetConfig(c WidgetConfig) WidgetConfig {
	headers := make(map[string]string, len(c.Headers))
	for k, v := range c.Headers {
		headers[k] = v
	}
	c.Headers = headers
	return c
}

func OpenWidgetManager(path string, store *Store, monitor ...*Monitor) (*WidgetManager, error) {
	m := &WidgetManager{path: path, store: store, configs: map[string]WidgetConfig{}, results: map[string]widgetResult{}, kick: make(chan struct{}, 1), wake: make(chan struct{}, 1), slots: make(chan struct{}, 2), generation: make(map[string]uint64), subscribers: make(map[*widgetSubscriber]struct{}), running: make(map[string]bool)}
	if len(monitor) > 0 {
		m.mon = monitor[0]
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 2<<20 {
		return nil, errors.New("widget configuration exceeds 2 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m.configs); err != nil {
		return nil, errors.New("invalid widget configuration")
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid widget configuration")
	}
	if m.configs == nil {
		m.configs = map[string]WidgetConfig{}
	}
	for id, c := range m.configs {
		if !validSiteID(id) {
			return nil, errors.New("valid widget site ID is required")
		}
		if err := validateWidgetConfig(&c); err != nil {
			return nil, err
		}
		m.configs[id] = c
	}
	return m, nil
}

func (m *WidgetManager) Config(id string) (WidgetConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.configs[id]
	return cloneWidgetConfig(c), ok
}

func (m *WidgetManager) Save(id string, c *WidgetConfig) error {
	if !validSiteID(id) {
		return errors.New("invalid site ID")
	}
	if c != nil {
		candidate := cloneWidgetConfig(*c)
		if err := validateWidgetConfig(&candidate); err != nil {
			return err
		}
		c = &candidate
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := make(map[string]WidgetConfig, len(m.configs)+1)
	for k, v := range m.configs {
		next[k] = v
	}
	if c == nil {
		delete(next, id)
	} else {
		next[id] = *c
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if len(raw) > 2<<20 {
		return errors.New("widget configuration exceeds 2 MiB")
	}
	f, err := os.CreateTemp(filepath.Dir(m.path), ".lanhub-widgets-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(append(raw, '\n'))
	}
	if err == nil {
		err = f.Sync()
	}
	if err == nil {
		err = f.Close()
	}
	if err == nil {
		err = os.Rename(f.Name(), m.path)
	}
	if err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(m.path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	m.configs = next
	m.generation[id]++
	delete(m.results, id) // Changed source/credentials must never display results from the previous config.
	m.notifySubscribersLocked()
	m.wakeAutomatic()
	return nil
}

func (m *WidgetManager) Kick() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

func widgetRevision(c WidgetConfig, site Site, insecure bool, group ...string) string {
	b, _ := json.Marshal(struct {
		Config   WidgetConfig
		Site     Site
		Insecure bool
		Group    []string
	}{c, site, insecure, group})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (m *WidgetManager) Views(authorized bool) map[string]WidgetView {
	cfg := m.store.Get()
	sites := map[string]Site{}
	for _, s := range cfg.AllSites() {
		sites[s.ID] = s
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]WidgetView)
	for id, c := range m.configs {
		site, exists := sites[id]
		if !exists || !c.Enabled {
			continue
		}
		v := WidgetView{Enabled: c.Enabled, Public: c.Public, Layout: c.Layout, Theme: c.Theme, IntervalSeconds: c.IntervalSeconds, Locked: !c.Public && !authorized}
		if !v.Locked {
			if c.Layout == "custom" {
				v.CustomHTML, v.CustomCSS, v.CustomJS = c.CustomHTML, c.CustomCSS, c.CustomJS
			}
			r := m.results[id]
			if r.revision == widgetRevision(c, site, cfg.InsecureSkipVerify, widgetSiteGroup(cfg, id)) {
				v.Data = append(json.RawMessage(nil), r.data...)
				if !r.updated.IsZero() {
					updated := r.updated
					v.UpdatedAt = &updated
				}
				v.Stale = r.updated.IsZero() || r.failed || time.Since(r.updated) > time.Duration(c.IntervalSeconds*2)*time.Second
				if r.failed {
					v.Error = "Unable to update summary"
				}
			} else {
				v.Stale = true
			}
		}
		out[id] = v
	}
	return out
}

func (m *WidgetManager) Run(ctx context.Context) {
	// Poll only the inexpensive due checks. Collector execution remains shared
	// across subscribers, bounded by slots, and never overlaps itself.
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	defer func() {
		m.closeSubscribers()
		m.workers.Wait()
	}()
	_, lastHash := m.store.Snapshot()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.kick:
			// Explicit editor/MCP refresh requests still work without a viewer.
			m.collect(ctx, true)
			continue
		case <-m.wake:
		case <-tick.C:
		}
		m.mu.Lock()
		if len(m.subscribers) == 0 || m.closed {
			m.mu.Unlock()
			continue
		}
		if m.autoCtx == nil || m.autoCtx.Err() != nil {
			m.autoCtx, m.autoCancel = context.WithCancel(ctx)
		}
		automatic := m.autoCtx
		m.mu.Unlock()
		// Site changes/removals also change the projected views even when no
		// enabled collector needs to run. The store hash excludes probe changes.
		if _, hash := m.store.Snapshot(); hash != lastHash {
			lastHash = hash
			m.notifySubscribers()
		}
		// Do not wait for every collector: one slow card must not delay a
		// different card's one-second cadence when a worker slot is free.
		m.dispatch(automatic, false, false)
	}
}

func (m *WidgetManager) collect(ctx context.Context, force bool) {
	m.dispatch(ctx, force, true)
}

func (m *WidgetManager) dispatch(ctx context.Context, force, wait bool) {
	cfg := m.store.Get()
	statuses := map[string]Status{}
	if m.mon != nil {
		statuses = m.mon.Snapshot()
	}
	sites := map[string]Site{}
	for _, s := range cfg.AllSites() {
		sites[s.ID] = s
	}
	m.mu.RLock()
	configs := make(map[string]WidgetConfig, len(m.configs))
	generations := make(map[string]uint64, len(m.configs))
	for id, c := range m.configs {
		configs[id] = cloneWidgetConfig(c)
		generations[id] = m.generation[id]
	}
	m.mu.RUnlock()
	var wg sync.WaitGroup
	for id, c := range configs {
		site, exists := sites[id]
		if !exists || !c.Enabled {
			continue
		}
		group := widgetSiteGroup(cfg, id)
		revision := widgetRevision(c, site, cfg.InsecureSkipVerify, group)
		m.mu.RLock()
		old := m.results[id]
		running := m.running[id]
		m.mu.RUnlock()
		if running {
			continue
		}
		retry := time.Duration(c.IntervalSeconds) * time.Second
		if !force && old.revision == revision && time.Since(old.attempted) < retry {
			continue
		}
		if wait {
			select {
			case <-ctx.Done():
				wg.Wait()
				return
			case m.slots <- struct{}{}:
			}
		} else {
			select {
			case m.slots <- struct{}{}:
			default:
				continue
			}
		}
		m.mu.Lock()
		if m.running[id] || m.generation[id] != generations[id] || ctx.Err() != nil {
			m.mu.Unlock()
			<-m.slots
			continue
		}
		m.running[id] = true
		m.mu.Unlock()
		wg.Add(1)
		m.workers.Add(1)
		go func(id string, c WidgetConfig, site Site, rev string, variables map[string]any) {
			defer m.workers.Done()
			defer wg.Done()
			defer func() { <-m.slots }()
			attempted := time.Now()
			data, err := executeWidget(ctx, site, c, cfg.InsecureSkipVerify, variables)
			m.mu.Lock()
			defer m.mu.Unlock()
			defer delete(m.running, id)
			// Closing the final viewer cancels automatic jobs. Retain the last
			// successful value without publishing a cancellation as a failure.
			if ctx.Err() != nil {
				return
			}
			current, exists := m.configs[id]
			if !exists || m.generation[id] != generations[id] || widgetRevision(current, site, cfg.InsecureSkipVerify, group) != rev {
				return
			}
			r := m.results[id]
			if r.revision != rev {
				r = widgetResult{revision: rev}
			}
			r.attempted = attempted
			r.failed = err != nil
			if err == nil {
				r.data = data
				r.updated = time.Now()
			}
			m.results[id] = r
			m.notifySubscribersLocked()
		}(id, c, site, revision, widgetSystemVariables(site, group, statuses[site.URL]))
	}
	if wait {
		wg.Wait()
	}
}

func (s *server) widgetSite(r *http.Request) (Site, bool) {
	id := r.URL.Query().Get("id")
	for _, site := range s.store.Get().AllSites() {
		if site.ID == id && id != "" {
			return site, true
		}
	}
	return Site{}, false
}

func (s *server) handleWidgets(w http.ResponseWriter, r *http.Request) {
	if s.widgets == nil {
		writeJSON(w, map[string]any{"widgets": map[string]WidgetView{}})
		return
	}
	writeJSON(w, map[string]any{"widgets": s.widgets.Views(s.token != "" && s.authorized(r))})
}

func (s *server) handleWidgetGet(w http.ResponseWriter, r *http.Request) {
	site, ok := s.widgetSite(r)
	if !ok {
		http.Error(w, "site not found", 404)
		return
	}
	c, ok := s.widgets.Config(site.ID)
	if !ok {
		c = defaultWidgetConfig()
	}
	writeJSON(w, c)
}

func decodeWidgetConfig(w http.ResponseWriter, r *http.Request) (WidgetConfig, bool) {
	var c WidgetConfig
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 384<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		http.Error(w, "invalid widget configuration", 400)
		return c, false
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		http.Error(w, "expected one JSON object", 400)
		return c, false
	}
	if err := validateWidgetConfig(&c); err != nil {
		http.Error(w, err.Error(), 400)
		return c, false
	}
	return c, true
}

func (s *server) handleWidgetPut(w http.ResponseWriter, r *http.Request) {
	site, ok := s.widgetSite(r)
	if !ok {
		http.Error(w, "site not found", 404)
		return
	}
	c, ok := decodeWidgetConfig(w, r)
	if !ok {
		return
	}
	if err := s.widgets.Save(site.ID, &c); err != nil {
		http.Error(w, "unable to save widget", 500)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *server) handleWidgetDelete(w http.ResponseWriter, r *http.Request) {
	site, ok := s.widgetSite(r)
	if !ok {
		http.Error(w, "site not found", 404)
		return
	}
	if err := s.widgets.Save(site.ID, nil); err != nil {
		http.Error(w, "unable to delete widget", 500)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *server) handleWidgetRefresh(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.widgetSite(r); !ok {
		http.Error(w, "site not found", 404)
		return
	}
	s.widgets.Kick()
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *server) handleWidgetTest(w http.ResponseWriter, r *http.Request) {
	site, ok := s.widgetSite(r)
	if !ok {
		http.Error(w, "site not found", 404)
		return
	}
	c, ok := decodeWidgetConfig(w, r)
	if !ok {
		return
	}
	select {
	case s.widgets.slots <- struct{}{}:
		defer func() { <-s.widgets.slots }()
	default:
		http.Error(w, "widget workers busy", 429)
		return
	}
	cfg := s.store.Get()
	var status Status
	if s.mon != nil {
		status = s.mon.Snapshot()[site.URL]
	}
	data, err := executeWidget(r.Context(), site, c, cfg.InsecureSkipVerify, widgetSystemVariables(site, widgetSiteGroup(cfg, site.ID), status))
	if err != nil {
		writeJSON(w, map[string]string{"error": "Script failed, timed out, or emitted unsupported data"})
		return
	}
	writeJSON(w, map[string]any{"data": data})
}
