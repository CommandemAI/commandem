---
mission_id: m-a7d858c5
---

# Approved snapshot builds must retain their install admission

Trigger: an isolated hook lifecycle integration review found that the
background builder prepares a linked snapshot but calls the newly guarded
installer without the explicit worktree override. The exact primary-main
post-commit allowlist remains necessary; it does not make the worker's linked
snapshot a primary checkout.

Evidence: the root ran seven pure cleanup controls and the actual original
worker through pinned fake Git, nice, build-guard and service functions.
The qualified baseline naturally returned 1 from the outer fixture while
its worker naturally returned 0. Primary admission produced its marker;
the ordinary foreign linked checkout refused without a marker. The worker
trace proved linked-snapshot preparation and build-call delivery, with the
scoped override absent. The installer refused the linked tree, retaining
failure and pending records. Every directly launched child was reaped
without a timeout. The root qualified this negative before treatment.

Mechanism: the snapshot builder is deliberately a linked worktree. The
installer's topology guard refuses linked worktrees unless its named
override is present. Preparing an approved immutable snapshot does not
supply that override automatically. A failed inner build can coexist with
a naturally successful worker script exit, so the receipt checks both the
build markers and the natural child exit rather than equating exit 0 with
an installed artifact.

Change: preserve the complete hook lifecycle candidate through b0b3a54e,
including the exact-main branch and primary/common-Git-dir allowlist and
its linked-main regression test. Prefix only the worker's existing
`nice -n 19 ./menubar/build.sh release install` call with
`COMMANDEM_INSTALL_FROM_WORKTREE=1`. The override is call-scoped. The
standalone foreign linked installer and post-commit admission policies
retain their existing refusal behavior.

Measured effect: the root ran the matching private fixture once. All three
children naturally exited and were reaped: primary 0 with its marker,
foreign 1 without a marker, and worker 0 with the marker. The worker trace
showed snapshot/build delivery and the scoped override present. The fake
installed revision matched the accepted fixture, and pending/failure
records cleared. The root independently read the raw receipt and graded
H1/H2/H4/H5 PASS with H3 supplied by the prior qualified negative.

Confidence: these are delivered real-worker shell semantics under pinned
fake dependencies. They prove neither an actual SDK build nor a live app
install, launch, service operation or restart. No provider calls were made.
Direct-child reaping is not proof about all descendants or whole-machine
quiet. The topology guard's earlier RED/GREEN is the original author's
report; its exact source and named controls are preserved, without replay
by the source-preparation lane. Final whole-base Go, race, vet, build,
normal-hook and normal-land acceptance is a separate integration step.

Integration boundary: use the entire then-current accepted main, retaining
WebDAV and coordinator units plus all foreign roadmap records. Register
the durable workbench normally; isolate test HOME and canonical roadmap
operations afterward. Record the bounded task through `commandem roadmap`
and retain broader objectives at their truthful state. Use normal hooks,
`COMMANDEM_HOOK_DRYRUN=1` and immediate normal workbench land. Then run
primary `make hooks` and verify post-commit/post-merge bytes and mode;
preserve an unrelated pre-push hook. This work does not request native
execution, install/restart, provider quota or a push.

## Local integration acceptance before land

The root graded the complete unfiltered CLI and e2e suites, workbench race,
vet and build PASS. All skips were reviewed. The earlier ./... run remains
NONACCEPTING: its complete failure list is retained below. Exact clean-main
controls reproduce the archive parent_setgid and route failures in the same
private environment. The review fixture now names main explicitly, and the
required-gate recipe restores Homebrew PATH without exclusions. The owned
E2E main-branch admission failure is retained, and its fixture branch now
names main before real hooks are copied. Any reused CLI/race receipts
retain their original execution base and explicit new-source review; fresh
E2E, vet and build are required on the current admitted base. No full-suite
PASS is claimed. Normal hooks, land and primary hook-file verification have
separate completion receipts.

```json
{
  "trigger": "Approved immutable linked snapshot build was refused by its installer topology guard.",
  "mechanism": "The real worker did not pass the call-scoped linked-worktree override.",
  "change": "Preserve whole four-commit hook lifecycle/primary guard and prefix only approved snapshot installer call.",
  "effect": {
    "root_qualified_private_original_worker": "RED",
    "root_qualified_scoped_worker": "GREEN",
    "race": "PASS",
    "complete_cmd_e2e": "PASS",
    "complete_cmd_e2e_unfiltered": true,
    "actual_required_test_nodes": {
      "pass": 4968,
      "skip": 6
    },
    "required_counts_by_gate": {
      "complete-cli": {
        "pass": 3803,
        "skip": 0
      },
      "complete-e2e": {
        "pass": 1165,
        "skip": 6
      }
    },
    "reused_cli_race": true,
    "reuse_original_base": "017398063617967032df01bfb44db577eab467d3",
    "prior_hook_e2e_failure": {
      "verdict": "NONACCEPTING",
      "receipt": "/private/var/tmp/g17-08/complete-e2e.receipt.json",
      "receipt_sha256": "deb78156bc5a074db69d879f24ff13c6554c5aa125084175e5d0af3fff1a5b21",
      "failures": [
        {
          "package": "github.com/CommandemAI/commandem/test/e2e",
          "test": "TestWorkbenchLandRelaysInstallHookOutput"
        },
        {
          "package": "github.com/CommandemAI/commandem/test/e2e",
          "test": null
        }
      ]
    },
    "prior_whole_go": {
      "verdict": "NONACCEPTING",
      "exit": 1,
      "actual_test_node_actions": {
        "pass": 12310,
        "skip": 20
      },
      "failures": [
        {
          "package": "github.com/CommandemAI/commandem/cmd/commandem",
          "test": "TestGetRangeDiffForReviewNormalizesToThreeDot"
        },
        {
          "package": "github.com/CommandemAI/commandem/cmd/commandem",
          "test": null
        },
        {
          "package": "github.com/CommandemAI/commandem/internal/platformimport",
          "test": "TestArchiveSetupUnsafeObjectsRemainUnchanged/parent_setgid"
        },
        {
          "package": "github.com/CommandemAI/commandem/internal/platformimport",
          "test": "TestArchiveSetupUnsafeObjectsRemainUnchanged"
        },
        {
          "package": "github.com/CommandemAI/commandem/internal/platformimport",
          "test": null
        },
        {
          "package": "github.com/CommandemAI/commandem/test/e2e",
          "test": "TestRouteDeterministic"
        },
        {
          "package": "github.com/CommandemAI/commandem/test/e2e",
          "test": "TestRoadmapGuardRejectsIDDrop"
        },
        {
          "package": "github.com/CommandemAI/commandem/test/e2e",
          "test": "TestRoadmapGuardRejectsCampaignIDDrop"
        },
        {
          "package": "github.com/CommandemAI/commandem/test/e2e",
          "test": "TestRoadmapGuardAllowsOrdinaryEdit"
        },
        {
          "package": "github.com/CommandemAI/commandem/test/e2e",
          "test": "TestRoadmapGuardIDDropEscapeHatch"
        },
        {
          "package": "github.com/CommandemAI/commandem/test/e2e",
          "test": null
        }
      ],
      "receipt_sha256": "755979b27bd5d92176954fba1e6cb1028750526fc25cab108e9eb694bc783367",
      "checkpoint_sha256": "fd156d16c0f6229dd2324c54f8f9323729509b768e7aefcd45766b969494d533"
    },
    "clean_main_controls": {
      "verdict": "MATCHING_INHERITED_FAILURES",
      "same_curated_path_as_failed_full_run": true,
      "controls": [
        {
          "case": "archive",
          "exit": 1,
          "failures": [
            {
              "package": "github.com/CommandemAI/commandem/internal/platformimport",
              "test": "TestArchiveSetupUnsafeObjectsRemainUnchanged/parent_setgid"
            },
            {
              "package": "github.com/CommandemAI/commandem/internal/platformimport",
              "test": "TestArchiveSetupUnsafeObjectsRemainUnchanged"
            },
            {
              "package": "github.com/CommandemAI/commandem/internal/platformimport",
              "test": null
            }
          ],
          "stdout_sha256": "e7818d62bdeef57e499d2fc3dad4c967728d6d781fb4ace9feb01daa2269c4f7",
          "receipt_sha256": "40cca3119add8b579d9460a2535356348fcbba4c34a9794cd6e57a152fa99913"
        },
        {
          "case": "route",
          "exit": 1,
          "failures": [
            {
              "package": "github.com/CommandemAI/commandem/test/e2e",
              "test": "TestRouteDeterministic"
            },
            {
              "package": "github.com/CommandemAI/commandem/test/e2e",
              "test": null
            }
          ],
          "stdout_sha256": "0d3132e463a869dfe565da74b96f01408752f41d362024991247c7113acacdbc",
          "receipt_sha256": "933fdfb39cb3ab44c22448685187fe7e868bde2f94ceda64293ffd6870c40edd"
        }
      ]
    },
    "skips_root_reviewed": true,
    "vet": "PASS",
    "build": "PASS"
  },
  "confidence": "Pinned fake dependencies prove delivered shell/guard semantics; no actual SDK/app install/service/restart. Mandatory complete CLI/e2e, race, vet and build acceptance separately actual and root-graded. If CLI/race are reused, their actual execution base remains the original base with an explicit accepted-new-source review; E2E/vet/build run on the current admitted base. Prior ./... remains NONACCEPTING; identical clean-main private-environment controls reproduce the two inherited archive and route failures. No full-suite PASS is claimed. Hook install verification occurs after normal land, outside this pre-land record.",
  "mission_id": "m-a7d858c5",
  "selected_task_id": "t-b50fdc8d",
  "base": "79e241b849916db61c9bcf8f11002daed436577e",
  "unconvicted_followup": {
    "title": "Validate git patch-id producer cleanup on consumer failure",
    "state": "pending",
    "evidence": "Static source concern only; root timebox ended at20:20:22 before any compile/sample.",
    "mechanism": "HYPOTHESIS: git patch-id producer cleanup on consumer failure.",
    "change": "No production or test delta; canonical followup task remains pending.",
    "effect": "UNKNOWN"
  }
}
```
