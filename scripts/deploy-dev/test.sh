#!/bin/sh
# Runs sync_addon_tree between two local folders, with the repo's .gitignore:
# tracked sources arrive, ignored files don't, and ignored files left by an
# older deploy are removed (make test-deploy-dev).
set -eu
here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=sync.sh
. "$here/sync.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
src="$tmp/src" dest="$tmp/dest"

mkdir -p "$src"
cp "$here/../../.gitignore" "$src/.gitignore"
for f in config.yaml backend/main.go webapp/src/data/timezones.ts \
  specs/sync/ConfigSync.tla specs/.tools/states/1/ConfigSync-0.st \
  photoframe.db photoframe.db-wal data/photos/a.jpg bin/photoframe-server \
  webapp/node_modules/x/index.js webapp/dist/index.html .git/HEAD \
  vendor/example/.git/config vendor/example/main.go; do
  mkdir -p "$src/$(dirname "$f")"
  echo "$f" >"$src/$f"
done
# Left on the HA host by a deploy before the filter existed
mkdir -p "$dest/specs/.tools/states/0"
echo stale >"$dest/specs/.tools/states/0/ConfigSync-0.st"
echo stale >"$dest/photoframe.db-shm"

sync_addon_tree "$src" "$dest"

fail=0
for f in config.yaml backend/main.go webapp/src/data/timezones.ts \
  specs/sync/ConfigSync.tla vendor/example/main.go; do
  [ -f "$dest/$f" ] || { echo "FAIL: $f was not synced"; fail=1; }
done
for f in specs/.tools photoframe.db photoframe.db-wal photoframe.db-shm data \
  bin webapp/node_modules webapp/dist .git vendor/example/.git; do
  [ ! -e "$dest/$f" ] || { echo "FAIL: $f should not be on the host"; fail=1; }
done
[ "$fail" = 0 ] && echo "deploy-dev sync: ok"
exit "$fail"
