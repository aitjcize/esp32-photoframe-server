# Have an AI agent make your pages

Tell Claude Code, Codex or another AI agent what you would like to see on your frame, and it designs the page, looks at how it comes out on e-paper, and saves it to your server. It learns how from a skill, which is a folder of instructions: [`skills/photoframe-pages`](../skills/photoframe-pages/SKILL.md).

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

1. On the server, open **Settings > Security > Access tokens**. Enter a name, choose **AI agent, for pages** under **Used by**, and click **Generate**. Copy the token.
2. Ask your agent to list the pages of your frame. It tells you a command to run in a terminal, which ends in `pages.py login`.
3. Run that and enter the address of your server, such as `http://homeassistant.local:9607`, and the token.

Don't paste the token into the chat. The command keeps it on your computer, in `~/.config/photoframe-pages.json`, which only you can read.

Codex asks for your permission when a command uses the network. It needs it to reach your server.

## 3. Ask for a page

> Make a page for the 7-inch frame in the hall: a photo on the left, and on the right today's date, the weather and what is on our calendar. Calm colors.

The agent shows you how it looks and asks before it saves. Say what you would like to be different until it is right.

Then put it on your frame: in **Frames**, open the frame, edit a schedule, and choose the page as its source. That is also where you choose the photos, the calendar or the Home Assistant entities it shows.

Some more ideas:

> Turn my "Morning" page into a version that works on a black and white frame.

> Make a page for the kitchen with our shopping list, large enough to read from the table, and a place where each frame can show something else.

## What the agent can see and do

- It can list, add, change and preview pages. A page it changes looks different on every frame that shows it, from the frame's next picture on.
- It can't delete pages, put them on a frame, or change any setting.
- It sees the names of your pages, what is written on them, and the names, sizes and colors of your frames.
- It doesn't see your photos, calendars, place or Home Assistant. Its previews have made-up examples in their place.

To take its access back, revoke the token where you made it.

## Updates

The skill gets better along with the server. To update it:

- **Claude Code:** `/plugin marketplace update esp32-photoframe`, then `/plugin update photoframe-pages@esp32-photoframe`. Or turn on automatic updates in `/plugin` under **Marketplaces**.
- **Codex:** `codex plugin marketplace upgrade esp32-photoframe`, then `codex plugin add photoframe-pages@esp32-photoframe` again.
