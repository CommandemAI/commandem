---
mission_id: m-b68983ca
---

# One standard macOS build with an explicit jobs cap

The owner asked to investigate repeated build work and resource pressure on
2026-10-20. At `3fb7d088`, the standard `menubar/build.sh` calls the existing
SwiftPM guard with `./swiftpm.sh build -c CONFIG`, without an opt-in jobs
argument. A capped prebuild followed by the standard installer is a scheduling
workaround rather than a single capped standard build.

Private unchanged-source controls recorded exact guard and fake-Swift arguments:
unset preserved the legacy invocation, while explicit `2` was ignored and `0`,
`-1` and nonnumeric input still reached fake Swift. This convicts a missing
wrapper capability. It does not explain compilation invalidation, prove a cache
miss, or establish that an earlier build was unnecessarily repeated.

`COMMANDEM_SWIFT_JOBS=2 ./menubar/build.sh release install` adds exactly two
arguments, `--jobs` and the quoted literal value, to the existing guard command.
Unset or empty keeps the original arguments. Nonempty input must be decimal
digits with at least one nonzero digit; leading zeros remain literal. Zero,
signed values, whitespace and nondigits refuse before guard/Swift without
printing the input. No arithmetic, evaluation or word splitting is involved.
The argument array is always nonempty for system Bash 3.2 with `set -u`.

Configuration/install parsing, linked-worktree installation admission, signing,
packaging and installation remain unchanged. This option controls only the
SwiftPM build invocation; it does not necessarily cap frontend-internal
parallelism such as whole-module-optimization threads. It does not cap unrelated
builds or prove actual CPU/memory use, real SwiftPM acceptance of every decimal,
cache reuse or speed.

The committed Python tests copy the real build script into isolated temporary
contexts. A recording guard executes harmless fake Swift, which exits 73 before
wrapping. Six healthy controls check exact release/debug arguments, defaults,
empty input and a leading-zero literal. Nine invalid-input controls and the
existing linked-worktree install opposite require refusal before fake Swift.
All children have a five-second bound and owned-group cleanup; no compiler,
keychain lookup, signing or installation runs. Private original baseline and
candidate receipts remain in `codex-build-jobs-20261020` and
`codex-swift-jobs-cap-20261020` evidence packets.

On the unchanged script, the same sixteen committed controls produced four
healthy passes and twelve intended capability/refusal failures. The exact
reviewed treatment then passed all sixteen. Both complete runs used system
Python and exited naturally with stable source pins and no owned groups left.
An earlier Python 3.14 attempt observed the first expected semantic refusal
failure, then its unittest failure formatter crashed in linecache; that
incomplete run is retained as an invalid full-run instrument, not counted as
sixteen RED controls. Switching only the launcher to system Python gave the
complete matching RED/GREEN above.

Normal commit hooks and integration remain separate gates. No native build or
performance result is implied by this wrapper-level qualification.
