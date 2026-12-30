package codec

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseSSIMULACRA2Score(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    float64
		wantErr bool
	}{
		{name: "normal", input: "91.4251\n", want: 91.4251},
		{name: "perfect", input: "100\n", want: 100.0},
		{name: "negative", input: "-12.5\n", want: -12.5},
		{name: "multiline", input: "info line\n88.75\n", want: 88.75},
		{name: "empty", input: "   \n ", wantErr: true},
		{name: "nan", input: "NaN\n", wantErr: true},
		{name: "inf", input: "+Inf\n", wantErr: true},
		{name: "garbage", input: "error: cannot decode\n", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseSSIMULACRA2Score(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %v", tt.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tt.input, err)
			}
			if math.Abs(got-tt.want) > 1e-9 {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolverFindsMissingToolError(t *testing.T) {
	r := &Resolver{SearchDirs: []string{t.TempDir()}, AllowPATH: false}
	if _, err := r.Resolve(ToolCjpegli); err == nil {
		t.Fatal("expected error when tool is missing")
	}
}

func TestExecutorContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	exec := NewExecutor(5 * time.Second)
	_, _, err := exec.Run(ctx, "/usr/bin/true")
	if err == nil {
		t.Fatal("expected cancellation error")
	}
}

// TestSSIMULACRA2RealBinary verifies real libjxl ssimulacra2 invocation when installed locally.
func TestSSIMULACRA2RealBinary(t *testing.T) {
	r := NewDefaultResolver(true)
	bin, err := r.Resolve(ToolSSIMULACRA2)
	if err != nil {
		t.Skipf("ssimulacra2 not installed: %v", err)
	}

	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "sample.png")
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 4), G: uint8(y * 4), B: 128, A: 255})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	ev := &SSIMULACRA2Evaluator{Binary: bin, Executor: NewExecutor(30 * time.Second)}
	score, err := ev.Evaluate(context.Background(), imgPath, imgPath)
	if err != nil {
		t.Fatalf("real ssimulacra2 failed: %v", err)
	}
	if score < 99.0 {
		t.Fatalf("expected identical image score >= 99, got %v", score)
	}
	t.Logf("real ssimulacra2 identical image score = %.4f (bin=%s)", score, bin)
}
