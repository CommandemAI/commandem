---
mission_id: m-b68983ca
---

# Keep the downloaded Metal probe independent of custom toolchains

The owner asked why a successful capped release prebuild was followed by
another compilation during standard installation. Both recorded builds used
the native engine and the same Swift-version marker. Their repeated compilation
cause remains unknown; this change does not establish a cache, performance or
resource improvement.

Source inspection found a separate conditional routing mismatch. The wrapper
executes Swift with `--toolchain XcodeDefault`, but its automatic downloaded
Metal lookup inherited `TOOLCHAINS`. A caller's custom toolchain could therefore
suppress an available automatic fallback, or enable the fallback using a custom
Metal lookup that the standard Swift build would not use. No owner incident
from this condition was observed.

The first proposed repair explicitly pinned the Metal probe to XcodeDefault.
That proposal was refuted before any product edit: under the same beta
`DEVELOPER_DIR` with `TOOLCHAINS` unset, actual automatic `xcrun metal --version`
succeeded using downloaded cryptex version 32023.921, while the explicitly pinned
probe failed with missingMetalToolchain. The original fake had collapsed those
two lookup routes. Its initial results are retained as a model limitation, not
proof that explicit pinning was compatible. A separate read-only observation
also refuted the idea that `xcode-select -p` ignores `DEVELOPER_DIR` on this host.
Version/lookup commands can consult or populate xcrun's lookup cache; these
observations do not establish zero lookup-cache writes. They compiled no source.

The repair clears only `TOOLCHAINS` in a subshell around the automatic Metal
probe. It preserves downloaded-toolchain discovery, the selected developer
folder, the direct-Metal executable guard and existing sandbox behavior. Final
Swift still explicitly selects XcodeDefault and inherits the caller's original
environment. No build-system option, SDK choice, package graph or cache policy
is changed elsewhere.

`python3 scripts/test_swiftpm_toolchain_probe.py` tests this with Python's
standard library and system Bash. It copies the wrapper into private fixtures
and replaces only three absolute command endpoints. Reversing those replacements
must recover every source byte. Fake direct Metal, automatic downloaded lookup
and custom-toolchain availability are independent; explicit-default Metal is
separately unavailable in the host-shaped model. No actual Xcode, compiler,
sandbox or build cache is invoked by these tests.

The amended unchanged-source run delivered all eight controls: six healthy cases
passed, and only the two custom-toolchain opposites failed their routing
assertion. Instrument delivery, final fixed-default Swift arguments and direct
child/group joins remained healthy. The initial Python 3.14 unittest formatter
failure is retained INVALID; the same portable tests run with system Python 3.9.
The original fake model, amended criteria and raw records remain in
`codex-swift-toolchain-probe-20261020` orchestration evidence. The same amended eight controls then all passed after the scoped repair. A
private deliberately bad explicit-pin omission failed the healthy automatic
downloaded-fallback assertion, while its delivered inputs and cleanup remained
healthy. All fixture subprocesses naturally reached sentinel73, were directly
waited, and left no owned group; no actual compiler ran. No full-app or
duplicate-build causal claim follows from these finite wrapper checks.
