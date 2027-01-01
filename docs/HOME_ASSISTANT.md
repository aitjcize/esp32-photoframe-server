# Home Assistant

The server works without Home Assistant. If you have it, they go together in two ways, and you can use either one alone:

|                                   | What you get                                                                                         | What it needs                                                                                         |
| --------------------------------- | ---------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| **Home Assistant on your frames** | Pages with charts, values, to-do lists, calendars and cameras of Home Assistant, next to your photos | This server, connected to Home Assistant                                                              |
| **Your frames in Home Assistant** | Battery levels and settings of your frames, and their pictures in your automations                   | The [ESP32 PhotoFrame integration](https://github.com/aitjcize/ha-esp32-photoframe) in Home Assistant |

With both, the server can also wake sleeping frames through Home Assistant's Bluetooth adapters and proxies, on [frames that support it](FRAMES.md#through-home-assistants-bluetooth-proxies).

## Connect the server

**As a Home Assistant add-on** it is connected already. There is nothing to enter.

**Anywhere else**, such as in Docker, on a NAS or in Proxmox, it needs an address and a token:

1. In Home Assistant, click your name at the bottom of the sidebar and open the **Security** tab.
2. Under **Long-lived access tokens**, click **Create token**, give it a name such as `PhotoFrame`, and copy it. Home Assistant shows it only once.
3. On the server, open **Settings > General > Home Assistant**. Enter the address you open Home Assistant at, such as `http://192.168.1.20:8123`, and the token.
4. Click **Save and check**.

If the server can't reach `homeassistant.local`, use the IP address: names that end in `.local` often don't work inside a container.

The server only reads from Home Assistant, and asks it to wake frames. A token can do all that your user can, though, so you may want to create it with a user of its own that isn't an administrator. To take the access back, delete the token where you made it.

## Show it on a frame

1. In **Pages**, add a page or open one, and click **Add widget**.
2. Choose one of these. While the server isn't connected, they are left out, and **Connect Home Assistant** is there in their place.

   | Widget                  | Shows                                          |
   | ----------------------- | ---------------------------------------------- |
   | Value                   | One value, such as a temperature               |
   | List of values          | Several, one below the other                   |
   | Chart                   | A sensor over the past hours or days           |
   | To-do list              | What is still to do, such as the shopping list |
   | Home Assistant calendar | The next days of a calendar                    |
   | Camera                  | A picture of a camera                          |

3. In **Frames**, open the frame, edit a schedule, and choose the page as its source. That is where you choose the sensor, list or calendar, so each frame can have its own.

A frame shows what was true when it fetched the picture. For newer values, have it change its picture more often, which takes more battery.

An [AI agent](AI_AGENTS.md) can make such a page for you, too.
