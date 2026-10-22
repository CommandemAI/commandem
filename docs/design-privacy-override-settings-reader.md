---
mission_id: m-cbf4e861
---

# Inert owner privacy settings reader

This is safeguard 1 of the separately approved project override implementation,
on `origin/main` a5ba35b0. The accepted authorization design (`e2607d31`) requires
an inert settings reader before capture may enable any selection. The owner
approved this reader and then a separate durable audit unit, not capture,
admission, a preference writer, UI or provider wiring. Those remain pending.

## Mechanism and narrow change

The general `LoadPreferences` may migrate legacy JSON and write settings/lock
files; `SettingsPath` may migrate the legacy support directory. The new
`support.ReadProjectPrivacyOverride` uses only `InspectionPath("settings.toml")`
and a bounded regular-file read. Existing general preferences methods, settings
writes and launch checks are unchanged. No runtime consumer calls the new API;
its Booleans describe configuration, not authorization or a frozen run grant.
It does not authenticate the owner or validate registry membership. Its caller
must already have resolved the retained project name and canonical root.

The new reader admits at most 1 MiB of serialized settings and 256 binding rows.
It checks the captured regular-file identity, extent and mtime, reads only that
extent plus one byte, then rechecks the descriptor and current path and checks
Close before decoding/returning any configured value. Darwin/Linux use
NOFOLLOW|NONBLOCK so a swapped final symlink/FIFO cannot be followed or block an
open. Other platforms fail closed for an existing settings file rather than
substituting an unsafe open. Missing settings returns the normal all-off value.
These are bounded observed checks, not complete ancestry confinement, a total
TOML heap bound, arbitrary filesystem-latency deadline, authentication, or
protection against every same-UID mutation.
Reading may affect filesystem access metadata; "inert" means no application
writes, migration, repair, locks, cache or environment mutation.

The strict decoder requires authorization schema 1 when records exist, rejects
future/ill-typed general schema, unknown authorization table/record keys,
duplicate exact tuples, invalid scalar types and invalid identity/root shapes.
Missing Boolean fields mean off. Unrelated general settings are allowed. Every
row is checked before returning a match; a later malformed row or duplicate
cannot hide behind an earlier match. File/parse failures return a zero result
and an allowlisted typed cause, without exposing raw values, keys or I/O paths.
No result is selected by substring, case folding, normalization, current working
directory or root-prefix inheritance. Same-name or same-root mismatches report
stale identity with both values off. Full name-and-root changes with no exact or
partial correspondence remain simply unconfigured, without guessing an old
binding. No old record is rewritten or deleted.

## Failing-first qualification

Main had no such API. The initial functional baseline was an explicitly unlanded
prototype using the existing general loader, ordinary read and loose typed TOML
decode. It is saved as an instrument and is not a historical-main regression
claim. Tests compiled and delivered exact and bad settings through the real
reader entry point. After a test-file platform tag was added, its qualified
baseline had 9 healthy nodes and 17 failed nodes (including parents): schema,
unknown key, duplicate tuple, identity, cap and symlink controls distinguished
it from a closed reader, and legacy JSON migration actually produced settings
and a lock file in private state. The same 26 test identities and exact test
bytes passed with the matching reader. The earlier equivalent baseline remains
retained; no missing-symbol failure is counted as RED.

Additional descriptor controls use actual temporary files, swapping to FIFO or
symlink at the open boundary and injecting finite metadata/read/close failures.
They witness delivery and close owned descriptors. Migration checks use a fake
Mac home/legacy support directory. Deliberately omitting InspectionPath and Close
error handling failed the real directory-move and close-error controls while
8 healthy nodes passed; exact source was restored before matching. Expanded
60-node normal and race controls passed. This is omission-based feature
qualification, not an owner incident or an authorization claim.

Final review added a NUL-root shape control against the actual candidate. Its
healthy arm passed and invalid arm failed because an impossible canonical root
was reported as merely stale instead of a closed identity error. A single
identity-validation condition fixes that without changing valid tuple handling;
its exact test is retained in the final package runs.

Evidence and final source pins are in support
`orchestration/evidence/codex-privacy-override-reader-20261022/READY.json`.
Normal/race package, vet, contract, compiler and normal-hook results are recorded
there after actual completion. Windows safe-open behavior is deliberately
unavailable; any cross-compiled test binary is compilation evidence only. No
provider, live owner setting, native UI, full-repository suite, install or restart
is exercised. Safeguard 2 and all permission-lifting wiring remain separate.
