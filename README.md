# Clipparr

A self-hosted, Radarr-style web app that downloads music videos and concerts from
YouTube into an existing library. For personal use with content you are allowed to
download.

Requirements are in [SPEC.md](SPEC.md).

## Deploy with Portainer

The image is built on the host (x86-64) and is not in any registry.

1. Create the folders **before** starting the stack, or Docker creates them as `root`:

   ```bash
   sudo mkdir -p /srv/appdata/clipparr/config /srv/media/music-trial/{videos,concerts}
   sudo chown -R 1000:1000 /srv/appdata/clipparr /srv/media/music-trial
   ```

2. Build the image, from the folder that holds these sources:

   ```bash
   sudo DOCKER_CONFIG=/tmp/docker-config docker build -t clipparr:latest .
   ```

   `DOCKER_CONFIG` is needed on hosts where `/root` is read-only.

3. In Portainer: **Stacks → Add stack → Web editor**, paste `compose.yml.example`, deploy.
4. Open `http://<host>:7979` and create the account straight away: until then, whoever
   gets there first can.

### Updating

Create `.env` in the project folder (ignored by Git and Docker, keep it private):

```bash
PORTAINER_TOKEN=...        # Portainer → My account → Access tokens
PORTAINER_STACK_ID=...     # the id= in the address of the stack page
PORTAINER_ENDPOINT_ID=...  # the number after #!/ in that address
# PORTAINER_URL=https://localhost:9443
```

Then `./scripts/build.sh` builds the image and recreates the stack. A running download is
interrupted.

## Updating yt-dlp

**System → Status → Update yt-dlp**. The app runs its own copy in the config folder, so the
update survives a rebuild; a newer yt-dlp in a rebuilt image replaces it.

## Cookies

If YouTube asks to confirm you are not a bot, save a `cookies.txt` (Netscape format)
in the config folder. It holds your session: `chmod 600` it.

## Forgotten password

Delete `settings.json` in the config folder and restart the container.

## Development

`./scripts/dev.sh` runs the app against `.dev/`; `./scripts/sample-library.sh` fills it
with small generated videos. Tools are expected in `.tools/`.
