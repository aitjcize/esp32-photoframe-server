#!/bin/sh
# Runs install.sh in an Alpine container with OpenRC, then the daily update
# with the image unchanged and changed. Needs Docker and the network: it
# installs from Alpine's mirrors and a published release. A manual smoke
# test (make test-lxc-live); test.sh is the hermetic one.
set -eu
cd "$(dirname "$0")"
docker run --rm -v "$PWD:/src:ro" alpine:3.24 sh -euc '
trap "[ \$? = 0 ] || tail -20 /var/log/photoframe-server.log 2>/dev/null" EXIT
apk add -q --no-cache openrc curl
mkdir -p /run/openrc && touch /run/openrc/softlevel
sed -i "s/^#rc_sys=\"\"/rc_sys=\"docker\"/" /etc/rc.conf
cp /src/install.sh /root/install.sh
IMAGE=aitjcize/esp32-photoframe-server:v1.22.0 INSTALL_DIR=/srv/pf PORT=9700 \
	sh /root/install.sh >/dev/null
check() {
	for i in $(seq 30); do curl -sf localhost:9700/api/status && return; sleep 1; done
	echo "the server did not answer" >&2
	exit 1
}
check
epaper-image-convert --version
/etc/periodic/daily/photoframe-server-update
grep -q "Up to date" /var/log/photoframe-server-update.log
echo stale >/srv/pf/.installed_digest
/etc/periodic/daily/photoframe-server-update
grep -q "Updating to" /var/log/photoframe-server-update.log
grep -q "$(crane digest aitjcize/esp32-photoframe-server:v1.22.0)" /srv/pf/.installed_digest
check
test -f /srv/pf/data/photoframe.db
echo; echo "install and update OK"
'
