package scrcpy

import "testing"

func TestParseAndFormatDisplaySpec(t *testing.T) {
	cases := []struct {
		raw    string
		wantOK bool
		want   DisplaySpec
		fmt    string
	}{
		{"1080x1080/240", true, DisplaySpec{1080, 1080, 240}, "1080x1080/240"},
		{" 960X1200 / 200 ", true, DisplaySpec{960, 1200, 200}, "960x1200/200"},
		{"720x1080", true, DisplaySpec{720, 1080, 0}, "720x1080"},
		{"/280", true, DisplaySpec{0, 0, 280}, "/280"},
		{"", false, DisplaySpec{}, ""},
		{"跟随全局默认", false, DisplaySpec{}, ""},
		{"1080x1080/", false, DisplaySpec{}, ""},
		{"1080x1080/240/1", false, DisplaySpec{}, ""},
		{"0x1080/240", false, DisplaySpec{}, ""},
		{"1080x-1/240", false, DisplaySpec{}, ""},
		{"1080", false, DisplaySpec{}, ""},
	}
	for _, tc := range cases {
		got, ok := ParseDisplaySpec(tc.raw)
		if ok != tc.wantOK {
			t.Fatalf("ParseDisplaySpec(%q) ok=%v, want %v", tc.raw, ok, tc.wantOK)
		}
		if ok && got != tc.want {
			t.Fatalf("ParseDisplaySpec(%q) = %+v, want %+v", tc.raw, got, tc.want)
		}
		if ok && got.Format() != tc.fmt {
			t.Fatalf("Format(%+v) = %q, want %q", got, got.Format(), tc.fmt)
		}
	}
}

func TestSizeForRatioInBoundsAndWindowScale(t *testing.T) {
	const maxW, maxH = 1790, 1010

	squareTiers := []struct {
		frac float64
		w, h int
	}{
		{0.65, 656, 656},
		{0.80, 808, 808},
		{0.90, 904, 904},
		{1.00, 1008, 1008},
	}
	for _, tc := range squareTiers {
		w, h := SizeForRatioInBounds(1080, 1080, maxW, maxH, tc.frac)
		if w != tc.w || h != tc.h {
			t.Fatalf("1:1 at %.2f = %dx%d, want %dx%d", tc.frac, w, h, tc.w, tc.h)
		}
	}

	tabletTiers := []struct {
		frac float64
		w, h int
	}{
		{0.65, 520, 656},
		{0.80, 640, 808},
		{0.90, 720, 904},
		{1.00, 808, 1008},
	}
	for _, tc := range tabletTiers {
		w, h := SizeForRatioInBounds(960, 1200, maxW, maxH, tc.frac)
		if w != tc.w || h != tc.h {
			t.Fatalf("4:5 at %.2f = %dx%d, want %dx%d", tc.frac, w, h, tc.w, tc.h)
		}
	}

	if !DisplayMatchesWindowScale("656x656/240", 0.65, maxW, maxH) {
		t.Fatal("expected 656x656/240 to match 65% window scale")
	}
	if !DisplayMatchesWindowScale("808x808/240", 0.80, maxW, maxH) {
		t.Fatal("expected 808x808/240 to match 80% window scale")
	}
	if !DisplayMatchesWindowScale("904x904/240", 0.90, maxW, maxH) {
		t.Fatal("expected 904x904/240 to match 90% window scale")
	}
	if !DisplayMatchesWindowScale("1008x1008/240", 1.00, maxW, maxH) {
		t.Fatal("expected 1008x1008/240 to match 100% window scale")
	}
	if DisplayMatchesWindowScale("1312x1312/160", 1.00, maxW, maxH) ||
		DisplayMatchesWindowScale("1312x1312/160", 0.90, maxW, maxH) ||
		DisplayMatchesWindowScale("1312x1312/160", 0.80, maxW, maxH) ||
		DisplayMatchesWindowScale("1312x1312/160", 0.65, maxW, maxH) {
		t.Fatal("expected oversized 1312x1312/160 not to match any safe window tier")
	}
}

func TestOrthogonalRatioWindowScaleAndDPI(t *testing.T) {
	const maxW, maxH = 1790, 1010

	// Switching ratio preserves both current window scale and DPI, and pulls oversized specs inside bounds.
	if got := ApplyDisplayRatioInBounds("656x656/280", 960, 1200, maxW, maxH, 0.80, 240); got != "520x656/280" {
		t.Fatalf("ApplyDisplayRatioInBounds preserving scale+DPI failed: got %q, want %q", got, "520x656/280")
	}
	if got := ApplyDisplayRatioInBounds("1312x1312/160", 960, 1200, maxW, maxH, 0.80, 240); got != "808x1008/160" {
		t.Fatalf("ApplyDisplayRatioInBounds clamping oversized failed: got %q, want %q", got, "808x1008/160")
	}
	if got := ApplyDisplayRatioInBounds("1080x1080", 864, 1152, maxW, maxH, 0.80, 240); got != "752x1008" {
		t.Fatalf("ApplyDisplayRatioInBounds omitted DPI failed: got %q, want %q", got, "752x1008")
	}
	if got := ApplyDisplayRatioInBounds("跟随全局默认", 960, 1200, maxW, maxH, 0.80, 280); got != "640x808/280" {
		t.Fatalf("ApplyDisplayRatioInBounds follow-global failed: got %q, want %q", got, "640x808/280")
	}
	if got := ApplyDisplayRatioInBounds("跟随全局默认", 960, 1200, maxW, maxH, 0, 280); got != "720x904/280" {
		t.Fatalf("ApplyDisplayRatioInBounds default scale failed: got %q, want %q", got, "720x904/280")
	}

	// Changing window scale keeps DPI untouched and avoids drift across repeated cycles.
	cur := "520x656/280"
	cur = SetDisplayWindowScale(cur, 1.00, maxW, maxH, "1080x1080/240")
	if cur != "808x1008/280" {
		t.Fatalf("SetDisplayWindowScale 1.00 failed: got %q", cur)
	}
	cur = SetDisplayWindowScale(cur, 0.80, maxW, maxH, "1080x1080/240")
	if cur != "640x808/280" {
		t.Fatalf("SetDisplayWindowScale 0.80 failed: got %q", cur)
	}
	cur = SetDisplayWindowScale(cur, 0.65, maxW, maxH, "1080x1080/240")
	if cur != "520x656/280" {
		t.Fatalf("SetDisplayWindowScale round-trip 0.65 failed: got %q", cur)
	}

	// DPI controls preserve physical pixel dimensions.
	if got := SetDisplayDPI("640x808/240", 280, "1080x1080/240"); got != "640x808/280" {
		t.Fatalf("SetDisplayDPI failed: got %q", got)
	}
	if got := SetDisplayDPI("640x808/240", 900, "1080x1080/240"); got != "640x808/480" {
		t.Fatalf("SetDisplayDPI max clamp failed: got %q", got)
	}
	if got := StepDisplayDPI("640x808/280", 20, "1080x1080/240"); got != "640x808/300" {
		t.Fatalf("StepDisplayDPI +20 failed: got %q", got)
	}
	if got := StepDisplayDPI("640x808", -20, "1152x1440/200"); got != "640x808/180" {
		t.Fatalf("StepDisplayDPI missing DPI default failed: got %q", got)
	}
	if got := StepDisplayDPI("640x808/120", -20, "1152x1440/200"); got != "640x808/120" {
		t.Fatalf("StepDisplayDPI min clamp failed: got %q", got)
	}

	// RecommendedDefaultDisplay computes 2:3 90%-height 200-DPI sizes capped at MaxDefaultDisplayHeight on 4K+.
	if got := RecommendedDefaultDisplay(1790, 1010, true); got != "600x904/200" || !DisplayMatchesWindowScale(got, DefaultWindowScale, 1790, 1010) {
		t.Fatalf("RecommendedDefaultDisplay 1080p = %q, want %q (~90%%)", got, "600x904/200")
	}
	if got := RecommendedDefaultDisplay(1856, 1160, true); got != "696x1040/200" || !DisplayMatchesWindowScale(got, DefaultWindowScale, 1856, 1160) {
		t.Fatalf("RecommendedDefaultDisplay desktop = %q, want %q (~90%%)", got, "696x1040/200")
	}
	if got := RecommendedDefaultDisplay(2556, 1356, true); got != "808x1216/200" || !DisplayMatchesWindowScale(got, DefaultWindowScale, 2556, 1356) {
		t.Fatalf("RecommendedDefaultDisplay 1440p = %q, want %q (~90%%)", got, "808x1216/200")
	}
	if got := RecommendedDefaultDisplay(3836, 2040, true); got != "960x1440/200" {
		t.Fatalf("RecommendedDefaultDisplay 4K cap = %q, want %q", got, "960x1440/200")
	}
	if got := RecommendedDefaultDisplay(0, 0, false); got != "864x1296/200" {
		t.Fatalf("RecommendedDefaultDisplay fallback = %q, want %q", got, "864x1296/200")
	}
	if !IsLandscapeDisplay("1600x900/200") || IsLandscapeDisplay("696x1040/200") || IsLandscapeDisplay("1080x1080/200") {
		t.Fatal("unexpected IsLandscapeDisplay classification")
	}

	// ClampDisplayToBounds shrinks oversized pixels while preserving DPI.
	if got := ClampDisplayToBounds("1312x1312/160", maxW, maxH); got != "1008x1008/160" {
		t.Fatalf("ClampDisplayToBounds 1312x1312/160 failed: got %q, want %q", got, "1008x1008/160")
	}
	if got := ClampDisplayToBounds("960x1200/240", maxW, maxH); got != "808x1008/240" {
		t.Fatalf("ClampDisplayToBounds 960x1200/240 failed: got %q, want %q", got, "808x1008/240")
	}
	if got := ClampDisplayToBounds("720x1080/240", maxW, 1100); got != "720x1080/240" {
		t.Fatalf("ClampDisplayToBounds no-op failed: got %q", got)
	}

	if got := FormatAspectRatio(1008, 1008); got != "1:1" {
		t.Fatalf("FormatAspectRatio 1008x1008 = %q", got)
	}
	if got := FormatAspectRatio(808, 1008); got != "4:5" {
		t.Fatalf("FormatAspectRatio 808x1008 = %q", got)
	}
	if got := FormatAspectRatio(1000, 1300); got != "10:13" {
		t.Fatalf("FormatAspectRatio 1000x1300 = %q", got)
	}
}
