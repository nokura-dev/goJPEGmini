# Changelog

All notable changes to **goJPEGmini** are documented here.
During development, versions follow `1.0-dev.N`. The suffix will be dropped for `1.0`.

## 1.0-dev.4 — 2026-12-30
### Added
- Persistent in-memory native helper (`jpegmini-helper`) linking `libjxl v0.11.1` and `jpegli` with `OPTIMIZE_RAW` (zero temp PPM disk I/O, single `CodecInOut` conversion).
- Secant / linear interpolation distance search in both `jpegmini-helper` and CLI fallback (`internal/optimizer/search.go`), reducing attempts from 5 to ~2.35/image.
- Cross-platform CGO-free P-core auto-detection (`hw.perflevel0.physicalcpu` on macOS, `GetLogicalProcessorInformationEx` `EfficiencyClass` on Windows).
- Animated staggered photo thumbnail stack (one photo every `380 ms`, auto-accelerating to `220 ms` under backlog, `560 px / Q62`, zero double JPEG decode).
- Multi-resolution transparent app icons (`assets/icon.icns`, `assets/icon.ico`, `assets/icon.png`).
- Phase 5 distribution assets: `THIRD_PARTY_NOTICES`, `CHANGELOG.md`, `scripts/install.ps1`, `scripts/release.sh`, root `macos/` and `windows/` release ZIPs, `SHA256SUMS.txt`.
- Error-only diagnostic logging (`errors.log` in `%APPDATA%\goJPEGmini\` on Windows and `~/Library/Application Support/goJPEGmini/` on macOS; not created when 0 errors occur).

### Fixed
- macOS `.app` bundle missing `ssimulacra2` and referencing absolute `/opt/homebrew/` dylib paths (`libgif`, `libjpeg.8`, `libpng16.16`); now fully self-contained with `@rpath` and ad-hoc signed.
- Windows `jpegmini-helper.exe` failing to decode candidate JPEGs when built without external `libjpeg`; switched to statically linked `jxl::extras::DecodeJpeg` (`jpegli`) and binary stdio mode (`_O_BINARY`).

### Changed
- 100-image benchmark (`test/bench/`, cooled MacBook Air M4, 4 P-cores): **34.89 s** CLI / **43 s** GUI (beating JPEGmini's **49 s**), 100/100 `SSIMULACRA2 ≥ 88`, 86.30% reduction.
- Codebase refactoring: unified optimizer factory (`optimizer.NewDefaultOptimizer`), shared `MetadataMode.IsValid()`, shared `PackNRGBA64ToRGB16BE`, deduplicated helper/stats/CLI code.
- Phase 5 distribution updated to local macOS cross-build → ZIP archives in `dist/` (no GitHub Actions, `darwin-arm64` + `windows-amd64` only, Windows PowerShell `install.ps1`).

## 1.0-dev.3 — 2026-12-30
### Added
- Phase 2: `internal/config`, `internal/stats`, `internal/jobs` (recursive scanner, bounded worker pool, per-output-path serialization).
- Phase 3: Full Wails v3 GUI integration, drag-and-drop (`data-file-drop-target`), monotonic aggregated progress ring, status banner, error/warning summary.
- Phase 4: QA regression test suite (`internal/optimizer/qa_test.go`) and `docs/qa-report.md`.

## 1.0-dev.2 — 2026-12-30
### Added
- Phase 1: `internal/codec`, `internal/imageproc`, `internal/optimizer`, `internal/metadata`, `internal/storage`, `cmd/gojpegmini-cli`, `cmd/benchmark`.
- Light UI theme with Pure White Minimal circular meter and bottom-right settings icon.
- Defaults finalized: `High 85 / Excellent 88 / Maximum 90`, `srgb-lanczos3`, 16-bit intermediate, thresholded unsharp mask (`0.15`, threshold `8`), `4:4:4` priority, `--distance` search, `0644` atomic write permissions.

## 1.0-dev.1 — 2026-12-30
### Added
- Phase 0: Wails v3 frameless UI prototype (Vanilla TypeScript + Vite), OS-specific window controls, initial docs (`SPEC.md`, `PLAN.md`, `README.md`, `LICENSE`).
