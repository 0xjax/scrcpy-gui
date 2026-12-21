package scrcpy

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
)

//go:embed icon-helper.dex
var iconHelperDex []byte

const remoteIconDexPath = "/data/local/tmp/scrcpy-icon-helper.dex"

var (
	iconDexMu    sync.Mutex
	remoteDexSeq atomic.Uint64
	iconExts     = []string{".png", ".ico", ".jpg", ".jpeg", ".bmp", ".webp"}
	badgePalette = []string{
		"#16a34a",
		"#2563eb",
		"#e11d48",
		"#7c3aed",
		"#d97706",
		"#0d9488",
		"#4f46e5",
		"#ea580c",
		"#0284c7",
		"#be185d",
	}
)

// EmbeddedIconDexLen returns the byte size of the embedded Android dex helper.
func EmbeddedIconDexLen() int {
	return len(iconHelperDex)
}

// IsValidPackageName checks that pkg only contains safe package identifier characters.
func IsValidPackageName(pkg string) bool {
	s := strings.TrimSpace(pkg)
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

// SanitizeFileName strips characters invalid on Windows filenames.
func SanitizeFileName(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(s))
	for _, r := range s {
		if r < 32 {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			continue
		default:
			sb.WriteRune(r)
		}
	}
	return strings.TrimSpace(sb.String())
}

// IsSupportedImageExt returns true if path/filename ends in a supported icon extension.
func IsSupportedImageExt(path string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	for _, candidate := range iconExts {
		if ext == candidate {
			return true
		}
	}
	return false
}

// ResolveIconPath finds an existing custom or extracted icon file on disk for app.
func ResolveIconPath(p *paths.Paths, app config.AppEntry) string {
	if custom := strings.TrimSpace(app.Icon); custom != "" {
		candidate := custom
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(p.IconsDir(), custom)
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}

	safePkg := SanitizeFileName(app.Package)
	if safePkg == "" {
		return ""
	}
	for _, ext := range iconExts {
		autoPath := filepath.Join(p.IconsDir(), safePkg+ext)
		if info, err := os.Stat(autoPath); err == nil && !info.IsDir() {
			return autoPath
		}
	}
	return ""
}

// ResolveCachedIconPath finds an auto-extracted cached icon file in data/cache/icons for pkg.
func ResolveCachedIconPath(p *paths.Paths, pkg string) string {
	if p == nil {
		return ""
	}
	safePkg := SanitizeFileName(pkg)
	if safePkg == "" {
		return ""
	}
	for _, ext := range iconExts {
		cachePath := filepath.Join(p.CacheIconsDir(), safePkg+ext)
		if info, err := os.Stat(cachePath); err == nil && !info.IsDir() {
			return cachePath
		}
	}
	return ""
}

// ResolveAnyIconPath checks user/launcher icons in data/icons first, then falls back to data/cache/icons.
func ResolveAnyIconPath(p *paths.Paths, app config.AppEntry) string {
	if p == nil {
		return ""
	}
	if icon := ResolveIconPath(p, app); icon != "" {
		return icon
	}
	return ResolveCachedIconPath(p, app.Package)
}

// CopyCachedIconToUserIcons promotes a cached icon from data/cache/icons into data/icons when adding an app.
func CopyCachedIconToUserIcons(p *paths.Paths, pkg string) bool {
	if p == nil {
		return false
	}
	if ResolveIconPath(p, config.AppEntry{Package: pkg}) != "" {
		return true
	}
	src := ResolveCachedIconPath(p, pkg)
	if src == "" {
		return false
	}
	raw, err := os.ReadFile(src)
	if err != nil || len(raw) == 0 {
		return false
	}
	safePkg := SanitizeFileName(pkg)
	if safePkg == "" {
		return false
	}
	if err := os.MkdirAll(p.IconsDir(), 0o755); err != nil {
		return false
	}
	ext := strings.ToLower(filepath.Ext(src))
	if ext == "" {
		ext = ".png"
	}
	destPath := filepath.Join(p.IconsDir(), safePkg+ext)
	return os.WriteFile(destPath, raw, 0o644) == nil
}

// LoadIconAsPNG reads an icon file and returns PNG bytes suitable for mygo.NewMenuIcon (converts JPEG when needed).
func LoadIconAsPNG(iconPath string) []byte {
	if iconPath == "" {
		return nil
	}
	raw, err := os.ReadFile(iconPath)
	if err != nil || len(raw) < 8 {
		return nil
	}
	if isPNG(raw) {
		return raw
	}
	ext := strings.ToLower(filepath.Ext(iconPath))
	if ext == ".jpg" || ext == ".jpeg" {
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil
		}
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			return nil
		}
		return out.Bytes()
	}
	return nil
}

func isPNG(b []byte) bool {
	return len(b) > 8 && b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47
}

func extractIconDexToTemp() (string, error) {
	if len(iconHelperDex) == 0 {
		return "", errors.New("程序内缺少图标助手资源。")
	}
	tempDex := filepath.Join(os.TempDir(), "scrcpy-icon-helper.dex")
	if existing, err := os.ReadFile(tempDex); err == nil && bytes.Equal(existing, iconHelperDex) {
		return tempDex, nil
	}
	if err := os.WriteFile(tempDex, iconHelperDex, 0o644); err != nil {
		return "", fmt.Errorf("释放图标助手失败：%w", err)
	}
	return tempDex, nil
}

func uniqueRemoteDexPath(prefix string) string {
	seq := remoteDexSeq.Add(1)
	return fmt.Sprintf("/data/local/tmp/%s-%d-%d.dex", prefix, os.Getpid(), seq)
}

// buildRemoteDexExecShell sets Android 14+ read-only permissions on remoteDexPath,
// prunes any stale dex files left behind by earlier dropped wireless sessions with the same prefix,
// and execs app_process directly without keeping a redundant wrapper shell alive.
func buildRemoteDexExecShell(remoteDexPath, stalePrefix, helperArgs string) string {
	return fmt.Sprintf(
		"chmod 444 %s 2>/dev/null; [ -r %s ] || exit 1; "+
			"for _f in /data/local/tmp/%s-*.dex; do [ \"$_f\" = %s ] || rm -f \"$_f\" 2>/dev/null; done; "+
			"export CLASSPATH=%s; exec app_process / IconHelper %s",
		remoteDexPath,
		remoteDexPath,
		stalePrefix,
		remoteDexPath,
		remoteDexPath,
		helperArgs,
	)
}

func runIconHelperDex(ctx context.Context, p *paths.Paths, serial string, timeout time.Duration, args ...string) (CommandResult, error) {
	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return CommandResult{}, errors.New("未找到 adb.exe")
	}
	tempDex, err := extractIconDexToTemp()
	if err != nil {
		return CommandResult{}, err
	}

	iconDexMu.Lock()
	defer iconDexMu.Unlock()

	scrcpyDir := filepath.Dir(adbExe)
	pushRes := RunCommandCapture(ctx, adbExe, adbArgs(serial, "push", tempDex, remoteIconDexPath), scrcpyDir, 8*time.Second)
	if pushRes.ExitCode != 0 {
		msg := strings.TrimSpace(pushRes.Output)
		if msg == "" {
			msg = "推送助手到手机失败。"
		}
		return CommandResult{}, errors.New(msg)
	}

	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = RunCommandCapture(cleanCtx, adbExe, adbArgs(serial, "shell", "rm", "-f", remoteIconDexPath), scrcpyDir, 4*time.Second)
	}()

	quotedArgs := make([]string, 0, len(args))
	for _, a := range args {
		quotedArgs = append(quotedArgs, shellSingleQuote(a))
	}
	shellCmd := fmt.Sprintf(
		"chmod 444 %s 2>/dev/null; CLASSPATH=%s app_process / IconHelper %s",
		remoteIconDexPath,
		remoteIconDexPath,
		strings.Join(quotedArgs, " "),
	)
	runRes := RunCommandCapture(ctx, adbExe, adbArgs(serial, "shell", shellCmd), scrcpyDir, timeout)
	return runRes, nil
}

// FetchAppIcons extracts 192x192 PNG icons from the connected Android phone via embedded icon-helper.dex.
func FetchAppIcons(ctx context.Context, p *paths.Paths, packages []string) (int, error) {
	return FetchAppIconsForDevice(ctx, p, "", packages)
}

// FetchAppIconsForDevice extracts 192x192 PNG icons from the selected ADB device into data/icons via embedded icon-helper.dex.
func FetchAppIconsForDevice(ctx context.Context, p *paths.Paths, serial string, packages []string) (int, error) {
	return FetchAppIconsToDir(ctx, p, serial, p.IconsDir(), packages, nil)
}

// FetchAppIconsToDir extracts 192x192 PNG icons from the selected ADB device into destDir via embedded icon-helper.dex.
func FetchAppIconsToDir(ctx context.Context, p *paths.Paths, serial, destDir string, packages []string, onChunk func(savedPkgs []string)) (int, error) {
	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return 0, errors.New("未找到 adb.exe")
	}
	cleanDest := strings.TrimSpace(destDir)
	if cleanDest == "" {
		return 0, errors.New("图标保存目录不能为空。")
	}

	var validPkgs []string
	seen := make(map[string]struct{}, len(packages))
	for _, raw := range packages {
		pkg := strings.TrimSpace(raw)
		if !IsValidPackageName(pkg) {
			continue
		}
		key := strings.ToLower(pkg)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		validPkgs = append(validPkgs, pkg)
	}
	if len(validPkgs) == 0 {
		return 0, nil
	}

	tempDex, err := extractIconDexToTemp()
	if err != nil {
		return 0, err
	}

	iconDexMu.Lock()
	defer iconDexMu.Unlock()

	scrcpyDir := filepath.Dir(adbExe)
	pushRes := RunCommandCapture(ctx, adbExe, adbArgs(serial, "push", tempDex, remoteIconDexPath), scrcpyDir, 8*time.Second)
	if pushRes.ExitCode != 0 {
		msg := strings.TrimSpace(pushRes.Output)
		if msg == "" {
			msg = "推送图标助手到手机失败。"
		}
		return 0, errors.New(msg)
	}

	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = RunCommandCapture(cleanCtx, adbExe, adbArgs(serial, "shell", "rm", "-f", remoteIconDexPath), scrcpyDir, 4*time.Second)
	}()

	if err := os.MkdirAll(cleanDest, 0o755); err != nil {
		return 0, err
	}

	savedCount := 0
	var firstErr string
	const chunkSize = 20
	for offset := 0; offset < len(validPkgs); offset += chunkSize {
		if ctx.Err() != nil {
			break
		}
		end := min(len(validPkgs), offset+chunkSize)
		chunk := validPkgs[offset:end]
		shellCmd := fmt.Sprintf(
			"chmod 444 %s 2>/dev/null; CLASSPATH=%s app_process / IconHelper %s",
			remoteIconDexPath,
			remoteIconDexPath,
			strings.Join(chunk, " "),
		)

		runRes := RunCommandCapture(ctx, adbExe, adbArgs(serial, "shell", shellCmd), scrcpyDir, 25*time.Second)
		var chunkSaved []string
		lines := strings.FieldsFunc(runRes.Output, func(r rune) bool { return r == '\r' || r == '\n' })
		for _, rawLine := range lines {
			line := strings.TrimSpace(rawLine)
			if !strings.HasPrefix(line, "ICON:") {
				continue
			}
			rest := line[5:]
			colonIdx := strings.IndexByte(rest, ':')
			if colonIdx <= 0 {
				continue
			}
			pkg := strings.TrimSpace(rest[:colonIdx])
			b64 := strings.TrimSpace(rest[colonIdx+1:])
			if !IsValidPackageName(pkg) || b64 == "" {
				continue
			}
			pngBytes, decErr := base64.StdEncoding.DecodeString(b64)
			if decErr != nil || !isPNG(pngBytes) {
				continue
			}
			outPath := filepath.Join(cleanDest, SanitizeFileName(pkg)+".png")
			if err := os.WriteFile(outPath, pngBytes, 0o644); err == nil {
				savedCount++
				chunkSaved = append(chunkSaved, pkg)
			}
		}

		if len(chunkSaved) > 0 && onChunk != nil {
			onChunk(chunkSaved)
		}
		if savedCount == 0 && runRes.ExitCode != 0 && firstErr == "" {
			firstErr = strings.TrimSpace(runRes.Output)
		}
	}

	if savedCount == 0 {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if firstErr == "" {
			firstErr = "未能从手机解析出图标。"
		}
		return 0, errors.New(firstErr)
	}
	return savedCount, nil
}

// SaveCustomIconFromFile copies a user-selected local image into data/icons and returns the stored filename.
func SaveCustomIconFromFile(p *paths.Paths, app config.AppEntry, sourceFile string) (string, error) {
	if !IsSupportedImageExt(sourceFile) {
		return "", errors.New("不支持的图片格式（支持 png/ico/jpg/jpeg/bmp/webp）。")
	}
	raw, err := os.ReadFile(sourceFile)
	if err != nil {
		return "", fmt.Errorf("读取图片失败：%w", err)
	}
	return SaveCustomIconBytes(p, app, filepath.Base(sourceFile), raw)
}

// SaveCustomIconBytes stores dropped/uploaded icon bytes into data/icons and returns the stored filename.
func SaveCustomIconBytes(p *paths.Paths, app config.AppEntry, fileName string, data []byte) (string, error) {
	if !IsSupportedImageExt(fileName) {
		return "", errors.New("不支持的图片格式（支持 png/ico/jpg/jpeg/bmp/webp）。")
	}
	if len(data) == 0 {
		return "", errors.New("图片内容为空。")
	}
	if err := os.MkdirAll(p.IconsDir(), 0o755); err != nil {
		return "", err
	}

	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))
	baseSource := strings.TrimSpace(app.Package)
	if baseSource == "" {
		baseSource = app.Name
	}
	baseName := SanitizeFileName(baseSource)
	if baseName == "" {
		baseName = "app"
	}
	destName := baseName + ext
	destPath := filepath.Join(p.IconsDir(), destName)
	if err := os.WriteFile(destPath, data, 0o644); err != nil {
		return "", fmt.Errorf("保存图标失败：%w", err)
	}
	return destName, nil
}

// ResetAppIcon deletes any cached icon inside data/icons for app.
func ResetAppIcon(p *paths.Paths, app config.AppEntry) {
	existing := ResolveIconPath(p, app)
	if existing == "" {
		return
	}
	fullExisting, err1 := filepath.Abs(existing)
	fullIcons, err2 := filepath.Abs(p.IconsDir())
	if err1 != nil || err2 != nil {
		return
	}
	prefix := strings.ToLower(fullIcons) + string(os.PathSeparator)
	if strings.HasPrefix(strings.ToLower(fullExisting), prefix) {
		_ = os.Remove(fullExisting)
	}
}

// GetBadgeText computes a 1-2 character fallback monogram for an app card.
func GetBadgeText(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return "?"
	}
	r, width := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && width == 0 {
		return "?"
	}
	if r > 127 {
		return string(r)
	}
	rest := s[width:]
	if len(rest) > 0 {
		r2, _ := utf8.DecodeRuneInString(rest)
		if r2 <= 127 && (unicode.IsLetter(r2) || unicode.IsDigit(r2)) {
			return strings.ToUpper(string([]rune{r, r2}))
		}
	}
	return strings.ToUpper(string(r))
}

// GetBadgeColor computes a deterministic hex color from key using FNV-1a 32-bit.
func GetBadgeColor(key string) string {
	var hash uint32 = 2166136261
	for _, r := range key {
		hash ^= uint32(r)
		hash *= 16777619
	}
	return badgePalette[hash%uint32(len(badgePalette))]
}
