"""What the installer reads from and changes on the computer outside ~/.prompted."""

import glob
import os
import shutil
import subprocess

from . import paths

# The agents a workflow's skills can go into: (label, folder that shows it is installed, command).
AGENTS = {
    "claude": ("Claude Code", ".claude", "claude"),
    "codex": ("Codex", ".codex", "codex"),
    "cursor": ("Cursor", ".cursor", None),
    "hermes": ("Hermes", ".hermes", None),
}
MARK = "# Added by the Prompted installer"


def agents():
    found = []
    for key, (label, folder, command) in AGENTS.items():
        if os.path.isdir(os.path.join(paths.USER, folder)):
            found.append({"id": key, "label": label, "command": bool(command and find_command(command))})
    return found


def find_command(name):
    """A program on the buyer's PATH, including the folders shells add that a window app does not see:
    the native Claude Code installer, Homebrew, and the usual places npm, nvm, Volta, bun and pnpm put
    global commands (Claude Code and Codex are often installed with `npm i -g`)."""
    home = paths.USER
    extra = [os.path.join(home, ".local", "bin"), os.path.join(home, ".claude", "local"),
             "/opt/homebrew/bin", "/usr/local/bin",
             os.path.join(home, ".npm-global", "bin"), os.path.join(home, ".volta", "bin"),
             os.path.join(home, ".bun", "bin"), os.path.join(home, "Library", "pnpm"),
             os.path.join(home, ".local", "share", "pnpm")]
    # nvm: every installed Node, newest first.
    extra += sorted(glob.glob(os.path.join(home, ".nvm", "versions", "node", "*", "bin")), reverse=True)
    return shutil.which(name) or shutil.which(name, path=os.pathsep.join(extra))


def free_gb(folder):
    while not os.path.exists(folder):
        folder = os.path.dirname(folder)
    return round(shutil.disk_usage(folder).free / 1e9, 1)


# ---------------------------------------------------------------- commands on PATH
def expose(prefix, names):
    """Links the environment's programs into ~/.prompted/bin. Returns the names linked."""
    os.makedirs(paths.BIN, exist_ok=True)
    search = os.pathsep.join(paths.env_path_dirs(prefix))
    done = []
    for name in names:
        target = shutil.which(name, path=search)
        if not target:
            continue
        if paths.WINDOWS:
            shim = os.path.join(paths.BIN, name + ".cmd")
            with open(shim, "w", encoding="utf-8") as handle:
                handle.write('@"%s" %%*\r\n' % target)
        else:
            link = os.path.join(paths.BIN, name)
            if os.path.lexists(link):
                os.remove(link)
            os.symlink(target, link)
        done.append(name)
    return done


def add_bin_to_path():
    """Adds ~/.prompted/bin to the end of the buyer's PATH, once. Returns the files it changed."""
    if paths.WINDOWS:
        return _windows_path()
    line = 'export PATH="$PATH:%s"' % paths.BIN.replace(paths.USER, "$HOME", 1)
    profiles = [".zshrc", ".bashrc", ".profile"] if paths.SYSTEM == "Darwin" else [".bashrc", ".profile", ".zshrc"]
    changed = []
    for name in profiles:
        path = os.path.join(paths.USER, name)
        # The shell the buyer uses gets the line even when its file does not exist yet.
        default = name == (".zshrc" if paths.SYSTEM == "Darwin" else ".bashrc")
        if not os.path.exists(path) and not default:
            continue
        text = open(path, encoding="utf-8").read() if os.path.exists(path) else ""
        if MARK in text:
            continue
        with open(path, "a", encoding="utf-8") as handle:
            handle.write("%s%s\n%s\n" % ("\n" if text and not text.endswith("\n\n") else "", MARK, line))
        changed.append(path)
    return changed


def _windows_path():
    import ctypes
    import winreg

    with winreg.OpenKey(winreg.HKEY_CURRENT_USER, "Environment", 0, winreg.KEY_READ | winreg.KEY_WRITE) as key:
        try:
            current, kind = winreg.QueryValueEx(key, "Path")
        except FileNotFoundError:
            current, kind = "", winreg.REG_EXPAND_SZ
        parts = [p for p in current.split(";") if p]
        if any(os.path.normcase(p) == os.path.normcase(paths.BIN) for p in parts):
            return []
        winreg.SetValueEx(key, "Path", 0, kind, ";".join(parts + [paths.BIN]))
    # Tell running programs (Explorer, new terminals) that the environment changed.
    ctypes.windll.user32.SendMessageTimeoutW(0xFFFF, 0x001A, 0, "Environment", 0x0002, 5000, None)
    return ["the user PATH"]


def link_compat_venv(target, prefix):
    """Points an older release's Python environment folder at the pixi environment.

    Only replaces a link we made or a folder that is absent: a real environment the buyer built by
    hand is renamed out of the way, never deleted.
    """
    if paths.WINDOWS or not target:
        return None
    venv = paths.expand(target)
    os.makedirs(os.path.dirname(venv), exist_ok=True)
    if os.path.islink(venv):
        os.remove(venv)
    elif os.path.exists(venv):
        os.rename(venv, venv + ".before-prompted")
    os.symlink(prefix, venv)
    return venv


def set_current(workflow_root, version):
    """Marks which installed version is in use. A symlink where the system allows it, a file otherwise."""
    pointer = os.path.join(workflow_root, "current")
    if paths.WINDOWS:
        with open(pointer + ".txt", "w", encoding="utf-8") as handle:
            handle.write(version + "\n")
        return
    if os.path.lexists(pointer):
        os.remove(pointer)
    os.symlink(version, pointer)


# ---------------------------------------------------------------- the app icon
def make_launcher():
    """A double-clickable Prompted app that reopens this window. Made on the computer itself, so
    macOS and Windows treat it as the buyer's own file: no signing or notarization involved."""
    pixi, manifest = paths.PIXI, os.path.join(paths.LAUNCHER, "pixi.toml")
    if paths.SYSTEM == "Darwin":
        app = os.path.join(paths.USER, "Applications", "Prompted.app")
        macos = os.path.join(app, "Contents", "MacOS")
        resources = os.path.join(app, "Contents", "Resources")
        os.makedirs(macos, exist_ok=True)
        os.makedirs(resources, exist_ok=True)
        script = os.path.join(macos, "Prompted")
        with open(script, "w", encoding="utf-8") as handle:
            handle.write('#!/bin/sh\ncd "%s" || exit 1\nexec "%s" run --frozen --manifest-path "%s" python -m prompted open\n'
                         % (paths.LAUNCHER, pixi, manifest))
        os.chmod(script, 0o755)
        icon = os.path.join(paths.LAUNCHER, "prompted", "ui", "icon.icns")
        if os.path.exists(icon):
            shutil.copy(icon, os.path.join(resources, "icon.icns"))
        with open(os.path.join(app, "Contents", "Info.plist"), "w", encoding="utf-8") as handle:
            handle.write(PLIST)
        return app
    if paths.WINDOWS:
        python = os.path.join(paths.LAUNCHER, ".pixi", "envs", "default", "pythonw.exe")
        folder = os.path.join(os.environ.get("APPDATA", ""), "Microsoft", "Windows", "Start Menu", "Programs")
        link = os.path.join(folder, "Prompted.lnk")
        icon = os.path.join(paths.LAUNCHER, "prompted", "ui", "icon.ico")
        ps = ("$s=(New-Object -ComObject WScript.Shell).CreateShortcut('%s');$s.TargetPath='%s';"
              "$s.Arguments='-m prompted open';$s.WorkingDirectory='%s';$s.IconLocation='%s';$s.Save()"
              % (link, python, paths.LAUNCHER, icon))
        subprocess.run(["powershell", "-NoProfile", "-Command", ps], check=True, capture_output=True)
        return link
    folder = os.path.join(paths.USER, ".local", "share", "applications")
    os.makedirs(folder, exist_ok=True)
    desktop = os.path.join(folder, "prompted.desktop")
    with open(desktop, "w", encoding="utf-8") as handle:
        handle.write("[Desktop Entry]\nType=Application\nName=Prompted\nPath=%s\nExec=\"%s\" run --frozen --manifest-path \"%s\" "
                     "python -m prompted open\nIcon=%s\nTerminal=false\n"
                     % (paths.LAUNCHER, pixi, manifest, os.path.join(paths.LAUNCHER, "prompted", "ui", "icon.png")))
    return desktop


PLIST = """<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Prompted</string>
  <key>CFBundleDisplayName</key><string>Prompted</string>
  <key>CFBundleIdentifier</key><string>sh.prompted.installer</string>
  <key>CFBundleExecutable</key><string>Prompted</string>
  <key>CFBundleIconFile</key><string>icon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
"""


MAC_APP_FOLDERS = ("/Applications", os.path.join(paths.USER, "Applications"))

CLAUDE_BUNDLE_ID = "com.anthropic.claudefordesktop"
# Codex ships inside the ChatGPT desktop app (ChatGPT.app) and, earlier, as Codex.app: both carry this
# id. The older chat-only ChatGPT app (com.openai.chat) cannot open codex:// links.
CODEX_BUNDLE_ID = "com.openai.codex"


def _mac_app(bundle_id, names):
    """The first app in the Applications folders with one of `names` whose bundle id is `bundle_id`."""
    import plistlib

    for folder in MAC_APP_FOLDERS:
        for name in names:
            app = os.path.join(folder, name)
            try:
                with open(os.path.join(app, "Contents", "Info.plist"), "rb") as handle:
                    if plistlib.load(handle).get("CFBundleIdentifier") == bundle_id:
                        return app
            except (OSError, ValueError):
                continue
    return None


def claude_app():
    """The Claude desktop app, whose Code tab reads the same skills folder as Claude Code."""
    if paths.SYSTEM == "Darwin":
        return _mac_app(CLAUDE_BUNDLE_ID, ("Claude.app",))
    if paths.WINDOWS:
        app = os.path.join(os.environ.get("LOCALAPPDATA", ""), "AnthropicClaude", "claude.exe")
        if os.path.isfile(app):
            return app
    return None


def codex_app():
    """The desktop app that opens codex:// links: ChatGPT.app, or Codex.app before it was renamed."""
    if paths.SYSTEM == "Darwin":
        return _mac_app(CODEX_BUNDLE_ID, ("ChatGPT.app", "Codex.app"))
    return None


def agent_app(agent):
    """The desktop app that opens this agent's links, when it is on this computer. The operating
    system finds it by its link scheme, so it works for buyers who never installed a command line."""
    return {"claude": claude_app, "codex": codex_app}.get(agent, lambda: None)()


def open_agent_link(agent, prompt):
    """A new chat in the agent's app with `prompt` typed in, not sent: the buyer reads it and sends it."""
    from urllib.parse import quote

    url = {"claude": "claude://code/new?q=%s", "codex": "codex://new?prompt=%s"}[agent] % quote(prompt)
    if paths.SYSTEM == "Darwin":
        subprocess.Popen(["open", url])
    elif paths.WINDOWS:
        os.startfile(url)
    else:
        subprocess.Popen(["xdg-open", url])


def open_url(url):
    """Hands a link to the operating system, which opens the app that owns it."""
    if paths.SYSTEM == "Darwin":
        subprocess.Popen(["open", url])
    elif paths.WINDOWS:
        os.startfile(url)
    else:
        subprocess.Popen(["xdg-open", url])


def open_claude(prompt=None):
    """Opens a new Code session in the Claude app with `prompt` (the workflow's first command) typed
    in, ready to send. Without the app, Claude Code in a terminal, with `prompt` already sent, so
    setup starts on its own."""
    from urllib.parse import quote

    app = claude_app()
    url = "claude://code/new" + ("?q=%s" % quote(prompt) if prompt else "")
    if app and paths.SYSTEM == "Darwin":
        subprocess.Popen(["open", url])
    elif app:
        os.startfile(url)
    else:
        open_terminal(["claude", '"%s"' % prompt] if prompt else ["claude"])


def open_terminal(command=None):
    """Opens a terminal window, running `command` in it when given (an argument list)."""
    if paths.SYSTEM == "Darwin":
        if command:
            line = " ".join(command).replace("\\", "\\\\").replace('"', '\\"')
            script = 'tell application "Terminal"\nactivate\ndo script "%s"\nend tell' % line
            subprocess.Popen(["osascript", "-e", script])
        else:
            subprocess.Popen(["open", "-a", "Terminal", paths.USER])
    elif paths.WINDOWS:
        args = ["cmd", "/c", "start", "powershell", "-NoExit"]
        if command:
            args += ["-Command", " ".join(command)]
        subprocess.Popen(args, cwd=paths.USER)
    else:
        term = shutil.which("x-terminal-emulator") or shutil.which("gnome-terminal") or shutil.which("konsole")
        if term:
            subprocess.Popen([term] + (["-e"] + command if command else []), cwd=paths.USER)
