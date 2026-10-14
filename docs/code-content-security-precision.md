# Code-content security pattern scan: per-rule precision/recall

> Auto-generated from `internal/codescan` by `TestCodeScanPrecision`.
> Do not edit by hand -- run the test to regenerate
> (`COMMANDEM_UPDATE_CODESCAN_DOC=1 go test ./internal/codescan/`).

`commandem codescan` scans source CONTENT (not declared dependencies -- see `vulns`/`internal/vulnscan` for that -- and not tool EXECUTION -- see `policy`/the RiskyToolDenylist floor) for a frozen set of well-known, dangerous patterns: eval/exec injection, unsafe deserialization, shell-injection, XSS sinks, disabled TLS verification, weak crypto, GitHub Actions script injection, and hardcoded credentials. This is PATTERN MATCHING over source text, line-by-line -- not an AST-aware static analyzer -- so it will miss a pattern split across lines and will false-positive on some look-alikes. This benchmark measures exactly how well each rule discriminates its own true-positive pattern from a documented look-alike false-positive class, on a labelled, hand-built corpus `internal/codescan` controls -- NOT a claim about precision over arbitrary real-world code, which will always be noisier than a corpus designed to be discriminable.

## Headline

- **Overall precision: 100.0%** (TP=21 FP=0)
- **Overall recall: 100.0%** (TP=21 FN=0)
- Rules measured: **17** of 17 in the frozen set

## Per-rule breakdown

| Rule | Language | Severity | TP | FP | FN | Precision | Recall |
|---|---|---|---:|---:|---:|---:|---:|
| `py-eval-exec` | python | high | 1 | 0 | 0 | 100.0% | 100.0% |
| `py-unsafe-deserialize` | python | critical | 2 | 0 | 0 | 100.0% | 100.0% |
| `py-yaml-unsafe-load` | python | high | 1 | 0 | 0 | 100.0% | 100.0% |
| `py-shell-true` | python | critical | 1 | 0 | 0 | 100.0% | 100.0% |
| `py-os-system` | python | high | 1 | 0 | 0 | 100.0% | 100.0% |
| `py-tls-verify-disabled` | python | high | 1 | 0 | 0 | 100.0% | 100.0% |
| `js-eval-injection` | javascript | high | 2 | 0 | 0 | 100.0% | 100.0% |
| `js-xss-innerhtml` | javascript | high | 1 | 0 | 0 | 100.0% | 100.0% |
| `js-xss-insertadjacenthtml` | javascript | high | 1 | 0 | 0 | 100.0% | 100.0% |
| `react-dangerously-set-html` | javascript | high | 1 | 0 | 0 | 100.0% | 100.0% |
| `js-document-write` | javascript | medium | 1 | 0 | 0 | 100.0% | 100.0% |
| `js-tls-reject-unauthorized-false` | javascript | high | 1 | 0 | 0 | 100.0% | 100.0% |
| `go-exec-shell-injection` | go | critical | 1 | 0 | 0 | 100.0% | 100.0% |
| `go-tls-insecure-skip-verify` | go | critical | 1 | 0 | 0 | 100.0% | 100.0% |
| `crypto-aes-ecb` | cross-language | medium | 2 | 0 | 0 | 100.0% | 100.0% |
| `gh-actions-script-injection` | github-actions | high | 1 | 0 | 0 | 100.0% | 100.0% |
| `secrets-hardcoded-credential` | cross-language | high | 2 | 0 | 0 | 100.0% | 100.0% |

## Scope and honesty

- Only `critical`/`high` severity findings ever raise attention (`commandem status`); `medium`/`low` stay visible-but-quiet in `commandem codescan` output (the burst-vs-storm discipline).
- This package never auto-acts on a finding -- it reports; remediation stays a human decision, like `vulns`.
- A rule is line-based: a pattern split across multiple lines inside one call (e.g. a multi-line `subprocess.run(\n    cmd,\n    shell=True,\n)`) is a documented miss, not a bug.
- The GitHub Actions rule approximates "is this interpolated into a shell command" with a line-shape heuristic (a bare `KEY: ${{ expr }}` line is treated as the safe `env:`-indirection fix), not real YAML/context parsing.
