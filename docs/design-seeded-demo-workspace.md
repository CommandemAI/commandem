---
mission_id: m-2b399b0c
---

# Harbor seeded demo workspace

The owner needs a realistic multi-project workspace for screenshots and live
demonstrations without displaying real project data. The existing private demo
is genuine task staging, but exposes only creation and queued plans. Snapshot
fixtures and a fictional website cannot prove an interactive full-app workflow.

## Data and story

Harbor is a fictional equipment-lending product. Harbor Desk is the lending
counter, Harbor API owns reservation rules, Harbor Pocket is a pickup companion,
Harbor Guide explains returns, and Harbor Ops coordinates their public launch.
The seed creates five real, remote-free local Git repositories with working
source and local checks. Their canonical project manifests contain Campaigns,
Missions, tasks, a shared launch theater, dependencies and current-week
commitments. One local diff gives Files and Git something real to inspect.

Generated planning states and Git history are explicitly synthetic. They are not
claims of agent work, model results or successful gates. No passed receipts,
spend, tokens, live agents, accounts or credentials are fabricated. Actual seed
validation and local checks are separate evidence. Dates are anchored to an
explicit date for a repeatable walkthrough; create a fresh root to restart it.
Existing destinations are refused, including empty directories and symlinks.

## Full native app, separate instance

`scripts/demo_workspace.py seed --root NEW_ROOT --date YYYY-MM-DD` creates the
data. `scripts/demo_workspace_launch.py prepare --root ROOT --app-executable
DEBUG_BINARY --cli PRIVATE_CLI` prepares a separate local bundle and pinned CLI
dispatcher. Preparation does not launch or install anything. The explicit
`launch --root ROOT` action runs the demo executable directly, never the owner
App or its URL handler. `cli --root ROOT -- ...` uses the same owned state.

Admission occurs before constructing the normal App and its stored properties.
It requires a physical owned root, unique per-root bundle identifier, actual
Foundation home agreement, a separately owned application scratch directory, separate support state,
empty provider homes, a stopped runner, exact five registrations, no inherited
credentials, and pinned dispatcher/backend bytes. The demo bundle registers no
URL or document handlers. Invalid or release-build requests refuse rather than
falling into the owner app. These are accidental-isolation guards, not an OS
sandbox against malicious code or another process running as the same user.

Measured macOS behavior: Foundation honors the private home but ignores the
delivered `TMPDIR` for `NSTemporaryDirectory`, including its trailing-slash
form. Admission recognizes only the exact independently reported Darwin user
temporary directory, owned by the current user at mode 0700, as framework
metadata. It also admits the exact owned application scratch directory. This
does not turn the shared OS temp directory into demo storage: project-authored
manifest scratch uses the owned context, and startup excludes the process
sampler and snapshot paths that otherwise read fixed temporary filenames.
Framework internals are not claimed to live wholly under the demo root.

The normal app renders the actual private registry and local read models; it
does not inject a snapshot. A persistent demo banner identifies the fictional
workspace. Startup omits orphan adoption, profile warming, preference migration,
global hotkeys, system notifications, operator-note delivery, automatic chat
restart, mobile-server restoration and login-item changes. The stream omits
monitor and deploy-alert flags. Chat start is explicitly unavailable. A pinned
dispatcher permits a small inventory of real local readers and scoped roadmap
and Week edits, and refuses provider, credential, execution and service verbs
without returning fabricated success JSON. Unsupported panes may report an
unavailable action; this first slice is a planning/Files/Git demonstration.

## Verification criteria

- Seed tests must prove five actual repositories and manifests, stable unique
  references, canonical Week resolution, local checks, reproducibility, and
  overwrite/symlink/global-Git-configuration refusal.
- Dispatcher opposites must reject providers, `next` execution, operation start,
  credential verbs and unscoped roadmap mutation while permitting exact local
  reads and scoped planning changes.
- Native admission tests must distinguish the owned fixture from wrong homes,
  bundle identity, provider data, pins, escaped registry paths and malformed
  opt-in; ordinary app behavior must remain unchanged when absent.
- An actual private CLI must read the same five projects, twenty Missions,
  sixty tasks and three Week commitments. Run the five real local check scripts.
- A separately owned normal-app launch must show the banner and actual seeded
  projects; screenshots, Plan/Week edits, quit/reopen and owner preservation are
  runtime criteria, not inferred from compilation or offscreen fixture pixels.

No install, publication, provider turn, full suite or release qualification is
part of this development unit. Until the runtime criteria pass, the workspace
must not be called live-demo ready.

## Development checkpoint

The generator requires Python 3.12 or newer. Preparation binds the exact local
Python executable, workspace path and built artifacts; move neither the prepared
workspace nor that interpreter. Create a new destination when either changes.
Use `Open Harbor Demo.command`, not the bare app bundle, so the isolated launch
environment is delivered. This development launcher requires a Debug executable.

The prepared Harbor workspace has been read through its actual pinned dispatcher:
five repositories, five Campaigns, twenty Missions, sixty tasks, fifteen Git
commits and three current-week commitments. All ten local project checks passed.
A task state and an additional Week commitment were edited, reread by new CLI
processes, and restored using normal verbs. Six seed tests, six launcher tests
and eleven current native admission methods passed. Earlier failed instruments
and the incorrect private-Foundation-temp assumption remain in development
evidence rather than being relabeled as passing runs.

The separate normal app constructed successfully. Computer control refused the
Commandem Demo target, so it was stopped by an identity-checked process signal;
that is not a natural UI quit. No alternate UI access was attempted. Screenshots,
banner inspection, live clicks, UI edits and quit/reopen remain unverified. The
Mission remains in progress until those runtime criteria can be exercised.
