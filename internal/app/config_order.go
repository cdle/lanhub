package app

import (
	"errors"
	"fmt"
)

// ErrOrderConflict prevents a browser's old order from overwriting a newer
// configuration, including additions, deletions, and external file edits.
var ErrOrderConflict = errors.New("configuration changed; reload before sorting")

// ReorderGroups accepts a complete permutation of the current category names.
// Group metadata, site records, and each category's site order are retained.
func (s *Store) ReorderGroups(hash string, names []string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkOrderRevisionLocked(hash); err != nil {
		return "", err
	}
	if len(names) != len(s.cfg.Groups) {
		return "", errors.New("groups must list every category exactly once")
	}
	positions := make(map[string]int, len(s.cfg.Groups))
	for i, group := range s.cfg.Groups {
		positions[group.Name] = i
	}
	cfg := cloneConfig(s.cfg)
	ordered := make([]Group, len(names))
	changed := false
	for i, name := range names {
		position, ok := positions[name]
		if !ok {
			return "", errors.New("groups must list every category exactly once")
		}
		delete(positions, name)
		ordered[i] = cfg.Groups[position]
		changed = changed || position != i
	}
	if changed {
		cfg.Groups = ordered
		if err := s.writeLocked(cfg); err != nil {
			return "", err
		}
	}
	return s.hash, nil
}

// ReorderSites changes only the site order inside one category. Shared sites
// retain their fields and memberships, and their other categories' orders.
func (s *Store) ReorderSites(hash, group string, ids []string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkOrderRevisionLocked(hash); err != nil {
		return "", err
	}
	gi := -1
	for i, candidate := range s.cfg.Groups {
		if candidate.Name == group {
			gi = i
			break
		}
	}
	if gi < 0 {
		return "", errors.New("category not found")
	}
	original := s.cfg.Groups[gi].Sites
	if len(ids) != len(original) {
		return "", errors.New("sites must list every site in the category exactly once")
	}
	positions := make(map[string]int, len(original))
	for i, site := range original {
		positions[site.ID] = i
	}
	cfg := cloneConfig(s.cfg)
	changed := false
	for i, id := range ids {
		position, ok := positions[id]
		if !ok {
			return "", errors.New("sites must list every site in the category exactly once")
		}
		delete(positions, id)
		cfg.Groups[gi].Sites[i] = cloneSite(original[position])
		changed = changed || position != i
	}
	if changed {
		if err := s.writeLocked(cfg); err != nil {
			return "", err
		}
	}
	return s.hash, nil
}

func (s *Store) checkOrderRevisionLocked(hash string) error {
	if hash == "" {
		return errors.New("configuration hash is required")
	}
	if err := s.reloadLocked(); err != nil {
		return fmt.Errorf("refresh config before sorting: %w", err)
	}
	if hash != s.hash {
		return ErrOrderConflict
	}
	return nil
}
