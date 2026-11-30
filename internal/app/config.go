package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Site is one link on the page.
type Site struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	Desc    string   `json:"desc,omitempty"`
	Icon    string   `json:"icon,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Monitor *bool    `json:"monitor,omitempty"` // nil means true
}

func (s Site) Monitored() bool { return s.Monitor == nil || *s.Monitor }

// Group is a named bucket of links.
type Group struct {
	Name  string `json:"name"`
	Icon  string `json:"icon,omitempty"`
	Note  string `json:"note,omitempty"`
	Sites []Site `json:"sites"`
}

// Config is the on-disk sites.json document. Certificate verification is on by
// default; insecure_skip_verify is an explicit opt-in for self-signed LAN hosts.
type Config struct {
	Title              string       `json:"title"`
	Subtitle           string       `json:"subtitle,omitempty"`
	Interval           JSONDuration `json:"interval,omitempty"`
	Timeout            JSONDuration `json:"timeout,omitempty"`
	InsecureSkipVerify bool         `json:"insecure_skip_verify,omitempty"`
	Groups             []Group      `json:"groups"`
}

// JSONDuration accepts a duration string ("30s") or a number of seconds (0.5).
type JSONDuration time.Duration

func (d JSONDuration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

func (d *JSONDuration) UnmarshalJSON(b []byte) error {
	var value any
	if err := json.Unmarshal(b, &value); err != nil {
		return fmt.Errorf("invalid duration: %w", err)
	}
	var parsed time.Duration
	switch value := value.(type) {
	case string:
		var err error
		parsed, err = time.ParseDuration(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("invalid duration: %w", err)
		}
	case float64:
		nanoseconds := value * float64(time.Second)
		if math.IsNaN(value) || math.IsInf(value, 0) || nanoseconds >= float64(math.MaxInt64) || nanoseconds <= 0 {
			return errors.New("duration must be a finite positive number of seconds")
		}
		parsed = time.Duration(nanoseconds)
	default:
		return errors.New("duration must be a string or a number of seconds")
	}
	if parsed <= 0 {
		return errors.New("duration must be positive")
	}
	*d = JSONDuration(parsed)
	return nil
}

func (d JSONDuration) Duration() time.Duration { return time.Duration(d) }

func (c *Config) applyDefaults() {
	c.Title = strings.TrimSpace(c.Title)
	if c.Title == "" {
		c.Title = "LanHub"
	}
	if c.Interval == 0 {
		c.Interval = JSONDuration(30 * time.Second)
	}
	if c.Timeout == 0 {
		c.Timeout = JSONDuration(3 * time.Second)
	}
}

// validate normalizes accepted input once, so API edits and disk reloads obey
// the same rules and browser links cannot execute script or local-file URLs.
func (c *Config) validate() error {
	c.applyDefaults()
	if c.Interval.Duration() < 5*time.Second || c.Interval.Duration() > 24*time.Hour {
		return errors.New("interval must be between 5s and 24h")
	}
	if c.Timeout.Duration() <= 0 || c.Timeout.Duration() > 60*time.Second {
		return errors.New("timeout must be greater than 0 and at most 60s")
	}
	groups := make(map[string]bool, len(c.Groups))
	for gi := range c.Groups {
		g := &c.Groups[gi]
		g.Name = strings.TrimSpace(g.Name)
		if g.Name == "" {
			return errors.New("group name is required")
		}
		if groups[g.Name] {
			return errors.New("group names must be unique")
		}
		groups[g.Name] = true
		urls := make(map[string]bool, len(g.Sites))
		for si := range g.Sites {
			site := &g.Sites[si]
			site.Name = strings.TrimSpace(site.Name)
			if site.Name == "" {
				return errors.New("site name is required")
			}
			normalized, err := normalizeSiteURL(site.URL)
			if err != nil {
				return fmt.Errorf("invalid site URL: %w", err)
			}
			site.URL = normalized
			if urls[site.URL] {
				return errors.New("site URLs must be unique within a group")
			}
			urls[site.URL] = true
			for ti := range site.Tags {
				site.Tags[ti] = strings.TrimSpace(site.Tags[ti])
			}
		}
	}
	return nil
}

func normalizeSiteURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("URL is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("URL must contain a valid host and port")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	switch u.Scheme {
	case "http", "https", "ssh", "smb", "rtsp", "rdp", "vnc", "ftp", "sftp":
	default:
		return "", errors.New("unsupported URL scheme")
	}
	if u.Host == "" || u.Hostname() == "" || u.Opaque != "" {
		return "", errors.New("URL must contain a host")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("URL port must be between 1 and 65535")
		}
	}
	return u.String(), nil
}

var (
	ErrSiteNotFound  = errors.New("site not found")
	ErrAmbiguousSite = errors.New("site name is ambiguous; specify group and URL")
)

// Store serializes disk reloads and edits and publishes independent snapshots.
type Store struct {
	path string

	mu      sync.RWMutex
	cfg     Config
	raw     []byte
	hash    string
	mod     time.Time
	size    int64
	at      time.Time
	lastErr error
}

func OpenStore(path string) (*Store, error) {
	s := &Store{path: path}
	if err := s.Reload(); err != nil {
		return nil, err
	}
	return s, nil
}

func parseConfig(data []byte) (Config, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' {
		return Config{}, errors.New("config must be a JSON object")
	}
	var cfg Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return Config{}, errors.New("config must contain exactly one JSON document")
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reloadLocked()
}

func (s *Store) reloadLocked() error {
	// Stat the opened file, not its path: an external atomic replacement during
	// this read must remain visible to the next poll.
	f, err := os.Open(s.path)
	if err != nil {
		s.lastErr = err
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		s.lastErr = err
		return err
	}
	data, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil {
		s.lastErr = err
		return err
	}
	if len(data) > 4<<20 {
		return errors.New("config exceeds 4 MiB")
	}
	cfg, err := parseConfig(data)
	if err != nil {
		s.lastErr = err
		return err
	}
	s.publishLocked(cfg, data, info)
	return nil
}

func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

// Snapshot keeps the configuration and its browser cache key from one revision.
func (s *Store) Snapshot() (Config, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg), s.hash
}

func cloneSite(site Site) Site {
	site.Tags = append([]string(nil), site.Tags...)
	if site.Monitor != nil {
		monitor := *site.Monitor
		site.Monitor = &monitor
	}
	return site
}

func cloneConfig(cfg Config) Config {
	groups := make([]Group, len(cfg.Groups))
	for gi, group := range cfg.Groups {
		groups[gi] = group
		groups[gi].Sites = make([]Site, len(group.Sites))
		for si, site := range group.Sites {
			groups[gi].Sites[si] = cloneSite(site)
		}
	}
	cfg.Groups = groups
	return cfg
}

func (s *Store) Hash() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hash
}

func (s *Store) LoadedAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.at
}

// Watch polls file metadata until cancelled. A bad edit leaves the last valid
// config active. Errors are logged without including private config values.
func (s *Store) Watch(ctx context.Context, interval time.Duration, onChange func()) {
	if interval <= 0 {
		interval = 3 * time.Second
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var failed bool
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.mu.Lock()
			info, err := os.Stat(s.path)
			changed := err == nil && (!info.ModTime().Equal(s.mod) || info.Size() != s.size)
			if changed {
				err = s.reloadLocked()
			}
			s.mu.Unlock()
			if err != nil {
				if !failed {
					log.Print("config reload failed; keeping the last valid configuration")
				}
				failed = true
				continue
			}
			failed = false
			if changed {
				log.Print("config reloaded")
				if onChange != nil {
					onChange()
				}
			}
		}
	}
}

func (s *Store) publishLocked(cfg Config, data []byte, info os.FileInfo) {
	sum := sha256.Sum256(data)
	s.cfg = cfg
	s.raw = data
	s.hash = hex.EncodeToString(sum[:])[:12]
	s.mod = info.ModTime()
	s.size = info.Size()
	s.at = time.Now()
	s.lastErr = nil
}

// writeLocked persists a private candidate. Nothing in the active snapshot is
// changed until the temporary file is synced and atomically renamed.
func (s *Store) writeLocked(cfg Config) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > 4<<20 {
		return errors.New("config exceeds 4 MiB")
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".lanhub-config-*")
	if err != nil {
		return fmt.Errorf("create config temporary file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	defer tmp.Close()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	info, err := tmp.Stat()
	if err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	s.publishLocked(cfg, data, info)
	// The file is already committed. Directory syncing improves rename
	// durability where supported; it must not report a failed edit afterward.
	if dir, err := os.Open(filepath.Dir(s.path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

// AddSite appends a site to the named group, creating that group if necessary.
func (s *Store) AddSite(group string, site Site) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadLocked(); err != nil {
		return fmt.Errorf("refresh config before adding site: %w", err)
	}
	cfg := cloneConfig(s.cfg)
	group = strings.TrimSpace(group)
	if group == "" {
		if len(cfg.Groups) == 0 {
			return errors.New("group is required when no groups exist")
		}
		group = cfg.Groups[0].Name
	}
	appendSite(&cfg, group, cloneSite(site))
	return s.writeLocked(cfg)
}

func appendSite(cfg *Config, group string, site Site) {
	for gi := range cfg.Groups {
		if cfg.Groups[gi].Name == group {
			cfg.Groups[gi].Sites = append(cfg.Groups[gi].Sites, site)
			return
		}
	}
	cfg.Groups = append(cfg.Groups, Group{Name: group, Sites: []Site{site}})
}

func removeSite(cfg *Config, gi, si int) {
	cfg.Groups[gi].Sites = append(cfg.Groups[gi].Sites[:si], cfg.Groups[gi].Sites[si+1:]...)
	if len(cfg.Groups[gi].Sites) == 0 {
		cfg.Groups = append(cfg.Groups[:gi], cfg.Groups[gi+1:]...)
	}
}

func replaceSite(cfg *Config, gi, si int, site Site, newGroup string) {
	newGroup = strings.TrimSpace(newGroup)
	if newGroup == "" || newGroup == cfg.Groups[gi].Name {
		cfg.Groups[gi].Sites[si] = cloneSite(site)
		return
	}
	removeSite(cfg, gi, si)
	appendSite(cfg, newGroup, cloneSite(site))
}

// UpdateSite replaces the site identified by (group, oldURL), optionally moving it.
func (s *Store) UpdateSite(group, oldURL string, site Site, newGroup string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadLocked(); err != nil {
		return fmt.Errorf("refresh config before updating site: %w", err)
	}
	cfg := cloneConfig(s.cfg)
	group, oldURL = strings.TrimSpace(group), strings.TrimSpace(oldURL)
	for gi, g := range cfg.Groups {
		if g.Name != group {
			continue
		}
		for si, existing := range g.Sites {
			if existing.URL == oldURL {
				replaceSite(&cfg, gi, si, site, newGroup)
				return s.writeLocked(cfg)
			}
		}
	}
	return ErrSiteNotFound
}

func (s *Store) DeleteSite(group, siteURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadLocked(); err != nil {
		return fmt.Errorf("refresh config before deleting site: %w", err)
	}
	cfg := cloneConfig(s.cfg)
	group, siteURL = strings.TrimSpace(group), strings.TrimSpace(siteURL)
	for gi, g := range cfg.Groups {
		if g.Name != group {
			continue
		}
		for si, site := range g.Sites {
			if site.URL == siteURL {
				removeSite(&cfg, gi, si)
				return s.writeLocked(cfg)
			}
		}
	}
	return ErrSiteNotFound
}

func findUniqueName(cfg Config, name string) (gi, si int, err error) {
	gi, si = -1, -1
	name = strings.TrimSpace(name)
	for groupIndex, g := range cfg.Groups {
		for siteIndex, site := range g.Sites {
			if site.Name == name {
				if gi >= 0 {
					return -1, -1, ErrAmbiguousSite
				}
				gi, si = groupIndex, siteIndex
			}
		}
	}
	if gi < 0 {
		return -1, -1, ErrSiteNotFound
	}
	return gi, si, nil
}

// UpdateSiteByName is retained for older clients. Ambiguous names require the
// group-and-URL selector so one edit cannot silently modify another entry.
func (s *Store) UpdateSiteByName(oldName string, site Site, newGroup string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadLocked(); err != nil {
		return fmt.Errorf("refresh config before updating site: %w", err)
	}
	cfg := cloneConfig(s.cfg)
	gi, si, err := findUniqueName(cfg, oldName)
	if err != nil {
		return err
	}
	replaceSite(&cfg, gi, si, site, newGroup)
	return s.writeLocked(cfg)
}

func (s *Store) DeleteSiteByName(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadLocked(); err != nil {
		return fmt.Errorf("refresh config before deleting site: %w", err)
	}
	cfg := cloneConfig(s.cfg)
	gi, si, err := findUniqueName(cfg, name)
	if err != nil {
		return err
	}
	removeSite(&cfg, gi, si)
	return s.writeLocked(cfg)
}

// AllSites flattens all groups into independent site values.
func (c Config) AllSites() []Site {
	var out []Site
	for _, g := range c.Groups {
		for _, site := range g.Sites {
			out = append(out, cloneSite(site))
		}
	}
	return out
}
