package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"valtis-next/backend/routing"
)

func TestMemoryOnlySingBoxInstanceStartsWithoutCacheFile(t *testing.T) {
	isolated := t.TempDir()
	t.Setenv("LOCALAPPDATA", isolated)
	t.Setenv("TEMP", isolated)
	t.Setenv("TMP", isolated)

	cfg := RuntimeConfig{
		Profile: Profile{
			ID:       "mem-test-1",
			Name:     "Memory Fallback Test",
			Protocol: "vless",
			Address:  "127.0.0.1",
			Port:     1443,
			Outbound: map[string]any{
				"type":        "vless",
				"tag":         "proxy",
				"server":      "127.0.0.1",
				"server_port": 1443,
				"uuid":        "11111111-1111-1111-1111-111111111111",
			},
		},
		Mode:      "mixed",
		MixedPort: 29410,
		RuleSet:   routing.DefaultRuleSet(),
	}

	inst, cancel, err := NewSingBoxInstanceWithLogger(context.Background(), cfg, nil)
	if err != nil {
		t.Fatalf("NewSingBoxInstanceWithLogger(nil) failed: %v", err)
	}
	defer func() {
		_ = inst.Close()
		cancel()
	}()
	if err := inst.Start(); err != nil {
		t.Fatalf("in-memory sing-box Start failed: %v", err)
	}

	var dbFiles []string
	_ = filepath.Walk(isolated, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr == nil && !info.IsDir() && filepath.Ext(path) == ".db" {
			dbFiles = append(dbFiles, path)
		}
		return nil
	})
	if len(dbFiles) != 0 {
		t.Fatalf("memory-only mode must not create any .db files, found: %v", dbFiles)
	}
}
