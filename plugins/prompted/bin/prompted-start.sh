#!/bin/sh
# Prompted plugin: prepares the installer that ships inside this plugin and starts it for the
# buyer's agent, with no window and no terminal. Run by prompted-mcp (the plugin's MCP server) in
# the background; it reports where it is in ~/.prompted/run/plugin-stage.
#
#   sh prompted-start.sh <plugin folder> <install code> <site> [en|it]
#
# What it downloads: pixi (https://pixi.sh), checked against its published SHA-256, and the
# installer's own Python from conda-forge, pinned by installer/app/pixi.lock. The installer itself
# is not downloaded: it is the launcher/ folder inside this plugin.

set -eu

PLUGIN="$1"; CODE="$2"; SITE="$3"; LANG_CODE="${4:-en}"
ROOT="${PROMPTED_HOME:-$HOME/.prompted}"
RUN="$ROOT/run"
PIXI_VERSION="0.84.2"
mkdir -p "$ROOT/bin" "$ROOT/logs" "$RUN"
LOG="$ROOT/logs/plugin.log"
STAGE="$RUN/plugin-stage"

stage() { printf '%s\n' "$*" >"$STAGE.tmp" && mv "$STAGE.tmp" "$STAGE"; printf '[%s] %s\n' "$(date '+%H:%M:%S')" "$*" >>"$LOG"; }
fail() { stage "failed $*"; exit 1; }

case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) TARGET=aarch64-apple-darwin; SUM=039d4b48c7e17bc62a36faa2af1b13d0d187f5dd6e8fea17e0587302438df6e6 ;;
  Darwin-x86_64) TARGET=x86_64-apple-darwin; SUM=a633a4f8276955b73248397c17ce77380eb7133dc96c54bc271239b7dc9b8837 ;;
  Linux-x86_64) TARGET=x86_64-unknown-linux-musl; SUM=6d2a576bde0a7b26533a068fec0aea6e4ee21c36668efc1dc73fce90110906ae ;;
  *) fail "This computer ($(uname -s) $(uname -m)) is not supported yet." ;;
esac

sha256() {
  if command -v shasum >/dev/null 2>&1; then shasum -a 256 "$1" | awk '{print $1}'; else sha256sum "$1" | awk '{print $1}'; fi
}

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

if ! "$ROOT/bin/pixi" --version 2>/dev/null | grep -q "$PIXI_VERSION"; then
  stage "pixi"
  curl -fsSL "https://github.com/prefix-dev/pixi/releases/download/v$PIXI_VERSION/pixi-$TARGET.tar.gz" -o "$TMP/pixi.tar.gz" >>"$LOG" 2>&1 \
    || fail "Could not download pixi."
  [ "$(sha256 "$TMP/pixi.tar.gz")" = "$SUM" ] || fail "The pixi download does not match its published SHA-256."
  tar -xzf "$TMP/pixi.tar.gz" -C "$TMP"
  mv "$TMP/pixi" "$ROOT/bin/pixi"
  chmod +x "$ROOT/bin/pixi"
fi

stage "launcher"
# The installer from this plugin, keeping the Python an earlier run already prepared.
rm -rf "$ROOT/launcher.new"
cp -R "$PLUGIN/launcher" "$ROOT/launcher.new"
if [ -d "$ROOT/launcher/.pixi" ]; then mv "$ROOT/launcher/.pixi" "$ROOT/launcher.new/.pixi"; fi
rm -rf "$ROOT/launcher"
mv "$ROOT/launcher.new" "$ROOT/launcher"
"$ROOT/bin/pixi" install --frozen --manifest-path "$ROOT/launcher/pixi.toml" >>"$LOG" 2>&1 \
  || fail "Could not prepare the installer's Python."

stage "starting"
rm -f "$RUN/plugin-window.url"
cd "$ROOT/launcher"
PROMPTED_HEADLESS=1 PROMPTED_AUTOSTART=1 PROMPTED_URL_FILE="$RUN/plugin-window.url" \
  "$ROOT/bin/pixi" run --frozen --manifest-path "$ROOT/launcher/pixi.toml" \
  python -m prompted install --token "$CODE" --site "$SITE" --lang "$LANG_CODE" >>"$ROOT/logs/window.log" 2>&1 &
PID=$!
printf '%s\n' "$PID" >"$RUN/plugin-installer.pid"
waited=0
while [ ! -s "$RUN/plugin-window.url" ]; do
  kill -0 "$PID" 2>/dev/null || fail "The installer stopped before it started. Details: $ROOT/logs/window.log"
  [ "$waited" -ge 1200 ] && fail "The installer did not start within 2 minutes."
  sleep 0.1; waited=$((waited + 1))
done
stage "running"
wait "$PID" || true
