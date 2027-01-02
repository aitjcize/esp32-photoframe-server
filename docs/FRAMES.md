# Managing frames

More on the frames in the [ESP32 PhotoFrame Server](../README.md)'s dashboard.

- [Frame password](#frame-password)
- [Wake a sleeping frame over Bluetooth](#wake-a-sleeping-frame-over-bluetooth)
- [Frames away from home](#frames-away-from-home)
- [Time zone](#time-zone)
- [Firmware release channel](#firmware-release-channel)

## Frame password

A frame can require a password on its own web interface and API (firmware newer than v2.18.0; set in the frame's **Network** settings). The server needs that password to reach the frame:

- **Adding a protected frame**: in **Add frame**, tick **This frame requires a password** and enter it next to the host. Without it the frame can't be read, and the device is added with placeholder settings until you supply the password.
- **Recording a password the frame already has**: the frame's settings → **Network** → **Frame password**. Saving it only tells the server what the frame has; **Forget password** drops it again.
- **Changing it from the dashboard**: under **Password protection**, **Set a password** / **Change password** signs in to the frame with the stored password, sets the new one (typed twice), and stores it; **Turn off password** removes it. If the frame doesn't accept the change, nothing changes on either side. Give the new password to the Home Assistant integration and the mobile app too.

When a frame starts refusing the server's password — it was turned on or changed from the frame itself — the frame shows a **Password required** button and the dashboard asks for the password. Enter it (or choose **Not now**) and syncing and pushing resume; until then, settings saved in the dashboard reach the frame only with its next image fetch.

## Show a photo right away

**Show on a frame** in the gallery, and a photo sent to the Telegram bot, put
that photo on a frame until its next picture. On a frame that shows a page it
takes the place of the page's photo, the largest if there are several, and the
rest of the page stays around it. A page without a photo makes way for it.

## Wake a sleeping frame over Bluetooth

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

### Through Home Assistant's Bluetooth proxies

With Home Assistant, the server can also wake frames near one of its Bluetooth
adapters or ESPHome Bluetooth proxies (with active connections enabled). It
asks Home Assistant first and uses its own adapter if none of them reaches the
frame. Home Assistant needs the
[ESP32 PhotoFrame integration](https://github.com/aitjcize/ha-esp32-photoframe),
later than v2.15.0, with at least one frame added.

The server has to be [connected to Home Assistant](HOME_ASSISTANT.md), which
it is by itself as an add-on. **Settings** → **General** → **Home Assistant**
tells whether it can wake frames (**Save and check**, or **Check connection**
in the add-on).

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

## Frames away from home

When the companion app can reach this server but not the frame itself, for example over a VPN such as Tailscale that only the server is on, it reaches the frame through the server. On the frame's own network the app talks to the frame directly. Nothing needs setting up: sign in to the server in the app, and add the frame here with an address the server can reach and, if it has one, its password.

The app calls `/api/devices/:id/frame/api/...` with a login session. The server passes the request on to the frame's own `/api/...` with the password stored for it, and its answer back. A frame's access token can't be used for this.

## Time zone

The frame keeps its clock with a POSIX TZ rule, so a zone with daylight-saving time stays right all year, and the rotation schedule runs in that zone. In the frame's settings → **General**, pick the zone by name from the **Time zone** list (IANA names such as `Europe/Berlin`; the POSIX rule the frame will get is shown beneath), or click **Use this browser's time zone**. For a rule the list can't name, click the pencil in the field (**Edit the POSIX TZ rule**) and type any rule the frame's `tzset()` accepts, e.g. `EST5EDT,M3.2.0,M11.1.0` (fixed offsets count hours west: `UTC-8` is UTC+8).

## Firmware release channel

On supported frames, open the frame in the **Frames** tab → **Firmware** and choose **Stable** or **Dev**. Dev follows the web flasher’s development builds and may be unstable. Automatic updates follow the selected channel. To return from a Dev build to Stable, select Stable and use **Check** and **Install** in the frame’s web interface. Selecting a channel sends a separate request right away, even if you later close the dialog without saving other settings.

If the frame is asleep or busy, the server keeps the request across restarts. It retries when the frame asks for an image. Choose **Retry now** while the frame is awake or **Cancel change** to discard a queued request. The server must be able to reach the frame’s saved address and authenticate to its HTTP API. Frames that can only make outbound connections can still switch channels in their own web interface.
