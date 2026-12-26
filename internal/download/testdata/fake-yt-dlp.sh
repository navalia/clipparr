#!/bin/sh
# Stands in for yt-dlp downloads. The video ID picks the behaviour; FAKE_CLIP is the result.
out=
while [ $# -gt 0 ]; do
  [ "$1" = "-o" ] && out=$2
  url=$1
  shift
done
id=${url##*v=}
file=$(echo "$out" | sed 's/%(ext)s/mp4/')
progress() { echo "PROGRESS {\"downloaded_bytes\":$1,\"total_bytes\":100,\"speed\":1048576,\"eta\":2,\"filename\":\"$2\"}"; }
echo "[info] $id: Downloading 1 format(s): 137+140"
progress 50 video
case $id in
  botcheck000) echo "ERROR: [youtube] $id: Sign in to confirm you're not a bot" >&2; exit 1 ;;
  slow0000000) echo partial >"$file.part"; sleep 30 & echo $! >"$FAKE_CLIP.child"; wait ;;
esac
progress 100 video
progress 100 audio
echo "[Merger] Merging formats into \"$file\""
[ "$id" = broken00000 ] && { echo "not a video" >"$file"; exit 0; }
cp "$FAKE_CLIP" "$file"
