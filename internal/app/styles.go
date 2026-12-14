package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	appLightTheme = buildLightTheme()
	appDarkTheme  = buildDarkTheme()

	cardHoverBg     = s.LightDark(s.Hex("#f0fdf4"), s.Hex("#182b21"))
	cardHoverBorder = s.LightDark(s.Hex("#86efac"), s.Hex("#22c55e"))
	surfaceSubtle   = s.LightDark(s.Hex("#f9fafb"), s.Hex("#181b22"))

	muteBg      = s.LightDark(s.Hex("#fef3c7"), s.Hex("#453011"))
	muteText    = s.LightDark(s.Hex("#b45309"), s.Hex("#fcd34d"))
	portraitBg  = s.LightDark(s.Hex("#dbeafe"), s.Hex("#1e3a66"))
	portraitTxt = s.LightDark(s.Hex("#1d4ed8"), s.Hex("#93c5fd"))
	customBg    = s.LightDark(s.Hex("#e0e7ff"), s.Hex("#312e66"))
	customTxt   = s.LightDark(s.Hex("#4338ca"), s.Hex("#a5b4fc"))
	sysBg       = s.LightDark(s.Hex("#f3f4f6"), s.Hex("#2b303c"))
	sysTxt      = s.LightDark(s.Hex("#6b7280"), s.Hex("#9ca3af"))
	activeBg    = s.LightDark(s.Hex("#dcfce7"), s.Hex("#143e27"))
	activeTxt   = s.LightDark(s.Hex("#15803d"), s.Hex("#6ee7b7"))

	headerBarStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(10, 14),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)

	footerBarStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(8, 14),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	)

	statusPillStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(7),
		s.Padding(5, 11),
		s.Radius(999),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.MaxWidth(250),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	smallBtnStyle = s.Of(
		s.Padding(4, 9),
		s.FontSize(12),
	)

	cardGridStyle = s.Of(
		s.Width(s.Fill),
		s.Wrap(true),
		s.Gap(10),
		s.Align(s.Start),
	)

	cardStyle = s.Of(
		s.Direction(s.Vertical),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Width(114),
		s.MinHeight(112),
		s.Padding(18, 8, 10, 8),
		s.Gap(8),
		s.Radius(12),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.06)}),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(cardHoverBg), s.BorderColor(cardHoverBorder)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	cardDragOverStyle = s.Of(
		s.Background(cardHoverBg),
		s.BorderWidth(2),
		s.BorderStyle(s.Dashed),
		s.BorderColor(s.Palette.Accent),
	)

	cardMenuBtnStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(5),
		s.Right(5),
		s.Width(22),
		s.Height(20),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(5),
		s.Opacity(0),
		s.Cursor(s.CursorPointer),
		s.GroupHover(s.Opacity(1)),
		s.GroupFocusWithin(s.Opacity(1)),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.Opacity(1)),
		s.Pressed(s.Background(s.Palette.SurfacePressed), s.Opacity(1)),
	)

	cardIconBoxStyle = s.Of(
		s.Width(48),
		s.Height(48),
		s.Radius(12),
		s.Overflow(s.Clip),
		s.Align(s.Center),
		s.Justify(s.Center),
	)

	sectionBoxStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(10),
		s.Gap(8),
		s.Radius(8),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	)

	listBoxStyle = s.Of(
		s.Width(s.Fill),
		s.Radius(8),
		s.Background(surfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	)

	pillBaseStyle = s.Of(
		s.Padding(1, 6),
		s.Radius(4),
		s.FontSize(10.5),
		s.FontWeight(s.Semibold),
	)

	mutedLabelStyle = s.Of(
		s.FontSize(12),
		s.TextColor(s.Palette.TextMuted),
	)

	titleStyle = s.Of(
		s.FontSize(14.5),
		s.FontWeight(s.Semibold),
	)
)

func buildLightTheme() *ui.Theme {
	t := ui.LightTheme().WithAccent(s.Hex("#16a34a"))
	t.Background = s.Hex("#f5f6f8")
	t.Surface = s.Hex("#ffffff")
	t.SurfaceHover = s.Hex("#f3f4f6")
	t.SurfacePressed = s.Hex("#e5e7eb")
	t.Border = s.Hex("#e5e7eb")
	t.BorderStrong = s.Hex("#d1d5db")
	t.Text = s.Hex("#111827")
	t.TextMuted = s.Hex("#6b7280")
	t.Radius = 7
	t.FontSize = 13.5
	return t
}

func buildDarkTheme() *ui.Theme {
	t := ui.DarkTheme().WithAccent(s.Hex("#16a34a"))
	t.Background = s.Hex("#14161b")
	t.Surface = s.Hex("#1d2028")
	t.SurfaceHover = s.Hex("#292d38")
	t.SurfacePressed = s.Hex("#323744")
	t.Border = s.Hex("#2e3340")
	t.BorderStrong = s.Hex("#3b4151")
	t.Text = s.Hex("#f3f4f6")
	t.TextMuted = s.Hex("#9ca3af")
	t.AccentHover = s.Hex("#22c55e")
	t.Radius = 7
	t.FontSize = 13.5
	return t
}
