package scrcpy

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
)

func encodeSolidPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func decodePNGImage(t *testing.T, path string) image.Image {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return img
}

func TestBuildAppUserModelID(t *testing.T) {
	if got := BuildAppUserModelID("com.tencent.mm", false); got != "ScrcpyApps.App.com.tencent.mm" {
		t.Fatalf("BuildAppUserModelID app = %q", got)
	}
	if got := BuildAppUserModelID("", true); got != "ScrcpyApps.Mirror" {
		t.Fatalf("BuildAppUserModelID mirror = %q", got)
	}
	if got := BuildAppUserModelID("com.example.app", true); got != "ScrcpyApps.Mirror" {
		t.Fatalf("BuildAppUserModelID mirror override = %q", got)
	}
	if got := BuildAppUserModelID("", false); got != "ScrcpyApps.App.app" {
		t.Fatalf("BuildAppUserModelID empty = %q", got)
	}
	if got := BuildAppUserModelID("@@@", false); got != "ScrcpyApps.App.scrcpy" {
		t.Fatalf("BuildAppUserModelID invalid chars = %q", got)
	}
	longID := BuildAppUserModelID(strings.Repeat("a", 200), false)
	if len(longID) != maxAppUserModelIDLen || !strings.HasPrefix(longID, "ScrcpyApps.App.") {
		t.Fatalf("BuildAppUserModelID bounded len = %d (%q)", len(longID), longID)
	}
}

func TestPrepareAppWindowIconDirAndCache(t *testing.T) {
	root := t.TempDir()
	p := paths.NewForRoot(root)

	// Provision a mock runtime disconnected.png so syncDisconnectedIcon is exercised.
	rtDir := filepath.Join(p.RuntimeDir(), "v5.1")
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rtDir, "scrcpy.exe"), []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}
	disconnectedBytes := encodeSolidPNG(t, 16, 16, color.NRGBA{R: 0xef, G: 0x44, B: 0x44, A: 0xff})
	if err := os.WriteFile(filepath.Join(rtDir, "disconnected.png"), disconnectedBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Source PNG icon in data/icons/ (non-square 80x60 solid green)
	if err := os.MkdirAll(p.IconsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	pngSrcPath := filepath.Join(p.IconsDir(), "com.example.png.png")
	if err := os.WriteFile(pngSrcPath, encodeSolidPNG(t, 80, 60, color.NRGBA{R: 0x22, G: 0xc5, B: 0x5e, A: 0xff}), 0o644); err != nil {
		t.Fatal(err)
	}
	appPNG := config.AppEntry{Name: "Green", Package: "com.example.png"}
	iconDir := PrepareAppWindowIconDir(p, appPNG, "Green")
	if iconDir == "" || !strings.HasPrefix(iconDir, p.CacheWindowIconsDir()) {
		t.Fatalf("unexpected iconDir: %q", iconDir)
	}
	for _, name := range []string{"scrcpy.png", "icon.png"} {
		img := decodePNGImage(t, filepath.Join(iconDir, name))
		if img.Bounds().Dx() != windowIconCanvasSize || img.Bounds().Dy() != windowIconCanvasSize {
			t.Fatalf("%s dimensions = %dx%d, want %d", name, img.Bounds().Dx(), img.Bounds().Dy(), windowIconCanvasSize)
		}
		_, _, _, aCorner := img.At(0, 0).RGBA()
		if aCorner != 0 {
			t.Fatalf("%s corner alpha = %d, want 0", name, aCorner)
		}
		r, g, b, aCenter := img.At(64, 64).RGBA()
		if aCenter != 0xffff || g <= r || g <= b {
			t.Fatalf("%s center pixel expected opaque green, got (%x,%x,%x,%x)", name, r, g, b, aCenter)
		}
	}
	gotDisconn, err := os.ReadFile(filepath.Join(iconDir, "disconnected.png"))
	if err != nil || !bytes.Equal(gotDisconn, disconnectedBytes) {
		t.Fatalf("expected disconnected.png synced into %s", iconDir)
	}

	// Cache hit preserves file modtime
	st1, err := os.Stat(filepath.Join(iconDir, "scrcpy.png"))
	if err != nil {
		t.Fatal(err)
	}
	if again := PrepareAppWindowIconDir(p, appPNG, "Green"); again != iconDir {
		t.Fatalf("cache hit dir = %q, want %q", again, iconDir)
	}
	st2, err := os.Stat(filepath.Join(iconDir, "scrcpy.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatalf("expected cache hit not to rewrite scrcpy.png (%v -> %v)", st1.ModTime(), st2.ModTime())
	}

	// Cache invalidation when source icon changes
	if err := os.WriteFile(pngSrcPath, encodeSolidPNG(t, 64, 64, color.NRGBA{R: 0x25, G: 0x63, B: 0xeb, A: 0xff}), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(pngSrcPath, future, future)
	_ = PrepareAppWindowIconDir(p, appPNG, "Green")
	updatedImg := decodePNGImage(t, filepath.Join(iconDir, "scrcpy.png"))
	r, g, b, _ := updatedImg.At(64, 64).RGBA()
	if b <= r || b <= g {
		t.Fatalf("expected cache invalidation to turn center blue, got (%x,%x,%x)", r, g, b)
	}

	// 2. Cached JPEG in data/cache/icons/
	if err := os.MkdirAll(p.CacheIconsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	jpgImg := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			jpgImg.SetNRGBA(x, y, color.NRGBA{R: 0xe1, G: 0x1d, B: 0x48, A: 0xff})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, jpgImg, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.CacheIconsDir(), "com.example.jpg.jpg"), jpgBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	jpgDir := PrepareAppWindowIconDir(p, config.AppEntry{Name: "Red", Package: "com.example.jpg"}, "Red")
	jpgOut := decodePNGImage(t, filepath.Join(jpgDir, "scrcpy.png"))
	rj, gj, bj, aj := jpgOut.At(64, 64).RGBA()
	if jpgOut.Bounds().Dx() != windowIconCanvasSize || aj != 0xffff || rj <= gj || rj <= bj {
		t.Fatalf("expected JPEG icon converted to 128x128 red PNG, got bounds=%v rgba=(%x,%x,%x,%x)", jpgOut.Bounds(), rj, gj, bj, aj)
	}

	// 3. ICO containing embedded PNG
	icoPayload := encodeSolidPNG(t, 48, 48, color.NRGBA{R: 0x7c, G: 0x3a, B: 0xed, A: 0xff})
	var ico bytes.Buffer
	ico.Write([]byte{0, 0, 1, 0, 1, 0}) // ICONDIR: 1 image
	entry := make([]byte, 16)
	entry[0] = 48
	entry[1] = 48
	binary.LittleEndian.PutUint32(entry[8:12], uint32(len(icoPayload)))
	binary.LittleEndian.PutUint32(entry[12:16], 22)
	ico.Write(entry)
	ico.Write(icoPayload)
	if err := os.WriteFile(filepath.Join(p.IconsDir(), "com.example.ico.ico"), ico.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	icoDir := PrepareAppWindowIconDir(p, config.AppEntry{Name: "Violet", Package: "com.example.ico"}, "Violet")
	icoOut := decodePNGImage(t, filepath.Join(icoDir, "scrcpy.png"))
	ri, gi, bi, ai := icoOut.At(64, 64).RGBA()
	if icoOut.Bounds().Dx() != windowIconCanvasSize || ai != 0xffff || bi <= gi || ri <= gi {
		t.Fatalf("expected ICO embedded PNG converted to 128x128 violet PNG, got rgba=(%x,%x,%x,%x)", ri, gi, bi, ai)
	}

	// 4. Missing icon falls back to deterministic colored rounded badge PNG
	badgeDir := PrepareAppWindowIconDir(p, config.AppEntry{Name: "WeChat", Package: "com.tencent.mm"}, "WeChat")
	badgeImg := decodePNGImage(t, filepath.Join(badgeDir, "scrcpy.png"))
	if badgeImg.Bounds().Dx() != windowIconCanvasSize || badgeImg.Bounds().Dy() != windowIconCanvasSize {
		t.Fatalf("badge icon bounds = %v, want 128x128", badgeImg.Bounds())
	}
	if _, _, _, a := badgeImg.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("expected badge icon transparent corner, got alpha=%d", a)
	}
	if _, _, _, a := badgeImg.At(64, 64).RGBA(); a != 0xffff {
		t.Fatalf("expected badge icon opaque interior, got alpha=%d", a)
	}
}

func TestPrepareMirrorWindowIconDir(t *testing.T) {
	p := paths.NewForRoot(t.TempDir())
	mirrorDir := PrepareMirrorWindowIconDir(p)
	if mirrorDir == "" {
		t.Fatal("expected non-empty mirror window icon dir")
	}
	img := decodePNGImage(t, filepath.Join(mirrorDir, "scrcpy.png"))
	if img.Bounds().Dx() != windowIconCanvasSize || img.Bounds().Dy() != windowIconCanvasSize {
		t.Fatalf("mirror icon bounds = %v, want 128x128", img.Bounds())
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("expected mirror icon transparent corner, got alpha=%d", a)
	}
	// Phone bezel stroke sits across x=38..43 at y=64 -> near-white.
	rw, gw, bw, aw := img.At(40, 64).RGBA()
	if aw != 0xffff || rw < 0xe000 || gw < 0xe000 || bw < 0xe000 {
		t.Fatalf("expected white phone bezel at (40,64), got (%x,%x,%x,%x)", rw, gw, bw, aw)
	}
	// Teal background sits at (20, 64) -> G and B significantly greater than R.
	rt, gt, bt, at := img.At(20, 64).RGBA()
	if at != 0xffff || gt <= rt || bt <= rt {
		t.Fatalf("expected teal background at (20,64), got (%x,%x,%x,%x)", rt, gt, bt, at)
	}
}

func TestMergeProcessEnv(t *testing.T) {
	base := []string{
		"PATH=C:\\Windows",
		"scrcpy_icon_dir=C:\\old",
		"TEMP=C:\\Temp",
	}
	got := mergeProcessEnv(base, map[string]string{
		"SCRCPY_ICON_DIR":  `D:\icons\app`,
		"SCRCPY_ICON_PATH": `D:\icons\app\scrcpy.png`,
	})
	want := []string{
		"PATH=C:\\Windows",
		"TEMP=C:\\Temp",
		`SCRCPY_ICON_DIR=D:\icons\app`,
		`SCRCPY_ICON_PATH=D:\icons\app\scrcpy.png`,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("mergeProcessEnv = %v, want %v", got, want)
	}
}

func TestBuildADBProcessEnv(t *testing.T) {
	base := []string{"PATH=C:\\Windows", "TEMP=C:\\Temp"}

	gotDefault := BuildADBProcessEnv(base, nil)
	wantDefault := []string{
		"PATH=C:\\Windows",
		"TEMP=C:\\Temp",
		"ADB_TCP_KEEPALIVE_INTERVAL=15",
	}
	if !slices.Equal(gotDefault, wantDefault) {
		t.Fatalf("BuildADBProcessEnv default = %v, want %v", gotDefault, wantDefault)
	}

	gotRespectHost := BuildADBProcessEnv(
		[]string{"PATH=C:\\Windows", "adb_tcp_keepalive_interval=30"},
		map[string]string{"SCRCPY_ICON_DIR": `D:\icons`},
	)
	wantRespectHost := []string{
		"PATH=C:\\Windows",
		"adb_tcp_keepalive_interval=30",
		`SCRCPY_ICON_DIR=D:\icons`,
	}
	if !slices.Equal(gotRespectHost, wantRespectHost) {
		t.Fatalf("BuildADBProcessEnv host override = %v, want %v", gotRespectHost, wantRespectHost)
	}

	gotBlankHost := BuildADBProcessEnv(
		[]string{"PATH=C:\\Windows", "ADB_TCP_KEEPALIVE_INTERVAL=   "},
		nil,
	)
	wantBlankHost := []string{
		"PATH=C:\\Windows",
		"ADB_TCP_KEEPALIVE_INTERVAL=15",
	}
	if !slices.Equal(gotBlankHost, wantBlankHost) {
		t.Fatalf("BuildADBProcessEnv blank host = %v, want %v", gotBlankHost, wantBlankHost)
	}
}
