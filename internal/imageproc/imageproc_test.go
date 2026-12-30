package imageproc

import (
	"image"
	"image/color"
	"testing"
)

func TestCalculateTargetSize(t *testing.T) {
	tests := []struct {
		name              string
		w, h, maxLongEdge int
		wantW, wantH      int
		wantErr           bool
	}{
		{"landscape 3:2", 6000, 4000, 1600, 1600, 1067, false},
		{"portrait 2:3", 4000, 6000, 1600, 1067, 1600, false},
		{"landscape 4:3", 4000, 3000, 1600, 1600, 1200, false},
		{"no upscale", 800, 600, 1600, 800, 600, false},
		{"exact edge", 1600, 900, 1600, 1600, 900, false},
		{"1px image", 1, 1, 1600, 1, 1, false},
		{"extreme ratio", 10000, 1, 1600, 1600, 1, false},
		{"invalid maxLongEdge", 100, 100, 0, 0, 0, true},
		{"invalid image size", 0, 100, 1600, 0, 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotW, gotH, err := CalculateTargetSize(tt.w, tt.h, tt.maxLongEdge)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %dx%d", gotW, gotH)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotW != tt.wantW || gotH != tt.wantH {
				t.Fatalf("got %dx%d, want %dx%d", gotW, gotH, tt.wantW, tt.wantH)
			}
			if gotW > tt.maxLongEdge || gotH > tt.maxLongEdge {
				t.Fatalf("exceeded maxLongEdge %d: got %dx%d", tt.maxLongEdge, gotW, gotH)
			}
		})
	}
}

func TestValidateDimensions(t *testing.T) {
	if err := ValidateDimensions(6000, 4000, MaxInputPixels); err != nil {
		t.Fatalf("expected valid dimensions, got %v", err)
	}
	if err := ValidateDimensions(20000, 20000, MaxInputPixels); err == nil {
		t.Fatal("expected error for exceeding max pixels")
	}
	if err := ValidateDimensions(-1, 100, MaxInputPixels); err == nil {
		t.Fatal("expected error for negative width")
	}
}

func TestApplyOrientationDimensionsAndCorners(t *testing.T) {
	// 2x3 image with distinct corners
	src := image.NewNRGBA(image.Rect(0, 0, 2, 3))
	src.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255}) // top-left: red
	src.SetNRGBA(1, 0, color.NRGBA{G: 255, A: 255}) // top-right: green
	src.SetNRGBA(0, 2, color.NRGBA{B: 255, A: 255}) // bottom-left: blue

	for ori := 1; ori <= 8; ori++ {
		out := ApplyOrientation(src, ori)
		b := out.Bounds()
		if ori >= 5 {
			if b.Dx() != 3 || b.Dy() != 2 {
				t.Fatalf("orientation %d: got %dx%d, want 3x2", ori, b.Dx(), b.Dy())
			}
		} else {
			if b.Dx() != 2 || b.Dy() != 3 {
				t.Fatalf("orientation %d: got %dx%d, want 2x3", ori, b.Dx(), b.Dy())
			}
		}
	}

	// Verify 90 CW (orientation 6): old top-left (red) -> new top-right (2, 0)
	rot90 := ApplyOrientation(src, 6)
	r, g, b, _ := rot90.At(2, 0).RGBA()
	if r == 0 || g != 0 || b != 0 {
		t.Fatalf("orientation 6 top-right expected red, got rgba(%d,%d,%d)", r, g, b)
	}
}

func TestResizeLinearLanczos3(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	dst, err := ResizeLinearLanczos3(src, 60, 40)
	if err != nil {
		t.Fatalf("resize failed: %v", err)
	}
	if dst.Bounds().Dx() != 60 || dst.Bounds().Dy() != 40 {
		t.Fatalf("got %dx%d, want 60x40", dst.Bounds().Dx(), dst.Bounds().Dy())
	}
	c := dst.NRGBAAt(30, 20)
	if absDiff(c.R, 200) > 2 || absDiff(c.G, 100) > 2 || absDiff(c.B, 50) > 2 {
		t.Fatalf("solid color shifted too much: got %+v", c)
	}
}

func absDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}
