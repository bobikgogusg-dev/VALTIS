package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	qrgen "github.com/skip2/go-qrcode"
)

// QRScanResult holds the decoded URI/subscription text and how many profiles were imported.
type QRScanResult struct {
	Payload       string `json:"payload"`
	ImportedCount int    `json:"importedCount"`
	Message       string `json:"message"`
}

func decodeQRImage(img image.Image) (string, error) {
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", fmt.Errorf("qr bitmap: %w", err)
	}
	reader := qrcode.NewQRCodeReader()
	hints := map[gozxing.DecodeHintType]any{
		gozxing.DecodeHintType_TRY_HARDER: true,
	}
	res, err := reader.Decode(bmp, hints)
	if err != nil {
		return "", errors.New("QR-код не найден на изображении")
	}
	txt := strings.TrimSpace(res.GetText())
	if txt == "" {
		return "", errors.New("QR-код пустой")
	}
	return txt, nil
}

// GenerateQRDataURL encodes any VPN URI or subscription URL into a crisp PNG data URL.
func GenerateQRDataURL(content string) (string, error) {
	clean := strings.TrimSpace(content)
	if clean == "" {
		return "", errors.New("empty qr payload")
	}
	pngBytes, err := qrgen.Encode(clean, qrgen.Medium, 280)
	if err != nil {
		return "", fmt.Errorf("qr encode: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes), nil
}

// GenerateProfileQR builds a PNG data URL QR-code for the specified profile ID or raw URI.
func (s *CoreService) GenerateProfileQR(profileIDOrURI string) (string, error) {
	key := strings.TrimSpace(profileIDOrURI)
	if key == "" {
		return "", errors.New("empty profile id or uri")
	}
	s.mu.RLock()
	for _, p := range s.profiles {
		if p.ID == key {
			if s.isSubIPLockedLocked(p.SubID) {
				s.mu.RUnlock()
				return "", errors.New("экспорт QR-кода запрещен владельцем подписки")
			}
			if p.RawURI != "" {
				key = p.RawURI
			} else if strings.TrimSpace(p.RawXrayJSON) != "" {
				key = strings.TrimSpace(p.RawXrayJSON)
			} else if p.Outbound != nil {
				if rawOb, err := json.Marshal(p.Outbound); err == nil && len(rawOb) > 0 {
					key = string(rawOb)
				}
			}
			break
		}
	}
	s.mu.RUnlock()
	return GenerateQRDataURL(key)
}

// ScanQRFromScreen captures the desktop screen, locates any QR-code, and imports the subscription/profile immediately.
func (s *CoreService) ScanQRFromScreen() (QRScanResult, error) {
	img, err := captureDesktopScreen()
	if err != nil {
		return QRScanResult{}, err
	}
	payload, err := decodeQRImage(img)
	if err != nil {
		return QRScanResult{}, err
	}
	profs, err := s.ImportProfiles(payload)
	if err != nil {
		return QRScanResult{Payload: payload}, fmt.Errorf("QR распознан, но импорт не удался: %w", err)
	}
	s.NotifyUser("success", "QR импортирован", fmt.Sprintf("Добавлено профилей: %d", len(profs)))
	return QRScanResult{
		Payload:       payload,
		ImportedCount: len(profs),
		Message:       fmt.Sprintf("Импортировано профилей: %d", len(profs)),
	}, nil
}

// ScanQRFromBase64Image decodes a QR-code from a user-uploaded PNG/JPEG data URL or base64 payload and imports it.
// Strictly bounds payload size (<= 12 MB) and image dimensions (<= 4096x4096) to prevent OOM DoS (12m4).
func (s *CoreService) ScanQRFromBase64Image(dataURL string) (QRScanResult, error) {
	const maxQRBase64Len = 16 * 1024 * 1024
	const maxQRImageBytes = 12 * 1024 * 1024
	const maxQRImageDim = 4096
	if len(dataURL) > maxQRBase64Len {
		return QRScanResult{}, errors.New("размер изображения QR превышает допустимый лимит 12 МБ")
	}
	raw := strings.TrimSpace(dataURL)
	if idx := strings.Index(raw, ","); idx >= 0 && idx < 128 && strings.HasPrefix(strings.ToLower(raw[:idx]), "data:image") {
		raw = raw[idx+1:]
	}
	imgBytes, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return QRScanResult{}, fmt.Errorf("некорректное изображение: %w", err)
	}
	if len(imgBytes) == 0 || len(imgBytes) > maxQRImageBytes {
		return QRScanResult{}, errors.New("размер изображения QR превышает допустимый лимит 12 МБ")
	}
	cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(imgBytes))
	if cfgErr != nil {
		return QRScanResult{}, fmt.Errorf("не удалось прочитать PNG/JPEG: %w", cfgErr)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxQRImageDim || cfg.Height > maxQRImageDim || int64(cfg.Width)*int64(cfg.Height) > 16_777_216 {
		return QRScanResult{}, fmt.Errorf("разрешение изображения %dx%d превышает лимит 4096x4096", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return QRScanResult{}, fmt.Errorf("не удалось прочитать PNG/JPEG: %w", err)
	}
	payload, err := decodeQRImage(img)
	if err != nil {
		return QRScanResult{}, err
	}
	profs, err := s.ImportProfiles(payload)
	if err != nil {
		return QRScanResult{Payload: payload}, fmt.Errorf("QR распознан, но импорт не удался: %w", err)
	}
	s.NotifyUser("success", "QR импортирован", fmt.Sprintf("Добавлено профилей: %d", len(profs)))
	return QRScanResult{
		Payload:       payload,
		ImportedCount: len(profs),
		Message:       fmt.Sprintf("Импортировано профилей: %d", len(profs)),
	}, nil
}
