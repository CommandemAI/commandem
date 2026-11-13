#!/usr/bin/env bash
# clean-test-defaults.sh -- one-time (and repeatable) cleanup of Commandem TEST
# and harness UserDefaults suites left in ~/Library/Preferences.
#
# DRY RUN BY DEFAULT: lists per-family counts and total size. Nothing is
# deleted unless --apply is given. Only touches regular files named
# <allow-listed prefix><separator?><unique suffix>.plist directly inside the
# preferences directory (override with COMMANDEM_PREFS_DIR for testing).
#
# Trigger (2026-11-12): ~148k files / 2.7 GB in ~/Library/Preferences, >=67k of
# them Commandem test suites never removed (each `UserDefaults(suiteName:)` in
# a test or harness leaves <name>.plist). The prevention is ScratchDefaults
# (menubar/Sources/CommandemMenuBar/ScratchDefaults.swift); this removes the
# backlog.
#
# Safety, in order: (1) the name must start with an entry of ALLOW below,
# which is derived from the suite-name literals in menubar/Tests and the
# harness sources (Snapshot.swift, LiveSnapshot*, LiveSoak, SeededDemo*);
# (2) the rest of the name must contain a UUID or a >=6-digit number, since
# every leaked suite is unique per run, so a fixed-name pref never matches;
# (3) real domains are refused outright: CommandemMenuBar*, com.scarcrux.*,
# com.apple.*, NSGlobalDomain, .GlobalPreferences, loginwindow, anything not
# ending .plist.
set -euo pipefail
APPLY=0
for a in "$@"; do
  case "$a" in
    --apply) APPLY=1 ;;
    -h|--help) sed -n '2,24p' "$0"; exit 0 ;;
    *) echo "usage: $0 [--apply]" >&2; exit 2 ;;
  esac
done
DIR="${COMMANDEM_PREFS_DIR:-$HOME/Library/Preferences}"
export DIR APPLY
exec python3 - <<'PY'
import os, re, sys
DIR = os.environ["DIR"]; APPLY = os.environ["APPLY"] == "1"
ALLOW = sorted(set("""
44e-experiments-suite
ChatPromptQualityTests
ChatTabPersonaLoadoutTests
ChatTabPersonaTests
LaunchPaneReservationTests
LoadoutWorkerPolicyTests
LocalCommentsThreadTests
LocalCommentsThreadTests-default
LocalCommentsThreadTests-edit
LocalCommentsThreadTests-empty
LocalCommentsThreadTests-held
LocalCommentsThreadTests-preview
LocalCommentsThreadTests-refresh
LocalCommentsThreadTests-review
LocalMarkdownReviewModelTests
MatrixLabelBatchTests
MentionRoleWiringTests
NotificationCenterTests
NotificationPreferencesTests
OperatorNoteIdentityTests
PrefsMigrationTests
WebServerSupervisorTests
agent-setup-view
antigravity-catalog-ready
antigravity-catalog-setup
audit-fleet
audit-freshness
board-admission
busy-main-queue
chat-transport-adoption-test
chat-transport-relaunch-detach-test
clean-target-thinking
commandem-agent-account-legacy-codex-test
commandem-agent-account-namespace-test
commandem-agent-identity-test
commandem-approval-notification-test
commandem-attachment-builder
commandem-attachment-contract
commandem-attachment-mounted
commandem-audio-catalog-snapshots
commandem-audit-menu
commandem-chat-agent-resolution-test
commandem-chat-autocontinue-default-test
commandem-chat-check-cold
commandem-chat-check-exit
commandem-chat-full-auto-restart-mode-test
commandem-chat-graceful-pause-resume-test
commandem-chat-history-hooks
commandem-chat-history-unavailable
commandem-chat-interrupted-test
commandem-chat-lastread-test
commandem-chat-model-caption
commandem-chat-options-menu-test
commandem-chat-pane-test
commandem-chat-privacy
commandem-chat-provider-models-test
commandem-chat-quota-hold-test
commandem-chat-style-preset-renderer-test
commandem-chat-tab-cross-pane-drop-test
commandem-chat-tab-root-launch-test
commandem-chat-tab-root-parity-test
commandem-chat-tab-root-transfer-test
commandem-chat-tab-selection-refusal-test
commandem-chat-tab-transfer-delivery-test
commandem-chat-tab-undo-test
commandem-chat-tabs-store-test
commandem-clock-test
commandem-close-tab-shortcut-test
commandem-codex-model-switch-test
commandem-codex-relaunch-pane-test
commandem-codex-relaunch-test
commandem-compact-acceptance
commandem-composer-chrome-interaction-test
commandem-composer-mirror-coordination-test
commandem-composer-model
commandem-composer-roadmap-color-baseline-test
commandem-composer-roadmap-color-same-host-test
commandem-consult-decider-test
commandem-cross-agent-handoff-test
commandem-design-tokens-parity-test
commandem-desktop-gesture-shortcut-hint-assigned-test
commandem-desktop-gesture-shortcut-hint-test
commandem-dictation-menu-fixture
commandem-dictation-refresh-fixture
commandem-file-link-open-default-test
commandem-file-link-open-test
commandem-gesture-settings-hosted-test
commandem-history-real360
commandem-hover-bar-test
commandem-hoverbar-offset-test
commandem-independent-chat-pane-test
commandem-key-bindings-test
commandem-limit-named
commandem-limit-rejection-baseline
commandem-limit-resume-prefs
commandem-local-catalog-manual-refresh-test
commandem-local-catalog-refresh-test
commandem-local-integration-test
commandem-matrix-suggestion-host-test
commandem-mic-picker-test
commandem-middle-native
commandem-named-pipeline
commandem-named-transport
commandem-news-lastread-test
commandem-open-settings-test
commandem-operation-plan-baseline-r5
commandem-operation-plan-capture
commandem-passive-markdown-async
commandem-passive-markdown-route
commandem-pin-default-tab-test
commandem-plan-fast
commandem-plan-owned-visual
commandem-privacy-disclosure
commandem-privacy-origin
commandem-privacy-owner-host
commandem-private-plan-window
commandem-profile-forwarding-test
commandem-profile-picker-test
commandem-project-pane-find-test
commandem-project-prefs-test
commandem-project-saved-views-isolation-test
commandem-provider-session-pick-test
commandem-raw-editor-focus
commandem-recall
commandem-repin-live-state-test
commandem-repin-live-state-userpin-test
commandem-resizable-adoption
commandem-resizable-hosted
commandem-s1-continue-writer
commandem-s1-inprocess
commandem-s1-profile-test
commandem-s1-target-a
commandem-s1-target-b
commandem-saved-view-root-parity-test
commandem-session-copy
commandem-session-info-action
commandem-setup-entry-baseline
commandem-setup-presentation
commandem-shift-tab-routing-test
commandem-show-thinking-test
commandem-spacing-test
commandem-stale-fresh-pick-test
commandem-style-tests
commandem-tab-switch-account-pick-test
commandem-test-guided-destination
commandem-test-legacy-pane-notice
commandem-toolbar-chrome-rendering-test
commandem-toolbar-composer-redesign-test
commandem-window-prefs-test
commandem-workbench-chat-test
commandem.appkit-saved-route
commandem.audio-pixel-fixture
commandem.claude-display
commandem.debug.raw-driver
commandem.history.installation
commandem.history.native-fold
commandem.history.native-projection
commandem.history.projection-prepend
commandem.history.readoption
commandem.homeOrder
commandem.lastProject
commandem.lastSecondary
commandem.limit-resume-capture
commandem.limit-resume-hold-capture
commandem.mounted-short-folded
commandem.pinnedProjects
commandem.restored-pane
commandem.saved-group-render
commandem.saved-route.red
commandem.saved-unit.initial-policy
commandem.saved-unit.native
commandem.snapshot.bubble-code
commandem.startup-history
commandem.tests.appstorage
commandem.tests.chat-check-fresh
commandem.tests.chat-check-start-policy
composer-catalog-effort
composer-context-tests
composer-effort-sample
composer-long-target
composer-native-super-diagnostic
composer-refinement-baseline
composer-stale-effort
composer-v2
context-menu-appearance
context-menu-production
count-main-queue
count-task
created-batch
created-project-drop-baseline
created-project-open-unit
created-project-staged-unit
current-receipt
dashboard-host-scope
dashboard-missing-manifest
evidence-backed-receipt
extra-button-profile-fixture
following-pane
future-mode
gate-a-1
gate-b-1
gate-design-contrast-v1
gesture-feedback-fixture
gesture-profile-fixture
gesture-settings-hosted
gpt-6-astra
guided-completion-defaults
history-menu-native
impossiblebench-lcb-pilot
jump-pill-prefs
limit-resume-adoption
limit-resume-integration
limit-resume-settings
live-relaunch
main-queue
mounted-note
native-appearance-followup
operation-toggle
owned-claude-zero
pair-1
plain-auto
prefs-adoption
privacy-banner-prefs
provider-account-check
receipt-comprehension-v1
reload-baseline-mirrors
reload-baseline-opposite
render-health
responsive-bubbles
roadmap-comments-carrier
roadmap-local-sheet
run-gate-a
run-gate-b
seeded-demo-autostart
settings-initial-pair
settings-mounted
snapshot-composer-metrics
snapshot-composer-refinement
snapshot-composer-v2
snapshot-owner
snapshot-resizable
snapshot-website-showcase
tab-menu-fixture
test-gated-auto
test.monitor-coalescing
test.outbox-stream
test.review-queue
transcript-look
website-media-privacy-canary
website-showcase-fixture-tests
workspace-selection
""".split()), key=len, reverse=True)
UNIQ = re.compile(r"[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}|[0-9]{6,}")
REAL = ("CommandemMenuBar", "com.scarcrux.", "com.apple.", "NSGlobalDomain", ".GlobalPreferences", "loginwindow")
def family(stem, pre):
    return pre
fam = {}; total = 0; size = 0; matched = []
with os.scandir(DIR) as it:
    for e in it:
        n = e.name
        if not n.endswith(".plist") or e.is_symlink() or not e.is_file(follow_symlinks=False):
            continue
        stem = n[:-6]
        if stem.startswith(REAL):
            continue
        for p in ALLOW:
            if stem.startswith(p) and UNIQ.search(stem[len(p):]):
                st = e.stat(follow_symlinks=False)
                c = fam.setdefault(p, [0, 0]); c[0] += 1; c[1] += st.st_blocks * 512
                total += 1; size += st.st_blocks * 512; matched.append(e.path)
                break
print("%s %s" % ("APPLY" if APPLY else "DRY RUN", DIR))
for p, (c, s) in sorted(fam.items(), key=lambda kv: -kv[1][0]):
    print("%8d  %10.1f KB on disk  %s" % (c, s / 1024.0, p))
print("TOTAL %d files, %.1f MB on disk, %d families" % (total, size / 1048576.0, len(fam)))
if APPLY:
    for path in matched:
        try: os.remove(path)
        except FileNotFoundError: pass
    print("removed %d files" % len(matched))
else:
    print("nothing removed (dry run). Re-run with --apply to delete exactly the files counted above.")
PY
