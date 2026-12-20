package scrcpy

import (
	"slices"
	"time"
)

const (
	topStripCols = 24

	uniformChannelTolerance  = 18
	verticalChannelTolerance = 22
	uniformMinRatio          = 0.72
	verticalMinMatch         = 0.45

	motionColDiffThreshold = 12
	motionMeanDiffMin      = 9.0
	motionChangedRatioMin  = 0.25

	startupGraceWindow = 2500 * time.Millisecond

	sameModeStableTicks = 1
	sameModeMinHold     = 600 * time.Millisecond
	polarityStableTicks = 2
	polarityMinHold     = 1300 * time.Millisecond

	sameModeCooldown = 2200 * time.Millisecond
	polarityCooldown = 3500 * time.Millisecond

	mediaMotionTriggerTicks     = 3
	mediaNonUniformTriggerTicks = 4
	mediaNonUniformTriggerDur   = 2500 * time.Millisecond
	mediaBurstWindow            = 12 * time.Second
	mediaBurstMaxCommits        = 2

	mediaExitStableTicks = 4
	mediaExitStableDur   = 3000 * time.Millisecond
)

// RGB represents an 8-bit sRGB color.
type RGB struct {
	R uint8
	G uint8
	B uint8
}

// TopStripSample summarizes spatial color uniformity, vertical consistency, and a compact
// horizontal signature from the top band of a scrcpy client viewport.
type TopStripSample struct {
	Median        RGB
	UniformRatio  float64
	VerticalMatch float64
	Signature     [topStripCols]RGB
	Valid         bool
}

// TitleBarStyle holds Win32 COLORREF values and dark-mode state for DwmSetWindowAttribute.
type TitleBarStyle struct {
	Caption  uint32
	Text     uint32
	Border   uint32
	DarkMode bool
	Valid    bool
}

// AdaptiveTitleBarState tracks hysteresis, frame-to-frame motion suppression, cooldowns,
// rapid-change circuit breaking, and landscape media locking across periodic top-strip samples.
type AdaptiveTitleBarState struct {
	initialized  bool
	initAt       time.Time
	darkMode     bool
	lastCaption  uint32
	usingNeutral bool

	hasPrevSig bool
	prevSig    [topStripCols]RGB

	hasPending     bool
	pendingCaption uint32
	pendingDark    bool
	pendingTicks   int
	pendingSince   time.Time

	lastCommitAt    time.Time
	recentCommits   []time.Time
	motionTicks     int
	nonUniformTicks int
	nonUniformSince time.Time

	mediaLocked       bool
	mediaSuppressed   bool
	quietUniformTicks int
	quietUniformSince time.Time

	syntheticNow time.Time
}

// SampleTopStripBGRA samples the top band of a top-down 32bpp BGRA strip and returns its
// median color, top-band uniformity, lower-band vertical consistency, and a 24-column motion signature.
func SampleTopStripBGRA(bgra []byte, width, height int) TopStripSample {
	if width < 32 || height < 4 || len(bgra) < width*height*4 {
		return TopStripSample{}
	}

	y0 := min(2, height-1)
	y1 := min(5, height-1)
	topRows := []int{y0}
	if y1 != y0 {
		topRows = append(topRows, y1)
	}

	xStart := int(float64(width) * 0.08)
	xEnd := int(float64(width) * 0.92)
	if xEnd <= xStart {
		xStart = 0
		xEnd = width - 1
	}

	var colXs [topStripCols]int
	for i := 0; i < topStripCols; i++ {
		x := xStart + (xEnd-xStart)*i/(topStripCols-1)
		if x >= width {
			x = width - 1
		}
		colXs[i] = x
	}

	total := len(topRows) * topStripCols
	rs := make([]uint8, 0, total)
	gs := make([]uint8, 0, total)
	bs := make([]uint8, 0, total)
	samples := make([]RGB, 0, total)

	var sigSumR, sigSumG, sigSumB [topStripCols]int
	for _, y := range topRows {
		rowBase := y * width * 4
		for i, x := range colXs {
			idx := rowBase + x*4
			b := bgra[idx]
			g := bgra[idx+1]
			r := bgra[idx+2]
			rs = append(rs, r)
			gs = append(gs, g)
			bs = append(bs, b)
			samples = append(samples, RGB{R: r, G: g, B: b})
			sigSumR[i] += int(r)
			sigSumG[i] += int(g)
			sigSumB[i] += int(b)
		}
	}

	if len(samples) == 0 {
		return TopStripSample{}
	}

	var sig [topStripCols]RGB
	rowCount := len(topRows)
	for i := 0; i < topStripCols; i++ {
		sig[i] = RGB{
			R: uint8((sigSumR[i] + rowCount/2) / rowCount),
			G: uint8((sigSumG[i] + rowCount/2) / rowCount),
			B: uint8((sigSumB[i] + rowCount/2) / rowCount),
		}
	}

	slices.Sort(rs)
	slices.Sort(gs)
	slices.Sort(bs)
	mid := len(samples) / 2
	median := RGB{
		R: rs[mid],
		G: gs[mid],
		B: bs[mid],
	}

	uniformCount := 0
	for _, s := range samples {
		if rgbMaxChannelDiff(s, median) <= uniformChannelTolerance {
			uniformCount++
		}
	}
	uniformRatio := float64(uniformCount) / float64(len(samples))

	verticalMatch := 1.0
	if height >= 12 {
		y2 := min(12, height-1)
		y3 := min(18, height-1)
		lowerRows := []int{y2}
		if y3 != y2 {
			lowerRows = append(lowerRows, y3)
		}
		lowerMatch := 0
		lowerTotal := len(lowerRows) * topStripCols
		for _, y := range lowerRows {
			rowBase := y * width * 4
			for _, x := range colXs {
				idx := rowBase + x*4
				px := RGB{R: bgra[idx+2], G: bgra[idx+1], B: bgra[idx]}
				if rgbMaxChannelDiff(px, median) <= verticalChannelTolerance {
					lowerMatch++
				}
			}
		}
		if lowerTotal > 0 {
			verticalMatch = float64(lowerMatch) / float64(lowerTotal)
		}
	}

	return TopStripSample{
		Median:        median,
		UniformRatio:  uniformRatio,
		VerticalMatch: verticalMatch,
		Signature:     sig,
		Valid:         true,
	}
}

// AnalyzeTopStripBGRA samples rows near the top edge of a top-down 32bpp BGRA strip
// and returns the per-channel median RGB plus the fraction of uniform samples within tolerance.
func AnalyzeTopStripBGRA(bgra []byte, width, height int) (median RGB, uniformRatio float64, ok bool) {
	s := SampleTopStripBGRA(bgra, width, height)
	return s.Median, s.UniformRatio, s.Valid
}

// ComputeAdaptiveTitleBarLandscapeLock locks the adaptive title bar to neutral dark during
// portrait-to-landscape media viewing, and cleanly releases the lock when returning to portrait.
func ComputeAdaptiveTitleBarLandscapeLock(state *AdaptiveTitleBarState, locked bool, now time.Time) (TitleBarStyle, bool) {
	if state == nil {
		return TitleBarStyle{}, false
	}
	if locked {
		state.mediaLocked = true
		state.hasPending = false
		state.pendingTicks = 0
		state.motionTicks = 0
		state.nonUniformTicks = 0
		state.nonUniformSince = time.Time{}
		state.quietUniformTicks = 0
		state.quietUniformSince = time.Time{}

		caption, text, border, darkMode, _ := titleBarPalette("dark")
		if state.initialized && state.darkMode == darkMode && state.usingNeutral && colorRefMaxChannelDiff(caption, state.lastCaption) <= 4 {
			return TitleBarStyle{}, false
		}
		if !state.initialized {
			state.initAt = now
		}
		state.initialized = true
		state.darkMode = darkMode
		state.lastCaption = caption
		state.usingNeutral = true
		state.lastCommitAt = now
		return TitleBarStyle{
			Caption:  caption,
			Text:     text,
			Border:   border,
			DarkMode: darkMode,
			Valid:    true,
		}, true
	}

	if state.mediaLocked {
		state.mediaLocked = false
		state.mediaSuppressed = false
		state.hasPrevSig = false
		state.hasPending = false
		state.pendingTicks = 0
		state.motionTicks = 0
		state.nonUniformTicks = 0
		state.nonUniformSince = time.Time{}
		state.quietUniformTicks = 0
		state.quietUniformSince = time.Time{}
		state.recentCommits = nil
		state.lastCommitAt = time.Time{}
	}
	return TitleBarStyle{}, false
}

// ComputeAdaptiveTitleBar maps a sampled top-strip median color and uniformity ratio to a
// Windows 11 DWM title bar style using a synthetic 700ms step clock.
func ComputeAdaptiveTitleBar(state *AdaptiveTitleBarState, median RGB, uniformRatio float64) (TitleBarStyle, bool) {
	if state == nil {
		return TitleBarStyle{}, false
	}
	if state.syntheticNow.IsZero() {
		state.syntheticNow = time.Unix(1_700_000_000, 0)
	} else {
		state.syntheticNow = state.syntheticNow.Add(700 * time.Millisecond)
	}
	var sig [topStripCols]RGB
	for i := range sig {
		sig[i] = median
	}
	return ComputeAdaptiveTitleBarSample(state, TopStripSample{
		Median:        median,
		UniformRatio:  uniformRatio,
		VerticalMatch: 1.0,
		Signature:     sig,
		Valid:         true,
	}, state.syntheticNow)
}

// ComputeAdaptiveTitleBarSample maps a full top-strip sample and timestamp to a Windows 11 DWM
// title bar style while suppressing flicker during scrolling, photo swiping, and video playback.
func ComputeAdaptiveTitleBarSample(state *AdaptiveTitleBarState, sample TopStripSample, now time.Time) (TitleBarStyle, bool) {
	if state == nil || !sample.Valid || state.mediaLocked {
		return TitleBarStyle{}, false
	}
	if now.IsZero() {
		now = time.Now()
	}

	uniform := isUniformAppBar(sample)
	luma := rgbLuma(sample.Median)

	// Initial sample on window open: commit immediately without delay.
	if !state.initialized {
		state.initialized = true
		state.initAt = now
		state.prevSig = sample.Signature
		state.hasPrevSig = true
		state.lastCommitAt = now
		darkMode := luma < 140
		if uniform {
			st := buildSolidTitleBarStyle(sample.Median, darkMode)
			state.darkMode = st.DarkMode
			state.lastCaption = st.Caption
			state.usingNeutral = false
			return st, true
		}
		st := buildNeutralTitleBarStyle(darkMode)
		state.darkMode = st.DarkMode
		state.lastCaption = st.Caption
		state.usingNeutral = true
		return st, true
	}

	meanDiff, changedRatio := 0.0, 0.0
	if state.hasPrevSig {
		meanDiff, changedRatio = signatureDiff(state.prevSig, sample.Signature)
	}
	moving := state.hasPrevSig && (meanDiff >= motionMeanDiffMin || changedRatio >= motionChangedRatioMin)
	state.prevSig = sample.Signature
	state.hasPrevSig = true

	// Media-suppression mode: stay calm until a static, uniform AppBar holds steadily.
	if state.mediaSuppressed {
		if !uniform {
			state.quietUniformTicks = 0
			state.quietUniformSince = time.Time{}
			state.hasPending = false
			return TitleBarStyle{}, false
		}
		curCap := rgbToColorRef(sample.Median.R, sample.Median.G, sample.Median.B)
		if moving {
			// Record arrival of a candidate static AppBar; stationary ticks must follow.
			state.pendingCaption = curCap
			state.quietUniformTicks = 0
			state.quietUniformSince = now
			state.hasPending = false
			return TitleBarStyle{}, false
		}
		if state.quietUniformSince.IsZero() || colorRefMaxChannelDiff(curCap, state.pendingCaption) > 10 {
			state.pendingCaption = curCap
			state.quietUniformTicks = 1
			state.quietUniformSince = now
			return TitleBarStyle{}, false
		}
		state.quietUniformTicks++
		if state.quietUniformTicks < mediaExitStableTicks || now.Sub(state.quietUniformSince) < mediaExitStableDur {
			return TitleBarStyle{}, false
		}

		// Confirmed return to a static uniform AppBar: exit suppression and apply directly.
		state.mediaSuppressed = false
		state.motionTicks = 0
		state.nonUniformTicks = 0
		state.nonUniformSince = time.Time{}
		state.quietUniformTicks = 0
		state.quietUniformSince = time.Time{}
		state.recentCommits = nil

		darkMode := resolveAdaptiveDarkMode(state.darkMode, luma)
		return commitSolidTitleBar(state, sample.Median, darkMode, now, false)
	}

	// Active frame-to-frame movement (video playback, feed scroll, photo swipe, or page transition).
	if moving {
		state.motionTicks++
		if !uniform {
			state.nonUniformTicks++
			if state.nonUniformSince.IsZero() {
				state.nonUniformSince = now
			}
			state.hasPending = false
		} else {
			// Record potential start of an intentional page transition; requires stationary follow-up ticks.
			darkMode := resolveAdaptiveDarkMode(state.darkMode, luma)
			state.hasPending = true
			state.pendingCaption = rgbToColorRef(sample.Median.R, sample.Median.G, sample.Median.B)
			state.pendingDark = darkMode
			state.pendingTicks = 0
			state.pendingSince = now
		}

		if state.motionTicks >= mediaMotionTriggerTicks {
			return enterMediaSuppression(state, now)
		}
		return TitleBarStyle{}, false
	}

	// Stationary non-uniform top strip (e.g., full-bleed photo/media paused at the top edge).
	// Hold current style instead of flipping light/dark; after sustained non-uniformity, enter suppression.
	if !uniform {
		state.motionTicks = 0
		state.hasPending = false
		state.nonUniformTicks++
		if state.nonUniformSince.IsZero() {
			state.nonUniformSince = now
		}
		if state.nonUniformTicks >= mediaNonUniformTriggerTicks && now.Sub(state.nonUniformSince) >= mediaNonUniformTriggerDur {
			return enterMediaSuppression(state, now)
		}
		return TitleBarStyle{}, false
	}

	// Stationary uniform top strip: reset motion/non-uniform counters and confirm stability before committing.
	state.motionTicks = 0
	state.nonUniformTicks = 0
	state.nonUniformSince = time.Time{}

	darkMode := resolveAdaptiveDarkMode(state.darkMode, luma)
	caption := rgbToColorRef(sample.Median.R, sample.Median.G, sample.Median.B)

	if darkMode == state.darkMode && colorRefMaxChannelDiff(caption, state.lastCaption) <= 8 {
		state.usingNeutral = false
		state.hasPending = false
		return TitleBarStyle{}, false
	}

	inStartupGrace := !state.initAt.IsZero() && now.Sub(state.initAt) <= startupGraceWindow

	if !state.hasPending || state.pendingDark != darkMode || colorRefMaxChannelDiff(caption, state.pendingCaption) > 10 {
		state.hasPending = true
		state.pendingCaption = caption
		state.pendingDark = darkMode
		state.pendingTicks = 1
		state.pendingSince = now
		return TitleBarStyle{}, false
	}
	state.pendingTicks++

	if inStartupGrace {
		if state.pendingTicks < 1 {
			return TitleBarStyle{}, false
		}
		return commitSolidTitleBar(state, sample.Median, darkMode, now, false)
	}

	needTicks := sameModeStableTicks
	minHold := sameModeMinHold
	cooldown := sameModeCooldown
	if darkMode != state.darkMode {
		needTicks = polarityStableTicks
		minHold = polarityMinHold
		cooldown = polarityCooldown
	}

	if state.pendingTicks < needTicks || now.Sub(state.pendingSince) < minHold {
		return TitleBarStyle{}, false
	}

	// Circuit breaker: repeated style changes in a short window indicate media browsing.
	pruneRecentCommits(state, now)
	if len(state.recentCommits) >= mediaBurstMaxCommits {
		return enterMediaSuppression(state, now)
	}

	if !state.lastCommitAt.IsZero() && now.Sub(state.lastCommitAt) < cooldown {
		return TitleBarStyle{}, false
	}

	return commitSolidTitleBar(state, sample.Median, darkMode, now, true)
}

func isUniformAppBar(s TopStripSample) bool {
	return s.Valid && s.UniformRatio >= uniformMinRatio && s.VerticalMatch >= verticalMinMatch
}

func rgbLuma(c RGB) float64 {
	return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
}

func resolveAdaptiveDarkMode(prevDark bool, luma float64) bool {
	if prevDark {
		return luma <= 156
	}
	return luma < 124
}

func buildSolidTitleBarStyle(c RGB, darkMode bool) TitleBarStyle {
	caption := rgbToColorRef(c.R, c.G, c.B)
	var text, border uint32
	if darkMode {
		text = rgbToColorRef(0xF4, 0xF4, 0xF5)
		border = rgbToColorRef(clampAddU8(c.R, 18), clampAddU8(c.G, 18), clampAddU8(c.B, 18))
	} else {
		text = rgbToColorRef(0x0F, 0x17, 0x2A)
		border = rgbToColorRef(clampSubU8(c.R, 26), clampSubU8(c.G, 26), clampSubU8(c.B, 26))
	}
	return TitleBarStyle{
		Caption:  caption,
		Text:     text,
		Border:   border,
		DarkMode: darkMode,
		Valid:    true,
	}
}

func buildNeutralTitleBarStyle(darkMode bool) TitleBarStyle {
	themeName := "light"
	if darkMode {
		themeName = "dark"
	}
	caption, text, border, dm, _ := titleBarPalette(themeName)
	return TitleBarStyle{
		Caption:  caption,
		Text:     text,
		Border:   border,
		DarkMode: dm,
		Valid:    true,
	}
}

func commitSolidTitleBar(state *AdaptiveTitleBarState, c RGB, darkMode bool, now time.Time, recordBurst bool) (TitleBarStyle, bool) {
	st := buildSolidTitleBarStyle(c, darkMode)
	if state.initialized && st.DarkMode == state.darkMode && colorRefMaxChannelDiff(st.Caption, state.lastCaption) <= 8 {
		state.usingNeutral = false
		state.hasPending = false
		state.pendingTicks = 0
		return TitleBarStyle{}, false
	}
	state.darkMode = st.DarkMode
	state.lastCaption = st.Caption
	state.usingNeutral = false
	state.hasPending = false
	state.pendingTicks = 0
	state.lastCommitAt = now
	if recordBurst {
		pruneRecentCommits(state, now)
		state.recentCommits = append(state.recentCommits, now)
	}
	return st, true
}

func enterMediaSuppression(state *AdaptiveTitleBarState, now time.Time) (TitleBarStyle, bool) {
	state.mediaSuppressed = true
	state.hasPending = false
	state.pendingTicks = 0
	state.quietUniformTicks = 0
	state.quietUniformSince = time.Time{}

	// Soften vivid dark brand bars to neutral dark (same polarity, no SWP_FRAMECHANGED flash),
	// while holding clean light bars steady so scrolling a light feed never flashes dark.
	if state.darkMode && !state.usingNeutral {
		st := buildNeutralTitleBarStyle(true)
		if colorRefMaxChannelDiff(st.Caption, state.lastCaption) > 8 {
			state.lastCaption = st.Caption
			state.usingNeutral = true
			state.lastCommitAt = now
			return st, true
		}
		state.usingNeutral = true
	}
	return TitleBarStyle{}, false
}

func pruneRecentCommits(state *AdaptiveTitleBarState, now time.Time) {
	if len(state.recentCommits) == 0 {
		return
	}
	kept := state.recentCommits[:0]
	for _, ts := range state.recentCommits {
		if now.Sub(ts) <= mediaBurstWindow {
			kept = append(kept, ts)
		}
	}
	state.recentCommits = kept
}

func signatureDiff(a, b [topStripCols]RGB) (meanDiff, changedRatio float64) {
	sum := 0
	changed := 0
	for i := 0; i < topStripCols; i++ {
		d := rgbMaxChannelDiff(a[i], b[i])
		sum += d
		if d > motionColDiffThreshold {
			changed++
		}
	}
	return float64(sum) / float64(topStripCols), float64(changed) / float64(topStripCols)
}

func rgbMaxChannelDiff(a, b RGB) int {
	dr := absInt(int(a.R) - int(b.R))
	dg := absInt(int(a.G) - int(b.G))
	db := absInt(int(a.B) - int(b.B))
	return max(dr, max(dg, db))
}

func colorRefMaxChannelDiff(a, b uint32) int {
	dr := absInt(int(a&0xFF) - int(b&0xFF))
	dg := absInt(int((a>>8)&0xFF) - int((b>>8)&0xFF))
	db := absInt(int((a>>16)&0xFF) - int((b>>16)&0xFF))
	return max(dr, max(dg, db))
}

func clampAddU8(v, delta uint8) uint8 {
	sum := int(v) + int(delta)
	if sum > 255 {
		return 255
	}
	return uint8(sum)
}

func clampSubU8(v, delta uint8) uint8 {
	diff := int(v) - int(delta)
	if diff < 0 {
		return 0
	}
	return uint8(diff)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
