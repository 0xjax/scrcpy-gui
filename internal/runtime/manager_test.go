package runtime

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

func TestIsValidVersionTag(t *testing.T) {
	valid := []string{"v5.1", "v3.3.4", "3.0-rc1", "custom_build"}
	for _, tag := range valid {
		if !IsValidVersionTag(tag) {
			t.Fatalf("expected valid tag %q", tag)
		}
	}
	invalid := []string{"", "   ", ".", "..", ".hidden", "v1.", "a..b", "a/b", `a\b`, "v 1.0"}
	for _, tag := range invalid {
		if IsValidVersionTag(tag) {
			t.Fatalf("expected invalid tag %q", tag)
		}
	}
}

func TestCompareVersionTagsDesc(t *testing.T) {
	if CompareVersionTagsDesc("v5.1", "v3.3.4") >= 0 {
		t.Fatal("expected v5.1 before v3.3.4")
	}
	if CompareVersionTagsDesc("v3.3.4", "v3.10") <= 0 {
		t.Fatal("expected v3.10 before v3.3.4")
	}
	if CompareVersionTagsDesc("v5.1", "v5.1") != 0 {
		t.Fatal("expected equal versions to return 0")
	}
}

func TestParseSha256ForFile(t *testing.T) {
	text := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef  scrcpy-linux-x86_64-v5.1.tar.gz\n" +
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa *scrcpy-win64-v5.1.zip\n"

	got := ParseSha256ForFile(text, "scrcpy-win64-v5.1.zip")
	if got != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("unexpected digest: %q", got)
	}
	if ParseSha256ForFile(text, "missing.zip") != "" {
		t.Fatal("expected empty digest for missing file")
	}
}

func TestSetActiveAndDeleteVersion(t *testing.T) {
	tmp := t.TempDir()
	p := paths.NewForRoot(tmp)

	for _, tag := range []string{"v5.1", "v3.3.4"} {
		dir := filepath.Join(p.RuntimeDir(), tag)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scrcpy.exe"), []byte("exe"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	installed := ListInstalledVersions(p)
	if len(installed) != 2 || installed[0] != "v5.1" || installed[1] != "v3.3.4" {
		t.Fatalf("unexpected installed list: %v", installed)
	}

	if !SetActiveVersion(p, "v5.1") {
		t.Fatal("SetActiveVersion(v5.1) failed")
	}
	if got := ActiveVersion(p); got != "v5.1" {
		t.Fatalf("expected active v5.1, got %q", got)
	}

	if err := DeleteInstalledVersion(p, "v5.1"); err == nil {
		t.Fatal("expected deleting active version to fail")
	}
	if err := DeleteInstalledVersion(p, "v3.3.4"); err != nil {
		t.Fatalf("deleting inactive version failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(p.RuntimeDir(), "v3.3.4")); !os.IsNotExist(err) {
		t.Fatal("expected v3.3.4 directory to be deleted")
	}
}

func TestExtractZipSafeRejectsZipSlip(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "evil.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("bad")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(tmp, "out")
	if err := extractZipSafe(zipPath, outDir); err == nil {
		t.Fatal("expected zip-slip entry to be rejected")
	}
}

func TestExtractZipSafeExtractsValidArchive(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "good.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("scrcpy-win64-v5.1/scrcpy.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(tmp, "out")
	if err := extractZipSafe(zipPath, outDir); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	root := findScrcpyRoot(outDir)
	if root != filepath.Join(outDir, "scrcpy-win64-v5.1") {
		t.Fatalf("unexpected root: %q", root)
	}
}
