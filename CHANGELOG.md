# Changelog

## v2.3.0

### Added

- **Pages: a frame can show more than photos.** A page puts photos and widgets
  together: the date, the weather, your calendar, and values, charts, to-do
  lists and cameras from Home Assistant. Start from "Day at a glance", "Photo
  with info overlay" or "Photo with info panel", or make your own in the new
  Pages tab. Many frames can show the same page, each with its own photos,
  calendar, town and sensors, and each schedule can have a page of its own.
  See [Pages and widgets](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/PLUGINS.md).
- **Move, resize and color the widgets** in the page editor, and see the page
  as each of your frames would show it. You can also write a page in HTML.
- **Add widgets other people made**, from GitHub or a zip file, or build your
  own. They are kept away from your data and from each other.
- **Have an AI agent make pages and widgets for you.** There are skills for
  Claude Code, Codex and others, and a token for them that can't change your
  other settings. See [Set up your AI agent](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/AI_AGENTS.md).
- **A page for each frame**: its picture, what it shows, and the photos it
  picks from. Choose one to show it now, after a look at how it will come out.
- **Create**: make pictures with AI in a tab of their own.
- The weather can be in Celsius or Fahrenheit, and says where it is.
- On a phone, the tabs are at the bottom of the screen.
- A frame's firmware updates have a tab in its settings.

### Changed

- **The date, weather and events on your photos are now a page.** Frames that
  had them keep them, with the same photos and settings, and go on with the
  next photo. To change them, choose the frame on the Frames tab.
- A photo you send to a frame that shows a page takes the place of the page's
  photo, and the rest of the page stays.
- **Collage** is set together with the photos it is for, so each schedule and
  each photo on a page can have its own.
- White and light grays are free of stray colored dots.
- Save is only available when something changed.

### Fixed

- Events are shown in the frame's time zone.
- The status update URL is filled in after a frame's firmware was updated.

### Before you update

Going back to an older version is not supported once this one has started.
Make a backup of the server's data first if you may want to.

## v2.2.0

### Added

- **See which frames are online.** Frames with firmware v2.28.0 tell this
  server when they are awake and when they go to sleep. The Frames page shows
  it, and a frame's new firmware version and battery level appear without
  waiting for its next photo. The server fills in its own address as the
  frame's "Status update URL" (in the Network tab) when it manages the
  frame's settings. An address you chose yourself is kept.
- **Frames in black, white, red and yellow**, such as the PicPak. Photos are
  made with the four colors the screen has, and color calibration only asks
  for those.

### Fixed

- Saving a frame's settings could undo what the frame had reported meanwhile.
- The settings no longer save six-color defaults for a frame that hasn't said
  yet which screen it has.

## v2.1.0

### Added

- **Reach your frames from the app when you are away from home.** If the
  phone gets to this server but not to a frame, for example over a VPN, the
  server passes the app's requests on to the frame. This needs v2.1.0 of the
  ESP Frame app.
- **"This server" is now a source of its own** for a frame's schedule, next to
  "Frame storage" and "URL", instead of a checkbox below the URL. Going back
  to "URL" brings back the address the schedule had.

### Changed

- Sync intervals say "Every hour" and "Every day".
- The project on GitHub is linked next to the version.

### Fixed

- **A schedule switched to frame storage forgot its photo source and albums
  here.** They are now kept for when it is switched back.
- When a frame refuses a photo, the page, the app and the Telegram bot say
  why, for example that it is installing an update.
- Cover could move the crop for a face half behind hair, although the whole
  head was in view already.

## v2.0.0

The dashboard is reorganized, and "URL Proxy" works differently. Your
sources, frames and settings are carried over by the update.

### Added

- **Cover keeps people's heads in view.** When a centered crop would cut
  the head of the person a photo is of, the crop moves just enough to show
  it. With more people than fit, it keeps as many whole heads as it can.
  Faces are looked for on this server as a photo is used, and nothing about
  them is stored. Other photos are cropped around the center as before.
- **See what a setting does before you save it.** Image processing shows a
  photo as the frame would, with a slider to compare it with the original,
  on a sample or a photo of your own. The picture style (date, weather,
  calendar) is previewed on the photo the frame shows now.
- **AI pictures for each schedule.** A schedule can have its own
  description, service and model, or use the frame's.
- **Nano Banana 3**, the new default for Google. Frames set to another model
  keep it.
- **Move or delete several gallery photos at once** with Select.
- **Find the weather's town by name**, rather than by its coordinates.
- **Turn Bluetooth wake on or off** for a frame that has it. On firmware
  v2.27.0 the frame has to be awake for this.

### Changed

- **Three tabs: Frames, Photos and Settings.** Frames shows each frame with
  the last picture sent to it; click one for its settings. Photos has every
  source, with its account, albums and sync settings below its photos.
  Settings has the rest, now including the AI keys.
- **"URL Proxy" is now "Web addresses"**, set for each frame or schedule
  where you choose its source, instead of in one list for all frames. Each
  frame keeps the addresses it showed. For scripts: the `/api/gallery/urls`
  endpoints are gone, and the addresses are `image_urls` of a device or
  schedule.
- A switch says whether a frame hangs upside down, instead of an angle.
- Photos are listed by the date they were taken, and albums with the newest
  photos first.
- Changing the password signs out every other login. Frames are not
  affected.
- Many settings have clearer names, the same as on the frame's own page.

### Fixed

- **A photo sent to a frame showed no date**, even with the photo date
  turned on.
- Opening another frame's settings could replace its AI model with the
  default one.
- Choosing a rotation of 90 or 270 degrees, which frames refuse, kept all
  settings of that frame from being saved to it.
- An error from Synology could be shown as a broken thumbnail for a day.
- On phones, a connection's address was squeezed beside its Edit button.

## v1.27.0

### Added

- **Wake sleeping frames over Bluetooth.** Pushing a photo or saving
  settings wakes a sleeping frame first, and the device list has a Wake
  button. It goes through Home Assistant's adapters and Bluetooth proxies
  (with the ESP32 PhotoFrame integration v2.16.0), or else the server's own
  adapter. The add-on needs no setup; elsewhere, enter Home Assistant's
  address and a token under Settings, System. For the Bloomin8 Canvas 13.3"
  Gen 2, and for frames with a Bluetooth wake module wired to them, on
  firmware v2.27.0.
- **Home Assistant URL** in a frame's Network tab. A sleeping frame takes
  it on firmware v2.27.0; with older firmware, save while it is awake.
- **Firmware channel.** Choose Stable or Dev for a frame, on firmware
  v2.27.0.

### Changed

- A frame's address and password have a Network tab of their own.
- The gallery always remembers the frame you last pushed to, until the
  browser is closed.

### Fixed

- **One frame's settings could be saved to another** when its own failed to
  load, or when it had no image processing settings or palette yet. Saving
  now waits for the frame's settings.
- On phones, the device list cut off the battery level and the Grayscale
  label.

## v1.26.0

### Changed

- **Each schedule's photo source is set in its own dialog only.** For
  frames on firmware v2.26.0, the frame-wide "Photos from this server"
  card and the schedule dialog's "This frame's photo source" option are
  gone: each schedule fetching from this server picks its source, albums
  and rotation order in its dialog. A new schedule starts on the whole
  gallery in random order. A schedule that still uses the frame's settings
  opens with them filled in, so it shows the same photos until you change
  them, and saving makes them the schedule's own, albums included. Frames
  on older firmware keep the image source card.

## v1.25.0

### Added

- **Each frame schedule has its own photo source** (esp32-photoframe#180).
  Frame firmware v2.26.0 keeps the image source per rotation schedule, so
  one schedule can show a Home Assistant dashboard on weekday mornings and
  another your photos from this server. For such a frame, each schedule
  has its own dialog with its source, albums and rotation order; "Use this
  server as image source" fills in the URL and the device token. Frames on
  older firmware keep the device-wide settings.
- **Rotation order** (#81). Synced photo sources (gallery, Immich,
  Nextcloud, Synology, Google Photos, Unsplash, Pexels) can rotate at
  random with every photo shown once before any repeats, or by date
  taken, oldest or newest first. Random draws used to avoid only the last
  50 photos, so an album smaller than that repeated, sometimes the same
  photo twice in a row.
- **The image format follows `Accept`.** `GET /image` sends epdgz or PNG
  as the request's `Accept` header asks (`application/x-epdgz`,
  `image/png`), so any client can pick one. Without either, the firmware
  version decides as before. Epdgz is now sent as `application/x-epdgz`
  rather than `application/octet-stream`. A push uses the formats the frame
  lists in its system info.

### Fixed

- **An edited palette reaches the frame on a push.** A direct push marked
  it delivered without sending it.
- **Config sync between the server and a frame.** A TLA+ model of the sync
  (`specs/sync`) found cases where an edit was lost, older settings were
  pushed over newer ones, or a schedule's photo source was removed while
  the frame still used it. They are fixed, and `make check-tla` checks
  the model.
- **A frame without a photo source opens on the gallery**, not on the
  source of the frame opened before it.
- **Settings fit phones**, and spacing and wording are even across the
  frame dialog and the settings card.

## v1.24.0

### Fixed

- **The server shuts down cleanly** (#82, thanks @eslevitt). Stopping the
  container or service (docker stop, systemd, the Home Assistant add-on)
  used to cut off requests in progress and leave the database's
  write-ahead log behind, and systemd logged every stop as a failure. The
  server now lets open requests finish for up to 8 seconds, closes the
  database and exits cleanly.

## v1.23.0

### Added

- **Synology: All Photos and folders.** A Synology connection can sync its
  whole Personal Space ("All Photos") or chosen folders, not only albums
  (#57). A folder includes its subfolders. Shared Space folders and
  photos Synology Photos hasn't indexed are still not reachable.
- **Install without Docker on Alpine (Proxmox LXC).**
  `scripts/proxmox-lxc/install.sh` installs the server from the published
  image as an OpenRC service and updates it daily when a new image is out.
  Contributed by @aashishvanand (#62).
- **Shadow Boost goes negative.** In a frame's S-curve settings, Shadow
  Boost now runs from -1 to 1: below 0 it compresses (darkens) the shadows
  instead of lifting them (firmware #117).
- **Frames in standalone hotspot mode.** A frame that last reported
  firmware v2.24.0's hotspot mode (#90) has a notice in its settings: it
  joins no network, so it can't reach the server until it is back on
  WiFi.

### Changed

- **The frame settings dialog is laid out like the frame's own settings
  page.** The dialog takes 80% of the window, so the Auto Rotate tab needs
  less scrolling. The schedule and image source are hidden while Auto
  Rotate is off, the image source settings are grouped in a card, and the
  time zone's "use this browser's time zone" and POSIX rule buttons sit
  inside the field. The AI key fields link to where you get a key.

## v1.22.0

### Added

- **How many calendar events a frame shows.** The frame's calendar settings
  have "Calendar events to show": Automatic (the layout's own number, as
  before) or 1 to 10. The photo + overlay layout showed at most one event on
  an 800x480 frame and three on larger ones; it now shows as many as are
  set (#65). Events that don't fit the layout are left out rather than cut
  off, and the server reads up to 50 of the day's events so events that
  already ended don't crowd out the rest.
- **An id for each library photo served.** `GET /image` answers with an
  `X-Image-Id` header that stays the same each time a photo comes back, so a
  frame that saves the pictures it shows keeps one copy per photo instead of
  one per showing (#4). Generated pictures and URL sources have none.
- **Black and white panels.** A frame that reports the display type `bw` (a
  7.5" UC8179 panel on a XIAO EE03/EE04 board driven in plain black and
  white) is dithered to black and white, with the grayscale preset and
  calibration of the other gray panels. Needs epaper-image-convert 0.1.25 or
  newer.
- **Nextcloud Memories as a photo source.** Enter your Nextcloud URL and
  sign in through Nextcloud's own login page (Login Flow v2; in a new tab,
  by QR code on a phone, or with a copied link in another browser): the
  server receives an app password of its own and never sees yours. Sync
  albums from the [Memories](https://memories.gallery/) app (owned and
  shared with you) or its All Photos, Favorites and On This Day views — the
  same picker, auto-sync, per-frame album selection and "most recent year
  only" option as Immich. Several Nextcloud servers or accounts can be
  added. A community-maintained source, contributed by @Whisprin (#70).

### Removed

- **The "Mirror the picture left to right" switch.** The firmware dropped
  its mirror setting: choosing the panel now handles one that scans the
  other way (firmware #161). The server no longer shows the switch or sends
  the setting, even to a frame whose older firmware still reports it.

### Fixed

- **Overlay icons in `make dev`** ([#71](https://github.com/aitjcize/esp32-photoframe-server/issues/71)).
  Icons such as the photo-date camera showed as their names, because the
  server only looked for the icon font at the Docker image's paths. A new
  optional `MATERIAL_SYMBOLS_FONT` environment variable names the font file,
  and `make dev` sets it and downloads the same font as the Docker image.
- The photo date of an Immich photo without an EXIF date (dated by its
  local time) could show the day before or after on a frame far from UTC.
  It is now shown as the local date it is. Applies to photos synced from
  now on.

## v1.21.0

### Added

- **Displays that dither on their own.** A frame that reports the display
  type `skip-dithering` gets full-color PNG images, tone-mapped but not
  quantized or dithered, from both scheduled fetches and "Push to frame", so
  a panel that always dithers in its own firmware (a Samsung EMDX, for
  example) doesn't dither the server's dithering a second time. The device
  settings hide the palette and dithering controls for it. Contributed by
  @knyghtryda (#67). The README describes what a non-ESP32 frame implements
  to use the server.
- **4-gray panels.** A frame that reports the display type `gc4` (the
  reTerminal E1001) is dithered to its four gray levels instead of sixteen.
  Needs epaper-image-convert 0.1.22 or newer.

### Changed

- **A frame's display type is kept current.** It is read again on each
  push, and from an optional `X-Display-Type` header on each image fetch,
  instead of only when the device is added or refreshed. Only known types
  (`spectra6`, `gc16`, `gc4`, `skip-dithering`) are stored.
- **A grayscale frame without saved processing settings gets the grayscale
  preset**, the frame's own default, instead of the color one.
- **Smoother dithering at the top and left edges** (epaper-image-convert
  0.1.24): flat, muted areas there no longer collapse into stripes of one
  ink.
- The README marks each photo source Official or Community.

### Fixed

- A wrong password on the login page showed no error the first time.
- The URL Proxy list failed to show when it was empty, and kept the last
  source after it was deleted.
- A Google Photos import showed the gallery as loaded before it finished,
  and a connection's photo count stayed stale until a reload after a sync.
- The add-source dialog reopened at the Google step after going to System
  to enter the Google client.

## v1.20.0

### Changed

- **Current AI image models.** OpenAI and Google have shut down every image
  model this server offered, so AI Generation failed. The choices are now
  GPT Image 2.6 Flare (the new default), 2.6 Sunburst and 2.5 Flare, and
  Nano Banana 2.1 (the new default), Gemini 3.1 Flash Lite Image and Gemini 3
  Pro Image. Devices set to a retired model move to the provider's default.
  OpenAI images are requested at medium quality, which the dithered panel
  can't tell from high at a lower cost.

### Security

- **A frame's access token now only fetches images and syncs config.** It
  used to work on the whole admin API, and a frame shows it to anyone who can
  read its settings, so anyone on the network could take over the server with
  it. It is now refused everywhere else. The web UI is unaffected.
- **Changing a frame token's bound device takes effect at once.** A token
  kept acting for the device it was issued for until it was replaced.
- **Tokens signed with the old built-in secret are no longer accepted.**
  Servers before v1.10.0 signed tokens with a hard-coded secret, and anyone
  could forge one to get into the server. If a frame set up before v1.10.0
  stops getting pictures (the server log names it), open it in Edit Device
  and press Save to give it a new token.
- **A stored password never follows a changed address.** Editing a
  Synology or Immich connection to point at another server now asks for its
  password or API key again, and changing a device's host clears its stored
  frame password until it is entered again (the dashboard asks once the
  frame refuses). Before, the stored secret was sent to whatever address the
  edit named. Renaming a frame whose host is its `.local` name changes the
  host too, so enter the frame password again with the rename.
- **Passwords and API keys stay out of error messages.** The Synology login
  is now POSTed instead of carrying the password (and 2FA code) in the URL,
  and the Gemini key goes in a header. A failed request -- a NAS that is
  offline, a certificate it doesn't trust -- used to quote that URL, so the
  password showed up in the Test result, sync status, the add-on log and a
  frame's last fetch error. Request errors now name the address without its
  query string, and so does an error status from the NAS.
- **The Telegram bot only takes photos from your chats.** Anyone who found
  the bot's username could add photos to the gallery and, with Push to
  Device on, show them on a frame. The first chat to write to the bot now
  claims it (so an existing bot keeps working for its owner); other chats
  are refused and told their chat ID, which can be added under **Allowed
  chats** in the gallery's Telegram settings. A chat can send up to 20
  photos an hour. A list that holds text but no chat ID refuses every chat,
  and the bot's push targets must be device IDs.
- **The served-image thumbnail could read files outside the data folder.**
  `/served-image-thumbnail/<id>` needed no login and built a file path from
  the id, so a crafted id read any `.jpg` the server could reach, gallery
  photos included. Only the ids the server hands out are accepted now, and
  the route takes the frame's token like `/image` does. Frames on firmware
  before v2.9.0 don't send it there and lose the thumbnail preview of what
  they show; update the firmware.
- **Limits on images and requests.** An image from a source (a URL source,
  Immich, Synology, an AI provider, an upload) over 64 MB or 100 megapixels
  is refused instead of decoded: a small file declaring huge dimensions made
  the server allocate gigabytes and get killed. Image downloads time out
  after 60 seconds instead of never, request bodies are capped at 100 MB,
  and a client must send its request headers within 10 seconds and the whole
  request within 5 minutes.
- **A frame can't ask for an enormous image.** The display size a frame
  reports is limited to 4096 pixels a side: a larger one made the server
  allocate for every pixel.
- **Push sends gallery images only.** The push endpoint also took a file
  path and sent whatever file on the server it named to the device, so a
  logged-in request could read any file (the database with its stored
  secrets, for one) through a host registered as a device. Nothing used it;
  it's gone.
- **Gallery and URL-source ids must be numbers.** A crafted id reached the
  database as SQL, so a logged-in request could delete every URL source at
  once.
- **Settings no longer hand out secrets.** The settings page loaded the
  server's token-signing key along with the Google client secret, the
  OpenAI and Gemini keys and the Telegram bot token, and the settings API
  would also overwrite the signing key. A stolen login could read the key
  and forge logins that outlast a password change. Secrets are now
  write-only: their fields show "(unchanged)" when one is stored, and a
  blank field keeps it. The signing key changes only through **Rotate
  secret**, and the settings API accepts only the settings the page saves.
  A stored secret can be removed with the button next to its field.
- **The add-on no longer has access to Home Assistant's configuration
  folder.** It mounted all of `/config` read-write only to move data out of
  it once, in v1.4.8 (February 2026). The mount and that migration are gone.
- **ImageMagick runs with a restrictive policy.** Uploads and Immich
  originals go through ImageMagick, which allowed every coder. Scripting,
  text-from-file, URL and PostScript/PDF coders are now off, and image size,
  memory and time are capped; the photo formats (JPEG, PNG, WebP, GIF,
  HEIC/HEIF/AVIF, TIFF, BMP) convert as before.

### Upgrading

- **From v1.4.7 or older:** update to v1.19.x first and start it once, so it
  moves your data out of `/config`; this release no longer does.

### Removed

- **Network and Home Assistant settings in Edit Device.** The NTP server,
  static IP, DNS override and Home Assistant URL are no longer offered: the
  frame now ignores them when the server sends them along with a picture, so
  a server (or anything posing as one) can't move a frame to another network
  or Home Assistant. Set them on the frame's own web interface, the app, or
  Home Assistant.

### Added

- **Mirror a frame's picture.** Edit Device → General → Advanced has a
  "Mirror the picture left to right" switch for a frame fitted with a panel
  that scans the other way from the one its board was built for, where text
  reads backwards (firmware #161). Shown only for firmware that has the
  setting.
- **Let a frame update its own firmware.** Edit Device → General → Advanced
  has an "Update firmware automatically" switch. When on, the frame installs
  a new published firmware release by itself when its once-a-day update
  check finds one. Off by default, and shown only for firmware that has the
  setting.

### Fixed

- **Show Photo Date works without Show Date in the Photo + Info Strip and
  Side Panel layouts.** The photo date was only drawn together with
  today's date, so with Show Date off it was missing (and the weather moved
  to the left), and with Photo Date as the only option the strip stayed
  empty. Full Photo + Overlay was not affected.
- **Saving a frame's server-side settings no longer waits on the frame.**
  Changing only what the server uses (image source, collage, layout,
  calendar, weather and so on) used to push the frame's settings anyway,
  and with the frame asleep the save hung until the push timed out. The
  frame is now contacted only when one of its own settings changed.

### Changed

- **"Advanced network settings" is now "Advanced".** The collapsed section
  under Edit Device → General holds the frame password and the mirror and
  firmware auto update switches as well as the network settings.
- **The photo date follows the frame's Date Format.** The overlay's photo
  date was always "Jan 02, 2006"; it now uses the format chosen under
  Overlay → Date Format (e.g. DD.MM.YYYY), which is offered whenever Show
  Date or Show Photo Date is on. With the default format, whose
  "Mon, Jan 02" has no year, the photo date keeps "Jan 02, 2006".

- **A frame never widens its own pool.** Whatever a frame currently draws
  from can no longer be deleted from under it: a connection a frame is
  bound to (or shows the calendar of, or draws albums from while on "Any
  … connection"), a gallery album a frame is limited to, a topic a frame
  is limited to, or an Immich or Synology album a frame is limited to
  (unticking it in the connection card). The dashboard says which frames use it and asks
  you to change their Image Source first; the API answers 409 with
  `code: "in_use"` and the frames. Before, deleting a connection moved
  its frames to every remaining connection of the provider, and deleting
  a gallery album moved its frames to the whole gallery.
- **Album selections are remembered per source and per connection.** A
  frame switched from Immich (with albums A and C ticked) to Synology and
  back finds A and C still ticked; the same across two Immich servers. The
  server serves only from the selection of the connection the frame is on.
  A selection for a source or connection the frame is not on does not hold
  up a deletion, and is cleared by it.

## v1.19.1

### Fixed

- **The Synology add dialog asks for a one-time code on every 2FA
  answer.** It appeared only for DSM's "OTP required" (403); a wrong code
  (404) or an account that must use 2FA (406) left the field hidden. All
  three now show it, with a message that says which.
- **A NAS that answers the login with HTTP 400** is reported with the
  usual cause, a URL scheme that does not match the port (http:// against
  the HTTPS port 5001), instead of a bare status code.

## v1.19.0

### Added

- **Several connections per provider.** Two Immich servers, two Synology
  NAS accounts, two Google accounts, or two Unsplash or Pexels API keys can
  now be connected at once. The provider tabs above the gallery are replaced
  by a **source picker**: a dropdown listing the built-in sources (Gallery,
  URL Proxy, AI Generation) and every connection, grouped by provider, with
  a **+** button that adds one. **+** asks which provider, then for a name
  and the credentials (or sends you to Google to sign in), verifies them and
  opens the new connection. Picking a connection shows its card first, with
  its credentials, album or topic selection, auto-sync schedule, photo count
  and Sync / Clear buttons, and its photos below; the pencil renames it, the
  bin deletes it together with its photos. The device dialog's **Image
  Source** is grouped the same way: the built-in sources, then each
  provider's connections by name, so a frame draws from one Immich server,
  one NAS account or one API key and its album picker lists that
  connection's albums. A provider with several connections also offers
  **Any … connection**, which draws from all of them with every
  connection's albums in the picker, prefixed with the connection name.
  Existing installs are migrated on first start: the old Immich and Synology
  settings become one connection each, named "Immich" and "Synology
  Photos", with their albums, photos and session carried over, the Google
  Photos token and imports become a "Google Photos" connection, and the
  Unsplash and Pexels keys become one connection each with their topics;
  nothing needs re-entering or re-authorising. A frame whose provider has
  one connection is bound to it; one whose provider has several keeps
  drawing from all of them until you pick one. API: devices carry
  `image_connection_id` (null = any connection of `source`), accepted by
  `PUT /api/devices/:id`, which rejects a connection of another source.

- **Albums inside the Gallery.** The local gallery (dashboard uploads and
  Telegram photos) can be split into albums: create and rename them under
  the gallery's photos, upload into the selected album, move a photo between
  albums with the folder button on its thumbnail, and limit a frame on the
  Gallery source to some albums in the device dialog, exactly like Immich
  albums. The Telegram bot can file what it receives under one album.
  Deleting an album keeps its photos unfiled unless you choose to delete
  them too. API: `POST /api/gallery/albums`, `PUT`/`DELETE
  /api/gallery/albums/:id` (`?photos=true` deletes the photos as well),
  `PUT /api/gallery/photos/:id/album`, an optional `album_id` form field on
  `POST /api/gallery/upload`, and the `telegram_album_id` setting; the
  albums are listed by `GET /api/albums?source=gallery` and bound per frame
  through the existing `/api/devices/:id/albums`.

- **Several Google Calendar accounts.** Calendar accounts are connections
  too: **Settings → Calendar** lists them, **Add Google account** signs
  another one in, and each frame picks the account and then the calendar in
  the device dialog. A frame without a chosen account uses the first
  connected one. The single calendar token of existing installs becomes one
  "Google Calendar" account on first start and every frame that showed a
  calendar is pointed at it, so nothing needs re-authorising. API:
  connections of source `google_calendar` (sign-in through
  `/api/connections/:id/google/login`, calendars from
  `/api/connections/:id/calendars`), a `calendar_connection_id` on devices;
  `/api/calendar/calendars` and `/api/auth/google-calendar/{login,logout}`
  are gone, as is `google_calendar_connected` in `GET /api/settings`.

### Changed

- **The Google OAuth client moved to Settings → System → Google.** It serves
  every Google Photos and Google Calendar account and is no longer mixed in
  with the photo sources.
- **An explicit "All" row in the per-frame album pickers.** The device
  dialog used to say "leave all unchecked to use every photo"; the album and
  topic lists for Gallery, Immich, Synology, Unsplash and Pexels now start
  with an **All … photos** row that is ticked while no album is picked, and
  the Gallery list is shown even before any album exists.
- **Provider credentials no longer leave the server.** The Immich API key,
  the Synology password and the Unsplash and Pexels keys used to be returned
  by `GET /api/settings` in plain text to the dashboard. They now live in the
  connections table, the `/api/connections` responses only say whether a
  secret is stored, and an update that sends an empty secret keeps the
  stored one.
- **Google sign-in is tied to the dashboard that started it.** The OAuth
  callback used to accept any authorisation code; it now only completes a
  sign-in this server began in the last 15 minutes, for the connection that
  began it.
- **API: `/api/immich/*`, `/api/synology/*`, `/api/unsplash/*`,
  `/api/pexels/*`, `/api/google/picker/*` and
  `/api/auth/google/{login,logout}` are replaced by `/api/connections`**
  (list, create, get, update, delete),
  `/api/connections/:id/{test,remote-albums,sync-albums,sync,sync-status,clear,count,logout}`,
  `/api/connections/:id/topics` (get and set an Unsplash or Pexels
  connection's topics) and, for Google connections,
  `/api/connections/:id/google/{login,picker/session,picker/poll/:s,picker/process/:s,picker/progress/:s}`.
  `GET /api/settings` no longer reports `google_connected`.
  `GET /api/albums` and `GET /api/gallery/photos` take a `connection_id`
  filter, albums carry `connection_id` and `connection_name`, and
  `DELETE /api/gallery/photos?connection_id=` clears one connection. The
  `immich_*`, `synology_*`, `unsplash_*` and `pexels_*` settings keys and
  the `google_auths` table are gone.

## v1.18.0

### Added

- **Low battery badge settings in the device dialog.** Firmware v2.20.0 can
  draw an empty-battery icon on the picture when the charge is at or below a
  threshold. The device dialog's Power tab gains the same toggle and 5–50 %
  threshold as the frame's own Settings page, and the values ride along with
  the rest of the device config. (esp32-photoframe#160)

## v1.17.3

### Fixed

- **The gallery's delete button was all but invisible.** It only appeared
  while the mouse hovered a 48 px corner of the thumbnail, and never on a touch
  screen. It now appears whenever the thumbnail is hovered or focused, stays
  visible on touch screens, and has an accessible label. The same fix landed
  in the frame's own web UI as esp32-photoframe#126; the server's copy of the
  gallery had never received it. (reported by @marvlabs)

## v1.17.2

### Fixed

- **Frames on the Dynamic or Vivid preset were still rendered with dynamic
  range compression.** The server passed `--compress-dynamic-range` to
  `epaper-image-convert` only when the setting was on and nothing otherwise,
  so the CLI's default preset (balanced, compression on) applied to the frame
  while the dashboard preview honoured the setting. Off now passes
  `--no-compress-dynamic-range`. (#64 by @manuel-schmied)

## v1.17.1

### Fixed

- **Syncing a frame stored by its `.local` name failed with `lookup fdb6:…: no
  such host`.** Inside Home Assistant the Supervisor's mDNS resolver now and
  then answers a `.local` name with only the frame's IPv6 addresses; the
  server took the first one and built a URL without brackets. The lookup is
  retried for an IPv4 address, a routable IPv6 answer is used bracketed, and a
  link-local-only answer is refused with a message that says to use the
  frame's IPv4 address.

## v1.17.0

### Added

- **Frames protected by a password.** The firmware can require a password
  on the frame's own HTTP API (esp32-photoframe #130). Enter it when
  adding the frame ("This frame requires a password") or later under Edit
  Device → Advanced network settings → Frame password; the server checks
  it against the frame before storing it and uses it for config sync,
  image pushes and Sync from Device. Write-only: the API only ever
  reports `http_password_set`. Requires the firmware release after
  v2.18.0; older firmware is detected and refused with a clear message.
- **Change or remove the frame's password from the dashboard.** "Password
  on the frame" sets a new password on the frame itself, signed in with
  the stored one, so the server keeps working after the change; "Turn off
  password on the frame" removes it. Update the Home Assistant
  integration and the mobile app afterwards.
- **"Password required" prompt.** When a frame starts refusing the
  server's password, its row gets a warning chip and the dashboard asks
  for the password — on load, from the chip, from the device dialog, and
  after a push, sync or config save the frame refused — then retries the
  action. "Not now" is remembered per device until the frame refuses
  again. The frame's 401 is reported as a 409 with code
  `frame_auth_required` (`push_result: "auth_required"` on a config
  save), never as a 401, which the dashboard treats as its own session
  expiring.
- **Time zone picker.** Edit Device → General offers a searchable list of
  464 IANA zones mapped to the POSIX TZ rule the frame's tzset() takes,
  "Use this browser's time zone", and an advanced field for a custom
  rule. The rule is loaded and saved verbatim: a DST rule set on the
  frame used to load as 0 and be written back as "UTC0" on the next Save,
  putting a rotation schedule hours off. (esp32-photoframe #128)
- **Synology albums shared with the account.** The album picker lists
  albums other DSM users shared with the login (badged "Shared"), browsed
  through the passphrase DSM issues for them. (#52; #63 by
  @aashishvanand)

### Changed

- **Synology listings are paged.** Album lists were capped at 100 and
  each album at 5,000 photos; both now page until DSM runs out (bounded
  at 10,000 albums and 100,000 photos per album, with a log line when a
  bound is hit). (#56, reported by @aashishvanand)
- **Another photo is tried when the picked one fails to load.** A photo
  deleted upstream, a NAS 404 or a corrupt file no longer fails the
  frame's image fetch with a 500: the failure is logged with the photo's
  id and up to three photos are tried per request, in collage mode too.
  (#61, reported by @aashishvanand)
- **Auto-sync follows the album picker.** Immich and Synology auto-sync
  gated on the legacy single-album settings and silently never ran for
  setups configured through the multi-album picker. Album rows now gate
  it, a picker change re-arms the scheduler, and an enabled-but-
  unconfigured source logs one warning instead of nothing. (#54)
- **Weather uses the location's time zone.** Open-Meteo is asked for
  `timezone=auto`, so the overlay's date and calendar day follow the
  device's latitude/longitude instead of rendering in UTC (the default
  "GMT" answer silently satisfied `time.LoadLocation`). Thanks @andysiu.
- **Docker images build on native runners** and pin the converter to the
  current npm release, so a new epaper-image-convert is picked up instead
  of a cached layer silently keeping the old one. The converter is now
  0.1.21, whose `--device-config` reads a frame's exported config.

### Fixed

- **Synology thumbnails 404 (endless spinner) on newer DSM items.**
  Thumbnails were requested with the item id but `type=unit`; DSM 7.4.1
  gives newer items a different unit id, so whole albums failed to show
  or push. Requested by item now; existing rows need no resync. (#59;
  #60 by @aashishvanand)
- **Shared Synology albums failed with DSM error 120 / 404.** The
  passphrase is sent instead of `album_id` (DSM rejects the pair), the
  listing uses `list_shared_with_me_album`, and owned albums shared out
  by link no longer carry their link passphrase into syncs — a stale one
  stored by an earlier build is cleared on the next sync. (#63 by
  @aashishvanand)
- **Immich "latest" memory year with only videos synced nothing.** The
  newest "on this day" lane that still has a servable image is used, so
  a video-only year falls back to an older one. (#48)
- **Weather humidity/icon fell back to midnight in half-hour zones.**
  With `timezone=auto` the current time lands on :30 in Asia/Kolkata and
  :45 in Pacific/Chatham; the hourly match now compares on the hour.
- A frame that accepts a connection but never answers could hold a
  device's lock for minutes during a password change; every request the
  change makes is now bounded to 10 s.

## v1.16.0

### Added

- **Battery column in the device list.** Frames report their charge with
  every image fetch (X-Battery-Percentage); Settings → Devices now shows
  the last reported level with a battery icon (red at 20% and below) and
  the report time on hover, in both the desktop table and the phone
  list. Frames that never fetch show a dash.
- **Firmware version column.** The Host column (already available via the
  Open Device button and the edit dialog) is replaced by the frame's last
  reported firmware version, so outdated frames stand out at a glance.

### Changed

- **epaper-image-convert 0.1.20.** Reverts 0.1.19's per-channel
  dynamic-range compression, which washed out midtone chroma by roughly
  7% and skewed hues toward cyan. Server-rendered photos are back to the
  vibrant CIELAB lightness-only compression.


## v1.15.0

### Added

- **Photo scale mode synced from the frame.** The fit/cover layout and the
  letterbox background color (white or black) are now device-owned
  processing settings, synced through the same channel as dithering and
  tone settings. The controls moved to Edit Device → Processing (first
  row, matching the device web app); saving pushes them to a reachable
  frame immediately and defers to the next fetch otherwise. Frames on
  older firmware keep working through the legacy per-device fields.
  Requires firmware v2.16.0 for device-side sync.

### Changed

- **epaper-image-convert 0.1.19.** Dynamic-range compression now remaps
  each channel in linear light onto the panel's measured range, so pure
  white and black letterboxes and backgrounds render clean — the ~1%
  red/yellow speckle CDR-enabled presets produced on white areas is gone.
  Server-side rendering now matches on-device processing exactly.
- **Overlay pushes honor the synced layout.** Gallery/Telegram pushes with
  an overlay render with the frame's synced scale mode instead of the
  legacy column, and dashboard edits can no longer be silently shadowed
  by a stale value from the frame during a pending sync.

### Fixed

- **Dashboard no longer serves a stale UI after updates.** index.html is
  served with no-cache (hashed assets stay immutable), so the browser
  picks up a new release without a hard refresh — previously the old
  bundle could survive for hours behind HA ingress.
- **Add-on image builds work again.** The Material Symbols font is fetched
  from the Google Fonts API instead of GitHub raw downloads, which had
  started rejecting anonymous requests.


## v1.14.0

### Added

- **Advanced network settings in the device config.** Edit Device → General
  now groups the NTP server into a collapsed "Advanced network settings"
  panel and adds static IP (mode/address/netmask/gateway) and DNS override
  fields, matching firmware v2.15.0's static IP support. The new fields
  render — and are sent to the device — only when the device's firmware
  reports the capability, so devices on older firmware look and behave
  exactly as before.
- **Randomized topic sync for Unsplash and Pexels.** Topic syncs always
  fetched the same top-100 search results, so a topic album never changed
  after the first sync. A new per-source "Randomize results" option (off by
  default) samples random pages from the first 1000 results — page 1 is
  always included to anchor the most relevant photos — so each sync rotates
  a different set into the album.
- **Server version in the webapp footer.** The running version (from the
  release tag; "dev" for local builds) is shown in a footer and exposed on
  the public `/api/status` health endpoint, so users on the `latest` image
  tag can see which version they're running. (#6)

## v1.12.0

### Added

- **Open-device button in the device list.** Each device row in Settings → Devices now has an open-in-new-tab button that opens the photoframe's own web UI.
- **Fit-mode background color.** New per-device "Fit Background Color" setting (Edit Device → General → Display Settings, shown when the display mode is Fit). Letterboxed photos fill the panel margins with the chosen palette color (white, black, red, green, blue, or yellow) instead of always white.

### Fixed

- **The fit/cover display mode was ignored unless an overlay was enabled.** With overlays and collage off, photos went to `epaper-image-convert` without `--scale-mode`, so a frame set to Fit was still cropped as Cover. The device's mode is now always passed to the CLI.
- **Unchecking a synced album (Immich/Synology) now actually removes its photos.** Previously the album's images stayed in the gallery and kept rotating onto devices until a manual Clear. Deselecting an album — or resyncing after one was disabled through any path — now removes its photos, unless they also belong to a still-enabled album; re-checking the album re-imports them on the next sync. Cached thumbnails of deleted photos are also garbage-collected from disk, including files leaked by earlier versions.
- **An expired Synology session no longer wedges the Connect flow.** When the NAS session expired (e.g. after a reboot), every gallery thumbnail request retried a full login serially under a lock, so pressing Connect appeared stuck for minutes. Auth-expired requests now share a single re-login, failed logins back off for 30 seconds (background requests fail fast instead of retrying), and the explicit Connect button always goes straight through.
- **HTTP 500s now include their error message in the server access log.** Error responses were logged with an empty `"error":""` field, hiding the cause of failures like the above.

## v1.11.4

### Fixed

- **Current Image thumbnail broke behind an https reverse proxy.** The `X-Thumbnail-URL` header hardcoded `http://`, so devices behind a TLS-terminating proxy (e.g. Caddy) got a URL they couldn't download, leaving a broken Current Image in Home Assistant. The URL now uses the "Server URL for devices" setting when configured, otherwise derives the scheme from the request (honoring `X-Forwarded-Proto`). (#41)

## v1.11.3

### Fixed

- **Random photo selection now respects the device orientation** for DB-backed sources (Immich, Synology, gallery, Google Photos). Previously the normal (non-collage) flow ignored orientation, so a portrait frame could be served landscape photos even when portrait ones were available. It now prefers matching-orientation photos, falling back to any orientation only when none match (`auto`/no-EXIF photos still match either). (#40)

## v1.11.2

### Fixed

- **Photo overlays (date / weather / calendar) failed to render**, returning a 500 with `libLLVM.so.19.1` errors from headless Chrome. An earlier image-size cleanup deleted `libLLVM`, which Alpine 3.21's updated `mesa-gallium` (24.2.8) now hard-requires via `libgallium` — so freshly built images broke Chromium on both amd64 and arm64. Restored the removed libraries. (#39)

## v1.11.1

### Fixed

- **Synology:** manually pushing a selected photo failed with a 404 on libraries synced after the `external_id` migration — the push still used the legacy per-source id (0 for new rows). It now resolves the photo the same way the slideshow does. (#37)
- **Topic sources (Unsplash, Pexels):** manually pushing a selected photo failed with "image file not found on server" — those photos are remote URLs rather than local files, and are now downloaded before pushing.

## v1.11.0

### Added

- **Two-way config sync.** Settings changed on the device itself now propagate back to the server. The device advertises a config timestamp on each image fetch; when it's newer than the server's copy, the server asks the device to stay awake briefly (`X-Post-Rotate-Wait-Sec`) and pulls the updated config. Previously the sync was push-only (server → device), so on-device edits were silently ignored. Requires firmware v2.11.0+.

## v1.10.0

### Added

- **Cron-based rotation schedule builder.** The device auto-rotate schedule is now edited as repeating intervals, specific times, and day-of-week selection, compiled to simplified 3-field cron rules (`minute hour day-of-week`) — replacing the single rotation interval. A unit-test suite covers the cron parser, next-run preview, and rule compilation.

### Changed

- Pre-cron firmware is detected automatically and gets a simplified interval-only editor over the legacy API, so schedule edits can't be silently lost or leave the server showing a schedule the device isn't running.
- The Sleep schedule (quiet hours) is shown only for pre-cron firmware; cron firmware bounds its active hours in the rules instead (e.g. `0 7-23/2 *`, or two rules for overnight coverage).

### Fixed

- Immich: support the v3 album API that drops inline assets.

## v1.9.2

### Fixed
- **Referential integrity is now enforced by the database.** The junction/child tables (album memberships, device↔album/URL mappings, generative state, device history) had no foreign keys, so deleting a photo, album, device, or URL source relied on hand-written cleanup in every code path — and a missed path left orphaned rows behind (a real one was found in production). These now carry `ON DELETE CASCADE` (and `SET NULL` for device-history image references, so the served-history log survives a photo deletion), and the migration purges any pre-existing orphans.
- Startup now runs `VACUUM` once after a migration that rebuilds tables, reclaiming freed space.

## v1.9.1

### Fixed
- **Synced photos no longer vanish after a server restart.** On startup every source auto-synced at once, and their concurrent SQLite writes collided on the single-writer lock (`database is locked`). A source whose import lost that race imported nothing — and because sync cleared the gallery *before* re-importing, it was left empty. Most visible on Unsplash, whose single topic album meant one lost race wiped everything. Two fixes: database access is now serialized so the lock contention can't happen, and sync is non-destructive so a failed import can never wipe existing photos.
- Image dedup for Immich/Synology/Unsplash/Pexels is now enforced by a unique `(source, external_id)` constraint, not just application logic.

## v1.9.0

### Added
- **GC16 grayscale panel support.** Full processing + Floyd-Steinberg dithering pipeline for 16-level grayscale e-paper (IT8951 / reTerminal E1003), with per-device black/white-luminance and gamma calibration.
- **Unsplash & Pexels sources.** Turn any topic (e.g. `black and white`, `landscape`) into a synced album of free stock photography — ideal for a themed or grayscale art frame. Add your free API key, add topics, and each topic becomes an album you can assign to a frame.

### Changed
- **Devices only ever serve their assigned source.** A device is served solely the source configured for it on the server; the `/image/<source>` path can no longer point a device at a source it isn't assigned to (a device with no source set returns an error until it's configured under Settings → Devices).

### Fixed
- **Synology orientation.** Photos Synology returns without dimensions are no longer mislabeled as landscape — the server decodes a thumbnail to recover the true orientation, so portrait photos stop landing in landscape collage slots.
- Gallery thumbnails for Immich/Synology and the new URL-based sources.

## v1.8.2

### Changed
- **Unified Sources view.** The per-source settings are merged into the gallery: one tab per source (Gallery, Immich, Synology, Google, URL Proxy, AI Generation), each showing its gallery on top and that source's settings directly below. The separate "Data Sources" tab is gone; Devices + System remain as their own tabs.
- **Less clicking to set up a source.** Connecting Immich/Synology now auto-loads the album list (no separate "Refresh albums" step), and the gallery refreshes immediately after you clear photos.
- **Consistent connection controls.** Telegram and Synology now show a **Disconnect** button once configured (matching Immich/Google), and the gallery's Telegram/push-to-device settings save automatically (no "Update Settings" button).
- **Tab/label tidy-up.** "Google Photos" → "Google", Synology now sits before Google, the redundant "N photos synced" lines and the gallery info banner were removed, and the album-list border now matches the search field.

### Fixed
- Login form exposes proper `name`/`id`/autocomplete attributes so password managers (e.g. 1Password) reliably detect it. Note: iOS Safari still restricts autofill to HTTPS origins, so use an HTTPS URL (Tailscale/Nabu Casa/reverse proxy) on mobile.

## v1.8.1

### Security
- **JWT signing secret hardening.** The secret is now resolved as `JWT_SECRET` env var → a persisted `jwt_secret` setting → a freshly generated random secret (persisted), so a fresh install is secure with no configuration instead of falling back to a hard-coded default that made tokens forgeable. Existing installs migrate gracefully: device tokens issued under the old default keep working (frames stay online), but admin/session tokens do **not** validate under the legacy secret — a forged admin token can't be honored. Re-login once after upgrading.
- **Manual secret rotation.** A new **Regenerate** button (Settings → System) fully rotates the signing secret for users who want it — this signs you out and invalidates every device token, so each frame needs a new token generated and applied.

### Changed
- Internal code-quality pass: re-enabled TypeScript type-checking (`vue-tsc`) and enforced it in the build/CI/Docker pipeline; extracted reusable `<AlbumPicker>`, `useSnackbar()`, `getApiError()`, and a `SecurityTab` component out of the large Settings view; unified all backend handler error responses behind one helper.
- Added test coverage for the migration chain and the auth/token lifecycle (including the secret-rotation and legacy-fallback paths), and bumped CI actions to current versions.

## v1.8.0

### Added
- **Multi-album sync** for Immich and Synology: pick several albums per source and assign different album sets per device. Albums are now first-class entities (real albums plus Immich `all`/`favorites`/`memories` virtual albums), the gallery is grouped by album, and each album shows a live photo count.
- **Album picker UX**: type-to-filter search, alphabetical sorting, and checked albums grouped at the top for quick review/unchecking.
- **Configurable device-facing server URL** in Settings, so frames fetch images from the correct host in Tailscale / reverse-proxy setups instead of an auto-detected hostname.
- **Background sync with live feedback**: a sync-status endpoint drives an in-progress indicator and auto-refreshes the gallery as photos import, and the gallery tab is restored after a page refresh (hash routing).
- **Mobile-friendly Settings**: no more horizontal scrolling/accidental tab swipes on phones; the device dialog, device list, token list, and gallery header all adapt to small screens.

### Changed
- **Unified `/image` endpoint**: the photo source is resolved server-side from the requesting device (its token) instead of the URL path. The old `/image/:source` paths still work for back-compat, and per-source image URLs were removed from the UI.
- **Album selection now persists immediately**; syncing is manual (a Sync button) or prompted when you leave the tab — no more accidental resyncs on every checkbox toggle.
- Sync runs in the **background** (no more hung spinners), and "General" + "Security" were merged into a single **System** tab.
- Google Photos "Clear All Photos" now matches the Immich/Synology layout.
- **Smaller Docker image** (~1.83 GB → ~1.14 GB) by dropping the unused Mesa/LLVM GL stack and other runtime cruft.
- Internal cleanups: shared source-parameterized sync helpers, a unified Immich/Synology sync handler, and live album counts via a single query.

### Fixed
- **Per-device source isolation**: a configured frame can no longer be served a different source/album via a URL-path override — it always gets the source it's configured for.
- **Album import is now transactional and batched**, eliminating an N+1 per asset and preventing half-synced album state if an import fails midway.
- Deleting a device no longer 500s (it referenced a table that never existed) and now cleans up the device's child rows in one transaction.
- Album chips show live counts, emptied albums are hidden in the gallery, and a refresh no longer shows one tab's photos under another tab.
- The device API token is auto-provisioned for the bare `/image` URL again.

### Security
- **Token-only device identification**: the spoofable `X-Hostname` and client-IP fallbacks were removed; a device is identified solely by its token.
- Auth tokens are redacted from request logs, JWT validation is restricted to HS256, and the server warns when `JWT_SECRET` is unset.

## v1.7.8

### Added
- Immich `memories` sync gained a **Memory Years** option (`immich_memory_mode`): `all` (default — shuffle across every "on this day" lane from all past years) or `latest` (only the most recent year's lane, for a focused "last year on this day" experience). The selector appears in Settings only when Sync Mode is `memories`. Refs #32

### Changed
- The gallery preview at the top of Settings now refreshes automatically after an Immich or Synology sync, so freshly synced photos appear without a manual page reload

## v1.7.7

### Fixed
- Immich `memories` sync mode returned a random/unfiltered mix of photos instead of true "on this day" assets. `GetMemoryAssets()` called `/api/memories` with no query parameters, so Immich returned every persisted memory lane rather than the ones relevant to today. The request is now scoped with `for=<today, UTC>` and `type=on_this_day`. Closes #32

## v1.7.6

### Added
- Immich sync gained per-server **Sync Mode** in Settings: `album` (default, existing behavior), `all` (entire library via `/api/search/metadata`), `favorites` (Immich Favorites), and `memories` ("on this day" assets via `/api/memories`). The album picker only renders when mode is `album`. Closes #32
- Home Assistant add-on store now ships an `icon.png` (128×128 tile) and `logo.png` (250×100 banner) rendered from the firmware project's icon, so the add-on shares the brand mark with the rest of the ecosystem

### Changed
- Image source dispatch refactored into a flat plugin registry (`internal/imagesource.Source` + `Registry`). Each of the eight sources (`ai_generation`, `fractal`, `dla`, `gallery`, `immich`, `synology_photos`, `google_photos`, `url_proxy`) is now its own ~30-line plugin file owning one source name; the handler does a single `registry.Fetch` with zero per-source branching. The four library-backed sources share `RunDBPhotoFlow` (exclusion-aware pick + smart collage + photo-date lookup) parameterized by per-source pick/load callbacks. Adding a new source is now one file plus one `main.go` registration. `handler/image.go` shrinks ~365 lines. Fractal and DLA generative algorithms ported from the standalone `fractalgen` and `dla` CLIs (contributor: Christopher Rowley)

### Fixed
- Gallery uploads from iPhone (and any source that writes EXIF `Orientation` instead of rotating pixels) showed up sideways on the device and in the gallery. Uploads and Google Photos sync now run `magick -auto-orient` to bake the orientation into the pixel grid and reset the tag to 1. Telegram, Immich, and Synology paths were already covered
- Smart collage on a portrait device paired a landscape first photo with a portrait (not landscape) second photo, which `DrawCover` then cropped to a wide strip — and symmetrically on landscape devices. The second-photo query now targets the slot's shape (opposite of the device) instead of the device's own orientation

## v1.7.5

### Fixed
- Gallery delete failed with HTTP 500 ("database is locked") and 26-30s latency under concurrent image fetches. SQLite is now opened in WAL mode with a 30s busy_timeout (`_journal_mode=WAL&_busy_timeout=30000&_synchronous=NORMAL`), so the per-fetch `device_history` writer no longer starves user-facing writes. The per-fetch insert + prune is also wrapped in a single transaction so the writer holds the lock once instead of three times
- Gallery `DeletePhoto` / `DeletePhotos` now drop the DB row before removing the file, so a timed-out delete can no longer leave a row pointing at a missing file. Thumbnail handler returns 404 instead of 500 when the source file is gone
- Immich users got a Synology-flavored empty-state message; each source now has its own copy that points at the correct Data Sources tab

### Changed
- Gallery card and delete UI restyled to match the device webapp: outlined cards with hover lift/shadow, photos shown at native aspect ratio inside square cards (`contain` + grey letterbox), `mdi-delete` trash-icon affordance revealed on top-right corner hover, inline delete dialogs with thumbnail preview and a destructive Delete button
- Both per-photo and "Delete All" actions now require confirmation
- Gallery shows 6 photos per row at large viewports (down from 8)

## v1.7.4

### Added
- Standalone server-side gallery: photos uploaded from the web UI or sent to the Telegram bot are stored under `data/photos/gallery/` and tracked in the images table. Telegram is now an upload path into the gallery rather than a separate source; push-to-device on bot upload still works when enabled. Migration `000022` rewrites any existing `images.source` / `settings.image_source` rows from `telegram` to `gallery`

### Changed
- Update AI model list: drop deprecated DALL-E entries, add Gemini 3.1 Flash
- Split server-owned device fields from hardware-derived ones in the device model

### Fixed
- Renderer: emit CSS `contain` for fit display mode so cropped images render correctly

### Performance
- Rewrite `device_histories` prune as a range delete so it stays O(log n) once a device's history grows past a few hundred rows

### Build
- Bump Alpine base image to 3.21 for newer libheif

## v1.7.3

### Fixed
- Device image URL is now built against the add-on port (default `9607`, configurable via `VITE_ADDON_PORT`) instead of `window.location.origin`, so the URL works when the webapp is served through Home Assistant ingress (`:8123`) but the ESP32 reaches the server directly

### Performance
- Index the hot-path GORM queries that were doing sequential scans: `api_keys(user_id)` and `(user_id, device_id)` (token lookups on every device config save), `devices(host)` (LAN fallback identification on every image fetch), and `images(source)` / `(source, synology_photo_id)` / `(source, immich_asset_id)` (per-photo dedup during Synology and Immich sync)

## v1.7.1

### Added
- Walnut photo-frame icon, used as both the favicon and a 32×32 prepend in the app-bar so the title bar reads as a branded header

### Changed
- New warm amber color palette: primary `#ce9160`, with matched-saturation error / info / success / warning (`#982f2f`, `#2f6398`, `#2f9852`, `#987e2f`)

### Fixed
- Image fetch failures propagate as errors instead of falling back to a picsum placeholder

## v1.7.0

### Added
- Remote device configuration: manage device settings from the server. The device dialog is now a tabbed UI matching the device webapp (General, Auto Rotate, Processing, Palette, Home Assistant), fetches live config from the device, and pushes changes back on Save with an offline fallback message.
- Display orientation dropdown shows resolution (e.g., "Portrait 480×800")

### Changed
- Display mode "contain" renamed to "fit" for consistency
- Image orientation detection unified across sources; orientation is passed to the CLI for device-aware processing
- Bind flow simplified: image URL and token generated on Save (no separate Bind button)

### Performance
- Cache resolved IP on photoframe client and reuse clients across fetches
- Use dns-sd for fast mDNS resolution on macOS
- Composite index on `device_histories(device_id, served_at)`
- Prune device_histories to 50 entries, remove unnecessary COUNT query

### Fixed
- Increase HTTP client timeout to 120s for image push operations
- Reuse existing device token instead of revoking and regenerating when re-binding
- Return 404 instead of 500 when no URL proxy sources are configured
- Use `--ignore-scripts` for frontend npm install to skip canvas native build

## v1.6.1

### Added
- EPDGZ format: serve compressed 4-bit-per-pixel images by default, saving bandwidth and enabling instant display rendering on the device. Automatically falls back to PNG for firmware older than v2.6.2.
- Internet operation: bind device tokens to specific device IDs for reliable identification over the internet without hostname/IP matching
- Auto-sync scheduler for Immich and Synology photo sources with configurable intervals
- Dev Container configuration for streamlined local development

### Fixed
- Synology: automatically re-login when session expires using saved device token (bypasses 2FA on trusted devices)
- Synology auto-sync UI: fix indentation in settings panel
- Device push: return 503 error when device is unreachable instead of misleading "queued" response
- Token management: add missing PUT endpoint for updating device binding on tokens
- Token backfill: skip ambiguous matches when multiple devices share the same name

## v1.6.0

### Added
- Overlay: display photo creation date from Immich EXIF metadata and Synology timestamps
- Overlay: new per-device "Show Photo Date" toggle in device settings

### Fixed
- Docker: pin Alpine to 3.20 to fix canvas native module build failure with GCC 15
- Docker: fix Go toolchain version mismatch in builder stage
- Immich: fix photo orientation for portrait photos with EXIF rotation (orientations 5-8)
- Increase HTTP client timeout to 120s for slow e-ink display updates
- Restore authentication to image serving endpoint
- Add IPv6 link-local fallback to mDNS transport

## v1.5.6

### Added
- Loading spinner for device list and gallery source switching

### Fixed
- Immich: fix concurrent image request failures by adding preview API fallback
- Immich: fix connection failures with .local mDNS hostnames resolving to link-local IPv6
- Immich: fix data race on shared client during concurrent requests
- Immich: fix source binding for device configuration
- Immich: include response body in error messages for better debugging
- Synology: fix .local mDNS IPv6 link-local connection issues
- Parallelize initialization fetches for faster startup

## v1.5.4

### Added
- Immich: gallery tabs now default to Immich, reordered as Immich → Google Photos → Synology

### Fixed
- Synology: personal album thumbnails no longer return 404

## v1.5.3

### Added
- Google Calendar integration: display today's events as an overlay on the frame
- Calendar: show at least 1 event entry on small screens

## v1.5.2

### Fixed
- Synology: empty orientation field no longer causes layout issues
- Collage: fix potential duplicate photo in collage

## v1.5.0

### Added
- AI Generation: support for Gen AI image rotation
- Overlay: scale fonts and UI elements based on image size

## v1.4.9

### Fixed
- Fix port binding and configuration propagation when running as HA add-on
- Fix auto-binding URL port detection for add-on environment

## v1.4.8

### Changed
- Build Docker images for both x86 and amd64 in CI
- Switch from prebuilt Docker image to local builds
- Fix ingress API base URL for HA add-on
- Fix data location migration to `/data`
- Migrate persistent data to `/data` directory for HA add-on compatibility

## v1.4.6 / v1.4.5

### Added
- Login session management
- Allow HA add-on to appear in the HA side panel
- Admin username and password can now be changed
- Auto-binding: frames are automatically bound to a data source on first connection
- Device binding: manually bind devices to specific data sources
- URL proxy data source support

### Fixed
- Prevent the same image from being served repeatedly

## v1.4.1

### Added
- Multi-device support with per-device resolution settings
- Push image directly from server to a specific frame
- Smart collage: automatically create side-by-side collages when photo orientation mismatches screen

## v1.3.3

### Added
- Push image from server to frame

### Fixed
- Remove stale device last-seen records
- Show an error when the target device is not reachable during push

## v1.3.1

### Fixed
- Fix npm package installation in Docker build

## v1.3.0

### Changed
- Updated UI style to match new firmware web app
- Switched image processing to the `epaper-image-convert` package

## v1.2.1

### Fixed
- Fix clipboard copy for image URL

## v1.2.0

### Added
- Authentication: login with username and password required to access the UI and API

### Fixed
- Set correct `Content-Length` header on image serving endpoint

## v1.1.2

### Added
- Display the image serving endpoint URL in the UI

### Fixed
- Various bug fixes

## v1.1.1

### Fixed
- Fix OAuth redirect URL for Google Photos
- Telegram: push received photo to frame when device is reachable

## v1.1.0

### Added
- Synology DSM Photos integration
- Google Photos and Synology integrations can now be used side by side

## v1.0.2

### Changed
- Improved overlay rendering styles

## v1.0.1

### Fixed
- Fix OAuth redirect URL for Google Photos authentication
