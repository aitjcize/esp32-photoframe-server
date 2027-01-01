# Have an AI agent make your pages and widgets

Tell Claude Code, Codex or another AI agent what you would like to see on your frame, and it designs the page, looks at how it comes out on e-paper, and saves it to your server. If you like, it also puts the page on a frame with the right sensors, calendar and photos. It learns how from a skill, which is a folder of instructions: [`skills/photoframe-pages`](../skills/photoframe-pages/SKILL.md).

A second skill, [`skills/photoframe-widgets`](../skills/photoframe-widgets/SKILL.md), is for what no widget on your server shows yet: the agent builds a widget of your own. See [Have it build a widget](#have-it-build-a-widget).

You need an agent that runs on a computer which can reach your server, and Python 3.8 or newer on it.

## 1. Add the skill

**Claude Code**, in a session:

```
/plugin marketplace add aitjcize/esp32-photoframe-server
/plugin install photoframe-pages@esp32-photoframe
/reload-plugins
```

**Codex**, in a terminal. Then start a new session:

```bash
codex plugin marketplace add aitjcize/esp32-photoframe-server
codex plugin add photoframe-pages@esp32-photoframe
```

**Another agent that knows skills:** copy the folder [`skills/photoframe-pages`](../skills/photoframe-pages) to where it looks for them.

**An assistant without skills,** such as one in a chat: give it the file [PAGE_HTML.md](../skills/photoframe-pages/PAGE_HTML.md) and say what the page should look like. Then paste its answer into the server under **Pages > Add page > Your own HTML**, which shows a preview.

## 2. Connect it to your server

1. On the server, open **Settings > Security > Access tokens**. Enter a name, and choose one of these under **Used by**:
   - **AI agent, for pages and frames**: it designs pages and sets up what your frames show. For this it sees the names of your albums, calendars and Home Assistant entities.
   - **AI agent, for pages**: it only designs pages, and you put them on your frames.

   Click **Generate** and copy the token.

2. Ask your agent to list the pages of your frame. It tells you a command to run in a terminal, which ends in `pages.py login`.
3. Run that and enter the address of your server, such as `http://homeassistant.local:9607`, and the token.

Don't paste the token into the chat. The command keeps it on your computer, in `~/.config/photoframe-pages.json`. On a Mac and on Linux only your account can read that file; on Windows it is as private as your user folder.

Codex asks for your permission when a command uses the network. It needs it to reach your server.

## 3. Ask for a page

> Make a page for the 7-inch frame in the hall: a photo on the left, and on the right today's date, the weather and what is on our calendar. Calm colors.

The agent shows you how it looks and asks before it saves. Say what you would like to be different until it is right.

With a token for pages and frames, you can say what goes on a frame, too:

> Show this on the living room frame: a photo and two other sections. The first is a chart of the living room's temperature in the past 24 hours, the second is my calendar.

The agent finds the sensor and the calendar by their names, tells you what it is about to put where, and waits for your yes. The schedule it is for has to get its pictures from this server already: in **Frames**, open the frame, edit the schedule and choose **This server** as its source.

With a token for pages only, you do that part: edit the schedule, choose the page, and then the photos, the calendar or the Home Assistant entities it shows.

Some more ideas:

> Turn my "Morning" page into a version that works on a black and white frame.

> Make a page for the kitchen with our shopping list, large enough to read from the table, and a place where each frame can show something else.

## Have it build a widget

A widget is one thing on a page, such as a countdown or a chart. Your agent writes it, looks at how it comes out on panels with six colors, four colors and grays, and adds it to your server. It is set up like the skill for pages, with a token of its own.

1. Add the skill.

   **Claude Code**, in a session:

   ```
   /plugin marketplace add aitjcize/esp32-photoframe-server
   /plugin install photoframe-widgets@esp32-photoframe
   /reload-plugins
   ```

   **Codex**, in a terminal. Then start a new session:

   ```bash
   codex plugin marketplace add aitjcize/esp32-photoframe-server
   codex plugin add photoframe-widgets@esp32-photoframe
   ```

   **Another agent that knows skills:** copy the folder [`skills/photoframe-widgets`](../skills/photoframe-widgets).

   **An assistant without skills:** give it the file [WIDGET_FORMAT.md](../skills/photoframe-widgets/WIDGET_FORMAT.md), say what the widget should show, and ask for its three files. Put them in a zip, and add that in **Pages > Widgets > Choose a zip**, which shows pictures of it first.

2. On the server, open **Settings > Security > Access tokens** and generate one that is used by **AI agent, for widgets**.
3. Ask your agent to list the widgets on your server. It tells you a command that ends in `widgets.py login`. Run that in a terminal and enter the address of your server and the token.
4. Ask for a widget:

   > Build a widget that counts the days until our summer holidays, with the number as large as possible.

   > I have a sensor in Home Assistant for the price of electricity in each hour. Make a widget that shows the price now and the cheapest hours today.

   > Copy the to-do widget and make one with larger text, for three items at most.

5. Put it on a page: open one in **Pages**, add the widget, and choose what it shows on each frame. An agent with the skill for pages can do that, too.

A widget can't reach the internet, and gets only the data that is listed with it. Something from a website has to come through Home Assistant, as a sensor there.

Your own widgets are in **Pages > Widgets**, where you can also remove one, or download it to share it. Anyone can install a widget from a public repository on GitHub there.

## What the agent can see and do

What it sees goes to the company behind your agent.

|                                                                                                                                       | For pages | For pages and frames |
| ------------------------------------------------------------------------------------------------------------------------------------- | --------- | -------------------- |
| List, add, change and preview pages. A page it changes looks different on every frame that shows it, from the frame's next picture on | Yes       | Yes                  |
| The names of your pages, what is written on them, and the names, sizes and colors of your frames                                      | Yes       | Yes                  |
| When your frames change their picture, and what they show                                                                             | No        | Yes                  |
| The names of your albums, calendars and Home Assistant entities. A calendar's ID is often an email address                            | No        | Yes                  |
| Choose which page a schedule shows, and what is on it                                                                                 | No        | Yes                  |
| Your photos, what is in your calendars, the values of your sensors, the place for the weather. Previews have made-up examples         | No        | No                   |
| Delete pages, choose AI pictures or web addresses, change any other setting                                                           | No        | No                   |

With a token for widgets, an agent can list your own widgets and the names of the pages that have them, read those and the ones that come with the server, try one with made-up data, and add or replace your own. A widget it replaces changes on every frame that shows it. It sees nothing else, and can't remove one.

To take its access back, revoke the token where you made it.

## Updates

The skills get better along with the server. To update them:

- **Claude Code:** `/plugin marketplace update esp32-photoframe`, then `/plugin update photoframe-pages@esp32-photoframe` and `/plugin update photoframe-widgets@esp32-photoframe`. Or turn on automatic updates in `/plugin` under **Marketplaces**.
- **Codex:** `codex plugin marketplace upgrade esp32-photoframe`, then `codex plugin add photoframe-pages@esp32-photoframe` again, and the same for `photoframe-widgets`.
