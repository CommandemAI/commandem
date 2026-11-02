import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CodeHeaderCapturedBuilderTests: CodePublicOwnerFixture {
    func testExactProductionHeaderEntriesDispatchCanonicalCopy() throws {
        // Independent real receiver/model/window FIRST. Its Copy feedback
        // cannot rotate this later NEW treatment owner's registration.
        try proveFreshCopy("independentReceiverHealthy")
        let board = NSPasteboard.withUniqueName(); defer { board.releaseGlobally() }
        board.clearContents()
        try need(board.setString("captured-header-sentinel", forType: .string), "private treatment sentinel")
        let model = Model(code: Self.code)
        let probe = CodeContextMenu.Probe()
        let builders = CodeContextMenu.BuilderProbe()
        try withOwner(model, context: .init(pasteboard: board, probe: probe, builderProbe: builders)) { owner in
            try need(!builders.overflow && !builders.mounts.isEmpty, "bounded actual Mount receipts")
            let actual = builders.builders.filter { $0.origin == "header" }
            try need(!actual.isEmpty, "actual production codeMenu not invoked during mount; HOLD, no menu RED")
            let captured = try XCTUnwrap(actual.last)
            let lastMount = try XCTUnwrap(builders.mounts.last)
            // Exact recorded production return array; never fresh treatment entries.
            let menu = ContextMenuPresentation.nativeMenu(captured.entries)
            let ids = menu.items.compactMap { $0.identifier?.rawValue }
            try need(board.string(forType: .string) == "captured-header-sentinel"
                     && probe.latest?.observation == CodeContextMenu.Observation(copied: false, copyFailed: false, expanded: false),
                     "actual builder construction leaves private destination/state unchanged")
            try emit(["phase": "capturedBeforeDispatch", "publicCodeHealthy": true,
                      "freshIndependentReceiverHealthy": true, "builderCount": actual.count,
                      "mountCount": builders.mounts.count, "firstBuilderSequence": actual.first!.sequence,
                      "selectedBuilderSequence": captured.sequence, "latestMountSequence": lastMount.sequence,
                      "capturedEntryCount": captured.entries.count, "ids": ids,
                      "builderHasRegistration": captured.registration != nil,
                      "builderRegistrationMatchesCurrent": captured.registration.map(ObjectIdentifier.init) == probe.latest?.registration,
                      "builderHostMatchesCurrent": captured.host === owner.snapshot.host,
                      "mountHostMatchesCurrent": lastMount.host === owner.snapshot.host,
                      "overflow": builders.overflow])
            XCTAssertEqual(ids, Self.actionIDs, "HEADER_REAL_CAPTURED_TWO_ACTION_CONTRACT")
            guard ids == Self.actionIDs else { return } // retains actual failed assertion
            XCTAssertEqual(menu.items.map(\.title), ["Copy Code", "Expand Code"])
            try sendCopy(menu)
            let copied = board.string(forType: .string)?.data(using: .utf8) == Self.code.data(using: .utf8)
            try emit(["phase": "capturedAfterDispatch", "privateWholeCopy": copied,
                      "privateSentinelUnchanged": board.string(forType: .string) == "captured-header-sentinel",
                      "realCopiedStateObserved": probe.latest?.observation.copied == true])
            XCTAssertTrue(copied, "HEADER_REAL_CAPTURED_CANONICAL_COPY_CONTRACT")
            guard copied else { return } // do not obscure this failure with missing-status errors
            try wait { probe.latest?.observation.copied == true }
            XCTAssertEqual(probe.latest?.observation.copyFailed, false)
            XCTAssertEqual(probe.latest?.observation.expanded, false)
            try need(!builders.overflow, "bounded builder collector overflow")
            try emit(["phase": "capturedCopyHealthy", "privateWholeCopy": true,
                      "realCopiedState": true, "copyFailed": false, "expanded": false])
        }
    }
}
