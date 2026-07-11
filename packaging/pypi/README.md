# commandem

**Commandem** is a local-first command center for coordinating coding agents
across many projects. It ships as a single **Go binary**, not a Python package.

This PyPI entry reserves the `commandem` name and points you at the real tool.

## Install

```bash
go install github.com/CommandemAI/commandem/cmd/commandem@latest
commandem status
```

See <https://github.com/CommandemAI/commandem> for the full command surface, the
macOS menu-bar app, and docs.

> `pip install commandem` currently installs only this pointer. A future
> release may become a thin installer that fetches the right prebuilt binary
> for your platform.
