import XCTest
import Observation
import SwiftUI
import AppKit
@testable import CommandemMenuBar

@MainActor
final class ReviewQueueCountTests: XCTestCase {
    private func fixture() -> (CommandemModel, CommandemStream) {
        let suite = "test.review-queue." + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false,
            manifestMirrorSync: { _ in })
        return (model, CommandemStream(model: model, diagnosticsSink: { _ in }))
    }

    // Kept byte-for-byte in parity with Snapshot.reviewQueueFixtureModel's own
    // "alpha" project JSON (monogram/pending_approvals/suggest, added for the
    // coordinator's Command Center polish pass): testCanonicalReviewProject-
    // AndNotificationCountsRemainDistinct redelivers this literal over a model
    // built from that fixture and asserts the project LIST does not churn --
    // an out-of-sync pair here would make a truly "unchanged" redelivery look
    // like real project content changed.
    private let snapshot = Data(#"{"event":"snapshot","projects":[{"name":"alpha","working_dir":"/synthetic/alpha","bucket":"attention","monogram":"AL","pending_approvals":3,"suggest":"3 tool approvals waiting for your answer. Open the chat or the Approvals inbox."},{"name":"beta","working_dir":"/synthetic/beta","bucket":"quiet"}],"review_total":7}"#.utf8)

    // This baseline deliberately compiles before the missing model projection
    // exists. It observes storage only; no second decoder or aggregation is used.
    private func reflectedReviewTotal(_ model: CommandemModel) -> Int? {
        guard let field = Mirror(reflecting: model).children.first(where: {
            $0.label == "reviewTotal" || $0.label == "_reviewTotal"
        }) else { return nil }
        if let value = field.value as? Int { return value }
        return Mirror(reflecting: field.value).children.first?.value as? Int
    }

    func testCurrentSnapshotRetainsHealthyProjects() {
        let (model, stream) = fixture()
        stream.handle(line: snapshot)
        XCTAssertEqual(model.projects.map(\.name), ["alpha", "beta"])
        XCTAssertEqual(model.attentionProjects.count, 1)
        XCTAssertNil(model.lastError)
    }

    func testCurrentSnapshotRetainsCanonicalReviewQueueCount() {
        let (model, stream) = fixture()
        stream.handle(line: snapshot)
        XCTAssertEqual(model.projects.count, 2, "real snapshot treatment must arrive")
        XCTAssertEqual(reflectedReviewTotal(model), 7,
                       "the canonical review queue is distinct from project attention")
    }

    private func deliver(_ value: String?, to stream: CommandemStream) {
        let field = value.map { ",\"review_total\":\($0)" } ?? ""
        let text = String(decoding: snapshot, as: UTF8.self)
            .replacingOccurrences(of: ",\"review_total\":7", with: field)
        stream.handle(line: Data(text.utf8))
    }

    func testZeroIsPresentAndUnknownIsNotFabricatedZero() {
        let (model, stream) = fixture()
        deliver("0", to: stream)
        XCTAssertEqual(model.reviewTotal, 0)
        deliver(nil, to: stream)
        XCTAssertNil(model.reviewTotal)
        XCTAssertEqual(model.projects.count, 2)
        XCTAssertNil(model.lastError)
    }

    func testMalformedOptionalCountPreservesHealthyProjects() {
        let (model, stream) = fixture()
        for value in ["null", "\"7\"", "true", "-1", "1.5", "9223372036854775808", "1e99"] {
            deliver("7", to: stream)
            XCTAssertEqual(model.reviewTotal, 7)
            deliver(value, to: stream)
            XCTAssertNil(model.reviewTotal, value)
            XCTAssertEqual(model.projects.map(\.name), ["alpha", "beta"])
            XCTAssertEqual(model.attentionProjects.count, 1)
            XCTAssertNil(model.lastError)
        }
    }

    func testMaximumRepresentableCountRemainsExact() {
        let (model, stream) = fixture()
        deliver(String(Int.max), to: stream)
        XCTAssertEqual(model.reviewTotal, Int.max)
        XCTAssertEqual(ReviewQueueSummary.valueLabel(model.reviewTotal), String(Int.max))
        XCTAssertEqual(model.projects.count, 2)
    }

    func testUnrelatedEventCannotReplaceSnapshotCount() {
        let (model, stream) = fixture()
        deliver("7", to: stream)
        let stamp = model.lastUpdated
        stream.handle(line: Data(#"{"event":"future-event","review_total":0}"#.utf8))
        XCTAssertEqual(model.reviewTotal, 7)
        XCTAssertEqual(model.lastUpdated, stamp)
        XCTAssertNil(model.lastError)
    }

    func testUnavailableTransitionPublishesOnceWithoutChangingNotifications() {
        let model = Snapshot.reviewQueueFixtureModel(count: 7)
        let stream = CommandemStream(model: model, diagnosticsSink: { _ in })
        let change = ReviewCountObservation()
        withObservationTracking { _ = model.reviewTotal } onChange: {
            MainActor.assumeIsolated { change.count += 1 }
        }
        deliver(nil, to: stream)
        XCTAssertNil(model.reviewTotal)
        XCTAssertEqual(change.count, 1)
        XCTAssertEqual(model.notificationCount, 3)
        let stamp = model.lastUpdated
        deliver(nil, to: stream)
        XCTAssertEqual(model.lastUpdated, stamp)
        XCTAssertEqual(model.notificationCount, 3)
    }

    func testUnchangedSnapshotDoesNotPublishOrRestamp() {
        let (model, stream) = fixture()
        deliver("7", to: stream)
        let stamp = Date(timeIntervalSince1970: 10)
        model.lastUpdated = stamp
        let change = ReviewCountObservation()
        withObservationTracking {
            _ = model.reviewTotal
            _ = model.projects
            _ = model.lastUpdated
        } onChange: {
            MainActor.assumeIsolated { change.count += 1 }
        }
        deliver("7", to: stream)
        XCTAssertEqual(change.count, 0)
        XCTAssertEqual(model.lastUpdated, stamp)
        deliver("8", to: stream)
        XCTAssertEqual(change.count, 1)
        XCTAssertEqual(model.reviewTotal, 8)
        XCTAssertNotEqual(model.lastUpdated, stamp)
    }

    func testCanonicalReviewProjectAndNotificationCountsRemainDistinct() {
        let model = Snapshot.reviewQueueFixtureModel(count: 7)
        XCTAssertEqual(model.reviewTotal, 7)
        XCTAssertEqual(model.attentionProjects.count, 1)
        XCTAssertEqual(model.notificationCount, 3)
        let projects = ReviewCountObservation()
        let notifications = ReviewCountObservation()
        withObservationTracking { _ = model.projects } onChange: {
            MainActor.assumeIsolated { projects.count += 1 }
        }
        withObservationTracking { _ = model.notificationCount } onChange: {
            MainActor.assumeIsolated { notifications.count += 1 }
        }
        deliver("0", to: CommandemStream(model: model, diagnosticsSink: { _ in }))
        XCTAssertEqual(model.reviewTotal, 0)
        XCTAssertEqual(model.attentionProjects.count, 1)
        XCTAssertEqual(model.notificationCount, 3)
        XCTAssertEqual(projects.count, 0)
        XCTAssertEqual(notifications.count, 0)
    }

    func testUnavailableAndZeroPresentationDiffer() {
        XCTAssertEqual(ReviewQueueSummary.valueLabel(nil), "-")
        XCTAssertEqual(ReviewQueueSummary.valueLabel(0), "0")
        XCTAssertEqual(ReviewQueueSummary.accessibleValue(nil), "Review queue excluding pull requests: count unavailable")
        XCTAssertEqual(ReviewQueueSummary.accessibleValue(0), "Review queue excluding pull requests: 0")
    }

    // First sample: one normal and one narrow/unknown opposite. Additional
    // zero/narrow-known images require an explicit later matrix invocation.
    func testOwnerEyeSnapshotSample() throws {
        try captureSamples(matrix: false)
    }

    func testOwnerEyeSnapshotMatrix() throws {
        guard ProcessInfo.processInfo.environment["COMMANDEM_REVIEW_COUNT_MATRIX"] == "1" else {
            // Value and scope assertions always run; image expansion is an
            // externally staged instrument, not a skipped correctness gate.
            let model = Snapshot.reviewQueueFixtureModel(count: 0)
            XCTAssertEqual(model.reviewTotal, 0)
            XCTAssertEqual(model.notificationCount, 3)
            return
        }
        try captureSamples(matrix: true)
    }

    private func captureSamples(matrix: Bool) throws {
        let supplied = ProcessInfo.processInfo.environment["COMMANDEM_REVIEW_COUNT_SNAPSHOT_DIR"]
        let root = supplied.map { URL(fileURLWithPath: $0) }
            ?? FileManager.default.temporaryDirectory.appendingPathComponent("review-counts-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { if supplied == nil { try? FileManager.default.removeItem(at: root) } }
        let samples: [(String, Int?, CGFloat)] = matrix
            ? [("zero-normal", 0, 760), ("known-narrow", 7, 390)]
            : [("known-normal", 7, 760), ("unknown-narrow", nil, 390)]
        for (name, count, width) in samples {
            let model = Snapshot.reviewQueueFixtureModel(count: count)
            XCTAssertEqual(model.reviewTotal, count)
            XCTAssertEqual(model.attentionProjects.count, 1)
            XCTAssertEqual(model.notificationCount, 3)
            XCTAssertNil(model.commandemPath, "fixture must not fetch a CLI or start a provider")
            let size = NSSize(width: width, height: 760)
            let host = NSHostingView(rootView: ReviewQueueSnapshotFixture(model: model)
                .frame(width: width, height: size.height)
                .background(Color(nsColor: .windowBackgroundColor))
                .preferredColorScheme(.light))
            host.frame = NSRect(origin: .zero, size: size)
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: size.height),
                                  styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.initialFirstResponder = nil
            window.setIsVisible(true)
            window.makeFirstResponder(nil)
            defer { window.contentView = nil; window.close() }
            RunLoop.current.run(until: Date().addingTimeInterval(0.35))
            host.layoutSubtreeIfNeeded()
            let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: image)
            let png = try XCTUnwrap(image.representation(using: .png, properties: [:]))
            try png.write(to: root.appendingPathComponent(name + ".png"))
            let metadata: [String: Any] = ["review_total": count.map { $0 as Any } ?? NSNull(),
                                           "attention_projects": model.attentionProjects.count,
                                           "notifications": model.notificationCount,
                                           "width_points": Int(width), "height_points": 760,
                                           "width_pixels": image.pixelsWide, "height_pixels": image.pixelsHigh,
                                           "capture": "owned synthetic cacheDisplay; not a full app window"]
            try JSONSerialization.data(withJSONObject: metadata, options: [.sortedKeys])
                .write(to: root.appendingPathComponent(name + ".json"))
        }
    }
}

@MainActor
private final class ReviewCountObservation { var count = 0 }
