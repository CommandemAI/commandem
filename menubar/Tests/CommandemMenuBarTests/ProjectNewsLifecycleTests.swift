import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectNewsLifecycleTests: XCTestCase {
    private func mainQueueBarrier() async {
        await withCheckedContinuation { continuation in
            DispatchQueue.main.async { continuation.resume() }
        }
    }

    func testFirstPublicationRetainsItsMountedReaderWithoutAnUnsolicitedRequest() async throws {
        try XCTSkipUnless(ProjectNewsLifecycleTrace.isEnabled, "Enable the finite lifecycle diagnostic explicitly")
        let fixture = try ProjectNewsMountedFixture(placement: .primary,
            project: "synthetic-lifecycle-" + UUID().uuidString)
        var primaryError: Error?
        do {
            let first = try await fixture.call(number: 1)
            XCTAssertEqual(first.executable, fixture.pipeline.executable)
            XCTAssertEqual(Array(first.project.utf8), Array(fixture.project.utf8))
            XCTAssertEqual(first.limit, 5)
            let reader = try XCTUnwrap(fixture.readers.first)
            let held = try XCTUnwrap(reader.currentTask)
            await mainQueueBarrier(); await mainQueueBarrier()
            XCTAssertEqual(fixture.script.calls.count, 1, "Unchanged placeholder control must remain mounted")
            XCTAssertFalse(held.isCancelled)
            ProjectNewsLifecycleTrace.record("sample.before_answer", owner: reader,
                detail: "calls=\(fixture.script.calls.count) heldCancelled=\(held.isCancelled) windowVisible=\(fixture.window.isVisible)")
            try await fixture.answer(first, snapshot: "first", titles: ["First synthetic received update"])
            await mainQueueBarrier(); await mainQueueBarrier()
            ProjectNewsLifecycleTrace.record("sample.after_answer", owner: reader,
                detail: "calls=\(fixture.script.calls.count) heldCancelled=\(held.isCancelled) displayed=\(reader.displayed != nil) staged=\(reader.staged != nil) visible=\(reader.visible)")
            XCTAssertEqual(fixture.script.calls.count, 1, "No clock, project or user refresh was delivered")
            XCTAssertFalse(held.isCancelled, "Publication must not cancel its own reader")
            XCTAssertEqual(reader.displayed?.response.snapshotId, "first")
            try await fixture.settleUntil { (try? fixture.newsText().string.contains("First synthetic")) == true }
        } catch {
            primaryError = error
            ProjectNewsLifecycleTrace.record("sample.primary_error", owner: fixture,
                detail: "type=\(type(of: error))")
            print("news_lifecycle_primary_error type=\(type(of: error)) detail=\(String(reflecting: error))")
        }
        ProjectNewsLifecycleTrace.record("sample.cleanup.begin", owner: fixture)
        do {
            try await fixture.close()
            ProjectNewsLifecycleTrace.record("sample.cleanup.end", owner: fixture)
        } catch {
            ProjectNewsLifecycleTrace.record("sample.cleanup.error", owner: fixture)
            XCTFail("Separate mounted cleanup failure: \(String(reflecting: error))")
        }
        let trace = ProjectNewsLifecycleTrace.drain()
        trace.lines.forEach { print($0) }
        print("news_lifecycle_trace_count=\(trace.lines.count) overflow=\(trace.overflow)")
        XCTAssertFalse(trace.lines.isEmpty, "Trace delivery is an admission criterion")
        XCTAssertTrue(trace.lines.contains { $0.contains("event=sample.before_answer ") })
        XCTAssertTrue(trace.lines.contains { $0.contains("event=sample.after_answer ") })
        XCTAssertTrue(trace.lines.contains { $0.contains("event=sample.cleanup.begin ") })
        XCTAssertFalse(trace.overflow, "A truncated trace cannot establish the lifecycle mechanism")
        if let primaryError { throw primaryError }
    }
}
