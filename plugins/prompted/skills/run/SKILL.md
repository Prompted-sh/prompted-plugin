---
name: run
description: Run a Prompted Library workflow from prompted.sh. Use when the user asks to run or start one with Prompted (for example "Run Year Wrapped with Prompted"), or to carry on with one they ran before (for example "run my quarterly check-in").
---

# Run a Prompted Library workflow

These workflows need no install: the Prompted plugin gets the instructions and you follow them here.

1. Call the `run_kit` tool of the `prompted` MCP server with `kit` set to the workflow's name as the
   user said it, and `lang` set to the language the user writes in (`en` or `it`).
2. The first time on this computer it opens the user's browser on a Prompted page. If it answers that
   the user has to log in, tell them in one short sentence to log in there and click Allow, then call
   `run_kit` again with the same name: it waits for them.
3. It returns the workflow's instructions, its files and a working folder. Follow the instructions
   from the first step, in the user's language, and stop where they tell you to wait for the user.
4. If it says the user is not a member, or that no workflow has that name, tell them so in one sentence.

A quarterly check-in belongs to Year Wrapped: call `run_kit` with "Year Wrapped" and follow its
"Check-in" section.

If the Prompted tools are missing, the plugin was added during this session: ask the user to open a new
session and ask again there. If `prompted` has no `run_kit` tool, the plugin is an old version: ask
the user to update it (or add it again from prompted.sh), then open a new session.
