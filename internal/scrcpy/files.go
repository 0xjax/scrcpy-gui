package scrcpy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

// PhoneFileCategory defines a curated preset of common Android storage directories.
type PhoneFileCategory struct {
	ID      string
	Label   string
	Dirs    []string
	PushDir string
}

// PhoneFileItem describes a regular file discovered in a phone storage folder.
type PhoneFileItem struct {
	Name        string
	Path        string
	Dir         string
	DirLabel    string
	Size        int64
	ModTime     string
	ModTimeUnix int64
	IsImage     bool
}

// PhoneFileCategories defines preset quick-access folders for high-frequency phone file retrieval.
var PhoneFileCategories = []PhoneFileCategory{
	{
		ID:      "all",
		Label:   "全部最近",
		Dirs:    []string{"/sdcard/Download", "/sdcard/Pictures/Screenshots", "/sdcard/DCIM/Screenshots", "/sdcard/DCIM/Camera", "/sdcard/Download/WeiXin", "/sdcard/Pictures/WeiXin", "/sdcard/Documents"},
		PushDir: "/sdcard/Download",
	},
	{
		ID:      "download",
		Label:   "下载",
		Dirs:    []string{"/sdcard/Download"},
		PushDir: "/sdcard/Download",
	},
	{
		ID:      "screenshots",
		Label:   "截屏",
		Dirs:    []string{"/sdcard/Pictures/Screenshots", "/sdcard/DCIM/Screenshots"},
		PushDir: "/sdcard/Pictures/Screenshots",
	},
	{
		ID:      "camera",
		Label:   "相册",
		Dirs:    []string{"/sdcard/DCIM/Camera"},
		PushDir: "/sdcard/DCIM/Camera",
	},
	{
		ID:      "weixin",
		Label:   "微信",
		Dirs:    []string{"/sdcard/Download/WeiXin", "/sdcard/Pictures/WeiXin"},
		PushDir: "/sdcard/Download/WeiXin",
	},
	{
		ID:      "documents",
		Label:   "文档",
		Dirs:    []string{"/sdcard/Documents"},
		PushDir: "/sdcard/Documents",
	},
}

// PhoneCategoryByID returns the matching preset category, defaulting to "all".
func PhoneCategoryByID(id string) PhoneFileCategory {
	clean := strings.ToLower(strings.TrimSpace(id))
	for _, cat := range PhoneFileCategories {
		if cat.ID == clean {
			return cat
		}
	}
	return PhoneFileCategories[0]
}

// IsPhoneImageExt reports whether name has a common image extension convertible to clipboard PNG.
func IsPhoneImageExt(name string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".png", ".jpg", ".jpeg", ".webp", ".bmp", ".gif":
		return true
	default:
		return false
	}
}

// FormatFileSize formats a byte count using compact human-readable units.
func FormatFileSize(size int64) string {
	if size < 0 {
		return "0 B"
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case size < kb:
		return fmt.Sprintf("%d B", size)
	case size < mb:
		return fmt.Sprintf("%.1f KB", float64(size)/float64(kb))
	case size < gb:
		return fmt.Sprintf("%.1f MB", float64(size)/float64(mb))
	default:
		return fmt.Sprintf("%.2f GB", float64(size)/float64(gb))
	}
}

// PhoneDirDisplayLabel maps a known Android storage directory to a concise Chinese label.
func PhoneDirDisplayLabel(dir string) string {
	clean := strings.TrimRight(strings.TrimSpace(dir), "/")
	switch clean {
	case "/sdcard/Download":
		return "下载"
	case "/sdcard/Pictures/Screenshots", "/sdcard/DCIM/Screenshots":
		return "截屏"
	case "/sdcard/DCIM/Camera":
		return "相册"
	case "/sdcard/Download/WeiXin", "/sdcard/Pictures/WeiXin":
		return "微信"
	case "/sdcard/Documents":
		return "文档"
	default:
		if idx := strings.LastIndexByte(clean, '/'); idx >= 0 && idx+1 < len(clean) {
			return clean[idx+1:]
		}
		return clean
	}
}

func isSafePhonePath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00'\"`$;|&<>") {
		return false
	}
	if trimmed != "/sdcard" && !strings.HasPrefix(trimmed, "/sdcard/") {
		return false
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func nextTokenSpan(s string, pos int) (tok string, start, end int, ok bool) {
	n := len(s)
	for pos < n && (s[pos] == ' ' || s[pos] == '\t') {
		pos++
	}
	if pos >= n {
		return "", 0, 0, false
	}
	start = pos
	for pos < n && s[pos] != ' ' && s[pos] != '\t' {
		pos++
	}
	return s[start:pos], start, pos, true
}

func parseLSFileLine(line string, now time.Time) (size int64, modTime string, modUnix int64, name string, ok bool) {
	if !strings.HasPrefix(line, "-") {
		return 0, "", 0, "", false
	}
	pos := 0
	var tok string
	for fieldIdx := range 5 {
		var tokOK bool
		tok, _, pos, tokOK = nextTokenSpan(line, pos)
		if !tokOK {
			return 0, "", 0, "", false
		}
		if fieldIdx == 4 {
			parsedSize, err := strconv.ParseInt(tok, 10, 64)
			if err != nil {
				return 0, "", 0, "", false
			}
			size = parsedSize
		}
	}
	dateTok, _, pos, okDate := nextTokenSpan(line, pos)
	if !okDate || len(dateTok) != 10 || dateTok[4] != '-' || dateTok[7] != '-' {
		return 0, "", 0, "", false
	}
	timeTok, _, pos, okTime := nextTokenSpan(line, pos)
	if !okTime || !strings.Contains(timeTok, ":") {
		return 0, "", 0, "", false
	}
	if pos >= len(line) {
		return 0, "", 0, "", false
	}
	// Advance exactly one space/tab separator after timeTok to preserve leading spaces in filenames if any,
	// though typically ls aligns with single space.
	if line[pos] == ' ' || line[pos] == '\t' {
		pos++
	}
	name = strings.TrimRight(line[pos:], "\r\n")
	if name == "" || strings.HasPrefix(name, ".") {
		return 0, "", 0, "", false
	}

	cleanTime := timeTok
	if dot := strings.IndexByte(cleanTime, '.'); dot >= 0 {
		cleanTime = cleanTime[:dot]
	}
	layout := "2006-01-02 15:04"
	if len(cleanTime) >= 8 {
		layout = "2006-01-02 15:04:05"
	}
	if tm, err := time.ParseInLocation(layout, dateTok+" "+cleanTime, time.Local); err == nil {
		modUnix = tm.Unix()
		if tm.Year() == now.Year() {
			modTime = tm.Format("01-02 15:04")
		} else {
			modTime = tm.Format("2006-01-02")
		}
	} else {
		modTime = dateTok
	}
	return size, modTime, modUnix, name, true
}

// ParsePhoneFilesOutput parses multi-directory `ls -lt` output prefixed with `---DIR:<path>---`.
func ParsePhoneFilesOutput(output string, limit int) []PhoneFileItem {
	now := time.Now()
	var items []PhoneFileItem
	seen := make(map[string]struct{})
	curDir := ""

	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "---DIR:") && strings.HasSuffix(trimmed, "---") {
			dir := strings.TrimSuffix(strings.TrimPrefix(trimmed, "---DIR:"), "---")
			curDir = strings.TrimRight(strings.TrimSpace(dir), "/")
			continue
		}
		if curDir == "" {
			continue
		}
		size, modStr, modUnix, name, ok := parseLSFileLine(rawLine, now)
		if !ok {
			continue
		}
		fullPath := curDir + "/" + name
		if _, dup := seen[fullPath]; dup {
			continue
		}
		seen[fullPath] = struct{}{}
		items = append(items, PhoneFileItem{
			Name:        name,
			Path:        fullPath,
			Dir:         curDir,
			DirLabel:    PhoneDirDisplayLabel(curDir),
			Size:        size,
			ModTime:     modStr,
			ModTimeUnix: modUnix,
			IsImage:     IsPhoneImageExt(name),
		})
	}

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].ModTimeUnix != items[j].ModTimeUnix {
			return items[i].ModTimeUnix > items[j].ModTimeUnix
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items
}

// ListPhoneFiles reads recent regular files across dirs on the device in a single read-only ADB shell call.
func ListPhoneFiles(ctx context.Context, p *paths.Paths, serial string, dirs []string, limit int) ([]PhoneFileItem, error) {
	var validDirs []string
	for _, d := range dirs {
		clean := strings.TrimRight(strings.TrimSpace(d), "/")
		if isSafePhonePath(clean) {
			validDirs = append(validDirs, "'"+clean+"'")
		}
	}
	if len(validDirs) == 0 {
		return nil, errors.New("未配置有效的手机目录。")
	}

	shellCmd := fmt.Sprintf(
		`for d in %s; do [ -d "$d" ] || continue; echo "---DIR:$d---"; ls -lt "$d" 2>/dev/null | head -n 65; done`,
		strings.Join(validDirs, " "),
	)
	res, err := runADBCommand(ctx, p, 6*time.Second, adbArgs(serial, "shell", shellCmd)...)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 && strings.TrimSpace(res.Output) == "" {
		return nil, errors.New("读取手机文件列表失败。")
	}
	return ParsePhoneFilesOutput(res.Output, limit), nil
}

// PullPhoneFile pulls a remote file under /sdcard/ to localDest using `adb pull`.
func PullPhoneFile(ctx context.Context, p *paths.Paths, serial, remotePath, localDest string) error {
	cleanRemote := strings.TrimSpace(remotePath)
	if !isSafePhonePath(cleanRemote) || cleanRemote == "/sdcard" {
		return errors.New("手机文件路径无效。")
	}
	cleanLocal := strings.TrimSpace(localDest)
	if cleanLocal == "" {
		return errors.New("本地保存路径不能为空。")
	}
	if err := os.MkdirAll(filepath.Dir(cleanLocal), 0o755); err != nil {
		return fmt.Errorf("创建本地目录失败：%w", err)
	}
	res, err := runADBCommand(ctx, p, 30*time.Second, adbArgs(serial, "pull", cleanRemote, cleanLocal)...)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		if msg := strings.TrimSpace(res.Output); msg != "" {
			return errors.New("拉取文件失败：" + msg)
		}
		return errors.New("拉取手机文件失败。")
	}
	if info, statErr := os.Stat(cleanLocal); statErr != nil || info.IsDir() {
		return errors.New("文件拉取未完成。")
	}
	return nil
}

// PushFileToPhone pushes a local regular file into remoteDir on the phone using `adb push`.
func PushFileToPhone(ctx context.Context, p *paths.Paths, serial, localPath, remoteDir string) (string, error) {
	cleanLocal := strings.TrimSpace(localPath)
	info, err := os.Stat(cleanLocal)
	if err != nil {
		return "", errors.New("找不到本地文件：" + filepath.Base(cleanLocal))
	}
	if info.IsDir() {
		return "", errors.New("暂不支持直接发送文件夹：" + filepath.Base(cleanLocal))
	}

	targetDir := strings.TrimRight(strings.TrimSpace(remoteDir), "/")
	if targetDir == "" {
		targetDir = "/sdcard/Download"
	}
	if !isSafePhonePath(targetDir) {
		return "", errors.New("手机目标目录无效。")
	}
	remoteTarget := targetDir + "/" + filepath.Base(cleanLocal)
	res, err := runADBCommand(ctx, p, 45*time.Second, adbArgs(serial, "push", cleanLocal, remoteTarget)...)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		if msg := strings.TrimSpace(res.Output); msg != "" {
			return "", errors.New("发送文件失败：" + msg)
		}
		return "", errors.New("发送文件到手机失败。")
	}
	return remoteTarget, nil
}

// ConvertImageBytesToPNG converts encoded JPEG/WEBP/BMP/GIF/PNG image bytes into PNG bytes for OS clipboard use.
func ConvertImageBytesToPNG(raw []byte) ([]byte, error) {
	if IsValidPNG(raw) {
		return raw, nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("无法解码该图片格式")
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
