# Third-party notices

Commandem, Copyright 2026 Scarcrux LLC, is licensed under the Apache License 2.0 (see `LICENSE` and `NOTICE`). This file lists third-party components, which keep their own licenses. Every license found is permissive and compatible with Apache-2.0 distribution.

Draft inventory for the beta checklist, read on 2026-12-06 from commit `79c20e8d3`.
It lists each third-party dependency with the version, the license text that was found, and a source URL.
It does not grant redistribution rights.

## Owner attention

None. The `go-localereader` `v0.0.1` flag is resolved. The only tag has no LICENSE file, and upstream never tagged the commit that added one. The module graph now selects `v0.0.2-0.20220822084749-2491eb6c1c75` (commit `2491eb6c1c75`, 2022-08-22). That commit adds the MIT LICENSE and leaves the six Go sources identical to `v0.0.1`. `bubbletea` calls `NewReader` only from `key_windows.go`, so a darwin or linux build does not compile the package. Removing the module would break a Windows build of `internal/tui`.

Apache-2.0 rows are permissive. They still require keeping the upstream copyright notice. They are not in the attention list.

## How this was read

- **Go.** `go list -m all` from `go.mod` (49 modules). Every module in `go.sum` is in that list. The license is the module cache license file. The source URL is the `pkg.go.dev` page for that version.
- **Swift.** All 22 pins in `menubar/Package.resolved`. Each license file was read from `menubar/.build/checkouts` at a HEAD that matches the pin. `CodeEditSourceEditor` and `CodeEditTextView` are vendored path packages. `contract`, `LanguageSupport`, `RelaunchSupport`, `GestureSupport`, and `ios/Package.swift` are first-party (the iOS package depends only on `../menubar`) and are not listed as third parties. Every remote `.package(url:)` in those Package.swift files is one of the pins below, or a transitive pin already in `Package.resolved`.
- **Web.** All 29 packages in `web/package-lock.json` (lockfileVersion 3). Installed packages were checked against `web/node_modules/<name>/LICENSE`, including the installed `@typescript/typescript-darwin-arm64` package. The other 19 optional `@typescript/typescript-*` packages are not installed here; their license is the lockfile field.

Android Gradle and the Windows projects were not part of this pass. `THIRD_PARTY_LICENSES.md` already names JUnit as EPL-1.0 and the Windows App SDK under Microsoft terms. Those two were not opened again for this draft.

## Go

| Module | Version | License | Role | Source |
|---|---|---|---|---|
| `connectrpc.com/connect` | `v1.21.1` | Apache-2.0 | direct | https://pkg.go.dev/connectrpc.com/connect@v1.21.1 |
| `github.com/aymanbagabas/go-osc52/v2` | `v2.0.1` | MIT | indirect | https://pkg.go.dev/github.com/aymanbagabas/go-osc52/v2@v2.0.1 |
| `github.com/aymanbagabas/go-udiff` | `v0.2.0` | BSD-3-Clause and MIT | indirect | https://pkg.go.dev/github.com/aymanbagabas/go-udiff@v0.2.0 |
| `github.com/bits-and-blooms/bitset` | `v1.22.0` | BSD-3-Clause | indirect | https://pkg.go.dev/github.com/bits-and-blooms/bitset@v1.22.0 |
| `github.com/BurntSushi/toml` | `v1.6.0` | MIT | direct | https://pkg.go.dev/github.com/BurntSushi/toml@v1.6.0 |
| `github.com/charmbracelet/bubbletea` | `v1.3.10` | MIT | direct | https://pkg.go.dev/github.com/charmbracelet/bubbletea@v1.3.10 |
| `github.com/charmbracelet/colorprofile` | `v0.2.3-0.20250311203215-f60798e515dc` | MIT | indirect | https://pkg.go.dev/github.com/charmbracelet/colorprofile@v0.2.3-0.20250311203215-f60798e515dc |
| `github.com/charmbracelet/lipgloss` | `v1.1.0` | MIT | direct | https://pkg.go.dev/github.com/charmbracelet/lipgloss@v1.1.0 |
| `github.com/charmbracelet/x/ansi` | `v0.10.1` | MIT | indirect | https://pkg.go.dev/github.com/charmbracelet/x/ansi@v0.10.1 |
| `github.com/charmbracelet/x/cellbuf` | `v0.0.13-0.20250311204145-2c3ea96c31dd` | MIT | indirect | https://pkg.go.dev/github.com/charmbracelet/x/cellbuf@v0.0.13-0.20250311204145-2c3ea96c31dd |
| `github.com/charmbracelet/x/exp/golden` | `v0.0.0-20240806155701-69247e0abc2a` | MIT | indirect | https://pkg.go.dev/github.com/charmbracelet/x/exp/golden@v0.0.0-20240806155701-69247e0abc2a |
| `github.com/charmbracelet/x/term` | `v0.2.1` | MIT | indirect | https://pkg.go.dev/github.com/charmbracelet/x/term@v0.2.1 |
| `github.com/cpuguy83/go-md2man/v2` | `v2.0.6` | MIT | indirect | https://pkg.go.dev/github.com/cpuguy83/go-md2man/v2@v2.0.6 |
| `github.com/erikgeiser/coninput` | `v0.0.0-20211004153227-1c3628e74d0f` | MIT | indirect | https://pkg.go.dev/github.com/erikgeiser/coninput@v0.0.0-20211004153227-1c3628e74d0f |
| `github.com/evanw/esbuild` | `v0.28.2` | MIT | direct | https://pkg.go.dev/github.com/evanw/esbuild@v0.28.2 |
| `github.com/fsnotify/fsnotify` | `v1.10.1` | BSD-3-Clause | direct | https://pkg.go.dev/github.com/fsnotify/fsnotify@v1.10.1 |
| `github.com/golang-jwt/jwt/v5` | `v5.2.1` | MIT | indirect | https://pkg.go.dev/github.com/golang-jwt/jwt/v5@v5.2.1 |
| `github.com/golang/protobuf` | `v1.5.0` | BSD-3-Clause | indirect | https://pkg.go.dev/github.com/golang/protobuf@v1.5.0 |
| `github.com/google/go-cmp` | `v0.7.0` | BSD-3-Clause | indirect | https://pkg.go.dev/github.com/google/go-cmp@v0.7.0 |
| `github.com/inconshreveable/mousetrap` | `v1.1.0` | Apache-2.0 | indirect | https://pkg.go.dev/github.com/inconshreveable/mousetrap@v1.1.0 |
| `github.com/lucasb-eyer/go-colorful` | `v1.2.0` | MIT | indirect | https://pkg.go.dev/github.com/lucasb-eyer/go-colorful@v1.2.0 |
| `github.com/mattn/go-isatty` | `v0.0.20` | MIT | indirect | https://pkg.go.dev/github.com/mattn/go-isatty@v0.0.20 |
| `github.com/mattn/go-localereader` | `v0.0.2-0.20220822084749-2491eb6c1c75` | MIT | indirect | https://pkg.go.dev/github.com/mattn/go-localereader@v0.0.2-0.20220822084749-2491eb6c1c75 |
| `github.com/mattn/go-runewidth` | `v0.0.16` | MIT | indirect | https://pkg.go.dev/github.com/mattn/go-runewidth@v0.0.16 |
| `github.com/muesli/ansi` | `v0.0.0-20230316100256-276c6243b2f6` | MIT | indirect | https://pkg.go.dev/github.com/muesli/ansi@v0.0.0-20230316100256-276c6243b2f6 |
| `github.com/muesli/cancelreader` | `v0.2.2` | MIT | indirect | https://pkg.go.dev/github.com/muesli/cancelreader@v0.2.2 |
| `github.com/muesli/termenv` | `v0.16.0` | MIT | indirect | https://pkg.go.dev/github.com/muesli/termenv@v0.16.0 |
| `github.com/rivo/uniseg` | `v0.4.7` | MIT | indirect | https://pkg.go.dev/github.com/rivo/uniseg@v0.4.7 |
| `github.com/russross/blackfriday/v2` | `v2.1.0` | BSD-2-Clause | indirect | https://pkg.go.dev/github.com/russross/blackfriday/v2@v2.1.0 |
| `github.com/SherClockHolmes/webpush-go` | `v1.4.0` | MIT | direct | https://pkg.go.dev/github.com/SherClockHolmes/webpush-go@v1.4.0 |
| `github.com/skip2/go-qrcode` | `v0.0.0-20200617195104-da1b6568686e` | MIT | direct | https://pkg.go.dev/github.com/skip2/go-qrcode@v0.0.0-20200617195104-da1b6568686e |
| `github.com/spf13/cobra` | `v1.10.2` | Apache-2.0 | direct | https://pkg.go.dev/github.com/spf13/cobra@v1.10.2 |
| `github.com/spf13/pflag` | `v1.0.9` | BSD-3-Clause | direct | https://pkg.go.dev/github.com/spf13/pflag@v1.0.9 |
| `github.com/xo/terminfo` | `v0.0.0-20220910002029-abceb7e1c41e` | MIT | indirect | https://pkg.go.dev/github.com/xo/terminfo@v0.0.0-20220910002029-abceb7e1c41e |
| `github.com/yuin/goldmark` | `v1.4.13` | MIT | indirect | https://pkg.go.dev/github.com/yuin/goldmark@v1.4.13 |
| `go.yaml.in/yaml/v3` | `v3.0.4` | Apache-2.0 and MIT | direct | https://pkg.go.dev/go.yaml.in/yaml/v3@v3.0.4 |
| `golang.org/x/crypto` | `v0.31.0` | BSD-3-Clause | direct | https://pkg.go.dev/golang.org/x/crypto@v0.31.0 |
| `golang.org/x/exp` | `v0.0.0-20220909182711-5c715a9e8561` | BSD-3-Clause | indirect | https://pkg.go.dev/golang.org/x/exp@v0.0.0-20220909182711-5c715a9e8561 |
| `golang.org/x/mod` | `v0.37.0` | BSD-3-Clause | indirect | https://pkg.go.dev/golang.org/x/mod@v0.37.0 |
| `golang.org/x/net` | `v0.25.0` | BSD-3-Clause | indirect | https://pkg.go.dev/golang.org/x/net@v0.25.0 |
| `golang.org/x/sync` | `v0.21.0` | BSD-3-Clause | direct | https://pkg.go.dev/golang.org/x/sync@v0.21.0 |
| `golang.org/x/sys` | `v0.48.0` | BSD-3-Clause | direct | https://pkg.go.dev/golang.org/x/sys@v0.48.0 |
| `golang.org/x/telemetry` | `v0.0.0-20240228155512-f48c80bd79b2` | BSD-3-Clause | indirect | https://pkg.go.dev/golang.org/x/telemetry@v0.0.0-20240228155512-f48c80bd79b2 |
| `golang.org/x/term` | `v0.46.0` | BSD-3-Clause | direct | https://pkg.go.dev/golang.org/x/term@v0.46.0 |
| `golang.org/x/text` | `v0.39.0` | BSD-3-Clause | direct | https://pkg.go.dev/golang.org/x/text@v0.39.0 |
| `golang.org/x/tools` | `v0.47.0` | BSD-3-Clause | indirect | https://pkg.go.dev/golang.org/x/tools@v0.47.0 |
| `golang.org/x/xerrors` | `v0.0.0-20190717185122-a985d3407aa7` | BSD-3-Clause | indirect | https://pkg.go.dev/golang.org/x/xerrors@v0.0.0-20190717185122-a985d3407aa7 |
| `google.golang.org/protobuf` | `v1.36.12` | BSD-3-Clause | direct | https://pkg.go.dev/google.golang.org/protobuf@v1.36.12 |
| `gopkg.in/check.v1` | `v0.0.0-20161208181325-20d25e280405` | BSD-2-Clause | indirect | https://pkg.go.dev/gopkg.in/check.v1@v0.0.0-20161208181325-20d25e280405 |

## Swift

| Package | Version | License | Source |
|---|---|---|---|
| `rearrange` | `2.1.1 (4de8be41dba3)` | BSD-3-Clause | https://github.com/ChimeHQ/Rearrange |
| `sparkle` | `2.10.1 (ab7d71291238)` | MIT; bundled BSD-2-Clause (bsdiff, SUSignatureVerifier.m), Zlib (ed25519), and MIT (sais-lite) | https://github.com/sparkle-project/Sparkle |
| `swift-argument-parser` | `1.8.2 (6a52f3251125)` | Apache-2.0 | https://github.com/apple/swift-argument-parser |
| `swift-collections` | `1.6.0 (a0cb0954ecb2)` | Apache-2.0 | https://github.com/apple/swift-collections.git |
| `swiftterm` | `1.13.0 (8e7a1e154f47)` | MIT | https://github.com/migueldeicaza/SwiftTerm |
| `swifttreesitter` | `0.25.0 (08ef81eb8620)` | BSD-3-Clause | https://github.com/ChimeHQ/SwiftTreeSitter.git |
| `textformation` | `0.9.0 (b1ce9a14bd86)` | BSD-3-Clause | https://github.com/ChimeHQ/TextFormation |
| `textstory` | `0.9.2 (a52db1a2eca7)` | BSD-3-Clause | https://github.com/ChimeHQ/TextStory |
| `tree-sitter` | `0.25.10 (da6fe9beb4f7)` | MIT | https://github.com/tree-sitter/tree-sitter |
| `tree-sitter-bash` | `0.25.1 (a06c2e4415e9)` | MIT | https://github.com/tree-sitter/tree-sitter-bash |
| `tree-sitter-css` | `0.25.0 (dda5cfc5722c)` | MIT | https://github.com/tree-sitter/tree-sitter-css |
| `tree-sitter-go` | `0.25.0 (1547678a9da5)` | MIT | https://github.com/tree-sitter/tree-sitter-go |
| `tree-sitter-html` | `0.23.2 (5a5ca8551a17)` | MIT | https://github.com/tree-sitter/tree-sitter-html |
| `tree-sitter-javascript` | `0.25.0 (44c892e0be05)` | MIT | https://github.com/tree-sitter/tree-sitter-javascript |
| `tree-sitter-json` | `0.24.8 (ee35a6ebefce)` | MIT | https://github.com/tree-sitter/tree-sitter-json |
| `tree-sitter-markdown` | `0.5.4 (41ff24a6c775)` | MIT | https://github.com/tree-sitter-grammars/tree-sitter-markdown |
| `tree-sitter-python` | `0.25.0 (293fdc02038e)` | MIT | https://github.com/tree-sitter/tree-sitter-python |
| `tree-sitter-rust` | `0.24.2 (77a3747266f4)` | MIT | https://github.com/tree-sitter/tree-sitter-rust |
| `tree-sitter-swift` | `0.7.4-with-generated-files (82bb3a533e08)` | MIT | https://github.com/alex-pinkus/tree-sitter-swift |
| `tree-sitter-toml` | `0.7.0 (64b56832c2cf)` | MIT | https://github.com/tree-sitter-grammars/tree-sitter-toml |
| `tree-sitter-typescript` | `0.23.2 (f975a621f4e7)` | MIT | https://github.com/tree-sitter/tree-sitter-typescript |
| `tree-sitter-yaml` | `0.7.2 (7708026449be)` | MIT | https://github.com/tree-sitter-grammars/tree-sitter-yaml |
| `CodeEditSourceEditor` | `path:menubar/vendor/CodeEditSourceEditor` | MIT | menubar/vendor/CodeEditSourceEditor |
| `CodeEditTextView` | `path:menubar/vendor/CodeEditTextView` | MIT | menubar/vendor/CodeEditTextView |

## Web

The web client bundles `react` and `react-dom`. The type packages and TypeScript are build tools. `csstype`, `scheduler`, and `undici-types` are transitive. The `@typescript/typescript-*` rows are optional per-platform binaries of TypeScript 7.0.2.

| Package | Version | License | Role | Source |
|---|---|---|---|---|
| `@types/node` | `26.6.5` | MIT | direct devDependency | https://registry.npmjs.org/@types/node/-/node-26.6.5.tgz |
| `@types/react` | `19.3.0` | MIT | direct devDependency | https://registry.npmjs.org/@types/react/-/react-19.3.0.tgz |
| `@types/react-dom` | `19.3.0` | MIT | direct devDependency | https://registry.npmjs.org/@types/react-dom/-/react-dom-19.3.0.tgz |
| `react` | `19.3.1` | MIT | direct devDependency | https://registry.npmjs.org/react/-/react-19.3.1.tgz |
| `react-dom` | `19.3.1` | MIT | direct devDependency | https://registry.npmjs.org/react-dom/-/react-dom-19.3.1.tgz |
| `typescript` | `7.0.2` | Apache-2.0 | direct devDependency | https://registry.npmjs.org/typescript/-/typescript-7.0.2.tgz |
| `csstype` | `3.2.3` | MIT | transitive | https://registry.npmjs.org/csstype/-/csstype-3.2.3.tgz |
| `scheduler` | `0.28.0` | MIT | transitive | https://registry.npmjs.org/scheduler/-/scheduler-0.28.0.tgz |
| `undici-types` | `8.9.0` | MIT | transitive | https://registry.npmjs.org/undici-types/-/undici-types-8.9.0.tgz |
| `@typescript/typescript-aix-ppc64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-aix-ppc64/-/typescript-aix-ppc64-7.0.2.tgz |
| `@typescript/typescript-darwin-arm64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-darwin-arm64/-/typescript-darwin-arm64-7.0.2.tgz |
| `@typescript/typescript-darwin-x64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-darwin-x64/-/typescript-darwin-x64-7.0.2.tgz |
| `@typescript/typescript-freebsd-arm64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-freebsd-arm64/-/typescript-freebsd-arm64-7.0.2.tgz |
| `@typescript/typescript-freebsd-x64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-freebsd-x64/-/typescript-freebsd-x64-7.0.2.tgz |
| `@typescript/typescript-linux-arm` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-linux-arm/-/typescript-linux-arm-7.0.2.tgz |
| `@typescript/typescript-linux-arm64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-linux-arm64/-/typescript-linux-arm64-7.0.2.tgz |
| `@typescript/typescript-linux-loong64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-linux-loong64/-/typescript-linux-loong64-7.0.2.tgz |
| `@typescript/typescript-linux-mips64el` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-linux-mips64el/-/typescript-linux-mips64el-7.0.2.tgz |
| `@typescript/typescript-linux-ppc64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-linux-ppc64/-/typescript-linux-ppc64-7.0.2.tgz |
| `@typescript/typescript-linux-riscv64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-linux-riscv64/-/typescript-linux-riscv64-7.0.2.tgz |
| `@typescript/typescript-linux-s390x` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-linux-s390x/-/typescript-linux-s390x-7.0.2.tgz |
| `@typescript/typescript-linux-x64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-linux-x64/-/typescript-linux-x64-7.0.2.tgz |
| `@typescript/typescript-netbsd-arm64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-netbsd-arm64/-/typescript-netbsd-arm64-7.0.2.tgz |
| `@typescript/typescript-netbsd-x64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-netbsd-x64/-/typescript-netbsd-x64-7.0.2.tgz |
| `@typescript/typescript-openbsd-arm64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-openbsd-arm64/-/typescript-openbsd-arm64-7.0.2.tgz |
| `@typescript/typescript-openbsd-x64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-openbsd-x64/-/typescript-openbsd-x64-7.0.2.tgz |
| `@typescript/typescript-sunos-x64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-sunos-x64/-/typescript-sunos-x64-7.0.2.tgz |
| `@typescript/typescript-win32-arm64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-win32-arm64/-/typescript-win32-arm64-7.0.2.tgz |
| `@typescript/typescript-win32-x64` | `7.0.2` | Apache-2.0 | optional platform binary | https://registry.npmjs.org/@typescript/typescript-win32-x64/-/typescript-win32-x64-7.0.2.tgz |

## Counts

- Go modules: 49
- Swift pins and vendored packages: 24
- Web packages: 29
- Flagged: 0. Copyleft: 0. Unclassified license text: 0. `go-localereader` is the pseudo-version above, not tag `v0.0.1`.
