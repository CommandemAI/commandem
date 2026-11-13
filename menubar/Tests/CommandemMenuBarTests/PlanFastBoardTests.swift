import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Canonical spelling alone is not ownership proof. Match the actual owned
// directory via Darwin, and do not re-resolve the returned URL with Foundation.
private func planFixturePhysicalRoot(_ raw: URL) throws -> URL {
    guard let buffer = Darwin.realpath(raw.path, nil) else {
        throw NSError(domain: "PlanFixtureInvalidPhysicalRoot", code: 2)
    }
    defer { free(buffer) }
    let physical = String(cString: buffer)
    let root = URL(fileURLWithPath: physical, isDirectory: true)
    var rawAttributes = stat(), physicalAttributes = stat()
    guard root.path == physical,
          Darwin.lstat(raw.path, &rawAttributes) == 0,
          Darwin.lstat(physical, &physicalAttributes) == 0,
          rawAttributes.st_dev == physicalAttributes.st_dev,
          rawAttributes.st_ino == physicalAttributes.st_ino,
          rawAttributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
          physicalAttributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
          rawAttributes.st_mode & mode_t(0o7777) == mode_t(0o700),
          physicalAttributes.st_mode & mode_t(0o7777) == mode_t(0o700),
          rawAttributes.st_uid == geteuid(), physicalAttributes.st_uid == geteuid() else {
        throw NSError(domain: "PlanFixtureInvalidPhysicalRoot", code: 3)
    }
    return root
}

// EXTERNAL/UNCOMPILED. These two tests first run on the seam-only baseline.
// Gate deadlines bound the instrument; they do not measure owner UI latency.
@MainActor
final class PlanFastBoardTests: XCTestCase {
    private typealias Board = CommandemRoadmapBoard
    private typealias Publication = Board.RefreshPublication

    @MainActor private final class Gate<Value> {
        let entered = XCTestExpectation(description: "fixture plan loader entered")
        private(set) var open = false
        private var answer: Value?
        private var waiter: CheckedContinuation<Value, Never>?
        func wait() async -> Value {
            entered.fulfill()
            if open { return answer! }
            return await withCheckedContinuation { waiter = $0 }
        }
        func release(_ value: Value) {
            guard !open else { return }
            open = true; answer = .some(value)
            let pending = waiter; waiter = nil; pending?.resume(returning: value)
        }
    }

    @MainActor private final class Fixture {
        let ready = XCTestExpectation(description: "real view refresh installed")
        var refresh: (@MainActor () async -> Void)?
        var tasks: [Task<Void, Never>] = []
        var publications: [(String, Publication)] = []
        var onPublication: ((String, Publication) -> Void)?
        var makePorts: (() -> Board.RefreshPorts)!
        var releaseAll: () -> Void = {}
        var taskLoads = 0
        var hosting: NSHostingView<AnyView>!
        var window: NSWindow!
        func record(_ tag: String, _ value: Publication) {
            publications.append((tag, value)); onPublication?(tag, value)
            print("plan-fast fixture-publication tag=\(tag) ids=\(value.canonicalIDs) loading=\(value.loading)")
        }
        func start() throws -> Task<Void, Never> {
            let action = try XCTUnwrap(refresh, "INSTRUMENT_INVALID: no actual refresh callback")
            let task = Task { await action() }; tasks.append(task); return task
        }
        func finish() async {
            releaseAll()
            for task in tasks { task.cancel() }
            for task in tasks { await task.value }
            window.contentView = nil; hosting = nil; window = nil
            refresh = nil; makePorts = nil; onPublication = nil; releaseAll = {}
        }
    }

    private func mission(_ tag: String) -> Board.Mission {
        Board.Mission(project: "fixture-" + tag, workingDir: "/fixture/" + tag,
                      missionID: "m-" + tag, index: 1, title: "Synthetic " + tag,
                      status: "now", note: nil, issue: nil,
                      tasksDone: 0, tasksTotal: 1, due: nil)
    }
    private func plan(_ card: Board.Mission) -> Board.PlanSnapshot {
        Board.PlanSnapshot(missions: [card], campaigns: [], committed: [],
                           needsYouCount: 7, capacity: [], resourceCapacity: [],
                           sourceMS: [:], sourceErrors: [:])
    }
    private func ports(_ f: Fixture, tag: String, card: Board.Mission,
                       loadPlan: @escaping @MainActor @Sendable () async -> Board.PlanSnapshot?)
        -> Board.RefreshPorts {
        Board.RefreshPorts(board: { _ in Board.Snapshot(missions: [card], campaigns: []) },
                           plan: { _ in await loadPlan() },
                           tasks: { _, _ in f.taskLoads += 1; return [:] },
                           counts: { _, _ in LocalCommentCountIndex() },
                           publish: { f.record(tag, $0) })
    }

    private func withFixture(initialMode: String = "Table", initialScope: String = "all",
                             _ body: (Fixture) async throws -> Void) async throws {
        let suite = "commandem-plan-fast-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        // Seed owned defaults before constructing/mounting the real view so its
        // initial @AppStorage values already match the requested fixture mode.
        defaults.set(initialMode, forKey: "commandem.plan.view")
        defaults.set(initialScope, forKey: "commandem.plan.scope")
        let previous = TestPrefsOverride.active
        let rawRoot = URL(fileURLWithPath: "/private/var/tmp/cm-pf-" + String(UUID().uuidString.prefix(8)), isDirectory: true)
        try FileManager.default.createDirectory(at: rawRoot, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: rawRoot) }
        let root = try planFixturePhysicalRoot(rawRoot)
        let keys = ["HOME", "CFFIXED_USER_HOME", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_HOME", "POLARIS_SUPPORT_DIR"]
        var environment: [String: String?] = [:]
        for key in keys {
            environment.updateValue(getenv(key).map { String(cString: $0) }, forKey: key)
            setenv(key, root.path, 1)
        }
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite)
            for (key, value) in environment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }
        // No CommandemExec call escapes the injected ports. No scenario-store
        // access or production poll runs in the fixture branch of .task.
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false,
                                   manifestMirrorSync: { _ in XCTFail("INSTRUMENT_INVALID: manifest write") })
        let f = Fixture()
        let missing = CommandemGate.Entry(path: "", readiness: "missing", contract: nil,
                                         issues: [], written: false)
        let gates = Dictionary(uniqueKeysWithValues: [mission("A"), mission("B"), mission("C")].map { ($0.id, missing) })
        let fixture = Board.RefreshFixture(makePorts: { f.makePorts() }, run: { action in
            f.refresh = action; f.ready.fulfill()
        }, initialMode: initialMode, initialScope: initialScope)
        f.hosting = NSHostingView(rootView: AnyView(
            RoadmapBoardView(model: model, previewGateEntries: gates, refreshFixture: fixture)
                .defaultAppStorage(defaults).frame(width: 980, height: 620)))
        f.hosting.frame = NSRect(x: 0, y: 0, width: 980, height: 620)
        f.window = NSWindow(contentRect: f.hosting.frame, styleMask: [.borderless],
                            backing: .buffered, defer: false)
        f.window.contentView = f.hosting; f.hosting.layoutSubtreeIfNeeded()
        let installed = await XCTWaiter.fulfillment(of: [f.ready], timeout: 2)
        guard installed == .completed else {
            await f.finish(); XCTFail("INSTRUMENT_INVALID: real view .task did not install refresh"); return
        }
        do { try await body(f); await f.finish() }
        catch { await f.finish(); throw error }
    }

    func testRoadmapCardsPublishBeforeHeldEnrichment() async throws {
        try await withFixture { f in
            let card = self.mission("A"), gate = Gate<Board.PlanSnapshot?>()
            f.makePorts = { self.ports(f, tag: "A", card: card, loadPlan: { await gate.wait() }) }
            f.releaseAll = { gate.release(self.plan(card)) }
            let early = XCTestExpectation(description: "PLAN_CARDS_WAIT_FOR_ENRICHMENT")
            var observed = false
            f.onPublication = { _, value in
                if !observed && value.canonicalIDs == [card.id] && !value.loading {
                    observed = true; early.fulfill()
                }
            }
            let rowsBefore = RenderWatch.evaluationCount(for: "PlanTableRow")
            let task = try f.start()
            let entered = await XCTWaiter.fulfillment(of: [gate.entered], timeout: 2)
            guard entered == .completed else { XCTFail("INSTRUMENT_INVALID: held Plan not delivered"); return }
            print("plan-fast held-plan-delivered open=\(gate.open)")
            let earlyResult = await XCTWaiter.fulfillment(of: [early], timeout: 1)
            let held = !gate.open
            f.onPublication = nil
            gate.release(self.plan(card)); await task.value
            // Explicit healthy opposite runs before classifying the expected RED:
            // release must reach actual state publication and real table layout.
            let healthy = try XCTUnwrap(f.publications.last?.1, "INSTRUMENT_INVALID: publication witness absent")
            await Task.yield(); f.hosting.layoutSubtreeIfNeeded()
            XCTAssertEqual(healthy.canonicalIDs, [card.id], "INSTRUMENT_INVALID: released fixture wrong cards")
            XCTAssertEqual(healthy.displayedIDs, [card.id]); XCTAssertFalse(healthy.loading)
            XCTAssertEqual(RenderWatch.evaluationCount(for: "PlanTableRow"), rowsBefore,
                           "the Table is a document now; no composed row is evaluated")
            XCTAssertEqual(PlanDocProbe.textViews(in: f.hosting).first.map(PlanDocProbe.missionLines), 1,
                           "INSTRUMENT_INVALID: the real Table document never painted the released card")
            XCTAssertEqual(f.taskLoads, 0, "Table must not fetch checklist titles")
            XCTAssertTrue(held, "INSTRUMENT_INVALID: gate opened before observation")
            print("plan-fast released-healthy-opposite ids=\(healthy.canonicalIDs) tableTaskLoads=\(f.taskLoads)")
            XCTAssertEqual(earlyResult, .completed, "PLAN_CARDS_WAIT_FOR_ENRICHMENT")
        }
    }

    func testFailedAndStaleEnrichmentCannotReplacePublishedRoadmap() async throws {
        // Same semantic control, both stale success and stale failure delivery.
        for lateFailure in [false, true] {
            try await withFixture { f in
                let a = self.mission("A"), b = self.mission("B")
                let heldA = Gate<Board.PlanSnapshot?>(); var request = 0
                f.releaseAll = { heldA.release(lateFailure ? nil : self.plan(a)) }
                f.makePorts = {
                    request += 1
                    if request == 1 {
                        return self.ports(f, tag: "A", card: a, loadPlan: { await heldA.wait() })
                    }
                    return self.ports(f, tag: "B", card: b, loadPlan: { nil })
                }
                let first = try f.start()
                let delivered = await XCTWaiter.fulfillment(of: [heldA.entered], timeout: 2)
                guard delivered == .completed else { XCTFail("INSTRUMENT_INVALID: stale A not held"); return }
                let second = try f.start(); await second.value
                let publishedB = try XCTUnwrap(f.publications.last?.1, "INSTRUMENT_INVALID: B missing")
                XCTAssertEqual(publishedB.canonicalIDs, [b.id], "INSTRUMENT_INVALID: B condition absent")
                XCTAssertEqual(publishedB.displayedIDs, [b.id]); XCTAssertFalse(publishedB.loading)
                XCTAssertNotNil(publishedB.loadError, "Failed current Plan must report unavailable enrichment")
                // A's loader set is bound per refresh, not inferred from call order
                // after suspension; the late-failure fallback is therefore A too.
                print("plan-fast newer-B-published releasing-stale-A lateFailure=\(lateFailure)")
                heldA.release(lateFailure ? nil : self.plan(a)); await first.value
                let final = try XCTUnwrap(f.publications.last?.1)
                XCTAssertEqual(final, publishedB, "STALE_REFRESH_OVERWROTE_NEWER_PLAN lateFailure=\(lateFailure)")
                XCTAssertEqual(f.taskLoads, 0)
            }
        }
    }

    func testUnchangedRefreshRetainsWeekContextCountsAndDetailsWhilePlanIsHeld() async throws {
        try await withFixture(initialMode: "Board", initialScope: "week") { f in
            let a = self.mission("A"), b = self.mission("B")
            let changedA = Board.Mission(project: a.project, workingDir: a.workingDir,
                missionID: a.missionID, index: a.index, title: a.title, status: a.status,
                note: a.note, issue: a.issue, tasksDone: 0, tasksTotal: 2, due: a.due)
            let c = self.mission("C")
            let keyA = try XCTUnwrap(LocalCommentTarget.mission(a)).countKey
            let keyB = try XCTUnwrap(LocalCommentTarget.mission(b)).countKey
            let keyC = try XCTUnwrap(LocalCommentTarget.mission(c)).countKey
            let commitment = try JSONDecoder().decode(Board.PlanCommitment.self, from: JSONSerialization.data(
                withJSONObject: ["ref": "\(a.project)#\(a.index)", "project": a.project,
                                 "mission": a.index, "title": a.title]))
            let capacity = Board.CapacityRow(provider: "fixture", account: nil, kind: "messages",
                window: "fixture", usedPct: 25, amountUSD: nil, resetsAt: nil, freshness: 0, source: "fixture")
            let context = Board.PlanSnapshot(missions: [a, b], campaigns: [], committed: [commitment],
                needsYouCount: 7, capacity: [capacity], resourceCapacity: [], sourceMS: [:], sourceErrors: [:])
            let details = [RoadmapTask(title: "Synthetic retained task", done: false, state: nil)]
            let unchangedGate = Gate<Board.PlanSnapshot?>(), changedGate = Gate<Board.PlanSnapshot?>()
            f.releaseAll = { unchangedGate.release(context); changedGate.release(context) }
            var request = 0
            f.makePorts = {
                request += 1
                let phase = request
                let snapshot = Board.Snapshot(missions: phase == 3 ? [changedA, b, c] : [a, b], campaigns: [])
                return Board.RefreshPorts(board: { _ in snapshot }, plan: { _ in
                    if phase == 2 { return await unchangedGate.wait() }
                    if phase == 3 { return await changedGate.wait() }
                    return context
                }, tasks: { _, _ in f.taskLoads += 1; return [1: details] }, counts: { _, project in
                    let key = project == a.project ? keyA : (project == b.project ? keyB : keyC)
                    return LocalCommentCountIndex(counts: [key: 3])
                }, publish: { f.record("retention-\(phase)", $0) })
            }
            let seed = try f.start(); await seed.value
            let healthy = try XCTUnwrap(f.publications.last?.1)
            XCTAssertEqual(healthy.scopedIDs, [a.id], "INSTRUMENT_INVALID: Week subset not established")
            XCTAssertEqual(healthy.contextState, "available"); XCTAssertEqual(healthy.needsYouCount, 7)
            XCTAssertEqual(healthy.capacityRows, [capacity]); XCTAssertEqual(healthy.taskDetails[a.id], details)
            XCTAssertEqual(healthy.taskDetails[b.id], details)
            XCTAssertEqual(healthy.visibleCommentCounts[a.project]?[keyA], 3)
            XCTAssertEqual(healthy.visibleCommentCounts[b.project]?[keyB], 3)
            XCTAssertFalse(healthy.taskDetailsPending); XCTAssertFalse(healthy.taskDetailsUnavailable)
            print("plan-fast retention-healthy-opposite week=1 context=available knownCounts=2 details=2")

            let held = try f.start()
            let entered = await XCTWaiter.fulfillment(of: [unchangedGate.entered], timeout: 2)
            guard entered == .completed else { XCTFail("INSTRUMENT_INVALID: unchanged Plan not held"); return }
            XCTAssertFalse(unchangedGate.open, "INSTRUMENT_INVALID: unchanged gate already open")
            XCTAssertEqual(f.publications.last?.0, "retention-2",
                           "INSTRUMENT_INVALID: unchanged board publication not observed")
            let during = try XCTUnwrap(f.publications.last?.1)
            XCTAssertEqual(during, healthy, "UNCHANGED_REFRESH_INVALIDATED_VALID_PLAN_STATE")
            print("plan-fast unchanged-retention-observed whilePlanHeld=true")
            unchangedGate.release(context); await held.value
            XCTAssertEqual(f.publications.last?.1, healthy, "UNCHANGED_REFRESH_CHANGED_RELEASED_STATE")

            // Opposite: a changed checklist invalidates only that card. Existing
            // count targets keep their numbers; a newly introduced target is unknown.
            let changed = try f.start()
            let changedEntered = await XCTWaiter.fulfillment(of: [changedGate.entered], timeout: 2)
            guard changedEntered == .completed else { XCTFail("INSTRUMENT_INVALID: changed Plan not held"); return }
            XCTAssertEqual(f.publications.last?.0, "retention-3",
                           "INSTRUMENT_INVALID: changed board publication not observed")
            let invalidated = try XCTUnwrap(f.publications.last?.1)
            XCTAssertNil(invalidated.taskDetails[a.id], "Changed checklist retained old indices")
            XCTAssertEqual(invalidated.taskDetails[b.id], details, "CHANGED_SNAPSHOT_CLEARED_UNCHANGED_CHECKLIST")
            XCTAssertEqual(invalidated.visibleCommentCounts[a.project]?[keyA], 3,
                           "CHANGED_SNAPSHOT_CLEARED_KNOWN_COUNT_A")
            XCTAssertEqual(invalidated.visibleCommentCounts[b.project]?[keyB], 3,
                           "CHANGED_SNAPSHOT_CLEARED_KNOWN_COUNT_B")
            XCTAssertNil(invalidated.visibleCommentCounts[c.project]?[keyC], "New target invented checked zero")
            XCTAssertEqual(invalidated.contextState, "pending")
            XCTAssertTrue(invalidated.taskDetailsPending)
            print("plan-fast changed-opposite invalidatedOneTask=true retainedOtherTask=true newCountUnknown=true")
            changedGate.release(nil); await changed.value
            let failed = try XCTUnwrap(f.publications.last?.1)
            XCTAssertEqual(failed.contextState, "unavailable", "Failed Plan appeared current")
            XCTAssertNotNil(failed.loadError); XCTAssertEqual(failed.canonicalIDs, [a.id, b.id, c.id])
        }
    }
}
