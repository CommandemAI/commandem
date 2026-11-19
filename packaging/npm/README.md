# commandem

**Commandem** is a local-first command center for coordinating coding agents
across many projects. It ships as a single Go binary, not a Node package.

This npm entry (`@CommandemAI/commandem`) reserves the name and points you at the
real thing. (Unscoped `commandem` is blocked by npm's anti-typosquat filter as
too close to `commander`, which also keeps squatters off it.)

## Install

Download the Mac app (Apple silicon) from https://commandem.ai or https://github.com/CommandemAI/commandem/releases.
The packaged app embeds the `commandem` CLI at `Contents/Helpers/commandem` and uses it itself; it does not put a `commandem` command on your `PATH`.

See <https://github.com/CommandemAI/commandem> for the full command surface, the
macOS menu-bar app, and docs.

> A future release of this package may become a thin installer that fetches the
> right prebuilt `commandem` binary for your platform (the esbuild/tailwind
> model). For now, use the Mac app download above.
