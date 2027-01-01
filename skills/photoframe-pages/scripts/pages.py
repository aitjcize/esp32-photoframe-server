#!/usr/bin/env python3
"""Lists, previews and saves the pages of an ESP32 PhotoFrame Server, and puts them on frames."""

import argparse
import base64
import getpass
import http.client
import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request

# The skills for pages and for widgets share it: a login with one is for both
CONFIG = os.path.join(
    os.environ.get("XDG_CONFIG_HOME") or os.path.join(os.path.expanduser("~"), ".config"),
    "photoframe-agent.json",
)
# What to look at without --size: the shapes and inks there are
VIEWS = ((800, 480, "spectra6"), (480, 800, "spectra6"), (1200, 1600, "spectra6"), (400, 300, "bwry"))
INKS = ("spectra6", "bwry", "gc16", "gc4", "bw")


class Failed(Exception):
    """Something to tell the user, without a traceback."""


class StayHere(urllib.request.HTTPRedirectHandler):
    """The token is for this server, and not for where it may point to."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise Failed(f"The server sent us on to {newurl}. Log in again with that address if it is right.")


def connection():
    url, token = os.environ.get("PHOTOFRAME_URL"), os.environ.get("PHOTOFRAME_TOKEN")
    if url and token:
        return url.rstrip("/"), token
    try:
        with open(CONFIG, encoding="utf-8") as f:
            kept = json.load(f)
        return kept["url"], kept["token"]
    except (OSError, ValueError, KeyError, TypeError):
        raise Failed(
            "Not connected to a server yet. The user has to run this in a terminal of their own:\n"
            f'  python3 "{os.path.abspath(__file__)}" login ADDRESS-OF-THE-SERVER'
        ) from None


def call(method, path, body=None, to=None):
    url, token = to or connection()
    request = urllib.request.Request(
        f"{url}/api/{path}",
        method=method,
        data=None if body is None else json.dumps(body).encode(),
        headers={"Authorization": f"Bearer {token}", "Content-Type": "application/json"},
    )
    try:
        with urllib.request.build_opener(StayHere).open(request, timeout=90) as answer:
            return json.loads(answer.read())
    except urllib.error.HTTPError as e:
        if e.code == 401:
            raise Failed("The server doesn't accept the token. It may have been revoked: log in with a new one.") from None
        if e.code == 404 and path in ("widgets", "pages"):
            raise Failed("There are no pages at this address. Is it the server's, and is the server up to date?") from None
        try:
            said = json.loads(e.read())["error"]
        except (ValueError, KeyError, TypeError):
            said = f"status {e.code}"
        raise Failed(f"The server says: {said}") from None
    except ValueError:
        raise Failed(f"{url} answers, but not as an ESP32 PhotoFrame Server does.") from None
    except (OSError, http.client.HTTPException) as e:
        raise Failed(
            f"Can't reach {url}: {getattr(e, 'reason', e)}\n"
            "In a sandbox, this needs the user's permission to use the network."
        ) from None


def ask(question, secret=False):
    if not sys.stdin.isatty():
        return sys.stdin.readline().strip()
    return (getpass.getpass if secret else input)(question).strip()


def login(args):
    url = (args.address or ask("Address of the server, such as http://homeassistant.local:9607: ")).rstrip("/")
    if "://" not in url:
        # The token is never sent in the clear to a server that has https
        raise Failed(f"Start the address with http:// or https://, as in the browser: http://{url}")
    parts = urllib.parse.urlsplit(url)
    if parts.scheme not in ("http", "https") or not parts.hostname:
        raise Failed("That is not an address.")
    token = ask("Access token (it isn't shown while you paste it): ", secret=True)
    if not re.fullmatch(r"[\w.-]+", token):
        raise Failed("That is not an access token.")
    pages = call("GET", "pages", to=(url, token))
    os.makedirs(os.path.dirname(CONFIG), exist_ok=True)
    new = CONFIG + ".new"
    if os.path.exists(new):
        os.remove(new)
    # Only for this user from the start
    with os.fdopen(os.open(new, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w", encoding="utf-8") as f:
        json.dump({"url": url, "token": token}, f)
    os.replace(new, CONFIG)
    print(f"Connected. The server has {len(pages)} pages.")


def frames_of(page):
    return ", ".join(d["name"] for d in page.get("devices") or []) or "no frame"


def list_pages(_):
    for page in call("GET", "pages"):
        print(f"{page['id']}: {page['name']} ({page['layout']}), on {frames_of(page)}")
        for line in own_settings(page):
            print(f"  {line}")


def list_frames(_):
    frames = call("GET", "pages/frames")
    names = {p["id"]: p["name"] for p in call("GET", "pages")}
    for f in frames:
        print(f"{f['name']}: {f['width']}x{f['height']}, {f['display_type'] or 'spectra6'}")
        if not f["rotates"]:
            print("  doesn't change its picture by itself: automatic rotation is off")
        for s in f.get("schedules") or []:
            when = " and ".join(s["cron"] or []) or "never"
            print(f"  schedule {s['id'] or '-'} ({when}): {shown(s, names)}")


def shown(s, names):
    if not s["here"]:
        return "not from this server, so it can't show a page"
    if s.get("page_id"):
        has = "".join(
            f"\n    {'the page itself' if spot == PAGE else spot}: {' '.join(filter(None, [one.get('widget'), compact(one.get('settings') or {})]))}"
            for spot, one in sorted((s.get("spots") or {}).items())
        )
        return f"page {s['page_id']}, {names.get(s['page_id'], 'which is gone')}{has}"
    return f"photos {compact(s['photos'])}" if s.get("photos") else "nothing yet"


# Where the server has a page's own settings, among those of its widgets
PAGE = "*"


def own_value(text):
    return {"true": True, "false": False}.get(text, text)


def own_settings(page):
    for s in page.get("form") or []:
        now = (page.get("settings") or {}).get(s["key"], s.get("default"))
        options = ", ".join(s.get("options") or ["true", "false"])
        yield f"{s['key']}: {s['label']} (one of {options}; {compact(now).strip(chr(34))} unless a frame has another)"


def compact(value):
    return json.dumps(value, ensure_ascii=False)


def frame_called(name):
    frames = call("GET", "pages/frames")
    for f in frames:
        if f["name"].casefold() == name.casefold():
            return f
    raise Failed(f"There is no frame called {name}. There are: {', '.join(f['name'] for f in frames) or 'none'}.")


def frame_named(name, inks):
    f = frame_called(name)
    return f["width"], f["height"], inks or f["display_type"] or "spectra6"


def list_widgets(_):
    known = call("GET", "widgets")
    home = known.get("home_assistant", True)
    for w in known["widgets"]:
        if not home and any(s["type"] == "ha_entity" for s in w.get("settings") or []):
            continue
        # "photo" is the main photo of a layout, not for HTML
        print(f"{w['id']}: {w['description']}\n  forms: {', '.join(s for s in w['sizes'] if s != 'photo')}")
        for s in w.get("settings") or []:
            if s["type"] in ("photos", "place", "calendar", "ha_entity"):
                what = {"ha_entity": "an entity", "photos": "photos", "place": "a place", "calendar": "a calendar"}[s["type"]]
                if s.get("domain"):
                    what += " of " + ", ".join(s["domain"])
                if s.get("multiple"):
                    what = "a list: " + what
                print(f"  {s['key']}: chosen on each frame ({what}{'' if s.get('required') else ', or none'})")
                continue
            more = [s["type"].replace("date_format", "such as Monday, January 2")]
            if s.get("options"):
                more.append("one of " + ", ".join(s["options"]))
            more += [f"{k} {s[k]}" for k in ("min", "max", "default") if s.get(k) is not None]
            print(f"  {s['key']}: {s['label']} ({', '.join(more)})")
    if not home:
        print("There are also widgets for Home Assistant, but the server isn't connected to it: the user can do that under Settings in its web page.")


def page_of(number):
    for page in call("GET", "pages"):
        if page["id"] == number:
            return page
    raise Failed(f"There is no page {number}.")


def html(args):
    page = page_of(args.page)
    if page["layout"] != "html":
        page = call("POST", "pages/html", {k: page.get(k) for k in ("layout", "items", "settings")})
    print(page["html"].rstrip("\n"))


def read(name):
    try:
        with open(name, encoding="utf-8") as f:
            return f.read()
    except (OSError, UnicodeDecodeError) as e:
        raise Failed(f"Can't read {name}: {e}") from None


def size(text):
    found = re.fullmatch(r"(\d{2,4})x(\d{2,4})", text)
    if not found:
        raise argparse.ArgumentTypeError("a size is written as 800x480")
    return int(found[1]), int(found[2])


def preview(args):
    page = {"layout": "html", "html": read(args.file), "settings": {}}
    for given in args.set or []:
        key, equals, value = given.partition("=")
        if not equals or "." in key:
            raise Failed(f"Write --set {given} as SETTING=VALUE, for a <setting> of the page. Widgets have examples here.")
        if not re.search(rf"""<setting\s(?:[^>]*\s)?id\s*=\s*["']?{re.escape(key)}["'\s>]""", page["html"], re.I):
            raise Failed(f"The page has no <setting> with the id {key}.")
        page["settings"][key] = own_value(value)
    folder = args.out or os.path.join(os.path.dirname(os.path.abspath(args.file)), "preview")
    os.makedirs(folder, exist_ok=True)
    views = [frame_named(name, args.inks) for name in args.frame or []]
    views += [(*s, args.inks or "spectra6") for s in args.size or []]
    for width, height, inks in [] if views else VIEWS:
        views.append((width, height, args.inks or inks))
    for width, height, inks in views:
        drawn = call(
            "POST", "layout-preview", {"width": width, "height": height, "display_type": inks, "page": page}
        )
        name = "-".join([os.path.splitext(os.path.basename(args.file))[0], *re.findall(r"[\w.]+", " ".join(args.set or []))])
        picture = os.path.join(folder, f"{name}-{width}x{height}-{inks}.jpg")
        with open(picture, "wb") as f:
            f.write(base64.b64decode(drawn["image"]))
        print(picture)
        for box in drawn["boxes"]:
            x, y, w, h = (round(box[k]) for k in ("x", "y", "width", "height"))
            print(f"  {box.get('id')}: {w}x{h} at {x},{y}")
            if x < -1 or y < -1 or x + w > width + 1 or y + h > height + 1:
                print(f"  ! {box.get('id')} goes over the edge of the frame")
        for unseen in drawn.get("unseen") or []:
            print(f"  ! {unseen} takes no space: give it a height, or a place in a grid or a flexbox that has one")


def save(args):
    body = {"name": args.name, "layout": "html", "html": read(args.file)}
    if args.page is None:
        if not args.name:
            raise Failed("A new page needs a --name.")
        saved = call("POST", "pages", body)
        print(f"Added page {saved['id']}: {saved['name']}. It isn't on a frame yet.")
        return
    page = page_of(args.page)
    body["name"] = args.name or page["name"]
    saved = call("PUT", f"pages/{args.page}", body)
    print(f"Changed page {saved['id']}: {saved['name']}, on {frames_of(page)}. Frames show it from their next picture on.")


def list_entities(args):
    path = "home-assistant/entities"
    if args.domain:
        path += "?" + urllib.parse.urlencode({"domain": args.domain})
    found = call("GET", path)
    if not found["connected"]:
        raise Failed("The server isn't connected to Home Assistant. The user can do that in its web page, under Settings.")
    words = [w.casefold() for w in args.words]
    entities = [e for e in found["entities"] if all(w in f"{e['id']} {e['name']}".casefold() for w in words)]
    for e in entities:
        print(f"{e['id']}: {e['name']}")
    if not entities:
        print(f"None of {len(found['entities'])} entities has all of these words.")


def list_choices(_):
    found = call("GET", "pages/choices")
    print("Calendars:")
    for c in found["calendars"]:
        print(f"  {c['name']}: {compact({'id': c['id'], 'connection_id': c['connection_id']})}")
    if not found["calendars"]:
        print("  none")
    print("  Those of Home Assistant, for core/ha-calendar, are in: entities --domain calendar")
    print("Photos, with album_ids for some albums only:")
    for p in found["photos"]:
        print(f"  {p['name']}: {compact({k: p[k] for k in ('source', 'connection_id') if k in p})}")
        for a in p["albums"]:
            print(f"    album {a['id']}: {a['name']} ({a['photos']} photos)")
    for problem in found["problems"]:
        print(f"! {problem}")


def list_places(args):
    for p in call("GET", "weather/places?" + urllib.parse.urlencode({"q": " ".join(args.name)})):
        more = ", ".join(p[k] for k in ("region", "country") if p.get(k))
        print(f"{p['name']}, {more}: {compact({'lat': p['lat'], 'lon': p['lon'], 'name': p['name']})}")


def value_of(text):
    if text[:1] not in ("{", "["):
        return text
    try:
        return json.loads(text)
    except ValueError as e:
        raise Failed(f"This is not JSON: {text} ({e})") from None


def show(args):
    spots = {}
    for given in args.widget or []:
        spot, equals, widget = given.partition("=")
        if not equals:
            raise Failed(f"Write --widget {given} as ID=WIDGET.")
        spots.setdefault(spot, {})["widget"] = widget
    for given in args.set or []:
        where, equals, value = given.partition("=")
        spot, dot, key = where.rpartition(".")
        if not equals:
            raise Failed(f"Write --set {given} as ID.SETTING=VALUE, or SETTING=VALUE for one of the page itself.")
        value = value_of(value) if dot else own_value(value)
        spots.setdefault(spot if dot else PAGE, {}).setdefault("settings", {})[key] = value
    frame = frame_called(args.frame)
    here = [s["id"] for s in frame.get("schedules") or [] if s["here"]]
    schedule = args.schedule
    if schedule is None:
        if len(here) != 1:
            raise Failed(
                f"{frame['name']} has {len(here)} schedules that get their pictures from this server. "
                + ("Say which with --schedule." if here else "The user has to choose This server as the source of one.")
            )
        schedule = here[0]
    elif schedule == "-":
        schedule = ""
    now = call("PUT", f"pages/{args.page}/frames/{frame['id']}", {"schedule": schedule, "spots": spots})
    print(f"{frame['name']}, schedule {schedule or '-'}: {shown({**now, 'here': True}, {args.page: page_of(args.page)['name']})}")
    print("It shows this from its next picture on.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True, metavar="command")
    p = commands.add_parser("login", help="connect to a server; for the user, in a terminal")
    p.add_argument("address", nargs="?", help="of the server, such as http://homeassistant.local:9607; asked for without it")
    p.set_defaults(run=login)
    commands.add_parser("list", help="list the pages and the frames that show them").set_defaults(run=list_pages)
    commands.add_parser("frames", help="list the frames, their sizes and inks, and what they show").set_defaults(run=list_frames)
    commands.add_parser("widgets", help="list the widgets and their settings").set_defaults(run=list_widgets)
    p = commands.add_parser("html", help="print a page as HTML")
    p.add_argument("page", type=int, help="its number, from list")
    p.set_defaults(run=html)
    p = commands.add_parser("preview", help="draw a page with example data, on four common frames without --frame or --size")
    p.add_argument("file", help="the page's HTML")
    p.add_argument("--frame", action="append", help="as this frame shows it, by its name; can be repeated")
    p.add_argument("--size", type=size, action="append", help="such as 800x480; can be repeated")
    p.add_argument("--inks", choices=INKS, help="of the frame: six colors, four colors, 16 or 4 grays, black and white")
    p.add_argument("--set", action="append", metavar="SETTING=VALUE", help="a choice for one of the page's own settings; can be repeated")
    p.add_argument("--out", help="folder for the pictures; preview, next to the file, without it")
    p.set_defaults(run=preview)
    p = commands.add_parser("save", help="add a page, or change one")
    p.add_argument("file", help="the page's HTML")
    p.add_argument("--name", help="what the page is called")
    p.add_argument("--page", type=int, help="the number of the page to change; a new one without it")
    p.set_defaults(run=save)
    p = commands.add_parser("entities", help="list the entities of Home Assistant")
    p.add_argument("words", nargs="*", help="only those with all of these in the name or ID")
    p.add_argument("--domain", help="only of these kinds, such as sensor,binary_sensor")
    p.set_defaults(run=list_entities)
    commands.add_parser("choices", help="list the calendars, and where photos can come from").set_defaults(run=list_choices)
    p = commands.add_parser("places", help="find a town, for the weather")
    p.add_argument("name", nargs="+")
    p.set_defaults(run=list_places)
    p = commands.add_parser("show", help="put a page on a frame, and say what it has there")
    p.add_argument("page", type=int, help="its number, from list")
    p.add_argument("--frame", required=True, help="the frame's name")
    p.add_argument("--schedule", help="its ID, from frames; not needed if there is one")
    p.add_argument("--set", action="append", metavar="ID.SETTING=VALUE", help="what a widget shows, or SETTING=VALUE for one of the page itself; can be repeated")
    p.add_argument("--widget", action="append", metavar="ID=WIDGET", help="what a placeholder is, or none; can be repeated")
    p.set_defaults(run=show)
    args = parser.parse_args()
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8")  # Not what Windows has
    args.run(args)


if __name__ == "__main__":
    try:
        main()
    except Failed as e:
        sys.exit(str(e))
    except KeyboardInterrupt:
        sys.exit(1)
