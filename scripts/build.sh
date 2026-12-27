#!/usr/bin/env bash
# Builds the image on the deploy host, then recreates the Portainer stack so it uses it.
# Settings come from .env in the project folder; see README.
set -euo pipefail
cd "$(dirname "$0")/.."

[ -f .env ] && . ./.env
: "${PORTAINER_TOKEN:?set it in .env: Portainer → My account → Access tokens}"
: "${PORTAINER_STACK_ID:?set it in .env: the id= in the address of the stack page}"
: "${PORTAINER_ENDPOINT_ID:?set it in .env: the number after #!/ in the address of the stack page}"
PORTAINER_URL="${PORTAINER_URL:-https://localhost:9443}"

# The token goes through stdin, so that it does not show in the process list.
# -k accepts Portainer's self-signed certificate.
portainer() {
  printf 'header = "X-API-Key: %s"\n' "$PORTAINER_TOKEN" |
    curl --config - -ksS --fail-with-body -o /dev/null -X POST \
      "$PORTAINER_URL/api/stacks/$PORTAINER_STACK_ID/$1?endpointId=$PORTAINER_ENDPOINT_ID"
}

sudo DOCKER_CONFIG=/tmp/docker-config docker build -t clipparr:latest .

# A restart would keep the old container: stopping removes it, starting creates it anew.
portainer stop || echo "The stack did not stop; trying to start it anyway." >&2
if ! portainer start; then
  echo "The image is built, but the stack did not start. Check the values in .env and the stack in Portainer." >&2
  exit 1
fi
echo "Clipparr is running the new image."
