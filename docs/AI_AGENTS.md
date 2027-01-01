# Have an AI agent make your pages

Tell Claude Code, Codex or another AI agent what you would like to see on your frame, and it designs the page, looks at how it comes out on e-paper, and saves it to your server. If you like, it also puts the page on a frame with the right sensors, calendar and photos. It learns how from a skill, which is a folder of instructions: [`skills/photoframe-pages`](../skills/photoframe-pages/SKILL.md).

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

To take its access back, revoke the token where you made it.

## Updates

The skill gets better along with the server. To update it:

- **Claude Code:** `/plugin marketplace update esp32-photoframe`, then `/plugin update photoframe-pages@esp32-photoframe`. Or turn on automatic updates in `/plugin` under **Marketplaces**.
- **Codex:** `codex plugin marketplace upgrade esp32-photoframe`, then `codex plugin add photoframe-pages@esp32-photoframe` again.
