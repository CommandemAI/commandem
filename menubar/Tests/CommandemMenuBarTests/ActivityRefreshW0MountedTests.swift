import AppKit
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Every control mounts the actual RoadmapView, including its manifest loop.
/// The baseline seam changes only its clock and unread receiver, retaining the
/// 2s activity call so the no-event control must fail before treatment.
@MainActor
final class ActivityRefreshW0MountedTests: XCTestCase {
    @MainActor private final class Clock {
        var time: TimeInterval = 0
        private var pending: [UUID: (TimeInterval, UInt64, CheckedContinuation<Void, Error>)] = [:]
        var durations: [UInt64] { pending.values.map { $0.1 } }
        var dependency: ProjectNewsBadgeClock {
            .init(now: { self.time }, sleep: { try await self.sleep($0) })
        }
        func sleep(_ duration: UInt64) async throws {
            let id = UUID()
            try await withTaskCancellationHandler {
                try Task.checkCancellation()
                try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
                    pending[id] = (time + Double(duration) / 1_000_000_000, duration, continuation)
                }
            } onCancel: { Task { @MainActor in self.pending.removeValue(forKey: id)?.2.resume(throwing: CancellationError()) } }
        }
        func advance(_ seconds: TimeInterval) {
            time += seconds
            let due = pending.filter { $0.value.0 <= time }
            for (id, _) in due { pending[id] = nil }
            for (_, value) in due { value.2.resume() }
        }
        func close() {
            let values = Array(pending.values); pending.removeAll()
            for value in values { value.2.resume(throwing: CancellationError()) }
        }
    }
    @MainActor private final class Fixture {
        let project: String
        let root: URL
        let manifest: URL
        let defaults: UserDefaults
        let suite: String
        let model: CommandemModel
        let clock = Clock()
        let window: NSWindow
        let host: NSHostingView<AnyView>
        var calls: [(String, String?)] = []
        var returnedCount = 1
        var initialLoaded = false
        var holdNext = false
        var held: CheckedContinuation<Void, Never>?
        var capturedCounts: [Int] = []
        func releaseHeld() {
            holdNext = false
            let continuation = held; held = nil
            continuation?.resume()
        }
        init(root: URL, defaults: UserDefaults, suite: String, project: String, model: CommandemModel,
             window: NSWindow, host: NSHostingView<AnyView>) {
            self.root = root; self.manifest = root.appendingPathComponent("commandem.toml")
            self.defaults = defaults; self.suite = suite; self.project = project
            self.model = model; self.window = window; self.host = host
        }
    }
    private enum Failure: Error { case invalid(String) }
    private func require(_ condition: @autoclosure () -> Bool, _ reason: String) throws {
        guard condition() else { throw Failure.invalid(reason) }
    }
    private func wait(_ condition: () -> Bool) async throws {
        let end = Date().addingTimeInterval(5)
        while Date() < end {
            if condition() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        throw Failure.invalid("actual-mounted-receiver-deadline")
    }
    private func settle() async throws { try await Task.sleep(nanoseconds: 60_000_000) }
    private func fixture() async throws -> Fixture {
        let env = ProcessInfo.processInfo.environment
        guard let raw = env["COMMANDEM_ACTIVITY_REFRESH_ROOT"] else {
            throw XCTSkip("Use ActivityRefreshW0PrivateRunner with a fresh private process root")
        }
        let privateRoot = URL(fileURLWithPath: raw)
        // The diagnostic native run showed Foundation spells this exact
        // private home through /tmp while the caller supplies /private/tmp.
        // Compare its POSIX physical identity; every other predicate remains
        // literal, and the bounded receipt retains both spellings.
        let home = env["HOME"]
        let expectedHome = privateRoot.appendingPathComponent("home").path
        let expectedState = privateRoot.appendingPathComponent("state").path
        let expectedTemp = privateRoot.appendingPathComponent("tmp").path + "/"
        let foundationHome = NSHomeDirectory()
        let foundationHomePhysical = PrivateDemoConfiguration.canonicalPath(foundationHome)
        let predicates: [(String, Bool, String, String)] = [
            ("HOME_matches_URL_child", home == expectedHome, home ?? "<missing>", expectedHome),
            ("CFFIXED_USER_HOME_matches_HOME", env["CFFIXED_USER_HOME"] == home,
                env["CFFIXED_USER_HOME"] ?? "<missing>", home ?? "<missing>"),
            ("Foundation_HOME_matches_HOME_physical", foundationHomePhysical == home,
                foundationHomePhysical ?? "<unresolved>", home ?? "<missing>"),
            ("COMMANDEM_HOME_matches_URL_child", env["COMMANDEM_HOME"] == expectedState,
                env["COMMANDEM_HOME"] ?? "<missing>", expectedState),
            ("SUPPORT_matches_COMMANDEM_HOME", env["COMMANDEM_SUPPORT_DIR"] == env["COMMANDEM_HOME"],
                env["COMMANDEM_SUPPORT_DIR"] ?? "<missing>", env["COMMANDEM_HOME"] ?? "<missing>"),
            ("TMPDIR_matches_URL_child_with_slash", env["TMPDIR"] == expectedTemp,
                env["TMPDIR"] ?? "<missing>", expectedTemp),
            ("no_active_preferences_override", TestPrefsOverride.active == nil,
                TestPrefsOverride.active == nil ? "none" : "present", "none")
        ]
        let receipt: [String: Any] = ["schema": 1, "requested_root": raw, "foundation_URL_root": privateRoot.path,
            "requested_root_physical": PrivateDemoConfiguration.canonicalPath(raw) ?? "<unresolved>",
            "foundation_home_literal": foundationHome,
            "foundation_home_physical": foundationHomePhysical ?? "<unresolved>",
            "foundation_temporary": NSTemporaryDirectory(),
            "predicates": predicates.map { ["name": $0.0, "passed": $0.1, "observed": $0.2, "expected": $0.3] as [String: Any] }]
        let diagnostic = String(decoding: try JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys]), as: UTF8.self)
        print("activity_refresh_w0_root_admission " + diagnostic)
        try require(predicates.allSatisfy { $0.1 }, "private-process-roots-before-mount " + diagnostic)
        let root = privateRoot.appendingPathComponent("w0-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let project = "synthetic-w0-" + UUID().uuidString
        try Data("name = \"\(project)\"\n".utf8).write(to: root.appendingPathComponent("commandem.toml"), options: [.withoutOverwriting])
        let executable = root.appendingPathComponent("fake-commandem")
        let script = """
        #!/bin/sh
        case "$1" in
        roadmap) printf '{"project":"%s","missions":[]}' "$2" ;;
        health) printf '%s' '{"projects":[]}' ;;
        comment) printf '%s' '{"local_comment_counts":[]}' ;;
        activity) printf '%s' '{"project":"\(project)","snapshot_id":"synthetic-w0","observed_from":"2026-11-12T12:00:00Z","observed_at":"2026-11-12T12:00:00Z","refresh_ms":15000,"coverage":"recent_retained_snapshot","older":"not_supported","limit":\(ProjectNewsSessions.newsRowLimit),"git_commit_limit":10,"count":0,"stale_runs_dropped":0,"events":[]}' ;;
        *) exit 93 ;;
        esac
        """ + "\n"
        try Data(script.utf8).write(to: executable, options: [.withoutOverwriting])
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        let suite = "activity-w0-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.set("missions", forKey: RoadmapTabPrefs.defaultTabKey)
        defaults.set("{}", forKey: RoadmapTabPrefs.perProjectKey)
        TestPrefsOverride.active = defaults
        ProjectNewsLastRead.resetForTesting()
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in XCTFail("No fixture mirror writes") })
        model.commandemPath = executable.path
        model.projects = [try decodeProject(project, root: root, hint: "first")]
        _ = NSApplication.shared
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 700),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        let host = NSHostingView(rootView: AnyView(EmptyView()))
        let fixture = Fixture(root: root, defaults: defaults, suite: suite, project: project,
            model: model, window: window, host: host)
        ProjectNewsUnreadStore.fetcherForTesting = { [weak fixture] project, path in
            guard let fixture else { return nil }
            let captured = fixture.returnedCount // Data is captured BEFORE the optional hold.
            fixture.calls.append((project, path)); fixture.capturedCounts.append(captured)
            if fixture.holdNext {
                fixture.holdNext = false
                await withCheckedContinuation { fixture.held = $0 }
            }
            return captured
        }
        // Actual initial selection is delivered after receiver installation and
        // BEFORE mounting/waiting; process-global selection from another method
        // cannot prevent this fixture's initial read.
        ProjectNewsUnreadStore.noteSelected(project: project, commandemPath: executable.path)
        let sections = ResizableSectionsStore(defaults: defaults, read: { nil }, write: { _ in XCTFail("No fixture layout writes") })
        host.rootView = AnyView(RoadmapView(project: project, model: model,
            newsBadgeClock: fixture.clock.dependency, newsBadgeInitialLoadForTesting: { fixture.initialLoaded = true },
            dashboardVisibilityPolicy: .attachedForTesting,
            sectionsStore: sections).defaultAppStorage(defaults))
        window.contentView = host
        addTeardownBlock { @MainActor in
            fixture.releaseHeld()
            try await self.wait { !ProjectNewsUnreadStore.isRefreshingForTesting(project) }
            host.rootView = AnyView(EmptyView()); window.contentView = nil; window.close()
            try await self.settle()
            fixture.clock.close()
            try await self.settle()
            ProjectNewsUnreadStore.fetcherForTesting = nil
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suite)
            ProjectNewsLastRead.resetForTesting()
        }
        try await wait { fixture.initialLoaded && !fixture.calls.isEmpty
            && fixture.clock.durations.contains(RoadmapManifestWatch.interval)
            && !ProjectNewsUnreadStore.isRefreshingForTesting(project) }
        try await settle()
        XCTAssertFalse(window.isVisible); XCTAssertFalse(window.isKeyWindow)
        return fixture
    }
    private func decodeProject(_ project: String, root: URL, hint: String) throws -> CommandemProject {
        try JSONDecoder().decode(CommandemProject.self, from: JSONSerialization.data(withJSONObject:
            ["name": project, "working_dir": root.path, "last_action_summary": hint]))
    }
    private func event(_ fixture: Fixture, _ deliver: () throws -> Void) async throws {
        let before = fixture.calls.count
        fixture.returnedCount += 1
        try deliver()
        try await wait { fixture.calls.count > before }
        try await settle()
        XCTAssertEqual(fixture.calls.count - before, 1, "Each delivered event has exactly one badge receiver call")
        XCTAssertEqual(ProjectNewsUnreadStore.count(for: fixture.project), fixture.returnedCount)
        XCTAssertTrue(fixture.calls.allSatisfy { $0.0 == fixture.project && $0.1 == fixture.model.commandemPath })
    }
    func testHeldReadWithoutEventHasNoTrailingReadButActivationQueuesFreshData() async throws {
        let f = try await fixture()
        // Healthy opposite: merely finishing an old request must not itself
        // schedule another read when no genuine event arrived during it.
        var before = f.calls.count
        f.holdNext = true
        ProjectNewsUnreadStore.refresh(project: f.project, commandemPath: f.model.commandemPath)
        try await wait { f.held != nil && ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }
        f.releaseHeld()
        try await wait { !ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }; try await settle()
        XCTAssertEqual(f.calls.count - before, 1, "No event means no trailing read")

        f.returnedCount = 2; f.holdNext = true; before = f.calls.count
        ProjectNewsUnreadStore.refresh(project: f.project, commandemPath: f.model.commandemPath)
        try await wait { f.held != nil && ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }
        XCTAssertEqual(f.capturedCounts.last, 2)
        f.returnedCount = 3 // Genuine newer data appears AFTER the old receiver captured2.
        NotificationCenter.default.post(name: NSApplication.didBecomeActiveNotification, object: NSApplication.shared)
        try await settle()
        XCTAssertEqual(f.calls.count - before, 1, "The old request owns its slot until released")
        f.releaseHeld()
        try await wait { !ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }; try await settle()
        XCTAssertEqual(f.calls.count - before, 2, "SEMANTIC_RED: activation during an inflight old read needs one fresh trailing read")
        XCTAssertEqual(f.capturedCounts.last, 3)
        XCTAssertEqual(ProjectNewsUnreadStore.count(for: f.project), 3, "Old held data must not erase the later event")
    }
    func testSplitRoadmapDirectoriesAdvanceManifestWatch() async throws {
        let f = try await fixture()
        let roadmap = f.root.appendingPathComponent(".commandem/roadmap")
        let missions = roadmap.appendingPathComponent("missions")
        let campaigns = roadmap.appendingPathComponent("campaigns")
        for directory in [missions, campaigns] {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        }
        try Data("schema = 1\nlayout = \"split-v1\"\n".utf8)
            .write(to: roadmap.appendingPathComponent("roadmap.toml"))
        let before = try XCTUnwrap(RoadmapManifestWatch.modified(project: f.project, model: f.model))
        let later = Date().addingTimeInterval(60)
        try FileManager.default.setAttributes([.modificationDate: later], ofItemAtPath: missions.path)
        let afterMission = try XCTUnwrap(RoadmapManifestWatch.modified(project: f.project, model: f.model))
        XCTAssertGreaterThan(afterMission, before, "A Mission file replacement must refresh the watch")
        try FileManager.default.setAttributes([.modificationDate: later.addingTimeInterval(60)], ofItemAtPath: campaigns.path)
        let afterCampaign = try XCTUnwrap(RoadmapManifestWatch.modified(project: f.project, model: f.model))
        XCTAssertGreaterThan(afterCampaign, afterMission, "A Campaign file replacement must refresh the watch")
    }

    func testManifestEventDuringHeldOldReadQueuesOneFreshReadAfterClosure() async throws {
        let f = try await fixture(); let before = f.calls.count
        f.returnedCount = 2; f.holdNext = true
        ProjectNewsUnreadStore.refresh(project: f.project, commandemPath: f.model.commandemPath)
        try await wait { f.held != nil && ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }
        XCTAssertEqual(f.capturedCounts.last, 2)
        f.returnedCount = 3
        let stamp = RoadmapManifestWatch.modified(project: f.project, model: f.model) ?? Date()
        try FileManager.default.setAttributes([.modificationDate: stamp.addingTimeInterval(20)], ofItemAtPath: f.manifest.path)
        f.clock.advance(2); try await settle()
        XCTAssertEqual(f.calls.count - before, 1, "A manifest event during an old request must queue, not overlap")
        f.releaseHeld()
        try await wait { !ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }; try await settle()
        XCTAssertEqual(f.calls.count - before, 2, "One fresh read must survive consuming the shared manifest token")
        XCTAssertEqual(f.capturedCounts.last, 3)
        XCTAssertEqual(ProjectNewsUnreadStore.count(for: f.project), 3)
    }
    func testDistinctProjectCompanionInitialReadDoesNotStealPrimaryActivation() async throws {
        let f = try await fixture()
        let companion = "synthetic-companion-" + UUID().uuidString
        let directory = f.root.appendingPathComponent("companion")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        try Data("name = \"\(companion)\"\n".utf8).write(to: directory.appendingPathComponent("commandem.toml"), options: [.withoutOverwriting])
        let primary = try XCTUnwrap(f.model.projects.first)
        f.model.projects = [primary, try decodeProject(companion, root: directory, hint: "companion")]
        let clock = Clock()
        let window = NSWindow(contentRect: NSRect(x: -12000, y: -12000, width: 900, height: 700),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        var loaded = false
        let sections = ResizableSectionsStore(defaults: f.defaults, read: { nil }, write: { _ in XCTFail("No fixture layout writes") })
        let host = NSHostingView(rootView: AnyView(RoadmapView(project: companion, model: f.model,
            newsBadgeClock: clock.dependency, newsBadgeInitialLoadForTesting: { loaded = true },
            dashboardVisibilityPolicy: .attachedForTesting, sectionsStore: sections).defaultAppStorage(f.defaults)))
        window.contentView = host
        addTeardownBlock { @MainActor in
            host.rootView = AnyView(EmptyView()); window.contentView = nil; window.close()
            try await self.settle(); clock.close(); try await self.settle()
        }
        try await wait { loaded && !ProjectNewsUnreadStore.isRefreshingForTesting(companion) }
        XCTAssertEqual(f.calls.filter { $0.0 == companion }.count, 1, "A noncurrent project companion keeps its shared initial badge read")
        XCTAssertEqual(ProjectNewsUnreadStore.count(for: companion), 1)
        let a = f.calls.filter { $0.0 == f.project }.count
        NotificationCenter.default.post(name: NSApplication.didBecomeActiveNotification, object: NSApplication.shared)
        try await wait { f.calls.filter { $0.0 == f.project }.count > a }
        try await settle()
        XCTAssertEqual(f.calls.filter { $0.0 == f.project }.count - a, 1, "The primary remains the activation owner")
        XCTAssertEqual(f.calls.filter { $0.0 == companion }.count, 1)
        XCTAssertFalse(clock.durations.contains(120_000_000_000), "Only the selected project owns the120s backstop")
        XCTAssertFalse(window.isVisible); XCTAssertFalse(window.isKeyWindow)
    }
    func testMountedUnchangedTenSecondsHasNoBadgeFetchAfterInitial() async throws {
        let f = try await fixture(); let before = f.calls.count
        for _ in 0..<5 { f.clock.advance(2); try await settle() }
        XCTAssertEqual(f.calls.count - before, 0,
            "SEMANTIC_RED: current actual Roadmap manifest loop fetches on unchanged 2s ticks")
    }
    func testActualSelectionFetchesExactlyOnce() async throws {
        let f = try await fixture()
        try await event(f) { ProjectNewsUnreadStore.noteSelected(project: f.project, commandemPath: f.model.commandemPath) }
    }
    func testActualActivationFetchesExactlyOnce() async throws {
        let f = try await fixture()
        try await event(f) { NotificationCenter.default.post(name: NSApplication.didBecomeActiveNotification, object: NSApplication.shared) }
    }
    func testActualManifestFileChangeFetchesExactlyOnce() async throws {
        let f = try await fixture()
        try await event(f) {
            let old = RoadmapManifestWatch.modified(project: f.project, model: f.model) ?? Date()
            try FileManager.default.setAttributes([.modificationDate: old.addingTimeInterval(20)], ofItemAtPath: f.manifest.path)
            f.clock.advance(2)
        }
    }
    func testActualSelectedStreamRowChangeFetchesExactlyOnce() async throws {
        let f = try await fixture()
        try await event(f) { f.model.projects = [try decodeProject(f.project, root: f.root, hint: "changed")] }
    }
    func testActualNewsTabViewedFetchesExactlyOnce() async throws {
        let f = try await fixture()
        try await event(f) {
            f.defaults.set(RoadmapTabPrefs.updating("{}", project: f.project, tab: .news), forKey: RoadmapTabPrefs.perProjectKey)
        }
    }
    func testVisibleBackstopAt120SecondsAndHiddenOpposite() async throws {
        let f = try await fixture(); let before = f.calls.count
        f.clock.advance(119); try await settle()
        XCTAssertEqual(f.calls.count, before, "No backstop before 120s")
        f.clock.advance(1); try await wait { f.calls.count > before }; try await settle()
        XCTAssertEqual(f.calls.count - before, 1, "One selected visible-page backstop")
        f.host.isHidden = true
        try await settle()
        let hidden = f.calls.count
        f.clock.advance(120); try await settle()
        XCTAssertEqual(f.calls.count, hidden, "Hidden page must release its backstop")
    }
    func testStaggeredTwoPanesShareClosedPageOpenManifestEventsAndBackstop() async throws {
        let f = try await fixture()
        try await wait { !ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }
        let beforeSecond = f.calls.count
        let secondClock = Clock()
        let secondWindow = NSWindow(contentRect: NSRect(x: -12000, y: -12000, width: 900, height: 700),
            styleMask: [.titled], backing: .buffered, defer: false)
        secondWindow.isReleasedWhenClosed = false
        var secondLoaded = false
        let sections = ResizableSectionsStore(defaults: f.defaults, read: { nil }, write: { _ in XCTFail("No fixture layout writes") })
        let secondHost = NSHostingView(rootView: AnyView(RoadmapView(project: f.project, model: f.model,
            newsBadgeClock: secondClock.dependency, newsBadgeInitialLoadForTesting: { secondLoaded = true },
            dashboardVisibilityPolicy: .attachedForTesting, sectionsStore: sections).defaultAppStorage(f.defaults)))
        secondWindow.contentView = secondHost
        addTeardownBlock { @MainActor in
            secondHost.rootView = AnyView(EmptyView()); secondWindow.contentView = nil; secondWindow.close()
            try await self.settle(); secondClock.close(); try await self.settle()
        }
        // The first initial receiver was observed closed BEFORE this second
        // actual pane mounted. Inflight suppression cannot satisfy this check.
        try await wait { secondLoaded && secondClock.durations.contains(RoadmapManifestWatch.interval)
            && !ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }
        XCTAssertEqual(f.calls.count, beforeSecond, "A staggered same-project page open is shared across mounted owners")

        var stamp = RoadmapManifestWatch.modified(project: f.project, model: f.model) ?? Date()
        for _ in 0..<2 {
            stamp = stamp.addingTimeInterval(20)
            try FileManager.default.setAttributes([.modificationDate: stamp], ofItemAtPath: f.manifest.path)
            let before = f.calls.count
            try await wait { f.clock.durations.contains(RoadmapManifestWatch.interval) }
            f.clock.advance(2)
            try await wait { f.calls.count > before && !ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }
            XCTAssertEqual(f.calls.count - before, 1, "A genuinely different manifest stamp still reads")
            // The first read is fully closed before the second pane's own
            // delayed manifest watcher receives the SAME file stamp.
            try await wait { secondClock.durations.contains(RoadmapManifestWatch.interval) }
            secondClock.advance(2); try await settle()
            XCTAssertEqual(f.calls.count - before, 1, "The same file event cannot read twice after inflight closes")
        }
        let beforeBackstop = f.calls.count
        f.clock.advance(116); secondClock.advance(116)
        try await wait { f.calls.count > beforeBackstop && !ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }
        try await settle()
        XCTAssertEqual(f.calls.count - beforeBackstop, 1, "Two visible panes share ONE 120s backstop")
        f.host.isHidden = true; try await settle()
        let oneVisible = f.calls.count
        f.clock.advance(120); secondClock.advance(120)
        try await wait { f.calls.count > oneVisible && !ProjectNewsUnreadStore.isRefreshingForTesting(f.project) }
        try await settle()
        XCTAssertEqual(f.calls.count - oneVisible, 1, "One remaining visible owner keeps exactly one backstop")
        secondHost.isHidden = true; try await settle()
        let noneVisible = f.calls.count
        f.clock.advance(120); secondClock.advance(120); try await settle()
        XCTAssertEqual(f.calls.count, noneVisible, "Last hidden owner releases the shared backstop")
        XCTAssertFalse(secondWindow.isVisible); XCTAssertFalse(secondWindow.isKeyWindow)
    }
    func testChangedRowBurstHasOneTrailingReadAndUnrelatedRowIsIgnored() async throws {
        let f = try await fixture()
        try await event(f) { f.model.projects = [try decodeProject(f.project, root: f.root, hint: "changed-one")] }
        let before = f.calls.count
        f.model.projects = [try decodeProject(f.project, root: f.root, hint: "changed-two")]
        try await settle()
        f.model.projects = [try decodeProject(f.project, root: f.root, hint: "changed-three")]
        try await settle()
        XCTAssertEqual(f.calls.count, before)
        f.clock.advance(29); try await settle()
        XCTAssertEqual(f.calls.count, before, "30s changed-row floor")
        f.clock.advance(1); try await wait { f.calls.count > before }; try await settle()
        XCTAssertEqual(f.calls.count - before, 1, "Burst coalesces to one trailing read")
        let selected = try XCTUnwrap(f.model.projects.first)
        f.model.projects = [selected, try decodeProject("synthetic-other", root: f.root, hint: "other")]
        try await settle()
        XCTAssertEqual(f.calls.count - before, 1, "Another project's changed row cannot refresh this badge")
    }
}
