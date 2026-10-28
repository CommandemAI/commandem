---
mission_id: m-b4e341f6
---

# Canonical Claude paths in transcript fixtures

A normal Go push exposed four CLI test failures when its temporary root
contained an underscore. An unchanged-source comparison isolated the cause:
the hyphen-root arm passed, while the underscore-root arm lost only Claude
transcripts. Three fixture writers replaced slashes alone. Native lookup uses
`internal/sources/claude.EncodePath`, which replaces every non-alphanumeric
character with a hyphen to match Claude's external directory convention.

The repair reuses that existing encoder in the Trace, failure-kind and Replay
fixture writers. Production lookup and its intentionally lossy encoding stay
unchanged. The shared transcript fixture and the separate conversation
inventory fixture now use `repo_with_under_score`, so the regression no longer
depends on a randomly generated temporary-root name.

Before replacing the writers, those two directory changes reproduced exactly
four failing top-level tests and two failing Claude subtests. Six Codex,
Gemini and local-provider subtests remained healthy. The failures named the
missing Claude inventory entry, unavailable normalized Replay transcript and
missing Trace sessions. They were fixture discovery failures, not provider
execution or approval failures.

With the same fixture directories and canonical writers, all 12 test nodes
passed. The affected Trace, Replay and conversation-inventory selection then
passed the same 23 nodes normally and with the race detector. The existing
literal `TestEncodePath` contract also passed. Assertions, transcript payloads,
production code and test deadlines were preserved; no new test API or copied
encoder was introduced.

These checks qualify fixture discovery through the existing CLI test driver.
They do not qualify a native Claude process, authentication, account isolation
or permission authority. No vendor command, App build or installation is part
of this test-only unit. The ordinary pre-push full-Go gate remains the release
check; focused results are not a claim that it ran for this unit.

The original hyphen/underscore comparison remains in the catalog campaign's
private `unit2-push-claude-fixture-control` evidence. The new preregistration,
source freezes, baseline, matching runs and independent reviews are retained
under `orchestration/evidence/codex-new-agent-support-20261028/claude-fixture-paths/`.
