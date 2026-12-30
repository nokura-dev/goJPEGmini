# goJPEGmini — Phase 4 QA Verification Report

- **Date**: 2026-12-30
- **Version**: `1.0-dev.3`
- **Host**: macOS (`darwin-arm64`, Apple Silicon M4)

## Automated Checks Summary

| Check | Result |
|---|---|
| `go test -race ./...` (all 8 packages) | **PASS** (0 data races) |
| `go vet ./...` | **PASS** (0 issues) |
| `npm --prefix frontend run typecheck` (`tsc --noEmit`) | **PASS** (0 errors) |
| `npm --prefix frontend run build` (`vite build`) | **PASS** |
| Real toolchain E2E QA (`internal/optimizer/qa_test.go`) | **PASS** (`1x1 edge.jpg`, `標準 テスト＋全角／1.jpg`, `extreme_ratio.jpg`) |
| Source SHA-256 integrity after optimize & injected failure | **PASS** |
| Existing output preserved on error / cancel | **PASS** |
| Output file permissions (`0644`) | **PASS** |
| Size-increase output saved with negative savings | **PASS** |
| Corrupt JPEG / identical source / hard-link rejection | **PASS** |
| Recursive scan, symlink skip, output-inside-input exclusion | **PASS** |
| Same-output serialization & concurrent queue safety | **PASS** |
| Config / stats persistence & corrupted JSON recovery | **PASS** |
| Cross-compile Windows x64 GUI (`bin/goJPEGmini.exe`) | **PASS** |

## 100-Image Production Pipeline QA Benchmark (`--workers 4`)

- **Dataset**: `test/bench/` (100 real photos, 463.20 MB; Canon EOS R6 `.jpg` + iPhone 16 `.jpeg`, Unicode paths)
- **Pipeline**: stdlib `*image.YCbCr` decode → fast `srgb-lanczos3` 16-bit resize → thresholded sharpen (`0.15 / threshold=8`) → uncompressed 16-bit PPM (`P6`) → `cjpegli` (`--distance`, `4:4:4` priority, `progressive_level=2`) → `ssimulacra2` → EXIF/GPS rewrite (`keep`) → atomic save (`0644`)

| Metric | Phase 1 PoC (1 worker) | Phase 4 Production (4 workers) |
|---|---|---|
| Processed | 100 / 100 | **100 / 100** (0 errors, 0 warnings) |
| Target achievement (`SSIMULACRA2 ≥ 88`) | 100.0% | **100.0% (100 / 100)** |
| Total input → output | 463.20 → 61.66 MB | **463.20 → 63.19 MB** (`400.01 MB` / **86.36%** saved) |
| Mean output size | 616.6 KB | **631.9 KB** |
| SSIMULACRA2 | min 88.00 / mean 88.05 / max 88.26 | min **88.00** / median **88.14** / mean **88.14** / max **88.36** |
| Attempts per image | min 8 / mean 8.08 / max 9 | min **5** / median **5.0** / max **5** |
| Subsampling | `4:4:4` = 100 | **`4:4:4` = 100** |
| Wall time (100 images) | 1,193.48 s | **65.95 s** (**18.1× faster**, ~0.66 s/img effective) |
| Peak RSS memory | 820 MB | **1.01 GB** (footprint 1.18 GB) |
| Leaked temp dirs (`gojpegmini-job-*`) | 0 | **0** |

## Known Remaining Items (Outside macOS Host)

1. **Windows x64 native tools**: Build `cjpegli.exe`, `djpegli.exe`, and `ssimulacra2.exe` in Phase 5 CI and verify real end-to-end Windows conversion, console suppression, and clean-machine offline execution inside Parallels.
2. **macOS Intel (`darwin-amd64`)**: Build native binaries in Phase 5 CI.
3. **Little CMS 2 wide-gamut ICC conversion**: Verify Adobe RGB / Display P3 / CMYK test assets when available.
4. **Controlled multi-encoder comparison**: Go stdlib JPEG / `libjpeg-turbo` / MozJPEG comparison on a redistributable corpus.
5. **Speed gap to JPEGmini (49 s)**: Current 4-worker CLI/GUI throughput is **~60–66 s** on 100 photos (vs. JPEGmini's **49 s**).
