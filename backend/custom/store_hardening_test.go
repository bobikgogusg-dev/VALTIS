package custom

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestCustomStoreExportRaceAndDPAPIMigration(t *testing.T) {
	dir := t.TempDir()

	// 1. Seed a legacy plaintext deleted_cache.json and verify immediate DPAPI migration on NewStore()
	plainDeleted := `{"del-1":{"id":"del-1","name":"Node1","protocol":"vless","address":"1.2.3.4","port":443,"rawUri":"vless://u@1.2.3.4:443#N","deletedAt":"2026-12-27T10:00:00Z"}}`
	delPath := filepath.Join(dir, "deleted_cache.json")
	if err := os.WriteFile(delPath, []byte(plainDeleted), 0o600); err != nil {
		t.Fatal(err)
	}
	st := NewStore(dir)
	st.nowFn = func() time.Time { return time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) }

	afterBytes, err := os.ReadFile(delPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && !bytes.HasPrefix(afterBytes, []byte("VALTIS_DPAPI_V1:")) {
		t.Fatalf("expected deleted_cache.json to migrate immediately to DPAPI on load, got prefix %q", string(afterBytes[:min(24, len(afterBytes))]))
	}
	if bytes.Contains(afterBytes, []byte("vless://u@1.2.3.4")) {
		t.Fatalf("plaintext secret still present in deleted_cache.json after load")
	}

	// 2. Concurrent ExportJSON + SetOverride / AddGroup / SetOrder MUST NOT race or panic
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 25; i++ {
			_ = st.SetOverride("loc-race", LocationOverride{CustomName: "Name", Tags: []string{"t1"}, Group: "G1"})
			_ = st.SetOrder([]string{"loc-race"})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 25; i++ {
			if _, err := st.ExportJSON(); err != nil {
				t.Errorf("ExportJSON error: %v", err)
			}
		}
	}()
	wg.Wait()

	// 3. Corrupted DPAPI deleted_cache.json must be backed up instead of silently wiped on next ArchiveDeleted
	dir2 := t.TempDir()
	badDelPath := filepath.Join(dir2, "deleted_cache.json")
	if err := os.WriteFile(badDelPath, []byte("VALTIS_DPAPI_V1:corrupted-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = NewStore(dir2)
	matches, _ := filepath.Glob(filepath.Join(dir2, "deleted_cache.json.unreadable-*.bak"))
	if len(matches) == 0 {
		t.Fatalf("expected backup file for unreadable deleted_cache.json, found none")
	}
}
