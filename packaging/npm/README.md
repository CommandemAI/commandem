# commandem

**Commandem** is a local-first command center for coordinating coding agents
across many projects. It ships as a single Go binary, not a Node package.

This npm entry reserves the `commandem` name and points you at the real thing.

## Install

```bash
go install github.com/CommandemAI/commandem/cmd/commandem@latest
```

Then:

```bash
commandem status      # attention-grouped view across all your projects
commandem --help
```

See <https://github.com/CommandemAI/commandem> for the full command surface, the
macOS menu-bar app, and docs.

> A future release of this package may become a thin installer that fetches the
> right prebuilt `commandem` binary for your platform (the esbuild/tailwind
> model). For now, use `go install` above.
