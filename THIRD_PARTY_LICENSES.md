# Third-party licenses

Commandem ships as two artifacts: a single statically-linked Go binary (the
CLI) and a native macOS app (the Swift menubar shell). Both bundle the
third-party code below. Most entries are recorded as permissive (MIT / BSD /
Apache-2.0); the unlicensed CodeEditLanguages and CodeEditSymbols were removed
on 2026-11-16 (see below). This inventory does not establish blanket compatibility or redistribution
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
| `github.com/evanw/esbuild` (builds the web client) | MIT |
| `github.com/fsnotify/fsnotify` | BSD-3-Clause |
| `github.com/skip2/go-qrcode` | MIT |
| `github.com/spf13/cobra` | **Apache-2.0** |
| `github.com/spf13/pflag` | BSD-3-Clause |
| `go.yaml.in/yaml/v3` | MIT and Apache-2.0 (the module's LICENSE and NOTICE cover both) |
| `golang.org/x/crypto` | BSD-3-Clause |
| `golang.org/x/sync` | BSD-3-Clause |
| `golang.org/x/sys` | BSD-3-Clause |
| `golang.org/x/term` | BSD-3-Clause |
| `golang.org/x/text` (imported directly by `internal/i18n` and `internal/ownerproof`) | BSD-3-Clause |

## Go (CLI) transitive dependencies

Reachable from `go list -deps ./cmd/commandem` (the actual compiled
closure, not merely `go.sum`-pinned). All MIT unless noted:

`github.com/aymanbagabas/go-osc52/v2`, `github.com/charmbracelet/colorprofile`,
`github.com/charmbracelet/x/{ansi,cellbuf,term}`, `github.com/lucasb-eyer/go-colorful`,
`github.com/mattn/{go-isatty,go-runewidth}`, `github.com/muesli/{ansi,cancelreader,termenv}`,
`github.com/rivo/uniseg`, `github.com/xo/terminfo`, `github.com/golang-jwt/jwt/v5`
(pulled in by webpush-go's VAPID signing) — **MIT**.

Three more are pulled in **only on a Windows build** (bubbletea's Windows
input handling and cobra's `mousetrap`; absent from a darwin/linux binary,
confirmed via `GOOS=windows go list -deps`): `github.com/erikgeiser/coninput`
(MIT), `github.com/mattn/go-localereader` (MIT),
`github.com/inconshreveable/mousetrap` (**Apache-2.0**).

## Apache-2.0 attribution (Go)

`spf13/cobra`, `inconshreveable/mousetrap` and the Apache-2.0 portions of
`go.yaml.in/yaml/v3` are Apache-2.0. Per §4 of that
license their copyright notices are retained in their respective module
source (`go.sum`-pinned).

## Bundled Anthropic skill

The bundled `frontend-design` skill is an unmodified copy from Anthropic's
official Claude Code plugin marketplace, licensed under Apache-2.0. The
upstream license and provenance travel with the skill in its
[`LICENSE.txt`](internal/skill/builtin/frontend-design/LICENSE.txt) and
[`NOTICE.md`](internal/skill/builtin/frontend-design/NOTICE.md).

## Vendor identification marks

`AgentIcon.swift` uses geometry from the Claude, OpenAI, Gemini,
Antigravity, and Grok marks for service identification. The marks remain
the property of their respective owners. Commandem's Apache-2.0 license does not
grant trademark rights or imply endorsement. Sources and geometry selections
are recorded in the [agent mark provenance notice](docs/assets/agent-icons/NOTICE.json).
The logos kept in `docs/assets/agent-icons/` are not licensed under the Apache License; see the "Agent logos and marks" section of [NOTICE](NOTICE).

## Swift (menubar app) dependencies

From `menubar/Package.resolved` plus the two vendored path packages, each
verified against its own `LICENSE`/`LICENSE.md` file in the fetched checkout:

| Package | License |
|---|---|
| `SwiftTerm` (migueldeicaza/SwiftTerm) | MIT |
| `CodeEditSourceEditor` (vendored at `menubar/vendor/CodeEditSourceEditor`; a repository-owned pinned copy, see its header comment for why) | MIT |
| `CodeEditTextView` (pulled in by CodeEditSourceEditor) | MIT |
| `SwiftTreeSitter` (ChimeHQ/SwiftTreeSitter, now tree-sitter/swift-tree-sitter) 0.25.0, commit 08ef81eb8620617b55b08868126707ad72bf754f | BSD-3-Clause, Copyright (c) 2021, Chime |
| `tree-sitter` (tree-sitter/tree-sitter, SwiftTreeSitter's C library) 0.25.10, commit da6fe9beb4f7f67beb75914ca8e0d48ae48d6406 | MIT, Copyright (c) 2018-2024 Max Brunsfeld |
| `tree-sitter-json` (tree-sitter/tree-sitter-json) 0.24.8, commit ee35a6ebefcef0c5c416c0d1ccec7370cfca5a24 | MIT, Copyright (c) 2014 Max Brunsfeld |
| `tree-sitter-toml` (tree-sitter-grammars/tree-sitter-toml) 0.7.0, commit 64b56832c2cffe41758f28e05c756a3a98d16f41 | MIT, Copyright (c) Ika (ikatyang) |
| `tree-sitter-markdown` (tree-sitter-grammars/tree-sitter-markdown) 0.5.4, commit 41ff24a6c775492c543b09228aeb98d1cd2b3a0f | MIT, Copyright (c) 2021 Matthias Deiml |
| `tree-sitter-go` (tree-sitter/tree-sitter-go) 0.25.0, commit 1547678a9da59885853f5f5cc8a99cc203fa2e2c | MIT, Copyright (c) 2014 Max Brunsfeld |
| `tree-sitter-swift` (alex-pinkus/tree-sitter-swift) 0.7.4-with-generated-files, commit 82bb3a533e0801fd2bbaa11dc49676e10bf41948 | MIT, Copyright (c) 2021 alex-pinkus |
| `tree-sitter-python` (tree-sitter/tree-sitter-python) 0.25.0, commit 293fdc02038ee2bf0e2e206711b69c90ac0d413f | MIT, Copyright (c) 2016 Max Brunsfeld |
| `tree-sitter-javascript` (tree-sitter/tree-sitter-javascript) 0.25.0, commit 44c892e0be055ac465d5eeddae6d3e194424e7de | MIT, Copyright (c) 2014 Max Brunsfeld |
| `tree-sitter-typescript` (tree-sitter/tree-sitter-typescript) 0.23.2, commit f975a621f4e7f532fe322e13c4f79495e0a7b2e7 | MIT, Copyright (c) 2017 Max Brunsfeld |
| `tree-sitter-yaml` (tree-sitter-grammars/tree-sitter-yaml) 0.7.2, commit 7708026449bed86239b1cd5bce6e3c34dbca6415 | MIT, Copyright (c) 2024 tree-sitter-grammars contributors; (c) 2019-2021 Ika |
| `tree-sitter-html` (tree-sitter/tree-sitter-html) 0.23.2, commit 5a5ca8551a179998360b4a4ca2c0f366a35acc03 | MIT, Copyright (c) 2014 Max Brunsfeld |
| `tree-sitter-rust` (tree-sitter/tree-sitter-rust) 0.24.2, commit 77a3747266f4d621d0757825e6b11edcbf991ca5 | MIT, Copyright (c) 2017 Maxim Sokolov |
| `tree-sitter-bash` (tree-sitter/tree-sitter-bash) 0.25.1, commit a06c2e4415e9bc0346c6b86d401879ffb44058f7 | MIT, Copyright (c) 2017 Max Brunsfeld |
| `tree-sitter-css` (tree-sitter/tree-sitter-css) 0.25.0, commit dda5cfc5722c429eaba1c910ca32c2c0c5bb1a3f | MIT, Copyright (c) 2018 Max Brunsfeld |
| `Rearrange` (ChimeHQ/Rearrange) | BSD-3-Clause |
| `TextFormation` (ChimeHQ/TextFormation) | BSD-3-Clause |
| `TextStory` (ChimeHQ/TextStory) | BSD-3-Clause |
| `Sparkle` (sparkle-project/Sparkle) 2.10.1 (app updater) | MIT, Copyright (c) 2006-2017 Andy Matuschak and the other holders in its `LICENSE`; it bundles third-party components with their own notices (below) |
| `swift-argument-parser` (apple/swift-argument-parser) | Apache-2.0 |
| `swift-collections` (apple/swift-collections) | Apache-2.0 |

Sparkle's `LICENSE` carries notices for components bundled in the framework,
which travel with any app that embeds it: bsdiff/bspatch (Colin Percival,
BSD-2-Clause style), sais-lite (Yuta Mori, MIT style), a portable Ed25519
implementation (Orson Peters, zlib style), and `SUSignatureVerifier.m` (Mark
Hamlin, BSD-style). The packaged app must ship Sparkle's `LICENSE` text with
the framework; the pinned checkout is in `menubar/Package.resolved`.

The editor's language layer is `menubar/LanguageSupport` (module
`CommandemLanguages`), Commandem's own code under Commandem's license. The
highlight queries it embeds (`LanguageQueries.swift`) are the grammar
repositories' `queries/` files at the pinned tags, MIT; the one edited query
(TOML) lists its edits beside it.

**Removed 2026-11-16:** `CodeEditLanguages` (CodeEditApp/CodeEditLanguages
0.1.20) had no LICENSE file (GitHub API `license: null`, confirmed against the
repo root) and shipped a prebuilt grammar binary of unreviewable provenance;
it is no longer a dependency or part of the app. `CodeEditSymbols` is gone too
(the upstream package also has no licence; the in-repo stand-in was unused).
`scripts/check_no_codeedit_languages.py` (`make licence-guard`,
`make licence-guard-app`) fails if either returns to the source tree or the
packaged app.

## Apache-2.0 attribution (Swift)

`swift-argument-parser` and `swift-collections` are Apache-2.0. Per §4 of
that license their copyright notices are retained in their respective
package source (`Package.resolved`-pinned); Commandem adds no NOTICE file of
its own because it includes no Apache-2.0 source directly.

## Web client (bundled in `web/dist/app.js`)

`web/dist/app.js` is built by esbuild from `web/src` and bundles `react` and
`react-dom` 19.3.1 (**MIT**, Copyright (c) Meta Platforms, Inc. and
affiliates). The versions are pinned in `web/package-lock.json`. The type
packages (`@types/react`, `@types/react-dom`) are build-time only and are not
bundled.

## Android app (`android/`)

Gradle dependencies are pinned in `android/gradle/libs.versions.toml`. The
AndroidX libraries (core-ktx, lifecycle-runtime-ktx, activity-compose, the
Compose BOM and UI, material3 and its window-size-class and adaptive
artifacts, navigation-compose, window) are **Apache-2.0**, as are
`kotlinx-coroutines-core` and `kotlinx-serialization-json` (JetBrains) and the
Kotlin compiler plugins. Test-only: `junit` (**EPL-1.0**), AndroidX test
junit and espresso-core (**Apache-2.0**). `android/gradle/wrapper/gradle-wrapper.jar`
is the Gradle wrapper (**Apache-2.0**, Gradle Inc.), used to download and run
Gradle 8.11.1; it is a build tool and is not part of the shipped app.

## Windows client (`windows/`)

The WinUI client uses `Microsoft.WindowsAppSDK` 1.6.250602001 (Microsoft Windows App SDK;
see the license terms shipped in the NuGet package, the Microsoft Software
License Terms for the Windows App SDK) and the packages it pulls in. The
version is set in the `windows/` project files. These terms are Microsoft's
own and are not a permissive open-source license; review them before
redistributing a Windows build.

## Raycast extension (`extensions/raycast/`)

`@raycast/api` (**MIT**) is the extension's runtime dependency. Its
development-only tooling (`@raycast/eslint-config`, `typescript`,
`@types/node`) is not distributed with the extension.

## Fixtures from third-party tools

The checked-in Muse adapter schema under
`internal/agents/testdata/muse/schema/` (`msp.schema.json` and
`manifest.json`) is a hand-authored Commandem test fixture for the fake
peer. The schema comment states that it is synthetic and is not the Muse
CLI export or a full protocol specification. That directory has no
separate license file. The fixture is Commandem work and is covered by
the repository Apache-2.0 `LICENSE`. Real CLI schema exports used for
local development stay outside the public tree.


## Anthropic / external CLIs

Commandem **shells out** to the `claude`, `gh`, `gemini`, and `codex` CLIs as
subprocesses and bundles none of their code. It deliberately does not use the
Anthropic SDK (the Commercial ToS bars reverse-engineering the internal
protocol). Those tools are licensed and distributed by their own vendors;
Commandem's Apache-2.0 license covers only Commandem's own code.
