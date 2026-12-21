# Prompted

Runs and installs your AI workflows from [prompted.sh](https://prompted.sh) from inside your agent's
chat. An install shows each step in a progress card. No terminal and no installer window.

## How to use it

1. Install the plugin:

   ```bash
   claude plugin install prompted --marketplace Prompted-sh/prompted-plugin
   ```

2. Ask your agent: "Install YouTube Content Machine with Prompted" (or any workflow you own).
3. The first time, your browser opens a Prompted page: log in and allow the connection.
4. The workflow installs on your computer, about five minutes the first time, and starts when it is ready.

Prompted Library workflows need no install. Ask "Run Year Wrapped with Prompted": the plugin gets the
workflow's instructions and files, and your agent follows them. What it makes is saved in `~/Prompted`.

## What it contains

- `prompted`: an MCP server that runs on your computer. The first time, it opens a Prompted page in
  your browser to connect your account, and keeps that login in your system's password store (Keychain, Credential Manager). Then it installs the
  workflow in `~/.prompted`, with no admin rights, and checks what it downloads (pixi against its
  published SHA-256, Python packages against a lockfile).
- `skills/install` and `skills/run`: tell the agent how to use it.

Privacy: https://prompted.sh/privacy
