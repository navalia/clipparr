<p align="center">
  <img src="docs/logo.png" alt="" width="96">
</p>

# Clipparr

A self-hosted, Radarr-style web app that downloads music videos and concerts from
YouTube into an existing library. For personal use with content you are allowed to
download.

Requirements are in [SPEC.md](SPEC.md).

![Library](docs/library.png)

| Add a video | Queue |
|---|---|
| ![Download dialog](docs/add-dialog.png) | ![Download queue](docs/queue.png) |

## Features

**Add New**

- Paste a YouTube link or search, with results as a list or a grid
- Artist and title suggested from the video, with duplicate and similar-artist warnings
- Resolutions up to 4K, with estimated size
- **Discover**: an artist's music videos and concerts from MusicBrainz, and songs from Spotify
- **Playlists**: your Spotify playlists, each song searched on YouTube
- **Spotify**: search artists and songs in the Spotify catalogue

**Library**

- Music videos and concerts, as posters or a table
- In-browser playback (no transcoding) and media info
- Bulk rename with preview
- Edit a video's artist and title, or rename and merge artists
- Delete files or artists, with an optional recycling bin

**Activity**

- Download queue with live progress, cancel and retry
- History with the full error of failed downloads

**Settings and system**

- File naming, file management, permissions, default quality
- Login, optionally disabled for local addresses
- YouTube (cookies) and Spotify connectors
- Status, disk space, logs, yt-dlp update

Phone layout included.

## Install

The image is built on the host (x86-64) and is not in any registry. Adjust the paths in the
commands below and in `compose.yml.example` to your system.

1. Create the folders **before** starting the stack, or Docker creates them as `root`:

   ```bash
   sudo mkdir -p /srv/appdata/clipparr/config /srv/media/music-trial/{videos,concerts}
   sudo chown -R 1000:1000 /srv/appdata/clipparr /srv/media/music-trial
   ```

2. Build the image from the source folder:

   ```bash
   sudo DOCKER_CONFIG=/tmp/docker-config docker build -t clipparr:latest .
   ```

   `DOCKER_CONFIG` is needed on hosts where `/root` is read-only.

3. In Portainer: **Stacks → Add stack → Web editor**, paste `compose.yml.example`, deploy.
   The example joins the external network `proxy`: remove it if you have none.
4. Open `http://<host>:7979` and create the account straight away: until then, whoever
   gets there first can.

Set `BASE_PATH` to serve the app under a path prefix.

## Update

Create `.env` in the project folder (ignored by Git and Docker, keep it private):

```bash
PORTAINER_TOKEN=...        # Portainer → My account → Access tokens
PORTAINER_STACK_ID=...     # the id= in the address of the stack page
PORTAINER_ENDPOINT_ID=...  # the number after #!/ in that address
# PORTAINER_URL=https://localhost:9443
```

`./scripts/build.sh` builds the image and recreates the stack. A running download is
interrupted.

yt-dlp updates from **System → Status**, without rebuilding.

## Connectors

In **Settings → Connectors**:

- **YouTube**: upload a `cookies.txt` if YouTube asks to confirm you are not a bot. Use a
  secondary account: it can be suspended.
- **Spotify**: connect your own developer app (the page explains how). Spotify requires the
  app owner to have Premium.

## Forgotten password

Delete `settings.json` in the config folder and restart the container. This also resets the
other settings.

## Development

`./scripts/dev.sh` runs the app against `.dev/`; `./scripts/sample-library.sh` fills it
with small generated videos. Tools are expected in `.tools/`.

## Credits

- [yt-dlp](https://github.com/yt-dlp/yt-dlp), [FFmpeg](https://ffmpeg.org) and
  [Deno](https://deno.com): downloading and media processing
- [htmx](https://htmx.org): the interactive parts of the pages
- [MusicBrainz](https://musicbrainz.org) and the
  [Spotify Web API](https://developer.spotify.com/documentation/web-api): music metadata
- [Radarr](https://radarr.video) and [Sonarr](https://sonarr.tv): the interface is modelled on
  theirs; no code or artwork is taken from them

Clipparr is not affiliated with any of these projects or services, or with YouTube.

## Contributing

- Open an issue before starting anything large.
- Read the rules in [SPEC.md](SPEC.md), section 15: they are not to be broken.
- Everything is in English: code, comments, interface and commit messages
  ([Conventional Commits](https://www.conventionalcommits.org)).
- Before sending a change, `gofmt -l cmd internal` must print nothing, and
  `go vet ./...` and `go test ./...` must pass.
- No new dependency without agreeing on it first.

## License

[MIT](LICENSE)
