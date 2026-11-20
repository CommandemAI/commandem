#if DEBUG
import AppKit
import Darwin
import SwiftUI

/// Data-only inventory: synchronous test readers do not enter the MainActor builder.
enum MissionsPaneSnapshotCatalog {
    static var names: [String] {
        [700, 860, 1100].flatMap { width in [false, true].flatMap { open in [false, true].map { dark in
            "missions-pane-\(width)-\(open ? "open" : "closed")-\(dark ? "dark" : "light").png"
        } } }
    }
}

/// Actual project Missions pane, with immutable synthetic source IDs and no CLI.
@MainActor
enum MissionsPaneFixture {
    static let project = "Harbor"
    static let longTitle = "Reservation expiry stays visible while the inspector is open"
    static let sizes: [CGFloat] = [700, 860, 1100]
    static let height: CGFloat = 700
    static func missions() -> [RoadmapMission] {
        let statuses = Array(repeating: "now", count: 146)
            + Array(repeating: "next", count: 12)
            + Array(repeating: "later", count: 8)
            + Array(repeating: "done", count: 789)
        return statuses.enumerated().map { i, status in
            RoadmapMission(stableID: String(format: "m-%08x", i + 1),
                title: i == 0 ? longTitle : "Fixture Mission \(i + 1)", status: status,
                note: i == 0 ? "Keep the selected Mission in the same inspector as the live app." : nil)
        }
    }
    static func root(model: CommandemModel, open: Bool, dark: Bool,
                     roadmapErrors: [String: String] = [:], planErrors: [String: String] = [:],
                     frames: (([String: MissionsPaneFrameObservation]) -> Void)? = nil,
                     missions fixture: [RoadmapMission]? = nil) -> AnyView {
        let missions = fixture ?? missions()
        let preview = RoadmapPreview(missions: missions, passed: 1, total: 1, failing: [])
        var view = RoadmapView(project: project, model: model, preview: preview,
                               previewSelect: open ? 0 : nil, previewTab: .missions)
        view.previewProjectRoadmapErrors = roadmapErrors
        view.previewProjectPlanErrors = planErrors
        view.previewProjectDetailsClosed = !open
        view.previewMissionsFrames = frames
        let absent = CommandemGate.Entry(path: "", readiness: "missing", contract: nil, issues: [], written: false)
        view.previewProjectGateEntries = Dictionary(uniqueKeysWithValues:
            RoadmapView.boardCards(project: project, missions: missions).map { ($0.id, absent) })
        return AnyView(view.environment(\.accessibilityEnabled, true)
            .environment(\.colorScheme, dark ? .dark : .light))
    }
}

extension Snapshot {
    /// This only registers actual component images. An owned caller must still
    /// decode the exact inventory and close its renderer; no live-window proof.
    static func renderMissionsPaneSamples(into dir: String) {
        let suite = "missions-pane-snapshot-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else {
            let reason = "MISSIONS_PANE_FIXTURE_DEFAULTS_UNAVAILABLE"
            try? Data(("{\"reason\":\"" + reason + "\"}\n").utf8).write(
                to: URL(fileURLWithPath: dir).appendingPathComponent("missions-pane-refusal.json"),
                options: .withoutOverwriting)
            FileHandle.standardError.write(Data(("commandem: " + reason + "\n").utf8))
            exit(78)
        }
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        defaults.set("list", forKey: "commandem.roadmapPhaseView")
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        do {
            let projectRoot = FileManager.default.temporaryDirectory
                .appendingPathComponent("missions-pane-render-project-" + UUID().uuidString)
            try FileManager.default.createDirectory(at: projectRoot, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            defer { try? FileManager.default.removeItem(at: projectRoot) }
            let manifest = projectRoot.appendingPathComponent("commandem.toml")
            try Data("name = \"Harbor\"\n".utf8).write(to: manifest, options: .withoutOverwriting)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: manifest.path)
            let projectData = try JSONSerialization.data(withJSONObject: [
                "name": MissionsPaneFixture.project, "working_dir": projectRoot.path, "is_periodic": false])
            let priorProjectNames = TranscriptDoc.knownProjectNames
            defer { TranscriptDoc.knownProjectNames = priorProjectNames }
            model.projects = [try JSONDecoder().decode(CommandemProject.self, from: projectData)]
        for width in MissionsPaneFixture.sizes {
            for open in [false, true] {
                for dark in [false, true] {
                    let name = "missions-pane-\(Int(width))-\(open ? "open" : "closed")-\(dark ? "dark" : "light")"
                    shot(name, into: dir, size: CGSize(width: width, height: MissionsPaneFixture.height)) {
                        MissionsPaneFixture.root(model: model, open: open, dark: dark,
                            roadmapErrors: open ? [MissionsPaneFixture.project: "commandem.toml could not be read or parsed"] : [:],
                            planErrors: open ? ["roadmaps": "fixture roadmap collector incomplete"] : [:])
                            .defaultAppStorage(defaults)
                            .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
        } catch {
            // A setup error is an instrument refusal, never an empty image set.
            // The owned-project defer has already removed any created fixture.
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suite)
            let reason = "MISSIONS_PANE_FIXTURE_PROJECT_UNAVAILABLE"
            try? Data(("{\"reason\":\"" + reason + "\"}\n").utf8).write(
                to: URL(fileURLWithPath: dir).appendingPathComponent("missions-pane-refusal.json"),
                options: .withoutOverwriting)
            FileHandle.standardError.write(Data(("commandem: " + reason + "\n").utf8))
            exit(78)
        }
    }
}
#endif
