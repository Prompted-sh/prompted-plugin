"""The Prompted installer: sets up a workflow bought on prompted.sh from its manifest (prompted.yaml).

The program is the same for every workflow. A workflow ships a declarative manifest and a pixi
lockfile; this reads them, installs the runtime with pixi, runs the manifest's steps and shows all
of it in a small native window.
"""

VERSION = "0.1.0"
