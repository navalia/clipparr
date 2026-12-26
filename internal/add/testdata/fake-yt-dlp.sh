#!/bin/sh
# Stands in for yt-dlp: replays recorded JSON for the video ID in the last argument.
for url; do :; done
id=${url##*v=}
case $id in
  botcheck000) echo "ERROR: [youtube] $id: Sign in to confirm you're not a bot" >&2; exit 1 ;;
  livestream0) echo '{"id":"livestream0","live_status":"is_live"}' ;;
  stuck000000) sleep 30 ;;
  *) cat "$(dirname "$0")/$id.json" ;;
esac
