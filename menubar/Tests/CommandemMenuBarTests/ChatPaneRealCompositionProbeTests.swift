import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Phase 18's FIRST task: measure the owner's REAL composition before porting
/// anything. The existing ChatPaneProbe hosts the SWIFTUI transcript under a
/// SYNTHETIC chrome (three bare Pickers + a Menu), which transfers to nobody:
/// the owner runs appkitChat=1, i.e. the TextKit DOCUMENT transcript, under
/// the REAL composer clusters (ComposerCommandMenu + ComposerControlsCluster,
/// both Equatable child structs holding the app's actual Menus).
///
/// Two workloads, because the phase names two candidate mechanisms:
///   - SCROLL: does the chrome tax the transcript's scroll layout at all
///     once the transcript is a document? (The 229x conversion may already
///     have removed the re-proposal chain the synthetic probe measured.)
///   - TICK: the open question that may make the port unnecessary -- the
///     field samples enter via GraphHost.flushTransactions, i.e. a PUBLISHED
///     change drives the re-layout. Appending a message (what a stream flush
///     does) and timing the layout under each chrome arm measures what one
///     tick actually costs with the REAL chrome mounted, and how much an
///     isolation boundary recovers -- the fix measured before it is built.
///
/// Opt-in (COMMANDEM_PROBES=1): hosts live SwiftUI views, which pollutes the
/// global body-eval counters other suites assert on.
@MainActor
final class ChatPaneRealCompositionProbeTests: XCTestCase {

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

    private static func sessions() -> [CommandemSessions.SessionInfo] {
        (0..<5).map { i in
            CommandemSessions.SessionInfo(
                id: "session-\(i)", provider: i % 2 == 0 ? nil : "codex",
                messagesTruncated: nil, title: "Session title \(i)",
                lastActivity: "2026-09-13T09:0\(i):00Z", messages: 40 + i,
                path: "/tmp/s\(i).jsonl")
        }
    }

    /// The DOCUMENT transcript, reading chat.messages the way the pane does
    /// (an @Observable read is the subscription that makes a tick re-render).
    private struct DocTranscript: View {
        let chat: CommandemChat
        var body: some View {
            AppKitTranscriptView(messages: chat.messages, fontSizeName: "100",
                                 fontDesignName: "System", newMarker: nil)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// The REAL chrome: both shipped composer clusters, with live fixture
    /// data shaped like the field (5 resume sessions, real model/effort
    /// lists). No synthetic Pickers -- these are the Menus the samples cost.
    private struct RealChrome: View {
        let chat: CommandemChat
        let model: CommandemModel
        @State private var chatAgent = "claude"
        @State private var chatModel = "opus"
        @State private var chatEffort = "high"
        @State private var switchOnFlag = false
        @State private var flagFallback = "sonnet"
        @State private var mode = "default"
        @State private var pick = SessionPick.auto
        var body: some View {
            HStack(spacing: 8) {
                ComposerCommandMenu(project: "real-probe", chat: chat,
                                    state: ComposerChatState(chat), model: model,
                                    chatAgent: $chatAgent, chatModel: $chatModel,
                                    chatEffort: $chatEffort, switchOnFlag: $switchOnFlag,
                                    flagFallbackModel: $flagFallback, pick: $pick,
                                    models: ["opus", "sonnet", "haiku"],
                                    efforts: ["high", "max", "low"],
                                    attachImage: {}, forkConversation: {},
                                    exportConversation: {})
                ComposerControlsCluster(chat: chat, model: model, mode: $mode,
                                        pick: $pick,
                                        sessions: ChatPaneRealCompositionProbeTests.sessions(),
                                        sessionLabel: "Auto")
                Spacer()
                Button("Send") {}
            }
            .padding(8)
        }
    }

    private struct UnderRealChrome: View {
        let chat: CommandemChat
        let model: CommandemModel
        var body: some View {
            VStack(spacing: 0) {
                DocTranscript(chat: chat)
                Divider()
                RealChrome(chat: chat, model: model)
            }
        }
    }

    private struct UnderIsolatedRealChrome: View {
        let chat: CommandemChat
        let model: CommandemModel
        var body: some View {
            VStack(spacing: 0) {
                DocTranscript(chat: chat)
                Divider()
                IsolatedHost(key: "real-probe-chrome") { RealChrome(chat: chat, model: model) }
                    .frame(height: 44)
            }
        }
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    private func host<V: View>(_ view: V) -> (NSHostingView<V>, NSWindow) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 760, height: 620)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        return (hosting, win)
    }

    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat)
        -> (total: TimeInterval, moved: CGFloat) {
        let (hosting, win) = host(view)
        defer { win.contentView = nil }
        guard let cv = clip(hosting) else { return (0, 0) }
        var total: TimeInterval = 0, moved: CGFloat = 0, dir: CGFloat = 1
        for _ in 0..<steps {
            let before = cv.bounds.origin.y
            cv.scroll(to: NSPoint(x: 0, y: before + delta * dir))
            (cv.superview as? NSScrollView)?.reflectScrolledClipView(cv)
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            total += Date().timeIntervalSince(t)
            let d = abs(cv.bounds.origin.y - before)
            moved += d
            if d < delta * 0.25 { dir *= -1 }
        }
        return (total, moved)
    }

    /// One PUBLISHED change per tick (a message append, what a stream flush
    /// commits), then a forced layout -- the GraphHost.flushTransactions path
    /// the field samples name. Returns total layout time across ticks.
    private func tickPass<V: View>(_ view: V, chat: CommandemChat, ticks: Int) -> TimeInterval {
        let (hosting, win) = host(view)
        defer { win.contentView = nil }
        var total: TimeInterval = 0
        for i in 0..<ticks {
            chat.messages.append(CommandemChat.ChatMessage(
                role: "assistant", text: "tick \(i): a streamed line of the usual length."))
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            total += Date().timeIntervalSince(t)
        }
        chat.messages.removeLast(ticks)
        return total
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }
    private func median(_ a: [TimeInterval]) -> TimeInterval { a.sorted()[a.count / 2] }

    func testRealCompositionScrollAndTick() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the real-composition probe")
        let model = CommandemModel()
        let steps = 120, delta: CGFloat = 40, ticks = 40
        var sBare: [TimeInterval] = [], sReal: [TimeInterval] = [], sIso: [TimeInterval] = []
        var tBare: [TimeInterval] = [], tReal: [TimeInterval] = [], tIso: [TimeInterval] = []
        var bareMoved: CGFloat = 0, realMoved: CGFloat = 0
        for _ in 0..<5 {
            let c1 = Self.chat(40)
            let a = scrollPass(DocTranscript(chat: c1), steps: steps, delta: delta)
            sBare.append(a.total); bareMoved = a.moved
            let c2 = Self.chat(40)
            let b = scrollPass(UnderRealChrome(chat: c2, model: model), steps: steps, delta: delta)
            sReal.append(b.total); realMoved = b.moved
            let c3 = Self.chat(40)
            sIso.append(scrollPass(UnderIsolatedRealChrome(chat: c3, model: model),
                                   steps: steps, delta: delta).total)
            let c4 = Self.chat(40)
            tBare.append(tickPass(DocTranscript(chat: c4), chat: c4, ticks: ticks))
            let c5 = Self.chat(40)
            tReal.append(tickPass(UnderRealChrome(chat: c5, model: model), chat: c5, ticks: ticks))
            let c6 = Self.chat(40)
            tIso.append(tickPass(UnderIsolatedRealChrome(chat: c6, model: model), chat: c6, ticks: ticks))
        }
        let valid = bareMoved > CGFloat(steps) * delta * 0.5
            && realMoved > CGFloat(steps) * delta * 0.5
        print("realcomp-probe: knob \(valid ? "VALID" : "INVALID") "
              + "(bare=\(Int(bareMoved))px real=\(Int(realMoved))px, "
              + "match=\(String(format: "%.2f", realMoved / max(1, bareMoved))))")
        let sb = median(sBare), sr = median(sReal), si = median(sIso)
        print("realcomp-probe: SCROLL doc alone            median=\(us(sb))us reps=\(sBare.sorted().map(us))")
        print("realcomp-probe: SCROLL under REAL chrome    median=\(us(sr))us reps=\(sReal.sorted().map(us))")
        print("realcomp-probe: SCROLL under ISOLATED       median=\(us(si))us reps=\(sIso.sorted().map(us))")
        if valid, sb > 0 {
            print("realcomp-probe: scroll chrome TAX = \(Int(((sr - sb) / sb * 100).rounded()))%, "
                  + "isolation recovers \(Int(((sr - si) / max(0.000001, sr - sb) * 100).rounded()))%")
        }
        let tb = median(tBare), tr = median(tReal), ti = median(tIso)
        print("realcomp-probe: TICK doc alone            median=\(us(tb))us/\(ticks) reps=\(tBare.sorted().map(us))")
        print("realcomp-probe: TICK under REAL chrome    median=\(us(tr))us/\(ticks) reps=\(tReal.sorted().map(us))")
        print("realcomp-probe: TICK under ISOLATED       median=\(us(ti))us/\(ticks) reps=\(tIso.sorted().map(us))")
        if tb > 0 {
            print("realcomp-probe: tick chrome TAX = \(Int(((tr - tb) / tb * 100).rounded()))%, "
                  + "isolation recovers \(Int(((tr - ti) / max(0.000001, tr - tb) * 100).rounded()))%, "
                  + "per-tick real=\(us(tr) / ticks)us")
        }
        XCTAssertLessThan(sBare.min()!, 30.0, "bare scroll pass ran away")
    }
}
