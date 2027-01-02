# Pages and widgets: the plugin system

What a frame shows is put together from two kinds of parts, and you can make your own of both:

- A **page** is what the whole frame looks like: where the photo goes, where the date, and in which colors. It is a layout you fill in the dashboard, or your own HTML and CSS.
- A **widget** is one thing on a page, such as a chart, the weather or a to-do list. It is a plugin: a small folder with HTML, CSS and JavaScript, and a list of the data it needs.

![Four frames: cards around a photo, text on a photo, a panel beside a photo, and a page with a chart, a to-do list and values from Home Assistant](https://raw.githubusercontent.com/aitjcize/esp32-photoframe-server/main/docs/images/page-examples.jpg)

You don't have to write any of it yourself. **[Claude Code, Codex or another AI agent](#let-an-ai-agent-build-it)** can, with the skills in this repository.

## How it fits together

1. You make a page in **Pages**, or start from one that is there.
2. In **Frames**, you choose the page for a schedule, and fill it for that frame: which album, which calendar, which sensor. The same page can be on every frame, each with its own photos and values.
3. When the frame wakes up, the server fetches the data, draws the page in the frame's size, and sends it as a picture. To the frame it is like any photo, so pages work on every frame and need no new firmware.

Widgets are drawn on the server and never run on a frame or in your browser.

## Widgets that come with the server

| Widget | Shows |
| --- | --- |
| Photo | Photos from any of your sources, another one at each update |
| Photo date | When the photo was taken |
| Date | Today's date |
| Weather | Temperature, humidity and sky right now |
| Calendar | What is left of today's events |
| Value, List of values | One or more values from Home Assistant, such as a temperature or whether a door is open |
| Chart | How a number from Home Assistant changed over hours or days |
| Home Assistant calendar | The next days of a calendar there |
| To-do list | What is left on a to-do or shopping list |
| Camera | The picture of a camera |

They use the same format as yours. Their code is in [`backend/internal/widget/core`](../backend/internal/widget/core), to learn from or to copy.

## Make your own page

- **From widgets:** **Pages > Add page**, pick one to start from, then add widgets, drag them around, and choose their size and colors. **Seen on** shows the page as each of your frames would.
- **In HTML:** **Add page > Your own HTML**, or **Edit as HTML** on a page you have. A tag such as `<widget id="weather" type="core/weather"></widget>` puts a widget anywhere. With `<placeholder>` each frame picks what goes there, and with `<setting>` it gets a choice of its own, such as how dark the photo is behind the text.

[Writing a page in HTML](../skills/photoframe-pages/PAGE_HTML.md) has all of it, with examples.

## Make your own widget

A widget is a folder with three files:

| File | What it is |
| --- | --- |
| `widget.yaml` | Its name, its settings, and the data it needs |
| `widget.html` | What it draws: HTML, CSS and JavaScript |
| `sample.json` | Made-up data, for previews |

A small one that shows a temperature from Home Assistant:

```yaml
# widget.yaml
api: 1
id: local/big-number
name: Big number
version: 1.0.0
sizes: [card]
settings:
  sensor: { type: ha_entity, domain: sensor, label: Sensor, required: true }
data:
  now: { from: home_assistant.state, entity: $sensor }
```

```html
<!-- widget.html -->
<style>
  .card .big {
    font-size: min(40cqh, 25cqw);
  }
</style>
<div id="number" class="big"></div>
<script>
  const now = widget.data.now;
  document.getElementById('number').textContent = now.error ? '–' : now.text + now.unit;
</script>
```

```json
{ "data": { "now": { "name": "Living room", "text": "21.4", "state": "21.4", "number": 21.4, "unit": "°C", "icon": "device_thermostat", "stale": "" } } }
```

The server makes the form for the settings, fetches the data, and hands both to the widget as `widget.settings` and `widget.data`. Data can come from Home Assistant (values, history, calendars, to-do lists, cameras), your calendars, the weather, and the date of the photo.

[The format of a widget](../skills/photoframe-widgets/WIDGET_FORMAT.md) describes every field, source, style and icon. There are three complete [examples](../skills/photoframe-widgets/examples): a countdown, the week ahead, and a room's climate.

### Try it

Docker checks a widget and draws it with its sample data, in every size and for panels with six colors, four colors and grays. No server is needed for this:

```bash
docker run --rm -v "$PWD/my-widget:/widget" aitjcize/esp32-photoframe-server:latest widget check /widget
docker run --rm -v "$PWD/my-widget:/widget" aitjcize/esp32-photoframe-server:latest widget preview /widget
```

`check` tells what is wrong, such as text that doesn't fit. `preview` puts pictures in the widget's folder, in the real colors of the panel. This is the countdown from the examples, in each shape a card can have:

![The countdown widget as five cards: two small, one short, one wide and one tall](https://raw.githubusercontent.com/aitjcize/esp32-photoframe-server/main/docs/images/widget-countdown.png)

### Install it

In **Pages > Widgets**, you can add a widget:

- **from a zip** of its folder
- **from GitHub**, by the address of a public repository or a folder in one
- **as a copy** of one you have, to download and change it

Before it is installed, you see what data it gets and can have it drawn. After that, it is in the list when you add a widget to a page.

## Let an AI agent build it

This repository has two **agent skills**, folders of instructions that teach an AI agent how to work with your server:

| Skill | What the agent can do with it |
| --- | --- |
| [`photoframe-pages`](../skills/photoframe-pages/SKILL.md) | Design a page, look at how it comes out on e-paper, save it, and put it on a frame with the right sensors, calendar and photos |
| [`photoframe-widgets`](../skills/photoframe-widgets/SKILL.md) | Write a widget, check it on every kind of panel, and install it on your server |

Then you only say what you want:

> Show this on the living room frame: a photo, a chart of the living room's temperature in the past 24 hours, and my calendar.

> Build a widget that counts the days until our summer holidays, with the number as large as possible.

In Claude Code, install both with:

```
/plugin marketplace add aitjcize/esp32-photoframe-server
/plugin install photoframe@esp32-photoframe
```

**[The guide for AI agents](AI_AGENTS.md)** has the steps for Codex and other agents, how to connect one to your server, more things to ask for, and what it can see and do.

## Share a widget

Put its folder in a public repository on GitHub, and anyone can install it by its address. Two things are needed for that:

- Its `id` begins with the name of your GitHub account in small letters, such as `ada/big-number`.
- Nothing in `sample.json` is real: no names, places or events of yours.

A `README.md` and a `LICENSE` in the folder help others to decide.

## Is it safe to install one?

Nobody has reviewed the widgets you get from others, and the server says so next to them. It treats each as if it meant harm:

- **It can't reach the network,** so it can't send anything away, or load anything.
- **It gets only the data listed with it,** which you see before you install it. It doesn't see your photo, your passwords or the other widgets.
- **It runs for a few seconds at most,** in a browser of its own that can't read the server's files.

That browser needs to be kept apart from the server. The Home Assistant add-on and Docker with its usual options do that. Where it isn't possible, such as in a container that runs as another user, the server doesn't draw widgets from others and says why. Pages and the widgets that come with it work all the same.
