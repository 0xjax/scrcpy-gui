package scrcpy

import (
	"math"
	"testing"
	"time"
)

func makeTopStripBGRA(w, h int, fill RGB) []byte {
	buf := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := (y*w + x) * 4
			buf[idx] = fill.B
			buf[idx+1] = fill.G
			buf[idx+2] = fill.R
			buf[idx+3] = 255
		}
	}
	return buf
}

func makeUniformSample(c RGB, uniformRatio, verticalMatch float64) TopStripSample {
	var sig [topStripCols]RGB
	for i := range sig {
		sig[i] = c
	}
	return TopStripSample{
		Median:        c,
		UniformRatio:  uniformRatio,
		VerticalMatch: verticalMatch,
		Signature:     sig,
		Valid:         true,
	}
}

func makeBusySample(a, b RGB, phase int) TopStripSample {
	var sig [topStripCols]RGB
	for i := range sig {
		if (i+phase)%2 == 0 {
			sig[i] = a
		} else {
			sig[i] = b
		}
	}
	return TopStripSample{
		Median:        a,
		UniformRatio:  0.30,
		VerticalMatch: 0.25,
		Signature:     sig,
		Valid:         true,
	}
}

func TestAnalyzeTopStripBGRA(t *testing.T) {
	// Invalid dimensions rejected cleanly.
	if _, _, ok := AnalyzeTopStripBGRA(make([]byte, 30*8*4), 30, 8); ok {
		t.Fatal("expected narrow strip to fail")
	}
	if _, _, ok := AnalyzeTopStripBGRA(make([]byte, 64*3*4), 64, 3); ok {
		t.Fatal("expected short strip to fail")
	}

	// Solid dark bar with a few bright icon/text outlier columns still yields background median.
	buf := makeTopStripBGRA(100, 24, RGB{R: 0x1B, G: 0x19, B: 0x18})
	for _, y := range []int{2, 5} {
		for _, x := range []int{15, 50, 85} {
			idx := (y*100 + x) * 4
			buf[idx] = 0xFF
			buf[idx+1] = 0xFF
			buf[idx+2] = 0xFF
		}
	}
	sample := SampleTopStripBGRA(buf, 100, 24)
	if !sample.Valid || sample.Median != (RGB{R: 0x1B, G: 0x19, B: 0x18}) || sample.UniformRatio < 0.85 || sample.VerticalMatch < 0.95 {
		t.Fatalf("dark strip with outliers got %+v", sample)
	}
	if !isUniformAppBar(sample) {
		t.Fatalf("expected solid dark AppBar with outliers to pass isUniformAppBar, got %+v", sample)
	}

	// Non-uniform noisy video strip yields low uniformRatio.
	busy := make([]byte, 120*24*4)
	for y := 0; y < 24; y++ {
		for x := 0; x < 120; x++ {
			idx := (y*120 + x) * 4
			if (x/3+y)%2 == 0 {
				busy[idx], busy[idx+1], busy[idx+2] = 10, 20, 30
			} else {
				busy[idx], busy[idx+1], busy[idx+2] = 220, 210, 200
			}
			busy[idx+3] = 255
		}
	}
	_, busyRatio, okBusy := AnalyzeTopStripBGRA(busy, 120, 24)
	if !okBusy || busyRatio >= uniformMinRatio {
		t.Fatalf("expected busy strip uniformRatio < %.2f, got %.2f (ok=%v)", uniformMinRatio, busyRatio, okBusy)
	}

	// Thin uniform edge (e.g., 8px sky/border) over different lower photo content fails vertical consistency.
	edgeOverPhoto := makeTopStripBGRA(160, 24, RGB{R: 0x60, G: 0xA5, B: 0xFA})
	for y := 9; y < 24; y++ {
		for x := 0; x < 160; x++ {
			idx := (y*160 + x) * 4
			edgeOverPhoto[idx] = 0x18
			edgeOverPhoto[idx+1] = 0x35
			edgeOverPhoto[idx+2] = 0x22
		}
	}
	edgeSample := SampleTopStripBGRA(edgeOverPhoto, 160, 24)
	if !edgeSample.Valid || edgeSample.UniformRatio < 0.95 {
		t.Fatalf("expected top band to be uniform, got %+v", edgeSample)
	}
	if edgeSample.VerticalMatch >= verticalMinMatch || isUniformAppBar(edgeSample) {
		t.Fatalf("expected thin top edge over differing lower photo to fail vertical consistency, got %+v", edgeSample)
	}

	// Colored AppBar with a centered search pill occupying ~45% of lower width still passes vertical match.
	searchBar := makeTopStripBGRA(200, 24, RGB{R: 0x16, G: 0x77, B: 0xFF})
	for y := 12; y < 24; y++ {
		for x := 55; x < 145; x++ {
			idx := (y*200 + x) * 4
			searchBar[idx] = 0xFF
			searchBar[idx+1] = 0xFF
			searchBar[idx+2] = 0xFF
		}
	}
	searchSample := SampleTopStripBGRA(searchBar, 200, 24)
	if !isUniformAppBar(searchSample) {
		t.Fatalf("expected colored AppBar with centered search box to pass isUniformAppBar, got %+v", searchSample)
	}
}

func TestComputeAdaptiveTitleBarCoreAndDebounce(t *testing.T) {
	var state AdaptiveTitleBarState
	now := time.Unix(1_700_000_000, 0)
	step := func(d time.Duration, s TopStripSample) (TitleBarStyle, bool) {
		now = now.Add(d)
		return ComputeAdaptiveTitleBarSample(&state, s, now)
	}

	// 1. Initial solid dark (#1B1918) commits immediately.
	st, changed := ComputeAdaptiveTitleBarSample(&state, makeUniformSample(RGB{0x1B, 0x19, 0x18}, 0.95, 1.0), now)
	if !changed || !st.Valid || !st.DarkMode || st.Caption != rgbToColorRef(0x1B, 0x19, 0x18) || st.Text != rgbToColorRef(0xF4, 0xF4, 0xF5) {
		t.Fatalf("initial dark solid style mismatch: %+v changed=%v", st, changed)
	}

	// 2. Startup grace settles quickly from initial dark frame to real white AppBar after 1 stationary confirm.
	if _, ch := step(300*time.Millisecond, makeUniformSample(RGB{0xFF, 0xFF, 0xFF}, 0.98, 1.0)); ch {
		t.Fatal("expected transition tick during startup grace to wait for stationary confirm")
	}
	stWhite, chWhite := step(400*time.Millisecond, makeUniformSample(RGB{0xFF, 0xFF, 0xFF}, 0.98, 1.0))
	if !chWhite || stWhite.DarkMode || stWhite.Caption != rgbToColorRef(0xFF, 0xFF, 0xFF) || stWhite.Border != rgbToColorRef(0xE5, 0xE5, 0xE5) {
		t.Fatalf("startup grace white header mismatch: %+v changed=%v", stWhite, chWhite)
	}

	// Advance past startup grace window.
	now = now.Add(4 * time.Second)

	// 3. Small H.264 compression jitter (<= 8 per channel) is suppressed.
	if _, ch := step(700*time.Millisecond, makeUniformSample(RGB{0xF9, 0xFA, 0xF8}, 0.95, 1.0)); ch {
		t.Fatal("expected small jitter within +-8 to be suppressed")
	}

	// 4. Luminance hysteresis in light mode: mid-gray luma ~135 (> 124) stays light after stationary confirm.
	if _, ch := step(700*time.Millisecond, makeUniformSample(RGB{135, 135, 135}, 0.95, 1.0)); ch {
		t.Fatal("expected transition tick to mid-gray not to commit immediately")
	}
	stMidL, chMidL := step(700*time.Millisecond, makeUniformSample(RGB{135, 135, 135}, 0.95, 1.0))
	if !chMidL || stMidL.DarkMode {
		t.Fatalf("expected hysteresis around luma 135 to keep DarkMode=false, got %+v ch=%v", stMidL, chMidL)
	}

	// 5. Polarity flip (light -> dark brand blue #1677FF, luma ~109 < 124) requires 2 stationary ticks + cooldown.
	now = now.Add(4 * time.Second)
	if _, ch := step(700*time.Millisecond, makeUniformSample(RGB{0x16, 0x77, 0xFF}, 0.95, 1.0)); ch {
		t.Fatal("expected 1st tick (transition) of polarity flip not to commit")
	}
	if _, ch := step(700*time.Millisecond, makeUniformSample(RGB{0x16, 0x77, 0xFF}, 0.95, 1.0)); ch {
		t.Fatal("expected 1st stationary tick of polarity flip not to commit yet")
	}
	stBlue, chBlue := step(700*time.Millisecond, makeUniformSample(RGB{0x16, 0x77, 0xFF}, 0.95, 1.0))
	if !chBlue || !stBlue.DarkMode || stBlue.Caption != rgbToColorRef(0x16, 0x77, 0xFF) || stBlue.Text != rgbToColorRef(0xF4, 0xF4, 0xF5) {
		t.Fatalf("colored header style mismatch: %+v changed=%v", stBlue, chBlue)
	}

	// 6. Luminance hysteresis in dark mode: mid-gray luma ~145 (<= 156) keeps darkMode=true after cooldown.
	now = now.Add(3 * time.Second)
	if _, ch := step(700*time.Millisecond, makeUniformSample(RGB{145, 145, 145}, 0.95, 1.0)); ch {
		t.Fatal("expected transition tick to mid-gray not to commit immediately")
	}
	stMidD, chMidD := step(700*time.Millisecond, makeUniformSample(RGB{145, 145, 145}, 0.95, 1.0))
	if !chMidD || !stMidD.DarkMode {
		t.Fatalf("expected hysteresis around luma 145 to keep DarkMode=true, got %+v ch=%v", stMidD, chMidD)
	}

	// Verify helper clamping.
	if math.Abs(float64(clampAddU8(250, 18))-255) != 0 || clampSubU8(10, 26) != 0 {
		t.Fatal("byte clamp helper out of range")
	}
}

func TestComputeAdaptiveTitleBarSuppressesMediaFlickerAndRecovers(t *testing.T) {
	var state AdaptiveTitleBarState
	now := time.Unix(1_700_000_000, 0)
	step := func(d time.Duration, s TopStripSample) (TitleBarStyle, bool) {
		now = now.Add(d)
		return ComputeAdaptiveTitleBarSample(&state, s, now)
	}

	// Start on a clean light app bar (#FFFFFF) and move past startup grace.
	stInit, chInit := ComputeAdaptiveTitleBarSample(&state, makeUniformSample(RGB{0xFF, 0xFF, 0xFF}, 0.98, 1.0), now)
	if !chInit || stInit.DarkMode {
		t.Fatalf("expected initial white light style, got %+v ch=%v", stInit, chInit)
	}
	now = now.Add(4 * time.Second)

	// Simulate scrolling through photos/videos touching the top edge (changing every 700ms).
	// Title bar must hold steady white with ZERO flashes and enter media suppression.
	mediaFrames := []TopStripSample{
		makeUniformSample(RGB{0x12, 0x18, 0x20}, 0.90, 1.0), // dark video shot
		makeUniformSample(RGB{0x38, 0x98, 0xEC}, 0.88, 1.0), // blue sky photo
		makeBusySample(RGB{20, 20, 20}, RGB{230, 220, 210}, 0),
		makeBusySample(RGB{30, 40, 50}, RGB{200, 190, 180}, 1),
		makeUniformSample(RGB{0x10, 0x10, 0x10}, 0.92, 1.0), // brief 2-tick dark shot during suppression
		makeUniformSample(RGB{0x10, 0x10, 0x10}, 0.92, 1.0),
		makeUniformSample(RGB{0xE8, 0x7A, 0x30}, 0.90, 1.0), // orange poster
	}
	for i, frame := range mediaFrames {
		if st, ch := step(700*time.Millisecond, frame); ch {
			t.Fatalf("media frame %d unexpectedly changed title bar to %+v", i, st)
		}
	}
	if !state.mediaSuppressed {
		t.Fatal("expected sustained top-edge motion to activate mediaSuppressed")
	}

	// Returning to a static dark app bar (#1B1918) must hold calmly for >=3s (mediaExitStableTicks) before adapting.
	darkAppBar := makeUniformSample(RGB{0x1B, 0x19, 0x18}, 0.96, 1.0)
	// Tick 0: transition frame (moving) -> ignored.
	if _, ch := step(700*time.Millisecond, darkAppBar); ch {
		t.Fatal("expected transition frame out of media not to exit suppression")
	}
	// Ticks 1..4: stationary uniform frames; 3.0s duration reached on tick 5 (4*700ms=2.8s < 3.0s, 5*700ms=3.5s >= 3.0s).
	for i := 0; i < 4; i++ {
		if _, ch := step(700*time.Millisecond, darkAppBar); ch {
			t.Fatalf("expected suppression recovery tick %d (< 3.0s) to keep holding", i+1)
		}
	}
	stRecovered, chRecovered := step(700*time.Millisecond, darkAppBar)
	if !chRecovered || !stRecovered.DarkMode || stRecovered.Caption != rgbToColorRef(0x1B, 0x19, 0x18) {
		t.Fatalf("expected calm recovery to dark AppBar after >=3.0s static uniform bar, got %+v ch=%v", stRecovered, chRecovered)
	}
	if state.mediaSuppressed {
		t.Fatal("expected mediaSuppressed to clear after recovery")
	}
}

func TestComputeAdaptiveTitleBarRapidCommitCircuitBreakerAndDarkSoftening(t *testing.T) {
	var state AdaptiveTitleBarState
	now := time.Unix(1_700_000_000, 0)
	step := func(d time.Duration, s TopStripSample) (TitleBarStyle, bool) {
		now = now.Add(d)
		return ComputeAdaptiveTitleBarSample(&state, s, now)
	}

	// Start on vivid dark brand blue (#1677FF), move past startup grace.
	if _, ch := ComputeAdaptiveTitleBarSample(&state, makeUniformSample(RGB{0x16, 0x77, 0xFF}, 0.95, 1.0), now); !ch {
		t.Fatal("expected initial blue bar commit")
	}
	now = now.Add(4 * time.Second)

	// Commit #1 inside 12s burst window: dark purple (#4C1D95).
	purple := makeUniformSample(RGB{0x4C, 0x1D, 0x95}, 0.95, 1.0)
	_, _ = step(700*time.Millisecond, purple)
	if st, ch := step(700*time.Millisecond, purple); !ch || st.Caption != rgbToColorRef(0x4C, 0x1D, 0x95) {
		t.Fatalf("expected 1st dark color commit, got %+v ch=%v", st, ch)
	}

	// Commit #2 after same-mode cooldown (still within 12s window): dark teal (#115E59).
	now = now.Add(2500 * time.Millisecond)
	teal := makeUniformSample(RGB{0x11, 0x5E, 0x59}, 0.95, 1.0)
	_, _ = step(700*time.Millisecond, teal)
	if st, ch := step(700*time.Millisecond, teal); !ch || st.Caption != rgbToColorRef(0x11, 0x5E, 0x59) {
		t.Fatalf("expected 2nd dark color commit, got %+v ch=%v", st, ch)
	}

	// 3rd distinct color inside the same 12s window trips the circuit breaker,
	// enters media suppression, and softens once to neutral dark without flipping light/dark.
	now = now.Add(2500 * time.Millisecond)
	crimson := makeUniformSample(RGB{0x7F, 0x1D, 0x1D}, 0.95, 1.0)
	_, _ = step(700*time.Millisecond, crimson)
	stSoft, chSoft := step(700*time.Millisecond, crimson)
	wantNeutralDark, _, _, _, _ := titleBarPalette("dark")
	if !state.mediaSuppressed {
		t.Fatal("expected 3rd rapid change in 12s window to trip mediaSuppressed")
	}
	if !chSoft || !stSoft.DarkMode || stSoft.Caption != wantNeutralDark {
		t.Fatalf("expected dark vivid bar to soften once to neutral dark, got %+v ch=%v", stSoft, chSoft)
	}
}

func TestComputeAdaptiveTitleBarLandscapeLock(t *testing.T) {
	var state AdaptiveTitleBarState
	now := time.Unix(1_700_000_000, 0)

	// Start on portrait white AppBar.
	stInit, chInit := ComputeAdaptiveTitleBarSample(&state, makeUniformSample(RGB{0xFF, 0xFF, 0xFF}, 0.98, 1.0), now)
	if !chInit || stInit.DarkMode {
		t.Fatalf("expected portrait white bar, got %+v ch=%v", stInit, chInit)
	}

	// Portrait app rotates into landscape video -> immediately locks to neutral dark.
	now = now.Add(2 * time.Second)
	stLock, chLock := ComputeAdaptiveTitleBarLandscapeLock(&state, true, now)
	wantDarkCap, _, _, _, _ := titleBarPalette("dark")
	if !chLock || !stLock.DarkMode || stLock.Caption != wantDarkCap {
		t.Fatalf("expected landscape lock to emit neutral dark, got %+v ch=%v", stLock, chLock)
	}

	// Bright or colorful frames while landscape-locked are completely ignored.
	for i := 0; i < 6; i++ {
		now = now.Add(700 * time.Millisecond)
		if st, ch := ComputeAdaptiveTitleBarSample(&state, makeUniformSample(RGB{0xFF, 0xFF, 0xFF}, 1.0, 1.0), now); ch {
			t.Fatalf("landscape lock leaked update on tick %d: %+v", i, st)
		}
	}

	// Returning to portrait releases the lock cleanly and re-adapts to static white AppBar.
	now = now.Add(700 * time.Millisecond)
	if _, ch := ComputeAdaptiveTitleBarLandscapeLock(&state, false, now); ch {
		t.Fatal("expected unlocking landscape not to emit a spurious immediate style")
	}
	// After unlock, dark->light transition confirms after stationary hold (>= 1.3s).
	var gotWhite TitleBarStyle
	var changedWhite bool
	for i := 0; i < 4; i++ {
		now = now.Add(700 * time.Millisecond)
		if st, ch := ComputeAdaptiveTitleBarSample(&state, makeUniformSample(RGB{0xFF, 0xFF, 0xFF}, 0.98, 1.0), now); ch {
			gotWhite = st
			changedWhite = true
			break
		}
	}
	if !changedWhite || gotWhite.DarkMode || gotWhite.Caption != rgbToColorRef(0xFF, 0xFF, 0xFF) {
		t.Fatalf("expected return to portrait white AppBar after unlock, got %+v ch=%v", gotWhite, changedWhite)
	}
}

func TestComputeAdaptiveTitleBarStationaryNonUniformHoldsSteady(t *testing.T) {
	var state AdaptiveTitleBarState
	now := time.Unix(1_700_000_000, 0)
	step := func(d time.Duration, s TopStripSample) (TitleBarStyle, bool) {
		now = now.Add(d)
		return ComputeAdaptiveTitleBarSample(&state, s, now)
	}

	// Start on a clean light AppBar, move past startup grace.
	if st, ch := ComputeAdaptiveTitleBarSample(&state, makeUniformSample(RGB{0xFF, 0xFF, 0xFF}, 0.98, 1.0), now); !ch || st.DarkMode {
		t.Fatalf("expected initial white light style, got %+v ch=%v", st, ch)
	}
	now = now.Add(4 * time.Second)

	// Paused dark non-uniform photo at top edge (stationary across 6 ticks / 4.2s):
	// must NOT flip light -> dark and should enter mediaSuppressed cleanly.
	darkPhoto := makeBusySample(RGB{20, 24, 28}, RGB{60, 70, 80}, 0)
	for i := 0; i < 6; i++ {
		if st, ch := step(700*time.Millisecond, darkPhoto); ch {
			t.Fatalf("stationary dark non-uniform photo tick %d unexpectedly flipped title bar to %+v", i, st)
		}
	}
	if !state.mediaSuppressed {
		t.Fatal("expected sustained stationary non-uniform photo to activate mediaSuppressed")
	}
}

