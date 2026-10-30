import AppKit
import XCTest
@testable import CommandemMenuBar

/// Criteria fixed before execution of this source-only diagnostic:
/// 1. Receive exact requests1/2 for the fixture executable/project/limit5;
///    retain the original reader, displayed "shown", staged "staged" and
///    installed NEWS view/storage/document throughout every AX observation.
/// 2. Run the SAME inherited press traversal/matching semantics at cap1000
///    and explicitly labelled diagnostic cap10000 in each phase. Record
///    visited/remaining/capReached and first matching node indices. Never
///    silently reinterpret the larger cap as the production helper passing.
/// 3. Census the initial unordered, non-key window, then actual orderFront
///    without activating the app. Only if cap1000 still lacks known controls,
///    add one explicit makeKeyAndOrderFront phase. No presses, HID, scrolling,
///    refresh, source mutation or event application occur during the census.
/// 4. At least one complete cap10000 census must discover the known mounted
///    Refresh and project.news.apply controls. Otherwise the AX instrument is
///    unvalidated; do not grade a missing product action from this diagnostic.
///    Add task is reported separately because it may be below the mission fold.
/// 5. Unordered absence followed by ordered presence supports a fixture AX
///    precondition; cap1000 exhaustion with cap10000 presence supports a helper
///    traversal limit. Other outcomes remain labelled, with no invented fix.
/// 6. Preserve a primary error before independent fixture cleanup; require
///    two receiving calls, no extra reader, and zero final scripted resources.
/// This test establishes discovery only, never successful AX action delivery.
@MainActor
final class ProjectNewsActionReadinessTests: XCTestCase {
    private let targets = ["Refresh", "project.news.apply", "Show latest updates", "Add task…"]

    private struct Census {
        let cap: Int
        let visited: Int
        let remaining: Int
        let capReached: Bool
        let counts: [String: Int]
        let matches: [[String: Any]]
        var knownControls: Bool {
            (counts["Refresh"] ?? 0) > 0 && (counts["project.news.apply"] ?? 0) > 0
        }
    }

    private func rect(_ value: NSRect) -> [String: Double] {
        ["x": Double(value.origin.x), "y": Double(value.origin.y),
         "width": Double(value.width), "height": Double(value.height)]
    }

    private func bounded(_ value: String?) -> Any {
        value.map { ProjectNewsText.slice($0, bytes: 160).value as Any } ?? NSNull()
    }

    /// Copied traversal and match predicates from ProjectPaneFindFixture.press;
    /// the diagnostic does not invoke accessibilityPerformPress.
    private func census(_ fixture: ProjectNewsMountedFixture, cap: Int) throws -> Census {
        var queue: [Any] = [try XCTUnwrap(fixture.window.contentView)]
        var seen = Set<ObjectIdentifier>(), counts = Dictionary(uniqueKeysWithValues: targets.map { ($0, 0) })
        var matches: [[String: Any]] = []
        while !queue.isEmpty, seen.count < cap {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            let identifier: String?, title: String?, label: String?, value: String?
            let role: NSAccessibility.Role?
            let frame: NSRect?
            let enabled: Bool?
            let protocolBranch: Bool
            if let ax = object as? any NSAccessibilityProtocol {
                protocolBranch = true
                identifier = ax.accessibilityIdentifier(); title = ax.accessibilityTitle()
                label = ax.accessibilityLabel(); value = ax.accessibilityValue() as? String
                role = ax.accessibilityRole(); frame = ax.accessibilityFrame()
                enabled = ax.isAccessibilityEnabled()
                queue += ax.accessibilityChildren() ?? []
                queue += ax.accessibilityContents() ?? []
            } else {
                let ax: AnyObject = object
                protocolBranch = false
                identifier = ax.accessibilityIdentifier?(); title = ax.accessibilityTitle?()
                label = ax.accessibilityLabel?(); value = object.accessibilityAttributeValue(.value) as? String
                role = ax.accessibilityRole?(); frame = ax.accessibilityFrame?()
                enabled = ax.isAccessibilityEnabled?()
                queue += ax.accessibilityChildren?() ?? []
            }
            // The legacy branch intentionally excludes accessibilityValue,
            // matching the existing helper rather than silently repairing it.
            let matched = targets.filter { target in
                identifier == target || (role == .button &&
                    (protocolBranch ? [title, label, value] : [title, label]).contains(target))
            }
            if !matched.isEmpty {
                matched.forEach { counts[$0, default: 0] += 1 }
                let windowFrame = frame.map { fixture.window.convertFromScreen($0) }
                let intersection = windowFrame.flatMap { frame -> NSRect? in
                    let clipped = frame.intersection(fixture.window.contentLayoutRect)
                    return clipped.isNull ? nil : clipped
                }
                matches.append(["targets": matched, "node": seen.count,
                    "type": String(describing: type(of: object)), "protocol_branch": protocolBranch,
                    "identifier": bounded(identifier), "title": bounded(title),
                    "label": bounded(label), "value": bounded(value),
                    "role": role.map { $0.rawValue as Any } ?? NSNull(),
                    "enabled": enabled.map { $0 as Any } ?? NSNull(),
                    "frame_window": windowFrame.map { rect($0) as Any } ?? NSNull(),
                    "window_intersection": intersection.map { rect($0) as Any } ?? NSNull()])
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        return Census(cap: cap, visited: seen.count, remaining: queue.count,
                      capReached: seen.count >= cap && !queue.isEmpty, counts: counts, matches: matches)
    }

    private func emit(_ census: Census, fixture: ProjectNewsMountedFixture, phase: String) throws {
        let missionClips: [[String: Any]] = fixture.missionTexts.compactMap { text in
            guard let scroll = text.enclosingScrollView else { return nil }
            return ["clip_window": rect(scroll.contentView.convert(scroll.contentView.bounds, to: nil)),
                    "clip_bounds": rect(scroll.contentView.bounds),
                    "document_bounds": scroll.documentView.map { rect($0.bounds) as Any } ?? NSNull()]
        }
        let record: [String: Any] = ["phase": phase, "cap": census.cap,
            "visited": census.visited, "remaining_queue": census.remaining,
            "cap_reached": census.capReached, "counts": census.counts, "matches": census.matches,
            "window_visible": fixture.window.isVisible, "window_key": fixture.window.isKeyWindow,
            "content_layout_window": rect(fixture.window.contentLayoutRect), "mission_clips": missionClips,
            "calls": fixture.script.calls.count, "readers": fixture.readers.count,
            "pending": fixture.script.pendingCount, "visible_subscriptions": fixture.sessions.visibleSubscriptionCount]
        let data = try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys])
        print("news_action_census " + String(decoding: data, as: UTF8.self))
    }

    private func settle(_ fixture: ProjectNewsMountedFixture) async {
        fixture.settle()
        for _ in 0..<2 {
            await withCheckedContinuation { continuation in
                DispatchQueue.main.async { continuation.resume() }
            }
        }
        fixture.settle()
    }

    func testActualAXActionDiscoveryAcrossExplicitWindowReadinessPhases() throws {
        let fixture = try ProjectNewsMountedFixture(placement: .primary, width: 1200, height: 800,
            project: "synthetic-action-readiness-" + UUID().uuidString)
        // Keep the XCTest entry point and its native window owner
        // synchronous (Mission: m-6719091c, Phase B follow-up; see
        // ProjectNewsMountedFixture.runSynchronously's own doc comment --
        // this Phase B tab-timing shift newly tripped the documented
        // InvalidTransition toolchain class here). The scenario body below
        // is otherwise unchanged.
        try fixture.runSynchronously { [self] in
        // News and Missions/Campaigns are mutually exclusive tabs now
        // (Mission: m-6719091c, Phase B); this diagnostic only ever
        // censuses News controls (Refresh/project.news.apply), so select
        // News explicitly -- the default tab no longer mounts it. Selected
        // from INSIDE the bridged scenario (not before it) so the tab
        // switch's own SwiftUI update propagates on the SAME MainActor
        // execution context the rest of the scenario runs in.
        fixture.selectTab(.news)
        var primaryError: Error?
        do {
            let first = try await fixture.call(number: 1)
            XCTAssertEqual(first.executable, fixture.pipeline.executable)
            XCTAssertEqual(Array(first.project.utf8), Array(fixture.project.utf8))
            XCTAssertEqual(first.limit, 5)
            try await fixture.answer(first, snapshot: "shown", titles: ["Shown synthetic AX update"])
            try await fixture.settleUntil { (try? fixture.newsText()) != nil }
            let reader = try XCTUnwrap(fixture.readers.first)
            let news = try fixture.newsText()
            let storage = try XCTUnwrap(news.textStorage)
            let document = try XCTUnwrap((news.delegate as? ProjectNewsDocumentView.Coordinator)?.document)
            reader.refresh()
            let second = try await fixture.call(number: 2)
            XCTAssertEqual(second.executable, fixture.pipeline.executable)
            XCTAssertEqual(Array(second.project.utf8), Array(fixture.project.utf8))
            XCTAssertEqual(second.limit, 5)
            try await fixture.answer(second, snapshot: "staged", titles: ["Staged synthetic AX update"])
            try await fixture.settleUntil { reader.staged?.response.snapshotId == "staged" }
            var completePositive = false

            @MainActor func observe(_ phase: String) throws -> Bool {
                XCTAssertEqual(fixture.script.calls.count, 2)
                XCTAssertEqual(fixture.readers.count, 1)
                XCTAssertTrue(fixture.readers.first === reader)
                XCTAssertEqual(reader.displayed?.response.snapshotId, "shown")
                XCTAssertEqual(reader.staged?.response.snapshotId, "staged")
                XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 1)
                let installed = try fixture.newsText()
                XCTAssertTrue(installed === news)
                XCTAssertTrue(installed.textStorage === storage)
                XCTAssertTrue((installed.delegate as? ProjectNewsDocumentView.Coordinator)?.document === document)
                let inherited = try census(fixture, cap: 1000)
                try emit(inherited, fixture: fixture, phase: phase)
                let larger = try census(fixture, cap: 10000)
                try emit(larger, fixture: fixture, phase: phase)
                if !larger.capReached && larger.knownControls { completePositive = true }
                XCTAssertEqual(fixture.script.calls.count, 2, "AX discovery must not deliver a refresh/apply")
                XCTAssertEqual(reader.displayed?.response.snapshotId, "shown")
                XCTAssertEqual(reader.staged?.response.snapshotId, "staged")
                return inherited.knownControls
            }

            await settle(fixture)
            XCTAssertFalse(fixture.window.isVisible)
            XCTAssertFalse(fixture.window.isKeyWindow)
            _ = try observe("unordered")
            fixture.window.orderFront(nil)
            await settle(fixture)
            XCTAssertTrue(fixture.window.isVisible)
            XCTAssertFalse(fixture.window.isKeyWindow, "Ordered phase must not silently include key readiness")
            let orderedPositive = try observe("ordered-nonkey")
            if !orderedPositive {
                fixture.window.makeKeyAndOrderFront(nil)
                await settle(fixture)
                XCTAssertTrue(fixture.window.isKeyWindow)
                _ = try observe("ordered-key")
            }
            XCTAssertTrue(completePositive,
                "AX instrument lacks a complete known-control positive; missing actions have no product verdict")
        } catch {
            primaryError = error
            print("news_action_primary_error type=\(type(of: error)) detail=\(String(reflecting: error))")
        }
        do { try await fixture.close() }
        catch { XCTFail("Separate AX fixture cleanup failure: \(String(reflecting: error))") }
        XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 0)
        XCTAssertEqual(fixture.sessions.storedSessionCount, 0)
        XCTAssertEqual(fixture.script.pendingCount, 0)
        XCTAssertEqual(fixture.clock.pendingCount, 0)
        if let primaryError { throw primaryError }
        }
    }
}
