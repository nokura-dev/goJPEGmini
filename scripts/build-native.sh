#!/usr/bin/env bash
set -euo pipefail

# Reproducible build script for pinned google/jpegli tools (cjpegli / djpegli).
# Usage: ./scripts/build-native.sh [target-os-arch]
# Example: ./scripts/build-native.sh darwin-arm64

JPEGLI_COMMIT="c7d342c25d3587ac0110c915989ad94f414b6c8d"
TARGET="${1:-$(go env GOOS)-$(go env GOARCH)}"
REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SRC_DIR="${TMPDIR:-/tmp}/gojpegmini-jpegli-src"
BUILD_DIR="${TMPDIR:-/tmp}/gojpegmini-jpegli-build"
OUT_DIR="${REPO_ROOT}/bin/${TARGET}"

echo "Building jpegli (${JPEGLI_COMMIT}) for ${TARGET} -> ${OUT_DIR}"

if [ ! -d "${SRC_DIR}" ]; then
  git clone --recursive --shallow-submodules https://github.com/google/jpegli.git "${SRC_DIR}"
fi
git -C "${SRC_DIR}" fetch origin "${JPEGLI_COMMIT}" || true
git -C "${SRC_DIR}" checkout "${JPEGLI_COMMIT}"
git -C "${SRC_DIR}" submodule update --init --recursive --depth 1

cmake -S "${SRC_DIR}" -B "${BUILD_DIR}" -G Ninja \
  -DCMAKE_BUILD_TYPE=Release \
  -DBUILD_TESTING=OFF \
  -DJPEGXL_ENABLE_BENCHMARK=OFF \
  -DJPEGXL_ENABLE_EXAMPLES=OFF \
  -DJPEGXL_ENABLE_MANPAGES=OFF \
  -DJPEGXL_ENABLE_VIEWERS=OFF \
  -DJPEGXL_ENABLE_PLUGINS=OFF

cmake --build "${BUILD_DIR}" --target cjpegli djpegli -j"$(sysctl -n hw.ncpu 2>/dev/null || nproc || echo 4)"

mkdir -p "${OUT_DIR}"
if [ "$(go env GOOS)" = "windows" ]; then
  cp "${BUILD_DIR}/tools/cjpegli.exe" "${BUILD_DIR}/tools/djpegli.exe" "${OUT_DIR}/"
else
  cp "${BUILD_DIR}/tools/cjpegli" "${BUILD_DIR}/tools/djpegli" "${OUT_DIR}/"
  cp "${BUILD_DIR}/lib/"libjpegli_*.dylib "${OUT_DIR}/" 2>/dev/null || true
  if command -v install_name_tool >/dev/null 2>&1; then
    install_name_tool -add_rpath @loader_path "${OUT_DIR}/cjpegli" 2>/dev/null || true
    install_name_tool -add_rpath @loader_path "${OUT_DIR}/djpegli" 2>/dev/null || true
  fi
fi

echo "Done. Installed tools in ${OUT_DIR}:"
ls -lh "${OUT_DIR}"
