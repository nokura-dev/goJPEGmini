package imageproc

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

// MaxInputPixels is the provisional safety limit (100M pixels) before decoding.
const MaxInputPixels int64 = 100_000_000

// ResizeFilter selects the resampling kernel and color space.
type ResizeFilter string

const (
	FilterLinearLanczos3 ResizeFilter = "linear-lanczos3"
	FilterSRGBLanczos3   ResizeFilter = "srgb-lanczos3"
	FilterCatmullRom     ResizeFilter = "catmull-rom"
	FilterMitchell       ResizeFilter = "mitchell"
)

// ValidateDimensions checks width/height for non-positive values, int64 overflow,
// and the maximum pixel count limit.
func ValidateDimensions(width, height int, maxPixels int64) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("invalid image dimensions: %dx%d", width, height)
	}
	if maxPixels <= 0 {
		maxPixels = MaxInputPixels
	}
	w := int64(width)
	h := int64(height)
	if w > math.MaxInt64/h {
		return fmt.Errorf("image dimensions overflow: %dx%d", width, height)
	}
	if w*h > maxPixels {
		return fmt.Errorf("image exceeds max pixel limit (%d > %d): %dx%d", w*h, maxPixels, width, height)
	}
	return nil
}

// CalculateTargetSize computes the resized dimensions preserving aspect ratio,
// without upscaling or cropping, guaranteeing max(newW, newH) <= maxLongEdge.
func CalculateTargetSize(width, height, maxLongEdge int) (int, int, error) {
	if width <= 0 || height <= 0 {
		return 0, 0, fmt.Errorf("invalid image dimensions: %dx%d", width, height)
	}
	if maxLongEdge <= 0 {
		return 0, 0, fmt.Errorf("maxLongEdge must be positive, got %d", maxLongEdge)
	}

	longEdge := width
	if height > longEdge {
		longEdge = height
	}
	if longEdge <= maxLongEdge {
		return width, height, nil
	}

	scale := float64(maxLongEdge) / float64(longEdge)
	newW := int(math.Round(float64(width) * scale))
	newH := int(math.Round(float64(height) * scale))

	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}
	if newW > maxLongEdge {
		newW = maxLongEdge
	}
	if newH > maxLongEdge {
		newH = maxLongEdge
	}
	return newW, newH, nil
}

// ApplyOrientation transforms img according to EXIF Orientation values 1..8.
func ApplyOrientation(src image.Image, orientation int) image.Image {
	if src == nil {
		return nil
	}
	if orientation <= 1 || orientation > 8 {
		return src
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.NRGBA

	switch orientation {
	case 2:
		dst = image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(w-1-x, y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	case 3:
		dst = image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	case 4:
		dst = image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	case 5:
		dst = image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(y, x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	case 6:
		dst = image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(h-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	case 7:
		dst = image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(h-1-y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	case 8:
		dst = image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	}
	return dst
}

func sRGBToLinear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func linearToSRGB(c float64) float64 {
	if c <= 0 {
		return 0
	}
	if c >= 1 {
		return 1
	}
	if c <= 0.0031308 {
		return c * 12.92
	}
	return 1.055*math.Pow(c, 1.0/2.4) - 0.055
}

func clamp01(c float64) float64 {
	if c <= 0 {
		return 0
	}
	if c >= 1 {
		return 1
	}
	return c
}

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	px := math.Pi * x
	return math.Sin(px) / px
}

func lanczos3(x float64) float64 {
	ax := math.Abs(x)
	if ax >= 3.0 {
		return 0
	}
	return sinc(ax) * sinc(ax/3.0)
}

func cubicBC(x, b, c float64) float64 {
	ax := math.Abs(x)
	if ax < 1.0 {
		return ((12-9*b-6*c)*ax*ax*ax + (-18+12*b+6*c)*ax*ax + (6 - 2*b)) / 6.0
	}
	if ax < 2.0 {
		return ((-b-6*c)*ax*ax*ax + (6*b+30*c)*ax*ax + (-12*b-48*c)*ax + (8*b + 24*c)) / 6.0
	}
	return 0
}

func kernelFunc(filter ResizeFilter) (fn func(float64) float64, support float64, linear bool) {
	switch filter {
	case FilterSRGBLanczos3:
		return lanczos3, 3.0, false
	case FilterCatmullRom:
		return func(x float64) float64 { return cubicBC(x, 0.0, 0.5) }, 2.0, false
	case FilterMitchell:
		return func(x float64) float64 { return cubicBC(x, 1.0/3.0, 1.0/3.0) }, 2.0, false
	default:
		return lanczos3, 3.0, true
	}
}

type tap struct {
	index  int
	weight float64
}

func buildKernel(srcSize, dstSize int, fn func(float64) float64, baseSupport float64) [][]tap {
	scale := float64(srcSize) / float64(dstSize)
	support := baseSupport
	if scale > 1.0 {
		support *= scale
	}

	table := make([][]tap, dstSize)
	for dst := 0; dst < dstSize; dst++ {
		center := (float64(dst)+0.5)*scale - 0.5
		left := int(math.Floor(center - support))
		right := int(math.Ceil(center + support))
		if left < 0 {
			left = 0
		}
		if right >= srcSize {
			right = srcSize - 1
		}

		taps := make([]tap, 0, right-left+1)
		var sum float64
		for src := left; src <= right; src++ {
			dx := float64(src) - center
			if scale > 1.0 {
				dx /= scale
			}
			w := fn(dx)
			if w != 0 {
				taps = append(taps, tap{index: src, weight: w})
				sum += w
			}
		}
		if sum != 0 {
			inv := 1.0 / sum
			for i := range taps {
				taps[i].weight *= inv
			}
		} else {
			clamped := int(math.Round(center))
			if clamped < 0 {
				clamped = 0
			}
			if clamped >= srcSize {
				clamped = srcSize - 1
			}
			taps = append(taps, tap{index: clamped, weight: 1.0})
		}
		table[dst] = taps
	}
	return table
}

// ResizeLinearLanczos3 resizes src using Linear RGB Lanczos3 (default filter).
func ResizeLinearLanczos3(src image.Image, dstW, dstH int) (*image.NRGBA, error) {
	return ResizeWithFilter(src, dstW, dstH, FilterLinearLanczos3)
}

// ResizeWithFilter resizes src to dstW x dstH using the selected kernel and color space.
func ResizeWithFilter(src image.Image, dstW, dstH int, filter ResizeFilter) (*image.NRGBA, error) {
	if src == nil {
		return nil, fmt.Errorf("source image is nil")
	}
	if dstW <= 0 || dstH <= 0 {
		return nil, fmt.Errorf("invalid target dimensions: %dx%d", dstW, dstH)
	}

	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW == dstW && srcH == dstH {
		out := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
		for y := 0; y < dstH; y++ {
			for x := 0; x < dstW; x++ {
				out.Set(x, y, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)))
			}
		}
		return out, nil
	}

	kfn, support, linear := kernelFunc(filter)

	var lut [256]float64
	for i := 0; i < 256; i++ {
		v := float64(i) / 255.0
		if linear {
			lut[i] = sRGBToLinear(v)
		} else {
			lut[i] = v
		}
	}

	horiz := buildKernel(srcW, dstW, kfn, support)
	tmp := make([]float64, srcH*dstW*3)
	row := make([]float64, srcW*3)

	for y := 0; y < srcH; y++ {
		for x := 0; x < srcW; x++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			row[x*3+0] = lut[c.R]
			row[x*3+1] = lut[c.G]
			row[x*3+2] = lut[c.B]
		}
		base := y * dstW * 3
		for x := 0; x < dstW; x++ {
			var r, g, bl float64
			for _, t := range horiz[x] {
				idx := t.index * 3
				r += row[idx] * t.weight
				g += row[idx+1] * t.weight
				bl += row[idx+2] * t.weight
			}
			di := base + x*3
			tmp[di+0] = r
			tmp[di+1] = g
			tmp[di+2] = bl
		}
	}

	vert := buildKernel(srcH, dstH, kfn, support)
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		taps := vert[y]
		for x := 0; x < dstW; x++ {
			var r, g, bl float64
			for _, t := range taps {
				idx := (t.index*dstW + x) * 3
				r += tmp[idx] * t.weight
				g += tmp[idx+1] * t.weight
				bl += tmp[idx+2] * t.weight
			}
			if linear {
				r = linearToSRGB(r)
				g = linearToSRGB(g)
				bl = linearToSRGB(bl)
			} else {
				r = clamp01(r)
				g = clamp01(g)
				bl = clamp01(bl)
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(r * 255.0)),
				G: uint8(math.Round(g * 255.0)),
				B: uint8(math.Round(bl * 255.0)),
				A: 255,
			})
		}
	}
	return dst, nil
}

// ApplyUnsharpMask applies a lightweight 3x3 Gaussian unsharp mask in-place copy
// with the given amount (0 = no-op, typical subtle output sharpening 0.15..0.40).
func ApplyUnsharpMask(src *image.NRGBA, amount float64) *image.NRGBA {
	return ApplyUnsharpMaskThreshold(src, amount, 0)
}

// ApplyUnsharpMaskThreshold applies a thresholded (coring) 3x3 unsharp mask so only
// edges where |pixel - blur| > threshold are sharpened, avoiding noise amplification.
func ApplyUnsharpMaskThreshold(src *image.NRGBA, amount float64, threshold float64) *image.NRGBA {
	if src == nil || amount <= 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))

	for y := 0; y < h; y++ {
		ym := y - 1
		if ym < 0 {
			ym = 0
		}
		yp := y + 1
		if yp >= h {
			yp = h - 1
		}
		for x := 0; x < w; x++ {
			xm := x - 1
			if xm < 0 {
				xm = 0
			}
			xp := x + 1
			if xp >= w {
				xp = w - 1
			}

			c := src.NRGBAAt(x, y)
			n00 := src.NRGBAAt(xm, ym)
			n10 := src.NRGBAAt(x, ym)
			n20 := src.NRGBAAt(xp, ym)
			n01 := src.NRGBAAt(xm, y)
			n21 := src.NRGBAAt(xp, y)
			n02 := src.NRGBAAt(xm, yp)
			n12 := src.NRGBAAt(x, yp)
			n22 := src.NRGBAAt(xp, yp)

			blurR := (float64(n00.R) + 2*float64(n10.R) + float64(n20.R) +
				2*float64(n01.R) + 4*float64(c.R) + 2*float64(n21.R) +
				float64(n02.R) + 2*float64(n12.R) + float64(n22.R)) / 16.0
			blurG := (float64(n00.G) + 2*float64(n10.G) + float64(n20.G) +
				2*float64(n01.G) + 4*float64(c.G) + 2*float64(n21.G) +
				float64(n02.G) + 2*float64(n12.G) + float64(n22.G)) / 16.0
			blurB := (float64(n00.B) + 2*float64(n10.B) + float64(n20.B) +
				2*float64(n01.B) + 4*float64(c.B) + 2*float64(n21.B) +
				float64(n02.B) + 2*float64(n12.B) + float64(n22.B)) / 16.0

			dR := float64(c.R) - blurR
			dG := float64(c.G) - blurG
			dB := float64(c.B) - blurB
			if math.Abs(dR) < threshold {
				dR = 0
			}
			if math.Abs(dG) < threshold {
				dG = 0
			}
			if math.Abs(dB) < threshold {
				dB = 0
			}

			dst.SetNRGBA(x, y, color.NRGBA{
				R: clampByte(float64(c.R) + amount*dR),
				G: clampByte(float64(c.G) + amount*dG),
				B: clampByte(float64(c.B) + amount*dB),
				A: c.A,
			})
		}
	}
	return dst
}

// ResizeWithFilter16 resizes src to dstW x dstH keeping full 16-bit precision per channel.
func ResizeWithFilter16(src image.Image, dstW, dstH int, filter ResizeFilter) (*image.NRGBA64, error) {
	if src == nil {
		return nil, fmt.Errorf("source image is nil")
	}
	if dstW <= 0 || dstH <= 0 {
		return nil, fmt.Errorf("invalid target dimensions: %dx%d", dstW, dstH)
	}

	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW == dstW && srcH == dstH {
		out := image.NewNRGBA64(image.Rect(0, 0, dstW, dstH))
		for y := 0; y < dstH; y++ {
			for x := 0; x < dstW; x++ {
				out.Set(x, y, color.NRGBA64Model.Convert(src.At(b.Min.X+x, b.Min.Y+y)))
			}
		}
		return out, nil
	}

	kfn, support, linear := kernelFunc(filter)
	horiz := buildKernel(srcW, dstW, kfn, support)
	tmp := make([]float64, srcH*dstW*3)
	row := make([]float64, srcW*3)

	for y := 0; y < srcH; y++ {
		switch typed := src.(type) {
		case *image.NRGBA:
			rowPix := typed.Pix[(b.Min.Y+y-typed.Rect.Min.Y)*typed.Stride:]
			baseX := (b.Min.X - typed.Rect.Min.X) * 4
			for x := 0; x < srcW; x++ {
				off := baseX + x*4
				r := float64(rowPix[off]) / 255.0
				g := float64(rowPix[off+1]) / 255.0
				bl := float64(rowPix[off+2]) / 255.0
				if linear {
					r = sRGBToLinear(r)
					g = sRGBToLinear(g)
					bl = sRGBToLinear(bl)
				}
				row[x*3+0] = r
				row[x*3+1] = g
				row[x*3+2] = bl
			}
		case *image.YCbCr:
			sy := b.Min.Y + y
			for x := 0; x < srcW; x++ {
				sx := b.Min.X + x
				yi := typed.YOffset(sx, sy)
				ci := typed.COffset(sx, sy)
				rr, gg, bb := color.YCbCrToRGB(typed.Y[yi], typed.Cb[ci], typed.Cr[ci])
				r := float64(rr) / 255.0
				g := float64(gg) / 255.0
				bl := float64(bb) / 255.0
				if linear {
					r = sRGBToLinear(r)
					g = sRGBToLinear(g)
					bl = sRGBToLinear(bl)
				}
				row[x*3+0] = r
				row[x*3+1] = g
				row[x*3+2] = bl
			}
		default:
			for x := 0; x < srcW; x++ {
				c := color.NRGBA64Model.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA64)
				r := float64(c.R) / 65535.0
				g := float64(c.G) / 65535.0
				bl := float64(c.B) / 65535.0
				if linear {
					r = sRGBToLinear(r)
					g = sRGBToLinear(g)
					bl = sRGBToLinear(bl)
				}
				row[x*3+0] = r
				row[x*3+1] = g
				row[x*3+2] = bl
			}
		}
		base := y * dstW * 3
		for x := 0; x < dstW; x++ {
			var r, g, bl float64
			for _, t := range horiz[x] {
				idx := t.index * 3
				r += row[idx] * t.weight
				g += row[idx+1] * t.weight
				bl += row[idx+2] * t.weight
			}
			di := base + x*3
			tmp[di+0] = r
			tmp[di+1] = g
			tmp[di+2] = bl
		}
	}

	vert := buildKernel(srcH, dstH, kfn, support)
	dst := image.NewNRGBA64(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		taps := vert[y]
		for x := 0; x < dstW; x++ {
			var r, g, bl float64
			for _, t := range taps {
				idx := (t.index*dstW + x) * 3
				r += tmp[idx] * t.weight
				g += tmp[idx+1] * t.weight
				bl += tmp[idx+2] * t.weight
			}
			if linear {
				r = linearToSRGB(r)
				g = linearToSRGB(g)
				bl = linearToSRGB(bl)
			} else {
				r = clamp01(r)
				g = clamp01(g)
				bl = clamp01(bl)
			}
			dst.SetNRGBA64(x, y, color.NRGBA64{
				R: clampUint16(r * 65535.0),
				G: clampUint16(g * 65535.0),
				B: clampUint16(bl * 65535.0),
				A: 65535,
			})
		}
	}
	return dst, nil
}

// ApplyUnsharpMask16 applies a thresholded (coring) 3x3 unsharp mask at 16-bit precision.
// threshold8 is expressed on the 0..255 scale (e.g. 6.0..12.0) and scaled to 16-bit.
func ApplyUnsharpMask16(src *image.NRGBA64, amount float64, threshold8 float64) *image.NRGBA64 {
	if src == nil || amount <= 0 {
		return src
	}
	thresh := threshold8 * 257.0
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA64(image.Rect(0, 0, w, h))

	for y := 0; y < h; y++ {
		ym := y - 1
		if ym < 0 {
			ym = 0
		}
		yp := y + 1
		if yp >= h {
			yp = h - 1
		}
		for x := 0; x < w; x++ {
			xm := x - 1
			if xm < 0 {
				xm = 0
			}
			xp := x + 1
			if xp >= w {
				xp = w - 1
			}

			c := src.NRGBA64At(x, y)
			n00 := src.NRGBA64At(xm, ym)
			n10 := src.NRGBA64At(x, ym)
			n20 := src.NRGBA64At(xp, ym)
			n01 := src.NRGBA64At(xm, y)
			n21 := src.NRGBA64At(xp, y)
			n02 := src.NRGBA64At(xm, yp)
			n12 := src.NRGBA64At(x, yp)
			n22 := src.NRGBA64At(xp, yp)

			blurR := (float64(n00.R) + 2*float64(n10.R) + float64(n20.R) +
				2*float64(n01.R) + 4*float64(c.R) + 2*float64(n21.R) +
				float64(n02.R) + 2*float64(n12.R) + float64(n22.R)) / 16.0
			blurG := (float64(n00.G) + 2*float64(n10.G) + float64(n20.G) +
				2*float64(n01.G) + 4*float64(c.G) + 2*float64(n21.G) +
				float64(n02.G) + 2*float64(n12.G) + float64(n22.G)) / 16.0
			blurB := (float64(n00.B) + 2*float64(n10.B) + float64(n20.B) +
				2*float64(n01.B) + 4*float64(c.B) + 2*float64(n21.B) +
				float64(n02.B) + 2*float64(n12.B) + float64(n22.B)) / 16.0

			dR := float64(c.R) - blurR
			dG := float64(c.G) - blurG
			dB := float64(c.B) - blurB
			if math.Abs(dR) < thresh {
				dR = 0
			}
			if math.Abs(dG) < thresh {
				dG = 0
			}
			if math.Abs(dB) < thresh {
				dB = 0
			}

			dst.SetNRGBA64(x, y, color.NRGBA64{
				R: clampUint16(float64(c.R) + amount*dR),
				G: clampUint16(float64(c.G) + amount*dG),
				B: clampUint16(float64(c.B) + amount*dB),
				A: c.A,
			})
		}
	}
	return dst
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func clampUint16(v float64) uint16 {
	if v <= 0 {
		return 0
	}
	if v >= 65535 {
		return 65535
	}
	return uint16(math.Round(v))
}

// WriteLosslessPNG encodes img as a lossless PNG file.
func WriteLosslessPNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// PackNRGBA64ToRGB16BE packs an *image.NRGBA64 into tightly packed big-endian 16-bit RGB bytes.
func PackNRGBA64ToRGB16BE(img *image.NRGBA64) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	rgb := make([]byte, w*h*6)
	pos := 0
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+w*8]
		for x := 0; x < w; x++ {
			off := x * 8
			// NRGBA64 Pix is already big-endian R(2) G(2) B(2) A(2).
			rgb[pos] = row[off]
			rgb[pos+1] = row[off+1]
			rgb[pos+2] = row[off+2]
			rgb[pos+3] = row[off+3]
			rgb[pos+4] = row[off+4]
			rgb[pos+5] = row[off+5]
			pos += 6
		}
	}
	return rgb
}

// WriteLosslessPPM16 writes img as an uncompressed big-endian 16-bit binary PPM (P6, maxval 65535).
// Both cjpegli and ssimulacra2 read P6 16-bit PPM natively without zlib overhead.
func WriteLosslessPPM16(path string, img *image.NRGBA64) error {
	b := img.Bounds()
	hdr := fmt.Sprintf("P6\n%d %d\n65535\n", b.Dx(), b.Dy())
	rgb := PackNRGBA64ToRGB16BE(img)
	buf := make([]byte, len(hdr)+len(rgb))
	copy(buf, hdr)
	copy(buf[len(hdr):], rgb)
	return os.WriteFile(path, buf, 0o644)
}
