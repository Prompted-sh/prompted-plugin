"""The window: a local web page, served on 127.0.0.1 only, shown in a native window.

Only this installer's window may talk to it: every request must carry the secret made at start-up,
and the Host header must be this server, so another web page open in a browser can't drive it.
"""

import json
import mimetypes
import os
import secrets
import shutil
import subprocess
import threading
import webbrowser
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from . import paths, system

UI = os.path.join(os.path.dirname(os.path.abspath(__file__)), "ui")


# What the agent runs to tell the open window that an account works. Written at start-up, see agent_bridge.
HELPER_COMMAND = os.path.join(paths.BIN, "prompted-connected").replace(paths.USER, "~", 1)

HELPER = r"""#!/bin/sh
# Tells the open Prompted installer window that an account now works. Written by the installer;
# an agent runs it after it has used the service. Usage: prompted-connected <id> "<detail>"
f="%(env)s"
[ -f "$f" ] || { echo "The Prompted installer window is not open, nothing to tell it."; exit 1; }
. "$f"
id=$(printf %%s "$1" | LC_ALL=C tr -cd 'a-z0-9_-')
detail=$(printf %%s "$2" | LC_ALL=C tr -d '"\\\000-\037' | cut -c1-80)
if curl -fsS -m 10 -X POST -H "X-Prompted-Callback: $PROMPTED_CALLBACK" -H "Content-Type: application/json" \
     --data "{\"id\":\"$id\",\"detail\":\"$detail\"}" "http://127.0.0.1:$PROMPTED_PORT/api/agent/connected" >/dev/null; then
  echo "Done: the Prompted installer now shows $id as connected."
else
  echo "Could not reach the Prompted installer window (it may be closed). Nothing else to do."
  exit 1
fi
"""


def agent_bridge(port, token):
    """Lets an agent tell this window that an account works, and nothing else.

    The agent runs ~/.prompted/bin/prompted-connected, which reads the port and a token of its own
    from ~/.prompted/run/window.env (readable by this user only). That token is not the window's key:
    it opens one endpoint, which can only mark a connection as working.
    """
    if paths.WINDOWS:
        return None  # TODO: a .cmd helper; until then Windows buyers skip or use the agent alone
    os.makedirs(paths.RUN, exist_ok=True)
    env = os.path.join(paths.RUN, "window.env")
    fd = os.open(env, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as handle:
        handle.write("PROMPTED_PORT=%d\nPROMPTED_CALLBACK=%s\n" % (port, token))
    os.makedirs(paths.BIN, exist_ok=True)
    helper = os.path.join(paths.BIN, "prompted-connected")
    with open(helper, "w", encoding="utf-8") as handle:
        handle.write(HELPER % {"env": env})
    os.chmod(helper, 0o755)
    return env


def serve(installer, mode, closing=None):
    """Serves the installer's page and API until the window closes, or `closing` is set."""
    key = secrets.token_urlsafe(24)
    callback = secrets.token_urlsafe(24)
    closing = closing or threading.Event()
    focus = {"window": None}

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def _send(self, code, body, kind="application/json"):
            data = body if isinstance(body, bytes) else json.dumps(body).encode("utf-8")
            self.send_response(code)
            self.send_header("Content-Type", kind)
            self.send_header("Cache-Control", "no-store")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def _allowed(self):
            host_ok = self.headers.get("Host") == "127.0.0.1:%d" % port
            return host_ok and secrets.compare_digest(self.headers.get("X-Prompted-Key", ""), key)

        def _agent_connected(self):
            host_ok = self.headers.get("Host") == "127.0.0.1:%d" % port
            if not (host_ok and secrets.compare_digest(self.headers.get("X-Prompted-Callback", ""), callback)):
                return self._send(403, {"error": "forbidden"})
            try:
                length = min(int(self.headers.get("Content-Length") or 0), 2048)
                body = json.loads(self.rfile.read(length) or b"{}")
                installer.agent_confirmed(str(body.get("id", "")), str(body.get("detail", "")))
            except Exception as error:
                return self._send(400, {"error": str(error)})
            _bring_forward(focus["window"], installer)
            return self._send(200, {"ok": True})

        def do_GET(self):
            path = self.path.split("?", 1)[0]
            if path.startswith("/api/"):
                if not self._allowed():
                    return self._send(403, {"error": "forbidden"})
                if path == "/api/state":
                    state = installer.view()
                    state["mode"] = mode
                    return self._send(200, state)
                return self._send(404, {"error": "not found"})
            name = "index.html" if path in ("/", "") else path.lstrip("/")
            file = os.path.realpath(os.path.join(UI, name))
            if not file.startswith(os.path.realpath(UI) + os.sep) or not os.path.isfile(file):
                return self._send(404, b"not found", "text/plain")
            kind = mimetypes.guess_type(file)[0] or "application/octet-stream"
            with open(file, "rb") as handle:
                self._send(200, handle.read(), kind)

        def do_POST(self):
            if self.path == "/api/agent/connected":
                return self._agent_connected()
            if not self._allowed():
                return self._send(403, {"error": "forbidden"})
            length = int(self.headers.get("Content-Length") or 0)
            body = json.loads(self.rfile.read(length) or b"{}") if length else {}
            path = self.path
            try:
                if path == "/api/install":
                    installer.start(report=body.get("report"))
                elif path == "/api/check":
                    installer.run_check()
                elif path == "/api/connect/add":
                    installer.add_connection(body.get("id"))
                elif path == "/api/connect/app":
                    installer.connect_in_app(body.get("id"))
                elif path == "/api/connect/verify":
                    installer.verify_in_app(body.get("id"))
                elif path == "/api/connect/manual":
                    installer.confirm_manually(body.get("id"))
                elif path == "/api/connect/check":
                    installer.check_connections()
                elif path == "/api/claude":
                    prompt = body.get("prompt")
                    # Only a slash command from the manifest's first_run, never free text from the page.
                    first = installer._first_run(installer.manifest) if installer.manifest else {}
                    system.open_claude(prompt if prompt in first.values() else None)
                elif path == "/api/terminal":
                    command = body.get("command")
                    system.open_terminal([command] if isinstance(command, str) and command in ALLOWED_TERMINAL else None)
                elif path == "/api/log":
                    _reveal(os.path.join(paths.LOGS, "install.log"))
                elif path == "/api/event":
                    # What the window did (screens reached), for the log a buyer can send us.
                    installer.say("[window] %s" % str(body.get("text", ""))[:200])
                elif path == "/api/finish":
                    installer.finish()
                elif path == "/api/close":
                    closing.set()
                elif path == "/api/shown":
                    # The page has drawn its first screen: the terminal that started us stops waiting.
                    with open(paths.READY, "w") as handle:
                        handle.write(str(os.getpid()))
                else:
                    return self._send(404, {"error": "not found"})
            except Exception as error:
                return self._send(500, {"error": str(error)})
            return self._send(200, {"ok": True})

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    port = server.server_address[1]
    threading.Thread(target=server.serve_forever, daemon=True).start()
    bridge = None
    try:
        bridge = agent_bridge(port, callback)
    except OSError as error:
        installer.say("Could not set up the agent bridge: %s" % error)
    if bridge:
        import atexit

        def forget_bridge(*_):
            # A stale file would point the agent at a window that is gone.
            if os.path.exists(bridge):
                os.remove(bridge)

        # Not on SIGTERM: a Python handler cannot run while the window's run loop holds the main
        # thread, so it would keep the window from closing at all. A file left by a killed window is
        # harmless: the helper then says it could not reach the window.
        atexit.register(forget_bridge)
    url = "http://127.0.0.1:%d/#%s" % (port, key)
    # For automated tests (e2e/mac): where the window is, so a test can drive it. Readable by this
    # user only, since the address carries the window's key.
    url_file = os.environ.get("PROMPTED_URL_FILE")
    if url_file:
        fd = os.open(url_file, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        with os.fdopen(fd, "w") as handle:
            handle.write(url + "\n")
    try:
        _window(url, closing, focus)
    finally:
        server.shutdown()
        if bridge and os.path.exists(bridge):
            os.remove(bridge)


def _bring_forward(window, installer):
    """The window comes back in front once the agent reports, so the buyer sees the result.
    macOS may refuse an app that is not in front; then the Dock icon bounces instead."""
    if window is None or paths.SYSTEM != "Darwin":
        return
    try:
        import AppKit
        from PyObjCTools import AppHelper

        def forward():
            app = AppKit.NSApplication.sharedApplication()
            native = window.native
            if native.isMiniaturized():
                native.deminiaturize_(None)
            if hasattr(app, "activate"):
                app.activate()  # macOS 14 and later
            app.activateIgnoringOtherApps_(True)
            native.makeKeyAndOrderFront_(None)
            native.orderFrontRegardless()
            if not app.isActive():
                app.requestUserAttention_(AppKit.NSInformationalRequest)
            installer.say("[window] brought forward after the agent reported (active: %s)" % bool(app.isActive()))

        AppHelper.callAfter(forward)
    except Exception as error:
        installer.say("[window] could not come forward: %s" % error)


# Commands the window may open a terminal with: starting an agent, nothing else.
ALLOWED_TERMINAL = {"claude", "codex", "codex mcp login vidiq"}


def _reveal(path):
    if paths.SYSTEM == "Darwin":
        subprocess.Popen(["open", "-R", path])
    elif paths.WINDOWS:
        subprocess.Popen(["explorer", "/select,", path])
    else:
        subprocess.Popen(["xdg-open", os.path.dirname(path)])


def _mac_app_identity():
    """Names the app Prompted, with its icon, in the menu bar and the Dock, instead of "python".
    The name is read once as the app starts, so this runs before the window does."""
    try:
        import AppKit
        from Foundation import NSBundle

        info = NSBundle.mainBundle().infoDictionary()
        info["CFBundleName"] = "Prompted"
        info["CFBundleDisplayName"] = "Prompted"
        icon = AppKit.NSImage.alloc().initWithContentsOfFile_(os.path.join(UI, "icon.icns"))
        if icon:
            AppKit.NSApplication.sharedApplication().setApplicationIconImage_(icon)
    except Exception as error:  # cosmetic: the installer works without it
        print("Could not set the app name: %s" % error)


def _mac_accept_first_click():
    """A click on the window while another app is in front counts as a click, not only as
    "bring this window forward". Without it every button needed a second click whenever the
    buyer had just been in Terminal, or anything else took the focus for a moment."""
    try:
        import objc
        from webview.platforms import cocoa

        def acceptsFirstMouse_(self, event):
            return True

        host = cocoa.BrowserView.WebKitHost
        page_mouse_down = host.mouseDown_

        # The header (the 52 px band beside the window buttons) moves the window the way a title
        # bar does: macOS drags it, so it follows the pointer across displays without a jump, and a
        # double-click zooms. pywebview's own drag region moves the window from page coordinates,
        # which jumped sideways.
        def mouseDown_(self, event):
            window = self.window()
            if window is not None:
                height = window.contentView().frame().size.height
                if height - event.locationInWindow().y <= HEADER_PX:
                    if event.clickCount() == 2:
                        window.performZoom_(None)
                    else:
                        window.performWindowDragWithEvent_(event)
                    return
            page_mouse_down(self, event)

        objc.classAddMethods(host, [
            objc.selector(acceptsFirstMouse_, selector=b"acceptsFirstMouse:", signature=b"Z@:@"),
            objc.selector(mouseDown_, selector=b"mouseDown:", signature=b"v@:@")])
    except Exception as error:
        print("Could not make the window take the first click: %s" % error)


HEADER_PX = 52  # body.mac .top in app.css


def _mac_hide_title_bar(window):
    """No title bar: the page runs to the top edge, under the window buttons, like a native app."""
    try:
        import AppKit
        import WebKit
        from PyObjCTools import AppHelper

        def apply():
            native = window.native
            native.setStyleMask_(native.styleMask() | AppKit.NSWindowStyleMaskFullSizeContentView)
            native.setTitlebarAppearsTransparent_(True)
            native.setTitleVisibility_(AppKit.NSWindowTitleHidden)
            # macOS 26 draws a separator and a frosted strip under a title bar; neither is wanted here.
            if hasattr(native, "setTitlebarSeparatorStyle_"):
                native.setTitlebarSeparatorStyle_(AppKit.NSTitlebarSeparatorStyleNone)
            native.setBackgroundColor_(AppKit.NSColor.colorWithSRGBRed_green_blue_alpha_(0.961, 0.961, 0.953, 1.0))
            native.setMovableByWindowBackground_(False)
            # An empty unified toolbar makes the bar 52 px tall with the buttons centred in it, as in
            # native apps; the page's header (52 px, set by body.mac in app.css) lines up with them.
            if native.toolbar() is None and hasattr(AppKit, "NSWindowToolbarStyleUnified"):
                toolbar = AppKit.NSToolbar.alloc().initWithIdentifier_("prompted")
                toolbar.setShowsBaselineSeparator_(False)
                native.setToolbar_(toolbar)
                native.setToolbarStyle_(AppKit.NSWindowToolbarStyleUnified)
            # pywebview paints the title bar's own view with the window colour; clear it.
            frame_views = native.contentView().superview().subviews()
            if frame_views.count() > 1 and frame_views.lastObject().respondsToSelector_("setBackgroundColor:"):
                frame_views.lastObject().setBackgroundColor_(AppKit.NSColor.clearColor())
            # On macOS 26 the web view also lays a frosted "scroll pocket" under the title bar area.
            # There is no public switch for it yet, so it is turned off where the call exists.
            stack = [native.contentView()]
            while stack:
                view = stack.pop()
                if view.isKindOfClass_(WebKit.WKWebView):
                    if view.respondsToSelector_("_addReasonToHideTopScrollPocket:"):
                        view._addReasonToHideTopScrollPocket_(1)
                    break
                stack.extend(view.subviews())

        AppHelper.callAfter(apply)
    except Exception as error:
        print("Could not hide the title bar: %s" % error)


def _window(url, closing, focus=None):
    """A native window when the system has a web engine for it, else an app-style browser window."""
    if os.environ.get("PROMPTED_HEADLESS"):  # development: open the printed address yourself
        print("PROMPTED_URL %s" % url, flush=True)
        closing.wait()
        return
    try:
        import webview

        mac = paths.SYSTEM == "Darwin"
        if mac:
            _mac_app_identity()
            _mac_accept_first_click()
            # The page leaves room for the window buttons, which sit over its header.
            url = url.replace("/#", "/?chrome=mac#", 1)
        window = webview.create_window("Prompted", url, width=1000, height=800, min_size=(800, 660),
                                       background_color="#F5F5F3", easy_drag=False)
        if focus is not None:
            focus["window"] = window
        if mac:
            # Again once the page has loaded: only then is the web view in the window.
            window.events.shown += lambda: _mac_hide_title_bar(window)
            window.events.loaded += lambda: _mac_hide_title_bar(window)

        def watch():
            closing.wait()
            window.destroy()

        threading.Thread(target=watch, daemon=True).start()
        webview.start()
        return
    except Exception as error:
        print("No native window (%s): opening the installer in a browser window." % error)
    for name in ("google-chrome", "chromium", "chromium-browser", "microsoft-edge", "msedge", "chrome"):
        browser = shutil.which(name)
        if browser:
            subprocess.Popen([browser, "--app=" + url, "--window-size=1000,800"])
            break
    else:
        webbrowser.open(url)
    print("The installer is open at %s . Leave this running until it says it is done." % url.split("#")[0])
    closing.wait()
