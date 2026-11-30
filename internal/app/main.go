package app

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

//go:embed web
var webFS embed.FS

type server struct {
	store        *Store
	mon          *Monitor
	visits       *VisitStore
	token        string
	allowedHosts map[string]bool
	mcpWrite     bool
}

// tagList accepts tags as a JSON array ([]string) or as a single
// comma-separated string ("a, b"), so both frontend generations work.
type tagList []string

func (t *tagList) UnmarshalJSON(b []byte) error {
	b = []byte(strings.TrimSpace(string(b)))
	if len(b) == 0 || string(b) == "null" {
		*t = nil
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		var out []string
		for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' }) {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
		*t = out
		return nil
	}
	var arr []string
	if err := json.Unmarshal(b, &arr); err != nil {
		return err
	}
	*t = arr
	return nil
}

type sitePayload struct {
	Group   string  `json:"group"`
	Name    string  `json:"name"`
	URL     string  `json:"url"`
	Desc    string  `json:"desc"`
	Icon    string  `json:"icon"`
	Tags    tagList `json:"tags"`
	Monitor *bool   `json:"monitor"`
}

func (p sitePayload) site() Site {
	return Site{
		Name:    strings.TrimSpace(p.Name),
		URL:     strings.TrimSpace(p.URL),
		Desc:    p.Desc,
		Icon:    p.Icon,
		Tags:    []string(p.Tags),
		Monitor: p.Monitor,
	}
}

type siteView struct {
	Site
	Monitored bool    `json:"monitored"`
	Status    *Status `json:"status,omitempty"`
}

type groupView struct {
	Name  string     `json:"name"`
	Icon  string     `json:"icon,omitempty"`
	Note  string     `json:"note,omitempty"`
	Sites []siteView `json:"sites"`
}

type statsView struct {
	Total    int    `json:"total"`
	Up       int    `json:"up"`
	Down     int    `json:"down"`
	Unknown  int    `json:"unknown"`
	LastSeen string `json:"last_seen,omitempty"`
}

type dataView struct {
	Title        string            `json:"title"`
	Subtitle     string            `json:"subtitle,omitempty"`
	Hash         string            `json:"hash"`
	Interval     float64           `json:"interval_seconds"`
	Groups       []groupView       `json:"groups"`
	Stats        statsView         `json:"stats"`
	ServerTime   time.Time         `json:"server_time"`
	UptimeSec    int64             `json:"uptime_seconds"`
	QuickAccess  []quickAccessView `json:"quick_access"`
	AuthRequired bool              `json:"auth_required"`
	CanWrite     bool              `json:"can_write"`
}

func (s *server) handleData(w http.ResponseWriter, r *http.Request) {
	view := s.data()
	view.AuthRequired = s.token != ""
	view.CanWrite = s.token != "" && s.authorized(r)
	writeJSON(w, view)
}

func (s *server) data() dataView {
	cfg, hash := s.store.Snapshot()
	st := s.mon.Snapshot()

	resp := dataView{
		Title:       cfg.Title,
		Subtitle:    cfg.Subtitle,
		Hash:        hash,
		Interval:    cfg.Interval.Duration().Seconds(),
		ServerTime:  time.Now(),
		UptimeSec:   int64(s.mon.Uptime().Seconds()),
		QuickAccess: s.visits.Top(cfg),
		Groups:      make([]groupView, 0, len(cfg.Groups)),
	}
	stats := statsView{}
	var last time.Time
	for _, g := range cfg.Groups {
		gv := groupView{Name: g.Name, Icon: g.Icon, Note: g.Note, Sites: make([]siteView, 0, len(g.Sites))}
		for _, site := range g.Sites {
			watch := site.Monitored() && isHTTP(site.URL)
			sv := siteView{Site: site, Monitored: watch}
			if stt, ok := st[site.URL]; ok && watch {
				copy := stt
				sv.Status = &copy
				if copy.CheckedAt.After(last) {
					last = copy.CheckedAt
				}
				switch copy.State {
				case "up":
					stats.Up++
				case "down":
					stats.Down++
				default:
					if watch {
						stats.Unknown++
					}
				}
			} else if watch {
				stats.Unknown++
			}
			stats.Total++
			gv.Sites = append(gv.Sites, sv)
		}
		resp.Groups = append(resp.Groups, gv)
	}
	if !last.IsZero() {
		stats.LastSeen = last.UTC().Format(time.RFC3339)
	}
	resp.Stats = stats
	return resp
}

func (s *server) handleCheck(w http.ResponseWriter, r *http.Request) {
	s.mon.Kick()
	writeJSON(w, map[string]any{"ok": true, "forced_at": time.Now()})
}

// writeStoreErr reports a store error in plain text (the deployed
// frontend shows the body as-is). "not found" maps to 404.
func writeStoreErr(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	if errors.Is(err, ErrSiteNotFound) {
		code = http.StatusNotFound
	}
	if errors.Is(err, ErrAmbiguousSite) {
		code = http.StatusConflict
	}
	http.Error(w, err.Error(), code)
}

func (s *server) decodeSite(w http.ResponseWriter, r *http.Request) (sitePayload, bool) {
	var p sitePayload
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return p, false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		http.Error(w, "expected one JSON object", http.StatusBadRequest)
		return p, false
	}
	if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.URL) == "" {
		http.Error(w, "name and url required", http.StatusBadRequest)
		return p, false
	}
	return p, true
}

func (s *server) handleSiteAdd(w http.ResponseWriter, r *http.Request) {
	p, ok := s.decodeSite(w, r)
	if !ok {
		return
	}
	if err := s.store.AddSite(p.Group, p.site()); err != nil {
		writeStoreErr(w, err)
		return
	}
	s.mon.Kick()
	writeJSON(w, map[string]any{"ok": true, "hash": s.store.Hash()})
}

func (s *server) handleSiteUpdate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.decodeSite(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	// Deployed frontend identifies the entry by its old name;
	// the older frontend used group+url. Support both.
	if oldName := q.Get("name"); oldName != "" {
		if err := s.store.UpdateSiteByName(oldName, p.site(), p.Group); err != nil {
			writeStoreErr(w, err)
			return
		}
		s.mon.Kick()
		writeJSON(w, map[string]any{"ok": true, "hash": s.store.Hash()})
		return
	}
	oldGroup, oldURL := q.Get("group"), q.Get("url")
	if oldGroup == "" || oldURL == "" {
		http.Error(w, "name or group and url query params required", http.StatusBadRequest)
		return
	}
	if err := s.store.UpdateSite(oldGroup, oldURL, p.site(), p.Group); err != nil {
		writeStoreErr(w, err)
		return
	}
	s.mon.Kick()
	writeJSON(w, map[string]any{"ok": true, "hash": s.store.Hash()})
}

func (s *server) handleSiteDelete(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	// Deployed frontend deletes by name; the older one by group+url.
	if name := q.Get("name"); name != "" {
		if err := s.store.DeleteSiteByName(name); err != nil {
			writeStoreErr(w, err)
			return
		}
		s.mon.Kick()
		writeJSON(w, map[string]any{"ok": true, "hash": s.store.Hash()})
		return
	}
	group, url := q.Get("group"), q.Get("url")
	if group == "" || url == "" {
		http.Error(w, "name or group and url query params required", http.StatusBadRequest)
		return
	}
	if err := s.store.DeleteSite(group, url); err != nil {
		writeStoreErr(w, err)
		return
	}
	s.mon.Kick()
	writeJSON(w, map[string]any{"ok": true, "hash": s.store.Hash()})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		h.ServeHTTP(w, r)
	})
}

func withLogging(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		h.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") || sw.code >= 400 {
			log.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.code, time.Since(start).Round(time.Millisecond))
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
