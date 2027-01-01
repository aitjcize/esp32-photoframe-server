# Setting up photo sources

How to connect each source of the [ESP32 PhotoFrame Server](../README.md). All of them are
set up in the dashboard's **Photos** tab, except where noted. Then choose the
source for a frame in its settings, under **Auto rotate**.

- [Gallery](#gallery)
- [Telegram bot](#telegram-bot)
- [Google Photos](#google-photos)
- [Google Calendar](#google-calendar)
- [Immich](#immich)
- [Synology Photos](#synology-photos)
- [Nextcloud Memories](#nextcloud-memories)
- [Unsplash and Pexels](#unsplash-and-pexels)
- [AI generation](#ai-generation)
- [Web addresses](#web-addresses)

## Gallery

The Gallery is the server's own photo store: uploads from the dashboard and photos sent to the Telegram bot. Albums are folders inside it.

1. Open **Gallery** in the **Photos** tab and scroll to **Albums** below the photos. Type a name and click **Add**.
2. Select an album chip above the photos and click **Upload to** *album name* to upload into it. The folder button on a photo moves it to another album, or out of every album.
3. In its settings (**Frames** tab), a frame on the Gallery source shows the whole gallery (**All gallery photos**, unfiled photos included) or only the albums you tick. A connection or album some frame draws from cannot be deleted until that frame's source is changed; the dashboard names the frames.
4. Deleting an album offers to keep its photos (they stay in the gallery, unfiled) or to delete them too.

## Telegram bot

A Telegram bot is an optional way to add photos to the **Gallery** source — send a photo to the bot and it's uploaded to your gallery.

1. Create a new bot via [@BotFather](https://t.me/botfather) and copy its **Bot Token**.
2. Open **Gallery** in the **Photos** tab, scroll below the photos, enter the **Telegram bot token** and save.
3. Send a photo (or `/start`) to your bot. The first chat to write to it becomes the bot's owner; photos from any other chat are refused, since anyone can find a bot by its username. To let more chats send photos (a family group, another phone), add their chat IDs under **Allowed chats** in the same section; a refused chat is told its ID. Each chat can send up to 20 photos an hour.
4. Photos are added to the Gallery, and frames using the Gallery source will show them. With albums set up, **Upload to album** in the same section chooses which album the bot files photos under.

## Google Photos

> [!IMPORTANT]
> **Google OAuth Restriction**: Google does not allow `.local` domains or private IP addresses in OAuth redirect URIs. If running on Home Assistant, you must use one of these methods:
> - **Port Forwarding** (recommended for one-time setup): `ssh -L 9607:localhost:9607 root@homeassistant.local -p 22222`
> - **Public Domain**: Use a domain name with Cloudflare Tunnel or similar

### Steps

1. **Create OAuth Credentials**:
   - Go to [Google Cloud Console](https://console.cloud.google.com/)
   - Create a new project or select an existing one
   - Enable the **Google Photos Picker API**
   - Go to **Credentials** → **Create Credentials** → **OAuth 2.0 Client ID**
   - Application type: **Web application**
   - **Authorized JavaScript Origins**: `http://localhost:9607`
   - **Authorized Redirect URIs**: `http://localhost:9607/api/auth/google/callback`
   - Click **Create** and save your Client ID and Client Secret

2. **Configure the Server**:
   - If running on Home Assistant, set up port forwarding first:
     ```bash
     ssh -L 9607:localhost:9607 root@homeassistant.local -p 22222
     ```
   - Access the dashboard at `http://localhost:9607`
   - Go to **Settings** → **General** → **Google**
   - Enter your **Client ID** and **Client secret** and click **Save credentials**

3. **Connect a Google account**:
   - In the **Photos** tab, click **Add source**, choose **Google Photos**, give the
     connection a name (for example the account's owner) and click **Sign in
     with Google**
   - You'll be redirected to Google OAuth (sign in if needed) and back to the
     new connection's card
   - The card shows which account is connected; rename it with the pencil if you like
   - Repeat for every Google account whose photos the frame should show — one
     set of OAuth credentials serves all of them

4. **Import Photos**:
   - Click **Add photos via Google** with the account open in the
     **Photos** tab
   - Select the photos you want to display and click **Add** to import them

5. **After Setup**:
   - Each account's OAuth token is saved on its connection
   - You can close the SSH tunnel (if used)
   - Access the server normally via Home Assistant ingress or `http://homeassistant.local:9607`
   - Re-authentication is only needed if you revoke access; adding more photos
     just needs the picker

## Google Calendar

Pages can show today's events of a Google Calendar, over a photo, beside it or on a card. Calendar accounts are separate from Google Photos accounts and share the same OAuth client.

1. Enter the **Client ID** and **Client secret** under **Settings** → **General** → **Google** (the same ones Google Photos uses).
2. Open **Settings** → **Calendar**, click **Add Google account**, name it and click **Sign in with Google**. Repeat for every account whose calendar a frame should show.
3. In the frame's settings, under **Auto rotate**, choose **Page** as the source and a page with a calendar, such as **Photo with info overlay**. Then click **Calendar** in the list below it and pick the calendar.

## Immich

1. In the **Photos** tab, click **Add source** and choose **Immich**.
2. Name the connection and enter your **Server URL** (e.g., `https://immich.example.com`) and an **API key** (in Immich: **Account Settings** → **API Keys**).
3. Click **Connect** to validate, then choose the albums to sync on the connection's card — or the **All Photos**, **Favorites**, or **Memories** views.
4. Click **Sync now** to import.
5. Repeat with **Add source** for a second Immich server. Each connection keeps its own albums and schedule. In the frame's settings a frame picks one server as its source and then some of its albums, or **Any Immich connection** to draw from every server; the album picker then lists all their albums, prefixed with the connection name.

## Synology Photos

1. In the **Photos** tab, click **Add source** and choose **Synology Photos**.
2. Name the connection and enter your **NAS URL** (e.g., `https://192.168.1.10:5001`), **Account**, and **Password**, then click **Connect**.
3. If using 2FA, the dialog asks for the **OTP Code**; enter it and click **Connect** again.
4. Click **Refresh albums** and pick the albums to sync. Albums other DSM users shared with your account are listed too, badged **Shared with me**. **All Photos** syncs the whole Personal Space, and under **Folders to sync** you can pick folders instead; a folder includes its subfolders. Album and photo listings are paged, so large libraries (hundreds of albums, thousands of photos per album) sync in full.
5. Click **Sync now** to import metadata, or enable **Sync automatically** to keep it current.
6. Repeat with **Add source** for a second NAS or account; each connection has its own albums and schedule. In the frame's settings a frame picks one connection as its source, or **Any Synology Photos connection** to draw from all of them.

> [!NOTE]
> Shared Space (FotoTeam) folders can't be picked as a source yet — see [#55](https://github.com/aitjcize/esp32-photoframe-server/issues/55). Photos from the Shared Space do sync when they are in an album.

## Nextcloud Memories

Requires the [Memories](https://apps.nextcloud.com/apps/memories) app on your Nextcloud, with its index built (Memories' admin page, or `occ memories:index`).

1. In the **Photos** tab, click **Add source** and choose **Nextcloud Memories**.
2. Enter your **Nextcloud URL** (e.g., `https://cloud.example.com`, including any sub-path such as `/nextcloud`) and click **Sign in with Nextcloud**.
3. Your Nextcloud's login page opens in a new tab (Nextcloud [Login Flow v2](https://docs.nextcloud.com/server/latest/developer_manual/client_apis/LoginFlow/index.html)). Sign in and grant access. You can instead scan the QR code shown in the dashboard with your phone, or copy the link into another browser. The server never sees your password: Nextcloud issues it an app password named "ESP32 PhotoFrame Server", which you can revoke under **Personal settings** → **Security** → **Devices & sessions**, or with **Sign out** on the connection's card.
4. Once access is granted, choose the albums to sync on the connection's card — or the **All Photos**, **Favorites**, or **On this day** views. Albums other users shared with you are listed and marked as such.
5. Click **Sync now** to import. HEIC photos are converted by Memories on download; videos and RAW files are skipped.

As with Immich, each Nextcloud connection keeps its own albums and schedule, and a frame can draw from one connection or from **Any Nextcloud Memories connection**.

## Unsplash and Pexels

Turn any topic into a rotating album of free stock photography — great for a themed or black-and-white art frame.

1. **Get a free API key**:
   - **Unsplash**: create an app at [unsplash.com/developers](https://unsplash.com/developers) and copy the **Access Key** (the Secret Key is not needed).
   - **Pexels**: request a key at [pexels.com/api](https://www.pexels.com/api/).
2. In the **Photos** tab, click **Add source**, choose **Unsplash** or **Pexels**, name the connection, paste the key and click **Connect**. A second key is another **Add source**, with its own topics.
3. Add one or more **topics** (e.g., `black and white`, `mountains`, `minimalist`). Each topic becomes a synced album and saves automatically.
4. Click **Sync now** to import, then assign the source (and specific topics) to a frame in the **Frames** tab.

## AI generation

Generate unique AI artwork for your photo frame using OpenAI or Google Gemini.

1. **Get an API Key**:
   - **OpenAI**: Get your key at [platform.openai.com/api-keys](https://platform.openai.com/api-keys)
   - **Google Gemini**: Get your key at [aistudio.google.com/app/apikey](https://aistudio.google.com/app/apikey)

2. **Configure API Keys**:
   - Go to **Settings** → **General** → **AI generation**
   - Enter your API key(s) and click **Save API keys**

3. **Configure Per-Frame**:
   - In the **Frames** tab, click the frame you want to configure
   - In its **AI generation** tab, select a provider (OpenAI or Google Gemini) under **Server-side AI generation**
   - Choose a model and enter a prompt describing the images you want
   - Click **Save**
   - A schedule that shows **AI generation** can have a prompt, provider and model of its own: change them in its dialog (**Auto rotate** tab)

4. **Available Models**:
   - **OpenAI**: GPT Image 2.6 Flare, GPT Image 2.6 Sunburst, GPT Image 2.5 Flare
   - **Google Gemini**: Nano Banana 3, Nano Banana 2.1, Gemini 3.1 Flash Lite Image, Gemini 3 Pro Image

## Web addresses

Shows pictures from anywhere on the web, such as a camera's snapshot or a weather map.

1. Edit a frame in the **Frames** tab and open **Auto rotate**, then one of its schedules.
2. Under **Source**, choose **This server**, then **Web addresses** under **Source on this server**.
3. Enter the address of the picture. With several, one on each line, one of them is picked at random each time.
