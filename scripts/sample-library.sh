#!/usr/bin/env bash
# Create .dev/library with small generated videos named as in SPEC.md section 4.
# Existing files are left alone.
set -euo pipefail

library="$(cd "$(dirname "$0")/.." && pwd)/.dev/library"

colours=(0x3b5b92 0x9a5b5c 0x3f7d5c 0x8a6d3b 0x5d4a7e 0x2f7f86)
count=0
text=$(mktemp)
trap 'rm -f "$text"' EXIT

# Each video is a plain colour with the artist's name, one word per line, so that
# it stays readable when a poster crops the sides.
make_video() {
  local target="$library/$1" artist video audio colour
  colour=${colours[count++ % ${#colours[@]}]}
  [[ -e $target ]] && return
  mkdir -p "$(dirname "$target")"
  case $target in
    *.webm) video=libvpx-vp9 audio=libopus ;;
    *) video=libx264 audio=aac ;;
  esac
  artist=$(basename "$(dirname "$target")")
  printf '%s' "${artist// /$'\n'}" >"$text"
  ffmpeg -v error -nostdin -f lavfi -i "color=c=$colour:size=640x360:rate=25:duration=$2" \
    -f lavfi -i "sine=duration=$2" \
    -vf "drawtext=textfile=$text:expansion=none:fontcolor=white:fontsize=36:x=(w-tw)/2:y=(h-th)/2" \
    -c:v "$video" -c:a "$audio" -shortest "$target"
}

make_video "videos/Ember/Ember - Rising Star.mp4" 3
make_video "videos/Lenora/Lenora - Open Sky (1991-2015 Live History).mp4" 4
make_video "videos/Linkin Park/Linkin Park - Numb.mp4" 3
make_video "videos/Linkin Park/Linkin Park - Numb ⧸ Encore.mp4" 4
make_video "videos/Linkin Park/Linkin Park - P5hng Me A＊Wy (Live In Texas).mp4" 5
make_video "videos/Linkin Park/Linkin Park - Papercut.mkv" 3
make_video "videos/Linkin Park/Linkin Park - What I've Done.mp4" 3

make_video "concerts/Indigo Harbour Band/Indigo Harbour Band - Live Riverside 2010.mp4" 20
make_video "concerts/Lenora/Lenora - LENOLIVE - Arena 2008.mp4" 25
make_video "concerts/Linkin Park/Linkin Park - Carson, Honda Civic Tour 2012.mp4" 20
make_video "concerts/Linkin Park/Linkin Park - Live at Pinkpop 2007.webm" 10
make_video "concerts/Linkin Park/Linkin Park - Live In Texas 2003.mp4" 30

# One artist has its own poster; the others show a frame.
poster="$library/videos/Lenora/poster.jpg"
[[ -e $poster ]] || ffmpeg -v error -nostdin -f lavfi -i "color=c=0x9a5b5c:size=400x600" -frames:v 1 "$poster"

echo "Sample library ready in $library"
