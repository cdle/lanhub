package app

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Site is one link on the page.
type Site struct {
	ID      string   `json:"id,omitempty"`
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
	ids := make(map[string]Site)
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
		groupIDs := make(map[string]bool, len(g.Sites))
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
			if !validSiteID(site.ID) {
				return errors.New("site IDs must contain 1 to 64 letters, digits, underscores or hyphens")
			}
			if groupIDs[site.ID] {
				return errors.New("site IDs must be unique within a group")
			}
			groupIDs[site.ID] = true
			if urls[site.URL] {
				return errors.New("site URLs must be unique within a group")
			}
			urls[site.URL] = true
			for ti := range site.Tags {
				site.Tags[ti] = strings.TrimSpace(site.Tags[ti])
			}
			if existing, ok := ids[site.ID]; ok && !reflect.DeepEqual(existing, *site) {
				return errors.New("sites sharing an ID across groups must have identical fields")
			}
			ids[site.ID] = *site
		}
	}
	return nil
}

func validSiteID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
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

var ErrSiteNotFound = errors.New("site not found")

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

const maxSiteGroups = 64

func normalizedSiteGroups(groups []string) ([]string, error) {
	if len(groups) == 0 {
		return nil, errors.New("at least one group is required")
	}
	if len(groups) > maxSiteGroups {
		return nil, fmt.Errorf("a site may belong to at most %d groups", maxSiteGroups)
	}
	out := make([]string, 0, len(groups))
	seen := make(map[string]bool, len(groups))
	for _, group := range groups {
		group = strings.TrimSpace(group)
		if group == "" {
			return nil, errors.New("group name is required")
		}
		if !seen[group] {
			seen[group] = true
			out = append(out, group)
		}
	}
	return out, nil
}

// AddSiteGroups adds one logical site to every selected group in one commit.
func (s *Store) AddSiteGroups(groups []string, site Site) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadLocked(); err != nil {
		return fmt.Errorf("refresh config before adding site: %w", err)
	}
	cfg := cloneConfig(s.cfg)
	groups, err := normalizedSiteGroups(groups)
	if err != nil {
		return err
	}
	if site.ID == "" {
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			return fmt.Errorf("create site ID: %w", err)
		}
		site.ID = "s_" + hex.EncodeToString(id[:])
	}
	for _, existing := range cfg.AllSites() {
		if existing.ID == site.ID {
			return errors.New("site ID already exists; update its groups instead")
		}
	}
	for _, group := range groups {
		appendSite(&cfg, group, cloneSite(site))
	}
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

// replaceSiteGroups preserves existing positions and group metadata wherever a
// membership remains. New memberships are appended in the requested order.
func replaceSiteGroups(cfg *Config, site Site, groups []string) {
	wanted := make(map[string]bool, len(groups))
	for _, group := range groups {
		wanted[group] = true
	}
	retained := make(map[string]bool, len(groups))
	for gi := len(cfg.Groups) - 1; gi >= 0; gi-- {
		group := &cfg.Groups[gi]
		for si := len(group.Sites) - 1; si >= 0; si-- {
			if group.Sites[si].ID != site.ID {
				continue
			}
			if wanted[group.Name] {
				group.Sites[si] = cloneSite(site)
				retained[group.Name] = true
			} else {
				removeSite(cfg, gi, si)
			}
			break // Validation permits only one copy of an ID per group.
		}
	}
	for _, group := range groups {
		if !retained[group] {
			appendSite(cfg, group, cloneSite(site))
			retained[group] = true
		}
	}
}

func findSite(cfg Config, group, siteURL string) (gi, si int, err error) {
	group, siteURL = strings.TrimSpace(group), strings.TrimSpace(siteURL)
	for gi, g := range cfg.Groups {
		if g.Name != group {
			continue
		}
		for si, site := range g.Sites {
			if site.URL == siteURL {
				return gi, si, nil
			}
		}
	}
	return -1, -1, ErrSiteNotFound
}

// UpdateSiteGroups replaces all memberships and editable fields for the site
// selected by one existing membership. Its stable ID is never caller-replaced.
func (s *Store) UpdateSiteGroups(group, oldURL string, site Site, groups []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadLocked(); err != nil {
		return fmt.Errorf("refresh config before updating site: %w", err)
	}
	groups, err := normalizedSiteGroups(groups)
	if err != nil {
		return err
	}
	cfg := cloneConfig(s.cfg)
	gi, si, err := findSite(cfg, group, oldURL)
	if err != nil {
		return err
	}
	site.ID = cfg.Groups[gi].Sites[si].ID
	replaceSiteGroups(&cfg, site, groups)
	return s.writeLocked(cfg)
}

func (s *Store) DeleteSite(group, siteURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadLocked(); err != nil {
		return fmt.Errorf("refresh config before deleting site: %w", err)
	}
	cfg := cloneConfig(s.cfg)
	gi, si, err := findSite(cfg, group, siteURL)
	if err != nil {
		return err
	}
	removeSite(&cfg, gi, si)
	return s.writeLocked(cfg)
}

// SiteGroups lists a logical site's memberships in configuration order.
func (c Config) SiteGroups(id string) []string {
	var groups []string
	for _, group := range c.Groups {
		for _, site := range group.Sites {
			if site.ID == id {
				groups = append(groups, group.Name)
				break
			}
		}
	}
	return groups
}

// AllSites returns one independent value per logical site, in first membership order.
func (c Config) AllSites() []Site {
	var out []Site
	seen := make(map[string]bool)
	for _, g := range c.Groups {
		for _, site := range g.Sites {
			if seen[site.ID] {
				continue
			}
			seen[site.ID] = true
			out = append(out, cloneSite(site))
		}
	}
	return out
}
