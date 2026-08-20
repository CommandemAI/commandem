import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// What does ONE published change cost the chat pane?
///
/// This is the probe the 2026-08-19 finding calls for, and it deliberately
/// measures something the existing ChatPaneProbe does not.
///
/// Every field freeze sample enters through GraphHost.flushTransactions ->
/// runTransaction -> Subgraph::update: a PUBLISHED state change driving a full
/// re-layout. So the freezes are tick-driven, and scrolling is merely when you
/// notice them. ChatPaneProbe measures SCROLL cost over the SwiftUI transcript
/// under a synthetic chrome of raw Pickers -- neither of which the owner runs
/// (appkitChat=1 means a TextKit document, and the real chrome already uses
/// DeferredMenu). Its numbers are true and transfer to nobody.
///
/// The question that decides the next move is therefore: when a tick lands,
/// how much layout does it cause, and does the TRANSCRIPT RENDERER change that
/// answer? If the AppKit document already makes a tick cheap, the fix is to
/// reduce what ticks invalidate. If a tick is expensive under BOTH renderers,
/// the cost is the surrounding SwiftUI layout and the AppKit chrome port is
/// justified on evidence.
@MainActor
final class TickCostProbeTests: XCTestCase {

    /// Field-shaped transcript: mostly short turns with periodic heavy
    /// markdown, the mix the soak seeds.
    private static func chat(_ n: Int) -> CommandemChat {
        let c = CommandemChat()
        c.messages = (0..<n).map { i in
            var t = "turn \(i): "
            if i % 4 == 0 {
                t += "what changed and why\n\n"
                for b in 0..<6 { t += "- bullet \(b) with a clause that wraps at a normal pane width\n" }
                t += "\n```swift\nlet x = compute(\(i))\n```\n"
            } else {
                t += "a shorter reply of the length most turns actually are."
            }
            return CommandemChat.ChatMessage(role: i % 2 == 0 ? "user" : "assistant", text: t)
        }
        return c
    }

    /// A tick, as the app experiences one: a published change lands, SwiftUI
    /// runs a transaction, and the host re-lays-out. Measured as the layout
    /// time attributable to the change, which is what a wedge is made of.
    private func tickPass<V: View>(_ make: @escaping (Int) -> V, ticks: Int) -> TimeInterval {
        let hosting = NSHostingView(rootView: AnyView(make(0)))
        hosting.frame = NSRect(x: 0, y: 0, width: 760, height: 560)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()

        var total: TimeInterval = 0
        for i in 1...ticks {
            // Re-assigning rootView is the closest honest analogue of a
            // published change reaching this subtree: SwiftUI diffs and
            // re-lays-out, which is exactly the transaction the field samples
            // enter through.
            hosting.rootView = AnyView(make(i))
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            total += Date().timeIntervalSince(t)
        }
        return total
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    /// THE DECIDING MEASUREMENT. Same tick load, three compositions:
    /// the AppKit document alone, the SwiftUI transcript alone, and the
    /// document under the real chrome shape.
    func testWhatATickCostsUnderEachRenderer() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the tick-cost probe")
        let c = Self.chat(120)
        let ticks = 40

        // Interleaved reps, per the rule this session already paid to learn:
        // a sequential A-then-B split lets machine drift land on the arm
        // boundary.
        var doc: [TimeInterval] = [], swiftui: [TimeInterval] = [], docChrome: [TimeInterval] = []
        for _ in 0..<3 {
            doc.append(tickPass({ i in
                AppKitTranscriptView(messages: c.messages, fontSizeName: "100",
                                     fontDesignName: "System", newMarker: nil,
                                     windowBase: c.messages.count,
                                     bubbleColorName: "Blue")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .opacity(i % 2 == 0 ? 1.0 : 0.999)   // force a real diff per tick
            }, ticks: ticks))

            swiftui.append(tickPass({ i in
                ChatTranscriptView(project: "tick-probe", chat: c,
                                   bubbleColorName: "Blue", fontDesignName: "System",
                                   fontSizeName: "100", showAllHistory: true,
                                   expandedTools: [], findScrollTarget: nil,
                                   isResume: false, onShowAllHistory: {},
                                   actions: ChatMessageRowTests.actions(tag: "tickprobe"))
                    .opacity(i % 2 == 0 ? 1.0 : 0.999)
            }, ticks: ticks))

            docChrome.append(tickPass({ i in
                VStack(spacing: 0) {
                    AppKitTranscriptView(messages: c.messages, fontSizeName: "100",
                                         fontDesignName: "System", newMarker: nil,
                                         windowBase: c.messages.count,
                                         bubbleColorName: "Blue")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    Divider()
                    HStack(spacing: 8) {
                        Text("mode").font(.caption)
                        Spacer()
                        Text("\(i) tokens").font(.caption.monospacedDigit())
                        Button("Send") {}
                    }
                    .padding(8)
                }
                .opacity(i % 2 == 0 ? 1.0 : 0.999)
            }, ticks: ticks))
        }

        let d = doc.min() ?? 0, s = swiftui.min() ?? 0, dc = docChrome.min() ?? 0
        print("tick-probe: doc=\(us(d))us swiftui=\(us(s))us doc+chrome=\(us(dc))us "
              + "over \(ticks) ticks x \(c.messages.count) msgs  "
              + "swiftui/doc=\(String(format: "%.1f", d > 0 ? s / d : 0))x "
              + "chrome-tax=\(String(format: "%.1f", d > 0 ? dc / d : 0))x")

        // No pass/fail threshold on purpose: this probe exists to DECIDE
        // between two plans, not to gate a regression. Asserting a number here
        // would invent a bar nobody measured. The one real invariant is that
        // the arms ran.
        XCTAssertGreaterThan(d, 0)
        XCTAssertGreaterThan(s, 0)
    }
}
