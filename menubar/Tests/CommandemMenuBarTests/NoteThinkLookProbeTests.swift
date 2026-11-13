import AppKit
import XCTest
@testable import CommandemMenuBar

/// Matched-scroll probe for the note and thinking variants. The settled transcript is one TextKit document,
/// so this builds the REAL document (TranscriptDoc.buildWithRanges) into the real layout stack
/// (BubbleLayoutManager + TranscriptBubbleTextContainer) inside an offscreen scroll view and scrolls the same
/// distance in the same steps for every arm, arms interleaved, layout and draw timed per step.
///
/// The first version hosted AppKitTranscriptView and silently timed a 28-character text view (the document
/// never mounted); every arm "scrolled 6000px" and the knob read VALID. This version checks that the
/// document is really present (character count, used height), that every variant arm changed the text,
/// and that every arm scrolled the same distance, before any timing is trusted.
///
/// OPT-IN: COMMANDEM_PROBES=1 swift test --filter NoteThinkLookProbeTests
@MainActor
final class NoteThinkLookProbeTests: XCTestCase {
    override func tearDown() {
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped; HarnessLookSwitch.expandAllRuns = false
        super.tearDown()
    }

    private struct Arm: Hashable { let name: String; let note: NoteLookVariant; let think: ThinkLookVariant; let open: Bool }

    private func pass(_ arm: Arm, messages: [CommandemChat.ChatMessage], steps: Int, delta: CGFloat)
        -> (total: TimeInterval, moved: CGFloat, docHeight: CGFloat, chars: Int) {
        _ = NSApplication.shared
        HarnessLookSwitch.note = arm.note; HarnessLookSwitch.think = arm.think; HarnessLookSwitch.expandAllRuns = arm.open
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = true
        style.noteLook = arm.note; style.thinkLook = arm.think
        let built = TranscriptDoc.buildWithRanges(messages, style: style, newMarker: nil)

        let storage = NSTextStorage(attributedString: built.text)
        let layout = BubbleLayoutManager()
        storage.addLayoutManager(layout)
        let container = TranscriptBubbleTextContainer(size: NSSize(width: 900, height: CGFloat.greatestFiniteMagnitude))
        container.lane = style.rowLook.lane
        container.widthTracksTextView = true
        layout.addTextContainer(container)
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 900, height: 700), textContainer: container)
        tv.isEditable = false
        tv.isVerticallyResizable = true
        tv.minSize = NSSize(width: 0, height: 700)
        tv.maxSize = NSSize(width: 900, height: CGFloat.greatestFiniteMagnitude)
        tv.autoresizingMask = [.width]
        tv.drawsBackground = true
        tv.backgroundColor = NSColor(srgbRed: 0.137, green: 0.141, blue: 0.157, alpha: 1)
        tv.appearance = NSAppearance(named: .darkAqua)
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 900, height: 700))
        scroll.documentView = tv
        scroll.hasVerticalScroller = true
        let window = NSWindow(contentRect: scroll.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.setFrameOrigin(NSPoint(x: -12000, y: -12000))
        window.contentView = scroll
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        layout.ensureLayout(for: container)
        tv.sizeToFit()
        let docHeight = layout.usedRect(for: container).height
        let clip = scroll.contentView
        let maxY = max(0, docHeight - 700)
        var total: TimeInterval = 0, moved: CGFloat = 0, dir: CGFloat = 1
        for _ in 0..<steps {
            let before = clip.bounds.origin.y
            var target = before + delta * dir
            if target > maxY { target = maxY; dir = -1 } else if target < 0 { target = 0; dir = 1 }
            clip.scroll(to: NSPoint(x: 0, y: target))
            scroll.reflectScrolledClipView(clip)
            let t = Date()
            layout.ensureLayout(for: container)
            scroll.displayIfNeeded()
            tv.displayIfNeeded()
            total += Date().timeIntervalSince(t)
            moved += abs(clip.bounds.origin.y - before)
        }
        return (total, moved, docHeight, built.text.length)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    private func run(_ label: String, arms: [Arm], messages: [CommandemChat.ChatMessage]) {
        let steps = 100, delta: CGFloat = 60
        var totals: [Arm: [TimeInterval]] = [:], moved: [Arm: CGFloat] = [:], height: [Arm: CGFloat] = [:], chars: [Arm: Int] = [:]
        for _ in 0..<5 {
            for arm in arms {
                let r = pass(arm, messages: messages, steps: steps, delta: delta)
                totals[arm, default: []].append(r.total); moved[arm] = r.moved; height[arm] = r.docHeight; chars[arm] = r.chars
            }
        }
        // KNOB VALIDATION. (1) the baseline document is real and tall enough to scroll the full distance;
        // (2) every variant arm changed the document text (the treatment was delivered); (3) every arm
        // scrolled the same distance as the baseline.
        let base = arms[0]
        var valid = (chars[base] ?? 0) > 2000 && (height[base] ?? 0) > 700 + CGFloat(steps) * delta * 0.1
            && (moved[base] ?? 0) > CGFloat(steps) * delta * 0.5
        for arm in arms {
            let ratio = (moved[arm] ?? 0) / max(1, moved[base] ?? 1)
            if arm != base, chars[arm] == chars[base] { valid = false; print("\(label): \(arm.name) text identical to baseline: variant NOT delivered") }
            if ratio < 0.9 || ratio > 1.1 { valid = false }
            print("\(label): \(arm.name) chars=\(chars[arm] ?? 0) docHeight=\(Int(height[arm] ?? 0))px scrolled=\(Int(moved[arm] ?? 0))px match=\(String(format: "%.2f", ratio))")
        }
        print("\(label): knob \(valid ? "VALID" : "INVALID (do not trust timing)")")
        let baseMed = totals[base]!.sorted()[2]
        for arm in arms {
            let s = totals[arm]!.sorted()
            print("\(label): \(arm.name) layout+draw median=\(us(s[2]))us reps=\(s.map(us)) vs-today=\(Int(((s[2] - baseMed) / baseMed * 100).rounded()))%")
        }
        XCTAssertTrue(valid, "\(label): the probe instrument must validate before its timings mean anything")
    }

    func testNoteAndThinkingVariantsMatchedScroll() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1", "set COMMANDEM_PROBES=1")
        let msgs = (0..<8).flatMap { _ in Snapshot.noteLookFixture() }
        run("notelook", arms: [
            Arm(name: "today", note: .today, think: .today, open: false),
            Arm(name: "N1 message", note: .message, think: .today, open: false),
            Arm(name: "N2 card", note: .card, think: .today, open: false),
            Arm(name: "N3 dispatch", note: .dispatch, think: .today, open: false),
            Arm(name: "SHIPPED note (rounded Dispatch)", note: .shipped, think: .today, open: false),
            Arm(name: "SHIPPED thinking (T2 closed)", note: .today, think: .shipped, open: false),
            Arm(name: "SHIPPED thinking (T2 open)", note: .today, think: .shipped, open: true),
        ], messages: msgs)
    }

    /// Three restored turns with saved steps and saved reasoning, collapsed versus expanded inline, padded
    /// with identical plain history so every arm can scroll the same distance.
    func testThreeExpandedSavedTurnsMatchedScroll() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1", "set COMMANDEM_PROBES=1")
        let msgs = (0..<3).flatMap { _ in Snapshot.savedActivityFixture(secondTurn: false) }
            + (0..<6).flatMap { _ in Snapshot.chatLookFixture() }
        run("savedlook", arms: [
            Arm(name: "today (summary lines; window)", note: .today, think: .today, open: false),
            Arm(name: "SHIPPED collapsed (summary lines)", note: .today, think: .shipped, open: false),
            Arm(name: "SHIPPED 3 turns expanded in place", note: .today, think: .shipped, open: true),
        ], messages: msgs)
    }
}
