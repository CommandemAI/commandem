import AppKit
import XCTest
@testable import CommandemMenuBar

/// Probe for the live tail's token-rate leaf (StreamingTail's document-built Timeline): what ONE thinking
/// flush costs, before and after the 2026-11-13 bound (cheap key, memoised settled steps, incremental write).
///
/// The scroll probe (NoteThinkLookProbeTests) measures the settled document builder; it never ran this leaf.
/// Here the real functions the leaf calls per flush run against a real text view in an offscreen window:
/// key, then (when the key moved) build, host, write, then layout and draw. The "before" arm is the code the
/// re-audit read: a key that hashes every row's full text, a scan of every drawn step, a full storage rewrite.
///
/// VALIDITY (checked before any timing is trusted): both arms end on the same text; the text is a real
/// timeline; the "after" arm wrote incrementally and the "before" arm never did; the "before" arm scanned
/// more steps. Arms are interleaved, n is at least 20, and the machine's load average is printed with the
/// medians because this lane cannot guarantee a quiet machine.
///
/// OPT-IN: COMMANDEM_PROBES=1 swift test --filter LiveTailLeafProbeTests
@MainActor
final class LiveTailLeafProbeTests: XCTestCase {
    override func tearDown() {
        TranscriptFragmentHost.fullWritesForTesting = false
        TranscriptDoc.stepLinesMemoEnabled = true
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped
        super.tearDown()
    }

    private struct Pass {
        var total: TimeInterval = 0
        var writes: [TranscriptFragmentHost.Write] = []
        var scans = 0
        var final = ""
        var delivered = 0
        var keySkipped = 0
    }

    /// The key as it was at 32651e43d: the document key plus the FULL text of every row.
    private func legacyKey(_ messages: [CommandemChat.ChatMessage], style: TranscriptDoc.Style,
                           expanded: Set<UUID>, expandedRuns: Set<UUID>) -> Int {
        var h = Hasher()
        h.combine(TranscriptDoc.docKey(messages, style: style, newMarker: nil))
        for m in messages { h.combine(m.text); h.combine(m.toolInput) }
        h.combine(expanded); h.combine(expandedRuns)
        return h.finalize()
    }

    private func pass(before: Bool, settled: [CommandemChat.ChatMessage], thoughts: [String], open: Bool) -> Pass {
        _ = NSApplication.shared
        TranscriptFragmentHost.fullWritesForTesting = before
            || ProcessInfo.processInfo.environment["COMMANDEM_LIVE_TAIL_FORCE_FULL"] == "1"
        TranscriptDoc.stepLinesMemoEnabled = !before
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = true
        let tv = TranscriptFragmentHost.makeTextView()
        (tv.layoutManager as? BubbleLayoutManager)?.bubbleVerticalPad = 5
        (tv.textContainer as? TranscriptBubbleTextContainer)?.lane = style.rowLook.lane
        tv.frame = NSRect(x: 0, y: 0, width: 700, height: 600)
        tv.appearance = NSAppearance(named: .darkAqua)
        let window = NSWindow(contentRect: tv.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.setFrameOrigin(NSPoint(x: -12000, y: -12000))
        window.contentView = tv
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        let storage = tv.textStorage!
        let runs: Set<UUID> = open ? [settled[0].id] : []
        var out = Pass()
        var lastKey = 0
        let scansBefore = TranscriptDoc.stepScansForTesting
        for thought in thoughts {
            let rows = StreamingTail.timelineRun(settled: settled, thinking: thought, provider: "claude")
            let t = Date()
            let key = before ? legacyKey(rows, style: style, expanded: [], expandedRuns: runs)
                : TranscriptFragmentHost.key(rows, style: style, expanded: [], expandedRuns: runs)
            if key != lastKey {
                lastKey = key
                let built = before ? TranscriptDoc.buildWithRanges(rows, style: style, newMarker: nil,
                    policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: runs)).text
                    : TranscriptFragmentHost.fragment(rows, style: style, expanded: [], expandedRuns: runs)
                let ready = TranscriptFragmentHost.hosted(built)
                tv.textContainerInset = .zero
                out.writes.append(TranscriptFragmentHost.write(ready.text, to: storage))
            } else {
                out.keySkipped += 1
            }
            out.delivered += 1
            _ = TranscriptFragmentHost.height(tv, width: 700, trail: 0, bottomRoom: 5)
            tv.displayIfNeeded()
            out.total += Date().timeIntervalSince(t)
        }
        out.scans = TranscriptDoc.stepScansForTesting - scansBefore
        out.final = storage.string
        return out
    }

    private func median(_ xs: [Double]) -> Double {
        let s = xs.sorted()
        return s.count.isMultiple(of: 2) ? (s[s.count / 2 - 1] + s[s.count / 2]) / 2 : s[s.count / 2]
    }

    private func loadAverage() -> String {
        var load = [Double](repeating: 0, count: 3)
        getloadavg(&load, 3)
        return load.map { String(format: "%.1f", $0) }.joined(separator: " ")
    }

    private func run(_ label: String, settledCount: Int, open: Bool, duplicateInputs: Bool = false) {
        // Settled steps the size of a real reasoning summary (about 500 characters), and one thought that
        // grows by a phrase per flush, the way a coalesced thinking flush delivers it.
        let settled = (0..<settledCount).map { i -> CommandemChat.ChatMessage in
            CommandemChat.ChatMessage(role: "thinking", text: "Step \(i): "
                + String(repeating: "reading the reading window, the seal and the eviction order. ", count: 8))
        }
        var thoughts: [String] = []
        var thought = ""
        for i in 0..<80 {
            thought += "Flush \(i): checking the next row of the page against the budget. "
            if i % 9 == 8 { thought += "\n" }
            thoughts.append(thought)
            if duplicateInputs { thoughts.append(thought) }
        }
        // Explicit sample mode validates design before n24; timing claims require the default n24.
        let sample = ProcessInfo.processInfo.environment["COMMANDEM_LIVE_TAIL_SAMPLE"] == "1"
        let reps = sample ? 1 : 24
        var per: [Bool: [Double]] = [true: [], false: []]
        var last: [Bool: Pass] = [:]
        let loadStart = loadAverage()
        for _ in 0..<reps {
            for before in [true, false] {
                let p = pass(before: before, settled: settled, thoughts: thoughts, open: open)
                per[before]!.append(p.total / Double(thoughts.count) * 1_000_000)
                last[before] = p
            }
        }
        let b = last[true]!, a = last[false]!
        // VALIDITY.
        let sameText = a.final == b.final
        let realTimeline = a.final.contains("Thinking") && a.final.contains("Flush 79") && a.final.count > 200
        let incremental = a.writes.filter { if case .tail = $0 { return true } else { return false } }.count
        let unchanged = a.writes.filter { $0 == .unchanged }.count
        let afterFull = a.writes.filter { $0 == .full }.count
        let beforeFull = b.writes.allSatisfy { $0 == .full }
        let expectedSkipped = duplicateInputs ? 80 : 0
        let valid = sameText && realTimeline && incremental > 0 && afterFull == 1 && beforeFull
            && a.delivered == thoughts.count && b.delivered == thoughts.count
            && a.keySkipped == expectedSkipped && b.keySkipped == expectedSkipped
            && incremental + unchanged + afterFull + a.keySkipped == thoughts.count
            && b.writes.count + b.keySkipped == thoughts.count && b.scans > a.scans
        print("\(label): text chars=\(a.final.count) sameText=\(sameText) delivered=\(a.delivered)/\(thoughts.count) "
            + "after: tail=\(incremental) unchanged=\(unchanged) full=\(afterFull) keySkipped=\(a.keySkipped) scans=\(a.scans); "
            + "before: full=\(b.writes.count) keySkipped=\(b.keySkipped) scans=\(b.scans)")
        print("\(label): knob \(valid ? "VALID" : "INVALID (do not trust timing)")")
        let mb = median(per[true]!), ma = median(per[false]!)
        func spread(_ xs: [Double]) -> String {
            let s = xs.sorted()
            return "min=\(Int(s.first!)) p25=\(Int(s[s.count / 4])) p75=\(Int(s[s.count * 3 / 4])) max=\(Int(s.last!))"
        }
        print("\(label): per-flush key+build+write+layout+draw, n=\(reps) interleaved reps of \(thoughts.count) flushes, "
            + "load average start \(loadStart) end \(loadAverage()) (NOT a quiet machine unless these are low)")
        print("\(label): BEFORE median=\(Int(mb))us \(spread(per[true]!))")
        print("\(label): AFTER  median=\(Int(ma))us \(spread(per[false]!)) change=\(Int(((ma - mb) / mb * 100).rounded()))%")
        XCTAssertTrue(valid, "\(label): the probe instrument must validate before its timings mean anything")
    }

    func testThinkingFlushOnAClosedRun() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1", "set COMMANDEM_PROBES=1")
        run("tailleaf closed run of 40", settledCount: 40, open: false)
        run("tailleaf closed run with delivered no-ops", settledCount: 40, open: false, duplicateInputs: true)
    }

    func testThinkingFlushOnAnOpenRun() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1", "set COMMANDEM_PROBES=1")
        run("tailleaf open run of 40", settledCount: 40, open: true)
    }

    func testThinkingFlushOnALongRun() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1", "set COMMANDEM_PROBES=1")
        run("tailleaf closed run of 300", settledCount: 300, open: false)
    }
}
