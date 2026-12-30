package optimizer

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nokura-dev/goJPEGmini/internal/codec"
	"github.com/nokura-dev/goJPEGmini/internal/imageproc"
)

func sha256File(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s for hash: %v", path, err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func writeSampleJPEG(t *testing.T, path string, w, h, quality int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x * 3 + y) % 256),
				G: uint8((y * 5 + x) % 256),
				B: uint8((x + y*2) % 256),
				A: 255,
			})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: quality}); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()
}

func TestQASourceIntegrityAndPreservationOnFailure(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "写真 サンプル 01.jpg")
	dst := filepath.Join(tmp, "出力 フォルダ", "写真 サンプル 01.jpg")
	writeSampleJPEG(t, src, 320, 200, 92)
	srcHash := sha256File(t, src)

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("previous-output"), 0o644); err != nil {
		t.Fatal(err)
	}

	opt := &Optimizer{
		Encoder: &codec.MockEncoder{
			ErrorFn: func(codec.EncodeOptions) error { return fmt.Errorf("injected encode failure") },
		},
		Evaluator: &codec.MockEvaluator{},
	}
	_, err := opt.Optimize(context.Background(), src, dst, DefaultOptimizeOptions(), nil)
	if err == nil {
		t.Fatal("expected failure from injected encode error")
	}
	if got := sha256File(t, src); got != srcHash {
		t.Fatal("source file hash changed after failure")
	}
	gotDst, _ := os.ReadFile(dst)
	if string(gotDst) != "previous-output" {
		t.Fatalf("existing output was corrupted on failure: got %q", string(gotDst))
	}
}

func TestQACorruptJPEGAndSameFileRejected(t *testing.T) {
	tmp := t.TempDir()
	corrupt := filepath.Join(tmp, "corrupt.jpg")
	out := filepath.Join(tmp, "out.jpg")
	if err := os.WriteFile(corrupt, []byte("not a jpeg at all"), 0o644); err != nil {
		t.Fatal(err)
	}

	opt := &Optimizer{
		Encoder:   &codec.MockEncoder{},
		Evaluator: &codec.MockEvaluator{},
	}
	if _, err := opt.Optimize(context.Background(), corrupt, out, DefaultOptimizeOptions(), nil); err == nil {
		t.Fatal("expected error for corrupt JPEG")
	}

	valid := filepath.Join(tmp, "valid.jpg")
	writeSampleJPEG(t, valid, 100, 100, 85)
	if _, err := opt.Optimize(context.Background(), valid, valid, DefaultOptimizeOptions(), nil); err == nil {
		t.Fatal("expected error when overwriting source file directly")
	}
}

func TestQASizeIncreaseStillSaved(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "tiny_lowq.jpg")
	dst := filepath.Join(tmp, "out.jpg")
	writeSampleJPEG(t, src, 64, 64, 20)
	srcInfo, _ := os.Stat(src)

	// Encode a valid larger JPEG candidate so dimension/format check passes.
	largerCand := filepath.Join(tmp, "larger.jpg")
	writeSampleJPEG(t, largerCand, 64, 64, 100)
	largerBytes, _ := os.ReadFile(largerCand)
	if int64(len(largerBytes)) <= srcInfo.Size() {
		t.Skip("test setup did not produce larger JPEG")
	}

	opt := &Optimizer{
		Encoder: &codec.MockEncoder{
			SizeFn: func(codec.EncodeOptions) int { return len(largerBytes) },
		},
		Evaluator: &codec.MockEvaluator{
			ScoreFn: func(compressed string) (float64, error) { return 95.0, nil },
		},
	}
	// Replace mock encoder behavior by writing the real larger JPEG bytes.
	opt.Encoder = realBytesEncoder{data: largerBytes}
	res, err := opt.Optimize(context.Background(), src, dst, DefaultOptimizeOptions(), nil)
	if err != nil {
		t.Fatalf("expected size-increase save to succeed, got %v", err)
	}
	if res.SavedBytes >= 0 || res.ReductionRate >= 0 {
		t.Fatalf("expected negative savings, got saved=%d rate=%.4f", res.SavedBytes, res.ReductionRate)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("expected output saved even when larger: %v", err)
	}
}

type realBytesEncoder struct {
	data []byte
}

func (e realBytesEncoder) Encode(_ context.Context, _, dst string, _ codec.EncodeOptions) error {
	return os.WriteFile(dst, e.data, 0o644)
}

func TestQARealToolchainEndToEnd(t *testing.T) {
	resolver := codec.NewDefaultResolver(true)
	cjpegli, err := resolver.Resolve(codec.ToolCjpegli)
	if err != nil {
		t.Skipf("cjpegli not available: %v", err)
	}
	ssim, err := resolver.Resolve(codec.ToolSSIMULACRA2)
	if err != nil {
		t.Skipf("ssimulacra2 not available: %v", err)
	}

	tmp := t.TempDir()
	// Include Unicode + spaces and verify 1x1 edge case and normal resize.
	cases := []struct {
		name      string
		w, h      int
		maxEdge   int
		wantW     int
		wantH     int
		target    float64
		filter    imageproc.ResizeFilter
		use16Bit  bool
	}{
		{"1x1 edge.jpg", 1, 1, 1600, 1, 1, 80, imageproc.FilterSRGBLanczos3, true},
		{"標準 テスト＋全角／1.jpg", 800, 600, 400, 400, 300, 88, imageproc.FilterSRGBLanczos3, true},
		{"extreme_ratio.jpg", 1200, 40, 600, 600, 20, 85, imageproc.FilterSRGBLanczos3, true},
	}

	exec := codec.NewExecutor(60 * time.Second)
	opt := &Optimizer{
		Encoder:   &codec.JpegliEncoder{Binary: cjpegli, Executor: exec},
		Evaluator: &codec.SSIMULACRA2Evaluator{Binary: ssim, Executor: exec},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := filepath.Join(tmp, "in", tc.name)
			dst := filepath.Join(tmp, "out", tc.name)
			writeSampleJPEG(t, src, tc.w, tc.h, 90)
			srcHash := sha256File(t, src)

			opts := DefaultOptimizeOptions()
			opts.MaxLongEdge = tc.maxEdge
			opts.TargetScore = tc.target
			opts.ResizeFilter = tc.filter
			opts.Use16Bit = tc.use16Bit

			res, err := opt.Optimize(context.Background(), src, dst, opts, nil)
			if err != nil {
				t.Fatalf("Optimize failed: %v", err)
			}
			if res.OutputWidth != tc.wantW || res.OutputHeight != tc.wantH {
				t.Fatalf("got %dx%d, want %dx%d", res.OutputWidth, res.OutputHeight, tc.wantW, tc.wantH)
			}
			if gotHash := sha256File(t, src); gotHash != srcHash {
				t.Fatal("source hash changed after optimization")
			}
			info, err := os.Stat(dst)
			if err != nil {
				t.Fatalf("output missing: %v", err)
			}
			if info.Mode().Perm() != 0o644 {
				t.Fatalf("expected perm 0644, got %04o", info.Mode().Perm())
			}
		})
	}
}
