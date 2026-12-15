package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

// RenderBadgedTrayIcon composites an anti-aliased unread indicator dot at the top-right
// corner of basePNG when unreadCount > 0. Returns basePNG unchanged otherwise.
func RenderBadgedTrayIcon(basePNG []byte, unreadCount int) []byte {
	if unreadCount <= 0 || len(basePNG) == 0 {
		return basePNG
	}
	src, err := png.Decode(bytes.NewReader(basePNG))
	if err != nil {
		return basePNG
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 8 || h < 8 {
		return basePNG
	}

	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)

	minDim := float64(min(w, h))
	outerR := max(4.0, minDim*0.21)
	innerR := max(2.8, outerR*0.74)
	pad := max(1.0, minDim*0.03)
	cx := float64(w) - outerR - pad
	cy := outerR + pad

	minX := max(0, int(math.Floor(cx-outerR-1.5)))
	maxX := min(w-1, int(math.Ceil(cx+outerR+1.5)))
	minY := max(0, int(math.Floor(cy-outerR-1.5)))
	maxY := min(h-1, int(math.Ceil(cy+outerR+1.5)))

	ringCol := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	dotCol := color.NRGBA{R: 225, G: 29, B: 72, A: 255}

	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			covOuter := clampUnit(outerR + 0.6 - d)
			if covOuter <= 0 {
				continue
			}
			cur := dst.NRGBAAt(x, y)
			blended := blendNRGBA(cur, ringCol, covOuter)
			if covInner := clampUnit(innerR + 0.6 - d); covInner > 0 {
				blended = blendNRGBA(blended, dotCol, covInner)
			}
			dst.SetNRGBA(x, y, blended)
		}
	}

	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return basePNG
	}
	return out.Bytes()
}

func clampUnit(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

func blendNRGBA(dst, src color.NRGBA, cov float64) color.NRGBA {
	sa := (float64(src.A) / 255.0) * cov
	if sa <= 0 {
		return dst
	}
	da := float64(dst.A) / 255.0
	outA := sa + da*(1.0-sa)
	if outA <= 0 {
		return color.NRGBA{}
	}
	blendCh := func(dCh, sCh uint8) uint8 {
		val := (float64(sCh)*sa + float64(dCh)*da*(1.0-sa)) / outA
		return uint8(math.Round(min(255, max(0, val))))
	}
	return color.NRGBA{
		R: blendCh(dst.R, src.R),
		G: blendCh(dst.G, src.G),
		B: blendCh(dst.B, src.B),
		A: uint8(math.Round(min(255, max(0, outA*255.0)))),
	}
}
