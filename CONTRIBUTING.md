# Contributing

Issues and pull requests are welcome. For a bigger change, please open an issue first.

The server is written in Go (`backend/`) and its dashboard in Vue (`webapp/`).

## Building and running

```bash
make build   # the Docker image
make run     # runs it
```

`docker-compose.yml` does the same with the data in `./data`.

## Testing

```bash
make test                          # backend
cd webapp && npm test              # dashboard, unit tests
cd webapp && npm run test:e2e      # the dashboard on the real server
make test-browser                  # Chrome kept apart from the server's data (needs Docker)
make test-demo                     # the demo for the app stores' reviewers (demo/README.md)
make format-check                  # also a commit hook after `make install-hooks`
```

[webapp/e2e/README.md](webapp/e2e/README.md) says what the last one needs. Every change to code comes with tests; none of them call a real photo service.

## Trying a change in Home Assistant

```bash
./deploy-dev.sh [ssh-host]
```

It copies the code to Home Assistant as a second add-on (port 9608), builds the image locally and restarts the add-on with it. When `config.yaml` changed it rebuilds the add-on on the Home Assistant host instead, which is slow: a restart doesn't apply new permissions.

## Screenshots

Those in the README are of the real server, with made-up frames and photo services. To take them again, with the photos in a checkout of the [app](https://github.com/aitjcize/esp32-photoframe-app) next to this one ([credits](https://github.com/aitjcize/esp32-photoframe-app/blob/main/scripts/screenshots/CREDITS.md)):

```bash
cd webapp && npx vite build
SCREENSHOT_PHOTOS=../../esp32-photoframe-app/scripts/screenshots/photos npx playwright test screenshots
```

## The README

It is also shown in Home Assistant's add-on store and on Docker Hub, so its links and images need full addresses.
