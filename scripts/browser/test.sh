#!/bin/sh
# Starts headless Chrome as the server does, in containers with the rights it
# can have: an add-on's, Docker's own, and none to become another user.
# Needs Docker. IMAGE is one with Chromium, else a small one is made.
set -eu

cd "$(dirname "$0")/../.."
OUT="$(mktemp -d)"
trap 'rm -rf "$OUT"' EXIT

arch="$(docker version --format '{{.Server.Arch}}')"
(cd backend && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go test -c -o "$OUT/widget.test" ./internal/widget)

if [ -z "${IMAGE:-}" ]; then
	IMAGE=photoframe-browser-test
	# As the image of the server has it
	docker build -q -t "$IMAGE" - <<'DOCKERFILE'
FROM alpine:3.21
RUN apk add --no-cache chromium font-noto
DOCKERFILE
fi

try() {
	isolation="$1"
	shift
	# With a page, and nobody else's widget reaching the network
	tests='^(TestChromeIsKeptApart|TestBrowserLeavesNothingBehind|TestWidgetHasNoNetwork|TestDashboard)$'
	[ "$isolation" != none ] || tests='^TestChromeIsKeptApart$'
	if docker run --rm --init "$@" -e ISOLATION="$isolation" \
		-v "$OUT/widget.test:/widget.test:ro" -v "$PWD:/repo:ro" -w /repo/backend/internal/widget \
		--entrypoint /widget.test "$IMAGE" -test.v -test.run "$tests" >"$OUT/$isolation$#.log" 2>&1; then
		echo "ok: $isolation ($*)"
	else
		echo "FAILED: $isolation ($*)"
		cat "$OUT/$isolation$#.log"
		return 1
	fi
}

failed=0
try sandbox --security-opt seccomp=unconfined || failed=1 # What the supervisor does
try user || failed=1
try none --user 1000:1000 || failed=1
try none --cap-drop ALL --pids-limit 500 || failed=1
exit $failed
