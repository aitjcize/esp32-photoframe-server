# Using the server with other frames and displays

The server isn't tied to the ESP32 PhotoFrame firmware: any display that speaks the frame's HTTP API can use it as its image server, and get the photo sources, overlays and image processing without implementing any of them. For example, [@knyghtryda](https://github.com/knyghtryda) runs a 32" Samsung EMDX e-paper display (EM32DX, Spectra 6) from this server through a bridge that presents it as an ESP32 PhotoFrame ([#67](https://github.com/aitjcize/esp32-photoframe-server/pull/67)).

What such a frame (or bridge) implements:

- **`GET /api/system-info`** on the frame, answering JSON with at least `width`, `height` and `display_type` (and `device_name`, `board_name`, `version`, and a `device_id` string that never changes, if it has them, and `image_accept`: the formats it takes for "Push to frame", in `Accept` form). The server reads it when the device is added, refreshed, or pushed to.
- **Fetching images**: `GET /image` on the server with `Authorization: Bearer <token>` (the device's token from **Settings → Security**). Optional request headers: `X-Display-Width`, `X-Display-Height` and `X-Display-Orientation` (`landscape`/`portrait`) to size the image, `X-Display-Type` to report the display type with each fetch, `X-Firmware-Version`, and `Accept` to pick the format: `image/png`, or `application/x-epdgz` for the frame's compressed panel format (the higher `q` wins, epdgz on a tie). Without either in `Accept`, the response is PNG unless the frame reports firmware later than 2.6.1. The response's `Content-Type` names the format sent; a `skip-dithering` display always gets PNG. `X-Thumbnail-URL` points at a JPEG preview. `X-Image-Id` (optional, 16 hex digits) names the library photo shown, the same each time that photo comes back; it is absent for generated pictures and URL sources. A frame that keeps copies of what it shows can use it to replace a repeat instead of saving another.
- **Reporting its status** (optional): `POST /api/frame-status`, with the same token or else with the `device_id` of its `/api/system-info`: `{"state": "online"}` when the frame starts and every 5 minutes while it is up, `{"state": "offline"}` before it sleeps, both optionally with `firmware_version` and `battery_level` (0–100). The server and the app then show whether it is online; without reports the server only shows when it last fetched a picture. A frame with a `status_url` in its `/api/config` gets this address with its settings.
- **"Push to frame"** (optional): the server POSTs a multipart upload to `/api/display-image` on the frame, with the image in the `image` field and a JPEG thumbnail.

`display_type` picks what the server sends:

| `display_type` | Served |
| --- | --- |
| `spectra6` (or none) | Dithered to the 6 Spectra inks |
| `bwry` | Dithered to black, white, red and yellow |
| `gc16` / `gc4` | Dithered to 16 / 4 gray levels |
| `bw` | Dithered to black and white |
| `skip-dithering` | Full-color PNG, tone-mapped (exposure, saturation, contrast) but not dithered, for a display that quantizes and dithers on its own and would otherwise do it a second time |

## Image endpoints

- **`GET /image`**: The endpoint frames use. The device is identified by its bearer token and served its **server-assigned source** (cropped and dithered for its panel). Configure the source in the frame's settings (**Frames** tab); a device with no source assigned gets an error.
- **`GET /image/<source>`**: A legacy URL form still routed for older firmware — the `<source>` is **ignored**. A device is only ever served the source assigned to it in the server, never one it isn't assigned.

All image endpoints require authentication via Bearer token:

```
Authorization: Bearer <your-device-token>
```
