# Contributor entry point and platform honesty

Trigger: owner requested open-source release quality. Source evidence:
CONTRIBUTING still calls the product Polaris, points to nonexistent
`cmd/polaris`, claims no CI and recommends installation as the first build.
README says no Xcode is required and omits platform-specific security limits.
The audited Package.swift also pointed to AppRelaunch; a read-only GitHub
metadata check on 2026-10-03 confirmed that dependency is private. A cached
maintainer build could not prove an anonymous contributor could resolve it.
Mission 640 now replaces it with independently authored local RelaunchSupport;
the original audit evidence is retained, not relabeled as a fresh-build proof.

Mechanism: newcomer documentation drift hides genuine prerequisites and
confuses build capability, runtime support and security properties.
Change: provide a non-installing first-contribution workflow, actual source
paths/hooks/CI posture, explicit platform and dependency limits, and a
separate owner-gated private-helper release task. Do not publish a second
repository, copy its private code into the export, or remove attribution.

Acceptance: verify the native CLI build/version/help and guide-linked paths,
Go module version policy, actual CI triggers and source command registration.
Cross-build Linux and probe Windows compilation, reporting failures honestly;
cross-compilation is not runtime, full-suite or sandbox certification. Keep
full Xcode/app dependency requirements explicit. Run local Go/e2e and link
contracts; no installation, model call, research run or public write.

Out of scope: changing CI's owner-approved triggers, Linux runtime/sandbox
implementation, WSL certification, live provider sign-in, or publication.

## Observed results and scope

On 2026-10-03, source `20d8323e` cross-builds the CLI for Linux/amd64 with
Go 1.27.1, CGO disabled. Windows/amd64 fails on `syscall.Flock`, process
groups, priority APIs and absent Windows integration implementations. Those
are recorded failures, not patched or relabelled as platform support. Native
`make build`, version and help pass without changing the installed CLI;
the development version honestly carries the dirty suffix before commit.

README now distinguishes compiled core, native app, platform integrations,
Commandem sandbox, managed-plugin network isolation and Touch ID. Its sources
are sandbox availability, runtime fail-closed setup, plugin execution and the
helper enrollment path, not an inference that all providers share isolation.
The outdated plugin override name in known-limitations is corrected to the
actual `COMMANDEM_NO_SANDBOX` contract. Stale source/test/LOC counts are removed
rather than replaced by numbers that would drift again.

CONTRIBUTING gives a non-installing build loop, current paths, selected-Xcode
wrapper, PR/workbench workflow and real hook/CI posture. SECURITY uses the
current product/trunk names, conditional private reporting instead of an
unverified email/SLA, and disclosed safety limits rather than an immutable
blanket-floor promise. This does not enable a reporting channel remotely.

The new real-binary e2e checks version/help in isolated HOME, tracks every
local contributor link in Git, pins source-path and guide claims, and compares
the documented CI triggers/hook stage to their actual files. Native help and
the full Go/e2e suite pass. Handbook freshness remains unchanged and passes.
No Swift source changed, so a new full native UI gate is not required for this
documentation-only slice. No CI policy, dependency visibility, installed
artifact, model account or experiment was changed.

Mission 590 is a completed matrix refresh, **not** closure of Missions 588/589
or Windows/WSL certification. Mission 640 subsequently closes the specific
private-helper access blocker: exported source `fd8f0422` resolves/builds the
native product with credentials disabled and isolated caches; full native
tests/snapshots pass separately. See its independent-helper design for exact
scope. This does not authorize publication or certify signing, redistribution,
all platforms or installed runtime behavior.
