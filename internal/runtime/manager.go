package runtime

import (
	"archive/zip"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

const releasesAPIURL = "https://api.github.com/repos/Genymobile/scrcpy/releases?per_page=15"

// UpstreamRelease describes a downloadable Genymobile/scrcpy win64 release.
type UpstreamRelease struct {
	TagName       string `json:"tagName"`
	PublishedDate string `json:"publishedDate"`
	HtmlUrl       string `json:"htmlUrl"`
	AssetName     string `json:"assetName"`
	DownloadUrl   string `json:"downloadUrl"`
	AssetSize     int64  `json:"assetSize"`
	Sha256Url     string `json:"sha256Url"`
}

// DownloadProgress reports streaming download/verification/extraction updates.
type DownloadProgress struct {
	Phase         string `json:"phase"`
	Message       string `json:"message"`
	ReceivedBytes int64  `json:"receivedBytes"`
	TotalBytes    int64  `json:"totalBytes"`
	Percent       int    `json:"percent"`
}

func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: netproxy.Transport(),
		Timeout:   timeout,
	}
}

// IsValidVersionTag ensures tag is a safe directory/version identifier without path traversal.
func IsValidVersionTag(tag string) bool {
	s := strings.TrimSpace(tag)
	if s == "" || strings.Contains(s, "..") || s[0] == '.' || s[len(s)-1] == '.' {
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

// CompareVersionTagsDesc sorts semantic/numeric version tags newest-first.
func CompareVersionTagsDesc(a, b string) int {
	sa := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(a), "v"), "V")
	sb := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(b), "v"), "V")

	pa := strings.Split(sa, ".")
	pb := strings.Split(sb, ".")
	maxLen := max(len(pa), len(pb))
	for i := 0; i < maxLen; i++ {
		va := 0
		if i < len(pa) {
			va = parseLeadingInt(pa[i])
		}
		vb := 0
		if i < len(pb) {
			vb = parseLeadingInt(pb[i])
		}
		if va != vb {
			return cmp.Compare(vb, va)
		}
	}
	return strings.Compare(strings.ToLower(b), strings.ToLower(a))
}

func parseLeadingInt(part string) int {
	val := 0
	any := false
	for i := 0; i < len(part); i++ {
		c := part[i]
		if c >= '0' && c <= '9' {
			val = val*10 + int(c-'0')
			any = true
		} else {
			break
		}
	}
	if any {
		return val
	}
	return 0
}

// ListInstalledVersions lists installed scrcpy runtime tags sorted newest-first.
func ListInstalledVersions(p *paths.Paths) []string {
	entries, err := os.ReadDir(p.RuntimeDir())
	if err != nil {
		return nil
	}
	var list []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if !IsValidVersionTag(name) {
			continue
		}
		exePath := filepath.Join(p.RuntimeDir(), name, "scrcpy.exe")
		if info, err := os.Stat(exePath); err == nil && !info.IsDir() {
			list = append(list, name)
		}
	}
	slices.SortFunc(list, CompareVersionTagsDesc)
	return list
}

// ActiveVersion returns the currently selected active scrcpy version tag.
func ActiveVersion(p *paths.Paths) string {
	return p.ActiveVersion(func() []string { return ListInstalledVersions(p) })
}

// ScrcpyDir returns the active scrcpy runtime directory.
func ScrcpyDir(p *paths.Paths) string {
	return p.ScrcpyDir(func() []string { return ListInstalledVersions(p) })
}

// ScrcpyExe returns the active scrcpy.exe path.
func ScrcpyExe(p *paths.Paths) string {
	return p.ScrcpyExe(func() []string { return ListInstalledVersions(p) })
}

// AdbExe returns the active adb.exe path.
func AdbExe(p *paths.Paths) string {
	return p.AdbExe(func() []string { return ListInstalledVersions(p) })
}

// SetActiveVersion writes runtime/active.txt after verifying runtime/<tag>/scrcpy.exe exists.
func SetActiveVersion(p *paths.Paths, tag string) bool {
	if !IsValidVersionTag(tag) {
		return false
	}
	clean := strings.TrimSpace(tag)
	exe := filepath.Join(p.RuntimeDir(), clean, "scrcpy.exe")
	if info, err := os.Stat(exe); err != nil || info.IsDir() {
		return false
	}
	if err := os.MkdirAll(p.RuntimeDir(), 0o755); err != nil {
		return false
	}
	return os.WriteFile(p.ActiveRuntimeFile(), []byte(clean+"\n"), 0o644) == nil
}

// DeleteInstalledVersion deletes runtime/<tag> unless it is currently active.
func DeleteInstalledVersion(p *paths.Paths, tag string) error {
	if !IsValidVersionTag(tag) {
		return errors.New("无效的版本号。")
	}
	clean := strings.TrimSpace(tag)
	if strings.EqualFold(clean, ActiveVersion(p)) {
		return errors.New("不能删除当前正在启用的版本，请先切换到其他版本。")
	}
	targetDir := filepath.Join(p.RuntimeDir(), clean)
	if _, err := os.Stat(targetDir); os.IsNotExist(err) {
		return nil
	}
	if err := os.RemoveAll(targetDir); err != nil {
		return fmt.Errorf("删除失败（请先关闭该版本运行的 scrcpy / adb）：%w", err)
	}
	return nil
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Draft       bool          `json:"draft"`
	PublishedAt string        `json:"published_at"`
	HTMLURL     string        `json:"html_url"`
	Assets      []githubAsset `json:"assets"`
}

// FetchUpstreamReleases queries GitHub Releases API for Genymobile/scrcpy win64 builds.
func FetchUpstreamReleases(ctx context.Context) ([]UpstreamRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesAPIURL, nil)
	if err != nil {
		return nil, fmt.Errorf("检查上游版本失败：%w", err)
	}
	req.Header.Set("User-Agent", "scrcpy-gui")
	req.Header.Set("Accept", "application/vnd.github+json")

	client := newHTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("检查上游版本失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("检查上游版本失败：GitHub HTTP %d", resp.StatusCode)
	}

	var ghReleases []githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(&ghReleases); err != nil {
		return nil, fmt.Errorf("GitHub 返回数据格式异常：%w", err)
	}

	results := make([]UpstreamRelease, 0, len(ghReleases))
	for _, r := range ghReleases {
		if r.Draft {
			continue
		}
		tag := strings.TrimSpace(r.TagName)
		if !IsValidVersionTag(tag) {
			continue
		}
		pub := r.PublishedAt
		if len(pub) >= 10 {
			pub = pub[:10]
		}

		var assetName, downloadURL, shaURL string
		var assetSize int64
		for _, a := range r.Assets {
			lowerName := strings.ToLower(a.Name)
			if strings.HasPrefix(lowerName, "scrcpy-win64-") && strings.HasSuffix(lowerName, ".zip") && a.BrowserDownloadURL != "" {
				assetName = a.Name
				downloadURL = a.BrowserDownloadURL
				assetSize = a.Size
			} else if strings.EqualFold(a.Name, "SHA256SUMS.txt") && a.BrowserDownloadURL != "" {
				shaURL = a.BrowserDownloadURL
			}
		}

		if downloadURL != "" {
			results = append(results, UpstreamRelease{
				TagName:       tag,
				PublishedDate: pub,
				HtmlUrl:       r.HTMLURL,
				AssetName:     assetName,
				DownloadUrl:   downloadURL,
				AssetSize:     assetSize,
				Sha256Url:     shaURL,
			})
		}
	}
	return results, nil
}

// DownloadAndInstallRelease downloads, SHA-256 verifies, extracts, and installs a release into runtime/<tag>/.
func DownloadAndInstallRelease(
	ctx context.Context,
	p *paths.Paths,
	rel UpstreamRelease,
	onProgress func(DownloadProgress),
) error {
	if !IsValidVersionTag(rel.TagName) || strings.TrimSpace(rel.DownloadUrl) == "" {
		return errors.New("无效的 Release 信息。")
	}

	tag := strings.TrimSpace(rel.TagName)
	runtimeDir := p.RuntimeDir()
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		return fmt.Errorf("下载或安装失败：%w", err)
	}

	zipPath := filepath.Join(runtimeDir, "_dl_"+tag+".zip")
	tmpDir := filepath.Join(runtimeDir, "_tmp_"+tag)
	destDir := filepath.Join(runtimeDir, tag)

	_ = os.Remove(zipPath)
	_ = os.RemoveAll(tmpDir)
	defer func() {
		_ = os.Remove(zipPath)
		_ = os.RemoveAll(tmpDir)
	}()

	emit := func(p DownloadProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	emit(DownloadProgress{
		Phase:      "downloading",
		Message:    "正在连接 GitHub 下载 " + rel.AssetName + "...",
		TotalBytes: rel.AssetSize,
	})

	if err := downloadFileWithProgress(ctx, rel.DownloadUrl, zipPath, rel.AssetSize, emit); err != nil {
		return fmt.Errorf("下载或安装失败：%w", err)
	}

	if rel.Sha256Url != "" {
		emit(DownloadProgress{
			Phase:   "verifying",
			Message: "正在校验 SHA-256...",
			Percent: 100,
		})
		shaText, err := downloadString(ctx, rel.Sha256Url)
		if err != nil {
			return fmt.Errorf("下载 SHA256SUMS.txt 失败：%w", err)
		}
		expectedHash := ParseSha256ForFile(shaText, rel.AssetName)
		if expectedHash == "" {
			return fmt.Errorf("SHA256SUMS.txt 中未找到 %s 的校验值。", rel.AssetName)
		}
		actualHash, err := computeFileSHA256(zipPath)
		if err != nil {
			return fmt.Errorf("计算 SHA-256 失败：%w", err)
		}
		if !strings.EqualFold(expectedHash, actualHash) {
			return errors.New("SHA-256 校验失败，已中止安装。")
		}
	}

	emit(DownloadProgress{
		Phase:   "extracting",
		Message: `正在解压到 runtime\` + tag + "...",
		Percent: 100,
	})
	if err := extractZipSafe(zipPath, tmpDir); err != nil {
		return fmt.Errorf("解压失败：%w", err)
	}

	extractedRoot := findScrcpyRoot(tmpDir)
	if extractedRoot == "" {
		return errors.New("压缩包内未找到 scrcpy.exe。")
	}

	if _, err := os.Stat(destDir); err == nil {
		if strings.EqualFold(tag, ActiveVersion(p)) {
			return errors.New("目标版本当前正在启用中，无法覆盖安装。")
		}
		if err := os.RemoveAll(destDir); err != nil {
			return fmt.Errorf("清理旧目录失败：%w", err)
		}
	}

	if err := os.Rename(extractedRoot, destDir); err != nil {
		return fmt.Errorf("安装目录移动失败：%w", err)
	}

	if ActiveVersion(p) == "" {
		SetActiveVersion(p, tag)
	}
	return nil
}

func downloadFileWithProgress(
	ctx context.Context,
	url string,
	destPath string,
	knownSize int64,
	emit func(DownloadProgress),
) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "scrcpy-gui")

	client := newHTTPClient(10 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	outFile, err := os.Create(destPath)
	if err != nil {
		return err
	}

	total := knownSize
	if resp.ContentLength > 0 {
		total = resp.ContentLength
	}

	buf := make([]byte, 32*1024)
	var received int64
	lastReport := time.Time{}

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := outFile.Write(buf[:n]); writeErr != nil {
				_ = outFile.Close()
				return writeErr
			}
			received += int64(n)
			if time.Since(lastReport) >= 120*time.Millisecond {
				lastReport = time.Now()
				mb := float64(received) / (1024.0 * 1024.0)
				if total > 0 {
					pct := int(min(100, (received*100)/total))
					totalMb := float64(total) / (1024.0 * 1024.0)
					emit(DownloadProgress{
						Phase:         "downloading",
						Message:       fmt.Sprintf("正在下载... %.1f / %.1f MB (%d%%)", mb, totalMb, pct),
						ReceivedBytes: received,
						TotalBytes:    total,
						Percent:       pct,
					})
				} else {
					emit(DownloadProgress{
						Phase:         "downloading",
						Message:       fmt.Sprintf("正在下载... %.1f MB", mb),
						ReceivedBytes: received,
					})
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = outFile.Close()
			return readErr
		}
	}

	return outFile.Close()
}

func downloadString(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "scrcpy-gui")

	client := newHTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ParseSha256ForFile parses the expected 64-hex SHA-256 digest for fileName from SHA256SUMS.txt.
func ParseSha256ForFile(shaText, fileName string) string {
	lines := strings.FieldsFunc(shaText, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		idx := strings.IndexAny(line, " \t")
		if idx <= 0 {
			continue
		}
		hash := strings.TrimSpace(line[:idx])
		name := strings.TrimLeft(strings.TrimSpace(line[idx+1:]), "*")
		if strings.EqualFold(name, fileName) && len(hash) == 64 {
			return hash
		}
	}
	return ""
}

func computeFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractZipSafe(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	cleanDest := filepath.Clean(destDir)
	if err := os.MkdirAll(cleanDest, 0o755); err != nil {
		return err
	}
	destPrefix := cleanDest + string(os.PathSeparator)

	for _, f := range r.File {
		targetPath := filepath.Clean(filepath.Join(cleanDest, f.Name))
		if targetPath != cleanDest && !strings.HasPrefix(targetPath, destPrefix) {
			return fmt.Errorf("unsafe zip entry path: %s", f.Name)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0o755); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return err
		}

		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode()&0o755|0o644)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func findScrcpyRoot(extractRoot string) string {
	if info, err := os.Stat(filepath.Join(extractRoot, "scrcpy.exe")); err == nil && !info.IsDir() {
		return extractRoot
	}
	entries, err := os.ReadDir(extractRoot)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		candidate := filepath.Join(extractRoot, e.Name())
		if info, err := os.Stat(filepath.Join(candidate, "scrcpy.exe")); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}
