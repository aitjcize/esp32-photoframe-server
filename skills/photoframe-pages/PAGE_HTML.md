# Writing a page in HTML

A page is what a frame shows: photos and widgets, and where they go. The **Pages** tab has layouts to choose from. A page can also be your own HTML and CSS, so that it looks any way you like.

- **Add page > Your own HTML** starts a new one.
- **Edit as HTML**, below the widgets of any page, turns that page into HTML to go on from. What frames have on it stays.
- Later, the page opens on a list of its widgets. Colors, text size and settings can be changed there without touching the HTML. **Edit as HTML** is for the rest.

This guide has all there is to know to write one. An AI agent can do it for you, and save it to your server: see [Have an AI agent make your pages](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/AI_AGENTS.md).

## An example

```html
<style>
  main {
    height: 100vh;
    padding: var(--padding);
    display: grid;
    gap: var(--padding);
    grid-template: auto minmax(0, 1fr) / 3fr 2fr;
  }
  h1 {
    grid-column: 1 / -1;
    font-size: var(--heading-size);
    color: var(--blue);
  }
  @media (orientation: portrait) {
    main {
      grid-template: auto 3fr 2fr / minmax(0, 1fr);
    }
  }
</style>
<main>
  <h1>The Kitchen</h1>
  <widget id="photo" type="core/photo"></widget>
  <placeholder id="side" label="Beside the photo"></placeholder>
</main>
```

Write only what goes in the `<body>`, and `<style>`. The server draws the page in the size of each frame and sends the frame a picture of it.

## Widgets

`<widget>` puts a widget there. It is as large as your CSS makes it, like any other element.

```html
<widget id="today" type="core/date" color="orange"></widget>
<widget id="attic" type="core/ha-chart" title="Attic" hours="48"></widget>
<widget id="sky" type="core/weather" form="strip"></widget>
```

| Attribute        | What it does                                                                                                                                                                                                                |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `type`           | Which widget, from the list below. Required.                                                                                                                                                                                |
| `id`             | Its name on the page: small letters, digits and `-`. What frames have there is stored under it, so keep it when you change the page. Without one the server names it after its type: `date`, `date-2`.                      |
| `form`           | `card` fills the space it gets, and is used if you leave this out. `strip` is one line, `panel` is a block for a side panel. Both are as large as what they say. `overlay` is like `strip` with white text, for on a photo. |
| `color`          | Of a card: `white`, `black`, `red`, `orange`, `yellow`, `blue`, `green` or `#rrggbb`. Without one, a card has no background and no edge.                                                                                    |
| `text-color`     | Of a card: the color of its text and lines, like `color`. Without one it is black or white, whichever can be read there.                                                                                                    |
| `accent-color`   | Of a card: the color of what stands out, like `color`: the area of a chart, the icon of the weather or a value, the markers of a calendar.                                                                                  |
| `scale`          | How large its text, icons and spacing are, from `0.5` to `4`. `1.5` is half as large again. The widget still takes the space your CSS gives it.                                                                             |
| `class`, `style` | For your CSS.                                                                                                                                                                                                               |
| A setting        | How the widget looks, from the list below.                                                                                                                                                                                  |

What is inside a widget is drawn apart from your page: your fonts, sizes, colors and variables don't reach it. For larger text use `scale`, not `zoom`, which makes it blurry. Widgets with a list show as much as fits their space, without cutting a line in half. As a card, the text of a list also grows by itself, up to half as large again, where there is room for it: fewer lines or a larger card do more there than a small change of `scale`.

A card with a `color` has padding inside, and one without has none. To line their text up, give the latter `padding: calc(var(--gap) * 1.1) calc(var(--gap) * 1.3)`.

Which photos, calendar, place or entity of Home Assistant a widget shows is not in the HTML. That is chosen on each frame with the page, so all frames can share it.

| `type`             | Shows                                 | Forms                       | Settings          | Chosen on each frame |
| ------------------ | ------------------------------------- | --------------------------- | ----------------- | -------------------- |
| `core/photo`       | A photo, another one each time        | card                        | `taken`, `format` | `photos`             |
| `core/date`        | Today's date                          | card, strip, panel, overlay | `format`          |                      |
| `core/photo-date`  | When the page's first photo was taken | strip, panel, overlay       | `format`          |                      |
| `core/weather`     | The weather now                       | card, strip, panel, overlay | `unit`            | `place`              |
| `core/calendar`    | What is left of today's events        | card, strip, panel, overlay | `max`             | `calendar`           |
| `core/ha-value`    | One value of Home Assistant           | card, strip, panel, overlay | `title`           | `entity`             |
| `core/ha-values`   | Several values                        | card, strip, panel          | `title`           | `entities`           |
| `core/ha-chart`    | How a number changed                  | card, panel                 | `title`, `hours`  | `entity`             |
| `core/ha-calendar` | What is coming up                     | card, strip, panel          | `title`, `days`   | `entity`             |
| `core/ha-todo`     | What is left on a list                | card, strip, panel          | `title`           | `entity`             |
| `core/ha-camera`   | A picture from a camera               | card                        |                   | `entity`             |

`taken="true"` shows when a photo was taken, in its bottom left corner. `format` is a date written as 2 January 2006 would be: `2006-01-02`, `Monday, January 2`. A page has up to 12 widgets, 4 of them photos.

- The `core/ha-` widgets need a server that is [connected to Home Assistant](https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/HOME_ASSISTANT.md).
- `core/calendar` is today only, from the calendars set up in the server. `core/ha-calendar` is the next days of one calendar in Home Assistant.
- `unit` is `Celsius` or `Fahrenheit`, and Celsius without it.
- `max` is how many events at most, up to 10, and 5 without it. With `0` it depends on the size of the frame.
- `core/ha-chart` also says what the value is now, large as a card and small as a panel. For one large number and its history, it is enough by itself. In a card, the number grows with `scale` only as far as its width and height have room: make the card larger for more.
- `title` is what the widget calls itself, the name in Home Assistant without one. Leave it out if frames may show different things there.

## Placeholders

`<placeholder>` is a place that each frame fills: with any widget that has the form, or with nothing. One page can so show a calendar in the kitchen and a to-do list in the hall.

```html
<placeholder id="left" label="Left card"></placeholder>
<placeholder id="right" label="Right card" type="core/weather"></placeholder>
<placeholder id="corner" label="Bottom corner" form="overlay"></placeholder>
```

`label` is what it is called where a frame is set up. With a `type` it starts with that widget, which a frame can replace; settings go with a `type` only. `id`, `form`, `color`, `class` and `style` are as for widgets.

An empty placeholder is a dashed box in previews. On a frame it is not there at all, just like a widget that is turned off: with flexible sizes, such as `flex: 1`, the others take its space.

## Settings of the page

`<setting>` is something about the page as a whole that each frame can choose, such as how dark the photo is behind text, or how large the heading is. It is not on the page itself: whoever sets up a frame gets a field for it, and your CSS goes by what is chosen.

```html
<setting
  id="backdrop"
  type="choice"
  label="Backdrop behind the text"
  hint="Without one, text can be hard to read on a bright photo"
  options="None, Light, Strong"
  default="Light"
></setting>
<setting id="large-date" type="switch" label="Large date"></setting>
<style>
  footer {
    background: linear-gradient(transparent, rgba(0, 0, 0, 0.4));
  }
  [data-backdrop="None"] footer {
    background: none;
  }
  [data-backdrop="Strong"] footer {
    background: linear-gradient(transparent, rgba(0, 0, 0, 0.8));
  }
  [data-large-date] h1 {
    font-size: var(--value-size);
  }
</style>
```

| Attribute | What it does                                                                                                   |
| --------- | -------------------------------------------------------------------------------------------------------------- |
| `id`      | Its name: small letters, digits and `-`. What frames chose is stored under it, so keep it. Required.           |
| `type`    | `choice` is one of a list, `switch` is on or off. Required.                                                    |
| `label`   | What it is called where a frame is set up, up to 60 letters. Required.                                         |
| `hint`    | A line below it that says more, if it needs one.                                                               |
| `options` | Of a choice: 2 to 20, with commas between them, as people read them.                                           |
| `default` | What a frame starts with. Without it a choice starts with its first option, and a switch is off. `true` is on. |

What is chosen is on the page's `<html>`, as `data-` and the `id`: `data-backdrop="Light"`. A switch that is on is `data-large-date`, and one that is off isn't there. In CSS these only work as above, in front of what they change.

If you take an option away, frames that had chosen it go back to the default. A page has up to 12 settings. Widgets don't change with them: without a `color` their text stays black, so a setting for a dark page would hide it. Have one only for what people with the same page would really want differently: each is a question to answer on every frame.

## Sizes

- The page is exactly as large as the frame, from 400×300 to 1600×1200 or more, and doesn't scroll. Give the outermost element `height: 100vh`.
- Landscape and portrait frames can share a page: `@media (orientation: portrait)`.
- These variables are for your own elements, and grow with the frame. Prefer them, `vmin`, `fr` and percentages over `px`: `--body-size`, `--secondary-size`, `--heading-size`, `--value-size` (one large number), `--icon-size`, `--small-icon-size`, `--padding` (around the page), `--gap` (between things) and `--radius` (corners). `--overlay-padding` and `--overlay-gap` are the larger ones for text over a photo.
- A card has no height of its own. Give it one, or put it in a grid or a flexbox that has one. The editor says which widgets take no space.
- In a grid or a flexbox, use `minmax(0, 1fr)`, or `min-width: 0` and `min-height: 0`, or else a wide widget can push others off the page.

## Colors

A frame has only a few inks: black, white, red, yellow, blue and green on most color frames, fewer on others, or shades of gray. All other colors are mixed from dots, which looks fine on large areas and poor on text.

- Use `var(--black)`, `var(--white)`, `var(--red)`, `var(--yellow)`, `var(--blue)` and `var(--green)` for text and lines. They are the inks of a six-color frame.
- A page has the same colors on every frame, and each frame shows them as it does those of a photo: one in grays as shades of gray, one in black and white as dots. Text is hard to read on dots, so a page for such a frame has black text on white, or white on black. Clear grays are `#dbdbdb`, `#adadad`, `#868686`, `#636363` and `#383838` on a frame with 16 grays, and `#868686` and `#383838` on one with 4. Look at a preview for that frame, and make a page of its own for it if need be.
- `var(--orange)` and any `#rrggbb` are for backgrounds.
- Avoid thin lines and small text on mixed colors, shadows, and light gray text.

## What can't be on a page

- Scripts, `<noscript>`, frames (`<iframe>`) and files from the web. For pictures use the photo widget, inline `<svg>`, or `<img src="data:image/png;base64,…">`.
- More than 512 KB of HTML.

What is wrong is said below the preview, with its line.

## More examples

A photo over the whole frame, with the date on it:

```html
<style>
  main {
    position: relative;
    height: 100vh;
  }
  #photo {
    position: absolute;
    inset: 0;
  }
  footer {
    position: absolute;
    inset: auto 0 0;
    padding: calc(var(--overlay-padding) * 4) var(--overlay-padding)
      var(--overlay-padding);
    background: linear-gradient(transparent, rgba(0, 0, 0, 0.55));
  }
</style>
<main>
  <widget id="photo" type="core/photo"></widget>
  <footer>
    <widget id="date" type="core/date" form="overlay"></widget>
  </footer>
</main>
```

Three cards that each frame fills. With only two filled, those are wider:

```html
<style>
  main {
    display: flex;
    gap: var(--gap);
    height: 100vh;
    padding: var(--padding);
  }
  main > * {
    flex: 1;
  }
  @media (orientation: portrait) {
    main {
      flex-direction: column;
    }
  }
</style>
<main>
  <placeholder
    id="first"
    label="First card"
    type="core/date"
    color="orange"
  ></placeholder>
  <placeholder
    id="second"
    label="Second card"
    type="core/calendar"
  ></placeholder>
  <placeholder id="third" label="Third card"></placeholder>
</main>
```

## Over the API

`POST /api/pages` with `{"name": "Kitchen", "layout": "html", "html": "…"}` adds a page, `PUT /api/pages/{id}` changes one. `POST /api/layout-preview` with `{"width": 800, "height": 480, "display_type": "spectra6", "page": {"layout": "html", "html": "…"}}` answers with a picture of it (`image`, a JPEG in base64) and where its widgets are (`boxes`). Both say what is wrong with the HTML (`error`, status 400).

`GET /api/pages` has the settings of each page itself in `form`. In a preview, `"settings": {"backdrop": "Strong"}` beside the `html` draws it as a frame that chose that.

### With a token for an AI agent

Each request needs a token, as `Authorization: Bearer …`. Make one under **Settings > Security > Access tokens**, used by **AI agent** (in the app: **Settings > Access tokens**). A frame's token won't do.

| It can                                                                      | Request                                  |
| --------------------------------------------------------------------------- | ---------------------------------------- |
| list the widgets with their settings, and the layouts                       | `GET /api/widgets`                       |
| list the pages, and the names of the frames that show them                  | `GET /api/pages`                         |
| add a page, or change one, which its frames show from their next picture on | `POST /api/pages`, `PUT /api/pages/{id}` |
| get any page's HTML, from its `layout` and `items`                          | `POST /api/pages/html`                   |
| list the frames: name, size and inks                                        | `GET /api/pages/frames`                  |
| preview a page                                                              | `POST /api/layout-preview`               |

To put a page on a frame, it can:

| It can                                                                     | Request                                 |
| -------------------------------------------------------------------------- | --------------------------------------- |
| list each frame's schedules, and what they show                            | `GET /api/pages/frames`                 |
| list the calendars, and where photos can come from, with their albums      | `GET /api/pages/choices`                |
| list the names of Home Assistant's entities, of some kinds with `?domain=` | `GET /api/home-assistant/entities`      |
| find a town for the weather                                                | `GET /api/weather/places?q=`            |
| have a schedule of a frame show a page, from the frame's next picture on   | `PUT /api/pages/{id}/frames/{frame id}` |

The last one takes `{"schedule": "1a2b3c4d", "spots": {"chart": {"settings": {"entity": "sensor.hall"}}}}`: by the `id` of a widget or placeholder, its settings that are chosen on each frame, and for a placeholder the `widget` in it. Settings of the page itself go under `*`: `{"*": {"settings": {"backdrop": "Strong", "large-date": true}}}`. What you leave out stays as it is, and a new page gets the photos and the place the schedule shows now. The schedule has to get its pictures from this server already.

It can also add widgets, with the script of the skill for those. It can do nothing else: not delete pages, and not read your photos, what is in your calendars, the values in Home Assistant, or your settings. Previews made with it have examples in their place. You can revoke it in the same place.
