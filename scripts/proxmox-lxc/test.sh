#!/bin/sh
# Runs install.sh in an Alpine container with apk, crane and OpenRC faked and
# a fixture image: the install, then the daily update with the image
# unchanged and changed (make test-lxc).
set -eu
cd "$(dirname "$0")"
docker run --rm -v "$PWD/install.sh:/install.sh:ro" alpine:3.24 sh -euc '
mkdir -p /fake /img/app/static /img/app/db /img/usr/local/bin \
	/img/usr/local/lib/node_modules/@aitjcize/epaper-image-convert/src \
	/img/usr/share/fonts/material /img/etc/ImageMagick-7 /etc/ImageMagick-7 \
	/etc/init.d /etc/periodic/daily
echo v1 >/img/app/photoframe-server
echo v1 >/img/app/static/index.html
echo v1 >/img/app/db/001.sql
echo v1 >/img/usr/local/bin/node
echo v1 >/img/usr/local/lib/node_modules/@aitjcize/epaper-image-convert/src/cli.js
echo v1 >/img/usr/share/fonts/material/MaterialSymbolsOutlined.ttf
echo v1 >/img/etc/ImageMagick-7/policy.xml
echo sha256:one >/img.digest

cat >/fake/crane <<"F"
#!/bin/sh
echo "crane $*" >>/calls
case "$1" in
digest) cat /img.digest ;;
export) tar -c -C /img app usr etc ;;
esac
F
cat >/fake/rc <<"F"
#!/bin/sh
echo "$(basename "$0") $*" >>/calls
F
printf "#!/bin/sh\n" >/fake/apk
cp /fake/apk /fake/fc-cache
chmod +x /fake/*
ln -s rc /fake/rc-service
ln -s rc /fake/rc-update
export PATH="/fake:$PATH"
cp /install.sh /root/install.sh

fail() { echo "FAIL: $*" >&2; exit 1; }
daily() {
	/etc/periodic/daily/photoframe-server-update \
		|| fail "daily update: $(tail -3 /var/log/photoframe-server-update.log)"
}
IMAGE=example/frame:v1 INSTALL_DIR=/srv/pf PORT=9700 sh /root/install.sh >/dev/null
test "$(cat /srv/pf/app/photoframe-server)" = v1 || fail "app not installed"
test -L /usr/local/bin/epaper-image-convert || fail "converter not linked"
test -f /usr/share/fonts/material/MaterialSymbolsOutlined.ttf || fail "font"
test "$(cat /etc/ImageMagick-7/policy.xml)" = v1 || fail "magick policy"
grep -q "PORT=\"9700\"" /etc/init.d/photoframe-server || fail "port"
grep -q "DATA_DIR=\"/srv/pf/data\"" /etc/init.d/photoframe-server || fail "data dir"
grep -q "crane export --platform linux/" /calls || fail "platform not passed"
grep -q "rc-service photoframe-server start" /calls || fail "not started"
test "$(cat /srv/pf/.installed_digest)" = sha256:one || fail "digest"
test "$(cat /srv/pf/.installed_image)" = example/frame:v1 || fail "image"
cmp -s /root/install.sh /srv/pf/install.sh || fail "installer not kept"
echo keep >/srv/pf/data/photoframe.db

# Unchanged image: nothing reinstalled
: >/calls
daily
grep -q "Up to date" /var/log/photoframe-server-update.log || fail "no skip"
! grep -q "crane export" /calls || fail "reinstalled an unchanged image"

# Changed image: reinstalled with the same image, dir and port, data kept
echo v2 >/img/app/photoframe-server
echo sha256:two >/img.digest
daily
test "$(cat /srv/pf/app/photoframe-server)" = v2 || fail "not updated"
test "$(cat /srv/pf/.installed_digest)" = sha256:two || fail "digest not updated"
grep -q "crane export --platform linux/[a-z0-9]* example/frame:v1@sha256:two" /calls \
	|| fail "updated from the wrong image"
grep -q "PORT=\"9700\"" /etc/init.d/photoframe-server || fail "port lost on update"
test "$(cat /srv/pf/data/photoframe.db)" = keep || fail "data lost on update"

if sh /root/install.sh --bogus 2>/dev/null; then fail "accepted a bad argument"; fi
echo "install and update OK"
'
