package scrcpy

// TitleBarHostInfo describes a scrcpy host window's physical-pixel geometry and chrome flags.
type TitleBarHostInfo struct {
	HWND          uintptr
	Visible       bool
	Minimized     bool
	Zoomed        bool
	HasCaption    bool
	IsTopmost     bool
	VisRect       ScreenRect
	ClientTop     int
	HasCaptionBtn bool
	CaptionBtns   ScreenRect
	DPI           int
	TitleRuneLen  int
}

// TitleBarDockRectInput holds inputs for computing the docked control pill rectangle in physical pixels.
type TitleBarDockRectInput struct {
	VisRect         ScreenRect
	ClientTop       int
	HasCaption      bool
	HasCaptionBtns  bool
	CaptionBtns     ScreenRect
	DPI             int
	TitleRuneLen    int
	FullWidthDIP    int
	CompactWidthDIP int
	MinWidthDIP     int
	BarHeightDIP    int
}

// TitleBarDockPlacement describes the computed physical-pixel overlay rectangle and compact mode.
type TitleBarDockPlacement struct {
	Rect          ScreenRect
	Compact       bool
	HideSecondary bool
	DPI           int
	OK            bool
}

// WindowDockCallbacks receives OS window lifecycle events for tracked scrcpy windows.
type WindowDockCallbacks struct {
	OnForegroundChanged func(hwnd uintptr)
	OnMoveSizeStart     func(hwnd uintptr)
	OnMoveSizeEnd       func(hwnd uintptr)
	OnGeometryChanged   func(hwnd uintptr)
}

func mulDivInt(v, num, den int) int {
	if den <= 0 {
		return v
	}
	if v >= 0 {
		return (v*num + den/2) / den
	}
	return -((-v*num + den/2) / den)
}

// ComputeTitleBarDockRect computes a horizontally centered titlebar rectangle on the window width,
// clamped between the left title reserve and the right native Windows caption buttons, automatically
// switching from full to compact mode on narrow windows.
func ComputeTitleBarDockRect(in TitleBarDockRectInput) TitleBarDockPlacement {
	dpi := in.DPI
	if dpi <= 0 {
		dpi = 96
	}
	captionTop := in.VisRect.Top
	captionBottom := in.ClientTop
	captionH := captionBottom - captionTop
	if !in.HasCaption || captionH < mulDivInt(18, dpi, 96) || in.VisRect.Right <= in.VisRect.Left {
		return TitleBarDockPlacement{DPI: dpi}
	}

	rightGapPx := mulDivInt(6, dpi, 96)
	var slotRight int
	if in.HasCaptionBtns && in.CaptionBtns.Left > in.VisRect.Left && in.CaptionBtns.Left < in.VisRect.Right {
		slotRight = in.CaptionBtns.Left - rightGapPx
	} else {
		slotRight = in.VisRect.Right - mulDivInt(138+6, dpi, 96)
	}

	titleReserveDIP := clampInt(56+max(0, in.TitleRuneLen)*11, 104, 176)
	slotLeft := in.VisRect.Left + mulDivInt(titleReserveDIP, dpi, 96)
	availW := slotRight - slotLeft
	if availW <= 0 {
		return TitleBarDockPlacement{DPI: dpi}
	}

	fullW := mulDivInt(max(1, in.FullWidthDIP), dpi, 96)
	compactW := mulDivInt(max(1, in.CompactWidthDIP), dpi, 96)
	minW := 0
	if in.MinWidthDIP > 0 && in.MinWidthDIP < in.CompactWidthDIP {
		minW = mulDivInt(in.MinWidthDIP, dpi, 96)
	}

	var (
		wPx           int
		compact       bool
		hideSecondary bool
	)
	switch {
	case availW >= fullW:
		wPx = fullW
		compact = false
	case availW >= compactW:
		wPx = compactW
		compact = true
	case minW > 0 && availW >= minW:
		wPx = minW
		compact = true
		hideSecondary = true
	default:
		return TitleBarDockPlacement{DPI: dpi}
	}

	wantHPx := mulDivInt(max(20, in.BarHeightDIP), dpi, 96)
	minHPx := mulDivInt(20, dpi, 96)
	hPx := min(captionH-mulDivInt(2, dpi, 96), wantHPx)
	hPx = max(minHPx, min(hPx, captionH))

	bandTop := captionTop
	bandBottom := captionBottom
	if in.HasCaptionBtns &&
		in.CaptionBtns.Bottom > in.CaptionBtns.Top &&
		in.CaptionBtns.Top >= captionTop &&
		in.CaptionBtns.Bottom <= captionBottom+mulDivInt(2, dpi, 96) {
		bandTop = in.CaptionBtns.Top
		bandBottom = in.CaptionBtns.Bottom
	}
	yPx := bandTop + max(0, (bandBottom-bandTop-hPx)/2)
	if yPx+hPx > captionBottom {
		yPx = max(captionTop, captionBottom-hPx)
	}
	winCenterX := in.VisRect.Left + (in.VisRect.Right-in.VisRect.Left)/2
	xPx := clampInt(winCenterX-wPx/2, slotLeft, slotRight-wPx)

	return TitleBarDockPlacement{
		Rect: ScreenRect{
			Left:   xPx,
			Top:    yPx,
			Right:  xPx + wPx,
			Bottom: yPx + hPx,
		},
		Compact:       compact,
		HideSecondary: hideSecondary,
		DPI:           dpi,
		OK:            true,
	}
}
