package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// VisitStore keeps navigation counts separate from the editable site config.
type VisitStore struct {
	path   string
	mu     sync.RWMutex
	counts map[string]uint64
}

type quickAccessView struct {
	Name  string `json:"name"`
	URL   string `json:"url"`
	Icon  string `json:"icon,omitempty"`
	Count uint64 `json:"count"`
}

func OpenVisitStore(path string) (*VisitStore, error) {
	s := &VisitStore{path: path, counts: make(map[string]uint64)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var saved struct {
		Counts map[string]uint64 `json:"counts"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("parse visits %s: %w", path, err)
	}
	if saved.Counts != nil {
		s.counts = saved.Counts
	}
	return s, nil
}

func (s *VisitStore) Record(url string) error {
	return s.update(url, false)
}

func (s *VisitStore) Reset(url string) error {
	return s.update(url, true)
}

func (s *VisitStore) update(url string, reset bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	counts := make(map[string]uint64, len(s.counts)+1)
	for key, count := range s.counts {
		counts[key] = count
	}
	if reset {
		delete(counts, url)
	} else if counts[url] != ^uint64(0) {
		counts[url]++
	}
	data, err := json.MarshalIndent(struct {
		Counts map[string]uint64 `json:"counts"`
	}{Counts: counts}, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), ".visits-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if _, err := file.Write(append(data, '\n')); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	s.counts = counts
	return nil
}

// Top returns configured URLs with recorded visits, sorted by count then URL.
func (s *VisitStore) Top(cfg Config) []quickAccessView {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	top := make([]quickAccessView, 0, 5)
	seen := make(map[string]bool)
	for _, group := range cfg.Groups {
		for _, site := range group.Sites {
			count := s.counts[site.URL]
			if count == 0 || seen[site.URL] {
				continue
			}
			seen[site.URL] = true
			top = append(top, quickAccessView{Name: site.Name, URL: site.URL, Icon: site.Icon, Count: count})
		}
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].Count != top[j].Count {
			return top[i].Count > top[j].Count
		}
		return top[i].URL < top[j].URL
	})
	return top
}

func (s *server) visitSiteExists(url string) bool {
	for _, site := range s.store.Get().AllSites() {
		if site.URL == url {
			return true
		}
	}
	return false
}

func (s *server) handleVisitRecord(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		URL string `json:"url"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		http.Error(w, "expected one JSON object", http.StatusBadRequest)
		return
	}
	s.updateVisit(w, strings.TrimSpace(payload.URL), false)
}

func (s *server) handleVisitReset(w http.ResponseWriter, r *http.Request) {
	s.updateVisit(w, strings.TrimSpace(r.URL.Query().Get("url")), true)
}

func (s *server) updateVisit(w http.ResponseWriter, url string, reset bool) {
	if url == "" {
		http.Error(w, "url is required", http.StatusBadRequest)
		return
	}
	if !s.visitSiteExists(url) {
		http.Error(w, "site not found", http.StatusNotFound)
		return
	}
	var err error
	if reset {
		err = s.visits.Reset(url)
	} else {
		err = s.visits.Record(url)
	}
	if err != nil {
		http.Error(w, "could not save visit count", http.StatusInternalServerError)
		return
	}
	writeJSON(w, struct {
		OK          bool              `json:"ok"`
		QuickAccess []quickAccessView `json:"quick_access"`
	}{OK: true, QuickAccess: s.visits.Top(s.store.Get())})
}
