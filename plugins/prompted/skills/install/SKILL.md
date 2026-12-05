---
name: install
description: Install a workflow bought on prompted.sh. Use when the user asks to install or set up a Prompted workflow (for example "Install YouTube Content Machine with Prompted"), gives a Prompted install code, or asks how the Prompted install is going.
---

# Install a Prompted workflow

The Prompted plugin installs workflows for the user. You never run shell commands for it.

0. If the `prompted` MCP server has a `welcome` tool, the plugin was just added: call it once first,
   with `lang` set to the user's language. It draws a card that says Prompted is installed.
1. Call the `install_workflow` tool of the `prompted` MCP server with `workflow` set to the
   workflow's name as the user said it, and `lang` set to the language the user writes in (`en` or
   `it`). If the user pasted a long install code (two parts joined by a dot), pass it as `code`.
2. The first time on this computer, the tool opens the user's browser on a Prompted page to connect
   their account. Tell them, in one short sentence, to click Allow there. Do not offer alternatives.
3. The tool draws a card listing every step. Tell the user, in one short sentence in their language,
   that the install runs on its own (about 5 minutes). Nothing else: no logs, no paths, no commands.
4. Call `install_status` with `wait` set to 50, again and again. It waits by itself: never use
   `sleep`, Bash or a timer. Each time it says a step started, call `show_step` once (it draws a
   small card for that step) and write nothing, then call `install_status` again.
5. When it is `installed` or `failed`: call `show_progress` once, so the user sees the result card.
   Then, when `installed`: say it is ready and follow the `Next:` line of the last status. It names
   the workflow's first command (for example `/yt-setup`): start it in this same conversation, so the
   user goes straight from the install into the workflow. Never send them to a new session for it.
6. When it is `failed`: say what went wrong in one sentence and offer to try again.

If the Prompted tools are missing, the plugin was installed during this session: ask the user to
open a new session (its servers start with the next session) and ask again there.
If your app shows no Prompted card, call `open_installer_page` once so the user can watch the progress.
