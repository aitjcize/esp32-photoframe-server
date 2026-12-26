# ESP32 PhotoFrame Server

A image server for the [ESP32 PhotoFrame](https://github.com/aitjcize/esp32-photoframe) project. This server acts as a bridge between the E-paper display and various photo sources (Google Photos, Immich, Synology Photos, Unsplash, Pexels, and more), handling image processing, resizing, dithering, and overlay generation.

## Features

### Supported Sources

Mix and match photo sources per device:

| Source | Description | Support |
| --- | --- | --- |
| Gallery | Photos you upload from the dashboard, or send in via a [Telegram bot](https://core.telegram.org/bots). | Official |
| [Google Photos](https://photos.google.com/) | Pick albums & photos securely via the Picker API. | Official |
| [Immich](https://immich.app/) | Self-hosted photo server — sync selected albums or the All / Favorites / Memories views. | Official |
| [Nextcloud Memories](https://memories.gallery/) | The Memories app on your Nextcloud — sync albums (yours and ones shared with you) or the All Photos / Favorites / On This Day views. Contributed by [@Whisprin](https://github.com/Whisprin) ([#70](https://github.com/aitjcize/esp32-photoframe-server/pull/70)). | Community |
| [Synology Photos](https://www.synology.com/en-us/dsm/feature/photos) | Your Synology NAS (DSM 7) — sync albums (including ones other users shared with your account), folders, or the whole Personal Space. Shared Space (FotoTeam) folders are not supported yet ([#55](https://github.com/aitjcize/esp32-photoframe-server/issues/55)); Shared Space photos do sync when they are in an album. | Official |
| [Unsplash](https://unsplash.com/) · [Pexels](https://www.pexels.com/) | Free stock-photo search — add topics (e.g. `black and white`, `landscape`) and each becomes a synced album. | Official |
| Web addresses | Display images from any image URL. | Official |
| AI generation | Generate images with [OpenAI](https://platform.openai.com/) (GPT Image) or [Google Gemini](https://ai.google.dev/) (Nano Banana). | Official |
| Fractal | Generated Mandelbrot zooms. Contributed by [@cnrowley](https://github.com/cnrowley) ([#31](https://github.com/aitjcize/esp32-photoframe-server/pull/31)). | Community |
| DLA | Generated diffusion-limited aggregation patterns. Contributed by [@cnrowley](https://github.com/cnrowley) ([#31](https://github.com/aitjcize/esp32-photoframe-server/pull/31)). | Community |

- **Official**: I use the source myself and test changes against it.
- **Community**: contributed and maintained by the community. I don't use it, so a release can break it without my noticing; please [open an issue](https://github.com/aitjcize/esp32-photoframe-server/issues) if it does.

### Other Features

- **Smart Image Processing**:
    - Automatic cropping to each device's aspect ratio and resolution.
    - **Smart Collage**: Automatically combines two landscape photos in portrait mode (or vice versa) to maximize screen usage.
    - **Dithering**: Floyd-Steinberg dithering for Spectra 6 color, grayscale (16 or 4 gray levels) and black and white e-paper panels, with per-device palette/gamma calibration — or full-color images for a display that dithers on its own (see [Other Frames and Displays](#other-frames-and-displays)).
- **Overlays**:
    - Customizable Date/Time display.
    - Real-time Weather status (Temperature + Condition) based on location.
    - "iPhone Lockscreen" style aesthetics with Inter font and drop shadows.
- **Authentication**:
    - User account system with login/registration.
    - Revocable API tokens for device access.
    - Session management.

## Deployment

### Home Assistant Add-on (Recommended)

The easiest way to run the server is as a Home Assistant add-on.

#### Installation

1. **Add Repository**:
   - Go to **Settings** → **Add-ons** → **Add-on Store** → **⋮** (three dots) → **Repositories**
   - Add: `https://github.com/aitjcize/esp32-photoframe-server`

2. **Install Add-on**:
   - Find "ESP32 PhotoFrame Server" in the add-on store
   - Click **Install**
   - Wait for the build to complete (5-15 minutes on first install)

3. **Configure**:
   - The add-on uses `/data` for persistent storage (automatically backed up)
   - Port 9607 is exposed for direct device access
   - **Ingress** is enabled - access via Home Assistant sidebar

4. **Start**:
   - Click **Start**
   - Enable **Start on boot** if desired
   - Access via the sidebar or `http://homeassistant.local:9607`

#### Data Migration

If upgrading from a previous version that used `/config/esp32-photoframe-server/`:
- Data is automatically migrated to `/data` on first startup
- Check logs to verify migration completed successfully
- Old data in `/config` can be manually removed after verification

### Docker (Standalone)

For non-Home Assistant deployments:

```bash
docker run -d \
  -p 9607:9607 \
  -v /path/to/data:/data \
  --name photoframe-server \
  aitjcize/esp32-photoframe-server:latest
```

### Proxmox LXC (Alpine)

To run the server without Docker, for example in a Proxmox LXC, create an
Alpine container (Alpine is required; 2 CPUs, 1 GB RAM and 4 GB of disk are
plenty) and run as root inside it:

```bash
wget https://raw.githubusercontent.com/aitjcize/esp32-photoframe-server/main/scripts/proxmox-lxc/install.sh
sh install.sh
```

It installs the server from the published image into `/opt/photoframe-server`
(data in `/opt/photoframe-server/data`) as the `photoframe-server` OpenRC
service on port 9607, and checks for a new image once a day. Contributed by
[@aashishvanand](https://github.com/aashishvanand) (#62).

## Configuration

Access the dashboard at `http://localhost:9607` (or your server IP, or via Home Assistant ingress).

### Initial Setup

1. **Create Account**:
   - On first launch, you'll be prompted to create an admin account
   - Enter a username and password

2. **Configure a Source & Frame**:
   - Add a photo source with **Add source** in the **Photos** tab (see [Supported Sources](#supported-sources) below). The tab shows the built-in sources and every connection you add. Open one to see its photos, with its settings below them.
   - Add your frame in the **Frames** tab, then click its picture to configure it.
   - Device access tokens are issued and managed automatically — you no longer generate or copy them by hand.

### Google Photos Setup

> [!IMPORTANT]
> **Google OAuth Restriction**: Google does not allow `.local` domains or private IP addresses in OAuth redirect URIs. If running on Home Assistant, you must use one of these methods:
> - **Port Forwarding** (recommended for one-time setup): `ssh -L 9607:localhost:9607 root@homeassistant.local -p 22222`
> - **Public Domain**: Use a domain name with Cloudflare Tunnel or similar

#### Steps:

1. **Create OAuth Credentials**:
   - Go to [Google Cloud Console](https://console.cloud.google.com/)
   - Create a new project or select an existing one
   - Enable the **Google Photos Picker API**
   - Go to **Credentials** → **Create Credentials** → **OAuth 2.0 Client ID**
   - Application type: **Web application**
   - **Authorized JavaScript Origins**: `http://localhost:9607`
   - **Authorized Redirect URIs**: `http://localhost:9607/api/auth/google/callback`
   - Click **Create** and save your Client ID and Client Secret

2. **Configure the Server**:
   - If running on Home Assistant, set up port forwarding first:
     ```bash
     ssh -L 9607:localhost:9607 root@homeassistant.local -p 22222
     ```
   - Access the dashboard at `http://localhost:9607`
   - Go to **Settings** → **General** → **Google**
   - Enter your **Client ID** and **Client secret** and click **Save credentials**

3. **Connect a Google account**:
   - In the **Photos** tab, click **Add source**, choose **Google Photos**, give the
     connection a name (for example the account's owner) and click **Sign in
     with Google**
   - You'll be redirected to Google OAuth (sign in if needed) and back to the
     new connection's card
   - The card shows which account is connected; rename it with the pencil if you like
   - Repeat for every Google account whose photos the frame should show — one
     set of OAuth credentials serves all of them

4. **Import Photos**:
   - Click **Add photos via Google** with the account open in the
     **Photos** tab
   - Select the photos you want to display and click **Add** to import them

5. **After Setup**:
   - Each account's OAuth token is saved on its connection
   - You can close the SSH tunnel (if used)
   - Access the server normally via Home Assistant ingress or `http://homeassistant.local:9607`
   - Re-authentication is only needed if you revoke access; adding more photos
     just needs the picker

### Google Calendar

Frames can show today's events of a Google Calendar next to the photo. Calendar accounts are separate from Google Photos accounts and share the same OAuth client.

1. Enter the **Client ID** and **Client secret** under **Settings** → **General** → **Google** (the same ones Google Photos uses).
2. Open **Settings** → **Calendar**, click **Add Google account**, name it and click **Sign in with Google**. Repeat for every account whose calendar a frame should show.
3. In the frame's settings tick **Calendar events**, pick the **Google account** and then the **calendar**. A frame without a chosen account uses the first connected one.

### Synology Setup

1. In the **Photos** tab, click **Add source** and choose **Synology Photos**.
2. Name the connection and enter your **NAS URL** (e.g., `https://192.168.1.10:5001`), **Account**, and **Password**, then click **Connect**.
3. If using 2FA, the dialog asks for the **OTP Code**; enter it and click **Connect** again.
4. Click **Refresh albums** and pick the albums to sync. Albums other DSM users shared with your account are listed too, badged **Shared with me**. **All Photos** syncs the whole Personal Space, and under **Folders to sync** you can pick folders instead; a folder includes its subfolders. Album and photo listings are paged, so large libraries (hundreds of albums, thousands of photos per album) sync in full.
5. Click **Sync now** to import metadata, or enable **Sync automatically** to keep it current.
6. Repeat with **Add source** for a second NAS or account; each connection has its own albums and schedule. In the frame's settings a frame picks one connection as its source, or **Any Synology Photos connection** to draw from all of them.

> [!NOTE]
> Shared Space (FotoTeam) folders can't be picked as a source yet — see [#55](https://github.com/aitjcize/esp32-photoframe-server/issues/55). Photos from the Shared Space do sync when they are in an album.

### Immich Setup

1. In the **Photos** tab, click **Add source** and choose **Immich**.
2. Name the connection and enter your **Server URL** (e.g., `https://immich.example.com`) and an **API key** (in Immich: **Account Settings** → **API Keys**).
3. Click **Connect** to validate, then choose the albums to sync on the connection's card — or the **All Photos**, **Favorites**, or **Memories** views.
4. Click **Sync now** to import.
5. Repeat with **Add source** for a second Immich server. Each connection keeps its own albums and schedule. In the frame's settings a frame picks one server as its source and then some of its albums, or **Any Immich connection** to draw from every server; the album picker then lists all their albums, prefixed with the connection name.

### Nextcloud Memories Setup

Requires the [Memories](https://apps.nextcloud.com/apps/memories) app on your Nextcloud, with its index built (Memories' admin page, or `occ memories:index`).

1. In the **Photos** tab, click **Add source** and choose **Nextcloud Memories**.
2. Enter your **Nextcloud URL** (e.g., `https://cloud.example.com`, including any sub-path such as `/nextcloud`) and click **Sign in with Nextcloud**.
3. Your Nextcloud's login page opens in a new tab (Nextcloud [Login Flow v2](https://docs.nextcloud.com/server/latest/developer_manual/client_apis/LoginFlow/index.html)). Sign in and grant access. You can instead scan the QR code shown in the dashboard with your phone, or copy the link into another browser. The server never sees your password: Nextcloud issues it an app password named "ESP32 PhotoFrame Server", which you can revoke under **Personal settings** → **Security** → **Devices & sessions**, or with **Sign out** on the connection's card.
4. Once access is granted, choose the albums to sync on the connection's card — or the **All Photos**, **Favorites**, or **On this day** views. Albums other users shared with you are listed and marked as such.
5. Click **Sync now** to import. HEIC photos are converted by Memories on download; videos and RAW files are skipped.

As with Immich, each Nextcloud connection keeps its own albums and schedule, and a frame can draw from one connection or from **Any Nextcloud Memories connection**.

### Gallery upload capture dates

Gallery uploads read EXIF `DateTimeOriginal` before image normalization, so **Show Photo Date** can display the capture day for uploads from the web UI as well as connected photo sources. A missing or unreadable capture date stays unknown; the file or upload timestamp is never substituted. Existing gallery records are not backfilled.

Clients that crop or re-encode an image can preserve its known capture date with optional multipart fields on `POST /api/gallery/upload`: `photo_taken_at` (RFC3339 timestamp) and `photo_date_local` (`true` to preserve camera wall-clock time without a timezone shift). Omitting the date reads EXIF; sending an explicitly empty date suppresses EXIF fallback. Invalid timestamps and boolean values return HTTP 400 before the upload is stored. The upload and gallery list responses include `photo_taken_at` and `photo_date_local`.

### Gallery Albums

The Gallery is the server's own photo store: uploads from the dashboard and photos sent to the Telegram bot. Albums are folders inside it.

1. Open **Gallery** in the **Photos** tab and scroll to **Albums** below the photos. Type a name and click **Add**.
2. Select an album chip above the photos and click **Upload to <album>** to upload into it. The folder button on a photo moves it to another album, or out of every album.
3. In its settings (**Frames** tab), a frame on the Gallery source shows the whole gallery (**All gallery photos**, unfiled photos included) or only the albums you tick. A connection or album some frame draws from cannot be deleted until that frame's source is changed; the dashboard names the frames.
4. Deleting an album offers to keep its photos (they stay in the gallery, unfiled) or to delete them too.

### Telegram Bot (Gallery)

A Telegram bot is an optional way to add photos to the **Gallery** source — send a photo to the bot and it's uploaded to your gallery.

1. Create a new bot via [@BotFather](https://t.me/botfather) and copy its **Bot Token**.
2. Open **Gallery** in the **Photos** tab, scroll below the photos, enter the **Telegram bot token** and save.
3. Send a photo (or `/start`) to your bot. The first chat to write to it becomes the bot's owner; photos from any other chat are refused, since anyone can find a bot by its username. To let more chats send photos (a family group, another phone), add their chat IDs under **Allowed chats** in the same section; a refused chat is told its ID. Each chat can send up to 20 photos an hour.
4. Photos are added to the Gallery, and frames using the Gallery source will show them. With albums set up, **Upload to album** in the same section chooses which album the bot files photos under.

### Web Addresses Setup

Shows pictures from anywhere on the web, such as a camera's snapshot or a weather map.

1. Edit a frame in the **Frames** tab and open **Auto rotate**, then one of its schedules.
2. Under **Source**, choose **This server**, then **Web addresses** under **Source on this server**.
3. Enter the address of the picture. With several, one on each line, one of them is picked at random each time.

### AI generation setup

Generate unique AI artwork for your photo frame using OpenAI or Google Gemini.

1. **Get an API Key**:
   - **OpenAI**: Get your key at [platform.openai.com/api-keys](https://platform.openai.com/api-keys)
   - **Google Gemini**: Get your key at [aistudio.google.com/app/apikey](https://aistudio.google.com/app/apikey)

2. **Configure API Keys**:
   - Go to **Settings** → **General** → **AI generation**
   - Enter your API key(s) and click **Save API keys**

3. **Configure Per-Frame**:
   - In the **Frames** tab, click the frame you want to configure
   - In its **AI generation** tab, select a provider (OpenAI or Google Gemini) under **Server-side AI generation**
   - Choose a model and enter a prompt describing the images you want
   - Click **Save**
   - A schedule that shows **AI generation** can have a prompt, provider and model of its own: change them in its dialog (**Auto rotate** tab)

4. **Available Models**:
   - **OpenAI**: GPT Image 2.6 Flare, GPT Image 2.6 Sunburst, GPT Image 2.5 Flare
   - **Google Gemini**: Nano Banana 3, Nano Banana 2.1, Gemini 3.1 Flash Lite Image, Gemini 3 Pro Image

### Stock Photo Search (Unsplash & Pexels)

Turn any topic into a rotating album of free stock photography — great for a themed or black-and-white art frame.

1. **Get a free API key**:
   - **Unsplash**: create an app at [unsplash.com/developers](https://unsplash.com/developers) and copy the **Access Key** (the Secret Key is not needed).
   - **Pexels**: request a key at [pexels.com/api](https://www.pexels.com/api/).
2. In the **Photos** tab, click **Add source**, choose **Unsplash** or **Pexels**, name the connection, paste the key and click **Connect**. A second key is another **Add source**, with its own topics.
3. Add one or more **topics** (e.g., `black and white`, `mountains`, `minimalist`). Each topic becomes a synced album and saves automatically.
4. Click **Sync now** to import, then assign the source (and specific topics) to a frame in the **Frames** tab.

## Photo Frame Configuration

Frames are configured from the dashboard — the server issues the access token and pushes settings to the device automatically:

1. Open the **Frames** tab and click your frame.
2. In the **Auto rotate** tab, turn on **Auto rotate** and edit a schedule. Under **Source**, choose **This server**, then pick a **Source on this server** (and, for album/topic sources, which albums or topics to rotate through).
3. Save. The server generates the device's token and pushes the image URL and settings to the frame — no manual token or URL copying required.

### Firmware Release Channel

On supported frames, open the frame in the **Frames** tab → **General** → **Advanced** and choose **Stable** or **Dev**. Dev follows the web flasher’s development builds and may be unstable. Automatic updates follow the selected channel. To return from a Dev build to Stable, select Stable and use **Check** and **Install** in the frame’s web interface. Selecting a channel sends a separate request right away, even if you later close the dialog without saving other settings.

If the frame is asleep or busy, the server keeps the request across restarts. It retries when the frame asks for an image. Choose **Retry now** while the frame is awake or **Cancel change** to discard a queued request. The server must be able to reach the frame’s saved address and authenticate to its HTTP API. Frames that can only make outbound connections can still switch channels in their own web interface.

### Frame Password

A frame can require a password on its own web interface and API (firmware newer than v2.18.0; set in the frame's **Network** settings). The server needs that password to reach the frame:

- **Adding a protected frame**: in **Add frame**, tick **This frame requires a password** and enter it next to the host. Without it the frame can't be read, and the device is added with placeholder settings until you supply the password.
- **Recording a password the frame already has**: the frame's settings → **Network** → **Frame password**. Saving it only tells the server what the frame has; **Forget password** drops it again.
- **Changing it from the dashboard**: under **Password protection**, **Set a password** / **Change password** signs in to the frame with the stored password, sets the new one (typed twice), and stores it; **Turn off password** removes it. If the frame doesn't accept the change, nothing changes on either side. Give the new password to the Home Assistant integration and the mobile app too.

When a frame starts refusing the server's password — it was turned on or changed from the frame itself — the frame shows a **Password required** button and the dashboard asks for the password. Enter it (or choose **Not now**) and syncing and pushing resume; until then, settings saved in the dashboard reach the frame only with its next image fetch.

### Wake a sleeping frame over Bluetooth

The server wakes a sleeping frame through its Bluetooth adapter before it
pushes a photo to it (from the gallery or the Telegram bot) or settings you
save. **Wake** below a frame in the **Frames** tab wakes one by hand. The frame must be within range of the server. A
Bloomin8 Canvas 13.3" Gen 2 needs no setup: add it, or sync it once while it
is awake. With an external Newbit module, which must remain powered during
deep sleep:

1. Enable Bluetooth wake on the frame and set its module, GPIO and Bluetooth
   address. Choose **XY-MBO26A** for an IO1 pulse or **XY-MBO6BA** for a
   connection on the LINK pin. Verify the wiring and signal polarity first.
2. While the frame is awake, add it to the server or use **Sync from frame** in
   its settings. Repeat after changing or disabling wake. The server caches
   the address and wake method separately from the settings it sends to
   the frame. Changing the host clears both.
3. Push a photo, or click **Wake** beside the frame. A successful **Wake**
   means the server sent the signal. Allow time for the frame to reconnect
   to Wi-Fi before syncing.

A push to a frame that answers is sent right away. Otherwise the server sends
the wake signal and waits up to 45 seconds for the frame to come online. If
it can't be woken, a photo push fails with the reason, and saved settings
wait for the frame's next image fetch. Each push to a frame that is awake
also updates the cached address and wake method.

This requires Linux with BlueZ, a powered BLE adapter and permission to use
`org.bluez` on the system D-Bus. The error says which one is missing. The server uses the first powered adapter
in BlueZ path order. The Home Assistant add-on uses the host's adapter, the
same one as Home Assistant's own Bluetooth integration. Another container
must be given access to the system bus. Prefer a restricted D-Bus proxy. For a trusted Docker deployment, mounting
`/run/dbus/system_bus_socket:/var/run/dbus/system_bus_socket:ro` makes the
host bus available. Even a read-only socket mount allows calls to other
services permitted by host policy.

#### Through Home Assistant's Bluetooth proxies

With Home Assistant, the server can also wake frames near one of its Bluetooth
adapters or ESPHome Bluetooth proxies (with active connections enabled). It
asks Home Assistant first and uses its own adapter if none of them reaches the
frame. Home Assistant needs the
[ESP32 PhotoFrame integration](https://github.com/aitjcize/ha-esp32-photoframe),
later than v2.15.0, with at least one frame added.

- As a Home Assistant add-on, the server needs no settings.
- Elsewhere, create a long-lived access token in Home Assistant (your profile
  → **Security**) and enter it with Home Assistant's address under
  **Settings** → **System** → **Home Assistant**.

**Save and check** there (**Check connection** in the add-on) tells whether
Home Assistant is ready. Without Home Assistant, leave it empty.

The dashboard calls `POST /api/devices/:id/wake` with a login session and
no body. Only the frame's own `/api/system-info` sets the target
(its `bt_wake` object, with `mode` and `mac`), or clears it when the frame
can no longer be woken.
One wake can run at a time. The frame's `mode` selects the action.

- `pulse` (also used when an older frame omits the field) writes `01`, then
  `00` about 100 ms later, to output F001 of service F000.
- `link` connects for about 200 ms and disconnects without writing any data.
  Any Bluetooth connection can trigger a LINK wake. If the module is already
  connected to the server, disconnect the other client before trying again.

An unknown mode disables Wake. If release fails, check the module before
retrying because the wake input may still be asserted.

### Frames away from home

When the companion app can reach this server but not the frame itself, for example over a VPN such as Tailscale that only the server is on, it reaches the frame through the server. On the frame's own network the app talks to the frame directly. Nothing needs setting up: sign in to the server in the app, and add the frame here with an address the server can reach and, if it has one, its password.

The app calls `/api/devices/:id/frame/api/...` with a login session. The server passes the request on to the frame's own `/api/...` with the password stored for it, and its answer back. A frame's access token can't be used for this.

### Time Zone

The frame keeps its clock with a POSIX TZ rule, so a zone with daylight-saving time stays right all year, and the rotation schedule runs in that zone. In the frame's settings → **General**, pick the zone by name from the **Time zone** list (IANA names such as `Europe/Berlin`; the POSIX rule the frame will get is shown beneath), or click **Use this browser's time zone**. For a rule the list can't name, tick **Advanced: POSIX TZ rule** and type any rule the frame's `tzset()` accepts, e.g. `EST5EDT,M3.2.0,M11.1.0` (fixed offsets count hours west: `UTC-8` is UTC+8).

## Other Frames and Displays

The server isn't tied to the ESP32 PhotoFrame firmware: any display that speaks the frame's HTTP API can use it as its image server, and get the photo sources, overlays and image processing without implementing any of them. For example, [@knyghtryda](https://github.com/knyghtryda) runs a 32" Samsung EMDX e-paper display (EM32DX, Spectra 6) from this server through a bridge that presents it as an ESP32 PhotoFrame ([#67](https://github.com/aitjcize/esp32-photoframe-server/pull/67)).

What such a frame (or bridge) implements:

- **`GET /api/system-info`** on the frame, answering JSON with at least `width`, `height` and `display_type` (and `device_name`, `board_name`, `version` if it has them, and `image_accept`: the formats it takes for "Push to frame", in `Accept` form). The server reads it when the device is added, refreshed, or pushed to.
- **Fetching images**: `GET /image` on the server with `Authorization: Bearer <token>` (the device's token from **Settings → Security**). Optional request headers: `X-Display-Width`, `X-Display-Height` and `X-Display-Orientation` (`landscape`/`portrait`) to size the image, `X-Display-Type` to report the display type with each fetch, `X-Firmware-Version`, and `Accept` to pick the format: `image/png`, or `application/x-epdgz` for the frame's compressed panel format (the higher `q` wins, epdgz on a tie). Without either in `Accept`, the response is PNG unless the frame reports firmware later than 2.6.1. The response's `Content-Type` names the format sent; a `skip-dithering` display always gets PNG. `X-Thumbnail-URL` points at a JPEG preview. `X-Image-Id` (optional, 16 hex digits) names the library photo shown, the same each time that photo comes back; it is absent for generated pictures and URL sources. A frame that keeps copies of what it shows can use it to replace a repeat instead of saving another.
- **"Push to frame"** (optional): the server POSTs a multipart upload to `/api/display-image` on the frame, with the image in the `image` field and a JPEG thumbnail.

`display_type` picks what the server sends:

| `display_type` | Served |
| --- | --- |
| `spectra6` (or none) | Dithered to the 6 Spectra inks |
| `gc16` / `gc4` | Dithered to 16 / 4 gray levels |
| `bw` | Dithered to black and white |
| `skip-dithering` | Full-color PNG, tone-mapped (exposure, saturation, contrast) but not dithered, for a display that quantizes and dithers on its own and would otherwise do it a second time |

## API Endpoints (For ESP32)

### Image Endpoints

- **`GET /image`**: The endpoint frames use. The device is identified by its bearer token and served its **server-assigned source** (cropped and dithered for its panel). Configure the source in the frame's settings (**Frames** tab); a device with no source assigned gets an error.
- **`GET /image/<source>`**: A legacy URL form still routed for older firmware — the `<source>` is **ignored**. A device is only ever served the source assigned to it in the server, never one it isn't assigned.

### Authentication

All image endpoints require authentication via Bearer token:

```
Authorization: Bearer <your-device-token>
```

#### Building

```bash
# Build Docker image
docker build -t esp32-photoframe-server .

# Or use make
make build
make run
```

### Home Assistant Add-on Development

Use the included `deploy-dev.sh` script for rapid local testing:

```bash
./deploy-dev.sh [ssh-host]
```

This script:
- Syncs code to Home Assistant's local add-on directory
- Modifies config for development (port 9608, dev slug)
- Builds the image locally and restarts the add-on with it
- Rebuilds the add-on on the Home Assistant host instead, which is slow, when `config.yaml` changed: a restart doesn't apply new permissions

## Support

If you find this project useful, consider buying me a coffee! ☕

[![Buy Me A Coffee](https://img.shields.io/badge/Buy%20Me%20A%20Coffee-ffdd00?style=for-the-badge&logo=buy-me-a-coffee&logoColor=black)](https://buymeacoffee.com/aitjcize)

## License

MIT License - see LICENSE file for details.

The names and logos of Immich, Nextcloud and the other services belong to their owners. This project is not affiliated with or endorsed by them.
