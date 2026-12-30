# Native Toolchain Notes (Phase 1.1 PoC)

Updated: 2026-12-30

## Verified on macOS (Apple Silicon / `darwin-arm64`)

| Tool | Status | Path / Source | Notes |
|---|---|---|---|
| `cjpegli` | Built & Verified | `bin/darwin-arm64/cjpegli` (`google/jpegli` @ `c7d342c25d3587ac0110c915989ad94f414b6c8d`) | Built with `cmake 4.5.2`, `ninja 1.13.2`, AppleClang `21.0.0`. Uses `--quality=Q`, `--chroma_subsampling=444\|420`, `--progressive_level=2`. |
| `djpegli` | Built & Verified | `bin/darwin-arm64/djpegli` (same commit) | CLI: `djpegli INPUT OUTPUT` (supports PNG output, `--bitdepth=8\|16`). |
| `ssimulacra2` | Available & Verified | `/opt/homebrew/bin/ssimulacra2` (`jpeg-xl 0.11.1_3`) | CLI: `ssimulacra2 orig distorted`. Accepts both PNG and JPEG inputs; prints float score in `-inf..100`. |
| `butteraugli_main` | Available | `/opt/homebrew/bin/butteraugli_main` (`jpeg-xl 0.11.1_3`) | Available for Phase 1.7 benchmark reporting. |
| Little CMS 2 (`lcms2`) | Installed | Homebrew `little-cms2 2.17` (also bundled statically inside jpegli build) | Ready for ICC color management integration. |

## Dynamic Library Dependencies (`darwin-arm64`)

`cjpegli` / `djpegli` reference:
- `@rpath/libjpegli_threads.0.12.dylib` (copied alongside in `bin/darwin-arm64/` with `@loader_path` rpath)
- `@rpath/libjpegli_cms.0.12.dylib` (copied alongside in `bin/darwin-arm64/` with `@loader_path` rpath)
- Homebrew libs: `libgif.dylib`, `libjpeg.8.dylib`, `libpng16.16.dylib` (to be bundled/statically linked for clean-machine distribution in Phase 5)
- System libs: `libz.1.dylib`, `libc++.1.dylib`, `libSystem.B.dylib`

## Verified Sample Run (`maxLongEdge=1600`, `targetScore=90`)

| File | Resolution | Input | Output | Reduction | SSIMULACRA2 | Selected | Attempts |
|---|---|---|---|---|---|---|---|
| `test/1.jpg` | 5422×3615 → 1600×1067 | 5,427,825 B | 901,534 B | 83.4% | 90.24 | `4:4:4 q=98` | 15 |
| `test/2.jpg` | 5435×3623 → 1600×1067 | 6,412,965 B | 903,336 B | 85.9% | 90.36 | `4:4:4 q=98` | 15 |
| `test/3.jpg` | 5385×3590 → 1600×1067 | 6,366,997 B | 839,244 B | 86.8% | 90.46 | `4:2:0 q=98` | 16 |
| **Total** | | **18,207,787 B** | **2,644,114 B** | **85.5%** | all ≥ 90 | | |

## Remaining Verification Tasks

1. Build `cjpegli`, `djpegli`, and `ssimulacra2` for `darwin-amd64` and `windows-amd64` (Parallels).
2. Static-link or bundle Homebrew dylibs (`libpng`, `libjpeg`, `libgif`) for standalone distribution.
3. Implement ICC color management (`lcms2`) and metadata modes (`keep`, `remove_gps`, `strip`).
4. Run full 100-image benchmark (Phase 1.7).
