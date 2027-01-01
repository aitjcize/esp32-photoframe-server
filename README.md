<h1 align="center">
  <img src="https://raw.githubusercontent.com/aitjcize/esp32-photoframe-server/main/icon.png" alt="" width="96"><br>
  ESP32 PhotoFrame Server
</h1>

<p align="center">
  <strong>Your photo library, on the e-paper frames around your home.</strong>
</p>

<p align="center">
  <a href="https://github.com/aitjcize/esp32-photoframe-server/tags"><img src="https://img.shields.io/github/v/tag/aitjcize/esp32-photoframe-server?label=version" alt="Latest version"></a>
  <a href="https://github.com/aitjcize/esp32-photoframe-server/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/aitjcize/esp32-photoframe-server/ci.yml?branch=main&label=build" alt="Build status"></a>
  <a href="https://hub.docker.com/r/aitjcize/esp32-photoframe-server"><img src="https://img.shields.io/docker/pulls/aitjcize/esp32-photoframe-server" alt="Docker pulls"></a>
</p>

<p align="center">
  <a href="https://github.com/aitjcize/esp32-photoframe"><strong>Main project</strong></a> ·
  <a href="https://aitjcize.github.io/esp32-photoframe/"><strong>Website</strong></a> ·
  <a href="https://github.com/aitjcize/esp32-photoframe-app"><strong>App</strong></a> ·
  <a href="https://github.com/aitjcize/ha-esp32-photoframe"><strong>Home Assistant</strong></a>
</p>

---

This is the optional companion server of [ESP32 PhotoFrame](https://github.com/aitjcize/esp32-photoframe), the open firmware for color e-paper photo frames. You run it at home, connect it to where your photos already are, and choose what each frame shows and when. The server picks a photo, crops it to fit, adds the date or the weather if you like, and prepares it for the frame's few ink colors. The frame only wakes up, fetches it and goes back to sleep, so its battery lasts.

![Six frames in the dashboard, each with the picture it shows](https://raw.githubusercontent.com/aitjcize/esp32-photoframe-server/main/docs/images/frames.jpg)

## What it does

- **Brings your photos together.** Google Photos, Immich, Synology Photos, Nextcloud and more, several accounts of each if you have them.
- **Gives every frame its own plan.** Family albums in the morning and art in the evening: each schedule has its own source and albums.
- **Fits the picture to the frame.** It crops to the frame's shape without cutting off faces, and can put two photos side by side when one would leave half the frame empty.
- **Adds what you want to see.** Pages put today's date, when the photo was taken, the weather and your calendar over the picture or beside it. Any frame can use a page, each with its own photos, place and calendar.
- **Shows your home.** Make a page of cards with photos and Home Assistant's values, charts, calendars and to-do lists, and have the frame show it in the morning and photos for the rest of the day.
- **Manages the frames.** Change their settings here, even while they sleep: they pick them up when they next wake.

| Photos from all your sources | Pages of photos and widgets, for any frame |
| --- | --- |
| ![The Photos tab with the gallery, Immich, Nextcloud and Synology](https://raw.githubusercontent.com/aitjcize/esp32-photoframe-server/main/docs/images/photos.jpg) | ![The page editor with a photo, the date, the weather, events and a to-do list](https://raw.githubusercontent.com/aitjcize/esp32-photoframe-server/main/docs/images/pages.jpg) |

## Install

You need a frame running the [ESP32 PhotoFrame firmware](https://github.com/aitjcize/esp32-photoframe#getting-started) and a computer that is always on.

### Home Assistant

[![Add the repository to Home Assistant](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Faitjcize%2Fesp32-photoframe-server)

Add this repository to Home Assistant with the button, or by hand in the add-on store under **⋮ → Repositories**: `https://github.com/aitjcize/esp32-photoframe-server`. Then install **ESP32 PhotoFrame Server**, start it and open it from the sidebar. Its data is part of Home Assistant's backups.

### Docker

```bash
docker run -d \
  --name photoframe-server \
  --restart unless-stopped \
  -p 9607:9607 \
  -v /path/to/data:/data \
  aitjcize/esp32-photoframe-server:latest
```

Then open `http://<your server>:9607`.

If you have Home Assistant elsewhere, [connect it](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/HOME_ASSISTANT.md) with its address and a token, and your frames can show its charts, values, to-do lists and cameras.

### Proxmox

In an Alpine container (2 CPUs, 1 GB of memory and 4 GB of disk are plenty), as root:

```bash
wget https://raw.githubusercontent.com/aitjcize/esp32-photoframe-server/main/scripts/proxmox-lxc/install.sh
sh install.sh
```

It installs the server as a service on port 9607, with its data in `/opt/photoframe-server/data`, and looks for a new version once a day. Contributed by [@aashishvanand](https://github.com/aashishvanand).

## First steps

1. Create your account when you open the server for the first time.
2. In **Photos**, click **Add source** and connect your photos. Or open **Gallery** and upload some.
3. In **Frames**, click **Add frame** and enter the frame's address. Wake the frame first, so the server can read its settings.
4. In the frame's settings, turn on **Auto rotate** and edit a schedule: choose **This server** as its source, then the photos to show. Save, and you're done.

The [ESP Frame app](https://github.com/aitjcize/esp32-photoframe-app) does most of this from your phone, too.

## Design pages with an AI agent

Describe the page you would like, and Claude Code or Codex designs it, looks at how it comes out on e-paper and saves it to your server. It can put it on a frame, too: tell it which sensor or calendar goes where. You decide what it may do, and it never sees your photos, events or sensor values. It can also build widgets of your own, for what the server has none yet. [Set it up in three steps](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/AI_AGENTS.md).

## Photo sources

| Source | What you can show | Support |
| --- | --- | --- |
| [Gallery](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md#gallery) | Photos you upload, or send to your own [Telegram bot](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md#telegram-bot) | Official |
| [Google Photos](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md#google-photos) | The photos you pick | Official |
| [Immich](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md#immich) | Albums, favorites, memories or everything | Official |
| [Synology Photos](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md#synology-photos) | Albums, folders or everything (DSM 7) | Official |
| [Nextcloud Memories](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md#nextcloud-memories) | Albums, favorites, On this day or everything. By [@Whisprin](https://github.com/Whisprin) | Community |
| [Unsplash and Pexels](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md#unsplash-and-pexels) | Free stock photos on the topics you choose | Official |
| [AI generation](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md#ai-generation) | Pictures from your prompt, made by OpenAI or Google Gemini with your own API key | Official |
| [Web addresses](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md#web-addresses) | Any picture on the web, such as a camera's snapshot | Official |
| Fractal and DLA | Patterns the server draws itself. By [@cnrowley](https://github.com/cnrowley) | Community |

**Official** means I use the source and test changes against it. **Community** sources are contributed: I don't use them, so a release can break one without my noticing. Please [open an issue](https://github.com/aitjcize/esp32-photoframe-server/issues) if it does.

## Learn more

- [Setting up photo sources](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/SOURCES.md), step by step, and Google Calendar
- [Home Assistant](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/HOME_ASSISTANT.md): showing it on your frames, and your frames in it
- [Managing frames](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/FRAMES.md): passwords, waking them over Bluetooth, reaching them away from home, time zones and firmware updates
- [Using the server with other frames and displays](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/OTHER_FRAMES.md): it isn't tied to our firmware
- [Contributing](https://github.com/aitjcize/esp32-photoframe-server/blob/main/CONTRIBUTING.md): building and testing it
- [Changelog](https://github.com/aitjcize/esp32-photoframe-server/blob/main/CHANGELOG.md)

## Part of ESP32 PhotoFrame

| Project | What it is |
| --- | --- |
| [**ESP32 PhotoFrame**](https://github.com/aitjcize/esp32-photoframe) | The firmware for your frame. **Start here**, and if you like the project, [give it a star](https://github.com/aitjcize/esp32-photoframe) |
| [**ESP Frame**](https://github.com/aitjcize/esp32-photoframe-app) | The app for iPhone and Android |
| [**Home Assistant integration**](https://github.com/aitjcize/ha-esp32-photoframe) | Control the frames from Home Assistant and show its cameras on them |
| [**epaper-image-convert**](https://github.com/aitjcize/epaper-image-convert) | The library that prepares photos for e-paper |

## Support

If you find this project useful, consider buying me a coffee! ☕

[![Buy Me A Coffee](https://img.shields.io/badge/Buy%20Me%20A%20Coffee-ffdd00?style=for-the-badge&logo=buy-me-a-coffee&logoColor=black)](https://buymeacoffee.com/aitjcize)

## License

MIT. See [LICENSE](https://github.com/aitjcize/esp32-photoframe-server/blob/main/LICENSE).

The names and logos of Immich, Nextcloud and the other services belong to their owners. This project is not affiliated with or endorsed by them.
