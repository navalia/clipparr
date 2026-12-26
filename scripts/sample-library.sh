#!/usr/bin/env bash
# Create .dev/library with small generated videos named like the real library.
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

# The file names of the real library, as listed on the server on 2026-12-26.
while IFS= read -r file; do
  case $file in
    concerts/*) make_video "$file" 20 ;;
    *) make_video "$file" 3 ;;
  esac
done <<'LIST'
videos/Linkin Park/Linkin Park - P5hng Me A＊Wy (Live In Texas).mp4
videos/Linkin Park/Linkin Park - What I've Done.mp4
videos/Linkin Park/Linkin Park - Waiting For The End.mp4
videos/Linkin Park/Linkin Park - New Divide.mp4
videos/Linkin Park/Linkin Park - Leave Out All The Rest.mp4
videos/Linkin Park/Linkin Park - Numb ⧸ Encore.mp4
videos/Linkin Park/Linkin Park - CASTLE OF GLASS.mp4
videos/Linkin Park/Linkin Park - BURN IT DOWN.mp4
videos/Linkin Park/Linkin Park - Numb.mp4
videos/Linkin Park/Linkin Park - Faint.mp4
videos/Linkin Park/Linkin Park - From The Inside.mp4
videos/Linkin Park/Linkin Park - Breaking the Habit.mp4
videos/Linkin Park/Linkin Park - Somewhere I Belong.mp4
videos/Linkin Park/Linkin Park - Bleed It Out.mp4
videos/Linkin Park/Linkin Park - Papercut.mkv
videos/Linkin Park/Linkin Park - Sharp Edges (One More Light Live).mkv
videos/Linkin Park/Linkin Park - Two Faced.mkv
videos/Ember/Ember - Rising Star.mp4
videos/Lenora/Lenora - Open Sky (1991-2015 Live History).mp4
videos/Lenora/Lenora - Paper Boats.mp4
videos/Lenora/Lenora - Never Mind.mp4
videos/Lenora/Lenora - On My Mind.mp4
videos/Lenora/Lenora - Featherweight.mp4
concerts/Linkin Park/Linkin Park - Live In Texas 2003.mp4
concerts/Linkin Park/Linkin Park - Live at Milton Keynes 2008.mp4
concerts/Linkin Park/Linkin Park - iTunes Festival 2011.mp4
concerts/Linkin Park/Linkin Park - Carson, Honda Civic Tour 2012.mp4
concerts/Linkin Park/Linkin Park - Birmingham UK 2017.mp4
concerts/Linkin Park/Linkin Park - Club Nokia X-Games 2012.mp4
concerts/Linkin Park/Linkin Park - Live at Pinkpop 2007.webm
concerts/Linkin Park/Linkin Park - Live at Pinkpop 2012.webm
concerts/Lenora/Lenora - LENOLIVE - Arena 2008.mp4
concerts/Indigo Harbour Band/Indigo Harbour Band - Live Riverside 2010.mp4
LIST

# macOS leftovers, which the scan must ignore.
touch "$library/videos/.DS_Store" "$library/concerts/.DS_Store"

# One artist has its own poster; the others show a frame.
poster="$library/videos/Lenora/poster.jpg"
[[ -e $poster ]] || ffmpeg -v error -nostdin -f lavfi -i "color=c=0x9a5b5c:size=400x600" -frames:v 1 "$poster"

echo "Sample library ready in $library"
