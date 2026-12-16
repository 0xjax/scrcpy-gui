package paths

import (
	"os"
	"path/filepath"
	"strings"
)

// Paths resolves portable application, config, icon, and runtime directories.
type Paths struct {
	rootDir string
	dataDir string
}

// Resolve determines the launcher's root directory from environment, executable location, or cwd.
func Resolve() *Paths {
	root := resolveRootDir()
	return NewForRoot(root)
}

// NewForRoot constructs Paths rooted at the given directory.
func NewForRoot(rootDir string) *Paths {
	root := strings.TrimRight(filepath.Clean(rootDir), `\/`)
	if root == "" {
		root = "."
	}

	candidateData := filepath.Join(root, "data")
	legacyCfg := filepath.Join(root, "apps.json")
	runtimeRoot := filepath.Join(root, "runtime")

	dataDir := candidateData
	if !fileExists(filepath.Join(candidateData, "apps.json")) &&
		fileExists(legacyCfg) &&
		!dirExists(runtimeRoot) {
		dataDir = root
	}

	return &Paths{
		rootDir: root,
		dataDir: dataDir,
	}
}

func resolveRootDir() string {
	if envRoot := strings.TrimSpace(os.Getenv("SCRCPY_GUI_ROOT")); envRoot != "" {
		return filepath.Clean(envRoot)
	}

	exeDir := ""
	if exePath, err := os.Executable(); err == nil && exePath != "" {
		exeDir = filepath.Dir(exePath)
		if hasMarker(exeDir) {
			return exeDir
		}
	}

	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		if hasMarker(cwd) || fileExists(filepath.Join(cwd, "go.mod")) {
			return cwd
		}
	}

	if exeDir != "" {
		cur := exeDir
		for range 4 {
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
			if hasMarker(cur) {
				return cur
			}
		}
		return exeDir
	}

	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		return cwd
	}
	return "."
}

func hasMarker(dir string) bool {
	return fileExists(filepath.Join(dir, "data", "apps.json")) || dirExists(filepath.Join(dir, "runtime"))
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isSafeTag(tag string) bool {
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

func (p *Paths) RootDir() string           { return p.rootDir }
func (p *Paths) DataDir() string           { return p.dataDir }
func (p *Paths) IconsDir() string          { return filepath.Join(p.dataDir, "icons") }
func (p *Paths) CacheDir() string          { return filepath.Join(p.dataDir, "cache") }
func (p *Paths) CacheIconsDir() string       { return filepath.Join(p.CacheDir(), "icons") }
func (p *Paths) CacheWindowIconsDir() string { return filepath.Join(p.CacheDir(), "window-icons") }
func (p *Paths) AppCatalogCachePath() string { return filepath.Join(p.CacheDir(), "catalog.json") }
func (p *Paths) OrientationCachePath() string { return filepath.Join(p.CacheDir(), "orientation.json") }
func (p *Paths) ConfigPath() string        { return filepath.Join(p.dataDir, "apps.json") }
func (p *Paths) RuntimeDir() string        { return filepath.Join(p.rootDir, "runtime") }
func (p *Paths) ActiveRuntimeFile() string { return filepath.Join(p.RuntimeDir(), "active.txt") }

// ActiveVersion returns the active scrcpy version tag from runtime/active.txt, or the first installed version.
func (p *Paths) ActiveVersion(listInstalled func() []string) string {
	if raw, err := os.ReadFile(p.ActiveRuntimeFile()); err == nil {
		ver := strings.TrimSpace(string(raw))
		if isSafeTag(ver) && fileExists(filepath.Join(p.RuntimeDir(), ver, "scrcpy.exe")) {
			return ver
		}
	}
	if listInstalled != nil {
		installed := listInstalled()
		if len(installed) > 0 {
			return installed[0]
		}
	}
	return ""
}

// ScrcpyDir resolves the directory containing the active scrcpy.exe and adb.exe.
func (p *Paths) ScrcpyDir(listInstalled func() []string) string {
	if active := p.ActiveVersion(listInstalled); active != "" {
		return filepath.Join(p.RuntimeDir(), active)
	}
	if fileExists(filepath.Join(p.rootDir, "scrcpy.exe")) {
		return p.rootDir
	}
	parentDir := filepath.Dir(p.rootDir)
	if fileExists(filepath.Join(parentDir, "scrcpy.exe")) {
		return parentDir
	}
	return p.rootDir
}

// ScrcpyExe returns the path to scrcpy.exe for the active runtime.
func (p *Paths) ScrcpyExe(listInstalled func() []string) string {
	return filepath.Join(p.ScrcpyDir(listInstalled), "scrcpy.exe")
}

// AdbExe returns the path to adb.exe for the active runtime.
func (p *Paths) AdbExe(listInstalled func() []string) string {
	return filepath.Join(p.ScrcpyDir(listInstalled), "adb.exe")
}
