#!/bin/sh
# Stands in for yt-dlp: replays recorded JSON for the video ID or search in the last argument.
for url; do :; done
case $url in
  ytsearch25:botcheck) echo "ERROR: Sign in to confirm you're not a bot" >&2; exit 1 ;;
  ytsearch25:*) cat "$(dirname "$0")/search.json"; exit ;;
esac
id=${url##*v=}
case $id in
  botcheck000) echo "ERROR: [youtube] $id: Sign in to confirm you're not a bot" >&2; exit 1 ;;
  livestream0) echo '{"id":"livestream0","live_status":"is_live"}' ;;
  stuck000000) sleep 30 ;;
  *) cat "$(dirname "$0")/$id.json" ;;
esac
