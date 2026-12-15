package scrcpy

import "slices"

// RGB represents an 8-bit sRGB color.
type RGB struct {
	R uint8
	G uint8
	B uint8
}

// TitleBarStyle holds Win32 COLORREF values and dark-mode state for DwmSetWindowAttribute.
type TitleBarStyle struct {
	Caption  uint32
	Text     uint32
	Border   uint32
	DarkMode bool
	Valid    bool
}

// AdaptiveTitleBarState tracks hysteresis, jitter suppression, and transition debouncing
// across periodic top-strip pixel samples.
type AdaptiveTitleBarState struct {
	initialized  bool
	darkMode     bool
	lastCaption  uint32
	pendingDark  bool
	pendingCount int
}

// AnalyzeTopStripBGRA samples 2 rows near the top edge of a top-down 32bpp BGRA strip
// and returns the per-channel median RGB plus the fraction of uniform samples within ±24 per channel.
func AnalyzeTopStripBGRA(bgra []byte, width, height int) (median RGB, uniformRatio float64, ok bool) {
	if width < 32 || height < 4 || len(bgra) < width*height*4 {
		return RGB{}, 0, false
	}

	y0 := min(2, height-1)
	y1 := min(5, height-1)
	rows := []int{y0}
	if y1 != y0 {
		rows = append(rows, y1)
	}

	xStart := int(float64(width) * 0.08)
	xEnd := int(float64(width) * 0.92)
	if xEnd <= xStart {
		xStart = 0
		xEnd = width - 1
	}

	const cols = 24
	total := len(rows) * cols
	rs := make([]uint8, 0, total)
	gs := make([]uint8, 0, total)
	bs := make([]uint8, 0, total)
	samples := make([]RGB, 0, total)

	for _, y := range rows {
		rowBase := y * width * 4
		for i := 0; i < cols; i++ {
			x := xStart + (xEnd-xStart)*i/(cols-1)
			if x >= width {
				x = width - 1
			}
			idx := rowBase + x*4
			b := bgra[idx]
			g := bgra[idx+1]
			r := bgra[idx+2]
			rs = append(rs, r)
			gs = append(gs, g)
			bs = append(bs, b)
			samples = append(samples, RGB{R: r, G: g, B: b})
		}
	}

	if len(samples) == 0 {
		return RGB{}, 0, false
	}

	slices.Sort(rs)
	slices.Sort(gs)
	slices.Sort(bs)
	mid := len(samples) / 2
	median = RGB{
		R: rs[mid],
		G: gs[mid],
		B: bs[mid],
	}

	uniformCount := 0
	for _, s := range samples {
		dr := absInt(int(s.R) - int(median.R))
		dg := absInt(int(s.G) - int(median.G))
		db := absInt(int(s.B) - int(median.B))
		if max(dr, max(dg, db)) <= 24 {
			uniformCount++
		}
	}

	uniformRatio = float64(uniformCount) / float64(len(samples))
	return median, uniformRatio, true
}

// ComputeAdaptiveTitleBar maps a sampled top-strip median color and uniformity ratio to a
// Windows 11 DWM title bar style, returning changed=false when jitter/debounce suppresses updates.
func ComputeAdaptiveTitleBar(state *AdaptiveTitleBarState, median RGB, uniformRatio float64) (TitleBarStyle, bool) {
	if state == nil {
		return TitleBarStyle{}, false
	}

	luma := 0.2126*float64(median.R) + 0.7152*float64(median.G) + 0.0722*float64(median.B)

	if uniformRatio >= 0.65 {
		var darkMode bool
		if !state.initialized {
			darkMode = luma < 140
		} else if state.darkMode {
			darkMode = luma <= 152
		} else {
			darkMode = luma < 128
		}
		state.pendingCount = 0

		caption := rgbToColorRef(median.R, median.G, median.B)
		var text, border uint32
		if darkMode {
			text = rgbToColorRef(0xF4, 0xF4, 0xF5)
			border = rgbToColorRef(clampAddU8(median.R, 18), clampAddU8(median.G, 18), clampAddU8(median.B, 18))
		} else {
			text = rgbToColorRef(0x0F, 0x17, 0x2A)
			border = rgbToColorRef(clampSubU8(median.R, 26), clampSubU8(median.G, 26), clampSubU8(median.B, 26))
		}

		if state.initialized && darkMode == state.darkMode && colorRefMaxChannelDiff(caption, state.lastCaption) <= 6 {
			return TitleBarStyle{}, false
		}
		state.initialized = true
		state.darkMode = darkMode
		state.lastCaption = caption
		return TitleBarStyle{
			Caption:  caption,
			Text:     text,
			Border:   border,
			DarkMode: darkMode,
			Valid:    true,
		}, true
	}

	var wantDark bool
	if !state.initialized {
		wantDark = luma < 140
	} else if state.darkMode {
		wantDark = luma <= 160
	} else {
		wantDark = luma < 115
	}

	if state.initialized && wantDark != state.darkMode {
		if state.pendingCount > 0 && state.pendingDark == wantDark {
			state.pendingCount++
		} else {
			state.pendingDark = wantDark
			state.pendingCount = 1
		}
		if state.pendingCount < 2 {
			return TitleBarStyle{}, false
		}
	}
	state.pendingCount = 0

	themeName := "light"
	if wantDark {
		themeName = "dark"
	}
	caption, text, border, darkMode, _ := titleBarPalette(themeName)
	if state.initialized && darkMode == state.darkMode && colorRefMaxChannelDiff(caption, state.lastCaption) <= 6 {
		return TitleBarStyle{}, false
	}

	state.initialized = true
	state.darkMode = darkMode
	state.lastCaption = caption
	return TitleBarStyle{
		Caption:  caption,
		Text:     text,
		Border:   border,
		DarkMode: darkMode,
		Valid:    true,
	}, true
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
