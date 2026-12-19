package routing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSyncRuleSetsAndBuildSingBoxSRSSection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			_, _ = w.Write([]byte("<html>captive portal</html>"))
			return
		}
		_, _ = w.Write([]byte{'S', 'R', 'S', 0x01, 0x00, 0x00, 0x00, 0x00})
	}))
	defer srv.Close()

	dir := t.TempDir()
	overrides := make(map[string]string)
	for _, item := range SRSCatalog() {
		overrides[item.Tag] = srv.URL + "/" + item.Tag
	}
	// Verify captive portal HTML is rejected for one tag while valid SRS succeed
	overrides["geosite-category-ads-all"] = srv.URL + "/bad"

	entries, err := SyncRuleSets(context.Background(), dir, overrides)
	if err == nil {
		t.Fatalf("expected partial error when one .srs returns HTML instead of SRS magic")
	}
	dlCount := 0
	for _, e := range entries {
		if e.Tag == "geosite-category-ads-all" && e.Downloaded {
			t.Fatalf("HTML response must never be accepted as valid .srs")
		}
		if e.Downloaded {
			dlCount++
		}
	}
	if dlCount != len(SRSCatalog())-1 {
		t.Fatalf("expected %d downloaded .srs files, got %d", len(SRSCatalog())-1, dlCount)
	}

	// Now write valid SRS for ads too and test BuildSingBoxSRSSection
	_ = os.WriteFile(filepath.Join(dir, "geosite-category-ads-all.srs"), []byte{'S', 'R', 'S', 0x01}, 0o600)
	toggles := DefaultServiceRoutingToggles()
	ruleSets, rules := BuildSingBoxSRSSection(dir, toggles, ProfileSmart)
	if len(ruleSets) != 7 {
		t.Fatalf("expected 7 local binary rule_set definitions, got %d", len(ruleSets))
	}
	if len(rules) < 6 {
		t.Fatalf("expected >= 6 SRS routing rules, got %d", len(rules))
	}

	// Empty cacheDir must gracefully fall back to domain_suffix rules without emitting broken rule_set paths
	fbSets, fbRules := BuildSingBoxSRSSection(t.TempDir(), toggles, ProfileSmart)
	if len(fbSets) != 0 {
		t.Fatalf("expected 0 rule_sets when cache empty, got %d", len(fbSets))
	}
	if len(fbRules) < 4 {
		t.Fatalf("expected curated fallback rules for YouTube/Discord/AI/Telegram, got %d", len(fbRules))
	}

	// ProfileDirect disables service proxy overrides
	dSets, dRules := BuildSingBoxSRSSection(dir, toggles, ProfileDirect)
	if len(dSets) != 0 || len(dRules) != 0 {
		t.Fatalf("expected empty SRS section in Direct profile")
	}
}
