import AppKit
import XCTest
@testable import CommandemMenuBar

/// Treatment-only continuity at the actual Roadmap adopters. The injected
/// transport is scripted; its fake executable can never reach a real child.
@MainActor
final class ResizableSectionsAdoptionTests: XCTestCase {
    private enum ObserverFailure: Error {
        case traversalBoundExceeded
        case asyncOperationTimedOut(String)
        case asyncOperationDidNotJoin(String)
    }

    @MainActor
    private final class OperationResult<Value> {
        var value: Result<Value, Error>?
    }

    private func views(in root: NSView) throws -> [NSView] {
        var pending = [root], result: [NSView] = []
        while !pending.isEmpty, result.count < 4000 {
            let view = pending.removeLast()
            result.append(view)
            pending += view.subviews
        }
        guard pending.isEmpty else { throw ObserverFailure.traversalBoundExceeded }
        return result
    }

    private func nativeDividers(in split: NSSplitView) throws -> [NSObject] {
        var pending: [NSObject] = [split], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !pending.isEmpty, seen.count < 4000 {
            let object = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            // Text links are leaf objects, not NSAccessibilityElement arrays.
            if NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink") { continue }
            let children: NSArray?
            let role: NSAccessibility.Role?
            if let accessible = object as? any NSAccessibilityProtocol {
                role = accessible.accessibilityRole()
                children = accessible.accessibilityChildren() as NSArray?
            } else {
                let accessible: AnyObject = object
                role = accessible.accessibilityRole?()
                children = accessible.accessibilityChildren?() as NSArray?
            }
            if let children {
                for child in children {
                    if let child = child as? NSObject { pending.append(child) }
                }
            }
            if role == .splitter { result.append(object) }
            if let view = object as? NSView { pending.append(contentsOf: view.subviews) }
        }
        guard pending.isEmpty else { throw ObserverFailure.traversalBoundExceeded }
        return result
    }

    /// Only the fixture's existing asynchronous receiver/cleanup APIs cross
    /// this bridge. Window ownership, assertions and readiness remain in the
    /// synchronous XCTest lifecycle (ChatHeaderUsageHoverTests' RunLoop pattern).
    private func fixtureOperation<Value>(_ fixture: ProjectNewsMountedFixture, named name: String,
                                         _ operation: @escaping @MainActor () async throws -> Value) throws -> Value {
        let result = OperationResult<Value>()
        let task = Task { @MainActor in
            do { result.value = .success(try await operation()) }
            catch { result.value = .failure(error) }
        }
        let deadline = ProcessInfo.processInfo.systemUptime + 4
        while result.value == nil, ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        guard let completed = result.value else {
            task.cancel()
            // A receiver continuation need not react to its parent's task
            // cancellation. Release only this fixture's private resources,
            // then pump until the operation has actually returned. Normal
            // cleanup still uses fixture.close(), including its defer/join.
            fixture.readers.forEach { $0.deactivate() }
            fixture.script.close()
            fixture.clock.close()
            let joinDeadline = ProcessInfo.processInfo.systemUptime + 2
            while result.value == nil, ProcessInfo.processInfo.systemUptime < joinDeadline {
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            }
            guard result.value != nil else { throw ObserverFailure.asyncOperationDidNotJoin(name) }
            throw ObserverFailure.asyncOperationTimedOut(name)
        }
        return try completed.get()
    }

    private func settleUntil(_ fixture: ProjectNewsMountedFixture,
                             _ predicate: @MainActor () -> Bool) throws {
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        repeat {
            fixture.settle()
            if predicate() { return }
            RunLoop.main.run(until: Date().addingTimeInterval(0.005))
        } while ProcessInfo.processInfo.systemUptime < deadline
        throw ProjectNewsMountedFixture.Failure(description:
            "Mounted readiness timed out; project=\(fixture.project), calls=\(fixture.script.calls.count), "
                + "pending=\(fixture.script.pendingCount), visible=\(fixture.sessions.visibleSubscriptionCount), "
                + "sessions=\(fixture.sessions.storedSessionCount)")
    }

    private func continuity(_ placement: ProjectNewsMountedFixture.Placement,
                            identifier: String) throws {
        let suite = "commandem-resizable-continuity-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(suite)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        let previousDefaults = TestPrefsOverride.active
        let previousHome = ProcessInfo.processInfo.environment["COMMANDEM_HOME"]
        let previousSupport = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"]
        TestPrefsOverride.active = defaults
        setenv("COMMANDEM_HOME", root.path, 1)
        setenv("COMMANDEM_SUPPORT_DIR", root.path, 1)
        XCTAssertEqual(CommandemSupportDir.resolved.resolvingSymlinksInPath(), root.resolvingSymlinksInPath())
        defer {
            TestPrefsOverride.active = previousDefaults
            if let previousHome { setenv("COMMANDEM_HOME", previousHome, 1) }
            else { unsetenv("COMMANDEM_HOME") }
            if let previousSupport { setenv("COMMANDEM_SUPPORT_DIR", previousSupport, 1) }
            else { unsetenv("COMMANDEM_SUPPORT_DIR") }
            defaults.removePersistentDomain(forName: suite)
            try? FileManager.default.removeItem(at: root)
        }

        let fixture = try ProjectNewsMountedFixture(placement: placement, width: 1200, height: 800,
            project: "synthetic-resizable-news-\(UUID().uuidString)")
        do {
            XCTAssertFalse(fixture.window.isKeyWindow)
            XCTAssertEqual(fixture.model.commandemPath, fixture.pipeline.executable)
            let call = try fixtureOperation(fixture, named: "call 1") { try await fixture.call(number: 1) }
            XCTAssertEqual(call.executable, fixture.pipeline.executable)
            XCTAssertEqual(call.project, fixture.project)
            try fixtureOperation(fixture, named: "answer call 1") {
                try await fixture.answer(call, snapshot: "adoption-before-divider",
                    titles: ["Synthetic retained news witness", "Synthetic second retained update"])
            }
            try settleUntil(fixture) {
                (try? fixture.newsText().string.contains("Synthetic retained news witness")) == true
                    && !fixture.missionTexts.isEmpty
            }
            let reader = try XCTUnwrap(fixture.readers.first)
            XCTAssertEqual(fixture.readers.count, 1)
            XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 1)
            XCTAssertEqual(fixture.sessions.storedSessionCount, 1)
            XCTAssertEqual(reader.displayed?.response.snapshotId, "adoption-before-divider")
            let requestCount = fixture.script.calls.count
            let content = try XCTUnwrap(fixture.window.contentView)
            let matches = try views(in: content).compactMap { $0 as? NSSplitView }.filter {
                $0.identifier?.rawValue == identifier || $0.accessibilityIdentifier() == identifier
            }
            XCTAssertEqual(matches.count, 1, "Actual mounted adopter must own one identified native split")
            let split = try XCTUnwrap(matches.first)
            XCTAssertGreaterThanOrEqual(split.arrangedSubviews.count, 2)
            let divider = try XCTUnwrap(nativeDividers(in: split).first,
                "Actual adopter must publish its native adjustable divider")
            let before = split.arrangedSubviews.map(\.frame)
            let delivered: Bool?
            if let accessible = divider as? any NSAccessibilityProtocol {
                delivered = accessible.accessibilityPerformIncrement()
            } else { delivered = (divider as AnyObject).accessibilityPerformIncrement?() }
            XCTAssertTrue(try XCTUnwrap(delivered, "Native increment action was not available"))
            try settleUntil(fixture) { split.arrangedSubviews.map(\.frame) != before }

            // Inspect the original reader and actual session owner after the
            // changed native frames. Rebuilding a fresh reader with matching
            // text is not continuity, even if its screenshot looks identical.
            XCTAssertEqual(fixture.readers.count, 1)
            XCTAssertTrue(fixture.readers.first === reader)
            XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 1)
            XCTAssertEqual(fixture.sessions.storedSessionCount, 1)
            XCTAssertEqual(reader.displayed?.response.snapshotId, "adoption-before-divider")
            XCTAssertEqual(fixture.script.calls.count, requestCount,
                "Divider movement must not remount or refetch the news reader")
            XCTAssertTrue(try fixture.newsText().string.contains("Synthetic retained news witness"))
            XCTAssertFalse(fixture.chat.everStarted)
            XCTAssertFalse(fixture.window.isKeyWindow)
            try fixtureOperation(fixture, named: "close") { try await fixture.close() }
            XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 0)
            XCTAssertEqual(fixture.sessions.storedSessionCount, 0)
            XCTAssertEqual(fixture.script.pendingCount, 0)
            XCTAssertEqual(fixture.clock.pendingCount, 0)
        } catch {
            try fixtureOperation(fixture, named: "close after failure") { try await fixture.close() }
            throw error
        }
    }

    func testFullRoadmapNativeResizePreservesTheActualNewsLeaseAndSnapshot() throws {
        try continuity(.primary, identifier: "resizable.sections.roadmap.full")
    }

    func testGlanceRoadmapNativeResizePreservesTheActualNewsLeaseAndSnapshot() throws {
        try continuity(.companionGlance, identifier: "resizable.sections.roadmap.glance")
    }
}
