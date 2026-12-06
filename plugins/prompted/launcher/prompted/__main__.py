"""python -m prompted install --token TOKEN [--site URL] [--lang it]
   python -m prompted install --zip FILE --manifest FOLDER     (a local release, for development)
   python -m prompted open                                      (the window again, for what is installed)
"""

import argparse
import os
import sys
import threading

from . import jobs, server


def main():
    parser = argparse.ArgumentParser(prog="prompted", description="Install workflows bought on prompted.sh.")
    commands = parser.add_subparsers(dest="command", required=True)
    install = commands.add_parser("install", help="install a workflow with the command from your library")
    install.add_argument("--token", help="the install code from your library page")
    install.add_argument("--site", default=os.environ.get("PROMPTED_SITE", "https://prompted.sh"))
    install.add_argument("--lang", default="en", choices=["en", "it"])
    install.add_argument("--zip", help="install this release file instead of downloading one")
    install.add_argument("--manifest", help="folder with prompted.yaml, pixi.toml and pixi.lock, with --zip")
    demo = commands.add_parser("demo", help="development: the install window, already installed, to try the last steps")
    demo.add_argument("--manifest", required=True, help="folder with the workflow's prompted.yaml")
    demo.add_argument("--lang", default="en", choices=["en", "it"])
    opened = commands.add_parser("open", help="open the window for the workflows already installed")
    opened.add_argument("--lang", default="en", choices=["en", "it"])
    args = parser.parse_args()

    if args.command == "install":
        if not args.token and not (args.zip and args.manifest):
            parser.error("pass --token, or --zip with --manifest")
        installer = jobs.Installer(args.site, token=args.token, local_zip=args.zip,
                                   local_manifest=args.manifest, lang=args.lang)
        stop = threading.Event()
        if os.environ.get("PROMPTED_AUTOSTART"):
            # Started by the Prompted plugin's MCP server: the buyer already asked their agent to
            # install, so there is no Install button to wait for. Progress is read from /api/state,
            # and the installer ends by itself once the install is over.
            jobs.autostart(installer, stop)
        server.serve(installer, "install", stop)
        return 0

    if args.command == "demo":
        from . import manifest

        installer = jobs.Installer(None, lang=args.lang)
        installer.manifest = manifest.load(args.manifest)
        installer.release = dict(version="demo", name=installer.manifest.get("name"))
        installer.phase = "installed"
        for task in installer.tasks:
            task.status = "done"
        plan = next((st.get("checks", []) for st in installer.manifest.get("steps", []) if st.get("report")), [])
        installer.check = dict(items=[dict(c, status="ok", detail="") for c in plan])
        server.serve(installer, "install")
        return 0

    # `open`: the most recent install, ready, with its health check.
    done = jobs.installed()
    installer = jobs.Installer(None, lang=args.lang)
    if done:
        wid, entry = sorted(done.items(), key=lambda item: item[1].get("installed", ""))[-1]
        installer.folder = entry["folder"]
        from . import manifest

        installer.manifest = manifest.load(installer.folder)
        installer.release = dict(version=entry.get("version"), name=entry.get("name"))
        installer.phase = "installed"
        for task in installer.tasks:
            task.status = "done"
        installer.run_check()
    server.serve(installer, "open" if done else "empty")
    return 0


if __name__ == "__main__":
    sys.exit(main())
