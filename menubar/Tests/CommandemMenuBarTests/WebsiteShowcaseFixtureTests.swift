import AppKit
import CryptoKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Candidate-only fixture acceptance. The dedicated factory is new API, so
/// these tests are not represented as current-source semantic RED controls.
/// Trigger: the checked-in Home image/source shows two projects and empty Fleet;
/// the checked-in Plan image/source shows seven missions in three projects.
/// The opposite inputs below calibrate this observer, not a product regression.
@MainActor
final class WebsiteShowcaseFixtureTests: XCTestCase {
    private let asOf = Date(timeIntervalSince1970: 1_700_000_000)

    private func withPrivatePreferences(_ body: (UserDefaults) throws -> Void) throws {
        try requireFreshIsolatedProcess()
        let suiteName = "website-showcase-fixture-tests-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName))
        let prior = TestPrefsOverride.active
        let priorProjectNames = TranscriptDoc.knownProjectNames
        TestPrefsOverride.active = defaults
        defer {
            TranscriptDoc.knownProjectNames = priorProjectNames
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suiteName)
        }
        try body(defaults)
    }

    private struct RegistryObservation: Equatable {
        let projects: Int
        let attention: Int
        let active: Int
        let quiet: Int
    }

    private func observe(_ model: CommandemModel) -> RegistryObservation {
        .init(projects: model.projects.count, attention: model.attentionProjects.count,
            active: model.activeProjects.count, quiet: model.quietProjects.count)
    }

    func testDedicatedRegistryHasThirtyExactSyntheticIdentitiesAndBuckets() throws {
        try withPrivatePreferences { _ in
            let fixture = Snapshot.websiteShowcaseFixture(captureAsOf: asOf)
            let expected = RegistryObservation(projects: 30, attention: 3, active: 6, quiet: 21)
            XCTAssertEqual(observe(fixture.model), expected)
            XCTAssertEqual(fixture.model.projects.count,
                fixture.model.attentionProjects.count + fixture.model.activeProjects.count + fixture.model.quietProjects.count)
            let names = fixture.model.projects.map(\.name)
            XCTAssertEqual(Set(names).count, 30)
            let roots = fixture.model.projects.map(\.workingDir)
            XCTAssertEqual(Set(roots).count, 30)
            for project in fixture.model.projects {
                let slug = project.name.lowercased().replacingOccurrences(of: " ", with: "-")
                XCTAssertEqual(project.workingDir, "/synthetic/" + slug)
                XCTAssertFalse(project.name.isEmpty)
            }
            XCTAssertNil(fixture.model.commandemPath)
            XCTAssertTrue(fixture.model.streamConnected)
            XCTAssertEqual(fixture.model.lastUpdated, asOf)
            XCTAssertNil(fixture.model.lastError)
        }
    }

    func testSameRegistryObserverDiscriminatesExistingSmallAndEmptyInputs() throws {
        try withPrivatePreferences { _ in
            let large = Snapshot.websiteShowcaseFixture(captureAsOf: asOf).model
            let small = Snapshot.reviewQueueFixtureModel(count: 7)
            let empty = Snapshot.reviewQueueFixtureModel(count: 0)
            empty.projects = []
            let target = RegistryObservation(projects: 30, attention: 3, active: 6, quiet: 21)
            XCTAssertEqual(observe(large), target)
            XCTAssertEqual(observe(small), .init(projects: 2, attention: 1, active: 0, quiet: 1))
            XCTAssertEqual(observe(empty), .init(projects: 0, attention: 0, active: 0, quiet: 0))
            XCTAssertNotEqual(observe(small), target, "two-project calibration must reject the thirty-project claim")
            XCTAssertNotEqual(observe(empty), target, "empty calibration must reject the thirty-project claim")
        }
    }

    func testExistingGlobalFixturesKeepTheirSmallContracts() throws {
        // The legacy six-project factory calls the ordinary model initializer,
        // whose notification store reads UserDefaults.standard. Do not run that
        // legacy control in a process whose standard defaults might be owner's.
        try requireFreshIsolatedProcess()
        try withPrivatePreferences { _ in
            let standard = Snapshot.fixtureModel()
            XCTAssertEqual(standard.projects.count, 6)
            XCTAssertEqual(Set(standard.projects.map(\.name)), Set([
                "Data Pipeline", "API Server", "Mobile App", "Design System", "Auth Service", "Marketing Site",
            ]))
            let review = Snapshot.reviewQueueFixtureModel(count: 7)
            XCTAssertEqual(review.projects.map(\.name), ["alpha", "beta"])
            XCTAssertEqual(review.reviewTotal, 7)
            XCTAssertEqual(review.notificationCount, 3)
        }
    }

    func testRunsUseActualProductionClassifiersAndExactProjectBindings() throws {
        try withPrivatePreferences { _ in
            let fixture = Snapshot.websiteShowcaseFixture(captureAsOf: asOf)
            let runs = fixture.fleet.runs
            XCTAssertEqual(runs.count, 12)
            XCTAssertEqual(Set(runs.map(\.run_id)).count, 12)
            XCTAssertEqual(runs.filter(\.isInFlight).count, 6)
            XCTAssertEqual(runs.filter(\.isPending).count, 6)
            XCTAssertEqual(runs.filter { $0.phase == "executing" }.count, 5)
            XCTAssertEqual(runs.filter { $0.phase == "planning" }.count, 1)
            XCTAssertEqual(runs.filter { $0.phase == "queued" }.count, 4)
            XCTAssertEqual(runs.filter { $0.phase == "awaiting_approval" }.count, 2)
            XCTAssertTrue(runs.filter(\.isTerminal).isEmpty)
            let projects = Set(fixture.model.projects.map(\.name))
            XCTAssertTrue(Set(runs.map(\.project)).isSubset(of: projects))
            XCTAssertEqual(Set(runs.filter(\.isInFlight).map(\.project)),
                Set(fixture.model.activeProjects.map(\.name)))
            let empty: [AgentRunJSON] = []
            XCTAssertEqual(empty.filter(\.isInFlight).count, 0)
            XCTAssertEqual(empty.filter(\.isPending).count, 0)
            XCTAssertNotEqual(empty.filter(\.isInFlight).count, runs.filter(\.isInFlight).count)
        }
    }

    func testCanonicalReviewCategoriesAndNotificationsRemainDistinct() throws {
        try withPrivatePreferences { _ in
            let fixture = Snapshot.websiteShowcaseFixture(captureAsOf: asOf)
            let inbox = fixture.fleet.inbox
            let approvals = inbox.filter { $0.kind == "approval" }
            let plans = inbox.filter { $0.kind == "plan" }
            let reviews = inbox.filter { $0.kind == "run" }
            XCTAssertEqual(inbox.count, 7)
            XCTAssertEqual(Set(inbox.map(\.id)).count, 7)
            XCTAssertEqual(approvals.count, 3)
            XCTAssertEqual(plans.count, 2)
            XCTAssertEqual(reviews.count, 2)
            XCTAssertTrue(inbox.filter { $0.kind == "review" }.isEmpty,
                "PR-inclusive Inbox is not included in this canonical no-PR sample")
            XCTAssertEqual(fixture.fleet.approvals.count, 3)
            XCTAssertEqual(Set(approvals.map(\.ref)), Set(fixture.fleet.approvals.map(\.id)))
            XCTAssertEqual(Set(fixture.model.pendingApprovals.map(\.id)), Set(approvals.map(\.ref)))
            let planIDs = Set(fixture.fleet.runs.filter { $0.phase == "awaiting_approval" }.map(\.run_id))
            XCTAssertEqual(Set(plans.map(\.ref)), planIDs)
            XCTAssertEqual(fixture.model.reviewTotal, approvals.count + plans.count + reviews.count)
            XCTAssertEqual(fixture.model.notificationCount, 4,
                "three tool approvals plus uncovered Flint attention are separate from canonical review7")
            XCTAssertNotEqual(fixture.model.notificationCount, fixture.model.reviewTotal)
        }
    }

    func testFourCompletedReceiptsContainOnlyTwoDistinctReviewBranches() throws {
        try withPrivatePreferences { _ in
            let fixture = Snapshot.websiteShowcaseFixture(captureAsOf: asOf)
            let receipts = fixture.fleet.receipts
            XCTAssertEqual(receipts.count, 4)
            XCTAssertTrue(receipts.allSatisfy { $0.reason == "done" })
            let retained = receipts.filter { $0.branch?.isEmpty == false }
            XCTAssertEqual(retained.count, 2)
            XCTAssertEqual(receipts.filter { $0.branch == nil || $0.branch == "" }.count, 2)
            let branchKeys = retained.compactMap { row in row.branch.map { row.project + "\t" + $0 } }
            XCTAssertEqual(Set(branchKeys).count, 2)
            XCTAssertEqual(Set(retained.compactMap(\.branch)),
                Set(fixture.fleet.inbox.filter { $0.kind == "run" }.map(\.ref)))
            XCTAssertEqual(fixture.fleet.git?.total, 30)
            XCTAssertEqual(fixture.fleet.git?.git, 30)
            XCTAssertEqual(fixture.fleet.git?.extra_branches, 2)
        }
    }

    /// This is a fixture validator, not a new production resolver. It observes
    /// exact source refs using the shipped card.ref identity.
    private func unresolvedDependencies(_ cards: [CommandemRoadmapBoard.Mission]) -> Set<String> {
        let refs = Set(cards.map(\.ref))
        return Set(cards.flatMap(\.dependsOn).filter { !refs.contains($0) })
    }

    func testFortyEightPlanIdentitiesStatusesTasksAndDependenciesAgree() throws {
        try withPrivatePreferences { _ in
            let fixture = Snapshot.websiteShowcaseFixture(captureAsOf: asOf)
            let cards = fixture.cards
            XCTAssertEqual(cards.count, 48)
            XCTAssertEqual(Set(cards.map(\.id)).count, 48)
            XCTAssertEqual(Set(cards.compactMap(\.missionID)).count, 48)
            XCTAssertEqual(Set(cards.map(\.project)), Set(fixture.model.projects.map(\.name)))
            for (status, count) in [("now", 10), ("next", 18), ("later", 12), ("done", 8)] {
                XCTAssertEqual(cards.filter { $0.status == status }.count, count, status)
            }
            XCTAssertEqual(Set(fixture.tasks.keys), Set(cards.map(\.id)))
            for card in cards {
                let tasks = try XCTUnwrap(fixture.tasks[card.id])
                XCTAssertEqual(tasks.count, 4, card.ref)
                XCTAssertEqual(tasks.filter { $0.done == true }.count, card.tasksDone, card.ref)
                XCTAssertEqual(card.tasksTotal, tasks.count, card.ref)
                XCTAssertNil(card.gateID, "the fixture must not invent a preflighted outcome gate")
                XCTAssertNil(card.gateReadiness)
            }
            let first = try XCTUnwrap(cards.first)
            XCTAssertEqual(first.project, "Cedar API")
            XCTAssertEqual(first.ref, "Cedar API@m-60000000")
            XCTAssertEqual(first.tasksDone, 2)
            XCTAssertEqual(first.tasksTotal, 4)
            XCTAssertTrue(unresolvedDependencies(cards).isEmpty)
            let flint = try XCTUnwrap(cards.first { $0.project == "Flint Site" && $0.index == 1 })
            XCTAssertEqual(flint.dependsOn, [first.ref])
        }
    }

    func testSameDependencyValidatorRejectsARealPrivateDanglingInput() throws {
        try withPrivatePreferences { _ in
            let valid = Snapshot.websiteShowcaseFixture(captureAsOf: asOf).cards
            XCTAssertTrue(unresolvedDependencies(valid).isEmpty)
            var invalid = valid
            invalid[0].dependsOn = ["Missing Sample@m-6fffffff"]
            XCTAssertEqual(unresolvedDependencies(invalid), ["Missing Sample@m-6fffffff"])
            XCTAssertFalse(unresolvedDependencies(invalid).isEmpty,
                "the calibration must reject missing dependency input instead of approving every fixture")
            XCTAssertTrue(unresolvedDependencies(valid).isEmpty, "the frozen valid source must remain unchanged")
        }
    }

    private func requireFreshIsolatedProcess() throws {
        let environment = ProcessInfo.processInfo.environment
        guard environment["COMMANDEM_WEBSITE_SHOWCASE_ISOLATED"] == "1",
              let admitted = environment["COMMANDEM_WEBSITE_SHOWCASE_PRIVATE_ROOT"] else {
            throw XCTSkip("mounted showcase observer requires a separately launched fresh isolated process")
        }
        let root = URL(fileURLWithPath: admitted, isDirectory: true).resolvingSymlinksInPath().path
        guard root.hasPrefix("/"), root.split(separator: "/").count >= 4,
              root == URL(fileURLWithPath: admitted).standardizedFileURL.path else {
            XCTFail("the admitted process root must be an absolute canonical owned directory")
            throw IsolationFailure.invalidRoot
        }
        let attributes = try FileManager.default.attributesOfItem(atPath: root)
        guard attributes[.type] as? FileAttributeType == .typeDirectory,
              (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700 else {
            XCTFail("the admitted process root must be a private regular directory")
            throw IsolationFailure.invalidRoot
        }
        let admittedHome = try XCTUnwrap(environment["HOME"])
        let expectedHome = URL(fileURLWithPath: admittedHome, isDirectory: true).resolvingSymlinksInPath().path
        let foundationHome = URL(fileURLWithPath: NSHomeDirectory(), isDirectory: true).resolvingSymlinksInPath().path
        let fileManagerHome = FileManager.default.homeDirectoryForCurrentUser.resolvingSymlinksInPath().path
        guard foundationHome == expectedHome, fileManagerHome == expectedHome else {
            XCTFail("actual Foundation HOME must equal the admitted private HOME before any fixture construction")
            throw IsolationFailure.invalidRoot
        }
        for key in ["HOME", "CFFIXED_USER_HOME", "COMMANDEM_HOME", "POLARIS_HOME",
                    "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "TMPDIR", "TMP", "TEMP"] {
            let raw = try XCTUnwrap(environment[key], "missing admitted private root for \(key)")
            let path = URL(fileURLWithPath: raw, isDirectory: true).resolvingSymlinksInPath().path
            guard path == root || path.hasPrefix(root + "/") else {
                XCTFail("\(key) must be within the admitted owned root")
                throw IsolationFailure.invalidRoot
            }
        }
    }

    private enum IsolationFailure: Error { case invalidRoot }

    private func artifactOutputRoot() throws -> URL {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_WEBSITE_SHOWCASE_CONTROLS_DIR"], !path.isEmpty else {
            throw XCTSkip("explicit fresh durable controls output directory required")
        }
        let url = URL(fileURLWithPath: path, isDirectory: true)
        guard path.hasPrefix("/"), url.resolvingSymlinksInPath().path == url.path,
              !["/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp"].contains(where: { path == $0 || path.hasPrefix($0 + "/") }) else {
            XCTFail("artifact output must be canonical durable private storage")
            throw IsolationFailure.invalidRoot
        }
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let attributes = try FileManager.default.attributesOfItem(atPath: url.path)
        guard attributes[.type] as? FileAttributeType == .typeDirectory,
              (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700,
              try FileManager.default.contentsOfDirectory(atPath: url.path).isEmpty else {
            XCTFail("use a fresh private controls output directory")
            throw IsolationFailure.invalidRoot
        }
        return url
    }

    /// Delivers real pixels only. Numeric/source metadata never enters a pixel
    /// parser and is not claimed as visible UI proof. Two reviewers grade PNGs.
    private func deliverHomeArtifact(model: CommandemModel, fleet: HomeFleetFixture,
        defaults: UserDefaults, name: String, output: URL) throws -> String {
        let start = ProcessInfo.processInfo.systemUptime
        let view = OverviewView(model: model, chatRegistry: ChatRegistry.shared,
            onSelect: { _ in }, onAdd: {}, onPalette: {}, onUsage: {}, onHealth: {}, onMonitor: {}, onBoard: {},
            previewRolePayload: RolesSettingsPayload.fixture, previewFleetFixture: fleet, previewLiveSessionCount: 0)
            .frame(width: 1160, height: 1100)
            .background(Color(nsColor: .windowBackgroundColor))
            .defaultAppStorage(defaults).preferredColorScheme(.dark)
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: 1160, height: 1100)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 1160, height: 1100),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host; window.initialFirstResponder = nil
        window.setIsVisible(true); window.makeFirstResponder(nil)
        defer { window.contentView = nil; window.close() }
        RunLoop.current.run(until: Date().addingTimeInterval(0.35))
        host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        let image = try XCTUnwrap(bitmap.cgImage)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        XCTAssertEqual(Array(png.prefix(8)), [137, 80, 78, 71, 13, 10, 26, 10], "actual PNG signature")
        XCTAssertEqual(image.width, bitmap.pixelsWide)
        XCTAssertEqual(image.height, bitmap.pixelsHigh)
        XCTAssertGreaterThanOrEqual(image.width, 1160)
        XCTAssertEqual(image.width * 1100, image.height * 1160, "actual backing aspect ratio")
        var sampledColors = Set<String>()
        for row in 0..<32 {
            for column in 0..<32 {
                let x = min(bitmap.pixelsWide - 1, column * bitmap.pixelsWide / 32)
                let y = min(bitmap.pixelsHigh - 1, row * bitmap.pixelsHigh / 32)
                if let color = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) {
                    let r = Int((color.redComponent * 255).rounded())
                    let g = Int((color.greenComponent * 255).rounded())
                    let b = Int((color.blueComponent * 255).rounded())
                    sampledColors.insert("\(r),\(g),\(b)")
                }
            }
        }
        XCTAssertGreaterThan(sampledColors.count, 1, "actual bitmap must be nonuniform; this is not semantic pixel acceptance")
        let pngHash = SHA256.hash(data: png).map { String(format: "%02x", $0) }.joined()
        let arm = output.appendingPathComponent(name, isDirectory: true)
        try FileManager.default.createDirectory(at: arm, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        try png.write(to: arm.appendingPathComponent("actual.png"), options: .withoutOverwriting)
        let source = observe(model)
        let packet: [String: Any] = [
            "arm": name, "capture": "owned actual Overview NSHostingView pixels; synthetic input; no AX/OCR",
            "input_metadata_not_pixel_readback": true, "semantic_grade": "PENDING_ROOT_AND_INDEPENDENT_PEER_IMAGE_REVIEW",
            "logical_width": 1160, "logical_height": 1100,
            "pixel_width": image.width, "pixel_height": image.height,
            "sampled_distinct_rgb_colors": sampledColors.count, "png_sha256": pngHash,
            "source_counts": ["projects": source.projects, "attention": source.attention, "active": source.active, "quiet": source.quiet,
                "running": fleet.runs.filter(\.isInFlight).count, "queued": fleet.runs.filter(\.isPending).count],
            "source_projects": model.projects.map { ["name": $0.name, "root": $0.workingDir] },
            "source_run_ids": fleet.runs.map(\.run_id), "source_run_projects": fleet.runs.map(\.project),
            "elapsed_before_metadata_seconds": ProcessInfo.processInfo.systemUptime - start,
        ]
        try JSONSerialization.data(withJSONObject: packet, options: [.prettyPrinted, .sortedKeys])
            .write(to: arm.appendingPathComponent("input-and-artifact.json"), options: .withoutOverwriting)
        let elapsed = ProcessInfo.processInfo.systemUptime - start
        print("WEBSITE_ARTIFACT arm=\(name) elapsed=\(elapsed) sha256=\(pngHash) semantic_grade=PENDING_IMAGE_REVIEW")
        guard elapsed <= 15 else {
            XCTFail("INVALID_ARTIFACT_ADMISSION: actual settling/paint/delivery exceeded fifteen seconds")
            throw IsolationFailure.invalidRoot
        }
        return pngHash
    }

    func testThreeActualHomeArtifactsForIndependentImageAcceptance() throws {
        try requireFreshIsolatedProcess()
        _ = NSApplication.shared
        let output = try artifactOutputRoot()
        try withPrivatePreferences { defaults in
            let visible = Set(["fleet"])
            let layout = HomeLayout(items: HomeWidgetRegistry.all.map { .init(id: $0.id, visible: visible.contains($0.id)) })
            defaults.set(layout.encoded, forKey: HomeLayout.key)
            defaults.set(HomeLayout.currentMigrationVersion, forKey: HomeLayout.migrationVersionKey)
            let fixture = Snapshot.websiteShowcaseFixture(captureAsOf: asOf)
            let large = try deliverHomeArtifact(model: fixture.model, fleet: fixture.fleet, defaults: defaults, name: "large", output: output)
            var emptyFleet = fixture.fleet
            emptyFleet.runs = []; emptyFleet.approvals = []; emptyFleet.receipts = []; emptyFleet.inbox = []
            let smallModel = Snapshot.reviewQueueFixtureModel(count: 0)
            let small = try deliverHomeArtifact(model: smallModel, fleet: emptyFleet, defaults: defaults, name: "small", output: output)
            let emptyModel = Snapshot.reviewQueueFixtureModel(count: 0)
            emptyModel.projects = []
            let empty = try deliverHomeArtifact(model: emptyModel, fleet: emptyFleet, defaults: defaults, name: "empty", output: output)
            XCTAssertEqual(Set([large, small, empty]).count, 3, "three actual input deliveries must have distinct PNG hashes")
        }
    }
}
