# Clipparr: specification

A self-hosted web app, in the style of Radarr and Sonarr, that downloads music videos and live concerts from YouTube into an existing library. You either paste a link or run an interactive search inside the app; MusicBrainz and Spotify help to find what to search for.

## 1. How to use this file

1. This is the reference for requirements.
2. Build one milestone at a time (section 11). Before each, propose its plan and wait for approval; after it, show how the acceptance criteria were met.
3. Settle the open decisions in section 13 with the user when the milestone needs them.
4. Everything in the repository is in English: code, comments, UI text, docs and commit messages.
5. If a requirement here turns out to be wrong, say so and update this file in the same change.

## 2. Scope

### Goals

- Paste a YouTube video link, review the details, download it.
- Search YouTube from inside the app and pick a result, as in Radarr's Interactive Search.
- Mark each item as **Music video** or **Concert**, and edit artist and title before downloading.
- Save files in the existing folder structure, with the existing naming.
- Show a queue with live progress, a history, and the library already on disk.
- Warn when a video is probably already in the library.
- Manage the library on request: play, rename, delete.
- Find what to download from public metadata (MusicBrainz) and the user's Spotify account.
- Look and feel like the *arr apps.

### Out of scope

- Monitoring artists or downloading anything without a click
- Torrents, Usenet, Prowlarr
- Downloading from sites other than YouTube (may come later)
- Converting or transcoding files
- Downloading a whole playlist at once
- Multiple users
- Mobile apps

## 3. Environment

| Item | Value |
|---|---|
| Server | Home server, x86_64 |
| OS | Linux, with Docker managed through Portainer |
| Development environment | code-server in a docker-compose stack on the same server (see below). **Docker is not available inside it and must not be required** |
| Reverse proxy | A reverse proxy, on an external Docker network called `proxy` |
| Access | LAN or VPN only. Nothing is exposed to the internet |
| App config on host | `/srv/appdata/clipparr/config` |
| Library on host | `/srv/media/music` |

Other apps that use the library folder: Jellyfin, ErsatzTV, Tunarr, MeTube, Pinchflat. They may scan it at any time.

Compose files are edited in Portainer. The repository only holds `compose.yml.example`.

### Development environment

Checked on 2026-12-26 from inside the code-server container.

| Item | Value |
|---|---|
| OS | Ubuntu 24.04 (glibc), x86_64, 6 cores |
| User | `1000:1000`, no passwordless `sudo`, umask `022` |
| Project path | `/projects/clipparr` (bind mount, survives container recreation) |
| Installed | ffmpeg and ffprobe 6.1, git, Node 24, Python 3.12 |
| Missing | Go, `yt-dlp`, `deno`, Docker CLI and socket |
| Library | Not mounted. Keep it that way |
| Browser access | code-server port proxy, `https://code.example.com/proxy/{port}/` |

- `/config` in this container is **code-server's home**, not the app's. In development always set `CONFIG_DIR`, `VIDEOS_DIR` and `CONCERTS_DIR` to folders under `.dev/` (gitignored).
- Packages installed into the system are lost when the container is recreated. Keep project tools inside the project. A new system package goes into the code-server stack, which the user edits.
- Go, Deno and `yt-dlp` go in `.tools/` (gitignored), as official standalone releases.
- The app is viewed through a path prefix: open `/absproxy/7979/` (the prefix is kept) and set `BASE_PATH` to it. `BASE_PATH` is `/` in production.

## 4. The existing library

```
/srv/media/music
├── albums/                  # managed by Lidarr: never mount it, never touch it
├── concerts/
│   ├── Indigo Harbour Band/
│   │   └── Indigo Harbour Band - Live Riverside 2010.mp4
│   ├── Lenora/
│   │   └── Lenora - LENOLIVE - Arena 2008.mp4
│   └── Linkin Park/
│       ├── Linkin Park - Carson, Honda Civic Tour 2012.mp4
│       ├── Linkin Park - Live at Pinkpop 2007.webm
│       └── Linkin Park - Live In Texas 2003.mp4
└── videos/
    ├── Ember/
    │   └── Ember - Rising Star.mp4
    ├── Lenora/
    │   └── Lenora - Open Sky (1991-2015 Live History).mp4
    └── Linkin Park/
        ├── Linkin Park - Numb.mp4
        ├── Linkin Park - Numb ⧸ Encore.mp4
        ├── Linkin Park - P5hng Me A＊Wy (Live In Texas).mp4
        ├── Linkin Park - Papercut.mkv
        └── Linkin Park - What I've Done.mp4
```

When the project started there were 23 music videos and 10 concerts. Formats are mp4, mkv and webm.

### Naming rule

```
videos/{Artist}/{Artist} ~ {Title}.{ext}
concerts/{Artist}/{Artist} ~ {Event}.{ext}
```

- Split a file name on the **first** `" ~ "` only, or on `" - "` in files named the older way. `Lenora - LENOLIVE - Arena 2008` is artist `Lenora`, title `LENOLIVE - Arena 2008`.
- That is the default; Settings can change the file format, separately for music videos and concerts.
- New files use `~`: Jellyfin reads files that start with the folder name and `-` as versions of one video.
- When reading the library, the folder name is the authority for the artist.
- The existing files use yt-dlp's full-width replacements for forbidden characters. Do the same, so new names match old ones:

| Character | Replacement | Character | Replacement |
|---|---|---|---|
| `/` | `⧸` | `"` | `＂` |
| `\` | `⧹` | `<` | `＜` |
| `*` | `＊` | `>` | `＞` |
| `:` | `：` | `\|` | `｜` |
| `?` | `？` | | |

- Normalize to Unicode NFC, trim, collapse repeated spaces, and strip control characters.
- Reject an artist or title that is empty, or that is only dots.
- Keep each file name under 255 **bytes**, extension included.
- Ignore `.DS_Store` and every other dotfile or dot folder.

### Ownership

- Most existing files are `1000:1000` with mode `644`. Three mkv files are `root:root`.
- The other *arr containers run as `999:1000`, but that user probably **cannot write** into the existing artist folders. Run this app as `1000:1000`.
- Before mounting the real library, check the folder ownership:

```bash
find /srv/media/music/videos /srv/media/music/concerts -type d -exec ls -ldn {} +
```

- Create files as `664` and folders as `775` (umask `002`), unless Settings sets other permissions.

## 5. Stack

| Part | Choice | Reason |
|---|---|---|
| Language | Go, latest stable (1.25 or later) | One static binary, very few dependencies |
| Server | Standard library: `net/http`, `html/template`, `log/slog` | No framework |
| UI | Server-rendered HTML, htmx and its SSE extension | No frontend build; htmx files are committed in the repository |
| Script and style | Small hand-written JavaScript and CSS, no UI kit | Dialogs, drawer and menus |
| Storage | JSON files in `CONFIG_DIR` | One user, little data, no database |
| Live updates | Server-Sent Events | Updates only flow from server to browser |
| Text | `golang.org/x/text` | Unicode NFC and accent-insensitive comparison |
| Tests and lint | `go test`, `go vet`, `gofmt` | Included with Go |
| Download engine | `yt-dlp`, `ffmpeg` and Deno as child processes | |

Keep dependencies few. Ask before adding one that is not listed here.

### yt-dlp needs a JavaScript runtime

Current yt-dlp solves YouTube's challenges with an external JavaScript runtime. Use **Deno**, which yt-dlp enables by default, both in development and in the image.

Use the official standalone Linux `yt-dlp` binary, which bundles the solver scripts. It needs a glibc image, so use Debian slim and not Alpine.

Reference: https://github.com/yt-dlp/yt-dlp/wiki/EJS

### Repository layout

```
clipparr/
├── SPEC.md                   # requirements
├── README.md
├── LICENSE
├── Dockerfile
├── compose.yml.example
├── scripts/                  # development, sample library, build and redeploy
├── .env                      # gitignored: Portainer access for scripts/build.sh
├── .dev/                     # gitignored: dev config, sample library
├── .tools/                   # gitignored: Go, Deno, yt-dlp
├── go.mod
├── cmd/clipparr/             # entry point and routes
└── internal/                 # one folder per feature: types, handlers, templates
    ├── add/                  # URL parsing, search, video details, title parsing
    ├── auth/                 # account, sessions, login
    ├── connectors/           # YouTube cookies, Spotify
    ├── discover/             # MusicBrainz
    ├── download/             # queue, history, yt-dlp process, import step
    ├── library/              # scanner, naming, duplicates, play, rename, delete
    ├── playlists/            # Spotify playlists and search
    ├── settings/             # settings.json and its pages
    ├── system/               # health, status, logs, yt-dlp update
    └── web/                  # layout, static files, things two or more features use
```

## 6. Core flows

### 6.1 Paste a link

1. The user pastes a link in the top search box or on the Add New page.
2. The server extracts the video ID and rebuilds a canonical `https://www.youtube.com/watch?v={id}` URL. It never passes the pasted string to yt-dlp.
3. The server fetches the details and suggests type, artist and title.
4. The **Add dialog** opens with editable fields, the exact target path, and any duplicate warning.
5. **Download** adds the item to the queue. The dialog stays open and confirms; the sidebar badge follows the queue.

Accept `youtube.com/watch`, `youtu.be`, `/shorts/`, `/live/`, `/embed/`, `music.youtube.com` and `m.youtube.com`. If a link holds both a video and a playlist, use only the video. Reject a playlist-only link with a clear message.

### 6.2 Interactive search

1. The user types a query, for example `linkin park numb`, and picks **Music video** or **Concert**.
2. Results show as cards (thumbnail with duration, title, channel, views, add button), in a list or a three-column grid; phones only have the list.
3. Results already in the library or in the queue carry a badge.
4. Clicking a result opens the same Add dialog as above.

Flat search results do **not** include the available resolutions. Load them when the Add dialog opens, not for every row.

Sorting suggestions, all visible to the user and never hiding a row:

- Music video: prefer official channels, channels that match the artist, and titles with "official video". Lower the rank of lyric videos, covers, reactions and karaoke.
- Concert: prefer long videos (over 20 minutes) and titles with "full concert", "live at" or "full show".

The artist and title in the dialog always come from the chosen video, never from the words searched for. The artist field says whether the library has that name, has nothing like it, or has a similar one, which a click writes in.

### 6.3 Download and import

```
queued → downloading → processing → importing → completed
              ↘            ↘            ↘
                          failed / cancelled
```

1. Check free space on the work disk and on the destination disk (the minimum is a setting; the check can be turned off).
2. Download into `{CONFIG_DIR}/work/{jobId}/`. **Never** download inside the library.
3. Validate the result with `ffprobe`: at least one video stream, one audio stream, and a duration close to the expected one.
4. Move it to the destination folder under a temporary name with a non-video extension: `.{jobId}.partial`. When the work folder is on another disk or mount, copy it and remove the original.
5. Give it the final name without ever replacing an existing file (for example `link()` and then `unlink()`, which fails if the target exists).
6. Record it, delete the work folder. Permissions and file date follow Settings. Jellyfin picks new files up by itself.

Steps 4 and 5 exist because Jellyfin, ErsatzTV and Tunarr may scan at any moment and must never see a half-written video.

If the target exists, the import fails with a clear message and the user can change the title. **A download never overwrites or deletes a library file.**

On startup, move jobs that were left in an active state back to `queued`, and remove stale `.partial` files that belong to known job IDs.

## 7. yt-dlp integration

Always start it with `spawn` and an argument array, never through a shell. Put `--` before the URL. Always pass `--ignore-config`.

Search:

```
yt-dlp --ignore-config --flat-playlist -J -- "ytsearch25:{query}"
```

Details:

```
yt-dlp --ignore-config --no-playlist -J -- {canonicalUrl}
```

Download:

```
yt-dlp --ignore-config --no-playlist --newline --progress --no-mtime
  --progress-template "download:PROGRESS %(progress)j"
  -S "res:1080,vcodec:h264,acodec:aac"
  --merge-output-format mp4
  -o "{CONFIG_DIR}/work/{jobId}/video.%(ext)s"
  [--cookies {CONFIG_DIR}/cookies.txt]
  -- {canonicalUrl}
```

Checked with yt-dlp 2026.12.12 against a local test file: `--progress-template` with `%(progress)j` prints one JSON object per line, with `status`, `downloaded_bytes`, `total_bytes`, `speed` and `eta`. Nothing here has been tested against YouTube itself.

Notes:

- Video and audio usually download as two streams, so progress reaches 100% twice. Show one combined value or name the current step.
- `total_bytes` can be missing. Fall back to `total_bytes_estimate`, then to an indeterminate bar.
- `-S` sets a preference, not a hard limit. If a hard limit is wanted, use `-f` with `height<=`.
- Cancelling must stop the whole process group, ffmpeg included.
- Add timeouts: 60 s for search and details, and a stall timeout for downloads (no output for 5 minutes).
- Run one download at a time by default. Cache search results for 10 minutes.

### Quality profiles

| Profile | Sort | Use |
|---|---|---|
| **Compatible 1080p** (default) | `res:1080,vcodec:h264,acodec:aac` | Direct play on the TV apps and the projector |
| **Compatible 720p** | `res:720,vcodec:h264,acodec:aac` | Saves disk space |
| **Best up to 1440p** | `res:1440` | Higher quality; may be VP9 or AV1 and need transcoding |

The Add dialog lists the resolutions the video really has, 4K included, each once, in the most compatible codec (H.264, else AV1, else VP9) and with the estimated size. The default profile, set in Settings, only decides which one is preselected. The three profiles are the fallback when yt-dlp reports no formats, and are not editable.

### Keeping yt-dlp current

YouTube changes often, and an old yt-dlp simply stops working. Copy the bundled binary to `{CONFIG_DIR}/bin/yt-dlp` on first start, or when the bundled one is newer than the copy, run that copy, and offer an **Update yt-dlp** button on the System page that runs `yt-dlp -U`. Show the current version there. If the copy fails to start, fall back to the bundled one.

### Errors to recognize

Map these to a short explanation and a suggested action: bot check ("Sign in to confirm you're not a bot"), age restriction, private or removed video, region block, members-only, live stream still running, network failure, disk full. Keep the raw yt-dlp output available in the job details.

### Cookies

Optional `{CONFIG_DIR}/cookies.txt`, uploaded in Settings → Connectors and passed with `--cookies` only if the file exists. Only YouTube and Google cookies are kept. The page warns that using cookies can put the Google account at risk, so a secondary account is safer. Never log or return the file's content.

## 8. Title parsing

This lives in `internal/add` as a pure function, with table-driven tests. It only makes **suggestions**; the user always has the last word.

Order of preference:

1. yt-dlp's `artist` and `track` fields, when both exist
2. The video title, split on `-`, `–`, `—` or `|`
3. The channel name (without `VEVO` or ` - Topic`) as artist, and the whole title as title

Then remove noise in brackets or at the end: Official Video, Official Music Video, Official HD Video, Lyric Video, Visualizer, HD, 4K, Remastered and similar. **Keep** meaningful text such as `(Live In Texas)`, `(Acoustic)`, `feat. ...`, or a year in a concert title.

If the artist matches an existing folder when ignoring case and accents, reuse that folder's exact spelling.

Suggest **Concert** when the video is longer than 20 minutes, otherwise **Music video**.

Minimum test cases:

| Input title | Channel | Artist | Title |
|---|---|---|---|
| `Numb (Official Music Video) [4K UPGRADE] – Linkin Park` | Linkin Park | Linkin Park | Numb |
| `Linkin Park - Numb / Encore` | any | Linkin Park | Numb / Encore |
| `Lenora - Paper Boats (Official Video)` | Lenora | Lenora | Paper Boats |
| `Papercut (Official HD Music Video) - Linkin Park` | Linkin Park | Linkin Park | Papercut |
| `Sharp Edges (One More Light Live) - Linkin Park` | Linkin Park | Linkin Park | Sharp Edges (One More Light Live) |

The reversed `Title - Artist` order is common. Use the channel name and the known artist folders to detect it.

### Duplicate detection

- **Certain:** the same YouTube ID is in the history as completed and its file still exists.
- **Likely:** same artist, and the same title after removing case, accents, punctuation and noise words. Files that existed before this app have no YouTube ID, so this is the only check for them.

`Numb` and `Numb / Encore` must not match each other. A likely duplicate shows a warning, never a block.

## 9. Data and routes

### Data

| Where | Content |
|---|---|
| `{CONFIG_DIR}/jobs.json` | Queue and history: id, YouTube ID, kind (`video` or `concert`), artist, title, profile, status, step, error code and detail, target path, source title, channel, duration, thumbnail URL, upload date, timestamps |
| `{CONFIG_DIR}/settings.json` | Media management, default profile, user name, password hash, session key (mode `600`) |
| `{CONFIG_DIR}/cookies.txt` | YouTube cookies, if connected |
| `{CONFIG_DIR}/spotify.json` | Spotify client ID and refresh token (mode `600`) |
| `{CONFIG_DIR}/bin`, `work`, `cache` | The yt-dlp copy in use, downloads in progress, extracted poster frames |
| Memory | Library items: kind, artist, title, path, size, modification time, duration, resolution, codecs |

- Write a file under a temporary name, then rename it over the old one. One owner per file.
- If a file cannot be read, report it and never overwrite it.
- The disk is the source of truth for the library: scan at startup and on request. If a root folder is missing or suddenly empty, report it and keep the previous list.

### Routes

The server returns HTML pages and fragments, not a JSON API. One page per entry in section 10, plus the actions those pages need.

- `GET /events`: Server-Sent Events for job and library changes
- `GET /health`: container health check, no login needed
- All routes live under `BASE_PATH`

### Errors

Every failure says what was attempted, what failed, with which value, and what to do. Keep the underlying cause. Never log secrets.

### Login

As in Radarr and Sonarr:

- On first start the app asks for a user name and password before anything else.
- **Authentication required** in Settings: **Enabled** (default) or **Disabled for local addresses**. Local means loopback, private IPv4 ranges, link-local and IPv6 unique local; Tailscale's `100.64.0.0/10` is not local. Behind the reverse proxy, when the direct peer is local, use the last `X-Forwarded-For` address.
- Login page with **Remember me** and a logout entry. User name and password are changed in Settings.
- Signed, HTTP-only session cookie. Passwords are hashed with PBKDF2 (`crypto/pbkdf2`). Limit login attempts: five in five minutes for each address.

### Security

- Validate every input on the server.
- Build paths on the server only. After resolving them, check that they are still inside the right root folder, symlinks included.
- Reject cross-origin requests that change something (`http.CrossOriginProtection`), so another website cannot trigger downloads from the browser.
- Load YouTube thumbnails through a server proxy that only allows YouTube's image hosts, or directly from the browser. Do not fetch arbitrary URLs.

## 10. User interface

Layout and style must be identical to Radarr and Sonarr, with our own accent colour. Write all markup, CSS and icons from scratch: Radarr, Sonarr and Lidarr are GPL-3.0, so do not copy their code, logos or artwork.

### Layout

- **Sidebar, 210 px:** logo; Library (Music Videos, Concerts); Add New (Search, Discover, Playlists, Spotify); Activity (Queue, History); Settings (Media Management, Profiles, Connectors, General); System (Status, Logs). The Activity entry shows a count badge.
- **Top bar, 60 px:** one search box that accepts a link or a query.
- **Page toolbar:** icon buttons with small labels, as in Radarr.
- **Dropdowns:** selects and suggestion fields are drawn by the app, in Radarr's style, and work with the keyboard.
- **Dialogs:** the page behind does not scroll, and the close button is not preselected.

### Pages

- **Library:** poster grid grouped by artist, with a table view as an option. Filter by name, sort by name, date or size. A folder without videos stays listed.
- **Artist page:** the files with resolution, codec, size and duration. Each one can be played, inspected in a media info dialog and deleted. The page can delete the artist folder with everything inside, and links to Discover for that artist. Deletions are permanent unless a recycling bin is set.
- **Play:** the video plays in a dialog, as it is on disk. Nothing is converted: what the browser cannot decode does not play.
- **Rename:** the toolbar can rename files to the current file format. A preview lists old and new names by artist, with the files named after each video (`.nfo`, images, subtitles), and only the ticked ones are renamed. Nothing is overwritten and artist folders keep their names.
- **Edit:** a video's artist and title can be changed, and an artist can be renamed or merged into another, one kind at a time. The new paths are shown before saving, the files named after a video follow it, and nothing is overwritten.
- **Add New → Search:** the link box and the interactive search of section 6.
- **Add New → Discover:** search an artist on MusicBrainz and list their music videos (recordings marked as video) and concerts (official live releases on a video format; digital releases cannot be told from audio and are left out). Entries already in the library are marked, and each opens the YouTube search with artist and title as search words. Results come 100 at a time, with "Load more" for the next ones, and the page shows the progress of the requests. A third tab, Songs, lists the artist's tracks from the connected Spotify account (50 results at a time, reissue suffixes dropped), each searched as a music video. One request a second to MusicBrainz, retried when the service is busy, cached in memory for an hour; nothing personal is sent.
- **Add New → Playlists:** with a Spotify account connected, lists the user's own and collaborative playlists and their songs, marking those in the library; each opens the YouTube search. Only names are read.
- **Add New → Spotify:** free search of the Spotify catalogue with the connected account: matching artists and songs, or all the songs of a chosen artist, each searched on YouTube as a music video. 30 results at a time.
- **Queue:** progress, speed, time left, cancel, retry.
- **History:** result, date, target path, and the full error when a job failed.
- **Settings**, laid out as in Radarr: Media Management (naming, with separate file formats for music videos and concerts, empty folders, free space, file analysis, rescan, file date, recycling bin, permissions, root folders), Profiles (default quality), Connectors, General (login).
- **Connectors:** YouTube, with a cookies file; Spotify, with the user's own developer app (PKCE), with the steps to create it on the page. The user pastes back the loopback address Spotify sends the browser to.
- **System:** Status (versions, disk space, folder permissions, yt-dlp update) and Logs (recent lines).

Library images: use `poster.jpg` or `folder.jpg` in the artist folder if present, otherwise a frame extracted with ffmpeg and cached in `{CONFIG_DIR}/cache`, with a placeholder until it exists. Do not write images into the library.

### Theme

```css
:root {
  --bg: #202020;
  --bg-elevated: #2a2a2a;
  --bg-raised: #333333;
  --border: #404040;
  --text: #e1e2e3;
  --text-muted: #a3a6aa;
  --accent: #d9a29a;
  --accent-fill: #9a5b5c;
  --ok: #46c37b;
  --warning: #ffa500;
  --danger: #f4747c;
  --info: #5fa8f5;
}
```

Font: `Roboto, "Open Sans", "Segoe UI", system-ui, sans-serif`, 14 px. Corners 4 px. No gradients or glow.

Everything must work with the keyboard, keep readable contrast, and fit a phone screen: the sidebar becomes a drawer and tables become lists.

## 11. Milestones

M0 to M5 are done, and so are Discover, Play, rename and the Spotify pages added after them. They are kept as the record of what each had to show.

Login ships before the first deploy: it is part of M4.

### M0: Skeleton

`git init` with `.gitignore`, Go module, tools in `.tools/`, health check, and an empty app shell with the theme.

**Done when:** the server starts in the code-server container, the shell loads through the port proxy (checked by the user), and `go vet`, `go test` and `go build` pass.

### M1: Library

Naming, scanner, poster images, Library pages, and a script that creates a sample library with small generated videos named as in section 4.

**Done when:** the sample library appears with correct artists and titles, tests pass, and a scan never writes to the library folders.

### M2: Link to file

Title parsing, resolve a link, Add dialog, queue, download, import, live progress, history, cancel, retry, restart recovery.

**Done when:** every parsing test passes; a pasted link ends as a correctly named file; an existing target is never overwritten; cancelling leaves no files behind; restarting the server during a download recovers the job.

### M3: Interactive search

Search, results table, ranking, badges for items already present.

**Done when:** a search can be turned into a queued download in two clicks when the suggestions are right.

### M4: Deploy

Login, Dockerfile, compose example, health check, first real run on the homelab.

**Done when:** one music video and one concert have been downloaded from YouTube on the homelab into trial folders, and they play in Jellyfin.

### M5: Integration and polish

Settings, System page, yt-dlp update, phone layout, clear error messages.

**Done when:** yt-dlp can be updated from the UI.

### M6: Later, only if asked

Playlist links with a selection list, NFO files, artist artwork, following a channel, subtitles, other download sources, conversion of the library to HEVC (it would need a change to rule 1).

## 12. Testing

- Unit tests must not need the network or a real yt-dlp. Use a **fake yt-dlp script** that replays recorded JSON, prints progress lines, and can simulate slow, failing and stuck downloads. Choose the binary with `YTDLP_PATH`.
- Record a few real search and details responses once, in the development container, and commit them as fixtures without cookies or personal data.
- Cover at least: naming with every forbidden character, names over 255 bytes, path traversal attempts, a target that already exists, full disk, cancelled jobs, server restart, a missing root folder.
- Keep real YouTube checks behind a `live` build tag (`go test -tags live`).

## 13. Open decisions

| # | Question | Default |
|---|---|---|
| D1 | Should the container go behind Gluetun or directly online? | Directly online. YouTube often blocks VPN addresses. The app works the same either way, so only the compose file changes |
| D2 | Final name and port | Decided: `clipparr`, port `7979` |
| D3 | Login | Decided: required, as in section 9 |
| D6 | Radarr's "disabled for local addresses" option? | Decided: yes, off by default |
| D4 | How is the app deployed? | Decided: `docker build` on the host, then a Portainer stack. No custom deploy tool for now |
| D5 | Should NFO files be written? | No. The current library has none |

## 14. Deploy

The development container cannot run Docker, so the user builds the image on the host and deploys the stack with Portainer. The sources are already on the server: the host folder mounted as `/projects` (look up its path in the code-server stack).

```bash
docker build -t clipparr:latest <host-projects-folder>/clipparr
```

`scripts/build.sh` does the build and recreates the stack through Portainer's API. The image is never pushed to a registry.

The binary is built in a `golang` image and runs on `debian:bookworm-slim` with ffmpeg, yt-dlp and Deno, versions and checksums pinned. `.dockerignore` excludes `.dev`, `.tools` and `.env*`.

The stack is described in `compose.yml.example`, for the default choice in D1. For the first run, mount trial folders instead of the real library.

Create the folders **before** starting the stack. Otherwise Docker creates them as `root` and the app cannot write to them:

```bash
sudo mkdir -p /srv/appdata/clipparr/config /srv/media/music-trial/{videos,concerts}
sudo chown -R 1000:1000 /srv/appdata/clipparr /srv/media/music-trial
```

If the container goes behind Gluetun instead: use `network_mode: service:gluetun`, remove `networks` and `ports` from this service, and publish `7979:7979` on the `gluetun` service.

At startup the app must check that `/config` and both library folders exist and are writable. If not, it should still start and show the exact path, the user it runs as, and the command to fix it.

Turn off proxy buffering for `/events` (send `X-Accel-Buffering: no`), or live progress will not reach the browser through the reverse proxy.

## 15. Rules that must not be broken

1. Never overwrite or move an existing library file. Rename one only when the user asks for it, after showing the old and new names. Delete one, or an artist folder, only when the user asks for it and confirms; with a recycling bin set, it is moved there.
2. Never write a partial file with a video extension inside the library.
3. Never mount or touch `albums/`.
4. Never pass user input through a shell.
5. Never require Docker for development.
6. Never start a download the user did not ask for.
7. The app is for personal use with content the user is allowed to download. Do not add features that bypass DRM or paid access.
