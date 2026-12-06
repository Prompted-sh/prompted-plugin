# Prompted plugin

Installs the AI workflows you bought on [prompted.sh](https://prompted.sh) from inside your AI agent, with the progress shown in the chat. No terminal, no installer window.

Works on macOS, Windows and Linux.

## Install

Claude Code:

```bash
claude plugin install prompted --marketplace Prompted-sh/prompted-plugin
```

Codex:

```bash
codex plugin marketplace add Prompted-sh/prompted-plugin && codex plugin add prompted@prompted
```

Your agent downloads this repository with Git. On Windows, if Git is missing, install it first (`winget install --id Git.Git -e`) and run the command again.

Then ask your agent: "Install YouTube Content Machine with Prompted" (or the name of any workflow you own). The first time, your browser opens a Prompted page: click Allow to connect this computer to your account.

## What it does

- `plugins/prompted/bin/`: a small MCP server, one native program for each system (`prompted.exe` on Windows; `prompted-darwin-arm64`, `prompted-darwin-amd64` and `prompted-linux-amd64` elsewhere, started by the `prompted` script). It installs a workflow you own and shows each step as a card in the chat. Its Go source is in `plugins/prompted/source/prompted-mcp/`.
- `plugins/prompted/launcher/`: the Prompted installer, which runs in its own Python, installed by [pixi](https://pixi.sh) and pinned by `pixi.lock`.
- Everything it installs goes in your home folder, in `.prompted`. Nothing system-wide.

This repository is built from the prompted.sh site's source (`scripts/build-plugin.mjs`). Please write to us from prompted.sh.
