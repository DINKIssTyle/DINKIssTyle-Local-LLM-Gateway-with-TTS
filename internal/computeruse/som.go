package computeruse

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
)

// RenderSoM draws lightweight numbered badges ([1], [2], ...) and subtle outlines
// for each interactive UIElement onto a copy of srcPNG, then encodes as JPEG
// (quality 82) for compact local-VLM transport. If srcPNG is not a valid PNG
// (e.g. synthetic test bytes), it returns srcPNG untouched with "image/png".
func RenderSoM(srcPNG []byte, elements []UIElement, cursor *Point) ([]byte, string) {
	img, err := png.Decode(bytes.NewReader(srcPNG))
	if err != nil {
		return srcPNG, "image/png"
	}
	b := img.Bounds()
	canvas := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(canvas, canvas.Bounds(), img, b.Min, draw.Src)

	for i, el := range elements {
		if el.Width < 4 || el.Height < 4 {
			continue
		}
		boxColor := color.RGBA{R: 220, G: 38, B: 38, A: 215} // high-contrast red
		if el.Focused {
			boxColor = color.RGBA{R: 37, G: 99, B: 235, A: 235} // blue for focused
		} else if el.Sensitive {
			boxColor = color.RGBA{R: 217, G: 119, B: 6, A: 235} // amber for sensitive
		}
		drawRectOutline(canvas, el.X, el.Y, el.Width, el.Height, 1, boxColor)
		label := fmt.Sprintf("%d", i+1)
		if len(el.ID) > 1 && el.ID[0] == 'e' {
			label = el.ID[1:]
		}
		drawBadge(canvas, el.X, el.Y, label, boxColor)
	}

	if cursor != nil && cursor.X >= 0 && cursor.X < b.Dx() && cursor.Y >= 0 && cursor.Y < b.Dy() {
		drawCrosshair(canvas, cursor.X, cursor.Y, 9, color.RGBA{R: 16, G: 185, B: 129, A: 240})
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 82}); err != nil {
		return srcPNG, "image/png"
	}
	return buf.Bytes(), "image/jpeg"
}

// EncodeObservationJPEG converts a raw PNG observation to JPEG (quality 82)
// for fast local-VLM transfer, falling back to PNG if decoding fails.
func EncodeObservationJPEG(srcPNG []byte) ([]byte, string) {
	img, err := png.Decode(bytes.NewReader(srcPNG))
	if err != nil {
		return srcPNG, "image/png"
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil {
		return srcPNG, "image/png"
	}
	return buf.Bytes(), "image/jpeg"
}

// RenderTargetPreview draws a clear target crosshair (and optional element box)
// onto a downscaled thumbnail (max width 720px) for live UI preview and HITL
// confirmation cards.
func RenderTargetPreview(srcPNG []byte, targetX, targetY *int, box *UIElement) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(srcPNG))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	canvas := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(canvas, canvas.Bounds(), img, b.Min, draw.Src)

	highlight := color.RGBA{R: 239, G: 68, B: 68, A: 245}
	if box != nil && box.Width > 0 && box.Height > 0 {
		drawRectOutline(canvas, box.X, box.Y, box.Width, box.Height, 3, highlight)
	}
	if targetX != nil && targetY != nil {
		drawCrosshair(canvas, *targetX, *targetY, 18, highlight)
		drawCircleOutline(canvas, *targetX, *targetY, 14, highlight)
	}

	preview := downscaleMaxWidth(canvas, 720)
	var buf bytes.Buffer
	if err := png.Encode(&buf, preview); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func downscaleMaxWidth(src *image.RGBA, maxW int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW || w == 0 || h == 0 {
		return src
	}
	newW := maxW
	newH := max(1, h*newW/w)
	return resizeBilinear(src, newW, newH)
}

// resizeBilinear performs high-quality bilinear downscaling while preserving
// exact pixel origin at (0, 0).
func resizeBilinear(src image.Image, dstW, dstH int) *image.RGBA {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return dst
	}
	scaleX := float64(srcW) / float64(dstW)
	scaleY := float64(srcH) / float64(dstH)
	for y := 0; y < dstH; y++ {
		fy := float64(y) * scaleY
		y0 := int(fy)
		y1 := min(y0+1, srcH-1)
		wy := fy - float64(y0)
		for x := 0; x < dstW; x++ {
			fx := float64(x) * scaleX
			x0 := int(fx)
			x1 := min(x0+1, srcW-1)
			wx := fx - float64(x0)

			c00 := color.RGBAModel.Convert(src.At(b.Min.X+x0, b.Min.Y+y0)).(color.RGBA)
			if wx == 0 && wy == 0 {
				dst.SetRGBA(x, y, c00)
				continue
			}
			c10 := color.RGBAModel.Convert(src.At(b.Min.X+x1, b.Min.Y+y0)).(color.RGBA)
			c01 := color.RGBAModel.Convert(src.At(b.Min.X+x0, b.Min.Y+y1)).(color.RGBA)
			c11 := color.RGBAModel.Convert(src.At(b.Min.X+x1, b.Min.Y+y1)).(color.RGBA)

			w00 := (1 - wx) * (1 - wy)
			w10 := wx * (1 - wy)
			w01 := (1 - wx) * wy
			w11 := wx * wy

			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(float64(c00.R)*w00 + float64(c10.R)*w10 + float64(c01.R)*w01 + float64(c11.R)*w11 + 0.5),
				G: uint8(float64(c00.G)*w00 + float64(c10.G)*w10 + float64(c01.G)*w01 + float64(c11.G)*w11 + 0.5),
				B: uint8(float64(c00.B)*w00 + float64(c10.B)*w10 + float64(c01.B)*w01 + float64(c11.B)*w11 + 0.5),
				A: uint8(float64(c00.A)*w00 + float64(c10.A)*w10 + float64(c01.A)*w01 + float64(c11.A)*w11 + 0.5),
			})
		}
	}
	return dst
}

func drawRectOutline(dst *image.RGBA, x, y, w, h, thickness int, c color.RGBA) {
	b := dst.Bounds()
	for t := 0; t < thickness; t++ {
		for px := x; px < x+w; px++ {
			blendPixel(dst, b, px, y+t, c)
			blendPixel(dst, b, px, y+h-1-t, c)
		}
		for py := y; py < y+h; py++ {
			blendPixel(dst, b, x+t, py, c)
			blendPixel(dst, b, x+w-1-t, py, c)
		}
	}
}

func drawCrosshair(dst *image.RGBA, cx, cy, radius int, c color.RGBA) {
	b := dst.Bounds()
	outline := color.RGBA{R: 255, G: 255, B: 255, A: 230}
	for d := -radius; d <= radius; d++ {
		for dy := -2; dy <= 2; dy++ {
			blendPixel(dst, b, cx+d, cy+dy, outline)
		}
		for dx := -2; dx <= 2; dx++ {
			blendPixel(dst, b, cx+dx, cy+d, outline)
		}
	}
	for d := -radius; d <= radius; d++ {
		for dy := -1; dy <= 1; dy++ {
			blendPixel(dst, b, cx+d, cy+dy, c)
		}
		for dx := -1; dx <= 1; dx++ {
			blendPixel(dst, b, cx+dx, cy+d, c)
		}
	}
}

func drawCircleOutline(dst *image.RGBA, cx, cy, r int, c color.RGBA) {
	b := dst.Bounds()
	rMin := (r - 2) * (r - 2)
	rMax := (r + 1) * (r + 1)
	for dy := -r - 1; dy <= r+1; dy++ {
		for dx := -r - 1; dx <= r+1; dx++ {
			d2 := dx*dx + dy*dy
			if d2 >= rMin && d2 <= rMax {
				blendPixel(dst, b, cx+dx, cy+dy, c)
			}
		}
	}
}

// 3x5 tiny pixel bitmap font for digits 0-9.
var tinyDigits = [10][5]uint8{
	{0b111, 0b101, 0b101, 0b101, 0b111}, // 0
	{0b010, 0b110, 0b010, 0b010, 0b111}, // 1
	{0b111, 0b001, 0b111, 0b100, 0b111}, // 2
	{0b111, 0b001, 0b111, 0b001, 0b111}, // 3
	{0b101, 0b101, 0b111, 0b001, 0b001}, // 4
	{0b111, 0b100, 0b111, 0b001, 0b111}, // 5
	{0b111, 0b100, 0b111, 0b101, 0b111}, // 6
	{0b111, 0b001, 0b001, 0b010, 0b010}, // 7
	{0b111, 0b101, 0b111, 0b101, 0b111}, // 8
	{0b111, 0b101, 0b111, 0b001, 0b111}, // 9
}

func drawBadge(dst *image.RGBA, x, y int, digits string, bg color.RGBA) {
	if len(digits) == 0 {
		return
	}
	b := dst.Bounds()
	scale := 2
	charW := 3 * scale
	charH := 5 * scale
	pad := 2
	gap := 2
	badgeW := pad*2 + len(digits)*charW + (len(digits)-1)*gap
	badgeH := pad*2 + charH

	bx := max(0, min(x, b.Dx()-badgeW))
	by := max(0, min(y-badgeH, b.Dy()-badgeH))
	if y < badgeH {
		by = min(y, b.Dy()-badgeH)
	}
	for py := by; py < by+badgeH; py++ {
		for px := bx; px < bx+badgeW; px++ {
			blendPixel(dst, b, px, py, bg)
		}
	}
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	for i, ch := range digits {
		if ch < '0' || ch > '9' {
			continue
		}
		glyph := tinyDigits[ch-'0']
		ox := bx + pad + i*(charW+gap)
		oy := by + pad
		for row := 0; row < 5; row++ {
			for col := 0; col < 3; col++ {
				if (glyph[row] & (1 << (2 - col))) != 0 {
					for sy := 0; sy < scale; sy++ {
						for sx := 0; sx < scale; sx++ {
							blendPixel(dst, b, ox+col*scale+sx, oy+row*scale+sy, white)
						}
					}
				}
			}
		}
	}
}

func blendPixel(dst *image.RGBA, b image.Rectangle, x, y int, c color.RGBA) {
	if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
		return
	}
	if c.A == 255 {
		dst.SetRGBA(x, y, c)
		return
	}
	bg := dst.RGBAAt(x, y)
	a := float64(c.A) / 255.0
	inv := 1.0 - a
	dst.SetRGBA(x, y, color.RGBA{
		R: uint8(float64(c.R)*a + float64(bg.R)*inv + 0.5),
		G: uint8(float64(c.G)*a + float64(bg.G)*inv + 0.5),
		B: uint8(float64(c.B)*a + float64(bg.B)*inv + 0.5),
		A: 255,
	})
}
