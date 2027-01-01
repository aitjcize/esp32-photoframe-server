#!/usr/bin/env python3
"""Checks, previews and installs widgets for an ESP32 PhotoFrame Server."""

import argparse
import base64
import getpass
import http.client
import io
import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request
import uuid
import zipfile

# The skills for pages and for widgets share it: a login with one is for both
CONFIG = os.path.join(
    os.environ.get("XDG_CONFIG_HOME") or os.path.join(os.path.expanduser("~"), ".config"),
    "photoframe-agent.json",
)
# All the files a widget has. The last two it can do without
FILES = ("widget.yaml", "widget.html", "sample.json", "README.md", "LICENSE")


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


def call(method, path, files=None, fields=None, to=None, raw=False):
    """Files are (name, bytes), sent as a form with the fields."""
    url, token = to or connection()
    headers, data = {"Authorization": f"Bearer {token}"}, None
    if files:
        edge = uuid.uuid4().hex
        parts = [f'Content-Disposition: form-data; name="{k}"\r\n\r\n{v}'.encode() for k, v in (fields or {}).items()]
        parts += [
            f'Content-Disposition: form-data; name="file"; filename="{name}"\r\n\r\n'.encode() + content
            for name, content in files
        ]
        data = b"".join(b"--" + edge.encode() + b"\r\n" + part + b"\r\n" for part in parts) + f"--{edge}--\r\n".encode()
        headers["Content-Type"] = f"multipart/form-data; boundary={edge}"
    request = urllib.request.Request(
        f"{url}/api/{path}",
        method=method,
        data=data,
        headers=headers,
    )
    try:
        with urllib.request.build_opener(StayHere).open(request, timeout=300) as answer:
            return answer.read() if raw else json.loads(answer.read())
    except urllib.error.HTTPError as e:
        if e.code == 401:
            raise Failed("The server doesn't accept the token. It may have been revoked: log in with a new one.") from None
        if e.code == 404 and path in ("widgets/installed", "widgets/try"):
            raise Failed("There are no widgets at this address. Is it the server's, and is the server up to date?") from None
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
    have = call("GET", "widgets/installed", to=(url, token))["widgets"]
    os.makedirs(os.path.dirname(CONFIG), exist_ok=True)
    new = CONFIG + ".new"
    if os.path.exists(new):
        os.remove(new)
    # Only for this user from the start
    with os.fdopen(os.open(new, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w", encoding="utf-8") as f:
        json.dump({"url": url, "token": token}, f)
    os.replace(new, CONFIG)
    print(f"Connected. The server has {len(have)} widgets of your own.")


def zipped(folder, sample=None):
    """With another file as its sample.json, if there is one."""
    if not os.path.isfile(os.path.join(folder, FILES[0])):
        raise Failed(f"There is no {FILES[0]} in {folder}.")
    out = io.BytesIO()
    with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as z:
        for name in FILES:
            file = sample if sample and name == "sample.json" else os.path.join(folder, name)
            if os.path.isfile(file):
                z.write(file, name)
            elif file == sample:
                raise Failed(f"There is no {sample}.")
    return ("widget.zip", out.getvalue())


def list_widgets(_):
    have = call("GET", "widgets/installed")
    for w in have["widgets"]:
        print(f"{w['id']} {w['version']}: {w['name']}, on {', '.join(w['pages']) or 'no page'}")
    for w in have["broken"]:
        print(f"{w['id']} can't be used: {w['error']}")
    if not have["widgets"] and not have["broken"]:
        print("None of the user's own yet.")


def get(args):
    folder = args.folder or args.id.rpartition("/")[2]
    if not re.fullmatch(r"[a-z0-9-]+/[a-z0-9-]+", args.id):
        raise Failed("Name it as author/name, such as core/ha-chart.")
    if os.path.exists(folder) and (not os.path.isdir(folder) or os.listdir(folder)):
        raise Failed(f"{folder} is there already. Name a new folder.")
    try:
        z = zipfile.ZipFile(io.BytesIO(call("GET", f"widgets/{args.id}/zip", raw=True)))
    except zipfile.BadZipFile:
        raise Failed("That was no widget. Is the address you logged in with the server's?") from None
    with z:
        os.makedirs(folder, exist_ok=True)
        for one in z.namelist():
            # Nothing else, and not to where its name may point
            name = one.rpartition("/")[2]
            if name in FILES:
                with open(os.path.join(folder, name), "wb") as f:
                    f.write(z.read(one))
    print(f"{args.id} is in {folder}. Before you preview or install it, give it an id of its own in widget.yaml, such as local/my-widget.")


def tell(problems):
    for p in problems:
        print(f"! {p['where']}: {p['message']}")


def wait():
    print("The server draws it, which takes up to a minute or two.", file=sys.stderr)


def check(args):
    widget = zipped(args.folder, args.sample)
    wait()
    problems = call("POST", "widgets/try", [widget])["problems"]
    tell(problems)
    if problems:
        sys.exit(1)
    print("Nothing wrong.")


def preview(args):
    widget = zipped(args.folder, args.sample)
    wait()
    tried = call("POST", "widgets/try", [widget], {"pictures": "all" if args.all else "some"})
    folder = args.out or os.path.join(args.folder, "preview")
    os.makedirs(folder, exist_ok=True)
    for one in tried["pictures"]:
        picture = os.path.join(folder, os.path.basename(one["name"]))
        with open(picture, "wb") as f:
            f.write(base64.b64decode(one["image"]))
        print(picture)
    tell(tried["problems"])
    if tried["problems"]:
        sys.exit(1)


def install(args):
    one = call("POST", "widgets/install", [zipped(args.folder)], {"replace": "true" if args.replace else "false"})
    print(f"Installed {one['name']} {one['version']} ({one['id']}).")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(required=True, metavar="command")
    p = commands.add_parser("login", help="connect to a server; for the user to run in a terminal")
    p.add_argument("address", nargs="?", help="of the server, such as http://homeassistant.local:9607; asked for without it")
    p.set_defaults(run=login)
    commands.add_parser("list", help="list the user's own widgets on the server").set_defaults(run=list_widgets)
    p = commands.add_parser("get", help="copy a widget from the server into a folder, to learn from it or change it")
    p.add_argument("id", help="such as core/ha-chart or local/my-widget")
    p.add_argument("folder", nargs="?", help="a new one; the widget's name without it")
    p.set_defaults(run=get)
    p = commands.add_parser("check", help="find mistakes: draws it in every size on every kind of panel")
    p.add_argument("folder", help="the widget's")
    p.add_argument("--sample", help="a file to use in place of the widget's sample.json")
    p.set_defaults(run=check)
    p = commands.add_parser("preview", help="draw it as panels show it, and check it")
    p.add_argument("folder", help="the widget's")
    p.add_argument("--all", action="store_true", help="on every kind of panel, both ways")
    p.add_argument("--sample", help="a file to use in place of the widget's sample.json")
    p.add_argument("--out", help="folder for the pictures; preview, in the widget's folder, without it")
    p.set_defaults(run=preview)
    p = commands.add_parser("install", help="add it to the server, for the user's pages")
    p.add_argument("folder", help="the widget's")
    p.add_argument("--replace", action="store_true", help="in place of the one there, on all pages that have it")
    p.set_defaults(run=install)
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
