# commandem

**Commandem** is a local-first command center for coordinating coding agents
across many projects. It ships as a single **Go binary**, not a Python package.

This PyPI entry reserves the `commandem` name and points you at the real tool.

## Install

Download the Mac app (Apple silicon) from https://commandem.ai or https://github.com/CommandemAI/commandem/releases.
The packaged app embeds the `commandem` CLI at `Contents/Helpers/commandem` and uses it itself; it does not put a `commandem` command on your `PATH`.

See <https://github.com/CommandemAI/commandem> for the full command surface, the
macOS menu-bar app, and docs.

> `pip install commandem` currently installs only this pointer. A future
> release may become a thin installer that fetches the right prebuilt binary
> for your platform.
