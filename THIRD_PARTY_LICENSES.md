# Third-party licenses

Commandem ships as two artifacts: a single statically-linked Go binary (the
CLI) and a native macOS app (the Swift menubar shell). Both bundle the
third-party code below. Most entries are recorded as permissive (MIT / BSD /
Apache-2.0), but CodeEditLanguages has an unresolved license entry below.
This inventory does not establish blanket compatibility or redistribution
permission. The versioned dependency lists are `go.mod`/`go.sum` for the CLI
and `menubar/Package.resolved` for the app; the license entries below record
prior checks and their limits.

## Go (CLI) direct dependencies

| Module | License |
|---|---|
| `github.com/BurntSushi/toml` | MIT |
| `github.com/SherClockHolmes/webpush-go` | MIT |
| `github.com/charmbracelet/bubbletea` | MIT |
| `github.com/charmbracelet/lipgloss` | MIT |
| `github.com/fsnotify/fsnotify` | BSD-3-Clause |
| `github.com/skip2/go-qrcode` | MIT |
| `github.com/spf13/cobra` | **Apache-2.0** |
| `github.com/spf13/pflag` | BSD-3-Clause |
| `golang.org/x/crypto` | BSD-3-Clause |
| `golang.org/x/sync` | BSD-3-Clause |
| `golang.org/x/sys` | BSD-3-Clause |
| `golang.org/x/term` | BSD-3-Clause |

## Go (CLI) transitive dependencies

Reachable from `go list -deps ./cmd/commandem` (the actual compiled
closure, not merely `go.sum`-pinned). All MIT unless noted:

`github.com/aymanbagabas/go-osc52/v2`, `github.com/charmbracelet/colorprofile`,
`github.com/charmbracelet/x/ansi`, `github.com/lucasb-eyer/go-colorful`,
`github.com/mattn/{go-isatty,go-runewidth}`, `github.com/muesli/{ansi,cancelreader,termenv}`,
`github.com/rivo/uniseg`, `github.com/xo/terminfo`, `github.com/golang-jwt/jwt/v5`
(pulled in by webpush-go's VAPID signing) — **MIT**.

Four more are pulled in **only on a Windows build** (bubbletea's Windows
input handling and cobra's `mousetrap`; absent from a darwin/linux binary,
confirmed via `GOOS=windows go list -deps`): `github.com/erikgeiser/coninput`
(MIT), `github.com/mattn/go-localereader` (MIT),
`github.com/inconshreveable/mousetrap` (**Apache-2.0**),
`golang.org/x/text` (BSD-3-Clause).

## Apache-2.0 attribution (Go)

`spf13/cobra` and `inconshreveable/mousetrap` are Apache-2.0. Per §4 of that
license their copyright notices are retained in their respective module
source (`go.sum`-pinned); Commandem adds no NOTICE file of its own because
it includes no Apache-2.0 source directly.

## Swift (menubar app) dependencies

From `menubar/Package.resolved` plus the two vendored path packages, each
verified against its own `LICENSE`/`LICENSE.md` file in the fetched checkout:

| Package | License |
|---|---|
| `SwiftTerm` (migueldeicaza/SwiftTerm) | MIT |
| `CodeEditSourceEditor` (vendored at `menubar/vendor/CodeEditSourceEditor`; a repository-owned pinned copy, see its header comment for why) | MIT |
| `CodeEditTextView` (pulled in by CodeEditSourceEditor) | MIT |
| `CodeEditLanguages` (CodeEditApp/CodeEditLanguages) | **No LICENSE file in the upstream repo as of this writing** (confirmed via the GitHub API's license detection and a direct listing of the repo's root files); treat as all-rights-reserved until upstream adds one |
| `SwiftTreeSitter` (ChimeHQ/SwiftTreeSitter) | BSD-3-Clause |
| `tree-sitter` (tree-sitter/tree-sitter, SwiftTreeSitter's C library) | MIT |
| `Rearrange` (ChimeHQ/Rearrange) | BSD-3-Clause |
| `TextFormation` (ChimeHQ/TextFormation) | BSD-3-Clause |
| `TextStory` (ChimeHQ/TextStory) | BSD-3-Clause |
| `swift-argument-parser` (apple/swift-argument-parser) | Apache-2.0 |
| `swift-collections` (apple/swift-collections) | Apache-2.0 |

`CodeEditSymbols` is **not** an external dependency here: the real upstream
package broke this project's build under Swift 6.3's SwiftPM (see CLAUDE.md's
"menubar's second Swift dependency" section), so `menubar/vendor/CodeEditSymbols`
is Commandem's own from-scratch reimplementation of its public API using
system SF Symbols, covered by Commandem's own MIT license like the rest of
the app.

## Apache-2.0 attribution (Swift)

`swift-argument-parser` and `swift-collections` are Apache-2.0. Per §4 of
that license their copyright notices are retained in their respective
package source (`Package.resolved`-pinned); Commandem adds no NOTICE file of
its own because it includes no Apache-2.0 source directly.

## Anthropic / external CLIs

Commandem **shells out** to the `claude`, `gh`, `gemini`, and `codex` CLIs as
subprocesses and bundles none of their code. It deliberately does not use the
Anthropic SDK (the Commercial ToS bars reverse-engineering the internal
protocol). Those tools are licensed and distributed by their own vendors;
Commandem's MIT license covers only Commandem's own code.
