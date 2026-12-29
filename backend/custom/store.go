package custom

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/secretstore"
)

const (
	DeletedRetention       = 7 * 24 * time.Hour
	MaxDeletedArchiveItems = 120
)

// LocationOverride stores local rename, tags, and group folder surviving subscription refreshes (Invariant #16).
type LocationOverride struct {
	CustomName string   `json:"customName,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Group      string   `json:"group,omitempty"`
}

// DeletedLocation caches a location removed from subscription or deleted by user for 7 days (Invariant #17).
type DeletedLocation struct {
	ID           string    `json:"id"`
	SubID        string    `json:"subId,omitempty"`
	HideServerIP bool      `json:"hideServerIp,omitempty"`
	LockExport   bool      `json:"lockExport,omitempty"`
	Name         string    `json:"name"`
	Protocol     string    `json:"protocol"`
	Address      string    `json:"address"`
	Port         int       `json:"port"`
	RawURI       string    `json:"rawUri"`
	RawXrayJSON  string    `json:"rawXrayJson,omitempty"`
	Country      string    `json:"country"`
	DeletedAt    time.Time `json:"deletedAt"`
}

// OverridesBundle is the JSON export/import format (Windscribe-style portable renames/tags/groups/order).
type OverridesBundle struct {
	Overrides map[string]LocationOverride `json:"overrides"`
	Groups    []string                    `json:"groups"`
	Order     []string                    `json:"order"`
}

// Store manages user_overrides.json, user_order.json, and deleted_cache.json cleanly.
type Store struct {
	mu              sync.RWMutex
	dir             string
	overrides       map[string]LocationOverride
	groups          []string
	order           []string
	deleted         map[string]DeletedLocation
	deletedReadOnly bool
	nowFn           func() time.Time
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

func cloneOverridesMap(src map[string]LocationOverride) map[string]LocationOverride {
	out := make(map[string]LocationOverride, len(src))
	for k, v := range src {
		v.Tags = append([]string(nil), v.Tags...)
		out[k] = v
	}
	return out
}

func cloneDeletedMap(src map[string]DeletedLocation) map[string]DeletedLocation {
	out := make(map[string]DeletedLocation, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func normalizeOverride(ov LocationOverride) LocationOverride {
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
	return ov
}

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
	return cloneOverridesMap(s.overrides)
}

// SetOverride updates local rename, tags, and group folder for a location and saves user_overrides.json atomically.
func (s *Store) SetOverride(id string, ov LocationOverride) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prevOverrides := cloneOverridesMap(s.overrides)
	prevGroups := append([]string(nil), s.groups...)

	ov = normalizeOverride(ov)
	if ov.CustomName == "" && len(ov.Tags) == 0 && ov.Group == "" {
		delete(s.overrides, id)
	} else {
		s.overrides[id] = ov
		if ov.Group != "" && !slices.Contains(s.groups, ov.Group) {
			s.groups = append(s.groups, ov.Group)
		}
	}
	if err := s.saveOverridesLocked(); err != nil {
		s.overrides = prevOverrides
		s.groups = prevGroups
		return err
	}
	return nil
}

// ClearOverrides removes overrides for multiple profile IDs in a single atomic disk write.
func (s *Store) ClearOverrides(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prevOverrides := cloneOverridesMap(s.overrides)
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
	if err := s.saveOverridesLocked(); err != nil {
		s.overrides = prevOverrides
		return err
	}
	return nil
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
	prevGroups := append([]string(nil), s.groups...)
	if !slices.Contains(s.groups, n) {
		s.groups = append(s.groups, n)
	}
	if err := s.saveOverridesLocked(); err != nil {
		s.groups = prevGroups
		return err
	}
	return nil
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
	prevOrder := append([]string(nil), s.order...)
	s.order = append([]string(nil), ids...)
	if err := s.saveOrderLocked(); err != nil {
		s.order = prevOrder
		return err
	}
	return nil
}

// ArchiveDeleted records removed locations into deleted_cache.json for 7 days (Invariant #17).
func (s *Store) ArchiveDeleted(items []DeletedLocation) error {
	if len(items) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deletedReadOnly {
		return fmt.Errorf("custom: deleted_cache.json is read-only after decryption error (refusing to overwrite)")
	}
	prevDeleted := cloneDeletedMap(s.deleted)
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
	s.capDeletedArchiveLocked()
	if err := s.saveDeletedLocked(); err != nil {
		s.deleted = prevDeleted
		return err
	}
	return nil
}

// capDeletedArchiveLocked bounds deleted_cache.json to the most recent MaxDeletedArchiveItems entries
// so repeated subscription refreshes never bloat disk/IPC payloads into megabytes.
func (s *Store) capDeletedArchiveLocked() bool {
	if len(s.deleted) <= MaxDeletedArchiveItems {
		return false
	}
	list := make([]DeletedLocation, 0, len(s.deleted))
	for _, d := range s.deleted {
		list = append(list, d)
	}
	slices.SortFunc(list, func(a, b DeletedLocation) int {
		if a.DeletedAt.After(b.DeletedAt) {
			return -1
		}
		if a.DeletedAt.Before(b.DeletedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	kept := make(map[string]DeletedLocation, MaxDeletedArchiveItems)
	for _, d := range list[:MaxDeletedArchiveItems] {
		kept[d.ID] = d
	}
	s.deleted = kept
	return true
}

// ListDeleted returns all restorable locations deleted within the past 7 days and purges expired entries from disk.
func (s *Store) ListDeleted() []DeletedLocation {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pruneExpiredDeletedLocked(s.nowFn()) && !s.deletedReadOnly {
		_ = s.saveDeletedLocked()
	}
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

// ClearDeleted wipes archived deleted locations cleanly.
func (s *Store) ClearDeleted() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deletedReadOnly {
		return fmt.Errorf("custom: deleted_cache.json is read-only after decryption error")
	}
	prev := cloneDeletedMap(s.deleted)
	s.deleted = make(map[string]DeletedLocation)
	if err := s.saveDeletedLocked(); err != nil {
		s.deleted = prev
		return err
	}
	return nil
}

// Restore pops the requested IDs from deleted_cache.json and returns them for re-insertion.
// Rolls back in-memory removal if disk persistence fails.
func (s *Store) Restore(ids []string) ([]DeletedLocation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deletedReadOnly {
		return nil, fmt.Errorf("custom: deleted_cache.json is read-only after decryption error")
	}
	prevDeleted := cloneDeletedMap(s.deleted)
	s.pruneExpiredDeletedLocked(s.nowFn())
	restored := make([]DeletedLocation, 0, len(ids))
	for _, id := range ids {
		if item, ok := s.deleted[id]; ok {
			restored = append(restored, item)
			delete(s.deleted, id)
		}
	}
	if err := s.saveDeletedLocked(); err != nil {
		s.deleted = prevDeleted
		return nil, err
	}
	return restored, nil
}

// ExportJSON serializes renames, tags, groups, and custom order into a portable JSON string safely under lock.
func (s *Store) ExportJSON() (string, error) {
	s.mu.RLock()
	bundle := OverridesBundle{
		Overrides: cloneOverridesMap(s.overrides),
		Groups:    append([]string(nil), s.groups...),
		Order:     append([]string(nil), s.order...),
	}
	s.mu.RUnlock()
	b, err := json.MarshalIndent(bundle, "", "  ")
	return string(b), err
}

// ImportJSON restores renames, tags, groups, and custom order from an exported JSON string with normalization & rollback.
func (s *Store) ImportJSON(raw string) error {
	var bundle OverridesBundle
	if err := json.Unmarshal([]byte(raw), &bundle); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prevOverrides := cloneOverridesMap(s.overrides)
	prevGroups := append([]string(nil), s.groups...)
	prevOrder := append([]string(nil), s.order...)

	nextGroups := []string{}
	seenGroup := map[string]bool{}
	addGroup := func(g string) {
		g = strings.TrimSpace(g)
		if g == "" || seenGroup[g] {
			return
		}
		seenGroup[g] = true
		nextGroups = append(nextGroups, g)
	}
	for _, g := range bundle.Groups {
		addGroup(g)
	}
	nextOverrides := make(map[string]LocationOverride, len(bundle.Overrides))
	for rawID, ov := range bundle.Overrides {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		clean := normalizeOverride(ov)
		if clean.CustomName == "" && len(clean.Tags) == 0 && clean.Group == "" {
			continue
		}
		if clean.Group != "" {
			addGroup(clean.Group)
		}
		nextOverrides[id] = clean
	}
	nextOrder := make([]string, 0, len(bundle.Order))
	seenOrd := map[string]bool{}
	for _, rawID := range bundle.Order {
		id := strings.TrimSpace(rawID)
		if id == "" || seenOrd[id] {
			continue
		}
		seenOrd[id] = true
		nextOrder = append(nextOrder, id)
	}

	if bundle.Overrides != nil {
		s.overrides = nextOverrides
	}
	if bundle.Groups != nil || bundle.Overrides != nil {
		s.groups = nextGroups
	}
	if bundle.Order != nil {
		s.order = nextOrder
	}

	if err := s.saveOverridesLocked(); err != nil {
		s.overrides = prevOverrides
		s.groups = prevGroups
		s.order = prevOrder
		return err
	}
	if err := s.saveOrderLocked(); err != nil {
		s.overrides = prevOverrides
		s.groups = prevGroups
		s.order = prevOrder
		_ = s.saveOverridesLocked()
		return err
	}
	return nil
}

func (s *Store) pruneExpiredDeletedLocked(now time.Time) bool {
	cutoff := now.Add(-DeletedRetention)
	pruned := false
	for id, item := range s.deleted {
		if item.DeletedAt.Before(cutoff) {
			delete(s.deleted, id)
			pruned = true
		}
	}
	return pruned
}

func (s *Store) backupUnreadableDeletedLocked(raw []byte) {
	s.deletedReadOnly = true
	if s.dir == "" || len(raw) == 0 {
		return
	}
	bakPath := fmt.Sprintf("%s.unreadable-%d.bak", s.deletedPath(), s.nowFn().UTC().Unix())
	_ = writeAtomicCustom(bakPath, raw)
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
	if raw, err := os.ReadFile(s.deletedPath()); err == nil && len(raw) > 0 {
		plain, derr := secretstore.Unprotect(raw)
		if derr != nil {
			s.backupUnreadableDeletedLocked(raw)
			return
		}
		var del map[string]DeletedLocation
		if jerr := json.Unmarshal(plain, &del); jerr != nil {
			s.backupUnreadableDeletedLocked(raw)
			return
		}
		if del == nil {
			del = make(map[string]DeletedLocation)
		}
		s.deleted = del
		pruned := s.pruneExpiredDeletedLocked(s.nowFn())
		capped := s.capDeletedArchiveLocked()
		// Immediately migrate legacy plaintext deleted_cache.json to encrypted DPAPI/AES-GCM on startup,
		// and persist expired/oversized pruning immediately so old secrets never linger on disk.
		if !secretstore.IsProtected(raw) || pruned || capped {
			_ = s.saveDeletedLocked()
		}
	} else if err != nil && !os.IsNotExist(err) {
		s.deletedReadOnly = true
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
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		if renameErr = os.Rename(tmp, path); renameErr == nil {
			return nil
		}
		time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
	}
	for attempt := 0; attempt < 3; attempt++ {
		if err := os.Remove(tmp); err == nil || os.IsNotExist(err) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return renameErr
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
	// Compact JSON cuts archive encryption and disk write overhead significantly.
	b, err := json.Marshal(s.deleted)
	if err != nil {
		return err
	}
	enc, err := secretstore.Protect(b)
	if err != nil {
		return err
	}
	return writeAtomicCustom(s.deletedPath(), enc)
}
