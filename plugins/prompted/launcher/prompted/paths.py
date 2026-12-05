"""Where everything lives, on every platform."""

import os
import platform
import sys

SYSTEM = platform.system()  # Darwin, Windows, Linux
WINDOWS = SYSTEM == "Windows"
USER = os.path.expanduser("~")

# ~/.prompted holds the installer, pixi and every workflow. A buyer's own files (channel folders,
# videos) never go in here, so removing this folder never removes their work.
ROOT = os.path.expanduser(os.environ.get("PROMPTED_HOME") or os.path.join("~", ".prompted"))
BIN = os.path.join(ROOT, "bin")
LAUNCHER = os.path.join(ROOT, "launcher")
WORKFLOWS = os.path.join(ROOT, "workflows")
STATE = os.path.join(ROOT, "state.json")
LOGS = os.path.join(ROOT, "logs")
RUN = os.path.join(ROOT, "run")  # what an agent needs to reach the open window, see server.agent_bridge
READY = os.path.join(ROOT, "window.ready")  # written once the window shows; install.sh waits for it
PIXI = os.path.join(BIN, "pixi.exe" if WINDOWS else "pixi")


def expand(path):
    """A manifest path: `~` is the home folder, `/` works on Windows too."""
    return os.path.normpath(os.path.expanduser(path))


def pixi_platform():
    """The pixi name of this computer's platform, or None when no workflow supports it."""
    machine = platform.machine().lower()
    arm = machine in ("arm64", "aarch64")
    if SYSTEM == "Darwin":
        return "osx-arm64" if arm else "osx-64"
    if SYSTEM == "Windows":
        return None if arm else "win-64"
    if SYSTEM == "Linux":
        return None if arm else "linux-64"
    return None


def os_label():
    if SYSTEM == "Darwin":
        chip = "Apple Silicon" if platform.machine() == "arm64" else "Intel"
        return "macOS %s · %s" % (platform.mac_ver()[0], chip)
    if WINDOWS:
        return "Windows %s" % platform.release()
    return "%s %s" % (SYSTEM, platform.release())


def env_prefix(workflow_dir):
    return os.path.join(workflow_dir, ".pixi", "envs", "default")


def env_path_dirs(prefix):
    """The folders of a pixi environment that hold its programs, in the order conda uses."""
    if WINDOWS:
        return [prefix, os.path.join(prefix, "Library", "mingw-w64", "bin"), os.path.join(prefix, "Library", "usr", "bin"),
                os.path.join(prefix, "Library", "bin"), os.path.join(prefix, "Scripts"), os.path.join(prefix, "bin")]
    return [os.path.join(prefix, "bin")]


def python_in(prefix):
    return os.path.join(prefix, "python.exe") if WINDOWS else os.path.join(prefix, "bin", "python")


def here():
    """The folder this installer runs from (~/.prompted/launcher once installed)."""
    return os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def frozen_python():
    return sys.executable
