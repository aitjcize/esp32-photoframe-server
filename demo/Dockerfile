# syntax=docker/dockerfile:1
# The server as a demo for the app stores' reviewers (README.md), on top of its
# own image and filled already: each start is from the same content.
ARG SERVER_IMAGE=aitjcize/esp32-photoframe-server:latest
FROM ${SERVER_IMAGE}

# The made-up frames and the photos, from the projects they are kept in
ARG FIRMWARE=732fb010f37ff99a4c4769fe1d282e7b2eef1341
ARG APP=114c62ea28d387bea403be50a0e2174c6a514008
ADD https://github.com/aitjcize/esp32-photoframe.git#${FIRMWARE}:webapp/e2e /firmware/webapp/e2e
ADD https://github.com/aitjcize/esp32-photoframe.git#${FIRMWARE}:webapp/src/utils /firmware/webapp/src/utils
ADD https://github.com/aitjcize/esp32-photoframe.git#${FIRMWARE}:host_tests/fixtures /firmware/host_tests/fixtures
ADD https://github.com/aitjcize/esp32-photoframe-app.git#${APP}:scripts/screenshots/photos /photos
RUN echo '{"type": "module"}' > /firmware/webapp/package.json

ENV DEMO_FIRMWARE_DIR=/firmware DEMO_PHOTOS_DIR=/photos
COPY *.mjs /demo/
RUN node /demo/start.mjs --prepare

ENTRYPOINT ["node", "/demo/start.mjs"]
