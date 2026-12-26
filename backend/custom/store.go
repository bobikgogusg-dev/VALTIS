package custom

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/secretstore"
)

const DeletedRetention = 7 * 24 * time.Hour

// LocationOverride stores local rename, tags, and group folder surviving subscription refreshes (Invariant #16).
type LocationOverride struct {
	CustomName string   `json:"customName,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Group      string   `json:"group,omitempty"`
}

// DeletedLocation caches a location removed from subscription or deleted by user for 7 days (Invariant #17).
type DeletedLocation struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Protocol    string    `json:"protocol"`
	Address     string    `json:"address"`
	Port        int       `json:"port"`
	RawURI      string    `json:"rawUri"`
	RawXrayJSON string    `json:"rawXrayJson,omitempty"`
	Country     string    `json:"country"`
	DeletedAt   time.Time `json:"deletedAt"`
}

// OverridesBundle is the JSON export/import format (Windscribe-style portable renames/tags/groups/order).
type OverridesBundle struct {
	Overrides map[string]LocationOverride `json:"overrides"`
	Groups    []string                    `json:"groups"`
	Order     []string                    `json:"order"`
}

// Store manages user_overrides.json, user_order.json, and deleted_cache.json cleanly.
type Store struct {
	mu            sync.RWMutex
	dir           string
	overrides     map[string]LocationOverride
	groups        []string
	order         []string
	deleted       map[string]DeletedLocation
	nowFn         func() time.Time
}

// NewStore initializes the location customization store inside baseDir.
func NewStore(baseDir string) *Store {
	s := &Store{
		dir:       baseDir,
		overrides: make(map[string]LocationOverride),
		groups:    []string{},
		order:     []string{},
		deleted:   make(map[string]DeletedLocation),
		nowFn:     time.Now,
	}
	if baseDir != "" {
		s.loadAllLocked()
	}
	return s
}

func (s *Store) overridesPath() string { return filepath.Join(s.dir, "user_overrides.json") }
func (s *Store) orderPath() string     { return filepath.Join(s.dir, "user_order.json") }
func (s *Store) deletedPath() string   { return filepath.Join(s.dir, "deleted_cache.json") }

// GetOverride returns the saved override for locationID if present.
func (s *Store) GetOverride(id string) (LocationOverride, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ov, ok := s.overrides[id]
	if !ok {
		return LocationOverride{}, false
	}
	ov.Tags = append([]string(nil), ov.Tags...)
	return ov, true
}

// AllOverrides returns a snapshot map of all location overrides.
func (s *Store) AllOverrides() map[string]LocationOverride {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]LocationOverride, len(s.overrides))
	for k, v := range s.overrides {
		v.Tags = append([]string(nil), v.Tags...)
		out[k] = v
	}
	return out
}

// SetOverride updates local rename, tags, and group folder for a location and saves user_overrides.json.
func (s *Store) SetOverride(id string, ov LocationOverride) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ov.CustomName = strings.TrimSpace(ov.CustomName)
	ov.Group = strings.TrimSpace(ov.Group)
	cleanTags := make([]string, 0, len(ov.Tags))
	seen := map[string]bool{}
	for _, t := range ov.Tags {
		t = strings.TrimSpace(t)
		if t != "" && !seen[strings.ToLower(t)] {
			seen[strings.ToLower(t)] = true
			cleanTags = append(cleanTags, t)
		}
	}
	ov.Tags = cleanTags
	if ov.CustomName == "" && len(ov.Tags) == 0 && ov.Group == "" {
		delete(s.overrides, id)
	} else {
		s.overrides[id] = ov
		if ov.Group != "" && !slices.Contains(s.groups, ov.Group) {
			s.groups = append(s.groups, ov.Group)
		}
	}
	return s.saveOverridesLocked()
}

// ClearOverrides removes overrides for multiple profile IDs in a single atomic disk write.
func (s *Store) ClearOverrides(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, id := range ids {
		if _, ok := s.overrides[id]; ok {
			delete(s.overrides, id)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveOverridesLocked()
}

// Groups returns user-created group folder names.
func (s *Store) Groups() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.groups...)
}

// AddGroup creates a new group folder name cleanly.
func (s *Store) AddGroup(name string) error {
	n := strings.TrimSpace(name)
	if n == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.groups, n) {
		s.groups = append(s.groups, n)
	}
	return s.saveOverridesLocked()
}

// Order returns the saved drag-and-drop location ID order.
func (s *Store) Order() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.order...)
}

// SetOrder saves drag-and-drop location order to user_order.json.
func (s *Store) SetOrder(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.order = append([]string(nil), ids...)
	return s.saveOrderLocked()
}

// ArchiveDeleted records removed locations into deleted_cache.json for 7 days (Invariant #17).
func (s *Store) ArchiveDeleted(items []DeletedLocation) error {
	if len(items) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowFn()
	s.pruneExpiredDeletedLocked(now)
	for _, item := range items {
		if item.ID == "" {
			continue
		}
		if item.DeletedAt.IsZero() {
			item.DeletedAt = now
		}
		s.deleted[item.ID] = item
	}
	return s.saveDeletedLocked()
}

// ListDeleted returns all restorable locations deleted within the past 7 days.
func (s *Store) ListDeleted() []DeletedLocation {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneExpiredDeletedLocked(s.nowFn())
	out := make([]DeletedLocation, 0, len(s.deleted))
	for _, d := range s.deleted {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b DeletedLocation) int {
		if a.DeletedAt.After(b.DeletedAt) {
			return -1
		}
		if a.DeletedAt.Before(b.DeletedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// Restore pops the requested IDs from deleted_cache.json and returns them for re-insertion.
func (s *Store) Restore(ids []string) ([]DeletedLocation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneExpiredDeletedLocked(s.nowFn())
	restored := make([]DeletedLocation, 0, len(ids))
	for _, id := range ids {
		if item, ok := s.deleted[id]; ok {
			restored = append(restored, item)
			delete(s.deleted, id)
		}
	}
	if err := s.saveDeletedLocked(); err != nil {
		return restored, err
	}
	return restored, nil
}

// ExportJSON serializes renames, tags, groups, and custom order into a portable JSON string.
func (s *Store) ExportJSON() (string, error) {
	s.mu.RLock()
	bundle := OverridesBundle{
		Overrides: s.overrides,
		Groups:    s.groups,
		Order:     s.order,
	}
	s.mu.RUnlock()
	b, err := json.MarshalIndent(bundle, "", "  ")
	return string(b), err
}

// ImportJSON restores renames, tags, groups, and custom order from an exported JSON string.
func (s *Store) ImportJSON(raw string) error {
	var bundle OverridesBundle
	if err := json.Unmarshal([]byte(raw), &bundle); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if bundle.Overrides != nil {
		s.overrides = bundle.Overrides
	}
	if bundle.Groups != nil {
		s.groups = bundle.Groups
	}
	if bundle.Order != nil {
		s.order = bundle.Order
	}
	if err := s.saveOverridesLocked(); err != nil {
		return err
	}
	return s.saveOrderLocked()
}

func (s *Store) pruneExpiredDeletedLocked(now time.Time) {
	cutoff := now.Add(-DeletedRetention)
	for id, item := range s.deleted {
		if item.DeletedAt.Before(cutoff) {
			delete(s.deleted, id)
		}
	}
}

func (s *Store) loadAllLocked() {
	if raw, err := os.ReadFile(s.overridesPath()); err == nil {
		var tmp struct {
			Overrides map[string]LocationOverride `json:"overrides"`
			Groups    []string                    `json:"groups"`
		}
		if json.Unmarshal(raw, &tmp) == nil {
			if tmp.Overrides != nil {
				s.overrides = tmp.Overrides
			}
			if tmp.Groups != nil {
				s.groups = tmp.Groups
			}
		}
	}
	if raw, err := os.ReadFile(s.orderPath()); err == nil {
		var ord []string
		if json.Unmarshal(raw, &ord) == nil {
			s.order = ord
		}
	}
	if raw, err := os.ReadFile(s.deletedPath()); err == nil {
		if plain, derr := secretstore.Unprotect(raw); derr == nil {
			var del map[string]DeletedLocation
			if json.Unmarshal(plain, &del) == nil {
				s.deleted = del
				s.pruneExpiredDeletedLocked(s.nowFn())
			}
		}
	}
}

func writeAtomicCustom(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".custom-tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Store) saveOverridesLocked() error {
	if s.dir == "" {
		return nil
	}
	payload := struct {
		Overrides map[string]LocationOverride `json:"overrides"`
		Groups    []string                    `json:"groups"`
	}{
		Overrides: s.overrides,
		Groups:    s.groups,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomicCustom(s.overridesPath(), b)
}

func (s *Store) saveOrderLocked() error {
	if s.dir == "" {
		return nil
	}
	b, err := json.MarshalIndent(s.order, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomicCustom(s.orderPath(), b)
}

func (s *Store) saveDeletedLocked() error {
	if s.dir == "" {
		return nil
	}
	b, err := json.MarshalIndent(s.deleted, "", "  ")
	if err != nil {
		return err
	}
	enc, err := secretstore.Protect(b)
	if err != nil {
		return err
	}
	return writeAtomicCustom(s.deletedPath(), enc)
}
