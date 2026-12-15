package scrcpy

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
)

const (
	windowIconCanvasSize   = 128
	windowIconCornerRadius = 26.0
	windowIconStampVersion = "v1"
	maxAppUserModelIDLen   = 120
)

var bitmapFont5x7 = map[rune][7]uint8{
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x06, 0x08, 0x10, 0x1F},
	'3': {0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1E},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0F},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'J': {0x07, 0x02, 0x02, 0x02, 0x12, 0x12, 0x0C},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q': {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
	'?': {0x0E, 0x11, 0x01, 0x02, 0x04, 0x00, 0x04},
}

// BuildAppUserModelID constructs a distinct, bounded Windows AppUserModelID for a projected window
// so Windows separates its taskbar button and icon from the launcher and from other projected apps.
func BuildAppUserModelID(pkg string, isMirror bool) string {
	if isMirror {
		return "ScrcpyApps.Mirror"
	}
	clean := strings.TrimSpace(pkg)
	safe := "app"
	if clean != "" {
		safe = SanitizeAsciiName(clean)
	}
	id := "ScrcpyApps.App." + safe
	if len(id) > maxAppUserModelIDLen {
		id = id[:maxAppUserModelIDLen]
	}
	return id
}

// PrepareAppWindowIconDir builds and caches an icon directory (containing scrcpy.png, icon.png,
// and optional disconnected.png) for SCRCPY_ICON_DIR so the launched scrcpy window uses the app's icon.
func PrepareAppWindowIconDir(p *paths.Paths, app config.AppEntry, label string) string {
	if p == nil {
		return ""
	}
	safeKey := SanitizeFileName(app.Package)
	if safeKey == "" {
		safeKey = SanitizeFileName(label)
	}
	if safeKey == "" {
		safeKey = SanitizeFileName(app.Name)
	}
	if safeKey == "" {
		safeKey = "app"
	}
	iconDir := filepath.Join(p.CacheWindowIconsDir(), "app-"+safeKey)

	badgeKey := strings.TrimSpace(app.Package)
	if badgeKey == "" {
		badgeKey = strings.TrimSpace(label)
	}
	if badgeKey == "" {
		badgeKey = strings.TrimSpace(app.Name)
	}
	if badgeKey == "" {
		badgeKey = "app"
	}
	displayName := strings.TrimSpace(label)
	if displayName == "" {
		displayName = strings.TrimSpace(app.Name)
	}
	if displayName == "" {
		displayName = strings.TrimSpace(app.Package)
	}
	bgHex := GetBadgeColor(badgeKey)
	badgeText := GetBadgeText(displayName)

	iconPath := ResolveAnyIconPath(p, app)
	var stamp string
	if iconPath != "" {
		if info, err := os.Stat(iconPath); err == nil && !info.IsDir() {
			stamp = fmt.Sprintf("src:%s|%d|%d|%s", iconPath, info.ModTime().UnixNano(), info.Size(), windowIconStampVersion)
		} else {
			iconPath = ""
		}
	}
	if stamp == "" {
		stamp = fmt.Sprintf("badge:%s|%s|%s", bgHex, badgeText, windowIconStampVersion)
	}

	if windowIconDirUpToDate(iconDir, stamp) {
		syncDisconnectedIcon(p, iconDir)
		return iconDir
	}

	var pngBytes []byte
	if iconPath != "" {
		if raw, err := os.ReadFile(iconPath); err == nil && len(raw) > 0 {
			if rendered, ok := renderSourceWindowIconPNG(raw); ok {
				pngBytes = rendered
			} else if isPNG(raw) {
				pngBytes = raw
			}
		}
	}
	if len(pngBytes) == 0 {
		pngBytes = renderBadgeWindowIconPNG(bgHex, badgeText)
	}
	if len(pngBytes) == 0 {
		return ""
	}
	if !writeWindowIconDir(p, iconDir, stamp, pngBytes) {
		return ""
	}
	return iconDir
}

// PrepareMirrorWindowIconDir builds and caches a distinct smartphone-mirror icon directory for SCRCPY_ICON_DIR.
func PrepareMirrorWindowIconDir(p *paths.Paths) string {
	if p == nil {
		return ""
	}
	iconDir := filepath.Join(p.CacheWindowIconsDir(), "mirror")
	stamp := "mirror:" + windowIconStampVersion
	if windowIconDirUpToDate(iconDir, stamp) {
		syncDisconnectedIcon(p, iconDir)
		return iconDir
	}
	pngBytes := renderMirrorWindowIconPNG()
	if len(pngBytes) == 0 {
		return ""
	}
	if !writeWindowIconDir(p, iconDir, stamp, pngBytes) {
		return ""
	}
	return iconDir
}

func mergeProcessEnv(base []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return slices.Clone(base)
	}
	upperKeys := make(map[string]struct{}, len(overrides))
	sortedKeys := make([]string, 0, len(overrides))
	for k := range overrides {
		upperKeys[strings.ToUpper(k)] = struct{}{}
		sortedKeys = append(sortedKeys, k)
	}
	slices.Sort(sortedKeys)

	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		if eq := strings.IndexByte(entry, '='); eq > 0 {
			if _, skip := upperKeys[strings.ToUpper(entry[:eq])]; skip {
				continue
			}
		}
		out = append(out, entry)
	}
	for _, k := range sortedKeys {
		out = append(out, k+"="+overrides[k])
	}
	return out
}

func windowIconDirUpToDate(iconDir, stamp string) bool {
	got, err := os.ReadFile(filepath.Join(iconDir, ".stamp"))
	if err != nil || string(got) != stamp {
		return false
	}
	for _, name := range []string{"scrcpy.png", "icon.png"} {
		info, statErr := os.Stat(filepath.Join(iconDir, name))
		if statErr != nil || info.IsDir() || info.Size() == 0 {
			return false
		}
	}
	return true
}

func writeWindowIconDir(p *paths.Paths, iconDir, stamp string, pngBytes []byte) bool {
	if err := os.MkdirAll(iconDir, 0o755); err != nil {
		return false
	}
	if !writeFileAtomic(filepath.Join(iconDir, "scrcpy.png"), pngBytes) {
		return false
	}
	if !writeFileAtomic(filepath.Join(iconDir, "icon.png"), pngBytes) {
		return false
	}
	syncDisconnectedIcon(p, iconDir)
	_ = writeFileAtomic(filepath.Join(iconDir, ".stamp"), []byte(stamp))
	return true
}

func writeFileAtomic(dest string, data []byte) bool {
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		if err := os.Rename(tmp, dest); err == nil {
			return true
		}
		_ = os.Remove(tmp)
	}
	return os.WriteFile(dest, data, 0o644) == nil
}

func syncDisconnectedIcon(p *paths.Paths, iconDir string) {
	if p == nil || iconDir == "" {
		return
	}
	src := filepath.Join(runtime.ScrcpyDir(p), "disconnected.png")
	srcData, err := os.ReadFile(src)
	if err != nil || len(srcData) == 0 {
		return
	}
	dest := filepath.Join(iconDir, "disconnected.png")
	if existing, err := os.ReadFile(dest); err == nil && bytes.Equal(existing, srcData) {
		return
	}
	_ = writeFileAtomic(dest, srcData)
}

func decodeWindowIconImage(raw []byte) (image.Image, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil && img != nil {
		return img, true
	}
	// Windows .ico files often embed full PNG payloads inside ICONDIRENTRY slots.
	if len(raw) >= 22 && raw[0] == 0 && raw[1] == 0 && raw[2] == 1 && raw[3] == 0 {
		count := int(binary.LittleEndian.Uint16(raw[4:6]))
		var bestImg image.Image
		bestArea := 0
		for i := 0; i < count && 6+(i+1)*16 <= len(raw); i++ {
			entry := raw[6+i*16 : 6+(i+1)*16]
			size := int(binary.LittleEndian.Uint32(entry[8:12]))
			offset := int(binary.LittleEndian.Uint32(entry[12:16]))
			if size <= 0 || offset < 6 || offset+size > len(raw) {
				continue
			}
			payload := raw[offset : offset+size]
			if isPNG(payload) {
				if img, err := png.Decode(bytes.NewReader(payload)); err == nil && img != nil {
					b := img.Bounds()
					area := b.Dx() * b.Dy()
					if area > bestArea {
						bestArea = area
						bestImg = img
					}
				}
			}
		}
		if bestImg != nil {
			return bestImg, true
		}
	}
	return nil, false
}

func renderSourceWindowIconPNG(raw []byte) ([]byte, bool) {
	src, ok := decodeWindowIconImage(raw)
	if !ok {
		return nil, false
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, false
	}

	side := min(sw, sh)
	crop := image.Rect(
		sb.Min.X+(sw-side)/2,
		sb.Min.Y+(sh-side)/2,
		sb.Min.X+(sw-side)/2+side,
		sb.Min.Y+(sh-side)/2+side,
	)

	dst := image.NewRGBA(image.Rect(0, 0, windowIconCanvasSize, windowIconCanvasSize))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Over, nil)

	for y := range windowIconCanvasSize {
		for x := range windowIconCanvasSize {
			cov := roundedRectCoverage(float64(x)+0.5, float64(y)+0.5, 0, 0, windowIconCanvasSize, windowIconCanvasSize, windowIconCornerRadius)
			if cov >= 1 {
				continue
			}
			off := dst.PixOffset(x, y)
			if cov <= 0 {
				dst.Pix[off] = 0
				dst.Pix[off+1] = 0
				dst.Pix[off+2] = 0
				dst.Pix[off+3] = 0
				continue
			}
			dst.Pix[off] = uint8(math.Round(float64(dst.Pix[off]) * cov))
			dst.Pix[off+1] = uint8(math.Round(float64(dst.Pix[off+1]) * cov))
			dst.Pix[off+2] = uint8(math.Round(float64(dst.Pix[off+2]) * cov))
			dst.Pix[off+3] = uint8(math.Round(float64(dst.Pix[off+3]) * cov))
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

func renderBadgeWindowIconPNG(bgHex, text string) []byte {
	baseColor := parseHexColor(bgHex, color.NRGBA{R: 0x25, G: 0x63, B: 0xeb, A: 0xff})
	topColor := adjustNRGBA(baseColor, 14)
	botColor := adjustNRGBA(baseColor, -14)

	img := image.NewNRGBA(image.Rect(0, 0, windowIconCanvasSize, windowIconCanvasSize))
	paintRoundedGradientCard(img, topColor, botColor, windowIconCornerRadius)

	runes := []rune(strings.ToUpper(strings.TrimSpace(text)))
	glyphRunes := make([]rune, 0, len(runes))
	for _, r := range runes {
		if _, ok := bitmapFont5x7[r]; ok {
			glyphRunes = append(glyphRunes, r)
		}
		if len(glyphRunes) == 2 {
			break
		}
	}

	fg := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	if len(glyphRunes) > 0 {
		cell := 8
		if len(glyphRunes) == 2 {
			cell = 6
		}
		charW := 5 * cell
		charH := 7 * cell
		gap := cell
		totalW := len(glyphRunes)*charW + (len(glyphRunes)-1)*gap
		startX := (windowIconCanvasSize - totalW) / 2
		startY := (windowIconCanvasSize - charH) / 2
		for idx, r := range glyphRunes {
			gx := startX + idx*(charW+gap)
			drawBitmapGlyph(img, bitmapFont5x7[r], gx, startY, cell, fg)
		}
	} else {
		// Clean 2x2 rounded app-grid emblem for non-ASCII titles without a bundled font file.
		drawRoundedShape(img, 32, 32, 59, 59, 8, fg)
		drawRoundedShape(img, 69, 32, 96, 59, 8, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xD8})
		drawRoundedShape(img, 32, 69, 59, 96, 8, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xD8})
		drawRoundedShape(img, 69, 69, 96, 96, 8, fg)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}

func renderMirrorWindowIconPNG() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, windowIconCanvasSize, windowIconCanvasSize))
	topColor := color.NRGBA{R: 0x0d, G: 0x94, B: 0x88, A: 0xff}
	botColor := color.NRGBA{R: 0x0f, G: 0x76, B: 0x6e, A: 0xff}
	paintRoundedGradientCard(img, topColor, botColor, windowIconCornerRadius)

	// Smartphone body outline + translucent screen glass + speaker notch + home indicator bar.
	drawRoundedRing(img, 38, 20, 90, 108, 12, 5.0, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
	drawRoundedShape(img, 44, 26, 84, 102, 7, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x28})
	drawRoundedShape(img, 56, 30, 72, 34, 2, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xee})
	drawRoundedShape(img, 54, 94, 74, 98, 2, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xee})

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}

func paintRoundedGradientCard(img *image.NRGBA, topC, botC color.NRGBA, radius float64) {
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		t := float64(y-b.Min.Y) / max(1, h-1)
		r := lerpUint8(topC.R, botC.R, t)
		g := lerpUint8(topC.G, botC.G, t)
		bl := lerpUint8(topC.B, botC.B, t)
		for x := b.Min.X; x < b.Max.X; x++ {
			cov := roundedRectCoverage(float64(x-b.Min.X)+0.5, float64(y-b.Min.Y)+0.5, 0, 0, w, h, radius)
			if cov <= 0 {
				continue
			}
			a := uint8(math.Round(255 * cov))
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: bl, A: a})
		}
	}
}

func drawBitmapGlyph(img *image.NRGBA, rows [7]uint8, gx, gy, cell int, c color.NRGBA) {
	for r := range 7 {
		bits := rows[r]
		for col := range 5 {
			if bits&(1<<uint(4-col)) == 0 {
				continue
			}
			x0 := gx + col*cell
			y0 := gy + r*cell
			for py := y0; py < y0+cell; py++ {
				for px := x0; px < x0+cell; px++ {
					blendNRGBAPixel(img, px, py, c, 1.0)
				}
			}
		}
	}
}

func drawRoundedShape(img *image.NRGBA, x0, y0, x1, y1, radius float64, c color.NRGBA) {
	minX := max(img.Bounds().Min.X, int(math.Floor(x0-1)))
	maxX := min(img.Bounds().Max.X, int(math.Ceil(x1+1)))
	minY := max(img.Bounds().Min.Y, int(math.Floor(y0-1)))
	maxY := min(img.Bounds().Max.Y, int(math.Ceil(y1+1)))
	for y := minY; y < maxY; y++ {
		for x := minX; x < maxX; x++ {
			cov := roundedRectCoverage(float64(x)+0.5, float64(y)+0.5, x0, y0, x1, y1, radius)
			if cov > 0 {
				blendNRGBAPixel(img, x, y, c, cov)
			}
		}
	}
}

func drawRoundedRing(img *image.NRGBA, x0, y0, x1, y1, radius, stroke float64, c color.NRGBA) {
	innerR := max(0, radius-stroke)
	minX := max(img.Bounds().Min.X, int(math.Floor(x0-1)))
	maxX := min(img.Bounds().Max.X, int(math.Ceil(x1+1)))
	minY := max(img.Bounds().Min.Y, int(math.Floor(y0-1)))
	maxY := min(img.Bounds().Max.Y, int(math.Ceil(y1+1)))
	for y := minY; y < maxY; y++ {
		for x := minX; x < maxX; x++ {
			px := float64(x) + 0.5
			py := float64(y) + 0.5
			outerCov := roundedRectCoverage(px, py, x0, y0, x1, y1, radius)
			if outerCov <= 0 {
				continue
			}
			innerCov := roundedRectCoverage(px, py, x0+stroke, y0+stroke, x1-stroke, y1-stroke, innerR)
			cov := clamp01(outerCov - innerCov)
			if cov > 0 {
				blendNRGBAPixel(img, x, y, c, cov)
			}
		}
	}
}

func blendNRGBAPixel(img *image.NRGBA, x, y int, src color.NRGBA, cov float64) {
	if !image.Pt(x, y).In(img.Bounds()) {
		return
	}
	sa := (float64(src.A) / 255.0) * clamp01(cov)
	if sa <= 0 {
		return
	}
	dst := img.NRGBAAt(x, y)
	da := float64(dst.A) / 255.0
	outA := sa + da*(1-sa)
	if outA <= 0 {
		return
	}
	r := (float64(src.R)*sa + float64(dst.R)*da*(1-sa)) / outA
	g := (float64(src.G)*sa + float64(dst.G)*da*(1-sa)) / outA
	b := (float64(src.B)*sa + float64(dst.B)*da*(1-sa)) / outA
	img.SetNRGBA(x, y, color.NRGBA{
		R: uint8(clampInt(int(math.Round(r)), 0, 255)),
		G: uint8(clampInt(int(math.Round(g)), 0, 255)),
		B: uint8(clampInt(int(math.Round(b)), 0, 255)),
		A: uint8(clampInt(int(math.Round(outA*255.0)), 0, 255)),
	})
}

func roundedRectCoverage(px, py, x0, y0, x1, y1, radius float64) float64 {
	w := x1 - x0
	h := y1 - y0
	if w <= 0 || h <= 0 {
		return 0
	}
	r := min(radius, min(w, h)*0.5)
	cx := (x0 + x1) * 0.5
	cy := (y0 + y1) * 0.5
	hx := w*0.5 - r
	hy := h*0.5 - r
	dx := math.Abs(px-cx) - hx
	dy := math.Abs(py-cy) - hy
	dist := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
	return clamp01(0.5 - dist)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func parseHexColor(hexStr string, fallback color.NRGBA) color.NRGBA {
	clean := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(clean) != 6 {
		return fallback
	}
	v, err := strconv.ParseUint(clean, 16, 32)
	if err != nil {
		return fallback
	}
	return color.NRGBA{
		R: uint8((v >> 16) & 0xFF),
		G: uint8((v >> 8) & 0xFF),
		B: uint8(v & 0xFF),
		A: 0xFF,
	}
}

func adjustNRGBA(c color.NRGBA, delta int) color.NRGBA {
	return color.NRGBA{
		R: uint8(clampInt(int(c.R)+delta, 0, 255)),
		G: uint8(clampInt(int(c.G)+delta, 0, 255)),
		B: uint8(clampInt(int(c.B)+delta, 0, 255)),
		A: c.A,
	}
}

func lerpUint8(a, b uint8, t float64) uint8 {
	v := float64(a) + (float64(b)-float64(a))*clamp01(t)
	return uint8(clampInt(int(math.Round(v)), 0, 255))
}
