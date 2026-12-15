package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	appLightTheme = buildLightTheme()
	appDarkTheme  = buildDarkTheme()

	// 5-Tier adaptive surface & chrome tokens
	chromeFallbackBg   = s.LightDark(s.Hex("#ebf0f6"), s.Hex("#090c12"))
	workspaceBgVibrant = s.LightDark(s.RGBA(255, 255, 255, 0.86), s.RGBA(17, 21, 31, 0.84))
	workspaceBgOpaque  = s.LightDark(s.Hex("#f8fafd"), s.Hex("#111520"))
	devicePillBg       = s.LightDark(s.RGBA(255, 255, 255, 0.78), s.RGBA(255, 255, 255, 0.07))

	surfaceRecessed      = s.LightDark(s.Hex("#e6ecf4"), s.Hex("#090c12"))
	surfaceInputBg       = s.LightDark(s.Hex("#ffffff"), s.Hex("#0e131e"))
	dialogCanvasBg       = s.LightDark(s.Hex("#f1f5f9"), s.Hex("#0f131d"))
	dialogChromeBg       = s.LightDark(s.Hex("#ffffff"), s.Hex("#141a27"))
	surfaceCard          = s.LightDark(s.Hex("#ffffff"), s.Hex("#171e2d"))
	surfaceCardHover     = s.LightDark(s.Hex("#ffffff"), s.Hex("#1f283c"))
	surfaceCardBorder    = s.LightDark(s.RGBA(15, 23, 42, 0.085), s.RGBA(255, 255, 255, 0.08))
	surfaceElevated      = s.LightDark(s.Hex("#ffffff"), s.Hex("#212b40"))
	surfaceElevatedHover = s.LightDark(s.Hex("#f1f5f9"), s.Hex("#2a3650"))
	surfaceElevatedPress = s.LightDark(s.Hex("#e2e8f0"), s.Hex("#33415e"))
	surfaceControlBorder = s.LightDark(s.RGBA(15, 23, 42, 0.11), s.RGBA(255, 255, 255, 0.11))

	surfaceSubtle        = surfaceCard
	surfaceSubtleHover   = s.LightDark(s.Hex("#edf2f8"), s.Hex("#212a3e"))
	surfaceSubtlePressed = s.LightDark(s.Hex("#dfe6f0"), s.Hex("#29344c"))
	cardHoverBorder      = s.LightDark(s.RGBA(15, 118, 110, 0.45), s.RGBA(45, 212, 191, 0.48))
	iconWellBorder       = s.LightDark(s.RGBA(15, 23, 42, 0.09), s.RGBA(255, 255, 255, 0.11))
	discreteBarTrack     = s.LightDark(s.Hex("#d8e0ec"), s.Hex("#2a3449"))
	segTrackBorder       = s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(255, 255, 255, 0.07))
	hairlineDividerColor = s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(255, 255, 255, 0.08))

	// Semantic accent & status tokens
	accentSoftBg      = s.LightDark(s.RGBA(15, 118, 110, 0.11), s.RGBA(20, 184, 166, 0.17))
	accentSoftHover   = s.LightDark(s.RGBA(15, 118, 110, 0.17), s.RGBA(20, 184, 166, 0.25))
	accentSoftPressed = s.LightDark(s.RGBA(15, 118, 110, 0.23), s.RGBA(20, 184, 166, 0.32))
	accentSoftBorder  = s.LightDark(s.RGBA(15, 118, 110, 0.32), s.RGBA(45, 212, 191, 0.40))
	accentSoftText    = s.LightDark(s.Hex("#0d6b64"), s.Hex("#5eead4"))

	brightnessFilledBg = s.LightDark(s.Hex("#f59e0b"), s.Hex("#fbbf24"))
	brightnessSoftBg   = s.LightDark(s.RGBA(245, 158, 11, 0.13), s.RGBA(251, 191, 36, 0.16))
	brightnessSoftText = s.LightDark(s.Hex("#b45309"), s.Hex("#fcd34d"))

	bannerWarnBg     = s.LightDark(s.RGBA(217, 119, 6, 0.12), s.RGBA(245, 158, 11, 0.16))
	bannerWarnHover  = s.LightDark(s.RGBA(217, 119, 6, 0.19), s.RGBA(245, 158, 11, 0.24))
	bannerWarnBorder = s.LightDark(s.RGBA(217, 119, 6, 0.30), s.RGBA(245, 158, 11, 0.36))
	bannerWarnText   = s.LightDark(s.Hex("#a14a07"), s.Hex("#fcd34d"))

	dangerSoftBg     = s.LightDark(s.RGBA(220, 38, 38, 0.09), s.RGBA(239, 68, 68, 0.16))
	dangerSoftHover  = s.LightDark(s.RGBA(220, 38, 38, 0.16), s.RGBA(239, 68, 68, 0.24))
	dangerSoftBorder = s.LightDark(s.RGBA(220, 38, 38, 0.28), s.RGBA(239, 68, 68, 0.36))
	dangerBtnBg      = s.Hex("#dc2626")
	dangerBtnHover   = s.LightDark(s.Hex("#b91c1c"), s.Hex("#ef4444"))
	dangerBtnPressed = s.LightDark(s.Hex("#991b1b"), s.Hex("#b91c1c"))

	toastBg          = s.LightDark(s.RGBA(15, 23, 42, 0.93), s.RGBA(28, 35, 51, 0.96))
	toastBorder      = s.RGBA(255, 255, 255, 0.14)
	toastText        = s.Hex("#f8fafc")
	toastInfoIcon    = s.Hex("#5eead4")
	toastSuccessIcon = s.Hex("#4ade80")
	toastDangerIcon  = s.Hex("#f87171")

	// List selection & hover tokens
	listRowHoverBg     = s.LightDark(s.Hex("#eaf0f7"), s.Hex("#20293d"))
	listRowSelectedBg  = s.LightDark(s.RGBA(15, 118, 110, 0.12), s.RGBA(20, 184, 166, 0.20))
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

	// Gradients (allocated once)
	primaryBtnGrad = ui.LinearGradient{
		From:  s.LightDark(s.Hex("#14857c"), s.Hex("#149d90")),
		To:    s.LightDark(s.Hex("#0c655e"), s.Hex("#0b766c")),
		Angle: 180,
		Oklab: true,
	}
	primaryBtnHoverGrad = ui.LinearGradient{
		From:  s.LightDark(s.Hex("#17948a"), s.Hex("#1cb2a4")),
		To:    s.LightDark(s.Hex("#0d6f67"), s.Hex("#0d8479")),
		Angle: 180,
		Oklab: true,
	}
	primaryBtnPressedGrad = ui.LinearGradient{
		From:  s.LightDark(s.Hex("#0d6b64"), s.Hex("#0e7d73")),
		To:    s.LightDark(s.Hex("#09524c"), s.Hex("#096159")),
		Angle: 180,
		Oklab: true,
	}
	segThumbDarkGrad = ui.LinearGradient{
		From:  s.Hex("#2c3852"),
		To:    s.Hex("#20293e"),
		Angle: 180,
		Oklab: true,
	}
	segThumbNavDarkGrad = ui.LinearGradient{
		From:  s.Hex("#1d3a41"),
		To:    s.Hex("#162c34"),
		Angle: 180,
		Oklab: true,
	}
	iconBadgeSheenGrad = ui.LinearGradient{
		From:  s.RGBA(255, 255, 255, 0.22),
		To:    s.RGBA(0, 0, 0, 0.12),
		Angle: 145,
		Oklab: true,
	}

	// Shadows (allocated once / layered for realistic depth)
	cardShadowRestAmbient  = s.BoxShadow{Y: 2, Blur: 6, Color: s.LightDark(s.RGBA(15, 23, 42, 0.05), s.RGBA(0, 0, 0, 0.24))}
	cardShadowRestContact  = s.BoxShadow{Y: 1, Blur: 2, Color: s.LightDark(s.RGBA(15, 23, 42, 0.04), s.RGBA(0, 0, 0, 0.18))}
	cardShadowHoverAmbient = s.BoxShadow{Y: 8, Blur: 20, Color: s.LightDark(s.RGBA(15, 23, 42, 0.11), s.RGBA(0, 0, 0, 0.42))}
	cardShadowHoverContact = s.BoxShadow{Y: 2, Blur: 5, Color: s.LightDark(s.RGBA(15, 23, 42, 0.07), s.RGBA(0, 0, 0, 0.28))}
	sectionCardShadow      = s.BoxShadow{Y: 1, Blur: 3, Color: s.LightDark(s.RGBA(15, 23, 42, 0.045), s.RGBA(0, 0, 0, 0.22))}
	controlShadowRest      = s.BoxShadow{Y: 1, Blur: 2, Color: s.LightDark(s.RGBA(15, 23, 42, 0.05), s.RGBA(0, 0, 0, 0.20))}
	primaryBtnShadowOuter  = s.BoxShadow{Y: 3, Blur: 10, Color: s.LightDark(s.RGBA(15, 118, 110, 0.24), s.RGBA(13, 148, 136, 0.30))}
	primaryBtnShadowTight  = s.BoxShadow{Y: 1, Blur: 2, Color: s.LightDark(s.RGBA(15, 118, 110, 0.20), s.RGBA(0, 0, 0, 0.28))}
	primaryBtnInnerSheen   = s.BoxShadow{Y: 1, Blur: 0, Color: s.RGBA(255, 255, 255, 0.20), Inset: true}
	segTrackInsetShadow    = s.BoxShadow{Y: 1, Blur: 2, Color: s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(0, 0, 0, 0.45)), Inset: true}
	iconShadow             = s.BoxShadow{Y: 2, Blur: 6, Color: s.RGBA(0, 0, 0, 0.16)}
	modalShadowOuter       = s.BoxShadow{Y: 16, Blur: 48, Color: s.LightDark(s.RGBA(15, 23, 42, 0.18), s.RGBA(0, 0, 0, 0.55))}
	modalShadowTight       = s.BoxShadow{Y: 4, Blur: 12, Color: s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(0, 0, 0, 0.32))}
	popoverShadowOuter     = s.BoxShadow{Y: 12, Blur: 34, Color: s.LightDark(s.RGBA(15, 23, 42, 0.16), s.RGBA(0, 0, 0, 0.50))}
	popoverShadowTight     = s.BoxShadow{Y: 3, Blur: 8, Color: s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(0, 0, 0, 0.28))}
	toastShadow            = s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.28)}

	// Motion presets & transitions (allocated once)
	segSpringAnim = ui.Animation{
		Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.06},
	}
	switchSpringAnim = ui.Animation{
		Spring: ui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.08},
	}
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
		Animation:    ui.Animation{Duration: 170 * time.Millisecond},
		ExitDuration: 110 * time.Millisecond,
		Opacity:      true,
		Pose:         true,
	}
	popoverTransition = &ui.Transition{
		Animation:    ui.Animation{Duration: 140 * time.Millisecond},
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

	// Typography helpers
	tabularNumStyle = s.FontFeatures("tnum")

	mutedLabelStyle = s.Of(
		s.FontSize(12),
		s.TextColor(s.Palette.TextMuted),
	)

	titleStyle = s.Of(
		s.FontSize(15),
		s.FontWeight(s.Semibold),
		s.LetterSpacing(-0.2),
	)

	// Shared high-craft button & input styles
	primaryBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(6),
		s.Height(32),
		s.Padding(0, 14),
		s.Radius(8),
		s.NoShrink(true),
		s.NoWrap(true),
		ui.GradientFill(primaryBtnGrad),
		s.BorderWidth(0),
		s.TextColor(s.Hex("#ffffff")),
		s.FontSize(12.5),
		s.FontWeight(s.Semibold),
		s.Shadow(primaryBtnShadowOuter, primaryBtnShadowTight, primaryBtnInnerSheen),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(ui.GradientFill(primaryBtnHoverGrad)),
		s.Pressed(ui.GradientFill(primaryBtnPressedGrad), s.Scale(0.98)),
		s.Disabled(s.Shadow([]s.BoxShadow(nil)), s.Opacity(0.5), s.Cursor(s.CursorDefault)),
	)

	primarySmallBtnStyle = s.Of(
		primaryBtnStyle,
		s.Height(28),
		s.Padding(0, 11),
		s.Radius(7),
		s.FontSize(12),
	)

	secondaryBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(6),
		s.Height(32),
		s.Padding(0, 12),
		s.Radius(8),
		s.NoShrink(true),
		s.NoWrap(true),
		s.Background(surfaceElevated),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.TextColor(s.Palette.Text),
		s.FontSize(12.5),
		s.FontWeight(s.Medium),
		s.Shadow(controlShadowRest),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceElevatedHover), s.BorderColor(s.Palette.BorderStrong)),
		s.Pressed(s.Background(surfaceElevatedPress), s.Scale(0.985)),
		s.Disabled(s.Shadow([]s.BoxShadow(nil)), s.Opacity(0.5), s.Cursor(s.CursorDefault)),
	)

	secondarySmallBtnStyle = s.Of(
		secondaryBtnStyle,
		s.Height(28),
		s.Padding(0, 10),
		s.Radius(7),
		s.FontSize(12),
	)

	smallBtnStyle = secondarySmallBtnStyle

	inputPolishedStyle = s.Of(
		s.Height(32),
		s.Padding(0, 10),
		s.Radius(8),
		s.Background(surfaceInputBg),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		ui.Animate(subtleTransition),
		s.Hover(s.BorderColor(s.Palette.BorderStrong)),
		s.Focused(s.BorderColor(s.Palette.Accent)),
	)

	// Title bar & chrome
	titleBarStyle = s.Of(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
	)

	chromeIconBtnStyle = s.Of(
		s.Width(30),
		s.Height(28),
		s.Radius(8),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	chromeIconBtnActiveStyle = s.Of(
		chromeIconBtnStyle,
		s.Background(accentSoftBg),
		s.TextColor(accentSoftText),
		s.Hover(s.Background(accentSoftHover), s.TextColor(accentSoftText)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	runningBadgePillStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Height(28),
		s.Padding(0, 9),
		s.Gap(5),
		s.Radius(8),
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
		s.Height(28),
		s.Gap(6),
		s.Padding(0, 10),
		s.Radius(999),
		s.Background(devicePillBg),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.Shadow(controlShadowRest),
		s.MaxWidth(360),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceElevated), s.BorderColor(s.Palette.BorderStrong)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	devicePillActiveStyle = s.Of(
		devicePillStyle,
		s.Background(accentSoftBg),
		s.BorderColor(accentSoftBorder),
		s.Hover(s.Background(accentSoftHover), s.BorderColor(s.Palette.Accent)),
	)

	// Main workspace container
	workspaceCardStyle = s.Of(
		s.Grow(1),
		s.AlignSelf(s.Stretch),
		s.MinHeight(0),
		s.Margin(0, 10, 0, 10),
		s.Radius(14),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(sectionCardShadow),
		s.Overflow(s.Clip),
	)

	actionBarStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(10, 14),
		s.Gap(8),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(hairlineDividerColor),
	)

	toolbarToggleStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Height(32),
		s.Gap(5),
		s.Padding(0, 11),
		s.Radius(8),
		s.NoShrink(true),
		s.Background(surfaceElevated),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.TextColor(s.Palette.TextMuted),
		s.Shadow(controlShadowRest),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceElevatedHover), s.BorderColor(s.Palette.BorderStrong), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(surfaceElevatedPress)),
	)

	toolbarToggleActiveStyle = s.Of(
		toolbarToggleStyle,
		s.Background(accentSoftBg),
		s.BorderColor(accentSoftBorder),
		s.TextColor(accentSoftText),
		s.Hover(s.Background(accentSoftHover), s.BorderColor(s.Palette.Accent), s.TextColor(accentSoftText)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	splitGroupStyle = s.Of(
		s.Height(32),
		s.Radius(8),
		s.Background(surfaceElevated),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.Shadow(controlShadowRest),
	)

	splitBtnStyle = s.Of(
		s.Height(s.Fill),
		s.Padding(0, 12),
		s.Radius(7, 0, 0, 7),
		s.FontSize(12.5),
		s.FontWeight(s.Medium),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceElevatedHover)),
		s.Pressed(s.Background(surfaceElevatedPress)),
	)

	splitArrowBtnStyle = s.Of(
		s.Height(s.Fill),
		s.Padding(0, 8),
		s.Radius(0, 7, 7, 0),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceElevatedHover)),
		s.Pressed(s.Background(surfaceElevatedPress)),
	)

	cardGridStyle = s.Of(
		s.Width(s.Fill),
		s.Columns(s.RepeatAutoFill(s.Fr(1).Min(126))),
		s.Gap(14),
	)

	cardStyle = s.Of(
		s.Direction(s.Vertical),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.MinHeight(128),
		s.Padding(18, 12, 14, 12),
		s.Gap(10),
		s.Radius(16),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(cardShadowRestAmbient, cardShadowRestContact),
		s.Cursor(s.CursorPointer),
		ui.Animate(cardTransition),
		s.Hover(
			s.Background(surfaceCardHover),
			s.BorderColor(cardHoverBorder),
			s.Shadow(cardShadowHoverAmbient, cardShadowHoverContact),
			s.Y(-3),
		),
		s.Pressed(s.Background(s.Palette.SurfacePressed), s.Y(0), s.Scale(0.98)),
	)

	cardRunningStyle = s.Of(
		s.BorderColor(accentSoftBorder),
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
		s.Width(54),
		s.Height(54),
		s.Radius(15),
		s.Overflow(s.Clip),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.BorderWidth(1),
		s.BorderColor(iconWellBorder),
		s.Shadow(iconShadow),
		ui.Animate(iconScaleTransition),
		s.GroupHover(s.Scale(1.07)),
	)

	// Device Control Center popover & tiles
	devicePopoverStyle = s.Of(
		s.Width(376),
		s.Padding(0),
		s.Gap(0),
		s.Radius(14),
		s.Overflow(s.Clip),
		s.Background(dialogCanvasBg),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.Shadow(popoverShadowOuter, popoverShadowTight),
		ui.Animate(popoverTransition),
		s.Enter(s.Opacity(0), s.Y(-6), s.Scale(0.98)),
		s.Exit(s.Opacity(0), s.Y(-4)),
	)

	quickTileStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Padding(9, 10),
		s.Gap(9),
		s.Radius(12),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(sectionCardShadow),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceCardHover), s.BorderColor(s.Palette.BorderStrong)),
		s.Pressed(s.Background(surfaceSubtlePressed), s.Scale(0.985)),
	)

	quickTileActiveStyle = s.Of(
		quickTileStyle,
		s.Background(accentSoftBg),
		s.BorderColor(accentSoftBorder),
		s.TextColor(accentSoftText),
		s.Hover(s.Background(accentSoftHover), s.BorderColor(s.Palette.Accent)),
		s.Pressed(s.Background(accentSoftPressed), s.Scale(0.985)),
	)

	quickTileIconWellStyle = s.Of(
		s.Width(30),
		s.Height(30),
		s.Radius(999),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(surfaceRecessed),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.TextColor(s.Palette.TextMuted),
		ui.Animate(subtleTransition),
	)

	quickTileIconWellActiveStyle = s.Of(
		quickTileIconWellStyle,
		s.Background(s.Palette.Accent),
		s.BorderColor(s.Transparent),
		s.TextColor(s.Palette.AccentText),
	)

	popoverSubBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Grow(1),
		s.Height(32),
		s.Gap(5),
		s.Padding(0, 8),
		s.Radius(9),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(sectionCardShadow),
		s.TextColor(s.Palette.Text),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceElevatedHover), s.BorderColor(s.Palette.BorderStrong)),
		s.Pressed(s.Background(surfaceElevatedPress), s.Scale(0.985)),
		s.Disabled(s.Shadow([]s.BoxShadow(nil)), s.Opacity(0.5), s.Cursor(s.CursorDefault)),
	)

	notifCardStyle = s.Of(
		s.Direction(s.Vertical),
		s.Width(s.Fill),
		s.Gap(6),
		s.Padding(9, 10),
		s.Radius(12),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(sectionCardShadow),
	)

	notifMainClickStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Start),
		s.Grow(1),
		s.MinWidth(0),
		s.Gap(9),
		s.Padding(2, 4),
		s.Radius(8),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(listRowHoverBg)),
		s.Pressed(s.Background(surfaceSubtlePressed)),
	)

	notifMiniActionBtnStyle = s.Of(
		s.Width(24),
		s.Height(24),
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

	taskRowStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.Gap(4),
		s.Padding(6, 8),
		s.Radius(12),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(sectionCardShadow),
	)

	taskRowBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(9),
		s.Grow(1),
		s.MinWidth(0),
		s.Padding(4, 6),
		s.Radius(8),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(listRowHoverBg)),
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

	taskDangerIconBtnStyle = s.Of(
		taskIconBtnStyle,
		s.TextColor(s.Palette.Danger),
		s.Hover(s.Background(dangerSoftBg), s.TextColor(s.Palette.Danger)),
		s.Pressed(s.Background(dangerSoftHover)),
	)

	discreteControlCardStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(6),
		s.Padding(7, 10),
		s.Radius(12),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(sectionCardShadow),
	)

	discreteStepBtnStyle = s.Of(
		s.Width(24),
		s.Height(24),
		s.Radius(7),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(surfaceElevated),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceElevatedHover), s.BorderColor(s.Palette.BorderStrong), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(surfaceElevatedPress)),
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
		s.Radius(999),
		s.Background(s.Palette.Accent),
	)

	discreteBarBrightnessFilledStyle = s.Of(
		s.Width(s.Fill),
		s.Height(10),
		s.Radius(999),
		s.Background(brightnessFilledBg),
	)

	discreteBarEmptyStyle = s.Of(
		s.Width(s.Fill),
		s.Height(10),
		s.Radius(999),
		s.Background(discreteBarTrack),
	)

	// Shared sections, banners, buttons, dialogs & footer
	footerBarStyle = s.Of(
		s.Width(s.Fill),
		s.Height(34),
		s.Padding(0, 14),
		s.Gap(8),
		s.Align(s.Center),
	)

	footerGhostBtnStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(5),
		s.Height(24),
		s.Padding(0, 8),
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

	iconCloseBtnStyle = s.Of(
		s.Width(28),
		s.Height(28),
		s.Padding(0),
		s.Radius(8),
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
		s.Padding(12, 14),
		s.Gap(8),
		s.Radius(12),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(sectionCardShadow),
	)

	sectionCardStyle = sectionBoxStyle

	listBoxStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(4),
		s.Radius(12),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(sectionCardShadow),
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
		s.Height(26),
		s.Padding(0, 10),
		s.Radius(999),
		s.FontSize(11),
		s.FontWeight(s.Semibold),
		s.NoShrink(true),
		s.Background(surfaceElevated),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.TextColor(s.Palette.Text),
		s.Shadow(controlShadowRest),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(s.Palette.Accent), s.BorderColor(s.Palette.Accent), s.TextColor(s.Palette.AccentText)),
		s.Pressed(s.Background(s.Palette.AccentPressed), s.BorderColor(s.Palette.AccentPressed), s.TextColor(s.Palette.AccentText)),
	)

	wirelessServiceRowStyle = s.Of(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(7, 10),
		s.Radius(10),
		s.Background(surfaceElevated),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceElevatedHover), s.BorderColor(s.Palette.BorderStrong)),
	)

	dialogPanelMotionStyle = s.Of(
		s.Radius(16),
		s.Padding(0),
		s.Gap(0),
		s.Overflow(s.Clip),
		s.Background(dialogCanvasBg),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.Shadow(modalShadowOuter, modalShadowTight),
		ui.Animate(dialogTransition),
		s.Enter(s.Opacity(0), s.Scale(0.96), s.Y(8)),
		s.Exit(s.Opacity(0), s.Scale(0.97), s.Y(4)),
	)

	dialogModalStyle = dialogPanelMotionStyle

	dangerButtonStyle = s.Of(
		s.Height(28),
		s.Padding(0, 11),
		s.Radius(7),
		s.Background(dangerBtnBg),
		s.BorderWidth(0),
		s.TextColor(s.Hex("#ffffff")),
		s.FontWeight(s.Semibold),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(dangerBtnHover)),
		s.Pressed(s.Background(dangerBtnPressed)),
	)

	presetChipStyle = s.Of(
		s.Height(26),
		s.Padding(0, 9),
		s.Radius(7),
		s.FontSize(11.5),
		s.FontWeight(s.Medium),
		s.NoShrink(true),
		s.Background(surfaceElevated),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.TextColor(s.Palette.TextMuted),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.Background(surfaceElevatedHover), s.BorderColor(s.Palette.BorderStrong), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(surfaceElevatedPress)),
	)

	presetChipActiveStyle = s.Of(
		presetChipStyle,
		s.Background(accentSoftBg),
		s.BorderColor(accentSoftBorder),
		s.TextColor(accentSoftText),
		s.FontWeight(s.Semibold),
		s.Hover(s.Background(accentSoftHover), s.BorderColor(s.Palette.Accent), s.TextColor(accentSoftText)),
		s.Pressed(s.Background(accentSoftPressed)),
	)

	presetChipWarnActiveStyle = s.Of(
		presetChipStyle,
		s.Background(bannerWarnBg),
		s.BorderColor(bannerWarnBorder),
		s.TextColor(bannerWarnText),
		s.FontWeight(s.Semibold),
		s.Hover(s.Background(bannerWarnHover), s.BorderColor(bannerWarnBorder), s.TextColor(bannerWarnText)),
		s.Pressed(s.Background(bannerWarnBg)),
	)

	pillBaseStyle = s.Of(
		s.Padding(2, 6),
		s.Radius(6),
		s.FontSize(10.5),
		s.FontWeight(s.Semibold),
		s.NoShrink(true),
	)

	// Floating Device Control Center Bar & Quick Apps Flyout styles
	floatingBarBg     = s.LightDark(s.RGBA(255, 255, 255, 0.97), s.RGBA(20, 25, 37, 0.97))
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
		s.Gap(6),
		s.Padding(10, 6),
		s.Radius(12),
		s.Background(surfaceCard),
		s.BorderWidth(1),
		s.BorderColor(surfaceCardBorder),
		s.Shadow(sectionCardShadow),
		s.Cursor(s.CursorPointer),
		ui.Animate(cardTransition),
		s.Hover(s.Background(surfaceCardHover), s.BorderColor(cardHoverBorder), s.Shadow(cardShadowRestAmbient), s.Y(-2)),
		s.Pressed(s.Background(surfaceSubtlePressed), s.Y(0), s.Scale(0.98)),
	)
)

func buildLightTheme() *ui.Theme {
	t := ui.LightTheme().WithAccent(s.Hex("#0f766e"))
	t.AccentHover = s.Hex("#0d6861")
	t.AccentPressed = s.Hex("#115e59")
	t.AccentText = s.Hex("#ffffff")
	t.InactiveAccent = s.Hex("#94a3b8")
	t.Background = s.Hex("#f2f5f9")
	t.Surface = s.Hex("#ffffff")
	t.SurfaceHover = s.Hex("#edf1f7")
	t.SurfacePressed = s.Hex("#e2e8f0")
	t.Border = s.Hex("#dfe5ee")
	t.BorderStrong = s.Hex("#c3cede")
	t.Text = s.Hex("#0f172a")
	t.TextMuted = s.Hex("#5b687c")
	t.Focus = s.RGBA(15, 118, 110, 0.45)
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
	t.AccentHover = s.Hex("#14b8a6")
	t.AccentPressed = s.Hex("#0f766e")
	t.AccentText = s.Hex("#ffffff")
	t.InactiveAccent = s.Hex("#64748b")
	t.Background = s.Hex("#0b0e15")
	t.Surface = s.Hex("#151b27")
	t.SurfaceHover = s.Hex("#1f2739")
	t.SurfacePressed = s.Hex("#283248")
	t.Border = s.Hex("#232c3f")
	t.BorderStrong = s.Hex("#374460")
	t.Text = s.Hex("#f1f5f9")
	t.TextMuted = s.Hex("#91a0b6")
	t.Focus = s.RGBA(45, 212, 191, 0.50)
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
