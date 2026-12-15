package scrcpy

import (
	"math"
	"testing"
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

func TestAnalyzeTopStripBGRA(t *testing.T) {
	// Invalid dimensions rejected cleanly.
	if _, _, ok := AnalyzeTopStripBGRA(make([]byte, 30*8*4), 30, 8); ok {
		t.Fatal("expected narrow strip to fail")
	}
	if _, _, ok := AnalyzeTopStripBGRA(make([]byte, 64*3*4), 64, 3); ok {
		t.Fatal("expected short strip to fail")
	}

	// Solid dark bar with a few bright icon/text outlier columns still yields background median.
	buf := makeTopStripBGRA(100, 8, RGB{R: 0x1B, G: 0x19, B: 0x18})
	for _, y := range []int{2, 5} {
		for _, x := range []int{15, 50, 85} {
			idx := (y*100 + x) * 4
			buf[idx] = 0xFF
			buf[idx+1] = 0xFF
			buf[idx+2] = 0xFF
		}
	}
	med, ratio, ok := AnalyzeTopStripBGRA(buf, 100, 8)
	if !ok || med != (RGB{R: 0x1B, G: 0x19, B: 0x18}) || ratio < 0.85 {
		t.Fatalf("dark strip with outliers got med=%+v ratio=%.2f ok=%v", med, ratio, ok)
	}

	// Non-uniform noisy video strip yields low uniformRatio (< 0.65).
	busy := make([]byte, 120*8*4)
	for y := 0; y < 8; y++ {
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
	_, busyRatio, okBusy := AnalyzeTopStripBGRA(busy, 120, 8)
	if !okBusy || busyRatio >= 0.65 {
		t.Fatalf("expected busy strip uniformRatio < 0.65, got %.2f (ok=%v)", busyRatio, okBusy)
	}
}

func TestComputeAdaptiveTitleBar(t *testing.T) {
	var state AdaptiveTitleBarState

	// 1. Solid dark (#1B1918) -> dark mode matching exact caption and light text.
	st, changed := ComputeAdaptiveTitleBar(&state, RGB{0x1B, 0x19, 0x18}, 0.95)
	if !changed || !st.Valid || !st.DarkMode || st.Caption != rgbToColorRef(0x1B, 0x19, 0x18) || st.Text != rgbToColorRef(0xF4, 0xF4, 0xF5) {
		t.Fatalf("dark solid style mismatch: %+v changed=%v", st, changed)
	}

	// 2. Small H.264 compression jitter (<= 6 per channel) is suppressed.
	if _, ch := ComputeAdaptiveTitleBar(&state, RGB{0x1E, 0x1C, 0x1A}, 0.92); ch {
		t.Fatal("expected small jitter within +-6 to be suppressed")
	}

	// 3. Luminance hysteresis in dark mode: mid-gray luma ~145 (< 152) keeps darkMode=true.
	stMid, chMid := ComputeAdaptiveTitleBar(&state, RGB{145, 145, 145}, 0.95)
	if !chMid || !stMid.DarkMode {
		t.Fatalf("expected hysteresis around luma 145 to keep DarkMode=true, got %+v ch=%v", stMid, chMid)
	}

	// 4. Solid light (#EDEDED, luma 237 > 152) flips to light mode with dark text.
	stLight, chLight := ComputeAdaptiveTitleBar(&state, RGB{0xED, 0xED, 0xED}, 0.98)
	if !chLight || stLight.DarkMode || stLight.Caption != rgbToColorRef(0xED, 0xED, 0xED) || stLight.Text != rgbToColorRef(0x0F, 0x17, 0x2A) {
		t.Fatalf("light solid style mismatch: %+v changed=%v", stLight, chLight)
	}

	// 5. Luminance hysteresis in light mode: mid-gray luma ~135 (> 128) keeps darkMode=false.
	stMidL, chMidL := ComputeAdaptiveTitleBar(&state, RGB{135, 135, 135}, 0.95)
	if !chMidL || stMidL.DarkMode {
		t.Fatalf("expected hysteresis around luma 135 to keep DarkMode=false, got %+v ch=%v", stMidL, chMidL)
	}

	// 6. Solid colored brand header (#1677FF, luma ~109 < 128) flips darkMode=true and matches exact brand blue.
	stBlue, chBlue := ComputeAdaptiveTitleBar(&state, RGB{0x16, 0x77, 0xFF}, 0.95)
	if !chBlue || !stBlue.DarkMode || stBlue.Caption != rgbToColorRef(0x16, 0x77, 0xFF) || stBlue.Text != rgbToColorRef(0xF4, 0xF4, 0xF5) {
		t.Fatalf("colored header style mismatch: %+v changed=%v", stBlue, chBlue)
	}

	// 7. Solid white (#FFFFFF) -> light mode with dark text and subtle darker border.
	stWhite, chWhite := ComputeAdaptiveTitleBar(&state, RGB{0xFF, 0xFF, 0xFF}, 1.0)
	if !chWhite || stWhite.DarkMode || stWhite.Caption != rgbToColorRef(0xFF, 0xFF, 0xFF) || stWhite.Border != rgbToColorRef(0xE5, 0xE5, 0xE5) {
		t.Fatalf("white header style mismatch: %+v changed=%v", stWhite, chWhite)
	}

	// 8. Busy non-uniform top strip snaps to neutral palette with 2-tick debounce on dark/light flips.
	if _, ch := ComputeAdaptiveTitleBar(&state, RGB{30, 30, 30}, 0.30); ch {
		t.Fatal("expected 1st busy dark tick after light state to debounce and hold")
	}
	stBusyDark, chBusyDark := ComputeAdaptiveTitleBar(&state, RGB{30, 30, 30}, 0.30)
	wantDarkCap, _, _, _, _ := titleBarPalette("dark")
	if !chBusyDark || !stBusyDark.DarkMode || stBusyDark.Caption != wantDarkCap {
		t.Fatalf("expected 2nd busy dark tick to commit neutral dark palette, got %+v ch=%v", stBusyDark, chBusyDark)
	}

	// Subsequent non-uniform dark ticks within threshold suppress redundant updates.
	if _, ch := ComputeAdaptiveTitleBar(&state, RGB{40, 40, 40}, 0.25); ch {
		t.Fatal("expected repeated busy dark tick not to re-emit neutral dark")
	}

	// Verify helper clamping.
	if math.Abs(float64(clampAddU8(250, 18))-255) != 0 || clampSubU8(10, 26) != 0 {
		t.Fatal("byte clamp helper out of range")
	}
}
