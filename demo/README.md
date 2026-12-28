# The demo server

Google Play and the App Store want to sign in to what an app signs in to. This is the real server for their reviewers of the [app](https://github.com/aitjcize/esp32-photoframe-app), with made-up frames and photos. Nobody else needs it.

- **Three frames are up and two sleep.** They are the mock frames the firmware's web interface is tested against, so the app reaches their settings, photos and picture through the server. The `Dockerfile` names the commits they and the [photos](https://github.com/aitjcize/esp32-photoframe-app/blob/main/scripts/screenshots/CREDITS.md) come from.
- **It starts over by itself.** The content is made when the image is built, and what visitors change is gone with the instance, some minutes after the last visitor.
- **It is safe to sign in to for anyone.** `DEMO_PASSWORD` turns the server into a demo (`backend/internal/demo`): it connects to its own frames only, whatever addresses it is given, and refuses new accounts, connections, AI pictures and other server settings. A new route that changes something is refused until it is listed there.

## Trying it

```bash
make test-demo                      # fills one and checks it, without Docker

docker build -t photoframe-server .
docker build --build-arg SERVER_IMAGE=photoframe-server -t photoframe-demo demo
docker run --rm -p 9607:9607 -e DEMO_PASSWORD=secret photoframe-demo
```

Sign in as `demo`.

## Putting it on Cloud Run

```bash
demo/deploy.sh PROJECT [REGION]
```

It makes the password the first time, and prints where to see it. Then check it:

```bash
DEMO_PASSWORD=... node demo/check.mjs https://...
```

## What to tell the reviewers

The app works without a server, and sign-in is optional. To see the rest:

1. Open **Settings** and tap **Connect your server**.
2. Enter the server address, the username `demo` and the password, and tap **Sign in**.
3. Tap **Add all to this app**, and go back to **Frames**.
4. Open **Living room**, **Kitchen** or **Study**. The other two frames sleep, as real ones do most of the time.
