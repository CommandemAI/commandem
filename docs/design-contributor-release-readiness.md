# Contributor entry point and platform honesty

Trigger: owner requested open-source release quality. Source evidence:
CONTRIBUTING still calls the product Polaris, points to nonexistent
`cmd/polaris`, claims no CI and recommends installation as the first build.
README says no Xcode is required and omits platform-specific security limits.
The current Package.swift also points to AppRelaunch; a read-only GitHub
metadata check on 2026-10-03 confirms that dependency is private. A cached
maintainer build cannot prove an anonymous contributor can resolve it.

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
