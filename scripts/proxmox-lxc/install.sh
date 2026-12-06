#!/bin/sh
# Installs ESP32 PhotoFrame Server natively on Alpine Linux (e.g. a Proxmox
# LXC), from the files in the published Docker image. No Docker needed.
# Contributed by @aashishvanand (#62).
#
#   sh install.sh            install, or reinstall over an existing install
#   sh install.sh --update   reinstall only if the image has changed
#
# IMAGE, INSTALL_DIR and PORT override the defaults. Data is kept on reinstall.
#
# Alpine only: the image is Alpine-based, and the converter's native canvas
# addon links against Alpine's (musl) libraries.
set -eu

IMAGE="${IMAGE:-aitjcize/esp32-photoframe-server:latest}"
INSTALL_DIR="${INSTALL_DIR:-/opt/photoframe-server}"
PORT="${PORT:-9607}"
CONVERTER=/usr/local/lib/node_modules/@aitjcize/epaper-image-convert

if [ "$(id -u)" != 0 ]; then
	echo "Run as root." >&2
	exit 1
fi
if [ ! -f /etc/alpine-release ]; then
	echo "This script needs Alpine Linux." >&2
	exit 1
fi

if [ "${1:-}" = "--update" ]; then
	# The installed image, so an IMAGE override sticks across updates
	IMAGE="$(cat "$INSTALL_DIR/.installed_image")"
	latest="$(crane digest "$IMAGE")"
	if [ "$latest" = "$(cat "$INSTALL_DIR/.installed_digest" 2>/dev/null)" ]; then
		echo "Up to date ($latest)."
		exit 0
	fi
	echo "==> Updating to $latest"
elif [ -n "${1:-}" ]; then
	echo "Usage: sh install.sh [--update]" >&2
	exit 1
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "==> Installing packages"
# The runtime packages of the Dockerfile, crane to read the image and crond
# (busybox-openrc) for the daily update
apk add --no-cache busybox-openrc crane tar libstdc++ libgcc chromium nss freetype harfbuzz \
	cairo pango libjpeg-turbo giflib librsvg pixman fontconfig tzdata \
	imagemagick libheif font-noto font-noto-emoji font-noto-cjk

echo "==> Extracting $IMAGE"
digest="$(crane digest "$IMAGE")"
# crane picks linux/amd64 unless told otherwise
case "$(uname -m)" in
x86_64) platform=linux/amd64 ;;
aarch64) platform=linux/arm64 ;;
*)
	echo "Unsupported architecture: $(uname -m)" >&2
	exit 1
	;;
esac
crane export --platform "$platform" "$IMAGE@$digest" - | tar -x -C "$TMP" \
	app/photoframe-server app/static app/db \
	usr/local/bin/node "${CONVERTER#/}" \
	usr/share/fonts/material etc/ImageMagick-7/policy.xml

rc-service photoframe-server stop 2>/dev/null || true

echo "==> Installing to $INSTALL_DIR"
mkdir -p "$INSTALL_DIR/data"
rm -rf "$INSTALL_DIR/app"
mv "$TMP/app" "$INSTALL_DIR/app"
install -m 755 "$TMP/usr/local/bin/node" /usr/local/bin/node
rm -rf "$CONVERTER"
mkdir -p "$(dirname "$CONVERTER")"
mv "$TMP/${CONVERTER#/}" "$CONVERTER"
ln -sf "$CONVERTER/src/cli.js" /usr/local/bin/epaper-image-convert
mkdir -p /usr/share/fonts/material
cp "$TMP"/usr/share/fonts/material/* /usr/share/fonts/material/
fc-cache -f
cp "$TMP/etc/ImageMagick-7/policy.xml" /etc/ImageMagick-7/policy.xml

# Keep this script for the daily update
if [ "$(realpath "$0")" != "$INSTALL_DIR/install.sh" ]; then
	install -m 755 "$0" "$INSTALL_DIR/install.sh"
fi

cat >/etc/init.d/photoframe-server <<EOF
#!/sbin/openrc-run
name="photoframe-server"
description="ESP32 PhotoFrame Server"
command="$INSTALL_DIR/app/photoframe-server"
command_background="yes"
directory="$INSTALL_DIR/app"
pidfile="/run/\${RC_SVCNAME}.pid"
output_log="/var/log/\${RC_SVCNAME}.log"
error_log="/var/log/\${RC_SVCNAME}.log"

depend() {
	need net
	after firewall
}

start_pre() {
	export PATH="/usr/local/bin:\$PATH"
	export PORT="$PORT" STATIC_DIR="$INSTALL_DIR/app/static"
	export DB_PATH="$INSTALL_DIR/data/photoframe.db" DATA_DIR="$INSTALL_DIR/data"
}
EOF
chmod +x /etc/init.d/photoframe-server

cat >/etc/periodic/daily/photoframe-server-update <<EOF
#!/bin/sh
INSTALL_DIR="$INSTALL_DIR" PORT="$PORT" "$INSTALL_DIR/install.sh" --update \\
	>>/var/log/photoframe-server-update.log 2>&1
EOF
chmod +x /etc/periodic/daily/photoframe-server-update

rc-update add crond default >/dev/null
rc-service crond start >/dev/null 2>&1 || true
rc-update add photoframe-server default >/dev/null
rc-service photoframe-server start

echo "$IMAGE" >"$INSTALL_DIR/.installed_image"
echo "$digest" >"$INSTALL_DIR/.installed_digest"

echo "==> Done: http://$(hostname -i 2>/dev/null | awk '{print $1}'):$PORT"
