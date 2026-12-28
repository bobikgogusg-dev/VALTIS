package core

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	maxCustomWallpaperBytes  = 12 * 1024 * 1024 // 12 MB cap (supports user 4K/8K WebP/JPG/PNG)
	maxCustomWallpaperPixels = 100_000_000      // 100 MP ceiling (allows 8K=33 MP, blocks decompression bombs)
	maxCustomWallpapers      = 10
	customThumbWidth         = 320
	customThumbHeight        = 180
)

// CustomWallpaperMeta describes one user-uploaded custom wallpaper stored locally outside DPAPI.
type CustomWallpaperMeta struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Ext       string `json:"ext"`
	SizeBytes int64  `json:"sizeBytes"`
	AddedAt   int64  `json:"addedAt"`
}

func (s *CoreService) customWallpaperDirLocked() string {
	if s.storagePath != "" {
		return filepath.Dir(s.storagePath)
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "VALTIS_NEXT")
	}
	return os.TempDir()
}

func customWallpapersFolder(baseDir string) string {
	return filepath.Join(baseDir, "custom_wallpapers")
}

func detectImageMimeAndExt(raw []byte) (string, string, bool) {
	if len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png", ".png", true
	}
	if len(raw) >= 3 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF {
		return "image/jpeg", ".jpg", true
	}
	if len(raw) >= 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP" {
		return "image/webp", ".webp", true
	}
	return "", "", false
}

// parseWebPDimensions validates basic RIFF/WEBP container integrity and extracts image dimensions.
func parseWebPDimensions(raw []byte) (int, int, error) {
	if len(raw) < 30 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WEBP" {
		return 0, 0, errors.New("поврежденный заголовок WebP")
	}
	riffSize := int(binary.LittleEndian.Uint32(raw[4:8])) + 8
	if riffSize > len(raw)+1 || riffSize < 20 {
		return 0, 0, errors.New("неполный контейнер WebP")
	}
	chunk := string(raw[12:16])
	switch chunk {
	case "VP8 ":
		// Lossy VP8 bitstream: frame tag (3) + start code 0x9d 0x01 0x2a at offset 23..25
		if len(raw) < 30 || raw[23] != 0x9d || raw[24] != 0x01 || raw[25] != 0x2a {
			return 0, 0, errors.New("некорректный поток VP8 в WebP")
		}
		w := int(binary.LittleEndian.Uint16(raw[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(raw[28:30]) & 0x3fff)
		return w, h, nil
	case "VP8L":
		if len(raw) < 25 || raw[20] != 0x2f {
			return 0, 0, errors.New("некорректный поток VP8L в WebP")
		}
		bits := binary.LittleEndian.Uint32(raw[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h, nil
	case "VP8X":
		if len(raw) < 30 {
			return 0, 0, errors.New("некорректный заголовок VP8X в WebP")
		}
		w := int(raw[24]) | int(raw[25])<<8 | int(raw[26])<<16 + 1
		h := int(raw[27]) | int(raw[28])<<8 | int(raw[29])<<16 + 1
		return w, h, nil
	default:
		return 0, 0, errors.New("неподдерживаемый формат WebP")
	}
}

// validateAndDecodeCustomImage verifies file extension compatibility, pixel ceiling, and complete decodability.
// Returns a decoded Go image for PNG/JPEG (used to generate lightweight gallery thumbnails) or nil for WebP.
func validateAndDecodeCustomImage(filename string, raw []byte, detectedExt string) (image.Image, error) {
	if rawExt := strings.ToLower(filepath.Ext(strings.TrimSpace(filename))); rawExt != "" {
		normExt := rawExt
		if normExt == ".jpeg" {
			normExt = ".jpg"
		}
		if normExt != detectedExt {
			return nil, fmt.Errorf("расширение файла (%s) не совпадает с реальным форматом изображения (%s)", rawExt, detectedExt)
		}
	}

	if detectedExt == ".webp" {
		w, h, err := parseWebPDimensions(raw)
		if err != nil {
			return nil, err
		}
		if w <= 0 || h <= 0 || int64(w)*int64(h) > maxCustomWallpaperPixels {
			return nil, errors.New("некорректное разрешение WebP изображения")
		}
		return nil, nil
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("поврежденное или неполное изображение: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxCustomWallpaperPixels {
		return nil, errors.New("разрешение изображения превышает безопасный лимит (100 МП)")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("не удалось декодировать изображение целиком: %w", err)
	}
	return img, nil
}

// buildCoverThumbnailJPEG generates a crisp ~6-12 KB 320x180 JPEG gallery preview using pure-Go bilinear sampling.
func buildCoverThumbnailJPEG(src image.Image) ([]byte, error) {
	if src == nil {
		return nil, nil
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, nil
	}

	// Cover-crop source rectangle to match 16:9 thumbnail aspect cleanly
	targetRatio := float64(customThumbWidth) / float64(customThumbHeight)
	srcRatio := float64(sw) / float64(sh)
	cropX, cropY, cropW, cropH := float64(sb.Min.X), float64(sb.Min.Y), float64(sw), float64(sh)
	if srcRatio > targetRatio {
		cropW = float64(sh) * targetRatio
		cropX = float64(sb.Min.X) + (float64(sw)-cropW)*0.5
	} else {
		cropH = float64(sw) / targetRatio
		cropY = float64(sb.Min.Y) + (float64(sh)-cropH)*0.5
	}

	dst := image.NewRGBA(image.Rect(0, 0, customThumbWidth, customThumbHeight))
	for y := 0; y < customThumbHeight; y++ {
		sy := cropY + (float64(y)+0.5)*cropH/float64(customThumbHeight) - 0.5
		y0 := int(sy)
		if y0 < sb.Min.Y {
			y0 = sb.Min.Y
		}
		if y0 >= sb.Max.Y-1 {
			y0 = sb.Max.Y - 1
		}
		y1 := y0 + 1
		if y1 >= sb.Max.Y {
			y1 = sb.Max.Y - 1
		}
		wy := sy - float64(y0)
		if wy < 0 {
			wy = 0
		} else if wy > 1 {
			wy = 1
		}

		for x := 0; x < customThumbWidth; x++ {
			sx := cropX + (float64(x)+0.5)*cropW/float64(customThumbWidth) - 0.5
			x0 := int(sx)
			if x0 < sb.Min.X {
				x0 = sb.Min.X
			}
			if x0 >= sb.Max.X-1 {
				x0 = sb.Max.X - 1
			}
			x1 := x0 + 1
			if x1 >= sb.Max.X {
				x1 = sb.Max.X - 1
			}
			wx := sx - float64(x0)
			if wx < 0 {
				wx = 0
			} else if wx > 1 {
				wx = 1
			}

			r00, g00, b00, _ := src.At(x0, y0).RGBA()
			r10, g10, b10, _ := src.At(x1, y0).RGBA()
			r01, g01, b01, _ := src.At(x0, y1).RGBA()
			r11, g11, b11, _ := src.At(x1, y1).RGBA()

			w00 := (1 - wx) * (1 - wy)
			w10 := wx * (1 - wy)
			w01 := (1 - wx) * wy
			w11 := wx * wy

			rr := uint8((float64(r00)*w00 + float64(r10)*w10 + float64(r01)*w01 + float64(r11)*w11) / 257.0)
			gg := uint8((float64(g00)*w00 + float64(g10)*w10 + float64(g01)*w01 + float64(g11)*w11) / 257.0)
			bb := uint8((float64(b00)*w00 + float64(b10)*w10 + float64(b01)*w01 + float64(b11)*w11) / 257.0)
			dst.SetRGBA(x, y, color.RGBA{R: rr, G: gg, B: bb, A: 255})
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sanitizeCustomWallpaperID validates the strict hexadecimal contract: "custom:<8..32 lowercase hex chars>".
func sanitizeCustomWallpaperID(id string) string {
	clean := strings.ToLower(strings.TrimSpace(id))
	if !strings.HasPrefix(clean, "custom:") {
		return ""
	}
	suffix := strings.TrimPrefix(clean, "custom:")
	if len(suffix) < 8 || len(suffix) > 32 {
		return ""
	}
	for _, r := range suffix {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return ""
		}
	}
	return "custom:" + suffix
}

func writeFileAtomic(target string, data []byte) error {
	return WriteFileAtomic(target, data, 0o600)
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("файл превышает лимит %d байт", limit)
	}
	return raw, nil
}

func findLegacyCustomWallpaper(baseDir string) (string, string, os.FileInfo, bool) {
	for _, ext := range []string{".webp", ".jpg", ".png"} {
		p := filepath.Join(baseDir, "valtis_custom_wallpaper"+ext)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return p, ext, st, true
		}
	}
	return "", "", nil, false
}

// loadCustomWallpaperIndex reads index.json strictly: returns (nil, nil) ONLY when the index file does not exist.
// Read or JSON parse failures propagate as errors so callers never overwrite an existing catalog.
func loadCustomWallpaperIndex(baseDir string) ([]CustomWallpaperMeta, error) {
	idxPath := filepath.Join(customWallpapersFolder(baseDir), "index.json")
	raw, err := readBoundedFile(idxPath, 512*1024)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("не удалось прочитать индекс кастомных фонов: %w", err)
	}
	var list []CustomWallpaperMeta
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("поврежден индекс кастомных фонов: %w", err)
	}
	out := make([]CustomWallpaperMeta, 0, len(list))
	for _, it := range list {
		id := sanitizeCustomWallpaperID(it.ID)
		if id == "" {
			continue
		}
		if it.Ext != ".png" && it.Ext != ".jpg" && it.Ext != ".webp" {
			continue
		}
		fp := filepath.Join(customWallpapersFolder(baseDir), strings.TrimPrefix(id, "custom:")+it.Ext)
		if st, err := os.Stat(fp); err == nil && !st.IsDir() && st.Size() > 0 {
			it.ID = id
			it.SizeBytes = st.Size()
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].AddedAt > out[j].AddedAt })
	return out, nil
}

func saveCustomWallpaperIndex(baseDir string, list []CustomWallpaperMeta) error {
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	idxPath := filepath.Join(customWallpapersFolder(baseDir), "index.json")
	return writeFileAtomic(idxPath, b)
}

func randomCustomID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "custom:" + hex.EncodeToString(b[:])
}

// ListCustomWallpapers returns all locally saved user custom wallpapers (including legacy single slot).
func (s *CoreService) ListCustomWallpapers() []CustomWallpaperMeta {
	s.mu.RLock()
	dir := s.customWallpaperDirLocked()
	legacyName := ""
	if s.settings.Appearance != nil {
		legacyName = s.settings.Appearance.CustomWallpaperName
	}
	s.mu.RUnlock()

	list, err := loadCustomWallpaperIndex(dir)
	if err != nil {
		list = nil
	}
	if _, ext, st, ok := findLegacyCustomWallpaper(dir); ok {
		name := legacyName
		if name == "" {
			name = "Свой фон" + ext
		}
		list = append(list, CustomWallpaperMeta{
			ID:        "custom",
			Name:      name,
			Ext:       ext,
			SizeBytes: st.Size(),
			AddedAt:   st.ModTime().Unix(),
		})
	}
	return list
}

// UploadCustomWallpaper validates, atomically stores a user wallpaper image (.png/.jpg/.webp, max 12 MB, up to 10 slots
// counting any legacy wallpaper) outside DPAPI, generates a lightweight thumbnail, and selects the uploaded wallpaper.
func (s *CoreService) UploadCustomWallpaper(filename, dataURL string) (AppearanceSettings, error) {
	trimmed := strings.TrimSpace(dataURL)
	if trimmed == "" {
		return s.GetAppearanceSettings(), errors.New("Пустой файл изображения")
	}
	comma := strings.Index(trimmed, ",")
	if comma <= 0 || !strings.HasPrefix(strings.ToLower(trimmed[:comma]), "data:image/") {
		return s.GetAppearanceSettings(), errors.New("Ожидается изображение формата PNG, JPG или WebP")
	}
	b64 := strings.TrimSpace(trimmed[comma+1:])
	if len(b64) > (maxCustomWallpaperBytes*4)/3+64 {
		return s.GetAppearanceSettings(), errors.New("Размер файла превышает лимит 12 МБ")
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return s.GetAppearanceSettings(), fmt.Errorf("не удалось декодировать изображение: %w", err)
	}
	if len(raw) == 0 || len(raw) > maxCustomWallpaperBytes {
		return s.GetAppearanceSettings(), errors.New("Размер файла превышает лимит 12 МБ")
	}
	_, ext, ok := detectImageMimeAndExt(raw)
	if !ok {
		return s.GetAppearanceSettings(), errors.New("Поддерживаются только PNG, JPG и WebP (подтверждается по заголовку файла)")
	}
	decodedImg, err := validateAndDecodeCustomImage(filename, raw, ext)
	if err != nil {
		return s.GetAppearanceSettings(), err
	}
	thumbBytes, _ := buildCoverThumbnailJPEG(decodedImg)

	cleanName := strings.TrimSpace(filepath.Base(filename))
	if cleanName == "" || cleanName == "." || cleanName == string(filepath.Separator) {
		cleanName = "wallpaper" + ext
	}
	cleanName = SanitizeExpiryLabel(cleanName)

	s.mu.Lock()
	baseDir := s.customWallpaperDirLocked()
	folder := customWallpapersFolder(baseDir)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		s.mu.Unlock()
		return s.GetAppearanceSettings(), err
	}
	list, err := loadCustomWallpaperIndex(baseDir)
	if err != nil {
		s.mu.Unlock()
		return s.GetAppearanceSettings(), err
	}
	legacyCount := 0
	if _, _, _, hasLegacy := findLegacyCustomWallpaper(baseDir); hasLegacy {
		legacyCount = 1
	}
	if len(list)+legacyCount >= maxCustomWallpapers {
		s.mu.Unlock()
		return s.GetAppearanceSettings(), fmt.Errorf("Достигнут лимит %d кастомных фонов: удалите один старый фон перед загрузкой нового", maxCustomWallpapers)
	}

	newID := randomCustomID()
	stem := strings.TrimPrefix(newID, "custom:")
	target := filepath.Join(folder, stem+ext)
	thumbTarget := filepath.Join(folder, stem+"_thumb.jpg")
	if err := writeFileAtomic(target, raw); err != nil {
		s.mu.Unlock()
		return s.GetAppearanceSettings(), err
	}
	if len(thumbBytes) > 0 {
		_ = writeFileAtomic(thumbTarget, thumbBytes)
	}

	meta := CustomWallpaperMeta{
		ID:        newID,
		Name:      cleanName,
		Ext:       ext,
		SizeBytes: int64(len(raw)),
		AddedAt:   time.Now().Unix(),
	}
	prevList := append([]CustomWallpaperMeta(nil), list...)
	nextList := append([]CustomWallpaperMeta{meta}, list...)
	if err := saveCustomWallpaperIndex(baseDir, nextList); err != nil {
		_ = os.Remove(target)
		_ = os.Remove(thumbTarget)
		s.mu.Unlock()
		return s.GetAppearanceSettings(), err
	}

	prevApp := s.settings.Appearance
	cur := DefaultAppearanceSettings()
	if prevApp != nil {
		cur = normalizeAppearanceSettings(*prevApp)
	}
	cur.WallpaperEnabled = true
	cur.WallpaperID = newID
	cur.CustomWallpaperName = cleanName
	norm := normalizeAppearanceSettings(cur)
	cp := norm
	s.settings.Appearance = &cp
	if err := s.saveToDiskLockedErr(); err != nil {
		s.settings.Appearance = prevApp
		_ = saveCustomWallpaperIndex(baseDir, prevList)
		_ = os.Remove(target)
		_ = os.Remove(thumbTarget)
		s.mu.Unlock()
		return s.GetAppearanceSettings(), fmt.Errorf("не удалось сохранить настройки фона: %w", err)
	}
	s.mu.Unlock()
	return norm, nil
}

// GetCustomWallpaperDataURL returns the active custom wallpaper as a data URL.
func (s *CoreService) GetCustomWallpaperDataURL() (string, error) {
	s.mu.RLock()
	activeID := ""
	if s.settings.Appearance != nil {
		activeID = s.settings.Appearance.WallpaperID
	}
	s.mu.RUnlock()
	if activeID == "" {
		return "", nil
	}
	return s.GetCustomWallpaperDataURLByID(activeID)
}

// GetCustomWallpaperDataURLByID returns one specific custom wallpaper ("custom" or "custom:<hex>") as a bounded data URL.
// Missing numbered IDs return an explicit error and NEVER fall back to the legacy slot.
func (s *CoreService) GetCustomWallpaperDataURLByID(id string) (string, error) {
	s.mu.RLock()
	baseDir := s.customWallpaperDirLocked()
	s.mu.RUnlock()

	trimmed := strings.ToLower(strings.TrimSpace(id))
	if trimmed == "" {
		return "", nil
	}
	if trimmed == "custom" {
		p, _, _, ok := findLegacyCustomWallpaper(baseDir)
		if !ok {
			return "", nil
		}
		raw, err := readBoundedFile(p, maxCustomWallpaperBytes)
		if err != nil {
			return "", err
		}
		mimeType, _, okMime := detectImageMimeAndExt(raw)
		if !okMime {
			return "", errors.New("некорректный формат файла фона")
		}
		return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
	}

	clean := sanitizeCustomWallpaperID(trimmed)
	if clean == "" {
		return "", errors.New("некорректный идентификатор кастомного фона")
	}
	stem := strings.TrimPrefix(clean, "custom:")
	folder := customWallpapersFolder(baseDir)
	for _, ext := range []string{".webp", ".jpg", ".png"} {
		p := filepath.Join(folder, stem+ext)
		raw, err := readBoundedFile(p, maxCustomWallpaperBytes)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", err
		}
		if len(raw) == 0 {
			continue
		}
		mimeType, _, okMime := detectImageMimeAndExt(raw)
		if !okMime {
			return "", errors.New("некорректный формат файла фона")
		}
		return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
	}
	return "", errors.New("кастомный фон не найден на диске")
}

// GetCustomWallpaperThumbDataURLByID returns a lightweight (~6-12 KB) 320x180 JPEG preview for gallery cards
// so opening the Custom tab never retains full 12 MB originals in WebView2 RAM.
func (s *CoreService) GetCustomWallpaperThumbDataURLByID(id string) (string, error) {
	s.mu.RLock()
	baseDir := s.customWallpaperDirLocked()
	s.mu.RUnlock()

	trimmed := strings.ToLower(strings.TrimSpace(id))
	if trimmed == "custom" {
		thumbPath := filepath.Join(customWallpapersFolder(baseDir), "legacy_thumb.jpg")
		if raw, err := readBoundedFile(thumbPath, 512*1024); err == nil && len(raw) > 0 {
			return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw), nil
		}
		p, ext, _, ok := findLegacyCustomWallpaper(baseDir)
		if !ok {
			return "", nil
		}
		raw, err := readBoundedFile(p, maxCustomWallpaperBytes)
		if err != nil {
			return "", err
		}
		if ext != ".webp" {
			if img, _, decErr := image.Decode(bytes.NewReader(raw)); decErr == nil {
				if tb, tErr := buildCoverThumbnailJPEG(img); tErr == nil && len(tb) > 0 {
					_ = writeFileAtomic(thumbPath, tb)
					return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(tb), nil
				}
			}
		}
		// Bounded fallback for WebP originals
		mimeType, _, okMime := detectImageMimeAndExt(raw)
		if !okMime {
			return "", nil
		}
		return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
	}

	clean := sanitizeCustomWallpaperID(trimmed)
	if clean == "" {
		return "", errors.New("некорректный идентификатор кастомного фона")
	}
	stem := strings.TrimPrefix(clean, "custom:")
	folder := customWallpapersFolder(baseDir)
	thumbPath := filepath.Join(folder, stem+"_thumb.jpg")
	if raw, err := readBoundedFile(thumbPath, 512*1024); err == nil && len(raw) > 0 {
		return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw), nil
	}

	// Lazily generate & cache thumbnail for existing PNG/JPG slots that predate thumbnails
	for _, ext := range []string{".jpg", ".png", ".webp"} {
		p := filepath.Join(folder, stem+ext)
		raw, err := readBoundedFile(p, maxCustomWallpaperBytes)
		if err != nil {
			continue
		}
		if ext != ".webp" {
			if img, _, decErr := image.Decode(bytes.NewReader(raw)); decErr == nil {
				if tb, tErr := buildCoverThumbnailJPEG(img); tErr == nil && len(tb) > 0 {
					_ = writeFileAtomic(thumbPath, tb)
					return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(tb), nil
				}
			}
		}
		mimeType, _, okMime := detectImageMimeAndExt(raw)
		if okMime {
			return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
		}
	}
	return "", errors.New("миниатюра кастомного фона не найдена")
}

// DeleteCustomWallpaper removes the active custom wallpaper (legacy compatibility helper).
func (s *CoreService) DeleteCustomWallpaper() AppearanceSettings {
	s.mu.RLock()
	activeID := ""
	if s.settings.Appearance != nil {
		activeID = s.settings.Appearance.WallpaperID
	}
	s.mu.RUnlock()
	if sanitizeCustomWallpaperID(activeID) != "" {
		res, _ := s.DeleteCustomWallpaperByID(activeID)
		return res
	}
	res, _ := s.DeleteCustomWallpaperByID("custom")
	return res
}

// DeleteCustomWallpaperByID deletes strictly one explicit custom wallpaper ("custom" or validated "custom:<hex>").
// Any invalid or empty ID is rejected before touching disk so legacy files can never be deleted accidentally.
func (s *CoreService) DeleteCustomWallpaperByID(id string) (AppearanceSettings, error) {
	trimmed := strings.ToLower(strings.TrimSpace(id))
	isLegacy := trimmed == "custom"
	clean := ""
	if !isLegacy {
		clean = sanitizeCustomWallpaperID(trimmed)
		if clean == "" {
			return s.GetAppearanceSettings(), errors.New("некорректный идентификатор кастомного фона")
		}
	}

	s.mu.Lock()
	baseDir := s.customWallpaperDirLocked()
	folder := customWallpapersFolder(baseDir)

	if isLegacy {
		for _, ext := range []string{".png", ".jpg", ".webp"} {
			p := filepath.Join(baseDir, "valtis_custom_wallpaper"+ext)
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				s.mu.Unlock()
				return s.GetAppearanceSettings(), fmt.Errorf("не удалось удалить файл фона: %w", err)
			}
		}
		_ = os.Remove(filepath.Join(folder, "legacy_thumb.jpg"))
	} else {
		list, err := loadCustomWallpaperIndex(baseDir)
		if err != nil {
			s.mu.Unlock()
			return s.GetAppearanceSettings(), err
		}
		stem := strings.TrimPrefix(clean, "custom:")
		for _, ext := range []string{".png", ".jpg", ".webp"} {
			p := filepath.Join(folder, stem+ext)
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				s.mu.Unlock()
				return s.GetAppearanceSettings(), fmt.Errorf("не удалось удалить файл фона: %w", err)
			}
		}
		_ = os.Remove(filepath.Join(folder, stem+"_thumb.jpg"))

		next := make([]CustomWallpaperMeta, 0, len(list))
		for _, it := range list {
			if it.ID != clean {
				next = append(next, it)
			}
		}
		if err := saveCustomWallpaperIndex(baseDir, next); err != nil {
			s.mu.Unlock()
			return s.GetAppearanceSettings(), fmt.Errorf("не удалось обновить каталог фонов: %w", err)
		}
	}

	prevApp := s.settings.Appearance
	cur := DefaultAppearanceSettings()
	if prevApp != nil {
		cur = normalizeAppearanceSettings(*prevApp)
	}
	if (isLegacy && cur.WallpaperID == "custom") || (!isLegacy && cur.WallpaperID == clean) {
		cur.WallpaperID = "valtis-obsidian-peaks"
		cur.CustomWallpaperName = ""
	}
	norm := normalizeAppearanceSettings(cur)
	cp := norm
	s.settings.Appearance = &cp
	if err := s.saveToDiskLockedErr(); err != nil {
		s.settings.Appearance = prevApp
		s.mu.Unlock()
		return s.GetAppearanceSettings(), fmt.Errorf("не удалось сохранить настройки после удаления фона: %w", err)
	}
	s.mu.Unlock()
	return norm, nil
}
