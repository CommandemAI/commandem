#if DEBUG
import AppKit
import Darwin
import SwiftUI

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=plan-review-card: the redesigned review card in
    /// four honest states, light and dark. Seeds only; no subprocess runs.
    static func renderPlanReviewCards(into dir: String) {
        let suite = "plan-review-card-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { exit(78) }
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }

        let when = Date(timeIntervalSince1970: 1_794_000_000)
        let shortPlan = """
        ## Plan
        1. Rename `Overview` to `Home` in `web/src/nav.ts`.
        2. Update the two snapshot fixtures in `web/tests/nav.test.ts`.
        3. Run `npm test`.
        """
        let longPlan = (["# Retire the polling loop", "", "## Context", "The sync runner polls every 3 seconds for every project.", "", "## Changes"]
            + (1...16).map { "\($0). Step \($0): update `internal/sync/part\($0).go` and its test." }
            + ["", "## Verification", "- `go test ./internal/sync/...`", "- Run the soak and compare the idle wakeups."]).joined(separator: "\n")

        func facts(_ build: (inout PlanReviewFacts) -> Void) -> PlanReviewFacts {
            var f = PlanReviewFacts(); f.project = "Project7"; f.askedAt = when
            build(&f); return f
        }
        let owner = facts {
            $0.task = "Rename the Overview tab to Home everywhere in the web client. Keep the old route working for a release."
            $0.requestedBy = "owner"; $0.requestedFrom = "Project7 chat"
            $0.agent = "claude"; $0.model = "sonnet"; $0.effort = "medium"
            $0.files = PlanReviewFacts.files(inPlan: shortPlan)
            $0.tokens = 3_800; $0.enforcedBy = "tool floor"
        }
        let agent = facts {
            $0.task = "Plan the removal of the sync polling loop so idle projects stop waking the runner. This came out of the idle-wakeup audit and touches every sync module, so list the order of changes and the tests that prove nothing regressed. " + String(repeating: "More detail follows here. ", count: 12)
            $0.kind = "orchestrate"; $0.agent = "codex"; $0.model = "gpt-5"
            $0.files = PlanReviewFacts.files(inPlan: longPlan)
        }
        // Only fields Go emits today: no requested_by.
        let unattended = facts {
            $0.task = "Rename the Overview tab to Home everywhere in the web client."
            $0.unattended = true; $0.agent = "claude"; $0.model = "sonnet"
            $0.files = PlanReviewFacts.files(inPlan: shortPlan)
        }
        let bare = facts { $0.task = "Look into the flaky sync test" }
        let ok = PlanApprovalUI(canApprove: true)
        let refused = PlanApprovalUI(canApprove: true, refusal: "isolated worktree: git worktree add: exit status 128 (retry with --in-place)")

        func card(_ f: PlanReviewFacts, plan: String, run: String, _ ui: PlanApprovalUI) -> AgentPlanCard {
            AgentPlanCard(runID: run, task: f.task, commandemPath: nil, initialPlan: plan,
                          initialRevision: run.isEmpty ? "sha256:fixture" : nil, project: "Project7",
                          initialFacts: f, approval: ui, onApprove: {}, onEdit: { _ in })
        }
        let cases: [(String, AgentPlanCard, CGFloat)] = [
            ("owner-short", card(owner, plan: shortPlan, run: "", ok), 520),
            ("agent-long", card(agent, plan: longPlan, run: "1790283114-aaaa", ok), 760),
            ("refused", card(unattended, plan: shortPlan, run: "", refused), 620),
            ("no-cost-data", card(bare, plan: "Read the test, find the race, add a wait on the event.", run: "1790283114-bbbb", ok), 420),
        ]
        for (name, view, height) in cases {
            for dark in [false, true] {
                shot("plan-review-card-\(name)-\(dark ? "dark" : "light")", into: dir, size: CGSize(width: 640, height: height)) {
                    view.padding()
                        .defaultAppStorage(defaults)
                        .environment(\.colorScheme, dark ? .dark : .light)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }
}
#endif
