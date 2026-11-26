#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="$(tr -d '[:space:]' < VERSION)"
OUT_DIR="${OUT_DIR:-$ROOT/dist}"
LDFLAGS="-s -w -X main.version=${VERSION}"

mkdir -p "$OUT_DIR"

build_one() {
	local goos="$1"
	local goarch="$2"
	local out_name="ntrip-accounts-${goos}-${goarch}"
	echo "Building ${goos}/${goarch} -> ${OUT_DIR}/${out_name}"
	GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 \
		go build -ldflags "$LDFLAGS" -o "${OUT_DIR}/${out_name}" ./cmd/ntrip-accounts
}

build_one linux amd64
build_one linux arm64
build_one darwin arm64

if [[ "${BUILD_ALL:-}" == "1" || "${1:-}" == "--all" ]]; then
	build_one darwin amd64
fi

echo "Done. Binaries in ${OUT_DIR}"
