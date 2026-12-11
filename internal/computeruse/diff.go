package computeruse

import (
	"bytes"
	"image"
	"image/png"
	"math"
)

const (
	diffSampleW       = 64
	diffSampleH       = 36
	diffPixelDeltaMin = 14 // ignore sub-pixel / compression noise
	diffChangedMin    = 0.004
)

// VisualDiff compares two PNG screenshots by downsampling both to a compact
// 64x36 grayscale grid and returning the fraction of changed cells (0.0..1.0)
// plus whether the screen meaningfully changed. Returns (0, true) when either
// image cannot be decoded so callers never falsely assume "unchanged".
func VisualDiff(prevPNG, nextPNG []byte) (float64, bool) {
	if len(prevPNG) == 0 || len(nextPNG) == 0 {
		return 0, true
	}
	a, err1 := png.Decode(bytes.NewReader(prevPNG))
	b, err2 := png.Decode(bytes.NewReader(nextPNG))
	if err1 != nil || err2 != nil {
		return 0, true
	}
	ga := sampleGrayGrid(a)
	gb := sampleGrayGrid(b)
	changed := 0
	for i := range ga {
		if math.Abs(float64(ga[i])-float64(gb[i])) >= diffPixelDeltaMin {
			changed++
		}
	}
	ratio := float64(changed) / float64(len(ga))
	ratio = math.Round(ratio*10000) / 10000
	return ratio, ratio >= diffChangedMin
}

func sampleGrayGrid(img image.Image) [diffSampleW * diffSampleH]uint8 {
	var grid [diffSampleW * diffSampleH]uint8
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return grid
	}
	for y := 0; y < diffSampleH; y++ {
		sy := b.Min.Y + y*h/diffSampleH
		for x := 0; x < diffSampleW; x++ {
			sx := b.Min.X + x*w/diffSampleW
			r, g, bl, _ := img.At(sx, sy).RGBA()
			// Standard Rec.601 luma in 0..255
			luma := (299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000
			grid[y*diffSampleW+x] = uint8(luma)
		}
	}
	return grid
}
