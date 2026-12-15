package scrcpy

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	// DefaultDisplayDPI is the factory default virtual display density.
	DefaultDisplayDPI = 200
	// DefaultWindowScale is the recommended initial virtual display fill fraction (90% of work area height)
	// so rounded window borders/shadows stay intact and multi-window staggering has vertical headroom.
	DefaultWindowScale = 0.90
	// MaxDefaultDisplayHeight caps the automatic 4:5 default height on 4K+ monitors so 200 DPI stays legible.
	MaxDefaultDisplayHeight = 1440
	// MinDisplayDim is the lower bound (px) when scaling virtual display dimensions.
	MinDisplayDim = 320
	// MaxDisplayDim is the upper bound (px) when scaling virtual display dimensions.
	MaxDisplayDim = 3840
	// MinDisplayDPI is the lower bound for virtual display DPI adjustments.
	MinDisplayDPI = 120
	// MaxDisplayDPI is the upper bound for virtual display DPI adjustments.
	MaxDisplayDPI = 480
)

// DisplaySpec represents a parsed scrcpy display spec `[WxH][/DPI]`.
type DisplaySpec struct {
	Width  int
	Height int
	DPI    int
}

type canonicalRatio struct {
	label string
	w, h  int
}

var canonicalRatios = []canonicalRatio{
	{label: "1:1", w: 1, h: 1},
	{label: "4:5", w: 4, h: 5},
	{label: "3:4", w: 3, h: 4},
	{label: "2:3", w: 2, h: 3},
	{label: "5:9", w: 5, h: 9},
	{label: "4:3", w: 4, h: 3},
	{label: "16:10", w: 16, h: 10},
	{label: "16:9", w: 16, h: 9},
}

// ParseDisplaySpec parses a display string `[WxH][/DPI]`.
func ParseDisplaySpec(raw string) (DisplaySpec, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DisplaySpec{}, false
	}

	var spec DisplaySpec
	sizePart := s
	if slash := strings.IndexByte(s, '/'); slash >= 0 {
		sizePart = strings.TrimSpace(s[:slash])
		dpiPart := strings.TrimSpace(s[slash+1:])
		if dpiPart == "" || strings.ContainsRune(dpiPart, '/') {
			return DisplaySpec{}, false
		}
		dpi, err := strconv.Atoi(dpiPart)
		if err != nil || dpi <= 0 {
			return DisplaySpec{}, false
		}
		spec.DPI = dpi
	}

	if sizePart != "" {
		xIdx := strings.IndexAny(sizePart, "xX")
		if xIdx <= 0 {
			return DisplaySpec{}, false
		}
		w, errW := strconv.Atoi(strings.TrimSpace(sizePart[:xIdx]))
		h, errH := strconv.Atoi(strings.TrimSpace(sizePart[xIdx+1:]))
		if errW != nil || errH != nil || w <= 0 || h <= 0 {
			return DisplaySpec{}, false
		}
		spec.Width = w
		spec.Height = h
	}

	if spec.Width <= 0 && spec.DPI <= 0 {
		return DisplaySpec{}, false
	}
	return spec, true
}

// Format formats DisplaySpec as `WxH/DPI`, `WxH`, `/DPI`, or empty string.
func (s DisplaySpec) Format() string {
	switch {
	case s.Width > 0 && s.Height > 0 && s.DPI > 0:
		return fmt.Sprintf("%dx%d/%d", s.Width, s.Height, s.DPI)
	case s.Width > 0 && s.Height > 0:
		return fmt.Sprintf("%dx%d", s.Width, s.Height)
	case s.DPI > 0:
		return fmt.Sprintf("/%d", s.DPI)
	default:
		return ""
	}
}

func defaultBaseSpec() DisplaySpec {
	return DisplaySpec{Width: 864, Height: 1296, DPI: DefaultDisplayDPI}
}

// RecommendedDefaultDisplay returns a 2:3 200-DPI spec sized to DefaultWindowScale (90%) of maxW×maxH
// (and capped at MaxDefaultDisplayHeight on 4K+ screens), falling back to 864x1296/200 when screen bounds
// are unavailable.
func RecommendedDefaultDisplay(maxW, maxH int, hasBounds bool) string {
	if !hasBounds || maxW <= 0 || maxH <= 0 {
		return defaultBaseSpec().Format()
	}
	nw, nh := SizeForRatioInBounds(2, 3, maxW, maxH, DefaultWindowScale)
	if nh > MaxDefaultDisplayHeight {
		nw, nh = SizeForRatioInBounds(2, 3, maxW, MaxDefaultDisplayHeight, 1.00)
	}
	return DisplaySpec{Width: nw, Height: nh, DPI: DefaultDisplayDPI}.Format()
}

func resolveEditableSpec(raw, fallback string, requireDims bool) DisplaySpec {
	if spec, ok := ParseDisplaySpec(raw); ok {
		if !requireDims || (spec.Width > 0 && spec.Height > 0) {
			return spec
		}
		if fb, fbOK := ParseDisplaySpec(fallback); fbOK && fb.Width > 0 && fb.Height > 0 {
			spec.Width = fb.Width
			spec.Height = fb.Height
			return spec
		}
		base := defaultBaseSpec()
		spec.Width = base.Width
		spec.Height = base.Height
		return spec
	}
	if fb, fbOK := ParseDisplaySpec(fallback); fbOK {
		if !requireDims || (fb.Width > 0 && fb.Height > 0) {
			return fb
		}
	}
	return defaultBaseSpec()
}

func effectiveBounds(maxW, maxH int) (int, int) {
	if maxW <= 0 || maxH <= 0 {
		return 1600, 1000
	}
	return maxW, maxH
}

// DisplayMatchesRatio reports whether raw's width/height ratio matches baseW:baseH within 2%.
func DisplayMatchesRatio(raw string, baseW, baseH int) bool {
	if baseW <= 0 || baseH <= 0 {
		return false
	}
	spec, ok := ParseDisplaySpec(raw)
	if !ok || spec.Width <= 0 || spec.Height <= 0 {
		return false
	}
	target := float64(baseW) / float64(baseH)
	actual := float64(spec.Width) / float64(spec.Height)
	return math.Abs(actual-target)/target <= 0.02
}

// SizeForRatioInBounds computes 8px-aligned pixel dimensions for baseW:baseH occupying frac of maxW×maxH.
func SizeForRatioInBounds(baseW, baseH, maxW, maxH int, frac float64) (int, int) {
	if baseW <= 0 || baseH <= 0 {
		return 0, 0
	}
	maxW, maxH = effectiveBounds(maxW, maxH)
	if frac < 0.35 {
		frac = 0.35
	} else if frac > 1.0 {
		frac = 1.0
	}

	fitScale := min(float64(maxW)/float64(baseW), float64(maxH)/float64(baseH))
	scale := fitScale * frac
	nw := int(math.Floor(float64(baseW)*scale)) &^ 7
	nh := int(math.Floor(float64(baseH)*scale)) &^ 7

	minW := min(MinDisplayDim, maxW&^7)
	minH := min(MinDisplayDim, maxH&^7)
	if minW < 160 {
		minW = min(160, maxW)
	}
	if minH < 160 {
		minH = min(160, maxH)
	}
	nw = clampInt(nw, minW, maxW)
	nh = clampInt(nh, minH, maxH)
	return nw, nh
}

// DisplayWindowScale reports how much of maxW×maxH the display's limiting dimension fills.
func DisplayWindowScale(raw string, maxW, maxH int) (float64, bool) {
	spec, ok := ParseDisplaySpec(raw)
	if !ok || spec.Width <= 0 || spec.Height <= 0 {
		return 0, false
	}
	maxW, maxH = effectiveBounds(maxW, maxH)
	return max(float64(spec.Width)/float64(maxW), float64(spec.Height)/float64(maxH)), true
}

// DisplayMatchesWindowScale reports whether raw's window fill fraction is within ±4% of targetFrac.
func DisplayMatchesWindowScale(raw string, targetFrac float64, maxW, maxH int) bool {
	frac, ok := DisplayWindowScale(raw, maxW, maxH)
	return ok && math.Abs(frac-targetFrac) <= 0.04
}

// ApplyDisplayRatioInBounds switches to baseW:baseH while keeping the current window fill fraction and DPI.
func ApplyDisplayRatioInBounds(raw string, baseW, baseH, maxW, maxH int, defaultFrac float64, fallbackDPI int) string {
	frac := defaultFrac
	if frac <= 0 {
		frac = DefaultWindowScale
	}
	if curFrac, ok := DisplayWindowScale(raw, maxW, maxH); ok {
		frac = min(max(curFrac, 0.50), 1.00)
	}

	nw, nh := SizeForRatioInBounds(baseW, baseH, maxW, maxH, frac)
	if spec, ok := ParseDisplaySpec(raw); ok {
		return DisplaySpec{Width: nw, Height: nh, DPI: spec.DPI}.Format()
	}
	dpi := fallbackDPI
	if dpi <= 0 {
		dpi = DefaultDisplayDPI
	}
	return DisplaySpec{Width: nw, Height: nh, DPI: dpi}.Format()
}

// SetDisplayWindowScale changes window size to frac of maxW×maxH while keeping aspect ratio and DPI unchanged.
func SetDisplayWindowScale(raw string, frac float64, maxW, maxH int, fallback string) string {
	spec := resolveEditableSpec(raw, fallback, true)
	baseW, baseH := spec.Width, spec.Height
	actual := float64(spec.Width) / float64(spec.Height)
	for _, r := range canonicalRatios {
		target := float64(r.w) / float64(r.h)
		if math.Abs(actual-target)/target <= 0.02 {
			baseW, baseH = r.w, r.h
			break
		}
	}
	nw, nh := SizeForRatioInBounds(baseW, baseH, maxW, maxH, frac)
	spec.Width = nw
	spec.Height = nh
	return spec.Format()
}

// SetDisplayDPI applies a clamped DPI value onto raw (falling back to fallback or 864x1296/200).
func SetDisplayDPI(raw string, dpi int, fallback string) string {
	spec := resolveEditableSpec(raw, fallback, false)
	spec.DPI = clampInt(dpi, MinDisplayDPI, MaxDisplayDPI)
	return spec.Format()
}

// StepDisplayDPI steps raw's DPI by delta, defaulting missing DPI to DefaultDisplayDPI before stepping.
func StepDisplayDPI(raw string, delta int, fallback string) string {
	spec := resolveEditableSpec(raw, fallback, false)
	curDPI := spec.DPI
	if curDPI <= 0 {
		curDPI = DefaultDisplayDPI
	}
	spec.DPI = clampInt(curDPI+delta, MinDisplayDPI, MaxDisplayDPI)
	return spec.Format()
}

// ClampDisplayToBounds shrinks oversized width/height proportionally inside bounds while preserving DPI.
func ClampDisplayToBounds(dispSpec string, maxW, maxH int) string {
	if maxW <= 0 || maxH <= 0 {
		return dispSpec
	}
	spec, ok := ParseDisplaySpec(dispSpec)
	if !ok || spec.Width <= 0 || spec.Height <= 0 {
		return dispSpec
	}
	if spec.Width <= maxW && spec.Height <= maxH {
		return dispSpec
	}

	ratio := min(float64(maxW)/float64(spec.Width), float64(maxH)/float64(spec.Height))
	spec.Width = max(160, int(math.Floor(float64(spec.Width)*ratio))&^7)
	spec.Height = max(160, int(math.Floor(float64(spec.Height)*ratio))&^7)
	return spec.Format()
}

// IsLandscapeDisplay reports whether a display spec `WxH[/DPI]` has width > height.
func IsLandscapeDisplay(disp string) bool {
	spec, ok := ParseDisplaySpec(disp)
	return ok && spec.Width > 0 && spec.Height > 0 && spec.Width > spec.Height
}

// FormatAspectRatio returns a canonical ratio label (e.g. "1:1", "4:5", "16:9") or simplified integer ratio.
func FormatAspectRatio(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	actual := float64(w) / float64(h)
	for _, r := range canonicalRatios {
		target := float64(r.w) / float64(r.h)
		if math.Abs(actual-target)/target <= 0.02 {
			return r.label
		}
	}
	g := gcdInt(w, h)
	rw, rh := w/g, h/g
	if rw <= 21 && rh <= 21 {
		return fmt.Sprintf("%d:%d", rw, rh)
	}
	return fmt.Sprintf("%.2f:1", actual)
}

func gcdInt(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a < 0 {
		return -a
	}
	if a == 0 {
		return 1
	}
	return a
}
