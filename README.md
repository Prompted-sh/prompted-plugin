# Prompted plugin

Installs the AI workflows you bought on [prompted.sh](https://prompted.sh) from inside your AI agent, with the progress shown in the chat. No terminal, no installer window.

## Install

Claude Code:

```bash
claude plugin install prompted --marketplace Prompted-sh/prompted-plugin
```

Then ask your agent: "Install YouTube Content Machine with Prompted" (or the name of any workflow you own). The first time, your browser opens a Prompted page: click Allow to connect this computer to your account.

## What it does

- `plugins/prompted/bin/prompted-mcp.pl`: a small MCP server (macOS's built-in Perl, so it starts at once) that installs a workflow you own and shows each step as a card in the chat.
- `plugins/prompted/launcher/`: the Prompted installer, which runs in its own Python, installed by [pixi](https://pixi.sh) and pinned by `pixi.lock`.
- Everything it installs goes in `~/.prompted`. Nothing system-wide.

This repository is built from the prompted.sh site's source (`scripts/build-plugin.mjs`). Please open issues there, or write to us from prompted.sh.
