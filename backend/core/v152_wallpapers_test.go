package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"valtis-next/backend/state"
)

func makeValidTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 16, G: 64, B: 96, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestV152_WallpaperDefaultsNormalizationAndZeroBlurRoundTrip(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	storePath := filepath.Join(t.TempDir(), "valtis_wp.dat")
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}

	def := svc.GetAppearanceSettings()
	if def.WallpaperEnabled {
		t.Fatalf("expected WallpaperEnabled default false (off by default)")
	}
	if def.WallpaperID != "valtis-obsidian-peaks" {
		t.Fatalf("expected default wallpaper valtis-obsidian-peaks, got %q", def.WallpaperID)
	}
	if def.WallpaperGlassEnabled == nil || !*def.WallpaperGlassEnabled {
		t.Fatalf("expected WallpaperGlassEnabled default true")
	}
	if def.WallpaperDimming != 56 || def.WallpaperBlur != 2 || def.WallpaperGlassOpacity != 68 {
		t.Fatalf("unexpected default wallpaper optics: dimming=%d blur=%d glass=%d", def.WallpaperDimming, def.WallpaperBlur, def.WallpaperGlassOpacity)
	}
	if def.WallpaperSyncTheme == nil || !*def.WallpaperSyncTheme {
		t.Fatalf("expected WallpaperSyncTheme default true")
	}

	// Codex #17 + wallpaperEnabled=false MUST serialize explicitly in JSON (never omitted!)
	zeroBlur := def
	zeroBlur.WallpaperBlur = 0
	rawJSON, err := json.Marshal(zeroBlur)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if !strings.Contains(string(rawJSON), `"wallpaperBlur":0`) || !strings.Contains(string(rawJSON), `"wallpaperEnabled":false`) {
		t.Fatalf("expected explicit wallpaperBlur:0 and wallpaperEnabled:false in JSON, got %s", string(rawJSON))
	}

	// Out-of-bounds values must clamp safely and invalid wallpaper IDs must normalize back to default
	falseVal := false
	saved := svc.UpdateAppearanceSettings(AppearanceSettings{
		WallpaperID:              "../../../etc/passwd",
		WallpaperDimming:         999,
		WallpaperBlur:            55,
		WallpaperGlassOpacity:    5,
		WallpaperGlassEnabled:    &falseVal,
		WallpaperSyncTheme:       &falseVal,
		WallpaperPerformanceMode: true,
	})
	if saved.WallpaperID != "valtis-obsidian-peaks" {
		t.Fatalf("invalid wallpaperId should normalize to default, got %q", saved.WallpaperID)
	}
	if saved.WallpaperDimming != 90 || saved.WallpaperBlur != 20 || saved.WallpaperGlassOpacity != 25 {
		t.Fatalf("expected clamped optics (90,20,25), got (%d,%d,%d)", saved.WallpaperDimming, saved.WallpaperBlur, saved.WallpaperGlassOpacity)
	}
	if saved.WallpaperGlassEnabled == nil || *saved.WallpaperGlassEnabled {
		t.Fatalf("expected WallpaperGlassEnabled false to be preserved")
	}

	// Verify representative IDs across 3D (43) + 2D (15) + none + custom + strict hex custom:<hex>
	validIDs := []string{
		"none",
		"custom",
		"custom:a1b2c3d4e5f6",
		"valtis-obsidian-peaks",
		"seoul-dusk",
		"orbital-sunrise",
		"patagonia-glacier-fjord",
		"europe-night-orbit",
		"andromeda-starfield",
		"whirlpool-galaxy",
		"jwst-carina-cliffs",
		"surreal-event-horizon",
		"surreal-aether-monolith",
		"surreal-solar-eclipse",
		"surreal-bioluminescent-abyss",
		"surreal-astral-portal",
		"surreal-quantum-silk",
		"surreal-shattered-moon",
		"surreal-liquid-mercury-dunes",
		"surreal-obsidian-geode",
		"surreal-sky-islands",
		"surreal-astral-cathedral",
		"surreal-nebula-rift",
		"proc-obsidian-topo",
		"proc-velvet-monochrome",
	}
	for _, id := range validIDs {
		if got := normalizeWallpaperID(id); got != id {
			t.Fatalf("normalizeWallpaperID(%q) = %q, want %q", id, got, id)
		}
	}

	// Codex #21: non-hex & path-traversal custom IDs must be rejected
	for _, bad := range []string{"custom:../../evil", "custom:not_hex_val", "custom:1234", "custom:zzzzzzzzzzzz"} {
		if got := normalizeWallpaperID(bad); got != "valtis-obsidian-peaks" {
			t.Fatalf("malicious/non-hex custom id %q should normalize to default, got %q", bad, got)
		}
	}

	// Enabling wallpaper + surreal 3D preset + blur=0 must persist across restart
	saved.WallpaperEnabled = true
	saved.WallpaperID = "surreal-event-horizon"
	saved.WallpaperBlur = 0
	svc.UpdateAppearanceSettings(saved)

	reloaded := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := reloaded.AttachStorage(storePath); err != nil {
		t.Fatalf("reload AttachStorage: %v", err)
	}
	got := reloaded.GetAppearanceSettings()
	if !got.WallpaperEnabled || got.WallpaperID != "surreal-event-horizon" || got.WallpaperBlur != 0 || *got.WallpaperSyncTheme || !got.WallpaperPerformanceMode || *got.WallpaperGlassEnabled {
		t.Fatalf("reloaded wallpaper settings mismatch: %+v", got)
	}

	// Verify parseSubUserInfo handles float, scientific notation, and used= fallback cleanly
	sub := &Subscription{}
	parseSubUserInfo("upload=1.5e+06; download=2500000.0; total=161061273600; expire=1900000000", sub)
	if sub.Upload != 1500000 || sub.Download != 2500000 || sub.Total != 161061273600 {
		t.Fatalf("unexpected float/sci parseSubUserInfo: %+v", sub)
	}
	subUsed := &Subscription{}
	parseSubUserInfo("used=5368709120; total=161061273600", subUsed)
	if subUsed.Download != 5368709120 || subUsed.Total != 161061273600 {
		t.Fatalf("unexpected used= parseSubUserInfo: %+v", subUsed)
	}
}

func TestV152_CustomWallpaperHardeningAndThumbnails(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "valtis_wp_custom.dat")
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}

	// Forged HTML disguised as PNG MUST be rejected
	fakeB64 := base64.StdEncoding.EncodeToString([]byte("<html><script>alert(1)</script></html>"))
	if _, err := svc.UploadCustomWallpaper("evil.png", "data:image/png;base64,"+fakeB64); err == nil {
		t.Fatalf("expected forged PNG payload to be rejected")
	}

	// Codex #23: truncated header-only PNG MUST be rejected
	truncatedPNG := []byte{
		0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
		0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde,
	}
	if _, err := svc.UploadCustomWallpaper("truncated.png", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(truncatedPNG)); err == nil {
		t.Fatalf("expected truncated header-only PNG to be rejected")
	}

	validPNG := makeValidTestPNG(t, 16, 9)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(validPNG)

	// Codex #23: mismatched extension (.jpg for PNG payload) MUST be rejected
	if _, err := svc.UploadCustomWallpaper("mismatch.jpg", dataURL); err == nil {
		t.Fatalf("expected mismatched file extension to be rejected")
	}

	// Place a legacy single-slot wallpaper to verify Codex #1, #22, #25
	legacyPath := filepath.Join(tmpDir, "valtis_custom_wallpaper.png")
	if err := os.WriteFile(legacyPath, validPNG, 0o600); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}

	// Codex #1: invalid/empty delete ID MUST fail and NEVER delete legacy wallpaper!
	for _, badID := range []string{"", "not-custom", "custom:bad", "custom:../x"} {
		if _, err := svc.DeleteCustomWallpaperByID(badID); err == nil {
			t.Fatalf("expected error deleting invalid id %q", badID)
		}
	}
	if _, err := os.Stat(legacyPath); err != nil {
		t.Fatalf("legacy wallpaper was unexpectedly deleted by invalid id: %v", err)
	}

	// Codex #25: missing numbered custom ID MUST return error, never silently fall back to legacy!
	if url, err := svc.GetCustomWallpaperDataURLByID("custom:deadbeefcafe"); err == nil || url != "" {
		t.Fatalf("missing numbered ID should fail instead of falling back to legacy: url=%q err=%v", url, err)
	}

	// Upload valid PNG #1 -> succeeds, creates strict 12-hex ID + lightweight JPEG thumbnail (#12)
	app1, err := svc.UploadCustomWallpaper("my_mountains.png", dataURL)
	if err != nil {
		t.Fatalf("UploadCustomWallpaper #1 failed: %v", err)
	}
	id1 := app1.WallpaperID
	if sanitizeCustomWallpaperID(id1) != id1 || len(strings.TrimPrefix(id1, "custom:")) != 12 {
		t.Fatalf("expected strict 12-hex custom id, got %q", id1)
	}
	thumbURL, err := svc.GetCustomWallpaperThumbDataURLByID(id1)
	if err != nil || !strings.HasPrefix(thumbURL, "data:image/jpeg;base64,") {
		t.Fatalf("expected lightweight JPEG thumbnail data URL, got err=%v prefix=%q", err, thumbURL[:min(32, len(thumbURL))])
	}

	// Codex #22: legacy (1) + indexed (1..9) = 10 slots -> next upload must be rejected by cap!
	for i := 1; i < maxCustomWallpapers-1; i++ {
		if _, err := svc.UploadCustomWallpaper(fmt.Sprintf("slot_%d.png", i), dataURL); err != nil {
			t.Fatalf("upload slot %d failed: %v", i, err)
		}
	}
	if gotLen := len(svc.ListCustomWallpapers()); gotLen != maxCustomWallpapers {
		t.Fatalf("expected total %d wallpapers (1 legacy + 9 indexed), got %d", maxCustomWallpapers, gotLen)
	}
	if _, err := svc.UploadCustomWallpaper("overflow.png", dataURL); err == nil {
		t.Fatalf("expected upload beyond 10 slots (counting legacy) to fail")
	}

	// Codex #2: malformed index.json MUST abort upload/delete instead of overwriting catalog
	idxPath := filepath.Join(customWallpapersFolder(tmpDir), "index.json")
	origIdx, _ := os.ReadFile(idxPath)
	if err := os.WriteFile(idxPath, []byte("{corrupt_json"), 0o600); err != nil {
		t.Fatalf("corrupt index: %v", err)
	}
	if _, err := svc.DeleteCustomWallpaperByID(id1); err == nil {
		t.Fatalf("expected DeleteCustomWallpaperByID to abort on malformed index.json")
	}
	if err := os.WriteFile(idxPath, origIdx, 0o600); err != nil {
		t.Fatalf("restore index: %v", err)
	}

	// Deleting explicit "custom" removes legacy cleanly
	if _, err := svc.DeleteCustomWallpaperByID("custom"); err != nil {
		t.Fatalf("DeleteCustomWallpaperByID(custom) failed: %v", err)
	}
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("expected legacy file to be removed after explicit custom delete")
	}
}

func TestV152_UIModeDefaultsUpgradeMigrationAndProPrefsPreservation(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "valtis_uimode.dat")
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}

	// 1. Fresh install defaults to minimal while keeping all Pro panels pre-configured true.
	def := svc.GetAppearanceSettings()
	if def.UIMode != "minimal" {
		t.Fatalf("expected default UIMode=minimal, got %q", def.UIMode)
	}
	if !def.ShowRouteMap || !def.ShowTrafficBar || !def.ShowStatusBar || def.ShowProtocolColumn == nil || !*def.ShowProtocolColumn {
		t.Fatalf("expected Pro panels true by default in AppearanceSettings: %+v", def)
	}

	// 2. Simulate legacy storage from <=1.5.0.51 where uiMode field did not exist and user hid route map.
	legacy := persistedData{
		Settings: ClientSettings{
			Appearance: &AppearanceSettings{
				AccentColor:    "#00FFFF",
				ShowRouteMap:   false,
				ShowTrafficBar: true,
				ShowStatusBar:  true,
			},
		},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy: %v", err)
	}
	legacyPath := filepath.Join(t.TempDir(), "legacy_no_uimode.dat")
	if err := os.WriteFile(legacyPath, raw, 0o600); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	svcLegacy := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svcLegacy.AttachStorage(legacyPath); err != nil {
		t.Fatalf("AttachStorage legacy: %v", err)
	}
	gotLegacy := svcLegacy.GetAppearanceSettings()
	if gotLegacy.UIMode != "minimal" {
		t.Fatalf("expected legacy storage without uiMode to default to minimal, got %q", gotLegacy.UIMode)
	}
	if gotLegacy.ShowRouteMap || !gotLegacy.ShowTrafficBar {
		t.Fatalf("expected legacy Pro widget preferences preserved, got %+v", gotLegacy)
	}

	// 3. Explicit switch to expanded persists across restart and preserves Pro preferences.
	gotLegacy.UIMode = "expanded"
	svcLegacy.UpdateAppearanceSettings(gotLegacy)
	svcReload := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svcReload.AttachStorage(legacyPath); err != nil {
		t.Fatalf("reload: %v", err)
	}
	reloaded := svcReload.GetAppearanceSettings()
	if reloaded.UIMode != "expanded" || reloaded.ShowRouteMap || !reloaded.ShowTrafficBar {
		t.Fatalf("reloaded expanded mode mismatch: %+v", reloaded)
	}

	// 4. Invalid values normalize safely back to minimal; Reset restores minimal + all Pro panels true.
	reloaded.UIMode = "bogus_mode"
	if norm := svcReload.UpdateAppearanceSettings(reloaded); norm.UIMode != "minimal" {
		t.Fatalf("invalid uiMode should normalize to minimal, got %q", norm.UIMode)
	}
	reset := svcReload.ResetAppearanceSettings()
	if reset.UIMode != "minimal" || !reset.ShowRouteMap || !reset.ShowTrafficBar || !reset.ShowStatusBar {
		t.Fatalf("ResetAppearanceSettings mismatch: %+v", reset)
	}
}
