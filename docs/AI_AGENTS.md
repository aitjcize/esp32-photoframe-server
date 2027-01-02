# Have an AI agent make your pages and widgets

Tell Claude Code, Codex or another AI agent what you would like to see on your frame, and it designs the page, looks at how it comes out on e-paper, and saves it to your server. If you like, it also puts the page on a frame with the right sensors, calendar and photos. If no widget on your server shows what you want yet, it builds one of your own.

It learns how from two skills, which are folders of instructions: [`photoframe-pages`](../skills/photoframe-pages/SKILL.md) and [`photoframe-widgets`](../skills/photoframe-widgets/SKILL.md). You install them together and connect them once.

What pages and widgets are, and how to make them yourself, is in [Pages and widgets](PLUGINS.md).

You need an agent that runs on a computer which can reach your server, and Python 3.8 or newer on it.

## 1. Add the skills

**Claude Code**, in a session:

```
/plugin marketplace add aitjcize/esp32-photoframe-server
/plugin install photoframe@esp32-photoframe
/reload-plugins
```

**Codex**, in a terminal. Then start a new session:

```bash
codex plugin marketplace add aitjcize/esp32-photoframe-server
codex plugin add photoframe@esp32-photoframe
```

**Another agent that knows skills:** copy the two folders in [`skills`](../skills) to where it looks for them.

**An assistant without skills,** such as one in a chat: give it the file [PAGE_HTML.md](../skills/photoframe-pages/PAGE_HTML.md) and say what the page should look like. Then paste its answer into the server under **Pages > Add page > Your own HTML**, which shows a preview. For a widget, give it [WIDGET_FORMAT.md](../skills/photoframe-widgets/WIDGET_FORMAT.md) and ask for its three files. Put them in a zip, and add that in **Pages > Widgets > Choose a zip**, which shows pictures of it first.

## 2. Connect it to your server

1. On the server, open **Settings > Security > Access tokens**. Enter a name, choose **AI agent** under **Used by**, click **Generate** and copy the token.
2. Ask your agent to list the pages on your server. It asks for the address you open your server at, such as `http://homeassistant.local:9607`, and gives you a command to run in a terminal.
3. Run that, and paste the token when it asks for it.

Don't paste the token into the chat. The command keeps it on your computer, in `~/.config/photoframe-agent.json`. On a Mac and on Linux only your account can read that file; on Windows it is as private as your user folder.

Codex asks for your permission when a command uses the network. It needs it to reach your server.

## 3. Ask for a page

> Make a page for the 7-inch frame in the hall: a photo on the left, and on the right today's date, the weather and what is on our calendar. Calm colors.

The agent shows you how it looks and asks before it saves. Say what you would like to be different until it is right.

You can say what goes on a frame, too:

> Show this on the living room frame: a photo and two other sections. The first is a chart of the living room's temperature in the past 24 hours, the second is my calendar.

The agent finds the sensor and the calendar by their names, tells you what it is about to put where, and waits for your yes. The schedule it is for has to get its pictures from this server already: in **Frames**, open the frame, edit the schedule and choose **This server** as its source.

Some more ideas:

> Turn my "Morning" page into a version that works on a black and white frame.

> Make a page for the kitchen with our shopping list, large enough to read from the table, and a place where each frame can show something else.

## 4. Ask for a widget

A widget is one thing on a page, such as a countdown or a chart. Your agent writes it, looks at how it comes out on panels with six colors, four colors and grays, and adds it to your server.

> Build a widget that counts the days until our summer holidays, with the number as large as possible, and put it on the page in the kitchen.

> I have a sensor in Home Assistant for the price of electricity in each hour. Make a widget that shows the price now and the cheapest hours today.

> Copy the to-do widget and make one with larger text, for three items at most.

A widget can't reach the internet, and gets only the data that is listed with it. Something from a website has to come through Home Assistant, as a sensor there.

Your own widgets are in **Pages > Widgets**, where you can also remove one, or download it to share it. Anyone can install a widget from a public repository on GitHub there.

## What the agent can see and do

What it sees goes to the company behind your agent.

It can:

- list, add, change and preview pages. A page it changes looks different on every frame that shows it, from the frame's next picture on
- add widgets of your own and replace them, and read those and the ones that come with the server. A widget it replaces changes on every frame that shows it
- choose which page a schedule shows, and what is on it

For that it sees:

- the names of your pages, what is written on them, and which widgets are on them
- the names, sizes and colors of your frames, when they change their picture, and what they show
- the names of your albums, calendars and Home Assistant entities. A calendar's ID is often an email address

It can't:

- see your photos, what is in your calendars, the values of your sensors, or the place for the weather. Previews have made-up examples
- delete pages or widgets, choose AI pictures or web addresses, or change any other setting

To take its access back, revoke the token where you made it.

## Updates

The skills get better along with the server. To update them:

- **Claude Code:** `/plugin marketplace update esp32-photoframe`, then `/plugin update photoframe@esp32-photoframe`. Or turn on automatic updates in `/plugin` under **Marketplaces**.
- **Codex:** `codex plugin marketplace upgrade esp32-photoframe`, then `codex plugin add photoframe@esp32-photoframe` again.
