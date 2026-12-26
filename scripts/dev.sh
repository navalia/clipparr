#!/usr/bin/env bash
# Run Clipparr in the code-server container against the sample library.
set -euo pipefail

cd "$(dirname "$0")/.."
export PATH="$PWD/.tools/go/bin:$PWD/.tools/bin:$PATH"
export GOPATH="$PWD/.tools/gopath" GOCACHE="$PWD/.tools/gocache" GOTOOLCHAIN=local

export YTDLP_PATH="${YTDLP_PATH:-$PWD/.tools/bin/yt-dlp}"
export PORT="${PORT:-7979}"
export BASE_PATH="${BASE_PATH:-/absproxy/$PORT}"
export CONFIG_DIR="${CONFIG_DIR:-$PWD/.dev/config}"
export VIDEOS_DIR="${VIDEOS_DIR:-$PWD/.dev/library/videos}"
export CONCERTS_DIR="${CONCERTS_DIR:-$PWD/.dev/library/concerts}"

exec go run ./cmd/clipparr
