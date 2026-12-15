package scrcpy

import "testing"

func TestComputeTitleBarDockRect(t *testing.T) {
	// 1. Wide 4:5 window at 100% DPI: centered on window width with interactive blank areas on both sides.
	wide := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 100, Top: 40, Right: 920, Bottom: 1040},
		ClientTop:       72,
		HasCaption:      true,
		HasCaptionBtns:  true,
		CaptionBtns:     ScreenRect{Left: 782, Top: 40, Right: 920, Bottom: 72},
		DPI:             96,
		TitleRuneLen:    6,
		FullWidthDIP:    210,
		CompactWidthDIP: 100,
		BarHeightDIP:    26,
	})
	if !wide.OK || wide.Compact {
		t.Fatalf("expected wide window full dock, got %+v", wide)
	}
	if wide.Rect.Left != 405 || wide.Rect.Right != 615 || wide.Rect.Top != 43 || wide.Rect.Bottom != 69 {
		t.Fatalf("unexpected wide centered dock rect at 96 DPI: %+v", wide.Rect)
	}
	if wide.Rect.Left <= 222 || wide.Rect.Right >= 776 {
		t.Fatalf("expected blank titlebar space on both left and right sides: %+v", wide.Rect)
	}

	// 2. Narrow portrait window at 125% DPI (120): auto-collapses into compact pill without hitting title.
	narrow := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 0, Top: 0, Right: 480, Bottom: 900},
		ClientTop:       40,
		HasCaption:      true,
		HasCaptionBtns:  true,
		CaptionBtns:     ScreenRect{Left: 308, Top: 0, Right: 480, Bottom: 40},
		DPI:             120,
		TitleRuneLen:    4,
		FullWidthDIP:    210,
		CompactWidthDIP: 96,
		BarHeightDIP:    26,
	})
	if !narrow.OK || !narrow.Compact {
		t.Fatalf("expected narrow portrait window compact dock, got %+v", narrow)
	}
	wantW := mulDivInt(96, 120, 96)
	if narrow.Rect.Right-narrow.Rect.Left != wantW {
		t.Fatalf("expected scaled compact width %d px at 125%% DPI, got %d (%+v)", wantW, narrow.Rect.Right-narrow.Rect.Left, narrow.Rect)
	}
	if narrow.Rect.Left != 180 || narrow.Rect.Right != 300 {
		t.Fatalf("unexpected compact dock horizontal placement: %+v", narrow.Rect)
	}

	// 3. High DPI 150% (144) & 200% (192) scaling + missing caption button bounds fallback.
	for _, dpi := range []int{144, 192} {
		capH := mulDivInt(32, dpi, 96)
		winW := mulDivInt(800, dpi, 96)
		p := ComputeTitleBarDockRect(TitleBarDockRectInput{
			VisRect:         ScreenRect{Left: 50, Top: 20, Right: 50 + winW, Bottom: 1000},
			ClientTop:       20 + capH,
			HasCaption:      true,
			HasCaptionBtns:  false,
			DPI:             dpi,
			TitleRuneLen:    5,
			FullWidthDIP:    200,
			CompactWidthDIP: 90,
			BarHeightDIP:    26,
		})
		if !p.OK || p.Compact || p.DPI != dpi {
			t.Fatalf("dpi=%d: expected full fallback dock, got %+v", dpi, p)
		}
		wantFull := mulDivInt(200, dpi, 96)
		if gotW := p.Rect.Right - p.Rect.Left; gotW != wantFull {
			t.Fatalf("dpi=%d: width=%d, want %d", dpi, gotW, wantFull)
		}
		wantLeft := 50 + winW/2 - wantFull/2
		if p.Rect.Left != wantLeft {
			t.Fatalf("dpi=%d: left=%d, want %d", dpi, p.Rect.Left, wantLeft)
		}
		slotLeft := 50 + mulDivInt(111, dpi, 96)
		slotRight := 50 + winW - mulDivInt(138+6, dpi, 96)
		if p.Rect.Left <= slotLeft || p.Rect.Right >= slotRight {
			t.Fatalf("dpi=%d: expected centered pill strictly inside (%d, %d), got %+v", dpi, slotLeft, slotRight, p.Rect)
		}
	}

	// 4. Maximized window where caption buttons sit cleanly inside [VisRect.Top, ClientTop].
	maxed := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1040},
		ClientTop:       32,
		HasCaption:      true,
		HasCaptionBtns:  true,
		CaptionBtns:     ScreenRect{Left: 1782, Top: 0, Right: 1920, Bottom: 30},
		DPI:             96,
		TitleRuneLen:    8,
		FullWidthDIP:    220,
		CompactWidthDIP: 96,
		BarHeightDIP:    26,
	})
	if !maxed.OK || maxed.Compact || maxed.Rect.Left != 850 || maxed.Rect.Right != 1070 || maxed.Rect.Top != 2 || maxed.Rect.Bottom != 28 {
		t.Fatalf("unexpected maximized dock placement: %+v", maxed)
	}

	// 5. Asymmetric window clamped on the right so it never collides with caption buttons.
	rightClamped := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 0, Top: 0, Right: 520, Bottom: 900},
		ClientTop:       32,
		HasCaption:      true,
		HasCaptionBtns:  true,
		CaptionBtns:     ScreenRect{Left: 382, Top: 0, Right: 520, Bottom: 32},
		DPI:             96,
		TitleRuneLen:    2,
		FullWidthDIP:    250,
		CompactWidthDIP: 96,
		BarHeightDIP:    26,
	})
	if !rightClamped.OK || rightClamped.Compact || rightClamped.Rect.Left != 126 || rightClamped.Rect.Right != 376 {
		t.Fatalf("unexpected right-clamped dock placement: %+v", rightClamped)
	}

	// 6. Long title window clamped on the left so it never covers the window title text.
	leftClamped := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 0, Top: 0, Right: 500, Bottom: 900},
		ClientTop:       32,
		HasCaption:      true,
		HasCaptionBtns:  true,
		CaptionBtns:     ScreenRect{Left: 380, Top: 0, Right: 500, Bottom: 32},
		DPI:             96,
		TitleRuneLen:    14,
		FullWidthDIP:    190,
		CompactWidthDIP: 96,
		BarHeightDIP:    26,
	})
	if !leftClamped.OK || leftClamped.Compact || leftClamped.Rect.Left != 176 || leftClamped.Rect.Right != 366 {
		t.Fatalf("unexpected left-clamped dock placement: %+v", leftClamped)
	}

	// 7. Three-tier narrow fallback with MinWidthDIP: fits ultra-compact (hides secondary button), rejects below MinWidthDIP.
	ultraCompact := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 0, Top: 0, Right: 420, Bottom: 900},
		ClientTop:       32,
		HasCaption:      true,
		HasCaptionBtns:  true,
		CaptionBtns:     ScreenRect{Left: 282, Top: 0, Right: 420, Bottom: 32},
		DPI:             96,
		TitleRuneLen:    4,
		FullWidthDIP:    250,
		CompactWidthDIP: 180,
		MinWidthDIP:     140,
		BarHeightDIP:    26,
	})
	if !ultraCompact.OK || !ultraCompact.Compact || !ultraCompact.HideSecondary {
		t.Fatalf("expected ultra-compact 3rd-tier dock, got %+v", ultraCompact)
	}
	if gotW := ultraCompact.Rect.Right - ultraCompact.Rect.Left; gotW != 140 {
		t.Fatalf("expected ultra-compact width 140, got %d (%+v)", gotW, ultraCompact.Rect)
	}
	tooNarrowForMin := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 0, Top: 0, Right: 420, Bottom: 900},
		ClientTop:       32,
		HasCaption:      true,
		HasCaptionBtns:  true,
		CaptionBtns:     ScreenRect{Left: 240, Top: 0, Right: 420, Bottom: 32},
		DPI:             96,
		TitleRuneLen:    4,
		FullWidthDIP:    250,
		CompactWidthDIP: 180,
		MinWidthDIP:     140,
		BarHeightDIP:    26,
	})
	if tooNarrowForMin.OK {
		t.Fatalf("expected window narrower than MinWidthDIP to reject docking, got %+v", tooNarrowForMin)
	}

	// 8. Ultra-narrow window where even compact width cannot fit -> OK=false.
	tiny := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 0, Top: 0, Right: 300, Bottom: 600},
		ClientTop:       32,
		HasCaption:      true,
		HasCaptionBtns:  true,
		CaptionBtns:     ScreenRect{Left: 162, Top: 0, Right: 300, Bottom: 32},
		DPI:             96,
		TitleRuneLen:    6,
		FullWidthDIP:    200,
		CompactWidthDIP: 90,
		BarHeightDIP:    26,
	})
	if tiny.OK {
		t.Fatalf("expected ultra-narrow window to reject docking, got %+v", tiny)
	}

	// 8. Borderless or fullscreen windows -> OK=false.
	borderless := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 0, Top: 0, Right: 900, Bottom: 1200},
		ClientTop:       0,
		HasCaption:      false,
		DPI:             96,
		FullWidthDIP:    200,
		CompactWidthDIP: 90,
		BarHeightDIP:    26,
	})
	if borderless.OK {
		t.Fatalf("expected borderless window to reject docking, got %+v", borderless)
	}
	fullscreen := ComputeTitleBarDockRect(TitleBarDockRectInput{
		VisRect:         ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080},
		ClientTop:       0,
		HasCaption:      true,
		DPI:             96,
		FullWidthDIP:    200,
		CompactWidthDIP: 90,
		BarHeightDIP:    26,
	})
	if fullscreen.OK {
		t.Fatalf("expected zero-caption-height fullscreen window to reject docking, got %+v", fullscreen)
	}
}
