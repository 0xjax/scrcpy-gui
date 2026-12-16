package scrcpy

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/config"
)

// WindowAdjustOptions configures post-launch OS window placement, identity, icon, and title bar styling for scrcpy.
type WindowAdjustOptions struct {
	TitleBarTheme   string
	LauncherTheme   string
	TargetWidth     int
	TargetHeight    int
	Fullscreen      bool
	Borderless      bool
	ExistingWindows []ScreenRect
	IconDir         string
	AppUserModelID  string
}

// WindowTarget identifies a managed scrcpy window by HWND and/or PID.
type WindowTarget struct {
	HWND uintptr
	PID  int
}

// TileWindowInput describes the visible dimensions of a window participating in side-by-side tiling.
type TileWindowInput struct {
	Width  int
	Height int
}

// ScreenRect represents an integer screen-coordinate rectangle in physical pixels.
type ScreenRect struct {
	Left   int
	Top    int
	Right  int
	Bottom int
}

func resolveFollowTheme(launcherTheme string, osDark bool) string {
	switch strings.ToLower(strings.TrimSpace(launcherTheme)) {
	case "dark":
		return "dark"
	case "light":
		return "light"
	default:
		if osDark {
			return "dark"
		}
		return "light"
	}
}

// ResolveTitleBarTheme resolves a configured title bar preference ("auto", "dark", "light", "follow", "system")
// into a concrete mode ("auto", "dark", "light", or "system").
func ResolveTitleBarTheme(pref, launcherTheme string, osDark bool) string {
	switch strings.ToLower(strings.TrimSpace(pref)) {
	case "dark":
		return "dark"
	case "light":
		return "light"
	case "system":
		return "system"
	case "follow":
		return resolveFollowTheme(launcherTheme, osDark)
	default:
		return "auto"
	}
}

func rgbToColorRef(r, g, b uint8) uint32 {
	return uint32(r) | uint32(g)<<8 | uint32(b)<<16
}

func titleBarPalette(resolved string) (caption, text, border uint32, darkMode bool, apply bool) {
	switch resolved {
	case "dark":
		return rgbToColorRef(0x18, 0x18, 0x1B),
			rgbToColorRef(0xF4, 0xF4, 0xF5),
			rgbToColorRef(0x27, 0x27, 0x2A),
			true,
			true
	case "light":
		return rgbToColorRef(0xF3, 0xF4, 0xF6),
			rgbToColorRef(0x0F, 0x17, 0x2A),
			rgbToColorRef(0xD4, 0xD4, 0xD8),
			false,
			true
	default:
		return 0, 0, 0, false, false
	}
}

// ComputeAdjustedWindowRect computes outer SetWindowPos coordinates so the visible window frame
// (excluding invisible DWM resize borders) is centered inside work without clipping chrome off-screen.
func ComputeAdjustedWindowRect(
	work ScreenRect,
	targetClientW, targetClientH int,
	ncLeft, ncTop, ncRight, ncBottom int,
	invisLeft, invisTop, invisRight, invisBottom int,
) (winX, winY, outerW, outerH, clientW, clientH int, ok bool) {
	workW := work.Right - work.Left
	workH := work.Bottom - work.Top
	if workW <= 0 || workH <= 0 || targetClientW <= 0 || targetClientH <= 0 {
		return 0, 0, 0, 0, 0, 0, false
	}

	visL := max(0, ncLeft-invisLeft)
	visT := max(0, ncTop-invisTop)
	visR := max(0, ncRight-invisRight)
	visB := max(0, ncBottom-invisBottom)

	maxClientW := workW - visL - visR
	maxClientH := workH - visT - visB
	if maxClientW <= 0 || maxClientH <= 0 {
		return 0, 0, 0, 0, 0, 0, false
	}

	clientW, clientH = targetClientW, targetClientH
	if clientW > maxClientW || clientH > maxClientH {
		ratio := min(float64(maxClientW)/float64(clientW), float64(maxClientH)/float64(clientH))
		clientW = min(maxClientW, max(160, int(math.Floor(float64(clientW)*ratio))&^7))
		clientH = min(maxClientH, max(160, int(math.Floor(float64(clientH)*ratio))&^7))
	}

	outerW = clientW + ncLeft + ncRight
	outerH = clientH + ncTop + ncBottom
	visW := clientW + visL + visR
	visH := clientH + visT + visB

	visLeft := max(work.Left, work.Left+(workW-visW)/2)
	visTop := max(work.Top, work.Top+(workH-visH)/2)
	winX = visLeft - invisLeft
	winY = visTop - invisTop
	return winX, winY, outerW, outerH, clientW, clientH, true
}

// ComputeStaggeredWindowRect places a newly launched scrcpy window beside already open windows
// on work when horizontal room allows, falling back to a bounded cascade offset.
func ComputeStaggeredWindowRect(
	work ScreenRect,
	targetClientW, targetClientH int,
	ncLeft, ncTop, ncRight, ncBottom int,
	invisLeft, invisTop, invisRight, invisBottom int,
	existing []ScreenRect,
) (winX, winY, outerW, outerH, clientW, clientH int, ok bool) {
	winX, winY, outerW, outerH, clientW, clientH, ok = ComputeAdjustedWindowRect(
		work, targetClientW, targetClientH,
		ncLeft, ncTop, ncRight, ncBottom,
		invisLeft, invisTop, invisRight, invisBottom,
	)
	if !ok || len(existing) == 0 {
		return winX, winY, outerW, outerH, clientW, clientH, ok
	}

	visL := max(0, ncLeft-invisLeft)
	visT := max(0, ncTop-invisTop)
	visR := max(0, ncRight-invisRight)
	visB := max(0, ncBottom-invisBottom)
	visW := clientW + visL + visR
	visH := clientH + visT + visB

	var overlapping []ScreenRect
	for _, er := range existing {
		if er.Right > work.Left && er.Left < work.Right && er.Bottom > work.Top && er.Top < work.Bottom {
			overlapping = append(overlapping, er)
		}
	}
	if len(overlapping) == 0 {
		return winX, winY, outerW, outerH, clientW, clientH, true
	}

	minLeft := overlapping[0].Left
	maxRight := overlapping[0].Right
	for _, er := range overlapping[1:] {
		if er.Left < minLeft {
			minLeft = er.Left
		}
		if er.Right > maxRight {
			maxRight = er.Right
		}
	}

	const gap = 12
	visLeft := winX + invisLeft
	visTop := winY + invisTop
	maxVisX := max(work.Left, work.Right-visW)
	maxVisY := max(work.Top, work.Bottom-visH)

	switch {
	case maxRight+gap+visW <= work.Right:
		visLeft = maxRight + gap
	case minLeft-gap-visW >= work.Left:
		visLeft = minLeft - gap - visW
	default:
		n := len(overlapping)
		visLeft += 36 * n
		if slackX := maxVisX - work.Left; slackX > 0 && visLeft > maxVisX {
			visLeft = work.Left + ((visLeft - work.Left) % (slackX + 1))
		}
		visTop += 28 * n
		if slackY := maxVisY - work.Top; slackY > 0 && visTop > maxVisY {
			visTop = work.Top + ((visTop - work.Top) % (slackY + 1))
		}
	}

	visLeft = max(work.Left, min(visLeft, maxVisX))
	visTop = max(work.Top, min(visTop, maxVisY))
	return visLeft - invisLeft, visTop - invisTop, outerW, outerH, clientW, clientH, true
}

// ComputeTiledWindowRects arranges visible window rectangles horizontally side-by-side inside work,
// distributing width proportionally by aspect ratio and centering the resulting row.
func ComputeTiledWindowRects(work ScreenRect, items []TileWindowInput, gap int) []ScreenRect {
	n := len(items)
	workW := work.Right - work.Left
	workH := work.Bottom - work.Top
	if n == 0 || workW <= 0 || workH <= 0 {
		return nil
	}
	if gap < 0 {
		gap = 0
	}

	weights := make([]float64, n)
	dims := make([]TileWindowInput, n)
	totalWeight := 0.0
	for i, it := range items {
		w, h := it.Width, it.Height
		if w <= 0 || h <= 0 {
			w, h = 900, 1200
		}
		dims[i] = TileWindowInput{Width: w, Height: h}
		ar := float64(w) / float64(h)
		weight := min(2.2, max(0.45, ar))
		weights[i] = weight
		totalWeight += weight
	}

	totalGaps := gap * (n - 1)
	availW := max(n, workW-totalGaps)
	minSlotW := min(160, max(1, availW/n))
	widths := make([]int, n)
	heights := make([]int, n)
	totalGroupW := 0

	for i := range n {
		slotW := int(math.Floor(float64(availW) * weights[i] / totalWeight))
		slotW = max(minSlotW, min(availW, slotW))
		scale := min(float64(slotW)/float64(dims[i].Width), float64(workH)/float64(dims[i].Height))
		tw := max(1, int(math.Floor(float64(dims[i].Width)*scale)))
		th := max(1, int(math.Floor(float64(dims[i].Height)*scale)))
		if tw > slotW {
			tw = slotW
		}
		if th > workH {
			th = workH
		}
		widths[i] = tw
		heights[i] = th
		totalGroupW += tw
	}
	totalGroupW += totalGaps

	// Keep the combined tiled group inside workW if rounding overshot slightly.
	if totalGroupW > workW && totalGroupW > totalGaps {
		shrink := float64(max(1, workW-totalGaps)) / float64(totalGroupW-totalGaps)
		totalGroupW = totalGaps
		for i := range n {
			widths[i] = max(1, int(math.Floor(float64(widths[i])*shrink)))
			heights[i] = max(1, int(math.Floor(float64(heights[i])*shrink)))
			totalGroupW += widths[i]
		}
	}

	curX := work.Left + max(0, (workW-totalGroupW)/2)
	out := make([]ScreenRect, n)
	for i := range n {
		top := work.Top + max(0, (workH-heights[i])/2)
		out[i] = ScreenRect{
			Left:   curX,
			Top:    top,
			Right:  min(work.Right, curX+widths[i]),
			Bottom: min(work.Bottom, top+heights[i]),
		}
		curX += widths[i] + gap
	}
	return out
}

// BuildAppWindowOptions derives post-launch window placement and DWM title bar options for an app launch.
func BuildAppWindowOptions(d config.DefaultsConfig, app config.AppEntry) WindowAdjustOptions {
	return buildWindowOptionsForDisplay(d, BuildAppUserModelID(app.Package, false), app.Display, SplitArgs(app.ExtraArgs))
}

func buildWindowOptionsForDisplay(d config.DefaultsConfig, appUserModelID, rawDisplay string, extra []string) WindowAdjustOptions {
	fullscreen := hasArgFlag(extra, "-f", "--fullscreen")
	borderless := hasArgFlag(extra, "--window-borderless")
	hasManualGeom := hasArgFlag(extra, "--window-x", "--window-y", "--window-width", "--window-height")

	opts := WindowAdjustOptions{
		TitleBarTheme:  d.TitleBarTheme,
		LauncherTheme:  d.Theme,
		Fullscreen:     fullscreen,
		Borderless:     borderless,
		AppUserModelID: appUserModelID,
	}

	if fullscreen || hasManualGeom {
		return opts
	}

	disp := strings.TrimSpace(rawDisplay)
	if disp == "" {
		disp = strings.TrimSpace(d.Display)
	}
	if disp == "" {
		return opts
	}
	if d.FlexDisplay {
		disp = ClampDisplayForFlex(disp)
	}
	if spec, ok := ParseDisplaySpec(disp); ok && spec.Width > 0 && spec.Height > 0 {
		opts.TargetWidth = spec.Width
		opts.TargetHeight = spec.Height
	}
	return opts
}

// BuildMirrorWindowOptions derives post-launch window title bar and identity options for mirroring the primary screen.
func BuildMirrorWindowOptions(d config.DefaultsConfig) WindowAdjustOptions {
	return WindowAdjustOptions{
		TitleBarTheme:  d.TitleBarTheme,
		LauncherTheme:  d.Theme,
		AppUserModelID: BuildAppUserModelID("", true),
	}
}

// TextureSize carries a decoded stream frame/texture size parsed from scrcpy stdout.
type TextureSize struct {
	Width  int
	Height int
}

// StreamOrientation classifies video dimensions as unknown, portrait, square, or landscape.
type StreamOrientation uint8

const (
	OrientUnknown StreamOrientation = iota
	OrientPortrait
	OrientSquare
	OrientLandscape
)

// RestoreAction specifies the corrective window operation after returning from landscape.
type RestoreAction uint8

const (
	RestoreNone RestoreAction = iota
	RestoreResize
	RestoreUnmaximizeAndResize
)

// ClassifyOrientation classifies w×h with a 4% tolerance band around 1:1 square.
func ClassifyOrientation(w, h int) StreamOrientation {
	if w <= 0 || h <= 0 {
		return OrientUnknown
	}
	if float64(w) > float64(h)*1.04 {
		return OrientLandscape
	}
	if float64(h) > float64(w)*1.04 {
		return OrientPortrait
	}
	return OrientSquare
}

// ParseScrcpyTextureSize extracts `WxH` from scrcpy log lines such as
// `INFO: Texture: 928x1160` or `INFO: Texture (D3D11VA): 1120x1856`.
func ParseScrcpyTextureSize(line string) (width, height int, ok bool) {
	idx := strings.Index(line, "Texture")
	if idx < 0 {
		return 0, 0, false
	}
	// Ensure "Texture" is at a token boundary (e.g., "INFO: Texture..." not "subTexture").
	if idx > 0 {
		prev := line[idx-1]
		if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' || prev == '.' {
			return 0, 0, false
		}
	}

	rest := line[idx+len("Texture"):]
	switch {
	case strings.HasPrefix(rest, ":"):
		rest = rest[1:]
	case strings.HasPrefix(rest, " ("):
		endParen := strings.Index(rest, "):")
		if endParen < 0 {
			return 0, 0, false
		}
		rest = rest[endParen+2:]
	default:
		return 0, 0, false
	}

	rest = strings.TrimSpace(rest)
	if rest == "" {
		return 0, 0, false
	}
	token := rest
	if sp := strings.IndexAny(token, " \t\r\n,;)]"); sp >= 0 {
		token = token[:sp]
	}
	xIdx := strings.IndexAny(token, "xX")
	if xIdx <= 0 || xIdx >= len(token)-1 {
		return 0, 0, false
	}
	w, errW := strconv.Atoi(token[:xIdx])
	h, errH := strconv.Atoi(token[xIdx+1:])
	if errW != nil || errH != nil || w < 64 || w > 16384 || h < 64 || h > 16384 {
		return 0, 0, false
	}
	return w, h, true
}

// OrientationRestoreState tracks portrait/square -> landscape (optionally maximized) -> portrait/square
// round-trips so scrcpy windows automatically unmaximize and recover their configured portrait width.
type OrientationRestoreState struct {
	Enabled              bool
	InitialOrient        StreamOrientation
	SavedWidth           int
	SavedHeight          int
	CurrentOrient        StreamOrientation
	EnteredLandscape     bool
	WasZoomedInLandscape bool
}

// NewOrientationRestoreState constructs an orientation restore tracker from launch window options.
// Only portrait or square non-fullscreen launches participate; landscape apps stay unrestricted.
func NewOrientationRestoreState(opts WindowAdjustOptions) OrientationRestoreState {
	enabled := !opts.Fullscreen && opts.TargetWidth > 0 && opts.TargetHeight > 0 && opts.TargetWidth <= opts.TargetHeight
	initOrient := ClassifyOrientation(opts.TargetWidth, opts.TargetHeight)
	return OrientationRestoreState{
		Enabled:       enabled,
		InitialOrient: initOrient,
		SavedWidth:    opts.TargetWidth,
		SavedHeight:   opts.TargetHeight,
		CurrentOrient: initOrient,
	}
}

// RecordUserPortraitSize updates the target restore size after an intentional non-maximized portrait resize.
func (s *OrientationRestoreState) RecordUserPortraitSize(w, h int, isZoomed bool) {
	if !s.Enabled || isZoomed || s.EnteredLandscape {
		return
	}
	if w < 160 || h < 160 || ClassifyOrientation(w, h) == OrientLandscape {
		return
	}
	s.SavedWidth = w
	s.SavedHeight = h
}

// OnZoomState observes periodic window maximized state and client size as a fallback signal.
func (s *OrientationRestoreState) OnZoomState(isZoomed bool, clientW, clientH int) RestoreAction {
	if !s.Enabled {
		return RestoreNone
	}
	if !isZoomed && !s.EnteredLandscape && clientW > 0 && clientH > 0 && ClassifyOrientation(clientW, clientH) == OrientLandscape {
		s.EnteredLandscape = true
		s.CurrentOrient = OrientLandscape
	}
	if isZoomed && (s.EnteredLandscape || s.CurrentOrient == OrientLandscape) {
		s.WasZoomedInLandscape = true
	}
	return RestoreNone
}

// OnUnmaximized handles a transition from maximized back to normal while back in portrait/square mode.
func (s *OrientationRestoreState) OnUnmaximized(clientW, clientH int) RestoreAction {
	if !s.Enabled || s.CurrentOrient == OrientLandscape {
		return RestoreNone
	}
	if s.WasZoomedInLandscape || s.EnteredLandscape || (s.InitialOrient == OrientPortrait && clientW > 0 && clientW < s.SavedWidth-12) {
		s.EnteredLandscape = false
		s.WasZoomedInLandscape = false
		if clientW > 0 && clientH > 0 && absInt(clientW-s.SavedWidth) <= 12 && absInt(clientH-s.SavedHeight) <= 12 {
			return RestoreNone
		}
		return RestoreResize
	}
	return RestoreNone
}

// OnTexture processes a new stream texture size from scrcpy and returns any required window restore action.
func (s *OrientationRestoreState) OnTexture(w, h int, isZoomed bool) RestoreAction {
	if !s.Enabled {
		return RestoreNone
	}
	orient := ClassifyOrientation(w, h)
	if orient == OrientUnknown {
		return RestoreNone
	}
	s.CurrentOrient = orient
	if orient == OrientLandscape {
		s.EnteredLandscape = true
		if isZoomed {
			s.WasZoomedInLandscape = true
		}
		return RestoreNone
	}
	if s.EnteredLandscape {
		s.EnteredLandscape = false
		s.WasZoomedInLandscape = false
		if isZoomed {
			return RestoreUnmaximizeAndResize
		}
		return RestoreResize
	}
	return RestoreNone
}

// LandscapeCompatGuard detects when a landscape-launched virtual display triggers portrait lock
// oscillation or sustained forced portrait inside the initial launch watch window.
type LandscapeCompatGuard struct {
	Enabled        bool
	StartedAt      time.Time
	WatchWindow    time.Duration
	SustainedDelay time.Duration
	LastOrient     StreamOrientation
	FlipCount      int
	SawPortrait    bool
	PortraitSince  time.Time
	Triggered      bool
}

// NewLandscapeCompatGuard creates a compatibility watcher enabled for non-fullscreen landscape launches.
func NewLandscapeCompatGuard(opts WindowAdjustOptions, now time.Time) LandscapeCompatGuard {
	enabled := !opts.Fullscreen && ClassifyOrientation(opts.TargetWidth, opts.TargetHeight) == OrientLandscape
	return LandscapeCompatGuard{
		Enabled:        enabled,
		StartedAt:      now,
		WatchWindow:    12 * time.Second,
		SustainedDelay: 1500 * time.Millisecond,
	}
}

// OnTexture records a decoded stream texture orientation change and reports true on orientation ping-pong.
func (g *LandscapeCompatGuard) OnTexture(w, h int, now time.Time) bool {
	if !g.Enabled || g.Triggered {
		return false
	}
	if g.WatchWindow > 0 && !g.StartedAt.IsZero() && now.Sub(g.StartedAt) > g.WatchWindow {
		return false
	}
	orient := ClassifyOrientation(w, h)
	if orient != OrientPortrait && orient != OrientLandscape {
		return false
	}
	if g.LastOrient != OrientUnknown && orient != g.LastOrient {
		g.FlipCount++
	}
	g.LastOrient = orient
	if orient == OrientPortrait {
		g.SawPortrait = true
		if g.PortraitSince.IsZero() {
			g.PortraitSince = now
		}
	} else {
		g.PortraitSince = time.Time{}
	}
	if g.FlipCount >= 2 {
		g.Triggered = true
		return true
	}
	return false
}

// CheckSustainedPortrait reports true once a forced portrait frame persists beyond SustainedDelay.
func (g *LandscapeCompatGuard) CheckSustainedPortrait(now time.Time) bool {
	if !g.Enabled || g.Triggered || !g.SawPortrait || g.LastOrient != OrientPortrait || g.PortraitSince.IsZero() {
		return false
	}
	if g.WatchWindow > 0 && !g.StartedAt.IsZero() && now.Sub(g.StartedAt) > g.WatchWindow {
		return false
	}
	if now.Sub(g.PortraitSince) >= g.SustainedDelay {
		g.Triggered = true
		return true
	}
	return false
}

func encodeBGRAToPNG(bgra []byte, w, h int) ([]byte, error) {
	if w <= 0 || h <= 0 || len(bgra) < w*h*4 {
		return nil, errors.New("窗口像素数据无效")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	dst := img.Pix
	total := w * h * 4
	for i := 0; i < total; i += 4 {
		dst[i] = bgra[i+2]   // R
		dst[i+1] = bgra[i+1] // G
		dst[i+2] = bgra[i]   // B
		dst[i+3] = 255       // Opaque alpha (DWM swapchain may leave A=0 or 255)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
