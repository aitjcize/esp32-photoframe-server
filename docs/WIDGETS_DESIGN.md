# Widgets: design

Status, 2027-01-02: steps 1 to 3 are built and not released. Two Claude agents and a Codex
one each built a widget from the skill alone, and what they missed is in it now.
The rest is a plan.

## Goal

- A frame can show widgets next to a photo, or widgets without a photo.
- Today's overlay (date, photo date, weather, calendar) becomes four of them.
- Widgets can show data from Home Assistant.
- Anyone can write a widget, by hand or with an AI agent, and use it on their
  own server only. They can share it as a zip or a GitHub link. To be found by
  others they can submit it to our registry, but nobody has to.

Not planned: controlling frames from Home Assistant, live or touchable widgets,
and widgets on a frame that has no server.

## Decisions

| #   | Question                                   | Decision                                                                                                                                                        |
| --- | ------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | Where do shared widgets live?              | Each in its author's repo. A registry repo of ours lists exact, reviewed versions ([Registry](#registry)). Agreed 2026-12-31, how we review is still a proposal |
| 2   | How are widgets placed?                    | In the fixed zones of a page layout ([Pages](#pages)). Pages are shared, and each frame chooses what its widgets show. Agreed 2026-12-31                        |
| 3   | May a widget load data from the web?       | Yes, only through the server and only from hosts its manifest names, from step 4 ([Data](#data)). Agreed 2026-12-31                                             |
| 4   | What happens to existing frames?           | Those with something on their photos get a page that looks the same ([Existing frames](#existing-frames)). Agreed 2026-12-31                                    |
| 5   | What may an agent do on the user's server? | Proposed: preview and install, with a token that allows nothing else ([Agents](#agents))                                                                        |

## What changes where

| Part                                 | Change                                               |
| ------------------------------------ | ---------------------------------------------------- |
| Server and its web page              | Almost everything below                              |
| Registry                             | A new repo                                           |
| Firmware, Home Assistant integration | None                                                 |
| Image converter                      | None planned. See the second item in [Risks](#risks) |
| App                                  | Later, in step 5                                     |

## Pages

A **page** is what a frame looks like: a layout, and the widgets in its zones.
It works like a watch face.

- **Pages are shared.** They have their own tab, beside Frames, Photos and
  Settings, and any frame can show any page.
- **A page is one of the photo sources.** A frame, or each of its rotation
  schedules, shows either photos alone or a page. It can have a dashboard at 7:00
  and photos for the rest of the day.
- **Each frame sets a page up for itself.** The page has what everyone sees: which
  widgets, where, and how they look. What they show is chosen on each frame: its
  photos, place, calendar and Home Assistant entities. A frame can also turn a
  widget off without changing the page for others. For another widget in its
  place, the page is edited, or a copy of it, unless the page leaves that place
  open: see placeholders below.
- **A photo is a widget too**, with a source and albums of its own. A page can
  have up to four, or none.
- A layout names its zones and gives their shape for landscape and portrait. The
  same page therefore works on every panel and in both orientations. The info
  panel is beside the photo on a frame that lies and below it on one that hangs
  upright.

Three pages are there from the start. Two are the ways photos were shown
before: **Photo with info overlay**, with the date and the rest over it, and **Photo
with info panel**. **Day at a glance** has a large photo with the day on short cards. They are
made like any other page, and can be changed or deleted. A new page can start as
any of the three.

The layout of a page is chosen with what it starts from, and stays. For another
one a new page is made.

Layouts:

| Layout                | Zones                                                                                                           |
| --------------------- | --------------------------------------------------------------------------------------------------------------- |
| Photo and overlay     | The photo, and a corner at the bottom left and right                                                            |
| Photo and panel       | The photo, the heading of the panel, and what is below that                                                     |
| Cards                 | A heading with a left and a right end, and cards in columns. A card takes one space, or half of one, two or four |
| Your own HTML         | Whatever it says                                                                                                |

Zones rather than free placement, because positions chosen on an 800×480
landscape panel don't carry over to a 1200×1600 portrait one. A layout with more
zones can be added later without changing any widget.

**Your own HTML.** A page can also be HTML and CSS its owner wrote, with
`<widget type="core/date">` where a widget goes. `skills/photoframe-pages/PAGE_HTML.md` is the guide,
for people and for their assistants: an agent writes the page as text, and the
server says what is wrong with it, by line, and answers with a picture.

- The HTML is the only truth. The items stored with the page are read from it each
  time it is saved, for everything else to work as with other layouts.
- Any page of another layout can be turned into HTML and keeps its IDs, so what
  frames have on it stays. There is no way back once that is saved: HTML can say
  more than the layouts can.
- Its editor has the list of widgets that other pages have. A click on one opens
  its colors, text size and settings, and a change is written into that widget's
  tag, with the rest of the HTML left as it is to the letter. Placeholders get
  their name and what they start with there, and the page's settings their
  defaults. Adding, moving and resizing is done in the HTML. The web page
  (`utils/markup.ts`) and the app (`page_markup.dart`) do this on their own, with
  the same test cases.
- **Placeholders**, `<placeholder label="Left card">`, are places each frame fills
  with a widget of its choice, or leaves empty. They are only in HTML: on the other
  layouts all places belong to widgets, and choosing another one on a single frame
  proved confusing there.
- **Settings of the page**, `<setting id="backdrop" type="choice" …>`, are for what
  belongs to no widget, such as how dark a photo is behind text. The web page and
  the app get them in `form` and make fields from that, so a new one needs no change
  there. Each frame can choose its own, kept with its setup under the spot `*`.
  The page's CSS goes by `data-backdrop` on its root element. Photo and overlay
  has its backdrop this way.
- The other layouts are HTML too. Each one writes it from the widgets in its zones
  (`widget/layouts.go`), and one template and one script draw them all. "Edit as
  HTML" gives that same text. What a layout with a photo still has of its own is
  the photo: it can be shown whole.
- A page is drawn in the colors it is meant to have, and converted as a photo is,
  with the frame's picture style. So its preview, its thumbnail and what goes to
  the converter are the same drawing.
- Widgets are drawn on pages of their own, and their pictures put into the places.
  So the page's CSS can't break a widget, and a widget can't reach the page.
- No scripts and nothing from the web, as the page's content policy and a check
  when saving see to. Its colors are treated like those of cards.

**What is stored.** Every item of a page has an ID, its spot. A setup belongs to a
frame, a schedule and a page, and says for each spot which widget is there, if not
the page's own, and its settings. A setup is kept when something else is shown, so
returning to a page finds it as it was. Something added to the page later is
"to be chosen" on the frames that show it, and left out of the picture until then.

**A page without a photo** needs three things in the picture request:

- It skips the photo source and the photo history.
- It sends a fixed `X-Image-Id` for the page. A frame set to save the pictures it
  downloads then replaces its copy instead of filling its storage with
  dashboards.
- It sends an `ETag`. The firmware already skips the screen refresh when the
  server answers 304, so an unchanged dashboard costs less battery. While
  settings wait to be sent to the frame it gets the whole picture, since the
  firmware reads them only with one.

## A widget

A widget is a folder:

```
room-climate/
  widget.yaml     what it is, its settings and the data it needs
  widget.html     what it draws: plain HTML, CSS and JavaScript
  sample.json     made-up data for previews and tests
  README.md
  LICENSE         needed for the registry only
```

```yaml
# widget.yaml
api: 1
id: aitjcize/room-climate
name: Room climate
description: Temperature now and over the last day
version: 1.0.0
sizes: [strip, overlay, panel, card] # the kinds of space it is made for
settings:
  sensor: { type: ha_entity, domain: sensor, label: Sensor, required: true }
  title: { type: text, label: Title }
data:
  now: { from: home_assistant.state, entity: $sensor }
  history: { from: home_assistant.history, entity: $sensor, hours: 24 }
```

```html
<!-- widget.html -->
<div id="title"></div>
<div id="value"></div>
<script>
  const { settings, data } = widget;
  document.getElementById("title").textContent =
    settings.title || data.now.name;
  document.getElementById("value").textContent = data.now.error
    ? "–"
    : data.now.state + " " + data.now.unit;
</script>
```

There is no template language to learn. The server puts one object, `widget`, in
the page before the widget's own code runs:

| Field      | Content                                                                                                                         |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `settings` | What the user entered, without secrets                                                                                          |
| `data`     | One entry for each item under `data`, with the time it was fetched, or `error`                                                  |
| `size`     | The kind of space (`strip`, `overlay`, `panel`, `card`), whether the frame is small and hangs upright, and its width and height |
| `time`     | The time and time zone to show. Widgets use this instead of the clock, so previews and tests can be repeated exactly            |

It can use:

- `class="icon"` for a Material Symbols icon by name
- `data-drop` on parts that may be left out. The last ones go first until the rest
  fits, as the calendar does with its events
- `widget.ready = promise` if it needs time before it is drawn
- `fills: true` in the manifest to be laid out last, in the space that is left
- `icon: gauge` in the manifest for its picture in lists, one of the names
  `widget check` tells. The web page and the app draw it in their own style
- `right: true` in the manifest to be at the right end of the strip that a page with
  a panel has in portrait, as the weather is
- `color: blue` in the manifest for the color its card has until the user picks one,
  which can be any color, and `edge: true` for a picture that goes up to the edges
  of its card
- `accent: Chart` in the manifest to let the user pick the color of what it draws in
  `--accent` or a color of its own. The editor calls it "Chart color". What is drawn
  on it is in `--on-accent`, which can be seen on any

It also gets our CSS variables for text sizes, spacing and colors. The sizes grow
with the panel as the overlay's always did. `--red`, `--yellow`, `--blue` and
`--green` are the usual inks of color panels. A page is drawn in the same colors
for every panel. The converter makes the best of them, as of a photo's: grays, or
dots of the inks there are.

**Settings types:** `text`, `number`, `switch`, `choice`, `date_format`, `place`,
`calendar`, `photos` and `ha_entity`, and later `secret`. Each frame has its own
`place`, `calendar`, `photos` and `ha_entity`; the others belong to the page. An `ha_entity` can name the kinds
to pick from with `domain`, and take several with `multiple: true`. A `number` with
`auto: true` is picked from a list, with 0 called "Automatic". A setting that only
matters in some of the widget's sizes names them with `sizes`, and one that goes
with a switch names that with `with`. The web page
and the app build their forms from these, so a new widget needs no change in
either.

**IDs:** `core/…` ships with the server, `local/…` exists only on this server,
and `author/name` comes from the registry or a GitHub link.

**Ours are like anyone else's.** The `core/` widgets are folders like this, in
`backend/internal/widget/core`, and use nothing that others can't. A test draws
each under another name and compares. The one exception is `core/photo`: only it may
pick photos from the user's sources, since the server has to keep track of what
each frame has shown, and other widgets never get to see a photo. Others' are only
kept in tighter bounds: each in a browser session of its own, with less time, and
never drawn past its space.

## Data

The server fetches the data and the widget only receives the result.

| Source                                        | Gives                                                                        | Step |
| --------------------------------------------- | ---------------------------------------------------------------------------- | ---- |
| `time`, `photo`                               | Today's date, and when the photo was taken                                   | 1    |
| `weather`, `calendar`                         | What the overlay uses today                                                  | 1    |
| `home_assistant.state`, `.states`, `.history` | An entity's value, unit, name and icon, those of several, or its past values | 2    |
| `home_assistant.calendar`, `.todo`, `.camera` | Events, list items, a still picture                                          | 2    |
| `web`                                         | JSON from a web address                                                      | 4    |

**Home Assistant.** The server already has what it needs. As an add-on it is
allowed to use the Home Assistant API; elsewhere it uses the address and token
entered for Bluetooth wake.

- A manifest can't name an entity. It can only point to a setting, so a widget
  sees just the entities the user picked for it.
- The server passes on a fixed list of attributes. Others can hold access tokens,
  as a camera's do.

**Web.** The manifest names each host, and the user sees the list before
installing, whether the widget is from the registry, GitHub, a zip or an agent. The address can be built from the widget's settings but not from
other data, so a widget can't send Home Assistant values out in an address.
Addresses in the home network are refused unless the user typed them in. Secrets
go into the server's request and never to the widget.

**When a source fails,** the widget gets the last good value of the past day with
`stale`, the time it is from, or `error` if there is none. A camera's picture is
never an old one.

## Drawing

`/image`, "Show on frame" and the web page's preview use one function: page and
photo in, picture out. They had their own copies before. The app still has one in
Dart for its preview.

1. Work out the zones and fetch the data for all widgets at the same time.
2. Draw each widget on a browser page of its own, with a transparent background.
   A widget that fills the remaining space, such as the calendar, goes last.
3. Put the photo and the widget pictures together.
4. Continue as today: `epaper-image-convert` makes the panel's picture.

**Why a browser page for each widget:** I tried both ways with a local Chrome.

| Test                                                               | Result                                                                    |
| ------------------------------------------------------------------ | ------------------------------------------------------------------------- |
| All widgets as iframes in one page, one of them in an endless loop | The whole page hangs and no picture can be taken                          |
| 8 widgets on separate pages, one in an endless loop                | It is stopped at its 3 s limit. The other 7 are fine, at about 0.2 s each |
| 8 widgets on separate pages, all fine                              | 0.15 s together, and 0.06 s to combine them                               |

That was on a Mac with tiny widgets, so the times on a Raspberry Pi will be
longer.

**Time limits.** A frame waits at most 30 s for the first byte. Ten recent
pictures on my development server took 6 to 17 s, so there isn't much to spare.
All data together gets 10 s and each step of a widget 3 s. All widgets that
aren't ours share 8 s until they are ready and 5 s to be put in place. A widget that isn't ready leaves its spot
empty, and the picture is sent anyway. Ours get 15 s a step, so that a slow
machine doesn't lose what it shows today.

A picture takes about 0.8 s on a busy Mac, and took 1.4 s before. The old renderer
always waited for a full second without changes. Even so, it could take the
picture before the photo was there and send a black one when the machine was busy.
The new one waits for the photo itself.

## Safety

Every widget that isn't `core/` is treated as hostile, whether it came from the
registry, a GitHub link, a zip or an agent.

| Threat                                  | Protection                                                                                                                                                                                    |
| --------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Sends data out                          | No network, blocked twice: by the page's own rules (CSP) and by giving the browser a proxy that doesn't exist. Names aren't looked up, and WebRTC, which ignores both, may only use the proxy |
| Reads the photo or another widget       | Each is on its own page, and the photo isn't on any of them                                                                                                                                   |
| Never finishes, or uses too much memory | Time limit, a limit on open pages, and the page is closed                                                                                                                                     |
| Breaks out of the browser               | The browser runs as a separate user that can't read `/data`, and without the server's environment variables. In the add-on its own sandbox is in the way too                                  |
| Runs code in the user's browser         | Previews are pictures made by the server. Widget code never runs in the dashboard                                                                                                             |
| Asks for more in an update              | The update waits until the user has accepted the new data access                                                                                                                              |

An iframe sandbox isn't enough by itself. In my test, a widget in one still
reached the network in six ways: fetch, image, CSS, prefetch, WebSocket and
navigation. With either of the two network blocks, none of them got out. WebRTC
got past both and needed a setting of its own. The tests try all of these.

**How the browser is kept apart** (`widget/browser.go`, `widget/apart.go`). The
server tries the safest way first:

| Where                                                     | Separate user | Chrome's sandbox | Others' widgets |
| --------------------------------------------------------- | ------------- | ---------------- | --------------- |
| Home Assistant add-on                                     | Yes           | Yes              | Drawn           |
| Docker with its defaults                                  | Yes           | No               | Drawn           |
| A container that isn't root, or that may not change users | No            | No               | Refused         |
| A server started by hand, as on a Mac                     | No            | No               | Refused         |

- The user is only a number (64321), so nothing has to be installed. It is kept out
  of the server's folders with an access control list, which changes nobody else's
  rights. The server then tries to get in as that user. If that works, or can't be
  told, others' widgets are left out with the reason, and ours are drawn as before.
- Links are followed, so a database or photos on another disk are protected there.
- It can't gain rights, such as with `su`.
- What is left if something does break out, past Chrome's sandbox where there is one:
  it could use the network, and read what every user of the container can, but not
  the server's data or tokens.
- The server talks to it over a pipe instead of a port, which other programs could
  use. Chrome also ends with the server that way.
- `widget check` and `preview` draw a widget anyway if there is no server's data.

`make test-browser` tries the first three in containers. The Proxmox container is
still to be tried.

## Existing frames

A frame that shows nothing but photos stays as it is. One with the date, the
weather or events on its photos is moved to one of the two pages when the server is
updated. Its setup is made of the settings it had, for each schedule, so its picture
stays the same.

This replaces the first plan, in which those settings were drawn as a page each
time. That avoided moving any data, but left two ways to do the same thing.

- App versions already installed still read and write the old settings. The server
  still draws those over photos that aren't on a page. The dashboard says so and
  offers to remove them.
- Going back to an older server version turns the two pages into the old settings
  again. Other pages are lost, and the frame shows the photos of the page.

One detail to keep: today the date uses the time zone of the weather location,
and only when weather is on. Otherwise it uses the server's. A page without weather
uses Home Assistant's time zone if it shows something from there.

Tables: `pages` (name, layout, and its items in order as JSON) and `page_setups`
(frame, schedule, page, and its spots as JSON). `devices` and
`device_schedule_bindings` each have an optional `page_id`.

## Registry

|                                          | A: in the server repo           | B: all in one widgets repo         | C: own repos, listed by us               |
| ---------------------------------------- | ------------------------------- | ---------------------------------- | ---------------------------------------- |
| New version for users                    | With the next server release    | When merged                        | When merged                              |
| Author owns their code, issues and stars | No                              | No                                 | Yes                                      |
| Work for us per version                  | Review the code                 | Review the code                    | Review the change since the last version |
| Risk                                     | Slow, and the server repo grows | We become maintainer of everything | The code can change or disappear         |

**We use C**, with exact versions and our own copy of each package,
which removes its risk. An author who doesn't want a repo can put the folder in
the registry repo; the entry then points there. Only the `core/` widgets ship
with the server.

The registry is a new repo, for example `esp32-photoframe-widgets`, with one
small file per widget:

```yaml
# widgets/aitjcize/room-climate.yaml
repo: https://github.com/aitjcize/photoframe-room-climate
path: .
commit: 3f1c… # the exact version we reviewed, never a branch or tag
```

**Submitting or updating:**

1. The author opens a pull request that adds the file, or changes `commit`.
2. CI fetches that commit and runs `widget check`. It posts the pictures for each
   panel type, the data access, and the changes since the last version. It runs
   without secrets, since this is a stranger's code.
3. We review and merge.
4. CI packs the folder into a zip and publishes it with an index file on GitHub
   Pages. The index holds each zip's checksum, version, data access and lowest
   `api`.

**On the server:**

- The **Widgets** page lists the index with pictures. It is loaded when the user
  opens that page, and once a day if registry widgets are installed. The request
  says nothing about the user or their frames.
- The server checks the zip against the checksum before installing it.
- Updates are offered, not installed by themselves.
- If we withdraw a widget for safety, the index says so. The server stops drawing
  it and tells the user why.

**Rules for authors:** an open-source license that lets us pass the widget on,
the `author` part of the ID matching their GitHub account, readable code, and no
real data in `sample.json`.

**Keeping the review small** (proposed):

- **CI refuses** what a machine can judge: mistakes in the files, text that
  doesn't fit, a missing license, minified code, and folders over a size limit.
  Nobody looks at a pull request until CI passes.
  `widget check` is made to help authors: code that wants to can hide its errors
  from it. For the registry, blocked requests have to be watched from outside the
  page.
- **We look at three things:** the pictures, the data access, and the changed
  code. We don't judge whether a widget is useful, and its bugs are its author's.
- **Web data gets the closer look,** since those widgets are the only ones that
  can reach anything outside. The others can only draw what they are given.
- **Isolation is the real protection.** The review is a second look, so a mistake
  in it must not be enough to do harm.
- **Start small:** first our own widgets go through the registry, then we open it
  to others. If the work becomes too much, we can stop taking new widgets without
  affecting those already installed.

## Local widgets

**Widgets** on the Pages tab can:

- install a zip, and export any installed widget as one
- install from a GitHub link ([below](#from-a-github-link))
- copy a widget from `core/` or the registry to `local/`, as a starting point
- show each size with sample data and list the mistakes found
- remove a widget, unless it is on a page

Widgets are stored in `/data/widgets`, so Home Assistant backups include them. In
the add-on, users can't easily open that folder, which is why the zip comes
first. Elsewhere, a folder placed there also works.

### From a GitHub link

For a widget that isn't in the registry, or not yet. Agreed 2027-01-01; the rules
below are proposed.

- The user pastes the address of a public repo, or of a folder in one. The server
  asks only `api.github.com` and `raw.githubusercontent.com`, also after a redirect.
  It gets the widget's own files one by one, each up to 512 KB, and never the whole
  repo.
- First it shows what the files say, without running any of the widget's code: name,
  author, data access with each web host, and that **nobody has reviewed it**. Its
  pictures are drawn when the user asks for them or installs it, from sample data
  and with the same protection as on a frame.
- In lists it stays marked "From GitHub, not reviewed".
- The server remembers the exact commit. When there is a newer one it offers an
  update, and never installs it by itself. A widget that then wants more data asks
  again.
- Its ID has to begin with the GitHub account it came from, so it can't pass for
  someone else's. `core` and `local` are refused as authors here and in the registry,
  also if there is an account of that name: `core/` widgets are trusted more, and are
  refused in a zip too. A zip can have a `local/` widget. One with the same ID in the registry is offered from there instead.
- Web data follows the same rules as for any widget ([Data](#data)): only the hosts
  it names, and only after the user has accepted them. Refusing it here would be no
  protection, since the same folder can be installed as a zip.

## Agents

**Two commands** in the Docker image, later also for the registry's CI:

- `widget check <folder>` reports mistakes in the files, text that doesn't fit,
  and attempts to use the network. `--json` makes it easy for an agent to read.
- `widget preview <folder>` draws the widget with its sample data in each size on
  each panel type, using the real colors and dithering, and writes PNG files. The
  agent looks at them and improves its work.

**A skill for pages,** `skills/photoframe-pages/`, is there already: an agent
designs a page in HTML, looks at previews, saves it and puts it on a frame.
[AI_AGENTS.md](AI_AGENTS.md) is its guide. `.claude-plugin/marketplace.json`
offers it to both Claude Code and Codex.

**One for widgets,** `skills/photoframe-widgets/`, is there too:

- the format, in `WIDGET_FORMAT.md`. A test checks that it names every source, type of
  setting, icon and CSS variable there is
- three complete examples: a countdown, a list and a curve
- rules for e-paper, and the loop: write, preview, look, improve
- how to share one, with two rules: ask the user before anything becomes public, and
  never put their real data in the sample

Its script `widgets.py` has the user's server do what the two commands do, so that
nobody needs Docker. It sends a zip to `/api/widgets/try` and gets back the
mistakes, and pictures as the panels show them. One widget is tried at a time, as it is
a lot of work for a small server. Without a server, the two commands in Docker still
do it.

[AI_AGENTS.md](AI_AGENTS.md) is the guide for both skills, for Claude Code, Codex and
assistants without skills. The dashboard links to it.

**On the user's own server,** an agent has one token (`api_keys.scope` is `agent`) for
everything, as one request often needs a widget, a page and a frame. It reaches a fixed
list of routes:

- **Pages:** add, change and preview them. Previews always use sample data, see
  [PAGE_HTML.md](../skills/photoframe-pages/PAGE_HTML.md#over-the-api).
- **Frames:** choose which page a schedule shows and what is on it. For that it knows the
  names of entities, calendars and albums, but no values.
- **Widgets:** try them with their sample data, and add or replace those called `local/`,
  from a zip only. It can read those and `core/`, and can't have the server fetch something
  from GitHub.

It can delete nothing. Both skills are one plugin and share the login.

What an agent adds is listed as made by an agent and not reviewed, and is drawn with the
same limits as anyone else's.

## Order of work

Each step can be released by itself.

| Step | Content                                                                                             | Done when                                                                                                                   |
| ---- | --------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| 1    | One drawing function, the four `core/` widgets, network block, limits, `widget check` and `preview` | Pictures match today's for every layout, panel size and orientation                                                         |
| 2    | Pages and their editor, a setup for each frame and schedule, cards, Home Assistant widgets          | An E1002 shows a dashboard in the morning and photos later                                                                  |
| 3    | Separate browser user, local widgets, zip, GitHub link, the skill and its guide, widget token       | Fresh agents, in Claude Code and in Codex, are set up with the guide and build three different widgets from the skill alone |
| 4    | Registry repo, its CI, the list in the dashboard, `web` data                                        | A widget goes from pull request to a frame                                                                                  |
| 5    | App: choose pages and set them up, previews from the server                                         | The Dart copy of the layouts is gone                                                                                        |

The widget format stays private until step 3. Our own Home Assistant widgets in
step 2 will show what it lacks while it is still easy to change. After that,
changes that break widgets need a new `api` number, and the server keeps
supporting the old one.

Showing a whole Home Assistant dashboard as a picture could come after that. It
needs a login, and most dashboards aren't made for e-paper.

## Tests

- **Same picture:** old and new renderer compared for every layout, six sizes and
  every combination of switches, before the old one was removed. 555 of 558
  pictures showed no visible difference, and 3 differed in two pixels.
- **Safety:** the ways out from my test, the endless loop, and a widget that uses
  too much memory, as permanent tests in CI.
- **Data:** a fake Home Assistant, including one that is slow, down, or sends an
  entity with tokens in its attributes.
- **Old apps:** the requests of the released app versions, against a frame with
  and without a page.
- **Existing frames:** the database is moved there and back, with frames of every
  kind.
- **Config sync:** `page_id` is stored with the schedule bindings and removed with
  them, so `specs/sync` has to be checked and updated if needed.

## Risks

1. **Small four-color panels.** `widget check` found that the weather doesn't fit
   in the strip or side panel of a 400×300 frame in landscape. It didn't before
   either. Step 1 keeps this as it was.
2. **Small text after dithering.** The converter adjusts the whole picture for
   photos, including the widgets. If step 1 shows that this hurts text or flat
   colors, the converter needs an option to leave the widget areas alone. That
   would be a change in `epaper-image-convert`.
3. **Slow servers.** Data and drawing add to the 30 s limit. Step 1 should measure
   this on the slowest supported machine.
4. **The separate browser user** may not work the same way in every kind of
   installation. If it doesn't, step 3 has to wait.
5. **Old values.** A battery frame shows what was true when it last woke. Widgets
   should show the time of their data where it matters, and the skill has to say
   so.
