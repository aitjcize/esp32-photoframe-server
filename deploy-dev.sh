#!/bin/bash
# deploy-dev.sh - Deploy the dev add-on to Home Assistant for testing.
#
# Builds the add-on image LOCALLY (native arm64 on Apple Silicon = fast) and
# loads it straight into the HA host's Docker, instead of compiling on the
# (slow) Raspberry Pi. First-time installs and changes to config.yaml still
# build once on-device.
#
# Requirements on the HA host:
#   - HAOS host debug SSH enabled on port 22222 (your key in the boot CONFIG
#     partition's authorized_keys). This reaches the real Docker daemon
#     directly, bypassing the SSH add-on's Protection-mode wrapper.
#   - The SSH add-on (port 22) for rsync to /addons and `ha` CLI commands.
#
# Usage: ./deploy-dev.sh [homeassistant-host]   (default: root@homeassistant.local)
set -euo pipefail

HA_HOST="${1:-root@homeassistant.local}"
ADDON_NAME="esp32-photoframe-server-dev"
ADDON_SLUG="local_${ADDON_NAME}"
IMAGE="local/aarch64-addon-${ADDON_NAME}:dev"
ADDON_PORT="9608"
BUILD_FROM="ghcr.io/home-assistant/aarch64-base:3.21"
LOCAL_DIR="$(cd "$(dirname "$0")" && pwd)"
REMOTE_DIR="/addons/${ADDON_NAME}"
# shellcheck source=scripts/deploy-dev/sync.sh
. "${LOCAL_DIR}/scripts/deploy-dev/sync.sh"
# shellcheck source=scripts/deploy-dev/config.sh
. "${LOCAL_DIR}/scripts/deploy-dev/config.sh"
on_host() { ssh "${HA_HOST}" "$1"; }
CONFIG="${REMOTE_DIR}/config.yaml"
APPLIED_CONFIG="/addons/.${ADDON_NAME}.applied" # beside the folder, which is mirrored

# HAOS host debug SSH (port 22222): direct access to the real Docker daemon.
HOST_SSH_PORT="${HOST_SSH_PORT:-22222}"
HOST_DOCKER_SSH=(ssh -p "${HOST_SSH_PORT}" -o StrictHostKeyChecking=accept-new "${HA_HOST}")

# A server that can't draw starts like any other. Nothing else here would tell.
echo "=== Checking that pages can be drawn ==="
(cd "${LOCAL_DIR}/backend" && go test -count=1 ./internal/widget ./internal/handler \
  -run '^(TestPaintLaysOutThePage|TestDashboard|TestPageOfHTML|TestLayoutPreview)$')

echo "=== Syncing add-on config to ${HA_HOST}:${REMOTE_DIR} ==="
ssh "${HA_HOST}" "mkdir -p ${REMOTE_DIR}"
sync_addon_tree "${LOCAL_DIR}" "${HA_HOST}:${REMOTE_DIR}"

# Dev-ify config.yaml (slug/name/version/port) and write a dev build.yaml.
ssh "${HA_HOST}" "cd ${REMOTE_DIR} && \
  sed -i 's/^image:.*$/# image removed for local build/' config.yaml && \
  sed -i 's/^slug:.*/slug: \"${ADDON_NAME}\"/' config.yaml && \
  sed -i 's/^name:.*/name: \"ESP32 PhotoFrame Server (Dev)\"/' config.yaml && \
  sed -i 's/^version:.*/version: \"dev\"/' config.yaml && \
  sed -i 's/panel_title:.*/panel_title: PhotoFrame Dev/' config.yaml && \
  sed -i 's#9607/tcp: 9607#9607/tcp: ${ADDON_PORT}#' config.yaml && \
  sed -i 's/^  ADDON_PORT: .*/  ADDON_PORT: \"${ADDON_PORT}\"/' config.yaml"
ssh "${HA_HOST}" "cat > ${REMOTE_DIR}/build.yaml" <<EOF
build_from:
  aarch64: ${BUILD_FROM}
  amd64: ghcr.io/home-assistant/amd64-base:3.21
args:
  ADDON_PORT: "${ADDON_PORT}"
EOF
# Have the supervisor read the synced config.yaml, which a rebuild takes from
# its store. `ha apps reload` doesn't do that. A brand-new local add-on may
# still not show up until the supervisor restarts.
in_store() { ssh "${HA_HOST}" "ha apps info ${ADDON_SLUG}" >/dev/null 2>&1; }

echo "=== Reloading add-on store ==="
ssh "${HA_HOST}" "ha store reload" >/dev/null
if ! in_store; then
  echo "=== New local add-on: restarting supervisor so it detects ${ADDON_SLUG} ==="
  ssh "${HA_HOST}" "ha supervisor restart" >/dev/null 2>&1 || true
  for attempt in $(seq 1 30); do
    in_store && break
    sleep 4
  done
fi
if ! in_store; then
  echo "ERROR: ${ADDON_SLUG} never appeared in the add-on store." >&2
  echo "Check that files landed under the supervisor's local add-ons dir and that" >&2
  echo "${REMOTE_DIR}/config.yaml is valid after dev-ification:" >&2
  echo "  ssh ${HA_HOST} 'ls -la ${REMOTE_DIR} && ha supervisor restart'" >&2
  exit 1
fi

# First-time install: the supervisor must build once on-device (no image yet).
# The add-on is now in the store (poll above), so distinguish "installed" from
# "store-only" by state: a not-yet-installed add-on reports `state: unknown`.
if ssh "${HA_HOST}" "ha apps info ${ADDON_SLUG}" 2>/dev/null | grep -qE '^state: *unknown'; then
  echo "=== First-time install (one slow on-device build) ==="
  ssh "${HA_HOST}" "ha apps install ${ADDON_SLUG}"
  remember_config on_host "${CONFIG}" "${APPLIED_CONFIG}"
  ssh "${HA_HOST}" "ha apps start ${ADDON_SLUG}" || true
  echo "=== Installed. Subsequent runs use the fast local-build path. ==="
  exit 0
fi

# A restart keeps the permissions (such as host_dbus) and ports the add-on was
# installed with: only a rebuild, which is slow on-device, reads them again.
if ! config_applied on_host "${CONFIG}" "${APPLIED_CONFIG}"; then
  echo "=== config.yaml changed: rebuilding on-device (slow, keeps the data) ==="
  ssh "${HA_HOST}" "ha apps rebuild ${ADDON_SLUG}"
  remember_config on_host "${CONFIG}" "${APPLIED_CONFIG}"
  # A rebuild leaves a stopped add-on stopped
  ssh "${HA_HOST}" "ha apps start ${ADDON_SLUG}" || true
  echo "=== Rebuilt. Subsequent runs use the fast local-build path. ==="
  exit 0
fi

# Preflight: host Docker reachable via the HAOS debug SSH (port 22222).
if ! "${HOST_DOCKER_SSH[@]}" "docker version" >/dev/null 2>&1; then
  echo "ERROR: cannot reach Docker on ${HA_HOST}:${HOST_SSH_PORT}." >&2
  echo "Enable HAOS debug SSH on port ${HOST_SSH_PORT} and authorize your key" >&2
  echo "(authorized_keys on the boot CONFIG partition)." >&2
  exit 1
fi

echo "=== Building ${IMAGE} (linux/arm64) on $(uname -m) ==="
# Resolve the converter's current npm release so the install layer's cache
# busts exactly when a new version ships (see Dockerfile). A failed lookup
# aborts the deploy: falling back to a stable string like "latest" would let
# Docker reuse the cached layer and silently ship an old converter.
if ! command -v npm >/dev/null 2>&1; then
  echo "ERROR: npm is required on this machine to resolve the current" >&2
  echo "@aitjcize/epaper-image-convert release (install Node.js/npm)" >&2
  exit 1
fi
CONVERTER_VERSION="$(npm view @aitjcize/epaper-image-convert version)"
if [ -z "${CONVERTER_VERSION}" ]; then
  echo "ERROR: could not resolve @aitjcize/epaper-image-convert version from npm" >&2
  exit 1
fi
echo "=== Using epaper-image-convert ${CONVERTER_VERSION} ==="

docker buildx build "${LOCAL_DIR}" \
  --tag "${IMAGE}" \
  --file "${LOCAL_DIR}/Dockerfile" \
  --platform linux/arm64 \
  --build-arg BUILD_VERSION=dev \
  --build-arg CONVERTER_VERSION="${CONVERTER_VERSION}" \
  --build-arg BUILD_ARCH=aarch64 \
  --build-arg ADDON_PORT="${ADDON_PORT}" \
  --build-arg BUILD_FROM="${BUILD_FROM}" \
  --label io.hass.version=dev \
  --label io.hass.arch=aarch64 \
  --label io.hass.type=app \
  --label io.hass.name="ESP32 PhotoFrame Server (Dev)" \
  --label io.hass.description="Image server for ESP32 PhotoFrame" \
  --label io.hass.url="https://github.com/aitjcize/esp32-photoframe-server" \
  --load

echo "=== Transferring image to ${HA_HOST}:${HOST_SSH_PORT} (docker save | gzip | docker load) ==="
docker save "${IMAGE}" | gzip | "${HOST_DOCKER_SSH[@]}" "docker load"

echo "=== Restarting add-on ${ADDON_SLUG} (no rebuild) ==="
ssh "${HA_HOST}" "ha apps restart ${ADDON_SLUG}" \
  || ssh "${HA_HOST}" "ha apps start ${ADDON_SLUG}"

echo "=== Done. Add-on status: ==="
ssh "${HA_HOST}" "ha apps info ${ADDON_SLUG} | grep -E '^(state|version):'" || true
echo "Logs: ssh ${HA_HOST} 'ha apps logs ${ADDON_SLUG}'"
