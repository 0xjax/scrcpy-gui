package app

import (
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

type segOption struct {
	label       string
	icon        *ui.SVG
	badge       func() string
	badgeAccent bool
}

func renderSegmentedLabels(selected *ui.Signal[int], a11yLabel string, labels ...string) ui.Element {
	opts := make([]segOption, len(labels))
	for i, lbl := range labels {
		opts[i] = segOption{label: lbl}
	}
	return renderSegmented(selected, a11yLabel, false, opts)
}

func renderSegmented(selected *ui.Signal[int], a11yLabel string, navVariant bool, opts []segOption, groupStyles ...s.Attr) ui.Element {
	n := len(opts)
	if n == 0 {
		return ui.Box()
	}
	clampIdx := func(v int) int {
		if v < 0 {
			return 0
		}
		if v >= n {
			return n - 1
		}
		return v
	}

	seg := ui.SegmentedBase(selected)
	seg.Group.Label(a11yLabel)

	baseGroupStyle := s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Stretch),
		s.Width(s.Fill),
		s.Padding(3),
		s.Gap(2),
		s.Radius(10),
		s.Background(surfaceRecessed),
		s.BorderWidth(1),
		s.BorderColor(segTrackBorder),
		s.Shadow(segTrackInsetShadow),
		s.NoShrink(true),
	)
	if len(groupStyles) > 0 {
		all := make([]s.Attr, 0, 1+len(groupStyles))
		all = append(all, baseGroupStyle)
		all = append(all, groupStyles...)
		seg.Group.Style(all...)
	} else {
		seg.Group.Style(baseGroupStyle)
	}

	itemH := float32(26)
	fontSize := float32(12)
	if navVariant {
		itemH = 30
		fontSize = 12.5
	}

	itemBaseStyle := s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Width(0),
		s.Grow(1),
		s.MinWidth(0),
		s.Height(itemH),
		s.Padding(0, 8),
		s.Gap(5),
		s.Radius(7.5),
		s.TextColor(s.Palette.TextMuted),
		s.FontSize(fontSize),
		s.FontWeight(s.Medium),
		s.Cursor(s.CursorPointer),
		ui.Animate(subtleTransition),
		s.Hover(s.TextColor(s.Palette.Text)),
		s.Checked(s.TextColor(s.Palette.Text), s.FontWeight(s.Semibold)),
	)

	segs := make([]ui.Element, 0, n)
	seg.Group.Children(func() {
		for idx, opt := range opts {
			i := idx
			o := opt
			item := seg.Segment().
				Label(o.label).
				Style(itemBaseStyle).
				FocusRingOffset(-1).
				Children(func() {
					if o.icon != nil {
						ui.Icon(o.icon).Style(
							s.Width(13),
							s.Height(13),
							s.NoShrink(true),
							s.TextColor(func() s.Color {
								if clampIdx(selected.Get()) == i {
									return s.Palette.Accent
								}
								return s.Palette.TextMuted
							}),
						)
					}
					ui.Text(o.label).Style(s.SingleLine(true))
					if o.badge != nil {
						badgeFn := o.badge
						isAccentBadge := o.badgeAccent
						ui.Show(func() bool { return badgeFn() != "" }, func() {
							ui.Box().Style(
								s.Padding(1, 5),
								s.Radius(999),
								s.NoShrink(true),
								s.Dynamic(func() s.Attr {
									if isAccentBadge || clampIdx(selected.Get()) == i {
										return s.Of(s.Background(accentSoftBg), s.TextColor(accentSoftText))
									}
									return s.Of(s.Background(sysBg), s.TextColor(sysTxt))
								}),
							).Children(func() {
								ui.Text(badgeFn).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.NoWrap(true), tabularNumStyle)
							})
						})
					}
				})
			segs = append(segs, item)
		}
	})

	animPos := ui.AnimateTo(func() float32 {
		return float32(clampIdx(selected.Get()))
	}, segSpringAnim)

	seg.Group.Draw(func(p *ui.Painter, r ui.Rect) {
		pos := animPos.Peek()
		if pos < 0 {
			pos = 0
		}
		maxIdx := float32(n - 1)
		if pos > maxIdx {
			pos = maxIdx
		}

		gb := seg.Group.LayoutBounds()
		slotRect := func(idx int) ui.Rect {
			if idx >= 0 && idx < len(segs) {
				sb := segs[idx].LayoutBounds()
				if gb.W > 0 && sb.W > 0 && sb.H > 0 {
					return ui.Rect{
						X: r.X + (sb.X - gb.X),
						Y: r.Y + (sb.Y - gb.Y),
						W: sb.W,
						H: sb.H,
					}
				}
			}
			const pad, gap = float32(3), float32(2)
			slotW := max(1, (r.W-2*pad-float32(n-1)*gap)/float32(n))
			return ui.Rect{
				X: r.X + pad + float32(idx)*(slotW+gap),
				Y: r.Y + pad,
				W: slotW,
				H: max(1, r.H-2*pad),
			}
		}

		t := p.Theme()
		if n >= 3 {
			divBase := s.RGBA(15, 23, 42, 0.11)
			if t.Dark {
				divBase = s.RGBA(255, 255, 255, 0.09)
			}
			for j := 0; j < n-1; j++ {
				prox := min(float32(math.Abs(float64(pos-float32(j)))), float32(math.Abs(float64(pos-float32(j+1)))))
				alpha := max(0, min((prox-0.25)/0.55, 1))
				if alpha <= 0.02 {
					continue
				}
				leftR := slotRect(j)
				rightR := slotRect(j + 1)
				x := (leftR.X + leftR.W + rightR.X) * 0.5
				h := max(8, leftR.H-12)
				y := leftR.Y + (leftR.H-h)*0.5
				p.Fill(ui.Rect{X: x - 0.5, Y: y, W: 1, H: h}, divBase.Alpha(alpha), 0.5)
			}
		}

		i0 := int(math.Floor(float64(pos)))
		if i0 < 0 {
			i0 = 0
		}
		if i0 >= n {
			i0 = n - 1
		}
		i1 := min(i0+1, n-1)
		frac := pos - float32(i0)
		r0 := slotRect(i0)
		r1 := slotRect(i1)
		pill := ui.Rect{
			X: r0.X + (r1.X-r0.X)*frac,
			Y: r0.Y + (r1.Y-r0.Y)*frac,
			W: r0.W + (r1.W-r0.W)*frac,
			H: r0.H + (r1.H-r0.H)*frac,
		}

		const rad = float32(7.5)
		if t.Dark {
			p.Shadow(pill, rad, 0, 2, 8, 0, s.RGBA(0, 0, 0, 0.44))
			if navVariant {
				p.FillGradient(pill, segThumbNavDarkGrad, rad)
				p.Border(pill, s.RGBA(94, 234, 212, 0.24), 1, rad)
				p.Fill(ui.Rect{X: pill.X + 4, Y: pill.Y + 1, W: max(0, pill.W-8), H: 1}, s.RGBA(255, 255, 255, 0.09), 0.5)
				barW := min(pill.W*0.32, 26)
				p.Fill(ui.Rect{X: pill.X + (pill.W-barW)*0.5, Y: pill.Y + pill.H - 3, W: barW, H: 2}, s.Hex("#2dd4bf"), 1)
			} else {
				p.FillGradient(pill, segThumbDarkGrad, rad)
				p.Border(pill, s.RGBA(255, 255, 255, 0.11), 1, rad)
				p.Fill(ui.Rect{X: pill.X + 4, Y: pill.Y + 1, W: max(0, pill.W-8), H: 1}, s.RGBA(255, 255, 255, 0.10), 0.5)
			}
		} else {
			p.Shadow(pill, rad, 0, 2, 6, 0, s.RGBA(15, 23, 42, 0.08))
			p.Shadow(pill, rad, 0, 1, 2, 0, s.RGBA(15, 23, 42, 0.07))
			p.Fill(pill, s.Hex("#ffffff"), rad)
			p.Border(pill, s.RGBA(15, 23, 42, 0.075), 1, rad)
			if navVariant {
				barW := min(pill.W*0.32, 26)
				p.Fill(ui.Rect{X: pill.X + (pill.W-barW)*0.5, Y: pill.Y + pill.H - 3, W: barW, H: 2}, s.Hex("#0f766e"), 1)
			}
		}
	})

	ui.Effect(func() {
		_ = animPos.Get()
		seg.Group.Repaint()
	})

	return seg.Group
}

func renderSwitchRow(sig *ui.Signal[bool], title, desc string, disabled func() bool) ui.Element {
	row := ui.SwitchBase(sig).
		Label(title).
		Style(
			s.Width(s.Fill),
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Gap(12),
			s.Padding(7, 8),
			s.Radius(9),
			s.Cursor(s.CursorPointer),
			ui.Animate(subtleTransition),
			s.Hover(s.Background(listRowHoverBg)),
			s.Pressed(s.Background(surfaceSubtlePressed)),
			s.Disabled(s.Opacity(0.5), s.Cursor(s.CursorDefault)),
		).
		FocusRingOffset(-1)
	if disabled != nil {
		row.Disabled(disabled)
	}
	pos := ui.AnimateTo(func() float32 {
		if sig.Get() {
			return 1
		}
		return 0
	}, switchSpringAnim)

	row.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium))
			if desc != "" {
				ui.Text(desc).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			}
		})
		track := ui.Box().Style(s.Width(38), s.Height(22), s.NoShrink(true))
		track.Draw(func(p *ui.Painter, r ui.Rect) {
			t := p.Theme()
			k := max(0, min(pos.Peek(), 1))
			offColor := s.Hex("#cbd5e1")
			if t.Dark {
				offColor = s.Hex("#283349")
			}
			trackColor := offColor.Mix(t.Resolve(t.Accent), k)
			p.Fill(r, trackColor, r.H/2)
			if t.Dark {
				p.Border(r, s.RGBA(255, 255, 255, 0.09*(1-k)+0.16*k), 1, r.H/2)
			} else {
				p.Border(r, s.RGBA(15, 23, 42, 0.08*(1-k)), 1, r.H/2)
			}
			const pad = float32(2.5)
			d := r.H - 2*pad
			knob := ui.Rect{X: r.X + pad + k*(r.W-r.H), Y: r.Y + pad, W: d, H: d}
			p.Shadow(knob, d/2, 0, 1.5, 4, 0, s.RGBA(0, 0, 0, 0.24))
			p.Shadow(knob, d/2, 0, 0.5, 1, 0, s.RGBA(0, 0, 0, 0.14))
			p.Fill(knob, s.Hex("#ffffff"), d/2)
		})
		ui.Effect(func() {
			_ = pos.Get()
			track.Repaint()
		})
	})
	return row
}

func renderDialogHeader(icon *ui.SVG, title, subtitle, closeLabel string, onClose func(), belowHeader func()) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(14, 18, 12, 18),
		s.Gap(10),
		s.Background(dialogChromeBg),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
		s.NoShrink(true),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Box().Style(
				s.Width(34),
				s.Height(34),
				s.Radius(10),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
				s.Background(accentSoftBg),
				s.BorderWidth(1),
				s.BorderColor(accentSoftBorder),
				s.TextColor(accentSoftText),
			).Children(func() {
				ui.Icon(icon).Style(s.Width(16), s.Height(16))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(title).Style(titleStyle, s.SingleLine(true))
				if subtitle != "" {
					ui.Text(subtitle).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
			ui.ButtonBase().Label(closeLabel).Style(iconCloseBtnStyle).OnClick(onClose).Children(func() {
				ui.Icon(icoX).Style(s.Width(15), s.Height(15))
			})
		})
		if belowHeader != nil {
			belowHeader()
		}
	})
}

func renderDialogFooter(content func()) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(11, 18),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(dialogChromeBg),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
		s.NoShrink(true),
	).Children(content)
}

func renderSectionTitle(title string) {
	ui.Text(title).Style(
		s.FontSize(11.5),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Palette.TextMuted),
		s.LetterSpacing(0.25),
	)
}

func renderKbdBadge(text string) ui.Element {
	return ui.Box().Style(
		s.Padding(1, 5),
		s.Radius(5),
		s.Background(surfaceRecessed),
		s.BorderWidth(1),
		s.BorderColor(surfaceControlBorder),
		s.NoShrink(true),
	).Children(func() {
		ui.Text(text).Style(
			s.FontSize(10.5),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.TextMuted),
			s.NoWrap(true),
			tabularNumStyle,
		)
	})
}

func renderAppIconWell(bmp *ui.Bitmap, badgeText string, badgeColor s.Color, size, radius, fontSz float32) {
	if bmp != nil {
		ui.Box().Style(
			s.Width(size),
			s.Height(size),
			s.Radius(radius),
			s.Overflow(s.Clip),
			s.NoShrink(true),
			s.BorderWidth(1),
			s.BorderColor(iconWellBorder),
			s.Shadow(iconShadow),
		).Children(func() {
			ui.Image(bmp).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
		return
	}
	ui.Box().Style(
		s.Width(size),
		s.Height(size),
		s.Radius(radius),
		s.Overflow(s.Clip),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(badgeColor),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, 0.16)),
		s.Shadow(iconShadow),
	).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Insets(0), ui.GradientFill(iconBadgeSheenGrad))
		ui.Text(badgeText).Style(
			s.FontSize(fontSz),
			s.FontWeight(s.Bold),
			s.TextColor(s.Hex("#ffffff")),
		)
	})
}

func renderDisplayAspectPreview(rawSpec func() string, fallbackSpec string) {
	preview := ui.Box().Style(
		s.Width(46),
		s.Height(46),
		s.Radius(10),
		s.NoShrink(true),
		s.Background(surfaceRecessed),
		s.BorderWidth(1),
		s.BorderColor(segTrackBorder),
		s.Shadow(segTrackInsetShadow),
	)
	preview.Draw(func(p *ui.Painter, r ui.Rect) {
		var raw string
		if rawSpec != nil {
			raw = strings.TrimSpace(ui.Untrack(rawSpec))
		}
		if raw == "" {
			raw = strings.TrimSpace(fallbackSpec)
		}
		spec, ok := scrcpy.ParseDisplaySpec(raw)
		w, h := 2.0, 3.0
		if ok && spec.Width > 0 && spec.Height > 0 {
			w, h = float64(spec.Width), float64(spec.Height)
		}
		maxSide := float64(r.W - 14)
		scale := maxSide / max(w, h)
		bw := max(10, float32(w*scale))
		bh := max(10, float32(h*scale))
		bx := r.X + (r.W-bw)*0.5
		by := r.Y + (r.H-bh)*0.5
		box := ui.Rect{X: bx, Y: by, W: bw, H: bh}
		t := p.Theme()
		fill := t.Resolve(t.Accent).Alpha(0.16)
		stroke := t.Resolve(t.Accent)
		if t.Dark {
			fill = t.Resolve(t.Accent).Alpha(0.24)
			stroke = s.Hex("#2dd4bf")
		}
		p.Fill(box, fill, 3)
		p.Border(box, stroke, 1.4, 3)
		p.Fill(ui.Rect{X: bx + 2.5, Y: by + 2.5, W: max(4, bw-5), H: 2}, stroke.Alpha(0.65), 1)
	})
	if rawSpec != nil {
		ui.Effect(func() {
			_ = rawSpec()
			preview.Repaint()
		})
	}
}

func renderQRCodeBox(session *ui.Signal[*scrcpy.QRPairingSession], state *ui.Signal[scrcpy.QRPairingState], boxSize float32) {
	box := ui.Box().
		Label("无线配对二维码").
		Style(
			s.Width(boxSize),
			s.Height(boxSize),
			s.Radius(10),
			s.NoShrink(true),
			s.Background(s.Hex("#ffffff")),
			s.BorderWidth(1),
			s.BorderColor(surfaceCardBorder),
			s.Shadow(cardShadowRestContact),
			s.Opacity(func() float32 {
				if state != nil && state.Get() == scrcpy.QRPairingExpired {
					return 0.45
				}
				return 1
			}),
		)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, s.Hex("#ffffff"), 10)
		sess := session.Peek()
		if sess == nil || sess.Size <= 0 {
			return
		}
		// ISO/IEC 18004 requires a 4-module quiet zone around all four edges so phone
		// cameras reliably detect finder patterns even against dark dialog backgrounds.
		const quietModules = 4
		total := float32(sess.Size + quietModules*2)
		avail := min(r.W, r.H)
		if avail <= 0 {
			return
		}
		cell := float32(math.Floor(float64(avail / total)))
		if cell < 1 {
			cell = avail / total
		}
		gridPx := cell * float32(sess.Size)
		originX := float32(math.Round(float64(r.X + (r.W-gridPx)*0.5)))
		originY := float32(math.Round(float64(r.Y + (r.H-gridPx)*0.5)))
		ink := s.Hex("#000000")
		for y := 0; y < sess.Size; y++ {
			rowY := originY + float32(y)*cell
			x := 0
			for x < sess.Size {
				if !sess.Black(x, y) {
					x++
					continue
				}
				start := x
				for x < sess.Size && sess.Black(x, y) {
					x++
				}
				x0 := originX + float32(start)*cell
				p.Fill(ui.Rect{
					X: x0,
					Y: rowY,
					W: float32(x-start) * cell,
					H: cell,
				}, ink, 0)
			}
		}
	})
	ui.Effect(func() {
		_ = session.Get()
		box.Repaint()
	})
}
