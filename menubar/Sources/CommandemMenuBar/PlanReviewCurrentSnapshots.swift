#if DEBUG
import AppKit
import Darwin
import SwiftUI

enum PlanReviewCurrentSnapshotCatalog {
    static var names: [String] {
        ["legacy", "queued"].flatMap { source in [700, 1100].flatMap { width in
            ["light", "dark"].map { "stored-plan-review-current-\(source)-\(width)-\($0).png" }
        } }
    }
}

extension Snapshot {
    /// Current production components, before the requested review redesign.
    /// The stored legacy record includes a plan; AgentStatus cannot carry it.
    static func renderStoredPlanReviewCurrent(into dir: String) {
        guard let home = ProcessInfo.processInfo.environment["HOME"],
              home.hasPrefix("/tmp/") || home.hasPrefix("/private/tmp/"),
              ProcessInfo.processInfo.environment["CFFIXED_USER_HOME"] == home,
              let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"],
              support.hasPrefix(home + "/") else {
            FileHandle.standardError.write(Data("commandem: PLAN_REVIEW_FIXTURE_REQUIRES_PRIVATE_STATE\n".utf8))
            exit(78)
        }
        let suite = "stored-plan-current-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { exit(78) }
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        let request = "Read-only question: compare the existing export paths and explain their tradeoffs. Do not change files."
        let plan = """
        # Export paths: read-only comparison

        ## What exists
        - The local export preserves the original document.
        - The shared export produces a portable copy.

        ## Tradeoffs
        Keep the original when editing again; use the portable copy when sharing.
        The current command is `export --format markdown`.

        ## Recommendation
        This answers the question. No implementation or file changes are proposed.
        """
        do {
            let record: [String: Any] = ["project": "Harbor", "task": request, "plan": plan,
                "phase": "planned", "agent": "claude", "model": "sonnet", "effort": "low",
                "created_at": "2026-11-15T12:29:50Z", "updated_at": "2026-11-15T12:30:11Z"]
            let data = try JSONSerialization.data(withJSONObject: record)
            let stored = try JSONSerialization.data(withJSONObject: ["schema_version": 2, "agents": ["Harbor": record]])
            let file = URL(fileURLWithPath: support).appendingPathComponent("agents.json")
            try stored.write(to: file, options: .withoutOverwriting)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
            let agent = try JSONDecoder().decode(AgentStatus.self, from: data)
            let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            model.commandemPath = nil
            let state = ControlPaneState(hasManifest: true,
                manifest: ControlManifest(checkCommand: "git status --porcelain"),
                check: ControlCheck(ok: false, failing: ["git clean"], startedAt: nil))
            for source in ["legacy", "queued"] {
                for width in [700, 1100] {
                    for dark in [false, true] {
                        let name = "stored-plan-review-current-\(source)-\(width)-\(dark ? "dark" : "light")"
                        shot(name, into: dir, size: CGSize(width: width, height: 750)) {
                            Group {
                                if source == "legacy" {
                                    ActionsPaneView(project: "Harbor", workingDir: "/fixture/harbor",
                                        agent: agent, model: model, preview: state, previewAgentOpen: true, previewPlan: plan,
                                        previewPlanRevision: "sha256:" + String(repeating: "a", count: 64))
                                } else {
                                    AgentPlanCard(runID: "fixture-stored-plan", task: request,
                                        commandemPath: nil, initialPlan: plan, expanded: true)
                                        .padding()
                                }
                            }
                            .defaultAppStorage(defaults)
                            .environment(\.colorScheme, dark ? .dark : .light)
                            .preferredColorScheme(dark ? .dark : .light)
                        }
                    }
                }
            }
        } catch {
            FileHandle.standardError.write(Data("commandem: PLAN_REVIEW_FIXTURE_SETUP_REFUSED\n".utf8))
            exit(78)
        }
    }
}
#endif
