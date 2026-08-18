import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// CHAT live-tail sweep: how much of the tail must become document?
///
/// FIELD EVIDENCE (2026-08-18T22:36:45Z, build 1204, NINE SECONDS after
/// launch): `STALL 1.1s` then `HANG 5.5s` at `pane=detail:Chat`, `views=none`,
/// `ourTotal=0ms`, `windowCost=10911` (inside the 12k budget), `stream=0ch`
/// (idle). The auto-sample is the campaign's signature and nothing else: 942
/// `explicitAlignment` frames, ~150 `StackLayout.placeChildren`, and only EIGHT
/// CoreText frames -- so it is alignment recursion over an already-built tree,
/// not typesetting. Self-time sits in AttributeGraph plus Swift generic
/// METADATA instantiation, which is the cost of the view tree's generic DEPTH.
///
/// Crucially it is a MOUNT wedge, not a scroll wedge, so the three conversions
/// of 2026-08-18 (roadmap, log, History) do not address it: the chat pane is
/// only HALF converted -- settled history is one TextKit document, but the last
/// `liveTailCount` (6) messages are still composed SwiftUI rows inside the same
/// scrolled region, plus the composer and chrome.
///
/// `liveTailCount`'s own comment says the knob exists to answer "how much of
/// the tail must convert BEFORE the conversion is built". This is that
/// measurement, on the REAL `ChatTranscriptView` (not a reproduction), at the
/// field's shape, sweeping 6 -> 3 -> 1 -> 0 with fresh hosts per arm.
///
/// The affordance cost is per-row and real (action bar, approval card, tool
/// expanders live on those rows), so the number here is what decides whether
/// any of it is worth paying.
@MainActor
final class ChatTailProbeTests: XCTestCase {

    /// The field shape this reproduces: 32 painted messages, windowCost 10911,
    /// the three heaviest ~1.8k chars of markdown (list + table + code, which
    /// is what MarkdownText expands into nested containers).
    private static func fieldChat() -> CommandemChat {
        let chat = CommandemChat()
        var msgs: [CommandemChat.ChatMessage] = []
        for i in 0..<32 {
            let heavy = i % 4 == 0
            var text = "turn \(i): "
            if heavy {
                text += "here is what changed and why it matters\n\n"
                for b in 0..<8 { text += "- bullet \(b) with a clause that wraps at a normal pane width\n" }
                text += "\n| col | value |\n| --- | --- |\n"
                for r in 0..<6 { text += "| row \(r) | \(r * 37) |\n" }
                text += "\n```swift\n"
                for l in 0..<12 { text += "    let step\(l) = compute(\(l))  // \(l)\n" }
                text += "```\n"
            } else {
                text += "a shorter reply of the length most turns actually are."
            }
            msgs.append(CommandemChat.ChatMessage(role: i % 2 == 0 ? "user" : "assistant",
                                                  text: text))
        }
        chat.messages = msgs
        return chat
    }

    /// One MOUNT: build the host, lay it out, time only the layout pass. Fresh
    /// host per rep, because the wedge fires on the mount pass.
    private func mountPass(tail: Int, chat: CommandemChat) -> TimeInterval {
        ChatTranscriptView.liveTailCount = tail
        let view = ChatTranscriptView(project: "tail-probe", chat: chat,
                                      bubbleColorName: "Blue", fontDesignName: "System",
                                      fontSizeName: "100", showAllHistory: false,
                                      expandedTools: [], findScrollTarget: nil,
                                      isResume: true, onShowAllHistory: {},
                                      actions: ChatMessageRowTests.actions(tag: "tail"))
        let hosting = NSHostingView(rootView: AnyView(view))
        hosting.frame = NSRect(x: 0, y: 0, width: 760, height: 700)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        let t = Date()
        hosting.layoutSubtreeIfNeeded()
        return Date().timeIntervalSince(t)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testLiveTailSweepOnMount() {
        let restore = ChatTranscriptView.liveTailCount
        defer { ChatTranscriptView.liveTailCount = restore }
        let chat = Self.fieldChat()
        let arms = [6, 3, 1, 0]
        var reps: [Int: [TimeInterval]] = [:]
        // Interleaved, so machine drift hits every arm rather than one.
        for _ in 0..<5 {
            for tail in arms { reps[tail, default: []].append(mountPass(tail: tail, chat: chat)) }
        }
        // KNOB VALIDATION FIRST, before any timing is read: the split must
        // actually move, or the sweep measured nothing (the failure mode two
        // earlier sweeps in this campaign died of).
        let displayed = Array(chat.messages.suffix(ChatTranscriptView.visibleCount(chat.messages)))
        var splits: [Int: Int] = [:]
        for tail in arms {
            ChatTranscriptView.liveTailCount = tail
            splits[tail] = displayed.count - ChatTranscriptView.settledSplit(displayed)
        }
        let valid = splits[6] == 6 && splits[0] == 0 && splits[1] == 1
        print("chat-tail-probe: painted=\(displayed.count) rows-per-arm="
              + arms.map { "\($0):\(splits[$0] ?? -1)" }.joined(separator: " ")
              + " -> knob \(valid ? "VALID" : "INVALID")")

        var medians: [Int: Int] = [:]
        for tail in arms {
            let s = reps[tail]!.sorted()
            medians[tail] = us(s[s.count / 2])
            print("chat-tail-probe: tail=\(tail) mount layout median=\(us(s[s.count / 2]))us reps=\(s.map(us))")
        }
        if valid, let base = medians[6], base > 0 {
            for tail in arms where tail != 6 {
                let m = medians[tail]!
                print("chat-tail-probe: tail=\(tail) vs tail=6 -> "
                      + "\(Int((Double(base - m) / Double(base) * 100).rounded()))% cheaper, "
                      + String(format: "%.2fx", Double(base) / Double(max(1, m))))
            }
        }
        XCTAssertLessThan(reps[6]!.min()!, 30.0, "mount pass ran away")
    }
}
