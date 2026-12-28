# syntax=docker/dockerfile:1
# The server as a demo for the app stores' reviewers (README.md), on top of its
# own image and filled already: each start is from the same content.
ARG SERVER_IMAGE=aitjcize/esp32-photoframe-server:latest

# The made-up frames and the photos, from the projects they are kept in. Not
# with ADD: Cloud Build's Docker can't take a folder out of a repository.
FROM alpine:3.21 AS sources
RUN apk add --no-cache git
ARG FIRMWARE=732fb010f37ff99a4c4769fe1d282e7b2eef1341
ARG APP=114c62ea28d387bea403be50a0e2174c6a514008
RUN set -eu; \
  fetch() { \
    git init -q "/src/$1"; cd "/src/$1"; \
    git fetch -q --depth 1 --filter=blob:none "https://github.com/aitjcize/$1.git" "$2"; \
    shift 2; git checkout -q FETCH_HEAD -- "$@"; \
  }; \
  fetch esp32-photoframe "$FIRMWARE" webapp/e2e webapp/src/utils host_tests/fixtures; \
  fetch esp32-photoframe-app "$APP" scripts/screenshots/photos

FROM ${SERVER_IMAGE}
COPY --from=sources /src/esp32-photoframe/webapp /firmware/webapp
COPY --from=sources /src/esp32-photoframe/host_tests /firmware/host_tests
COPY --from=sources /src/esp32-photoframe-app/scripts/screenshots/photos /photos
RUN echo '{"type": "module"}' > /firmware/webapp/package.json

ENV DEMO_FIRMWARE_DIR=/firmware DEMO_PHOTOS_DIR=/photos
COPY *.mjs /demo/
RUN node /demo/start.mjs --prepare

ENTRYPOINT ["node", "/demo/start.mjs"]
