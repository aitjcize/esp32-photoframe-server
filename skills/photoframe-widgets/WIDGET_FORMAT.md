# The format of a widget

A widget is a folder with these files. Anything else in it, such as the pictures of `preview`, stays on your computer:

| File          | What it is                                                     |
| ------------- | -------------------------------------------------------------- |
| `widget.yaml` | What it is called, its settings, and the data it needs         |
| `widget.html` | What it draws: HTML, CSS and JavaScript, in one file           |
| `sample.json` | Made-up settings and data, for previews and checks             |
| `README.md`   | About it, for whoever finds it on GitHub. Not needed           |
| `LICENSE`     | What others may do with it. Not needed                         |

Each file is at most 512 KB. Pictures go into the HTML, as SVG or as a `data:` address.

## widget.yaml

```yaml
api: 1 # The version of this format
id: local/room-climate
name: Room climate
description: A temperature now, and how it changed over the last day
icon: gauge
version: 1.0.0
sizes: [strip, card]
accent: Curve
settings:
  sensor: { type: ha_entity, domain: sensor, label: Sensor, required: true }
  title: { type: text, label: Title, hint: Empty for the name in Home Assistant }
data:
  now: { from: home_assistant.state, entity: $sensor }
  past: { from: home_assistant.history, entity: $sensor, hours: 24 }
```

| Field         | What it says                                                                                                                                       |
| ------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `api`         | `1`. Required                                                                                                                                      |
| `id`          | `author/name`, in small letters, digits and dashes. Required. `local/…` exists only on the user's server                                           |
| `name`        | What it is called where the user picks it. Required                                                                                                |
| `description` | What it shows, in a short sentence                                                                                                                 |
| `version`     | Three numbers, such as `1.0.0`. Required. Raise it with each change                                                                                |
| `sizes`       | The kinds of space it is made for, at least one. Required. See below                                                                               |
| `icon`        | Its picture in lists, one of: `bolt`, `calendar`, `camera`, `car`, `chart`, `checklist`, `clock`, `day`, `gauge`, `home`, `list`, `mail`, `money`, `music`, `news`, `person`, `picture`, `plant`, `quote`, `sport`, `star`, `train`, `video`, `water`, `weather` |
| `color`       | What its card has until the user picks another: `white`, `black`, `red`, `orange`, `yellow`, `blue` or `green`. White without it                    |
| `accent`      | The name of what it draws in `--accent`, such as `Curve`. The user can then pick a color for it                                                    |
| `fills`       | `true` for a list that takes what room is left. It is laid out after the others                                                                    |
| `edge`        | `true` for a picture that goes up to the edges of its card: the card has no padding then                                                                                         |
| `right`       | `true` to be at the right end of the strip that a page with a side panel has on a portrait frame                                                   |
| `settings`    | What the user can enter. See below                                                                                                                 |
| `data`        | What the server fetches for it. See below                                                                                                          |

### Sizes

| Size      | The space                                                                                                                                  |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `card`    | A card on a page with others, or anywhere on a page in HTML. Its width and height are given: fill them. This is what most pages have       |
| `strip`   | One short line below a photo, on a portrait frame. As wide and high as what it says                                                        |
| `overlay` | The same in white, on top of a photo                                                                                                       |
| `panel`   | A block in a narrow column beside a photo, on a landscape frame. Its width is given, its height is what it needs                           |

A page with a photo and information beside it uses `panel` on a landscape frame and `strip` on a portrait one, so offer both. A widget with only one of them is drawn that way on both: a strip in a column about 175 pixels wide on an 800x480 frame and 80 on a 400x300 one, so its line has to wrap, and a panel as a low block across the whole width. The column of a panel is about 130 and 58 pixels wide inside.

Cards come in many shapes: small, wide, tall, large, and short, which is about half as high as a small one. On an 800x480 frame, a small card is about 260x220 pixels and a short one 260x105. On a 400x300 one, those have about 105x125 and 105x50 inside. They can be taller than wide, and one alone on a page has nearly all of the frame.

### Settings

The server makes the form for them. Each has a `type` and a `label`, and can have a `hint` and a `default`. With `required: true` a frame can't show the widget before it is entered.

| Type          | What the user enters                                                                         | What the widget gets in `widget.settings`   |
| ------------- | -------------------------------------------------------------------------------------------- | ------------------------------------------- |
| `text`        | Words, at most 1000 letters                                                                  | The text                                    |
| `number`      | A number. `min` and `max` bound it. With `auto: true`, `min: 0` and a `max` up to 50 it is a list, where 0 is called Automatic | The number |
| `switch`      | On or off                                                                                    | `true` or `false`                           |
| `choice`      | One of `options`, such as `options: [Short, Long]`                                           | The option                                  |
| `date_format` | How to write a date, by the example of Monday, 2 January 2006: `Mon, Jan 02` or `02.01.2006`, not `DD.MM.YYYY` | The format. Give it to a source as `format` |
| `ha_entity`   | An entity of Home Assistant. `domain` is the kinds to pick from: `domain: sensor` or `domain: [sensor, number]`. `multiple: true` for a list of up to 12 | Nothing |
| `place`       | A town or a position                                                                         | Nothing                                     |
| `calendar`    | A calendar of an account the server knows, such as Google's                   | Nothing                                     |

The last three are for `data` only. They are chosen on each frame, and the others once for the page.

- `sizes: [card]` offers a setting only in those sizes.
- `with: title_on` offers it only while that switch is on.
- What wasn't entered and has no `default` is missing in `widget.settings`.
- For a day, use `text` with a `hint` such as `As 2027-07-01`, and say so in the widget when it is none. The example `countdown` does it.

### Data

Each entry has a name for it, `from` with the source, and what the source needs. `$sensor` is what the user entered for the setting `sensor`. An entity, a place or a calendar always comes from a setting: you can't name one.

| `from`                    | Needs                                           | Gives                                                                                                                                                                                                                   |
| ------------------------- | ----------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `time`                    | `format`, if you like: as a `date_format`, above                           | `text`: today's date, as `Thu, Dec 31` without a format; `iso`                                                                                                                                                          |
| `photo`                   | `format`, if you like                           | `taken`: the date of the photo beside it, or `""`                                                                                                                                                                       |
| `weather`                 | `place`, of the type `place`                    | The weather now: `temperature` in °C, `humidity` in %, `description` such as `Cloudy`, `icon` (see [Icons](#icons)), and `place`, its name, if it is known                                                               |
| `calendar`                | `calendar`, of the type `calendar`              | `events`: what is left of today, each with `time` (`10:00` or `All day`), `title`, `all_day`, `start` and `end`                                                                                                          |
| `home_assistant.state`    | `entity`                                        | `name`; `text`, the value as people read it, such as `21.4` or `Closed`; `unit`, such as `°C`, or `""`; `state` as Home Assistant has it, such as `off`; `number`, or `null` if it is none; `icon`; `changed`, when it last did |
| `home_assistant.states`   | `entities`, with `multiple: true`               | `items`: the same for each of them                                                                                                                                                                                      |
| `home_assistant.history`  | `entity`, and `hours`                           | `name`, `text` and `unit` as they are now; `from` and `to` in milliseconds; `points`: up to 240 of `[milliseconds, number]`, oldest first, where the number is `null` from when the sensor was away                      |
| `home_assistant.calendar` | `entity` with `domain: calendar`, and `days`, 1 to 14 | `name`; `events`, each with `day` (`Today`, `Tomorrow`, `Mon, Jan 4`), `time` (`10:00`, `All day` or `Until 12:00`), `title`, `all_day`, `start` and `end`                                                                |
| `home_assistant.todo`     | `entity` with `domain: todo`                    | `name`; `items` that are left to do, each with `title` and `due` (`Tomorrow`, or `""`)                                                                                                                                   |
| `home_assistant.camera`   | `entity` with `domain: [camera, image]`         | `image`, for the `src` of an `<img>`                                                                                                                                                                                    |

`start`, `end` and `changed` are times such as `2027-01-04T09:00:00+01:00`, in the time zone of the frame. An event that is `all_day` starts at `00:00:00` and ends at that time on the day after its last.

A number can be given as it is, such as `hours: 24`, or as a setting, such as `$hours`.

**When the server gets no answer,** the entry is `{ "error": "not available" }`, with nothing else. So look at `error` before you use the rest. For Home Assistant it may have the values of the past day instead. Then `stale` is when those are from, such as `09:15`, and otherwise `""`. On the day after, it is `Thu, Dec 31, 09:15`. Show it, as in `Living room (09:15)`. Words such as `Tomorrow` are right for the day the widget is drawn, also in values from before. A camera and the other sources have no `stale`.

## widget.html

It is put into the page as it is. There is no `<html>`, `<head>` or `<body>` to write, and no library. Before it, the server puts one object there:

```js
widget.settings; // What was entered, by the names in widget.yaml
widget.data; // What was fetched, by the names there
widget.size; // { name: "card", small: true, portrait: false, width: 800, height: 480 }
widget.time; // { now: "2026-12-31T09:30:00+01:00", zone: "Europe/Paris" }
```

- `widget.size.name` is the size. `width` and `height` are those of the whole frame, `small` is true up to about 7.5 inches, and `portrait` is how it hangs. The size of a card is for CSS to use: `cqw` and `cqh`. They work only in cards.
- Use `widget.time.now` in place of `new Date()`: the computer may be in another time zone. For a date as people write it: `new Date(widget.time.now).toLocaleDateString("en-GB", { timeZone: widget.time.zone })`. `zone` is `Local` if it isn't known; leave out `timeZone` then.
- Put text on the page with `textContent` or `append`, never `innerHTML`: an event can be called `<b>`.
- It has 3 seconds. If something takes time, set `widget.ready` to a promise, and it is drawn after that.
- It can't load or send anything: no `fetch`, no pictures, fonts or scripts from elsewhere.
- Where it has nothing to say in a strip, an overlay or a panel, draw nothing, and the space goes to others. A card stays: say so there, in a word or a dash.

### What doesn't fit

Put `data-drop` on what can be left out. Where it is too high, the last one of these goes, then the one before, until it fits. The first one stays. This also works for the parts of a card: in the order of the page, mark the number, the curve and the line below it, and a short card keeps the number.

The first one stays even if there is no room for it. So in a card with a main part and a list, mark the main part, too, or a row of the list always stays.

It looks only at the height. For lines that are too wide, use `overflow: hidden; text-overflow: ellipsis; white-space: nowrap`, and in a flexbox `min-width: 0` on them.

`check` tells when something reaches out of the widget. With `overflow: hidden` on the outermost element it can't: put that only on single lines, and look at the pictures.

### Sizes of text and space

They are larger on a larger frame. Use them in place of pixels:

| Variable                                     | For                                                       | On 800x480 |
| -------------------------------------------- | --------------------------------------------------------- | ---------- |
| `--body-size`                                | Text                                                      | 17px       |
| `--secondary-size`                           | The smallest text, such as a title above a number         | 14px       |
| `--heading-size`                             | A heading, or the date                                    | 22px       |
| `--value-size`                               | The one number it is about. In a card, a multiple of it   | 36px       |
| `--icon-size`, `--small-icon-size`           | Icons                                                     | 43px, 29px |
| `--padding`, `--gap`, `--radius`             | Space at the edges, between parts, and round corners      | 12px, 9px, 12px |

In an overlay they are larger. In a card, have the main thing fill the space, whatever its shape: `font-size: min(calc(var(--value-size) * 2.4), 56cqh, 40cqw)`. `cqh` and `cqw` are hundredths of the height and width inside the card.

**Don't measure elements in the script.** The widget gets its place, and a card its size, only after the script and `widget.ready`. Tell CSS how long the text is, and let it work out the size:

```html
<div class="whole"><div class="name"></div></div>
<style>
  .card .name {
    font-weight: 700;
    line-height: 1.2;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: max(var(--secondary-size), min(50cqh, 98cqw / var(--wide)));
  }
</style>
<script>
  const name = document.querySelector('.name');
  name.textContent = widget.settings.who;
  const pen = document.createElement('canvas').getContext('2d');
  pen.font = `700 100px ${getComputedStyle(name).fontFamily}`;
  name.style.setProperty('--wide', pen.measureText(name.textContent).width / 100);
</script>
```

An overlay or a strip is as wide as its text, so for one that can get long, bound it by the frame: `max-width: 90vw`.

For a card of another shape, use `@container (height < 90px)` or `(aspect-ratio > 2)`. Only pixels work there: variables don't, and an `em` is always 16 pixels.

### Colors

| Variable                                     | What it is                                                                                                                                                             |
| -------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `--ink`                                      | Text and lines. What is written has it already. White on a dark card and on a photo                                                                                     |
| `--accent`                                   | What stands out: a curve, an icon, a marker. Blue on a white card, and elsewhere what can be seen there                                                                 |
| `--on-accent`                                | What is written on an area in `--accent`                                                                                                                                |
| `--paper`                                    | What is behind the widget, for gaps and outlines                                                                                                                        |
| `--red`, `--yellow`, `--blue`, `--green`     | The inks of a six-color panel, where a color has a meaning, such as red for an alarm. On a colored card they are like `--ink`, and other panels show grays or dots, so say it in words, too |

Use no other colors, and no `opacity`. The background of the card is the user's to choose.

### Icons

`<span class="icon">water_drop</span>` is the icon `water_drop` of [Material Symbols](https://fonts.google.com/icons). Any name there works. Icons in the data are such names.

### Ready-made styles

All margins and paddings start at 0, and the font is Noto Sans. These classes look the same as in the widgets of the server:

| What                            | How it looks                                                                                                                 |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `.whole`                        | In a card, a column as high as the card. With `justify-content: space-between`, the title is at the top and the number at the bottom |
| `h2`                            | The small title, on one line                                                                                                 |
| `.head` with `.dot` and `h2`    | A title with an icon in a round dot: `<div class="head"><span class="dot"><span class="icon">check</span></span><h2>…</h2></div>` |
| `.big`, with `<small>` in it    | The number a card is about, and its unit. You give it its `font-size`                                                        |
| `.lines-of`                     | In a card, a list whose text grows with the room. Set `--lines` to how many there are                                        |

What is around a card has the class `card`, so rules for cards only begin with `.card`, as in `.card .big { … }`. The other sizes have no such class, and rules for `.panel` do nothing: give your own element a class from `widget.size.name`.

## sample.json

```json
{
  "settings": { "title": "Living room" },
  "data": {
    "now": { "name": "Living room", "text": "21.4", "state": "21.4", "number": 21.4, "unit": "°C", "icon": "device_thermostat", "stale": "" }
  }
}
```

`data` has an entry for each in `widget.yaml`, with all that the source gives. `settings` is for settings without a `default` that change how it looks. Today is Thursday, 31 December 2026, 9:30, whenever it is drawn with this, or what you put next to them, such as `"now": "2026-12-31T18:00"`.

One sample shows one case. Write others for the rest, such as an empty list, a very long name, `{ "error": "not available" }`, a `stale` value, or the evening before. Keep them next to the widget's folder, and try each with `preview my-widget --sample evening.json --out evening`.
