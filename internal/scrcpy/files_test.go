package scrcpy

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestParsePhoneFilesOutput(t *testing.T) {
	raw := `
---DIR:/sdcard/Download---
total 951254
drwxrws---  2 u0_a0 media_rw      3452 2026-12-12 13:48 Folder Should Ignore
-rw-rw----  1 u0_a0 media_rw        32 2026-12-15 03:00 .hidden_dotfile
-rwxrwx---  1 u0_a0 media_rw   6348530 2026-11-22 03:58 [xUnit Test] Guide.pdf
-rwxrwx---  1 u0_a0 media_rw    863332 2026-12-10 00:53 户主页 扫描件.pdf
---DIR:/sdcard/Pictures/Screenshots---
-rw-rw----  1 u0_a0 media_rw    524957 2026-12-15 04:10 Screenshot_20261215.png
-rw-rw----  1 u0_a0 media_rw    120400 2026-12-14 23:55 photo.webp
`
	items := ParsePhoneFilesOutput(raw, 10)
	if len(items) != 4 {
		t.Fatalf("expected 4 regular non-hidden files, got %d: %+v", len(items), items)
	}
	// Sorted newest-first across directories
	if items[0].Name != "Screenshot_20261215.png" || items[0].DirLabel != "截屏" || !items[0].IsImage {
		t.Fatalf("expected newest screenshot PNG first, got %+v", items[0])
	}
	if items[1].Name != "photo.webp" || !items[1].IsImage {
		t.Fatalf("expected webp image second, got %+v", items[1])
	}
	if items[2].Name != "户主页 扫描件.pdf" || items[2].DirLabel != "下载" || items[2].IsImage || items[2].Size != 863332 {
		t.Fatalf("expected CJK PDF with space third, got %+v", items[2])
	}
	if items[3].Name != "[xUnit Test] Guide.pdf" || items[3].Path != "/sdcard/Download/[xUnit Test] Guide.pdf" {
		t.Fatalf("expected bracketed filename fourth, got %+v", items[3])
	}

	capped := ParsePhoneFilesOutput(raw, 2)
	if len(capped) != 2 {
		t.Fatalf("expected capped limit=2 items, got %d", len(capped))
	}
}

func TestFormatFileSizeAndConvertImageBytesToPNG(t *testing.T) {
	if got := FormatFileSize(512); got != "512 B" {
		t.Fatalf("FormatFileSize(512) = %q", got)
	}
	if got := FormatFileSize(2048); got != "2.0 KB" {
		t.Fatalf("FormatFileSize(2048) = %q", got)
	}
	if got := FormatFileSize(5 * 1024 * 1024); got != "5.0 MB" {
		t.Fatalf("FormatFileSize(5MB) = %q", got)
	}

	img := image.NewNRGBA(image.Rect(0, 0, 10, 8))
	for y := range 8 {
		for x := range 10 {
			img.SetNRGBA(x, y, color.NRGBA{R: 200, G: 80, B: 40, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	converted, err := ConvertImageBytesToPNG(jpgBuf.Bytes())
	if err != nil {
		t.Fatalf("ConvertImageBytesToPNG(jpeg) failed: %v", err)
	}
	if !IsValidPNG(converted) {
		t.Fatal("expected valid PNG bytes after JPEG conversion")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(converted))
	if err != nil || cfg.Width != 10 || cfg.Height != 8 {
		t.Fatalf("unexpected decoded PNG config: %+v err=%v", cfg, err)
	}

	// PNG passthrough returns exact slice
	same, err := ConvertImageBytesToPNG(converted)
	if err != nil || !bytes.Equal(same, converted) {
		t.Fatalf("expected PNG passthrough, err=%v", err)
	}
}
