package scrcpy

import (
	"bytes"
	"image/png"
	"testing"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/config"
)

func TestResolveTitleBarThemeAndPalette(t *testing.T) {
	cases := []struct {
		pref     string
		launcher string
		osDark   bool
		want     string
	}{
		{"", "light", false, "auto"},
		{"unknown", "light", false, "auto"},
		{"auto", "light", false, "auto"},
		{"dark", "light", false, "dark"},
		{"light", "dark", true, "light"},
		{"system", "dark", true, "system"},
		{"follow", "dark", false, "dark"},
		{"follow", "light", true, "light"},
		{"follow", "system", true, "dark"},
		{"follow", "system", false, "light"},
	}
	for _, tc := range cases {
		if got := ResolveTitleBarTheme(tc.pref, tc.launcher, tc.osDark); got != tc.want {
			t.Fatalf("ResolveTitleBarTheme(%q, %q, %v) = %q, want %q",
				tc.pref, tc.launcher, tc.osDark, got, tc.want)
		}
	}

	if got := rgbToColorRef(0x12, 0x34, 0x56); got != 0x00563412 {
		t.Fatalf("rgbToColorRef(0x12,0x34,0x56) = 0x%08X, want 0x00563412", got)
	}

	capDark, txtDark, bdrDark, isDark, okDark := titleBarPalette("dark")
	if !okDark || !isDark || capDark != 0x001B1818 || txtDark != 0x00F5F4F4 || bdrDark != 0x002A2727 {
		t.Fatalf("unexpected dark palette: cap=0x%X txt=0x%X bdr=0x%X dark=%v ok=%v",
			capDark, txtDark, bdrDark, isDark, okDark)
	}

	capLight, txtLight, bdrLight, isDarkL, okLight := titleBarPalette("light")
	if !okLight || isDarkL || capLight != 0x00F6F4F3 || txtLight != 0x002A170F || bdrLight != 0x00D8D4D4 {
		t.Fatalf("unexpected light palette: cap=0x%X txt=0x%X bdr=0x%X dark=%v ok=%v",
			capLight, txtLight, bdrLight, isDarkL, okLight)
	}

	if _, _, _, _, okSys := titleBarPalette("system"); okSys {
		t.Fatal("expected system palette not to apply custom DWM colors")
	}
}

func TestComputeAdjustedWindowRect(t *testing.T) {
	work := ScreenRect{Left: 0, Top: 0, Right: 1860, Bottom: 1200}

	// Full-height 1160x1160 with Win11 120 DPI chrome: nc=(9,38,9,9), invis=(8,0,8,8)
	// Visible chrome: L=1, T=38, R=1, B=1 -> visW=1162, visH=1199
	// Centered visible top-left: (1860-1162)/2 = 349, (1200-1199)/2 = 0
	// winX = 349 - 8 = 341, winY = 0, outerW = 1178, outerH = 1207
	winX, winY, outerW, outerH, clientW, clientH, ok := ComputeAdjustedWindowRect(
		work, 1160, 1160, 9, 38, 9, 9, 8, 0, 8, 8,
	)
	if !ok || winX != 341 || winY != 0 || outerW != 1178 || outerH != 1207 || clientW != 1160 || clientH != 1160 {
		t.Fatalf("full-height rect got (%d,%d %dx%d client %dx%d ok=%v), want (341,0 1178x1207 client 1160x1160 ok=true)",
			winX, winY, outerW, outerH, clientW, clientH, ok)
	}

	// Smaller centered 808x808 window
	winX2, winY2, outerW2, outerH2, cw2, ch2, ok2 := ComputeAdjustedWindowRect(
		work, 808, 808, 9, 38, 9, 9, 8, 0, 8, 8,
	)
	// visW=810 -> visLeft=(1860-810)/2=525 -> winX=517; visH=847 -> visTop=(1200-847)/2=176 -> winY=176
	if !ok2 || winX2 != 517 || winY2 != 176 || outerW2 != 826 || outerH2 != 855 || cw2 != 808 || ch2 != 808 {
		t.Fatalf("centered 808 rect got (%d,%d %dx%d client %dx%d ok=%v)",
			winX2, winY2, outerW2, outerH2, cw2, ch2, ok2)
	}

	// Oversized target gets clamped proportionally inside visible bounds
	_, _, _, _, cw3, ch3, ok3 := ComputeAdjustedWindowRect(
		work, 2000, 2000, 9, 38, 9, 9, 8, 0, 8, 8,
	)
	// maxClientW=1858, maxClientH=1161 -> 8px floored = 1160x1160
	if !ok3 || cw3 != 1160 || ch3 != 1160 {
		t.Fatalf("oversized clamp got %dx%d ok=%v, want 1160x1160", cw3, ch3, ok3)
	}

	// Borderless window
	winX4, winY4, outerW4, outerH4, cw4, ch4, ok4 := ComputeAdjustedWindowRect(
		work, 1200, 1200, 0, 0, 0, 0, 0, 0, 0, 0,
	)
	if !ok4 || winX4 != 330 || winY4 != 0 || outerW4 != 1200 || outerH4 != 1200 || cw4 != 1200 || ch4 != 1200 {
		t.Fatalf("borderless rect got (%d,%d %dx%d client %dx%d ok=%v)",
			winX4, winY4, outerW4, outerH4, cw4, ch4, ok4)
	}
}

func TestBuildWindowOptions(t *testing.T) {
	d := config.DefaultDefaults()
	d.Display = "900x900/240"
	d.TitleBarTheme = "follow"
	d.Theme = "dark"

	wantSpec, ok := ParseDisplaySpec(ClampDisplayForFlex(d.Display))
	if !ok || wantSpec.Width <= 0 || wantSpec.Height <= 0 {
		t.Fatalf("failed to resolve clamped display spec for %q", d.Display)
	}

	normal := BuildAppWindowOptions(d, config.AppEntry{Name: "App", Package: "com.example.app"})
	if normal.TargetWidth != wantSpec.Width || normal.TargetHeight != wantSpec.Height || normal.TitleBarTheme != "follow" || normal.LauncherTheme != "dark" || normal.Fullscreen || normal.Borderless || normal.AppUserModelID != "ScrcpyApps.App.com.example.app" {
		t.Fatalf("unexpected normal window options: %+v (want %dx%d)", normal, wantSpec.Width, wantSpec.Height)
	}

	noFlex := d
	noFlex.FlexDisplay = false
	exact := BuildAppWindowOptions(noFlex, config.AppEntry{Name: "App", Package: "com.example.app"})
	if exact.TargetWidth != 900 || exact.TargetHeight != 900 {
		t.Fatalf("expected un-clamped target dimensions when FlexDisplay=false: %+v", exact)
	}

	fs := BuildAppWindowOptions(d, config.AppEntry{Name: "FS", Package: "com.example.app", ExtraArgs: "-f"})
	if !fs.Fullscreen || fs.TargetWidth != 0 || fs.TargetHeight != 0 {
		t.Fatalf("expected fullscreen to clear target dimensions: %+v", fs)
	}

	borderless := BuildAppWindowOptions(d, config.AppEntry{Name: "BL", Package: "com.example.app", ExtraArgs: "--window-borderless"})
	if !borderless.Borderless || borderless.TargetWidth != wantSpec.Width || borderless.TargetHeight != wantSpec.Height {
		t.Fatalf("expected borderless to preserve flex-clamped target dimensions: %+v (want %dx%d)", borderless, wantSpec.Width, wantSpec.Height)
	}

	manual := BuildAppWindowOptions(d, config.AppEntry{Name: "Manual", Package: "com.example.app", ExtraArgs: "--window-y=50 --window-height=700"})
	if manual.TargetWidth != 0 || manual.TargetHeight != 0 {
		t.Fatalf("expected manual geometry args to skip auto target dimensions: %+v", manual)
	}

	mirror := BuildMirrorWindowOptions(d)
	if mirror.TargetWidth != 0 || mirror.TargetHeight != 0 || mirror.TitleBarTheme != "follow" || mirror.LauncherTheme != "dark" || mirror.AppUserModelID != "ScrcpyApps.Mirror" {
		t.Fatalf("unexpected mirror window options: %+v", mirror)
	}
}

func TestParseScrcpyTextureSize(t *testing.T) {
	cases := []struct {
		line  string
		wantW int
		wantH int
		ok    bool
	}{
		{"INFO: Texture: 928x1160", 928, 1160, true},
		{"INFO: Texture (D3D11VA): 1856x1120", 1856, 1120, true},
		{"[server] INFO: Texture (opengl): 1120x1856\r", 1120, 1856, true},
		{"INFO: Texture: 1080x1080", 1080, 1080, true},
		{"texture.d3d11.texture: 928x1160", 0, 0, false},
		{"INFO: Texture: 12x12", 0, 0, false},
		{"INFO: Device: Pixel 9", 0, 0, false},
		{"Texture: invalid", 0, 0, false},
	}
	for _, tc := range cases {
		w, h, ok := ParseScrcpyTextureSize(tc.line)
		if ok != tc.ok || w != tc.wantW || h != tc.wantH {
			t.Fatalf("ParseScrcpyTextureSize(%q) = (%d, %d, %v), want (%d, %d, %v)",
				tc.line, w, h, ok, tc.wantW, tc.wantH, tc.ok)
		}
	}
}

func TestOrientationRestoreState(t *testing.T) {
	// 1. Portrait 928x1160 -> video fullscreen landscape -> maximized -> exit fullscreen while zoomed => RestoreUnmaximizeAndResize
	st := NewOrientationRestoreState(WindowAdjustOptions{TargetWidth: 928, TargetHeight: 1160})
	if !st.Enabled || st.InitialOrient != OrientPortrait || st.SavedWidth != 928 || st.SavedHeight != 1160 {
		t.Fatalf("unexpected initial restore state: %+v", st)
	}
	if act := st.OnTexture(928, 1160, false); act != RestoreNone {
		t.Fatalf("initial portrait texture action = %v, want RestoreNone", act)
	}
	if act := st.OnTexture(1160, 928, false); act != RestoreNone || !st.EnteredLandscape {
		t.Fatalf("expected EnteredLandscape on landscape texture, act=%v st=%+v", act, st)
	}
	if act := st.OnTexture(1856, 1120, true); act != RestoreNone || !st.WasZoomedInLandscape {
		t.Fatalf("expected WasZoomedInLandscape when maximized in landscape, act=%v st=%+v", act, st)
	}
	if act := st.OnTexture(1120, 1856, true); act != RestoreUnmaximizeAndResize {
		t.Fatalf("exiting fullscreen while zoomed action = %v, want RestoreUnmaximizeAndResize", act)
	}
	if st.SavedWidth != 928 || st.SavedHeight != 1160 || st.EnteredLandscape {
		t.Fatalf("expected saved portrait dimensions 928x1160 preserved after restore, st=%+v", st)
	}

	// 2. Portrait -> Landscape -> Portrait while NOT zoomed (e.g. narrow drift) => RestoreResize
	st2 := NewOrientationRestoreState(WindowAdjustOptions{TargetWidth: 928, TargetHeight: 1160})
	_ = st2.OnTexture(1160, 928, false)
	if act := st2.OnTexture(696, 1160, false); act != RestoreResize {
		t.Fatalf("returning from landscape unzoomed action = %v, want RestoreResize", act)
	}

	// 3. Manual unmaximize after landscape maximize (where stream returned to portrait before unmaximize) => RestoreResize
	st3 := NewOrientationRestoreState(WindowAdjustOptions{TargetWidth: 928, TargetHeight: 1160})
	_ = st3.OnTexture(1856, 1120, true)
	st3.CurrentOrient = OrientPortrait // simulate portrait frame before unmaximize
	if act := st3.OnUnmaximized(696, 1160); act != RestoreResize {
		t.Fatalf("manual unmaximize from narrow portrait width action = %v, want RestoreResize", act)
	}

	// 4. Portrait window manually maximized WITHOUT ever entering landscape -> unmaximized cleanly => RestoreNone
	st4 := NewOrientationRestoreState(WindowAdjustOptions{TargetWidth: 928, TargetHeight: 1160})
	st4.OnZoomState(true, 1856, 1160)
	if act := st4.OnUnmaximized(928, 1160); act != RestoreNone {
		t.Fatalf("manual maximize/unmaximize in portrait without landscape should return RestoreNone, got %v", act)
	}

	// 5. Landscape-launched app stays unrestricted
	stLand := NewOrientationRestoreState(WindowAdjustOptions{TargetWidth: 1600, TargetHeight: 900})
	if stLand.Enabled || stLand.OnTexture(900, 1600, true) != RestoreNone {
		t.Fatalf("expected landscape app restore state disabled, got %+v", stLand)
	}

	// 6. Square 1:1 -> Landscape maximized -> Square => RestoreUnmaximizeAndResize
	stSq := NewOrientationRestoreState(WindowAdjustOptions{TargetWidth: 1080, TargetHeight: 1080})
	if !stSq.Enabled || stSq.InitialOrient != OrientSquare {
		t.Fatalf("expected square orientation enabled, got %+v", stSq)
	}
	_ = stSq.OnTexture(1856, 1120, true)
	if act := stSq.OnTexture(1080, 1080, true); act != RestoreUnmaximizeAndResize {
		t.Fatalf("square return from landscape maximize action = %v, want RestoreUnmaximizeAndResize", act)
	}

	// 7. User manual portrait resize updates target, ignored while in landscape or zoomed
	stUser := NewOrientationRestoreState(WindowAdjustOptions{TargetWidth: 928, TargetHeight: 1160})
	stUser.RecordUserPortraitSize(840, 1160, false)
	if stUser.SavedWidth != 840 || stUser.SavedHeight != 1160 {
		t.Fatalf("expected user portrait resize recorded, got %dx%d", stUser.SavedWidth, stUser.SavedHeight)
	}
	stUser.RecordUserPortraitSize(1400, 900, false) // landscape ignored
	stUser.RecordUserPortraitSize(1856, 1160, true) // zoomed ignored
	if stUser.SavedWidth != 840 || stUser.SavedHeight != 1160 {
		t.Fatalf("expected invalid/zoomed portrait resize ignored, got %dx%d", stUser.SavedWidth, stUser.SavedHeight)
	}
}

func TestComputeStaggeredWindowRect(t *testing.T) {
	work := ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1200}

	// 1. 0 existing -> identical to centered ComputeAdjustedWindowRect
	wx0, wy0, ow0, oh0, cw0, ch0, ok0 := ComputeStaggeredWindowRect(
		work, 600, 800, 9, 38, 9, 9, 8, 0, 8, 8, nil,
	)
	cx, cy, cow, coh, ccw, cch, cok := ComputeAdjustedWindowRect(
		work, 600, 800, 9, 38, 9, 9, 8, 0, 8, 8,
	)
	if !ok0 || !cok || wx0 != cx || wy0 != cy || ow0 != cow || oh0 != coh || cw0 != ccw || ch0 != cch {
		t.Fatalf("expected empty existing to match centered placement, got (%d,%d) vs (%d,%d)", wx0, wy0, cx, cy)
	}

	// 2. 1 centered 600px window -> places second window immediately to its right
	existing1 := []ScreenRect{{Left: 660, Top: 180, Right: 1262, Bottom: 1019}}
	wx1, wy1, _, _, _, _, ok1 := ComputeStaggeredWindowRect(
		work, 600, 800, 9, 38, 9, 9, 8, 0, 8, 8, existing1,
	)
	visLeft1 := wx1 + 8
	if !ok1 || visLeft1 != 1262+12 || wy1 != cy {
		t.Fatalf("expected second window placed to the right (visLeft=%d want=%d, wy=%d want=%d)", visLeft1, 1262+12, wy1, cy)
	}

	// 3. Right side occupied -> places third window to the left
	existing2 := []ScreenRect{
		{Left: 660, Top: 180, Right: 1262, Bottom: 1019},
		{Left: 1274, Top: 180, Right: 1876, Bottom: 1019},
	}
	wx2, _, _, _, _, _, ok2 := ComputeStaggeredWindowRect(
		work, 600, 800, 9, 38, 9, 9, 8, 0, 8, 8, existing2,
	)
	visLeft2 := wx2 + 8
	if !ok2 || visLeft2 != 660-12-602 {
		t.Fatalf("expected third window placed to the left (visLeft=%d want=%d)", visLeft2, 660-12-602)
	}

	// 4. Both sides full (wide 930px window) -> cascade offset clamped within work bounds
	existingWide := []ScreenRect{{Left: 495, Top: 0, Right: 1425, Bottom: 1200}}
	wx3, wy3, ow3, oh3, _, _, ok3 := ComputeStaggeredWindowRect(
		work, 928, 1120, 9, 38, 9, 9, 8, 0, 8, 8, existingWide,
	)
	visL3 := wx3 + 8
	visR3 := wx3 + ow3 - 8
	visT3 := wy3
	visB3 := wy3 + oh3 - 8
	if !ok3 || visL3 < work.Left || visR3 > work.Right || visT3 < work.Top || visB3 > work.Bottom || visL3 == 495 {
		t.Fatalf("expected bounded cascade offset inside work area, got vis=[%d,%d %d,%d]", visL3, visT3, visR3, visB3)
	}
}

func TestComputeTiledWindowRects(t *testing.T) {
	work := ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1200}

	// 1. Two 4:5 portrait windows fit cleanly side-by-side without overlap
	rects2 := ComputeTiledWindowRects(work, []TileWindowInput{
		{Width: 928, Height: 1160},
		{Width: 928, Height: 1160},
	}, 10)
	if len(rects2) != 2 {
		t.Fatalf("expected 2 tiled rects, got %d", len(rects2))
	}
	if rects2[0].Right+10 != rects2[1].Left {
		t.Fatalf("expected 10px gap between tiled rects: %+v", rects2)
	}
	for i, r := range rects2 {
		if r.Left < work.Left || r.Right > work.Right || r.Top < work.Top || r.Bottom > work.Bottom {
			t.Fatalf("rect %d out of work bounds: %+v", i, r)
		}
	}

	// 2. Three wide/tall windows scale down proportionally without overlap
	rects3 := ComputeTiledWindowRects(work, []TileWindowInput{
		{Width: 928, Height: 1160},
		{Width: 1600, Height: 900},
		{Width: 800, Height: 800},
	}, 12)
	if len(rects3) != 3 {
		t.Fatalf("expected 3 tiled rects, got %d", len(rects3))
	}
	for i := range rects3 {
		if rects3[i].Left < work.Left || rects3[i].Right > work.Right || rects3[i].Top < work.Top || rects3[i].Bottom > work.Bottom {
			t.Fatalf("rect %d out of work bounds: %+v", i, rects3[i])
		}
		if i > 0 && rects3[i-1].Right+12 > rects3[i].Left {
			t.Fatalf("expected non-overlapping >=12px gap between %d and %d: %+v", i-1, i, rects3)
		}
	}
	// Landscape item (index 1) should receive wider tile than portrait item (index 0)
	if (rects3[1].Right - rects3[1].Left) <= (rects3[0].Right - rects3[0].Left) {
		t.Fatalf("expected wider slot for 16:9 window than 4:5 window: %+v", rects3)
	}
}

func TestEncodeBGRAToPNG(t *testing.T) {
	// 2x2 BGRA pixels with Alpha=0 (common from GDI/DWM swapchains) -> opaque PNG
	bgra := []byte{
		255, 0, 0, 0, // Blue
		0, 255, 0, 0, // Green
		0, 0, 255, 0, // Red
		255, 255, 255, 0, // White
	}
	out, err := encodeBGRAToPNG(bgra, 2, 2)
	if err != nil {
		t.Fatalf("encodeBGRAToPNG failed: %v", err)
	}
	if !IsValidPNG(out) {
		t.Fatal("expected valid PNG header")
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, a := img.At(0, 0).RGBA()
	if r != 0 || g != 0 || b != 0xffff || a != 0xffff {
		t.Fatalf("expected opaque blue pixel at (0,0), got (%x,%x,%x,%x)", r, g, b, a)
	}
}

func TestLandscapeCompatGuard(t *testing.T) {
	t0 := time.Unix(1700000000, 0)

	// 1. Portrait launch never enables landscape compatibility guard.
	gPortrait := NewLandscapeCompatGuard(WindowAdjustOptions{TargetWidth: 696, TargetHeight: 1040}, t0)
	if gPortrait.Enabled || gPortrait.OnTexture(1040, 696, t0.Add(time.Second)) {
		t.Fatalf("expected portrait launch guard disabled, got %+v", gPortrait)
	}

	// 2. Landscape launch with portrait-lock ping-pong triggers on FlipCount >= 2.
	gPingPong := NewLandscapeCompatGuard(WindowAdjustOptions{TargetWidth: 1600, TargetHeight: 900}, t0)
	if !gPingPong.Enabled {
		t.Fatal("expected landscape compat guard enabled")
	}
	if gPingPong.OnTexture(1600, 900, t0.Add(100*time.Millisecond)) {
		t.Fatal("initial landscape texture should not trigger")
	}
	if gPingPong.OnTexture(900, 1600, t0.Add(350*time.Millisecond)) {
		t.Fatal("first portrait flip should not trigger immediately")
	}
	if !gPingPong.OnTexture(1600, 900, t0.Add(600*time.Millisecond)) || !gPingPong.Triggered || gPingPong.FlipCount != 2 {
		t.Fatalf("expected second orientation flip (ping-pong) to trigger, state=%+v", gPingPong)
	}

	// 3. Sustained forced portrait without ping-pong triggers after SustainedDelay (1500ms).
	gSustained := NewLandscapeCompatGuard(WindowAdjustOptions{TargetWidth: 1600, TargetHeight: 900}, t0)
	_ = gSustained.OnTexture(1600, 900, t0.Add(100*time.Millisecond))
	_ = gSustained.OnTexture(600, 1000, t0.Add(400*time.Millisecond))
	if gSustained.CheckSustainedPortrait(t0.Add(1200 * time.Millisecond)) {
		t.Fatal("should not trigger before SustainedDelay elapses")
	}
	if !gSustained.CheckSustainedPortrait(t0.Add(2000*time.Millisecond)) || !gSustained.Triggered {
		t.Fatalf("expected sustained forced portrait to trigger after 1.5s, state=%+v", gSustained)
	}

	// 4. Brief portrait splash before settling into landscape never triggers.
	gSplash := NewLandscapeCompatGuard(WindowAdjustOptions{TargetWidth: 1600, TargetHeight: 900}, t0)
	if gSplash.OnTexture(600, 1000, t0.Add(100*time.Millisecond)) {
		t.Fatal("brief portrait splash should not trigger")
	}
	if gSplash.OnTexture(1600, 900, t0.Add(700*time.Millisecond)) {
		t.Fatal("settling into landscape after portrait splash should not trigger")
	}
	if gSplash.CheckSustainedPortrait(t0.Add(3*time.Second)) || gSplash.Triggered {
		t.Fatalf("expected settled landscape after splash not to trigger, state=%+v", gSplash)
	}
}
