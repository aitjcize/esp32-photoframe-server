#!/bin/sh
# Fills a demo and checks it, without Docker. Needs Go, Node and
# epaper-image-convert on PATH, and gets the frames and photos the Dockerfile
# names from GitHub.
set -eu
cd "$(dirname "$0")"
work="$(mktemp -d)"
pid=
trap '[ -z "$pid" ] || { kill "$pid"; wait "$pid"; } 2>/dev/null || true; rm -rf "$work"' EXIT

checkout() { # REPO ARG
  commit="$(sed -n "s/^ARG $2=//p" Dockerfile)"
  git init -q "$work/$1"
  git -C "$work/$1" fetch -q --depth 1 --filter=blob:none "https://github.com/aitjcize/$1.git" "$commit"
  git -C "$work/$1" checkout -q FETCH_HEAD
}
checkout esp32-photoframe FIRMWARE
checkout esp32-photoframe-app APP

(cd ../backend && CGO_ENABLED=1 go build -o "$work/server" .)
export DEMO_FIRMWARE_DIR="$work/esp32-photoframe" DEMO_SERVER="$work/server"
export DEMO_PHOTOS_DIR="$work/esp32-photoframe-app/scripts/screenshots/photos"
export DATA_DIR="$work/data" DB_PATH="$work/data/photoframe.db" STATIC_DIR="$work"
export PORT="${PORT:-9730}" DEMO_PASSWORD=check
url="http://127.0.0.1:$PORT"
export DEMO_URL="$url/" # with a slash, as people paste it
demo="$PWD"
cd ../backend # where the migrations are
node "$demo/start.mjs" --prepare >"$work/log" 2>&1 || { cat "$work/log"; exit 1; }
node "$demo/start.mjs" >"$work/log" 2>&1 &
pid=$!
for _ in $(seq 50); do
  # Up, and the frames connected to it
  grep -q "The frames are connected" "$work/log" && break
  sleep 0.2
done
node "$demo/check.mjs" "$url" || { cat "$work/log"; exit 1; }
