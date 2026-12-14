package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

const defaultFooterTip = "左键启动 · 右键编辑/换图标 · 拖入图片可更换图标 · 关闭窗口最小化到托盘"

// AppCard pairs a persisted config entry with its decoded UI bitmap and fallback badge metadata.
type AppCard struct {
	Key        string
	Index      int
	Entry      config.AppEntry
	Bitmap     *ui.Bitmap
	HasIcon    bool
	BadgeText  string
	BadgeColor s.Color
	IsPortrait bool
}

// RuntimeRow represents a merged local and/or upstream scrcpy win64 version row.
type RuntimeRow struct {
	Tag         string
	IsInstalled bool
	IsActive    bool
	Release     *runtime.UpstreamRelease
}

type cachedBitmap struct {
	modTime int64
	size    int64
	bmp     *ui.Bitmap
}

// App owns the launcher state, reactive UI signals, tray, and scrcpy/ADB actions.
type App struct {
	mu                sync.Mutex
	paths             *paths.Paths
	cfg               *config.AppConfig
	win               *mygo.Window
	tray              *mygo.Tray
	uiCtx             *ui.Context
	quitting          atomic.Bool
	checkingDevice    atomic.Bool
	lastDeviceCheck   time.Time
	autoIconAttempted map[string]bool
	iconCache         map[string]cachedBitmap
	trayIconPNG       []byte

	disableNativeLaunch bool

	// Reactive UI signals (written only on the UI thread via post/handlers)
	cards            *ui.Signal[[]AppCard]
	device           *ui.Signal[scrcpy.DeviceStatus]
	activeVersion    *ui.Signal[string]
	footerTip        *ui.Signal[string]
	footerKind       *ui.Signal[string]
	refreshingDevice *ui.Signal[bool]

	showAdd          *ui.Signal[bool]
	editingCard      *ui.Signal[*AppCard]
	showSettings     *ui.Signal[bool]
	showRuntime      *ui.Signal[bool]
	upstreamReleases *ui.Signal[[]runtime.UpstreamRelease]
}

// New initializes the Native UI application state from paths and persisted config.
func New(p *paths.Paths, cfg *config.AppConfig, trayIconPNG []byte) *App {
	if cfg == nil {
		cfg = config.CreateDefault()
	}
	a := &App{
		paths:             p,
		cfg:               cfg,
		autoIconAttempted: make(map[string]bool),
		iconCache:         make(map[string]cachedBitmap),
		trayIconPNG:       trayIconPNG,
		cards:             ui.NewSignalFunc([]AppCard(nil), nil),
		device:            ui.NewSignal(scrcpy.DeviceStatus{State: scrcpy.StateDisconnected, Text: "正在检测设备..."}),
		activeVersion:     ui.NewSignal(runtime.ActiveVersion(p)),
		footerTip:         ui.NewSignal(defaultFooterTip),
		footerKind:        ui.NewSignal(""),
		refreshingDevice:  ui.NewSignal(false),
		showAdd:           ui.NewSignal(false),
		editingCard:       ui.NewSignal[*AppCard](nil),
		showSettings:      ui.NewSignal(false),
		showRuntime:       ui.NewSignal(false),
		upstreamReleases:  ui.NewSignalFunc([]runtime.UpstreamRelease(nil), nil),
	}
	a.mu.Lock()
	initial := a.rebuildCardsLocked()
	a.mu.Unlock()
	a.cards.Set(initial)
	return a
}

func (a *App) post(fn func()) {
	a.mu.Lock()
	c := a.uiCtx
	a.mu.Unlock()
	if c != nil {
		c.Post(fn)
		return
	}
	fn()
}

func (a *App) setFooter(kind, text string) {
	a.post(func() {
		a.footerKind.Set(kind)
		a.footerTip.Set(text)
	})
}

func (a *App) syncCardsOnMain() {
	a.mu.Lock()
	cards := a.rebuildCardsLocked()
	ver := runtime.ActiveVersion(a.paths)
	a.mu.Unlock()

	a.post(func() {
		a.cards.Set(cards)
		a.activeVersion.Set(ver)
	})
}

func (a *App) rebuildCardsLocked() []AppCard {
	out := make([]AppCard, 0, len(a.cfg.Apps))
	counts := make(map[string]int, len(a.cfg.Apps))

	for i, entry := range a.cfg.Apps {
		pkg := strings.TrimSpace(entry.Package)
		n := counts[pkg]
		counts[pkg] = n + 1
		key := fmt.Sprintf("%s#%d", pkg, n)

		label := strings.TrimSpace(entry.Name)
		if label == "" {
			label = pkg
		}
		badgeKey := pkg
		if badgeKey == "" {
			badgeKey = entry.Name
		}

		iconPath := scrcpy.ResolveIconPath(a.paths, entry)
		bmp := a.loadBitmapCachedLocked(iconPath)

		out = append(out, AppCard{
			Key:        key,
			Index:      i,
			Entry:      entry,
			Bitmap:     bmp,
			HasIcon:    iconPath != "",
			BadgeText:  scrcpy.GetBadgeText(label),
			BadgeColor: s.Hex(scrcpy.GetBadgeColor(badgeKey)),
			IsPortrait: scrcpy.IsPortraitDisplay(entry.Display),
		})
	}
	return out
}

func (a *App) loadBitmapCachedLocked(iconPath string) *ui.Bitmap {
	if iconPath == "" {
		return nil
	}
	info, err := os.Stat(iconPath)
	if err != nil || info.IsDir() {
		return nil
	}
	modTime := info.ModTime().UnixNano()
	size := info.Size()
	if cached, ok := a.iconCache[iconPath]; ok && cached.modTime == modTime && cached.size == size {
		return cached.bmp
	}

	raw, err := os.ReadFile(iconPath)
	if err != nil || len(raw) == 0 {
		return nil
	}
	bmp, err := ui.DecodeBitmapScaled(raw, 128)
	if err != nil {
		return nil
	}
	a.iconCache[iconPath] = cachedBitmap{
		modTime: modTime,
		size:    size,
		bmp:     bmp,
	}
	return bmp
}

// RefreshDeviceAsync polls `adb devices -l` off the main thread unless throttled.
func (a *App) RefreshDeviceAsync(force bool) {
	a.mu.Lock()
	recent := !force && !a.lastDeviceCheck.IsZero() && time.Since(a.lastDeviceCheck) < 2*time.Second
	a.mu.Unlock()
	if recent {
		return
	}
	if !a.checkingDevice.CompareAndSwap(false, true) {
		return
	}

	a.mu.Lock()
	a.lastDeviceCheck = time.Now()
	a.mu.Unlock()
	a.post(func() { a.refreshingDevice.Set(true) })

	go func() {
		defer a.checkingDevice.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		st := scrcpy.QueryDeviceStatus(ctx, a.paths)
		a.post(func() {
			a.device.Set(st)
			a.refreshingDevice.Set(false)
		})
		if st.State == scrcpy.StateConnected {
			a.fetchMissingIconsAsync(nil, false)
		}
	}()
}

// LaunchApp launches app at index in a new scrcpy virtual display window.
func (a *App) LaunchApp(index int, forceNoAudio bool) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	appEntry := a.cfg.Apps[index]
	defaults := a.cfg.Defaults
	a.mu.Unlock()

	args := scrcpy.BuildAppArgs(defaults, appEntry, forceNoAudio)
	label := strings.TrimSpace(appEntry.Name)
	if label == "" {
		label = appEntry.Package
	}
	a.launchWithArgs(args, label)
}

// LaunchMainDisplay mirrors the phone's primary display.
func (a *App) LaunchMainDisplay() {
	a.mu.Lock()
	defaults := a.cfg.Defaults
	a.mu.Unlock()

	a.launchWithArgs(scrcpy.BuildMirrorArgs(defaults), "手机主屏")
}

func (a *App) launchWithArgs(args []string, label string) {
	a.mu.Lock()
	afterLaunch := a.cfg.Defaults.AfterLaunch
	closeToTray := a.cfg.Defaults.CloseToTray
	win := a.win
	tray := a.tray
	disableLaunch := a.disableNativeLaunch
	a.mu.Unlock()

	a.setFooter("info", "已启动 "+label)
	if disableLaunch {
		return
	}

	exitAfterLaunch := afterLaunch == "exit"
	var failed atomic.Bool

	scrcpy.LaunchScrcpy(a.paths, args, label, func(errMsg string) {
		failed.Store(true)
		if tray != nil {
			tray.SetVisible(true)
		}
		a.ShowAndFocus()
		a.setFooter("error", label+" 启动失败")
		a.RefreshDeviceAsync(true)
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  win,
			Type:    mygo.MessageWarning,
			Title:   "scrcpy 启动失败 - " + label,
			Message: label + " 启动失败",
			Detail:  errMsg,
			Buttons: []string{"确定"},
		})
	})

	if exitAfterLaunch {
		if win != nil {
			win.Hide()
		}
		if tray != nil {
			tray.SetVisible(false)
		}
		go func() {
			time.Sleep(2500 * time.Millisecond)
			if !failed.Load() && !a.quitting.Load() {
				a.quitting.Store(true)
				mygo.App.Quit()
			}
		}()
		return
	}

	if afterLaunch == "minimize" && win != nil && win.IsVisible() {
		if closeToTray && tray != nil {
			win.Hide()
		} else {
			win.Minimize()
		}
	}
}

// AddApp adds a new app entry, saves config, updates UI, and syncs its icon via ADB.
func (a *App) AddApp(name, pkg string) error {
	cleanPkg := strings.TrimSpace(pkg)
	if cleanPkg == "" {
		return errors.New("应用包名不能为空。")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = cleanPkg
	}

	a.mu.Lock()
	a.cfg.Apps = append(a.cfg.Apps, config.AppEntry{
		Name:    cleanName,
		Package: cleanPkg,
	})
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.syncCardsOnMain()
	a.setFooter("success", "已添加 "+cleanName+"，正在同步图标...")
	go a.fetchMissingIconsAsync([]string{cleanPkg}, true)
	return nil
}

// UpdateApp updates the app entry at index and persists data/apps.json.
func (a *App) UpdateApp(index int, name, pkg, display string, noAudio bool, extraArgs string) error {
	cleanPkg := strings.TrimSpace(pkg)
	if cleanPkg == "" {
		return errors.New("应用包名不能为空。")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = cleanPkg
	}
	cleanDisp := strings.TrimSpace(display)
	if cleanDisp == "跟随全局默认" {
		cleanDisp = ""
	}

	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return errors.New("无效的应用索引。")
	}
	entry := &a.cfg.Apps[index]
	entry.Name = cleanName
	entry.Package = cleanPkg
	entry.Display = cleanDisp
	entry.NoAudio = noAudio
	entry.ExtraArgs = strings.TrimSpace(extraArgs)

	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.syncCardsOnMain()
	a.setFooter("success", "已保存 "+cleanName)
	return nil
}

// DeleteApp removes the app entry at index and persists data/apps.json.
func (a *App) DeleteApp(index int) error {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return errors.New("无效的应用索引。")
	}
	name := a.cfg.Apps[index].Name
	if name == "" {
		name = a.cfg.Apps[index].Package
	}
	a.cfg.Apps = slices.Delete(a.cfg.Apps, index, index+1)
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.syncCardsOnMain()
	a.setFooter("info", "已删除 "+name)
	return nil
}

// MoveApp moves the card at index by delta (-1 or +1) and persists data/apps.json.
func (a *App) MoveApp(index, delta int) error {
	a.mu.Lock()
	target := index + delta
	if index < 0 || index >= len(a.cfg.Apps) || target < 0 || target >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return nil
	}
	a.cfg.Apps[index], a.cfg.Apps[target] = a.cfg.Apps[target], a.cfg.Apps[index]
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.syncCardsOnMain()
	return nil
}

// FetchAppIconAsync clears any custom icon override for index and fetches from phone via ADB.
func (a *App) FetchAppIconAsync(index int) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	entry := &a.cfg.Apps[index]
	if entry.Icon != "" {
		entry.Icon = ""
		_ = config.Save(a.paths, a.cfg)
	}
	pkg := strings.TrimSpace(entry.Package)
	name := strings.TrimSpace(entry.Name)
	if name == "" {
		name = pkg
	}
	a.mu.Unlock()

	a.setFooter("info", "正在从手机获取图标："+name+"...")
	go a.fetchMissingIconsAsync([]string{pkg}, true)
}

// PickAppIconAsync opens a native file picker on a background goroutine to set a custom card icon.
func (a *App) PickAppIconAsync(index int) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	appEntry := a.cfg.Apps[index]
	win := a.win
	a.mu.Unlock()

	titleName := strings.TrimSpace(appEntry.Name)
	if titleName == "" {
		titleName = appEntry.Package
	}

	go func() {
		selected, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win,
			Title:  "选择应用图标 - " + titleName,
			Filters: []mygo.FileFilter{
				{Name: "图片或图标", Extensions: []string{"png", "jpg", "jpeg", "bmp", "webp"}},
			},
		})
		if err != nil || len(selected) == 0 || selected[0] == "" {
			return
		}
		a.assignCustomIcon(index, appEntry, selected[0])
	}()
}

// HandleCardFileDrop validates dropped OS file paths and assigns the first supported image as card icon.
func (a *App) HandleCardFileDrop(index int, files []string) {
	if len(files) == 0 {
		return
	}
	var imgPath string
	for _, f := range files {
		if scrcpy.IsSupportedImageExt(f) {
			imgPath = f
			break
		}
	}
	if imgPath == "" {
		return
	}

	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	appEntry := a.cfg.Apps[index]
	a.mu.Unlock()

	a.assignCustomIcon(index, appEntry, imgPath)
}

func (a *App) assignCustomIcon(index int, appEntry config.AppEntry, sourceFile string) {
	storedName, err := scrcpy.SaveCustomIconFromFile(a.paths, appEntry, sourceFile)
	if err != nil {
		a.setFooter("error", err.Error())
		return
	}

	titleName := strings.TrimSpace(appEntry.Name)
	if titleName == "" {
		titleName = appEntry.Package
	}

	a.mu.Lock()
	if index >= 0 && index < len(a.cfg.Apps) {
		a.cfg.Apps[index].Icon = storedName
		_ = config.Save(a.paths, a.cfg)
	}
	a.mu.Unlock()

	a.syncCardsOnMain()
	a.setFooter("success", "已更新图标："+titleName)
}

// ResetAppIcon removes the cached/custom icon inside data/icons and reverts to the monogram badge.
func (a *App) ResetAppIcon(index int) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	appEntry := a.cfg.Apps[index]
	a.mu.Unlock()

	scrcpy.ResetAppIcon(a.paths, appEntry)

	titleName := strings.TrimSpace(appEntry.Name)
	if titleName == "" {
		titleName = appEntry.Package
	}

	a.mu.Lock()
	if index >= 0 && index < len(a.cfg.Apps) {
		pkg := strings.TrimSpace(a.cfg.Apps[index].Package)
		if pkg != "" {
			a.autoIconAttempted[strings.ToLower(pkg)] = true
		}
		a.cfg.Apps[index].Icon = ""
		_ = config.Save(a.paths, a.cfg)
	}
	a.mu.Unlock()

	a.syncCardsOnMain()
	a.setFooter("info", "已恢复默认徽章："+titleName)
}

// SaveSettings persists defaults and updates MyGo appearance preference.
func (a *App) SaveSettings(defaults config.DefaultsConfig) error {
	a.mu.Lock()
	a.cfg.Defaults = defaults
	config.Normalize(a.cfg)
	themeSource := ToThemeSource(a.cfg.Defaults.Theme)
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	if mygo.App.IsReady() {
		mygo.Theme.SetSource(themeSource)
	}
	a.setFooter("success", "全局设置已保存")
	return nil
}

// BuildRuntimeRows merges installed runtime versions and fetched GitHub releases sorted newest-first.
func (a *App) BuildRuntimeRows(upstream []runtime.UpstreamRelease) []RuntimeRow {
	active := runtime.ActiveVersion(a.paths)
	installed := runtime.ListInstalledVersions(a.paths)
	installedSet := make(map[string]bool, len(installed))
	byTag := make(map[string]*RuntimeRow, len(installed)+len(upstream))

	for _, tag := range installed {
		key := strings.ToLower(tag)
		installedSet[key] = true
		byTag[key] = &RuntimeRow{
			Tag:         tag,
			IsInstalled: true,
			IsActive:    strings.EqualFold(tag, active),
		}
	}

	for i := range upstream {
		rel := upstream[i]
		key := strings.ToLower(rel.TagName)
		if existing, ok := byTag[key]; ok {
			relCopy := rel
			existing.Release = &relCopy
		} else {
			relCopy := rel
			byTag[key] = &RuntimeRow{
				Tag:         rel.TagName,
				IsInstalled: installedSet[key],
				IsActive:    strings.EqualFold(rel.TagName, active),
				Release:     &relCopy,
			}
		}
	}

	rows := make([]RuntimeRow, 0, len(byTag))
	for _, r := range byTag {
		rows = append(rows, *r)
	}
	slices.SortFunc(rows, func(x, y RuntimeRow) int {
		return runtime.CompareVersionTagsDesc(x.Tag, y.Tag)
	})
	return rows
}

// SetActiveRuntimeVersion writes runtime/active.txt and updates UI + footer.
func (a *App) SetActiveRuntimeVersion(tag string) error {
	if !runtime.SetActiveVersion(a.paths, tag) {
		return errors.New(`切换失败，请确认 runtime\` + tag + `\scrcpy.exe 存在。`)
	}
	clean := strings.TrimSpace(tag)
	a.post(func() { a.activeVersion.Set(clean) })
	a.setFooter("success", "已切换上游版本为 "+clean)
	a.RefreshDeviceAsync(true)
	return nil
}

// DeleteRuntimeVersion deletes a non-active runtime/<tag> directory.
func (a *App) DeleteRuntimeVersion(tag string) error {
	if err := runtime.DeleteInstalledVersion(a.paths, tag); err != nil {
		return err
	}
	a.setFooter("info", "已删除本地版本 "+strings.TrimSpace(tag))
	return nil
}

// OpenRootDir opens the launcher root folder in Explorer.
func (a *App) OpenRootDir() {
	if err := mygo.Shell.OpenPath(a.paths.RootDir()); err != nil {
		a.setFooter("error", "打开目录失败："+err.Error())
	}
}

// OpenRuntimeDir ensures runtime/ exists and opens it in Explorer.
func (a *App) OpenRuntimeDir() {
	dir := a.paths.RuntimeDir()
	_ = os.MkdirAll(dir, 0o755)
	if err := mygo.Shell.OpenPath(dir); err != nil {
		a.setFooter("error", "打开 runtime 目录失败："+err.Error())
	}
}

// OpenExternalURL opens a validated http/https URL in the system browser.
func (a *App) OpenExternalURL(rawURL string) {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(trimmed, "https://") && !strings.HasPrefix(trimmed, "http://") {
		return
	}
	_ = mygo.Shell.OpenExternal(trimmed)
}

func (a *App) fetchMissingIconsAsync(explicitPkgs []string, forceRefetch bool) {
	var toFetch []string
	dedup := make(map[string]struct{})

	a.mu.Lock()
	if len(explicitPkgs) > 0 {
		for _, raw := range explicitPkgs {
			pkg := strings.TrimSpace(raw)
			if !scrcpy.IsValidPackageName(pkg) {
				continue
			}
			key := strings.ToLower(pkg)
			if _, ok := dedup[key]; !ok {
				dedup[key] = struct{}{}
				toFetch = append(toFetch, pkg)
			}
		}
	} else {
		for _, entry := range a.cfg.Apps {
			if scrcpy.ResolveIconPath(a.paths, entry) != "" {
				continue
			}
			pkg := strings.TrimSpace(entry.Package)
			if !scrcpy.IsValidPackageName(pkg) {
				continue
			}
			key := strings.ToLower(pkg)
			if !forceRefetch && a.autoIconAttempted[key] {
				continue
			}
			if _, ok := dedup[key]; !ok {
				dedup[key] = struct{}{}
				toFetch = append(toFetch, pkg)
				if !forceRefetch {
					a.autoIconAttempted[key] = true
				}
			}
		}
	}
	a.mu.Unlock()

	if len(toFetch) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	saved, err := scrcpy.FetchAppIcons(ctx, a.paths, toFetch)
	if saved > 0 {
		a.mu.Lock()
		if forceRefetch {
			changed := false
			for i := range a.cfg.Apps {
				key := strings.ToLower(strings.TrimSpace(a.cfg.Apps[i].Package))
				if _, ok := dedup[key]; ok && a.cfg.Apps[i].Icon != "" {
					a.cfg.Apps[i].Icon = ""
					changed = true
				}
			}
			if changed {
				_ = config.Save(a.paths, a.cfg)
			}
		}
		a.mu.Unlock()

		a.syncCardsOnMain()
		a.setFooter("success", fmt.Sprintf("已从手机同步 %d 个应用图标", saved))
		return
	}

	if forceRefetch {
		if err != nil {
			a.setFooter("error", "获取图标失败："+err.Error())
		} else {
			a.setFooter("error", "未能从手机获取到图标")
		}
	}
}
