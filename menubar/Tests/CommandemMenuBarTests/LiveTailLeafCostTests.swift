import AppKit
import XCTest
@testable import CommandemMenuBar

/// Diagnostic delivery control. No timing/improvement is inferred from this pass.
@MainActor
final class LiveTailLeafCostTests: XCTestCase {
    func testNativeWriterReasonsAcrossEightyDeliveredFlushes() throws {
        let oldNote = HarnessLookSwitch.note, oldThink = HarnessLookSwitch.think
        let oldMemo = TranscriptDoc.stepLinesMemoEnabled
        let oldForced = TranscriptFragmentHost.fullWritesForTesting
        let oldDiagnostic = TranscriptFragmentHost.diagnoseWritesForTesting
        defer {
            HarnessLookSwitch.note = oldNote; HarnessLookSwitch.think = oldThink
            TranscriptDoc.stepLinesMemoEnabled = oldMemo
            TranscriptFragmentHost.fullWritesForTesting = oldForced
            TranscriptFragmentHost.diagnoseWritesForTesting = oldDiagnostic
        }
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped
        TranscriptDoc.stepLinesMemoEnabled = true
        TranscriptFragmentHost.fullWritesForTesting = false
        TranscriptFragmentHost.diagnoseWritesForTesting = true
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = true
        let settled = (0..<300).map { index in
            CommandemChat.ChatMessage(role: "thinking", text: "Step \(index): "
                + String(repeating: "reading the reading window, the seal and the eviction order. ", count: 8))
        }
        let view = TranscriptFragmentHost.makeTextView()
        view.frame = NSRect(x: 0, y: 0, width: 700, height: 600)
        let storage = try XCTUnwrap(view.textStorage)
        var thought = "", expected = NSAttributedString(), writes: [TranscriptFragmentHost.Write] = []
        var reasons: [String: Int] = [:], samples: [String: String] = [:]
        for index in 0..<80 {
            thought += "Flush \(index): checking the next row of the page against the budget. "
            if index % 9 == 8 { thought += "\n" }
            let rows = StreamingTail.timelineRun(settled: settled, thinking: thought, provider: "claude")
            _ = TranscriptFragmentHost.key(rows, style: style, expanded: [], expandedRuns: [])
            expected = TranscriptFragmentHost.hosted(TranscriptFragmentHost.fragment(rows, style: style,
                expanded: [], expandedRuns: [])).text
            let write = TranscriptFragmentHost.write(expected, to: storage)
            writes.append(write)
            let detail = TranscriptFragmentHost.lastWriteDiagnosticForTesting
            let category = detail.split(separator: " ").first.map(String.init) ?? "missing"
            reasons[category, default: 0] += 1
            if samples[category] == nil { samples[category] = "flush=\(index) \(detail)" }
            _ = TranscriptFragmentHost.height(view, width: 700, trail: 0, bottomRoom: 5)
        }
        XCTAssertEqual(writes.count, 80)
        XCTAssertEqual(storage.string, expected.string)
        XCTAssertTrue(storage.string.contains("Flush 79"))
        print("TAIL_WRITE_DIAGNOSTIC delivered=\(writes.count) reasons=\(reasons)")
        for key in samples.keys.sorted() { print("TAIL_WRITE_DIAGNOSTIC \(samples[key]!)") }
    }
}
