import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class SignalsDocTests: XCTestCase {
    static func signal(_ index: Int, summary: String = "Service failed") -> CommandemMonitor.Signal {
        .init(id: "signal-\(index)", source: "monitor", kind: "service", state: "down",
              severity: "critical", summary: summary, evidence: "HTTP 503", observedAt: "2026-09-22T10:00:00Z",
              freshUntil: "2099-01-01T00:00:00Z", project: "demo", agent: nil, provider: nil,
              account: nil, node: nil, correlationKey: nil, references: [], actions: ["open"])
    }

    func testTenThousandSignalsAreBoundedInOnePass() {
        let signals = (0..<10_000).map { Self.signal($0) }
        let doc = SignalsDoc.build(signals, selectedID: "signal-3")
        XCTAssertLessThanOrEqual(doc.shown, SignalsDoc.maxRows)
        XCTAssertLessThanOrEqual(doc.bytes, SignalsDoc.maxBytes)
        XCTAssertLessThanOrEqual(doc.visited, doc.shown + 1)
        XCTAssertEqual(doc.hidden + doc.shown, 10_000)
        XCTAssertEqual(doc.selected?.id, "signal-3")
        XCTAssertEqual(String(doc.before.characters).components(separatedBy: "Service failed").count - 1, 3)
        XCTAssertTrue(doc.before.runs.contains { $0.link?.host == "select" })
        let huge = SignalsDoc.build((0..<10_000).map { Self.signal($0, summary: String(repeating: "🧪", count: 1000)) })
        XCTAssertLessThanOrEqual(huge.bytes, SignalsDoc.maxBytes)
        XCTAssertLessThanOrEqual(String(huge.before.characters).utf8.count, SignalsDoc.maxBytes)
    }

    func testSelectedRowEqualityExcludesClosures() {
        XCTAssertEqual(SelectedSignalRow(signal: Self.signal(1), onOpen: {}),
                       SelectedSignalRow(signal: Self.signal(1), onOpen: { _ = 1 }))
        XCTAssertNotEqual(SelectedSignalRow(signal: Self.signal(1), onOpen: {}),
                          SelectedSignalRow(signal: Self.signal(2), onOpen: {}))
    }

    @MainActor func testSingleLiveRowProbe() throws {
        var ids: [String] = []
        SelectedSignalRow.bodyEvalProbe = { ids.append($0) }
        defer { SelectedSignalRow.bodyEvalProbe = nil }
        let doc = SignalsDoc.build((0..<10_000).map { Self.signal($0) }, selectedID: "signal-3")
        let host = NSHostingView(rootView: VStack {
            Text(doc.before)
            if let signal = doc.selected { SelectedSignalRow(signal: signal, onOpen: {}).equatable() }
            Text(doc.after)
        })
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 600)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        XCTAssertFalse(ids.isEmpty)
        XCTAssertEqual(Set(ids), ["signal-3"])
    }

    func testMonitorHasNoComposedSignalLoopAndDebouncesSearch() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/MonitorDialog.swift"))
        XCTAssertFalse(source.contains("ForEach(visibleSignals)"))
        XCTAssertFalse(source.contains("func signalRow("))
        XCTAssertTrue(source.contains(".task(id: searchText)"))
        XCTAssertTrue(source.contains("250_000_000"))
    }
}
