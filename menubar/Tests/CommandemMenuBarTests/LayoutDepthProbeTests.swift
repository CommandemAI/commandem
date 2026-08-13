import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The layout-cost PROBE for the depth class (phase 146).
///
/// The wedge this campaign closes is pure LAYOUT: views=none samples, main
/// wedged in nested StackLayout sizeThatFits re-proposal over the painted
/// transcript window. Body-eval censuses cannot see it (no bodies run), and a
/// 3s `sample` of a PASSING soak measures healthy streaming churn, not the
/// mount pass -- both were tried and both failed to discriminate the phase-146
/// row flattening. This probe measures the thing itself: wall-clock for
/// NSHostingView to lay out a field-shaped window of heavy markdown rows
/// (list + table + code, the soak's seed shape) top to bottom, the exact work
/// a project switch or a heavy resume forces.
///
/// It prints the numbers (layout-probe lines) for A/B use between builds; the
/// assertion is deliberately loose (an order-of-magnitude tripwire, not a
/// benchmark) so machine variance can never flake CI-less local runs.
@MainActor
final class LayoutDepthProbeTests: XCTestCase {

    /// FIELD-WEIGHTED corpus (re-weighted 2026-08-12 after the 16:46Z field
    /// wedge on the flattened build): the owner's wedging transcript is a
    /// 270MB resumed session whose assistant replies are dominated by FENCED
    /// CODE BLOCKS and TABLES -- an AI coding assistant's output -- exactly
    /// the two block types the phase-146 merge left structural. The earlier
    /// corpus (one small table + 4-line code block per row, lots of prose)
    /// under-represented that content, the recurring harness lesson. Rows
    /// now carry a real-sized code block (~20 lines) every time and a wider
    /// table two rows out of three, with prose the garnish, not the meal.
    private func heavyBody(_ i: Int) -> String {
        var out = "Applied the change for pass \(i); the diff:\n\n"
        out += "```swift\n"
        for j in 0..<20 {
            out += "    let value\(j) = compute(input: \(i), row: \(j)) // updates the \(j)th binding\n"
        }
        out += "```\n\n"
        if i % 3 != 0 {
            out += """
            | file | symbol | change | cost | risk |
            | --- | --- | --- | --- | --- |
            | ChatTranscriptViews.swift | ChatMessageRow.bubbleRow | overlay footer | -15 nodes | low |
            | MarkdownText.swift | mergeSegments | one Text per run | -3 levels | medium |
            | MarkdownText.swift | TableGridLayout | height memo | -1 measure | low |
            | CommandemDiff.swift | DiffText.colorize | one Text | -N rows | shipped |
            | RoadmapView.swift | PhaseTitleField | 280-char slice | bounded | shipped |

            """
        }
        out += "Then the verification run:\n\n```\n$ swift test --filter Probe\nExecuted 1 test, with 0 failures\n```\n"
        return out
    }

    private func messages(_ n: Int) -> [CommandemChat.ChatMessage] {
        (0..<n).map { i in
            i % 2 == 0
                ? CommandemChat.ChatMessage(role: "user",
                                          text: "probe seed \(i): walk me through the change")
                : CommandemChat.ChatMessage(role: "assistant", text: heavyBody(i))
        }
    }

    /// Per-SHAPE timing: lay out a window of rows that are ONLY one block
    /// type, so the next depth lever is named by measurement instead of
    /// stack-reading. Prints one line per shape.
    func testPerShapeLayoutCost() throws {
        let shapes: [(String, (Int) -> String)] = [
            ("code", { i in
                "```swift\n" + (0..<20).map { "    let v\($0) = f(\(i), \($0))" }.joined(separator: "\n") + "\n```"
            }),
            ("table", { i in
                "| file | symbol | change | cost | risk |\n| --- | --- | --- | --- | --- |\n"
                    + (0..<6).map { "| file\($0).swift | sym\(i)_\($0) | change \($0) | -\($0) | low |" }.joined(separator: "\n")
            }),
            ("list", { i in
                (0..<10).map { "- **item \($0)** of pass \(i) with enough words to wrap once in the pane" }.joined(separator: "\n")
            }),
            ("prose", { i in
                "Pass \(i): a paragraph of plain prose long enough to wrap several times in the pane so the text layout itself is exercised rather than only the container chain around it."
            }),
        ]
        let actions = ChatMessageRowTests.actions(tag: "shape")
        for (name, body) in shapes {
            let msgs = (0..<12).map { i in
                CommandemChat.ChatMessage(role: "assistant", text: body(i))
            }
            let root = VStack(alignment: .leading, spacing: 10) {
                ForEach(msgs, id: \.id) { m in
                    ChatMessageRow(message: m,
                                   bubbleColorName: "Blue",
                                   fontDesignName: "System",
                                   fontSizeName: "100",
                                   busy: false,
                                   toolExpanded: false,
                                   userIndex: nil,
                                   canRegenerate: false,
                                   actions: actions)
                        .equatable()
                }
            }
            .frame(width: 700)
            let hosting = NSHostingView(rootView: root)
            hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 4000)
            let window = NSWindow(contentRect: hosting.frame,
                                  styleMask: [.borderless],
                                  backing: .buffered, defer: false)
            window.contentView = hosting
            let t0 = Date()
            hosting.layoutSubtreeIfNeeded()
            let cold = Date().timeIntervalSince(t0)
            var relayouts: [TimeInterval] = []
            for w in [640, 700, 660] {
                hosting.frame = NSRect(x: 0, y: 0, width: CGFloat(w), height: 4000)
                let t = Date()
                hosting.layoutSubtreeIfNeeded()
                relayouts.append(Date().timeIntervalSince(t))
            }
            let ms = { (t: TimeInterval) in Int((t * 1000).rounded()) }
            print("layout-probe-shape: 12x \(name) cold=\(ms(cold))ms relayout=\(relayouts.map(ms))ms")
        }
    }

    /// The MOUNT-PASS A/B for the TextKit settled surface: the same 24-row
    /// field-weighted window laid out (a) all-SwiftUI rows (the pre-doc
    /// architecture) vs (b) the shipped split -- TranscriptDoc for the
    /// settled 18 + SwiftUI rows for the live 6. The wedge class fires on
    /// exactly this pass (2026-08-13 04:23/04:25 auto-restart loop), so this
    /// is the number that has to move.
    func testSettledDocMountCost() throws {
        let msgs = messages(24)
        let split = ChatTranscriptView.settledSplit(msgs) // 24 - liveTail
        let actions = ChatMessageRowTests.actions(tag: "docprobe")
        let docRoot = VStack(alignment: .leading, spacing: 10) {
            TranscriptDocView(messages: Array(msgs.prefix(split)),
                              fontSizeName: "100",
                              fontDesignName: "System",
                              newMarker: nil)
            ForEach(Array(msgs.suffix(from: split)), id: \.id) { m in
                ChatMessageRow(message: m,
                               bubbleColorName: "Blue",
                               fontDesignName: "System",
                               fontSizeName: "100",
                               busy: false,
                               toolExpanded: false,
                               userIndex: nil,
                               canRegenerate: false,
                               actions: actions)
                    .equatable()
            }
        }
        .frame(width: 700)
        let hosting = NSHostingView(rootView: docRoot)
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 4000)
        let window = NSWindow(contentRect: hosting.frame,
                              styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        let t0 = Date()
        hosting.layoutSubtreeIfNeeded()
        let cold = Date().timeIntervalSince(t0)
        var relayouts: [TimeInterval] = []
        for w in [640, 700, 660] {
            hosting.frame = NSRect(x: 0, y: 0, width: CGFloat(w), height: 4000)
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            relayouts.append(Date().timeIntervalSince(t))
        }
        let ms = { (t: TimeInterval) in Int((t * 1000).rounded()) }
        print("layout-probe-doc: 24 heavy rows (doc \(split) + rows \(24 - split)) "
              + "cold=\(ms(cold))ms relayout=\(relayouts.map(ms))ms")
        for t in relayouts {
            XCTAssertLessThan(t, 5.0, "the settled-doc split must not re-introduce the wedge")
        }
    }

    func testHeavyWindowLayoutPassCost() throws {
        let msgs = messages(24)
        let actions = ChatMessageRowTests.actions(tag: "probe")
        // A plain VStack on purpose: every row participates in one layout
        // pass, the "whole painted window" cost a scroll-to-bottom forces.
        let root = VStack(alignment: .leading, spacing: 10) {
            ForEach(msgs, id: \.id) { m in
                ChatMessageRow(message: m,
                               bubbleColorName: "Blue",
                               fontDesignName: "System",
                               fontSizeName: "100",
                               busy: false,
                               toolExpanded: false,
                               userIndex: nil,
                               canRegenerate: false,
                               actions: actions)
                    .equatable()
            }
        }
        .frame(width: 700)

        let hosting = NSHostingView(rootView: root)
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 4000)
        let window = NSWindow(contentRect: hosting.frame,
                              styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting

        // Pass 1: build + cache-cold markdown parse + layout.
        let t0 = Date()
        hosting.layoutSubtreeIfNeeded()
        let cold = Date().timeIntervalSince(t0)

        // Re-layout passes at a new width: the re-proposal cost the wedge
        // multiplies. Caches are warm; only layout runs.
        var relayouts: [TimeInterval] = []
        for w in [640, 700, 660] {
            hosting.frame = NSRect(x: 0, y: 0, width: CGFloat(w), height: 4000)
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            relayouts.append(Date().timeIntervalSince(t))
        }
        let ms = { (t: TimeInterval) in Int((t * 1000).rounded()) }
        print("layout-probe: 24 heavy rows cold=\(ms(cold))ms "
              + "relayout=\(relayouts.map(ms))ms")

        // Tripwire, not benchmark: a single window of two dozen heavy rows
        // re-laying out in whole seconds is the freeze class itself.
        for t in relayouts {
            XCTAssertLessThan(t, 5.0, "a re-layout pass took \(ms(t))ms; the depth class is back")
        }
    }
}

/// The SEND-path probe (field wedge 22, 2026-08-13 11:19Z): a send slides
/// the budget window and clears the New marker, so the settled document's
/// key flips and the representable rebuilds + re-lays the WHOLE document
/// inside the send transaction. Measures that reassembly cost at the
/// clamped scale and at the show-all-history scale.
@MainActor
final class SendPathDocProbeTests: XCTestCase {
    private func heavy(_ i: Int) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: i % 2 == 0 ? "user" : "assistant", text: i % 2 == 0
            ? "probe seed \(i): keep going"
            : """
            Pass \(i) findings:

            - **cause** re-proposal down the tree
            - **fix** collapse containers

            | file | change | risk |
            | --- | --- | --- |
            | A.swift | flatten | low |
            | B.swift | memo | low |

            ```swift
            let x = compute(\(i))
            ```
            """)
    }

    func testSendReassemblyCost() throws {
        for scale in [48, 400] {
            var msgs = (0..<scale).map { heavy($0) }
            let settled = Array(msgs.prefix(scale - 6))
            let marker = msgs[scale / 2].timestamp
            var view = TranscriptDocView(messages: settled,
                                         fontSizeName: "100", fontDesignName: "System",
                                         newMarker: marker)
            let hosting = NSHostingView(rootView: AnyView(view.frame(width: 700)))
            hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 6000)
            let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                                  backing: .buffered, defer: false)
            window.contentView = hosting
            let t0 = Date()
            hosting.layoutSubtreeIfNeeded()
            let mount = Date().timeIntervalSince(t0)

            // The send: window slides one, two new messages settle, marker clears.
            msgs.append(heavy(scale)); msgs.append(heavy(scale + 1))
            let slid = Array(msgs.dropFirst(3).prefix(scale - 5))
            view = TranscriptDocView(messages: slid,
                                     fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil)
            let t1 = Date()
            hosting.rootView = AnyView(view.frame(width: 700))
            hosting.layoutSubtreeIfNeeded()
            let send = Date().timeIntervalSince(t1)
            let ms = { (t: TimeInterval) in Int((t * 1000).rounded()) }
            print("layout-probe-send: scale=\(scale) mount=\(ms(mount))ms sendReassembly=\(ms(send))ms")
        }
    }
}

/// The NEXT INSTRUMENT for the send-path wedge (field 22), after rate-based
/// gating was shown unaffordable (1/10 base rate; a defensible A/B needs
/// ~29 clean runs per arm). Deterministic instead: the send re-arms follow
/// mode, after which every throttled follow-scroll pass forces a synchronous
/// layout of the transcript content while the streaming bubble grows. This
/// measures that PER-PASS cost at the real composition (settled doc + heavy
/// SwiftUI tail rows + growing stream text) for tail sizes 6 and 3 -- the
/// staged candidate A -- so the choice rides a deterministic delta plus the
/// owner's field log, not an unaffordable rate test.
@MainActor
final class FollowScrollPassProbeTests: XCTestCase {
    private func heavy(_ i: Int) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: i % 2 == 0 ? "user" : "assistant", text: i % 2 == 0
            ? "seed \(i): keep going"
            : """
            Pass \(i):

            - **cause** re-proposal
            - **fix** collapse

            | file | change | risk |
            | --- | --- | --- |
            | A.swift | flatten | low |
            | B.swift | memo | low |

            ```swift
            let x = compute(\(i))
            ```
            """)
    }

    struct Fixture: View {
        let settled: [CommandemChat.ChatMessage]
        let tail: [CommandemChat.ChatMessage]
        let streaming: String
        let actions: ChatRowActions
        var body: some View {
            VStack(alignment: .leading, spacing: 10) {
                TranscriptDocView(messages: settled, fontSizeName: "100",
                                  fontDesignName: "System", newMarker: nil)
                ForEach(tail, id: \.id) { m in
                    ChatMessageRow(message: m, bubbleColorName: "Blue",
                                   fontDesignName: "System", fontSizeName: "100",
                                   busy: true, toolExpanded: false, userIndex: nil,
                                   canRegenerate: false, actions: actions)
                        .equatable()
                }
                ChatStreamingBubble(text: streaming, fontDesignName: "System",
                                    fontSizeName: "100")
                    .equatable()
            }
            .frame(width: 700)
        }
    }

    func testFollowScrollPassCostByTailSize() throws {
        let msgs = (0..<48).map { heavy($0) }
        let actions = ChatMessageRowTests.actions(tag: "follow")
        for tailSize in [6, 3] {
            let settled = Array(msgs.prefix(48 - tailSize))
            let tail = Array(msgs.suffix(tailSize))
            var streaming = "the reply begins"
            let hosting = NSHostingView(rootView: Fixture(
                settled: settled, tail: tail, streaming: streaming, actions: actions))
            hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 6000)
            let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                                  backing: .buffered, defer: false)
            window.contentView = hosting
            hosting.layoutSubtreeIfNeeded()
            // 12 follow passes: the stream grows, the tree re-lays -- the work
            // each throttled scrollTo forces during a live turn after a send.
            let t0 = Date()
            for p in 0..<12 {
                streaming += String(repeating: "token stream growth pass \(p) ", count: 12)
                hosting.rootView = Fixture(settled: settled, tail: tail,
                                           streaming: streaming, actions: actions)
                hosting.layoutSubtreeIfNeeded()
            }
            let total = Date().timeIntervalSince(t0)
            print("layout-probe-follow: tail=\(tailSize) 12 passes total=\(Int(total * 1000))ms perPass=\(Int(total * 1000 / 12))ms")
        }
    }
}

/// Field wedges 23/24 (2026-08-13 12:56/12:57Z), reproduced from their OWN
/// shape lines -- the first probe corpus derived from real wedge telemetry
/// instead of guessed fixtures:
///   Commandem: msgs=82 painted=60 windowCost=5431 top3=724/483/457 stream=0
///   Pathem:    msgs=80 painted=51 windowCost=9945 top3=2796/2345/792 stream=0
/// Both wedged ~5.5s with NO live stream at system loadavg 8.48. If this
/// probe prices the same compositions at tens of milliseconds on an idle
/// machine, the 5.5s is not app work -- it is a starved main thread, and
/// the fix conversation moves to saturation disclosure + scheduling.
@MainActor
final class FieldShapeProbeTests: XCTestCase {
    /// A message engineered to a target rowCost (bytes + 40*lines).
    private func costed(_ target: Int, lines: Int, role: String = "assistant") -> CommandemChat.ChatMessage {
        let bytes = max(target - 40 * lines, 8)
        let perLine = max(bytes / max(lines, 1), 1)
        let text = (0..<lines).map { _ in String(repeating: "x", count: perLine) }
            .joined(separator: "\n")
        return CommandemChat.ChatMessage(role: role, text: text)
    }

    private func shapeFixture(painted: Int, top3: [Int], windowCost: Int) -> [CommandemChat.ChatMessage] {
        var msgs: [CommandemChat.ChatMessage] = []
        let rest = painted - top3.count
        let restCost = max((windowCost - top3.reduce(0, +)) / max(rest, 1), 45)
        for i in 0..<rest {
            msgs.append(costed(restCost, lines: 1, role: i % 2 == 0 ? "user" : "assistant"))
        }
        // The heavy rows sit near (not at) the end, like a real conversation.
        for t in top3 { msgs.append(costed(t, lines: max(t / 140, 3))) }
        msgs.append(costed(60, lines: 1, role: "user"))
        return msgs
    }

    func testFieldWedgeShapesLayoutCost() throws {
        let shapes: [(String, [CommandemChat.ChatMessage])] = [
            ("commandem-2026-08-13T12:56", shapeFixture(painted: 60, top3: [724, 483, 457], windowCost: 5431)),
            ("pathem-2026-08-13T12:57", shapeFixture(painted: 51, top3: [2796, 2345, 792], windowCost: 9945)),
        ]
        let actions = ChatMessageRowTests.actions(tag: "fieldshape")
        for (name, msgs) in shapes {
            let split = ChatTranscriptView.settledSplit(msgs)
            let root = VStack(alignment: .leading, spacing: 10) {
                TranscriptDocView(messages: Array(msgs.prefix(split)),
                                  fontSizeName: "100", fontDesignName: "System",
                                  newMarker: nil)
                ForEach(Array(msgs.suffix(from: split)), id: \.id) { m in
                    ChatMessageRow(message: m, bubbleColorName: "Blue",
                                   fontDesignName: "System", fontSizeName: "100",
                                   busy: false, toolExpanded: false, userIndex: nil,
                                   canRegenerate: false, actions: actions)
                        .equatable()
                }
            }
            .frame(width: 700)
            let hosting = NSHostingView(rootView: root)
            hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 6000)
            let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                                  backing: .buffered, defer: false)
            window.contentView = hosting
            let t0 = Date()
            hosting.layoutSubtreeIfNeeded()
            let mount = Date().timeIntervalSince(t0)
            var relayouts: [TimeInterval] = []
            for w in [640, 700] {
                hosting.frame = NSRect(x: 0, y: 0, width: CGFloat(w), height: 6000)
                let t = Date()
                hosting.layoutSubtreeIfNeeded()
                relayouts.append(Date().timeIntervalSince(t))
            }
            let ms = { (t: TimeInterval) in Int((t * 1000).rounded()) }
            print("layout-probe-fieldshape: \(name) mount=\(ms(mount))ms relayout=\(relayouts.map(ms))ms")
        }
    }
}
