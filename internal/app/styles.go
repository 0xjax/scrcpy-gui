package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	appLightTheme = buildLightTheme()
	appDarkTheme  = buildDarkTheme()

	// Adaptive surface & chrome tokens
	chromeFallbackBg   = s.LightDark(s.Hex("#eceff4"), s.Hex("#0b0d12"))
	workspaceBgVibrant = s.LightDark(s.RGBA(255, 255, 255, 0.78), s.RGBA(18, 21, 29, 0.78))
	workspaceBgOpaque  = s.LightDark(s.Hex("#f7f8fa"), s.Hex("#12151e"))
	devicePillBg       = s.LightDark(s.RGBA(255, 255, 255, 0.65), s.RGBA(255, 255, 255, 0.06))

	surfaceSubtle        = s.LightDark(s.Hex("#f5f7fa"), s.Hex("#161b26"))
	surfaceSubtleHover   = s.LightDark(s.Hex("#e7ecf3"), s.Hex("#232a3b"))
	surfaceSubtlePressed = s.LightDark(s.Hex("#dce3ee"), s.Hex("#2c3448"))
	surfaceCard          = s.LightDark(s.Hex("#ffffff"), s.Hex("#181e2b"))
	surfaceCardHover     = s.LightDark(s.Hex("#ffffff"), s.Hex("#1f2738"))
	cardHoverBorder      = s.LightDark(s.RGBA(15, 118, 110, 0.42), s.RGBA(45, 212, 191, 0.45))
	iconWellBorder       = s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(255, 255, 255, 0.09))
	discreteBarTrack     = s.LightDark(s.Hex("#d5dde8"), s.Hex("#2e374b"))

	// Semantic accent & status tokens
	accentSoftBg      = s.LightDark(s.RGBA(15, 118, 110, 0.11), s.RGBA(20, 184, 166, 0.16))
	accentSoftHover   = s.LightDark(s.RGBA(15, 118, 110, 0.17), s.RGBA(20, 184, 166, 0.24))
	accentSoftPressed = s.LightDark(s.RGBA(15, 118, 110, 0.23), s.RGBA(20, 184, 166, 0.30))
	accentSoftBorder  = s.LightDark(s.RGBA(15, 118, 110, 0.30), s.RGBA(20, 184, 166, 0.38))
	accentSoftText    = s.LightDark(s.Hex("#0d6b64"), s.Hex("#5eead4"))

	bannerWarnBg     = s.LightDark(s.RGBA(217, 119, 6, 0.12), s.RGBA(245, 158, 11, 0.16))
	bannerWarnHover  = s.LightDark(s.RGBA(217, 119, 6, 0.19), s.RGBA(245, 158, 11, 0.24))
	bannerWarnBorder = s.LightDark(s.RGBA(217, 119, 6, 0.30), s.RGBA(245, 158, 11, 0.36))
	bannerWarnText   = s.LightDark(s.Hex("#a14a07"), s.Hex("#fcd34d"))

	dangerSoftBg     = s.LightDark(s.RGBA(220, 38, 38, 0.09), s.RGBA(239, 68, 68, 0.15))
	dangerSoftBorder = s.LightDark(s.RGBA(220, 38, 38, 0.28), s.RGBA(239, 68, 68, 0.35))
	dangerBtnBg      = s.Hex("#dc2626")
	dangerBtnHover   = s.LightDark(s.Hex("#b91c1c"), s.Hex("#ef4444"))
	dangerBtnPressed = s.LightDark(s.Hex("#991b1b"), s.Hex("#b91c1c"))

	toastBg          = s.LightDark(s.RGBA(15, 23, 42, 0.92), s.RGBA(30, 36, 51, 0.94))
	toastBorder      = s.RGBA(255, 255, 255, 0.14)
	toastText        = s.Hex("#f8fafc")
	toastInfoIcon    = s.Hex("#5eead4")
	toastSuccessIcon = s.Hex("#4ade80")
	toastDangerIcon  = s.Hex("#f87171")

	// List selection & hover tokens
	listRowHoverBg     = s.LightDark(s.Hex("#e4ebf4"), s.Hex("#242d40"))
	listRowSelectedBg  = s.LightDark(s.RGBA(15, 118, 110, 0.13), s.RGBA(20, 184, 166, 0.20))
	listRowSelectedSub = s.LightDark(s.Hex("#1e5b56"), s.Hex("#b2f5ea"))

	// Card & badge colors
	muteBg      = s.LightDark(s.Hex("#fef3c7"), s.Hex("#453011"))
	muteText    = s.LightDark(s.Hex("#b45309"), s.Hex("#fcd34d"))
	portraitBg  = s.LightDark(s.Hex("#dbeafe"), s.Hex("#1e3a66"))
	portraitTxt = s.LightDark(s.Hex("#1d4ed8"), s.Hex("#93c5fd"))
	customBg    = s.LightDark(s.Hex("#e0e7ff"), s.Hex("#312e66"))
	customTxt   = s.LightDark(s.Hex("#4338ca"), s.Hex("#a5b4fc"))
	sysBg       = s.LightDark(s.Hex("#e6ebf2"), s.Hex("#273044"))
	sysTxt      = s.LightDark(s.Hex("#475569"), s.Hex("#cbd5e1"))
	activeBg    = s.LightDark(s.Hex("#ccfbf1"), s.Hex("#134e4a"))
	activeTxt   = s.LightDark(s.Hex("#0f766e"), s.Hex("#5eead4"))

	// Shadows
	cardShadowRest  = s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.06)}
	cardShadowHover = s.BoxShadow{Y: 6, Blur: 16, Color: s.RGBA(0, 0, 0, 0.13)}
	iconShadow      = s.BoxShadow{Y: 2, Blur: 6, Color: s.RGBA(0, 0, 0, 0.12)}
	popoverShadow   = s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(0, 0, 0, 0.22)}
	toastShadow     = s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.24)}

	// Motion transitions (allocated once)
	cardTransition = &ui.Transition{
		Animation: ui.Animation{Duration: 150 * time.Millisecond},
		Colors:    true,
		Shadow:    true,
		Pose:      true,
	}
	iconScaleTransition = &ui.Transition{
		Animation: ui.Animation{Duration: 150 * time.Millisecond},
		Pose:      true,
		Opacity:   true,
	}
	subtleTransition = &ui.Transition{
		Animation: ui.Animation{Duration: 120 * time.Millisecond},
		Colors:    true,
		Opacity:   true,
	}
	dialogTransition = &ui.Transition{
		Animation:    ui.Animation{Duration: 160 * time.Millisecond},
		ExitDuration: 110 * time.Millisecond,
		Opacity:      true,
		Pose:         true,
	}
	popoverTransition = &ui.Transition{
		Animation:    ui.Animation{Duration: 130 * time.Millisecond},
		ExitDuration: 95 * time.Millisecond,
		Opacity:      true,
		Pose:         true,
		Flip:         true,
	}
	toastTransition = &ui.Transition{
		Animation:    ui.Animation{Duration: 160 * time.Millisecond},
		ExitDuration: 120 * time.Millisecond,
		Opacity:      true,
		Pose:         true,
	}

	// Title bar & chrome
	titleBarStyle = s.Of(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
	)

	chromeIconBtnStyle = s.Of(
		s.Width(30),
		s.Height(28),
		s.Radius(7),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	runningBadgePillStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Height(28),
		s.Padding(0, 8),
		s.Gap(5),
		s.Radius(7),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(activeBg),
		s.BorderWidth(1),
		s.BorderColor(accentSoftBorder),
		s.TextColor(activeTxt),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.BorderColor(s.Palette.Accent)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	devicePillStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(6),
		s.Padding(4, 10),
		s.Radius(999),
		s.Background(devicePillBg),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.MaxWidth(360),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.Surface), s.BorderColor(s.Palette.BorderStrong)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	// Main workspace container
	workspaceCardStyle = s.Of(
		s.Grow(1),
		s.Width(s.Fill),
		s.MinHeight(0),
		s.Margin(0, 8, 0, 8),
		s.Radius(12),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Overflow(s.Clip),
	)

	actionBarStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(10, 14),
		s.Gap(8),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)

	toolbarToggleStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(5),
		s.Padding(6, 10),
		s.Radius(8),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	toolbarToggleActiveStyle = s.Of(
		toolbarToggleStyle,
		s.Background(accentSoftBg),
		s.BorderColor(accentSoftBorder),
		s.TextColor(accentSoftText),
		s.Hover(s.Background(accentSoftHover), s.BorderColor(s.Palette.Accent)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	cardGridStyle = s.Of(
		s.Width(s.Fill),
		s.Columns(s.RepeatAutoFill(s.Fr(1).Min(122))),
		s.Gap(12),
	)

	cardStyle = s.Of(
		s.Direction(s.Vertical),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.MinHeight(124),
		s.Padding(20, 10, 14, 10),
		s.Gap(9),
		s.Radius(14),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(cardShadowRest),
		s.Cursor(s.CursorPointer),
		ui.Animate(cardTransition),
		s.Hover(s.Background(surfaceCardHover), s.BorderColor(cardHoverBorder), s.Shadow(cardShadowHover), s.Y(-2)),
		s.Pressed(s.Background(s.Palette.SurfacePressed), s.Y(0), s.Scale(0.985)),
	)

	workspaceDropOverStyle = s.Of(
		s.BorderWidth(2),
		s.BorderStyle(s.Dashed),
		s.BorderColor(s.Palette.Accent),
	)

	cardDraggingStyle = s.Of(
		s.Opacity(0.45),
	)

	cardReorderOverStyle = s.Of(
		s.Background(accentSoftBg),
		s.BorderWidth(2),
		s.BorderColor(s.Palette.Accent),
	)

	cardMenuBtnStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(6),
		s.Right(6),
		s.Width(26),
		s.Height(22),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(6),
		s.Opacity(0),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.GroupHover(s.Opacity(1)),
		s.GroupFocusWithin(s.Opacity(1)),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.Opacity(1)),
		s.Pressed(s.Background(s.Palette.SurfacePressed), s.Opacity(1)),
	)

	cardIconBoxStyle = s.Of(
		s.Width(52),
		s.Height(52),
		s.Radius(14),
		s.Overflow(s.Clip),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.BorderWidth(1),
		s.BorderColor(iconWellBorder),
		s.Shadow(iconShadow),
		ui.Animate(iconScaleTransition),
		s.GroupHover(s.Scale(1.05)),
	)

	// Device Control Center popover styles
	devicePopoverStyle = s.Of(
		s.Width(352),
		s.Padding(12),
		s.Gap(8),
		s.Radius(12),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(popoverShadow),
		ui.Animate(popoverTransition),
		s.Enter(s.Opacity(0), s.Y(-6), s.Scale(0.98)),
		s.Exit(s.Opacity(0), s.Y(-4)),
	)

	quickTileStyle = s.Of(
		s.Direction(s.Vertical),
		s.Align(s.Start),
		s.Justify(s.Center),
		s.Padding(8, 10),
		s.Gap(3),
		s.Radius(10),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceSubtleHover), s.BorderColor(s.Palette.BorderStrong)),
		s.Pressed(s.Background(surfaceSubtlePressed)),
	)

	quickTileActiveStyle = s.Of(
		quickTileStyle,
		s.Background(accentSoftBg),
		s.BorderColor(accentSoftBorder),
		s.TextColor(accentSoftText),
		s.Hover(s.Background(accentSoftHover), s.BorderColor(s.Palette.Accent)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	popoverSubBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Grow(1),
		s.Gap(5),
		s.Padding(6, 8),
		s.Radius(8),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.TextColor(s.Palette.Text),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceSubtleHover), s.BorderColor(s.Palette.BorderStrong)),
		s.Pressed(s.Background(surfaceSubtlePressed)),
	)

	notifCardStyle = s.Of(
		s.Direction(s.Vertical),
		s.Width(s.Fill),
		s.Gap(6),
		s.Padding(7, 9),
		s.Radius(10),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	)

	notifMainClickStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Start),
		s.Grow(1),
		s.MinWidth(0),
		s.Gap(9),
		s.Padding(2, 4),
		s.Radius(7),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceSubtleHover)),
		s.Pressed(s.Background(surfaceSubtlePressed)),
	)

	notifMiniActionBtnStyle = s.Of(
		s.Width(22),
		s.Height(22),
		s.Radius(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(s.Transparent),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	taskRowStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.Gap(4),
		s.Padding(5, 8),
		s.Radius(10),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	)

	taskRowBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Grow(1),
		s.MinWidth(0),
		s.Padding(4, 6),
		s.Radius(7),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceSubtleHover)),
		s.Pressed(s.Background(surfaceSubtlePressed)),
	)

	taskIconBtnStyle = s.Of(
		s.Width(28),
		s.Height(28),
		s.Radius(7),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(s.Transparent),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	discreteControlCardStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(5),
		s.Padding(6, 10),
		s.Radius(10),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	)

	discreteStepBtnStyle = s.Of(
		s.Width(22),
		s.Height(22),
		s.Radius(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.BorderStrong), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	discreteSegmentHitStyle = s.Of(
		s.Width(s.Fill),
		s.Height(24),
		s.Padding(0),
		s.Radius(4),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceSubtleHover)),
		s.Pressed(s.Background(surfaceSubtlePressed)),
	)

	discreteBarFilledStyle = s.Of(
		s.Width(s.Fill),
		s.Height(10),
		s.Radius(3),
		s.Background(s.Palette.Accent),
	)

	discreteBarEmptyStyle = s.Of(
		s.Width(s.Fill),
		s.Height(10),
		s.Radius(3),
		s.Background(discreteBarTrack),
	)

	// Shared sections, banners, buttons, dialogs & footer
	footerBarStyle = s.Of(
		s.Width(s.Fill),
		s.Height(32),
		s.Padding(0, 14),
		s.Gap(8),
		s.Align(s.Center),
	)

	footerGhostBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(5),
		s.Padding(3, 8),
		s.Radius(6),
		s.NoShrink(true),
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	smallBtnStyle = s.Of(
		s.Padding(4, 10),
		s.FontSize(12),
	)

	iconCloseBtnStyle = s.Of(
		s.Width(28),
		s.Height(28),
		s.Padding(0),
		s.Radius(7),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	sectionBoxStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(10),
		s.Gap(6),
		s.Radius(10),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	)

	listBoxStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(4),
		s.Radius(10),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Overflow(s.Clip),
	)

	listRowInteractiveStyle = s.Of(
		s.Radius(8),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(listRowHoverBg)),
		s.Pressed(s.Background(surfaceSubtlePressed)),
	)

	listQuickAddBtnStyle = s.Of(
		s.Padding(3, 9),
		s.Radius(999),
		s.FontSize(11),
		s.FontWeight(s.Medium),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
		s.TextColor(s.Palette.Text),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.Accent), s.BorderColor(s.Palette.Accent), s.TextColor(s.Palette.AccentText)),
		s.Pressed(s.Background(s.Palette.AccentPressed), s.BorderColor(s.Palette.AccentPressed), s.TextColor(s.Palette.AccentText)),
	)

	wirelessServiceRowStyle = s.Of(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(6, 8),
		s.Radius(8),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.BorderStrong)),
	)

	dialogPanelMotionStyle = s.Of(
		s.Radius(14),
		s.Padding(15),
		s.Gap(10),
		ui.Animate(dialogTransition),
		s.Enter(s.Opacity(0), s.Scale(0.96), s.Y(6)),
		s.Exit(s.Opacity(0), s.Scale(0.97), s.Y(4)),
	)

	dangerButtonStyle = s.Of(
		s.Background(dangerBtnBg),
		s.BorderWidth(0),
		s.TextColor(s.Hex("#ffffff")),
		s.Hover(s.Background(dangerBtnHover)),
		s.Pressed(s.Background(dangerBtnPressed)),
	)

	presetChipStyle = s.Of(
		s.Padding(2, 8),
		s.Radius(999),
		s.FontSize(11.5),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	presetChipActiveStyle = s.Of(
		presetChipStyle,
		s.Background(accentSoftBg),
		s.BorderColor(accentSoftBorder),
		s.TextColor(accentSoftText),
		s.Hover(s.Background(accentSoftHover), s.BorderColor(s.Palette.Accent), s.TextColor(accentSoftText)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	presetChipWarnActiveStyle = s.Of(
		presetChipStyle,
		s.Background(bannerWarnBg),
		s.BorderColor(bannerWarnBorder),
		s.TextColor(bannerWarnText),
		s.Hover(s.Background(bannerWarnHover), s.BorderColor(bannerWarnBorder), s.TextColor(bannerWarnText)),
		s.Pressed(s.Background(bannerWarnBg)),
	)

	pillBaseStyle = s.Of(
		s.Padding(2, 6),
		s.Radius(5),
		s.FontSize(10.5),
		s.FontWeight(s.Semibold),
		s.NoShrink(true),
	)

	mutedLabelStyle = s.Of(
		s.FontSize(12),
		s.TextColor(s.Palette.TextMuted),
	)

	titleStyle = s.Of(
		s.FontSize(15),
		s.FontWeight(s.Semibold),
	)

	// Floating Device Control Center Bar & Quick Apps Flyout styles
	floatingBarBg     = s.LightDark(s.RGBA(255, 255, 255, 0.97), s.RGBA(22, 27, 38, 0.96))
	floatingBarBorder = s.LightDark(s.RGBA(15, 23, 42, 0.16), s.RGBA(255, 255, 255, 0.16))

	floatingBarPillStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(2),
		s.Padding(2, 5),
		s.Radius(999),
		s.Background(floatingBarBg),
		s.BorderWidth(1),
		s.BorderColor(floatingBarBorder),
	)

	floatingGripStyle = s.Of(
		s.Width(16),
		s.Height(26),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(999),
		s.NoShrink(true),
		s.TextColor(s.Palette.TextMuted),
		s.Opacity(0.65),
		s.Cursor(s.CursorMove),
		s.Hover(s.Opacity(1)),
	)

	floatingControlPillBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(6),
		s.Padding(3, 8),
		s.Radius(999),
		s.MinWidth(0),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	floatingControlPillBtnActiveStyle = s.Of(
		floatingControlPillBtnStyle,
		s.Background(accentSoftBg),
		s.Hover(s.Background(accentSoftHover)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	dockedControlPillBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Height(24),
		s.Align(s.Center),
		s.Gap(5),
		s.Padding(0, 8),
		s.Radius(6),
		s.MinWidth(0),
		s.Background(s.Transparent),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	dockedControlPillBtnActiveStyle = s.Of(
		dockedControlPillBtnStyle,
		s.Background(accentSoftBg),
		s.Hover(s.Background(accentSoftHover)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	dockedIconBtnStyle = s.Of(
		s.Width(24),
		s.Height(24),
		s.Padding(0),
		s.Radius(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(s.Transparent),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	dockedIconBtnActiveStyle = s.Of(
		dockedIconBtnStyle,
		s.Background(accentSoftBg),
		s.TextColor(accentSoftText),
		s.Hover(s.Background(accentSoftHover), s.TextColor(accentSoftText)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	floatingIconBtnStyle = s.Of(
		s.Width(26),
		s.Height(26),
		s.Padding(0),
		s.Radius(999),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(s.Transparent),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	floatingIconBtnActiveStyle = s.Of(
		floatingIconBtnStyle,
		s.Background(accentSoftBg),
		s.TextColor(accentSoftText),
		s.Hover(s.Background(accentSoftHover), s.TextColor(accentSoftText)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	floatingQuickCardStyle = s.Of(
		s.Direction(s.Vertical),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(5),
		s.Padding(8, 6),
		s.Radius(10),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceSubtleHover), s.BorderColor(cardHoverBorder)),
		s.Pressed(s.Background(surfaceSubtlePressed)),
	)
)

func buildLightTheme() *ui.Theme {
	t := ui.LightTheme().WithAccent(s.Hex("#0f766e"))
	t.AccentHover = s.Hex("#115e59")
	t.AccentPressed = s.Hex("#134e4a")
	t.AccentText = s.Hex("#ffffff")
	t.InactiveAccent = s.Hex("#94a3b8")
	t.Background = s.Hex("#f3f5f8")
	t.Surface = s.Hex("#ffffff")
	t.SurfaceHover = s.Hex("#eaeef5")
	t.SurfacePressed = s.Hex("#dde3ec")
	t.Border = s.Hex("#e2e7ef")
	t.BorderStrong = s.Hex("#c4cedc")
	t.Text = s.Hex("#0f172a")
	t.TextMuted = s.Hex("#526074")
	t.Success = s.Hex("#16a34a")
	t.Warning = s.Hex("#d97706")
	t.Danger = s.Hex("#dc2626")
	t.Radius = 8
	t.FontSize = 13.5
	t.Spacing = 4
	t.ScrollbarWidth = 5
	t.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 8,
		ThumbWidth: 5,
		Thumb:      s.RGBA(15, 23, 42, 0.22),
		Hover:      s.RGBA(15, 23, 42, 0.40),
		Active:     s.RGBA(15, 23, 42, 0.55),
	}
	return t
}

func buildDarkTheme() *ui.Theme {
	t := ui.DarkTheme().WithAccent(s.Hex("#0d9488"))
	t.AccentHover = s.Hex("#0f9e91")
	t.AccentPressed = s.Hex("#0f766e")
	t.AccentText = s.Hex("#ffffff")
	t.InactiveAccent = s.Hex("#64748b")
	t.Background = s.Hex("#0d1017")
	t.Surface = s.Hex("#161b26")
	t.SurfaceHover = s.Hex("#222a3a")
	t.SurfacePressed = s.Hex("#2c364a")
	t.Border = s.Hex("#252d3e")
	t.BorderStrong = s.Hex("#3a4660")
	t.Text = s.Hex("#f1f5f9")
	t.TextMuted = s.Hex("#94a3b8")
	t.Success = s.Hex("#22c55e")
	t.Warning = s.Hex("#f59e0b")
	t.Danger = s.Hex("#ef4444")
	t.Radius = 8
	t.FontSize = 13.5
	t.Spacing = 4
	t.ScrollbarWidth = 5
	t.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 8,
		ThumbWidth: 5,
		Thumb:      s.RGBA(241, 245, 249, 0.20),
		Hover:      s.RGBA(241, 245, 249, 0.36),
		Active:     s.RGBA(241, 245, 249, 0.50),
	}
	return t
}
