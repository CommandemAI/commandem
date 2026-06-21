# Third-party licenses

Polaris is distributed as a single statically-linked Go binary, so the Go
modules below are compiled into it. All are permissive (MIT / BSD / Apache-2.0)
and compatible with Polaris's own MIT license. The authoritative, versioned
list is `go.mod` / `go.sum`; this file records the license of each.

## Direct dependencies

| Module | License |
|---|---|
| `github.com/BurntSushi/toml` | MIT |
| `github.com/charmbracelet/bubbletea` | MIT |
| `github.com/charmbracelet/lipgloss` | MIT |
| `github.com/spf13/cobra` | **Apache-2.0** |
| `github.com/spf13/pflag` | BSD-3-Clause |
| `golang.org/x/sync` | BSD-3-Clause |

## Transitive dependencies

Pulled in by the above (terminal/rendering stack for the TUI, cobra's
helpers). All MIT unless noted:

`github.com/aymanbagabas/go-osc52/v2`, `github.com/charmbracelet/colorprofile`,
`github.com/charmbracelet/x/{ansi,cellbuf,term}`,
`github.com/erikgeiser/coninput`, `github.com/lucasb-eyer/go-colorful`,
`github.com/mattn/{go-isatty,go-localereader,go-runewidth}`,
`github.com/muesli/{ansi,cancelreader,termenv}`, `github.com/rivo/uniseg`,
`github.com/xo/terminfo` — **MIT**.

`github.com/bits-and-blooms/bitset`, `golang.org/x/{exp,mod,sys,text}` —
**BSD-3-Clause**.

`github.com/russross/blackfriday/v2` — **BSD-2-Clause** (via cobra's doc gen).

`github.com/inconshreveable/mousetrap` — **Apache-2.0** (cobra dependency,
Windows-only).

## Apache-2.0 attribution

`spf13/cobra` and `inconshreveable/mousetrap` are Apache-2.0. Per §4 of that
license their copyright notices are retained in their respective module
source (vendored into the build cache / `go.sum`-pinned); Polaris adds no
NOTICE file of its own because it includes no Apache-2.0 source directly.

## Anthropic / external CLIs

Polaris **shells out** to the `claude`, `gh`, `gemini`, and `codex` CLIs as
subprocesses and bundles none of their code. It deliberately does not use the
Anthropic SDK (the Commercial ToS bars reverse-engineering the internal
protocol). Those tools are licensed and distributed by their own vendors;
Polaris's MIT license covers only Polaris's own code.
