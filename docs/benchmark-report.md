# goJPEGmini — Phase 1.7 Benchmark Report (100 Real Photos)

- **Date**: 2026-12-30
- **Version**: `1.0-dev.2`
- **Host**: macOS (`darwin-arm64`, Apple Silicon)
- **Dataset**: `test/bench/` — 100 photos (463.20 MB total; Canon EOS R6 `.jpg` + iPhone 16 `.jpeg`, including Unicode fullwidth slash filenames such as `f／1.6`, `+5／3`; excluded from Git via `.gitignore`)

## Settings

- Max long edge: `1600 px` (no upscaling, aspect ratio preserved)
- Target metric: **SSIMULACRA2 ≥ `88.0`** (default **Excellent** preset)
- Resize filter: `srgb-lanczos3` (16-bit intermediate PNG)
- Sharpening: thresholded unsharp mask (`amount=0.15`, `threshold=8` on 0..255 scale)
- Codec: `google/jpegli` @ `c7d342c25d3587ac0110c915989ad94f414b6c8d` (`--distance` continuous binary search, `4:4:4` priority, `progressive_level=2`)
- Secondary metric: `butteraugli_main` (`jpeg-xl 0.11.1_3`)
- Metadata mode: `keep` (EXIF/GPS preserved, Orientation normalized to `1`, dimensions updated, stale thumbnail removed)
- Execution mode: sequential (`bin/benchmark`)

## Summary Results

| Metric | Value |
|---|---|
| Processed | **100 / 100** (0 errors, 0 warnings) |
| Target achievement (`SSIMULACRA2 ≥ 88`) | **100 / 100 (100.0%)** (acceptance criterion: ≥ 99%) |
| Total input size | **463,196,793 B (463.20 MB)** |
| Total output size | **61,661,290 B (61.66 MB)** |
| Total saved | **401,535,503 B (401.54 MB / 86.69%)** |
| Mean output size per image | **616.6 KB** (min 159.3 KB / max 1,321.8 KB) |
| Size-increased outputs | **0** |
| Subsampling selected | **`4:4:4` = 100**, `4:2:0` = 0 |
| SSIMULACRA2 | min `88.00` / p10 `88.01` / median **`88.04`** / mean **`88.05`** / max `88.26` |
| Butteraugli distance | min `0.844` / median **`1.210`** / mean **`1.212`** / max `1.712` |
| Search attempts per image | min `8` / median **`8.0`** / mean **`8.08`** / max `9` |
| Elapsed time per image | min `7.64 s` / median **`11.60 s`** / mean **`11.93 s`** / max `21.44 s` |
| Total wall time (sequential) | **1193.48 s (19m 54s)** |
| Peak RSS memory (`/usr/bin/time -l`) | **859,652,096 B (~820 MB)** |
| Peak memory footprint | **1,122,174,296 B (~1.07 GB)** |

## Notable Extreme Outputs

### Largest 5 Outputs
| Output Size | SSIMULACRA2 | Butteraugli | Mode | Filename (truncated) |
|---|---|---|---|---|
| 1,321,765 B | 88.01 | 0.978 | `4:4:4 d=0.445` | `2026-12-28 12.37.18 R6 RF20-50mm ... 35mm f6` |
| 1,204,201 B | 88.01 | 1.113 | `4:4:4 d=0.522` | `2026-12-28 13.06.06 R6 RF20-50mm ... 29mm f7` |
| 1,080,517 B | 88.01 | 1.213 | `4:4:4 d=0.363` | `2026-10-18 09.55.00 R6 RF24-105mm 24mm f7.1` |
| 1,056,486 B | 88.04 | 0.940 | `4:4:4 d=0.522` | `2026-10-18 09.05.08 R6 RF24-105mm 24mm f5.6 ... +5／3` |
| 1,049,486 B | 88.10 | 0.891 | `4:4:4 d=0.516` | `2026-10-18 09.02.25 R6 RF24-105mm 35mm f5.6 ... -1` |

### Smallest 5 Outputs
| Output Size | SSIMULACRA2 | Butteraugli | Mode | Filename (truncated) |
|---|---|---|---|---|
| 159,342 B | 88.06 | 1.372 | `4:4:4 d=0.827` | `2026-10-18 09.56.00 R6 RF24-105mm 24mm f5.0` |
| 206,071 B | 88.00 | 1.596 | `4:4:4 d=0.724` | `2026-10-18 09.45.24 R6 RF24-105mm 38mm f5.0` |
| 218,748 B | 88.03 | 1.363 | `4:4:4 d=0.809` | `2026-12-27 12.53.53 R6 RF20-50mm ... 47mm f4` |
| 226,249 B | 88.04 | 1.146 | `4:4:4 d=0.642` | `2026-08-09 02.37.25 iPhone 16 ...` |
| 240,729 B | 88.08 | 1.208 | `4:4:4 d=0.896` | `2026-10-18 09.42.37 R6 RF24-105mm 35mm f4.5` |

## Optimization Progression (100-image set, `test/bench/`)

| Stage | Wall Time (100 images) | Speedup vs Baseline | Notes |
|---|---|---|---|
| Phase 1 PoC (sequential) | **1,193.48 s** | 1.0× | 1 worker, PNG 16-bit, `djpegli`→PNG, `butteraugli` every attempt, ~8 attempts |
| + 4 workers + final-only Butteraugli + smart `--distance` | **~140 s** | **8.5×** | ~3–5 attempts/image |
| + 16-bit PPM (`P6`) + fast `YCbCr` resize + GUI skips `butteraugli`/`djpegli` PNG round-trip | **~60 s** | **19.9×** | 65.95 s CLI / ~60 s GUI, 5 attempts/image |
| + Persistent native helper (`jpegmini-helper`) | **~53 s** (est.) | **22.5×** | In-memory `jpegli` + `SSIMULACRA2`, binary search 5 attempts/image (`mean 2.11 s/img`) |
| **Target (JPEGmini)** | **49 s** | 24.4× | User-measured on same 100-image set |
| **+ Secant / linear interpolation search + fast thumbnail path** | **35.02 s** | **34.1×** | 100/100 met, mean `2.35` attempts (median `2.0`), 63.44 MB (86.30% saved), GUI real run **39 s** |
| **+ `OPTIMIZE_RAW` (zero disk I/O / single decode) + `DECODE_RAW` (full-res SIMD) + thumbnail 560px/Q62 + CLI secant fallback** | **33.46 s** | **35.7×** | 100/100 met, 62.43 MB, `sys=14.15 s`, `ctx_sw=88,637`, GUI **44 s** (pipe/GC contention) |
| **+ Drop `DECODE_RAW` + P-core auto-detect (4 P-cores, cooled MacBook Air M4)** | **34.89 s** | **34.2×** | **100/100 met, 63.44 MB (86.30%), `sys=7.12 s`, `ctx_sw=2,622`, peak footprint `1.25 GB`, 95.5% P-core util** |

## Findings & Phase 1 Determination

1. **Acceptance criterion met**: `100/100 (100.0%)` achieved `SSIMULACRA2 ≥ 88.0` with **zero errors and zero warnings**, including Unicode paths.
2. **Continuous `--distance` search is highly efficient**: Every image converged in **8–9 attempts** (mean `8.08`), hitting `88.05` on average (overshoot of only `+0.05` SSIMULACRA2 points!).
3. **Performance target (JPEGmini parity)**: JPEGmini converted the same 100-image set in **49 seconds (~0.49 s/image)**, vs. our sequential PoC's **1193.48 seconds (~11.93 s/image)**. Reaching ~49 s is now the explicit optimization goal via:
   - Bounded parallel worker pool (Phase 2)
   - Running `butteraugli_main` only on the final candidate instead of every search attempt
   - Smarter initial `--distance` guess (e.g., ~`0.52` for `target=88`) to reduce attempts from ~8 to ~2–4
   - Reducing PNG I/O / subprocess overhead (e.g., uncompressed PPM/PAM or thin persistent native helper/cgo if needed)
4. **Pending comparisons (outside this run)**: Controlled same-resolution comparisons against Go stdlib JPEG, `libjpeg-turbo`, MozJPEG, and redistributable public benchmark corpora can be added in Phase 4.
