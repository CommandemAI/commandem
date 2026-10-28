import AppKit
import XCTest
@testable import CommandemMenuBar

// AUTHOR ONLY, UNCOMPILED/UNRUN. Actual native observer/admission with a fake
// read reservation. Token inequality is NOT a Store.complete/anchor verdict.
@MainActor
final class ChatHistoryViewportGestureTests: XCTestCase {
    @MainActor private final class Fixture {
        let handle = ChatHistoryViewport()
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        let presentation = UUID()
        let ids = (0..<60).map { UUID(uuidString: String(format: "00000000-0000-0000-0003-%012d", $0))! }
        var presented = true, readBusy = false, allowAdmission = true
        var measurements = 0, reservations = 0
        var admitted: [ChatHistoryViewport.Snapshot] = []
        var completions: [String] = []
        private let diagnosticSite: String
        private var diagnosticRequestRecorded = false, diagnosticFailureRecorded = false
        // TEST-ONLY DIAGNOSTIC: reads frames without forcing layout or calling rowsNow.
        private func diagnosticGeometry(_ site: String, stage: String, scroll: NSScrollView,
                                        tv: NSTextView, rows: [TranscriptReaderOracle.Row],
                                        measurements: Int, reservations: Int, admitted: Int,
                                        failure: String = "none") {
            func rect(_ value: NSRect) -> [String: Double] {
                ["x": Double(value.origin.x), "y": Double(value.origin.y),
                 "width": Double(value.width), "height": Double(value.height)]
            }
            let document = scroll.documentView
            let converted = document.map { tv.convert(tv.bounds, to: $0) }
            let nonoverlap = zip(rows, rows.dropFirst()).allSatisfy { $0.0.maxY <= $0.1.minY }
            let within = converted.map { frame in
                rows.allSatisfy { $0.minY >= Double(frame.minY) && $0.maxY <= Double(frame.maxY) }
            } ?? false
            var facts: [String: Any] = ["site": site, "stage": stage,
                "tv_bounds": rect(tv.bounds), "tv_frame": rect(tv.frame),
                "clip_bounds": rect(scroll.contentView.bounds),
                "document_is_tv": document === tv, "owned_scroll": tv.enclosingScrollView === scroll,
                "row_count": rows.count, "row_min_y": rows.map(\.minY).min() ?? -1,
                "row_max_y": rows.map(\.maxY).max() ?? -1,
                "rows_nonoverlapping": nonoverlap, "rows_within_native_frame": within,
                "measurements": measurements, "reservations": reservations, "admitted": admitted,
                "unavailable": failure]
            if let document { facts["document_bounds"] = rect(document.bounds) }
            if let converted { facts["converted_tv_frame"] = rect(converted) }
            if let data = try? JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys]) {
                FileHandle.standardError.write(Data("HISTORY_VIEWPORT_GEOMETRY ".utf8) + data + Data("\n".utf8))
            } else {
                FileHandle.standardError.write(Data("HISTORY_VIEWPORT_GEOMETRY_ENCODING_INVALID\n".utf8))
            }
        }
        init(diagnosticSite: String = #function) throws {
            self.diagnosticSite = diagnosticSite
            scroll.documentView = tv
            tv.setFrameSize(NSSize(width: 400, height: 1000))
            scroll.contentView.bounds = NSRect(x: 0, y: 0, width: 400, height: 300)
            var callbacks = ChatHistoryViewport.Callbacks()
            callbacks.reserveIntent = { [weak self] _ in
                guard let self else { return false }
                if !self.diagnosticRequestRecorded {
                    self.diagnosticRequestRecorded = true
                    self.diagnosticGeometry(self.diagnosticSite, stage: "first_reserve_entry", scroll: self.scroll,
                        tv: self.tv, rows: self.ids.enumerated().map { .init(id: $0.element,
                            minY: Double($0.offset * 10), maxY: Double(($0.offset + 1) * 10)) },
                        measurements: self.measurements, reservations: self.reservations, admitted: self.admitted.count)
                }
                self.reservations += 1
                return !self.readBusy && self.allowAdmission
            }
            callbacks.admitted = { [weak self] _, snapshot in
                self?.readBusy = true; self?.admitted.append(snapshot)
            }
            callbacks.unavailable = { [weak self] failure in
                guard let self, !self.diagnosticFailureRecorded else { return }
                self.diagnosticFailureRecorded = true
                self.diagnosticGeometry(self.diagnosticSite, stage: "first_actual_unavailable", scroll: self.scroll,
                    tv: self.tv, rows: self.ids.enumerated().map { .init(id: $0.element,
                        minY: Double($0.offset * 10), maxY: Double(($0.offset + 1) * 10)) },
                    measurements: self.measurements, reservations: self.reservations, admitted: self.admitted.count,
                    failure: String(describing: failure))
            }
            handle.activate(presentation: presentation, browsing: false,
                isPresented: { [weak self] in self?.presented == true }, callbacks: callbacks)
            handle.connect(tv, rowsNow: { [weak self] in
                guard let self else { return [] }
                self.measurements += 1
                return self.ids.enumerated().map { .init(id: $0.element,
                    minY: Double($0.offset * 10), maxY: Double(($0.offset + 1) * 10)) }
            }, idsNow: { [weak self] in self?.ids ?? [] }, selectionIDsNow: { [] })
            handle.didReplace(try handle.willReplace(nextIDs: ids, nextPublication: 0), publication: 0)
        }
        func live() { NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: scroll) }
        func end() { NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: scroll) }
        func complete(_ label: String) { completions.append(label); readBusy = false; handle.finishIntent() }
        func close() { handle.disconnect(tv) }
    }
    private func nextMainTurn() async {
        await withCheckedContinuation { (value: CheckedContinuation<Void, Never>) in
            DispatchQueue.main.async { value.resume() }
        }
    }
    func testBusyActualEndDeliversOneFreshAttemptAfterFirstReadIsStale() async throws {
        let f = try Fixture(); defer { f.close() }
        f.live()
        let first = try XCTUnwrap(f.admitted.first?.evidence.token)
        f.live(); f.live()
        XCTAssertNotEqual(f.handle.currentToken, first, "Actual owned motion invalidates the first captured token.")
        XCTAssertEqual(f.admitted.count, 1)
        f.end(); f.end()
        await nextMainTurn()
        XCTAssertEqual(f.admitted.count, 1, "A real end is retained while the first reservation remains owned.")
        let settled = f.handle.currentToken
        f.complete("first-stale-token")
        XCTAssertEqual(f.admitted.count, 1, "Completion never calls admission synchronously.")
        await nextMainTurn()
        XCTAssertEqual(f.admitted.count, 2)
        XCTAssertEqual(f.admitted.last?.evidence.token, settled)
        XCTAssertEqual(f.reservations, 2)
        XCTAssertEqual(f.measurements, 2)
        f.end(); f.complete("healthy-second"); f.complete("duplicate-completion")
        await nextMainTurn()
        XCTAssertEqual(f.admitted.count, 2, "No third attempt without a new actual owned motion/end.")
    }
    func testPendingEndCancellationByLaterMotionPublicationDeactivateAndDisconnect() async throws {
        for afterRelease in [false, true] {
            for reason in ["motion", "publication", "deactivate", "disconnect", "scope", "threshold"] {
                let f = try Fixture(); defer { f.close() }
                f.live(); f.live(); f.end()
                if afterRelease { f.complete("schedule-before-change") }
                switch reason {
                case "motion": f.live()
                case "publication":
                    f.handle.didReplace(try f.handle.willReplace(nextIDs: f.ids, nextPublication: 1), publication: 1)
                case "deactivate": f.handle.deactivate()
                case "disconnect": f.handle.disconnect(f.tv)
                case "scope": f.presented = false
                default: f.scroll.contentView.bounds.origin.y = 500
                }
                if !afterRelease { f.complete(reason) }
                await nextMainTurn()
                XCTAssertEqual(f.admitted.count, 1, "Queued/scheduled end must be vetoed by " + reason)
                XCTAssertEqual(f.measurements, 1)
                f.presented = true; f.complete("second-release")
                await nextMainTurn()
                XCTAssertEqual(f.admitted.count, 1, "Refused/invalid end is consumed once: " + reason)
            }
        }
    }
    func testOneInitialAttemptEvenWhenRefusedAndThresholdIsReentered() async throws {
        let f = try Fixture(); defer { f.close() }
        f.allowAdmission = false
        f.live()
        f.scroll.contentView.bounds.origin.y = 500; f.live()
        f.scroll.contentView.bounds.origin.y = 0; f.live()
        XCTAssertEqual(f.reservations, 1, "One actual motion series cannot repeat initial attempts.")
        XCTAssertEqual(f.measurements, 0)
        f.end(); f.end()
        await nextMainTurn()
        XCTAssertEqual(f.reservations, 2, "One observed end has its own single attempt.")
        f.complete("refused-end"); f.end()
        await nextMainTurn()
        XCTAssertEqual(f.reservations, 2)
    }
    func testForeignAndUnobservedEndsAndCompletionCannotCreateIntent() async throws {
        let f = try Fixture(); defer { f.close() }
        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: NSScrollView())
        NotificationCenter.default.post(name: NSScrollView.didEndLiveScrollNotification, object: NSScrollView())
        f.end(); f.complete("no-user-series")
        await nextMainTurn()
        XCTAssertEqual(f.reservations, 0); XCTAssertEqual(f.measurements, 0)
        f.live(); f.live(); f.end()
        f.allowAdmission = false; f.complete("first-rejected")
        await nextMainTurn()
        XCTAssertEqual(f.reservations, 2); XCTAssertEqual(f.admitted.count, 1)
        f.allowAdmission = true; f.complete("callback-now-free")
        await nextMainTurn()
        XCTAssertEqual(f.reservations, 2, "A refused settled callback cannot retry itself.")
    }
    func testEOFEmptyAndFailureCompletionsDoNotSynthesizeAThirdIntent() async throws {
        for result in ["healthy", "EOF", "advancing-empty", "failure"] {
            let f = try Fixture(); defer { f.close() }
            f.live(); f.live(); f.end(); f.complete("first-stale")
            await nextMainTurn()
            XCTAssertEqual(f.admitted.count, 2)
            f.complete(result); f.end(); f.complete(result)
            await nextMainTurn()
            XCTAssertEqual(f.admitted.count, 2, result + " is a completion label, not an observed user intent.")
        }
    }
    func testPostSwapFailureCompletionIsNeverSynchronous() async throws {
        let handle = ChatHistoryViewport(), presentation = UUID()
        var values: [(HistoryReadingWindow.Token, Bool)] = []
        var callbacks = ChatHistoryViewport.Callbacks()
        callbacks.restored = { values.append(($0, $1)) }
        handle.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: callbacks)
        let expected = try XCTUnwrap(handle.currentToken)
        let mutation = try handle.willReplace(nextIDs: [UUID()], nextPublication: 0)
        handle.requestOlder() // rejected reservation still changes actual interaction
        handle.didReplace(mutation, publication: 0) // actual post-swap admitted=false path
        XCTAssertTrue(values.isEmpty, "updateNSView caller must not receive observable publication here.")
        await nextMainTurn()
        XCTAssertEqual(values.count, 1)
        XCTAssertEqual(values.first?.0, expected, "Failure preserves the ORIGINAL expected target token.")
        XCTAssertEqual(values.first?.1, false)
    }
    func testOwnedMotionBeforeQueuedFailureProducesExactlyOneTerminalInterruption() async throws {
        let handle = ChatHistoryViewport(), presentation = UUID()
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        scroll.documentView = tv
        scroll.contentView.bounds = NSRect(x: 0, y: 0, width: 400, height: 300)
        let ids = (0..<60).map { UUID(uuidString: String(format: "00000000-0000-0000-0004-%012d", $0))! }
        var waitingForTerminal = false, restored = 0, refused = 0
        var interrupted: [HistoryReadingWindow.Token] = []
        var callbacks = ChatHistoryViewport.Callbacks()
        callbacks.reserveIntent = { _ in false }
        callbacks.restored = { _, _ in restored += 1; waitingForTerminal = false }
        callbacks.interrupted = { [weak handle] token in
            interrupted.append(token); waitingForTerminal = false
            handle?.finishIntent()
        }
        callbacks.publicationRefused = { _, _, _ in refused += 1 }
        handle.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: callbacks)
        handle.connect(tv, rowsNow: {
            ids.enumerated().map { .init(id: $0.element, minY: Double($0.offset * 10), maxY: Double(($0.offset + 1) * 10)) }
        }, idsNow: { ids }, selectionIDsNow: { [] })
        defer { handle.disconnect(tv) }
        handle.didReplace(try handle.willReplace(nextIDs: ids, nextPublication: 0), publication: 0)
        let before = try XCTUnwrap(handle.currentToken)
        let target = HistoryReadingWindow.Token(presentation: before.presentation,
            publication: 1, interaction: before.interaction)
        let mutation = try handle.willReplace(nextIDs: ids, nextPublication: 1)
        handle.requestOlder() // actual interaction changed before this storage install
        waitingForTerminal = true
        handle.didReplace(mutation, publication: 1) // admitted=false, installed target publication
        XCTAssertTrue(waitingForTerminal)
        XCTAssertEqual(restored, 0); XCTAssertTrue(interrupted.isEmpty)
        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: scroll)
        XCTAssertEqual(interrupted, [target], "The queued post-swap failure still owns its ORIGINAL target token.")
        XCTAssertFalse(waitingForTerminal, "An actual terminal callback, not a test reset, releases the pending wait.")
        await nextMainTurn()
        XCTAssertEqual(restored, 0, "The stale serial-fenced false completion cannot also fire.")
        XCTAssertEqual(refused, 0, "Installed storage never becomes a pre-storage refusal/rollback claim.")
        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: scroll)
        await nextMainTurn()
        XCTAssertEqual(interrupted, [target], "Terminal ownership is consumed exactly once.")
        XCTAssertEqual(restored, 0)
    }

    func testPostSwapDeferredCompletionIsSuppressedForNewPresentation() async throws {
        let handle = ChatHistoryViewport()
        var delivered = 0
        var callbacks = ChatHistoryViewport.Callbacks()
        callbacks.restored = { _, _ in delivered += 1 }
        handle.activate(presentation: UUID(), browsing: false, isPresented: { true }, callbacks: callbacks)
        let mutation = try handle.willReplace(nextIDs: [UUID()], nextPublication: 0)
        handle.requestOlder(); handle.didReplace(mutation, publication: 0)
        handle.activate(presentation: UUID(), browsing: false, isPresented: { true }, callbacks: callbacks)
        await nextMainTurn()
        XCTAssertEqual(delivered, 0)
    }
}
