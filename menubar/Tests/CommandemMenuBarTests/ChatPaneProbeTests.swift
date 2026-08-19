import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// PANE-LEVEL probe: is the transcript the cost, or everything around it?
///
/// WHY THIS, AND WHY NOW. Three independent measurements this session all say
/// the transcript's ROWS are not the freeze:
///
///   1. the live-tail sweep 6 -> 3 -> 1 -> 0 SwiftUI rows moved 6% (noise);
///   2. a fully virtualized row list LOST to the shipped transcript (1.7x);
///   3. the field sample of the 22:36:45Z wedge shows `views=none` with 942
///      `explicitAlignment` frames and ~150 `StackLayout.placeChildren` --
///      layout of an already-built tree, with EIGHT CoreText frames, so not
///      text and not row content.
///
/// Every lever this campaign has pulled has been INSIDE the scrolled region.
/// This asks the complementary question the samples actually point at: mount
/// the whole pane and swap only the transcript for an inert rectangle. If the
/// pane's layout cost barely moves, the transcript is exonerated outright and
/// the target is the pane's own chrome -- the composer, its control cluster,
/// and the Pickers/Menus this app has ~69 and ~53 of.
///
/// Opt-in (COMMANDEM_PROBES=1): it hosts live SwiftUI views, which pollutes the
/// global body-eval counter ChatMessageRowBodyEvalTests asserts on -- the
/// recorded AppKitTranscriptProbeTests limitation.
@MainActor
final class ChatPaneProbeTests: XCTestCase {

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

    /// ARM A: the real transcript, alone.
    private static func transcriptOnly(_ c: CommandemChat) -> some View {
        ChatTranscriptView(project: "pane-probe", chat: c,
                           bubbleColorName: "Blue", fontDesignName: "System",
                           fontSizeName: "100", showAllHistory: true,
                           expandedTools: [], findScrollTarget: nil,
                           isResume: false, onShowAllHistory: {},
                           actions: ChatMessageRowTests.actions(tag: "paneprobe"))
    }

    /// ARM B: the transcript UNDER the pane's own chrome shape -- a composer
    /// row carrying the AppKit-backed controls the real composer carries
    /// (Pickers are AppKitPopUpAdaptors; the sample's 77 CoreAutoLayout and 77
    /// DesignLibrary frames are what those cost inside a layout pass).
    private struct WithChrome<Content: View>: View {
        @ViewBuilder var content: Content
        @State private var draft = ""
        @State private var pickA = "opus"
        @State private var pickB = "high"
        @State private var pickC = "claude"
        var body: some View {
            VStack(spacing: 0) {
                content
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                Divider()
                VStack(alignment: .leading, spacing: 6) {
                    TextEditor(text: $draft).frame(height: 54)
                    HStack(spacing: 8) {
                        Picker("", selection: $pickA) {
                            Text("opus").tag("opus"); Text("sonnet").tag("sonnet")
                        }.frame(width: 120)
                        Picker("", selection: $pickB) {
                            Text("high").tag("high"); Text("low").tag("low")
                        }.frame(width: 110)
                        Picker("", selection: $pickC) {
                            Text("claude").tag("claude"); Text("codex").tag("codex")
                        }.frame(width: 120)
                        Menu("Session") { Button("New") {}; Button("Resume") {} }
                            .frame(width: 110)
                        Spacer()
                        Button("Send") {}
                    }
                }
                .padding(8)
            }
        }
    }

    /// ARM C: identical chrome with the AppKit-backed controls replaced by
    /// plain Text. Isolates WHETHER the tax is the Pickers/Menu specifically
    /// (each Picker is an AppKitPopUpAdaptor; a Menu builds its content
    /// eagerly) rather than "any content below the transcript".
    private struct WithPlainChrome<Content: View>: View {
        @ViewBuilder var content: Content
        @State private var draft = ""
        var body: some View {
            VStack(spacing: 0) {
                content.frame(maxWidth: .infinity, maxHeight: .infinity)
                Divider()
                VStack(alignment: .leading, spacing: 6) {
                    TextEditor(text: $draft).frame(height: 54)
                    HStack(spacing: 8) {
                        Text("opus").frame(width: 120)
                        Text("high").frame(width: 110)
                        Text("claude").frame(width: 120)
                        Text("Session").frame(width: 110)
                        Spacer()
                        Button("Send") {}
                    }
                }
                .padding(8)
            }
        }
    }

    /// ARM D: the real controls, but the whole chrome hosted in its OWN layout
    /// root (the IsolatedHost idea applied to the composer instead of the
    /// pane). If the tax is the transcript's scroll pass re-measuring AppKit
    /// controls, a hosting boundary should stop it -- the fix, measured before
    /// it is built.
    private struct WithIsolatedChrome<Content: View>: View {
        @ViewBuilder var content: Content
        var body: some View {
            VStack(spacing: 0) {
                content.frame(maxWidth: .infinity, maxHeight: .infinity)
                Divider()
                IsolatedHost(key: "composer") { ComposerChrome() }
                    .frame(height: 108)
            }
        }
    }

    private struct ComposerChrome: View {
        @State private var draft = ""
        @State private var pickA = "opus"
        @State private var pickB = "high"
        @State private var pickC = "claude"
        var body: some View {
            VStack(alignment: .leading, spacing: 6) {
                TextEditor(text: $draft).frame(height: 54)
                HStack(spacing: 8) {
                    Picker("", selection: $pickA) {
                        Text("opus").tag("opus"); Text("sonnet").tag("sonnet")
                    }.frame(width: 120)
                    Picker("", selection: $pickB) {
                        Text("high").tag("high"); Text("low").tag("low")
                    }.frame(width: 110)
                    Picker("", selection: $pickC) {
                        Text("claude").tag("claude"); Text("codex").tag("codex")
                    }.frame(width: 120)
                    Menu("Session") { Button("New") {}; Button("Resume") {} }
                        .frame(width: 110)
                    Spacer()
                    Button("Send") {}
                }
            }
            .padding(8)
        }
    }

    /// ARM E: the SHIPPABLE shape. IsolatedHost is fill-only by contract (it
    /// reports no intrinsic size), but the real composer GROWS as you type --
    /// so the height has to travel out of the host as a NUMBER and back in as
    /// a frame. That plumbing is the part that could give the win back (a
    /// height change now costs an outer layout), and an unmeasured fix is how
    /// this campaign lost weeks. So it is measured in the shape it would ship.
    private struct WithReportedHeightChrome<Content: View>: View {
        @ViewBuilder var content: Content
        @State private var chromeHeight: CGFloat = 108
        var body: some View {
            VStack(spacing: 0) {
                content.frame(maxWidth: .infinity, maxHeight: .infinity)
                Divider()
                IsolatedHost(key: "composer") {
                    ComposerChrome()
                        .background(GeometryReader { g in
                            Color.clear.preference(key: ChromeHeightKey.self, value: g.size.height)
                        })
                }
                .frame(height: chromeHeight)
            }
            .onPreferenceChange(ChromeHeightKey.self) { h in
                // Assign ONLY on change: a self-feeding height loop is the
                // classic way this pattern turns into a render storm.
                if h > 0, abs(h - chromeHeight) > 0.5 { chromeHeight = h }
            }
        }
    }

    /// ARM F: the same dynamic height, reported from AppKit (the hosting
    /// view's own fittingSize) instead of through a GeometryReader preference.
    private struct WithAppKitHeightChrome<Content: View>: View {
        @ViewBuilder var content: Content
        @State private var chromeHeight: CGFloat = 108
        var body: some View {
            VStack(spacing: 0) {
                content.frame(maxWidth: .infinity, maxHeight: .infinity)
                Divider()
                IsolatedHost(key: "composer",
                             onHeight: { h in
                                 if abs(h - chromeHeight) > 0.5 { chromeHeight = h }
                             }) { ComposerChrome() }
                    .frame(height: chromeHeight)
            }
        }
    }

    private struct ChromeHeightKey: PreferenceKey {
        static var defaultValue: CGFloat = 0
        static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) {
            value = max(value, nextValue())
        }
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat)
        -> (total: TimeInterval, moved: CGFloat) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 760, height: 620)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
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

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testTranscriptAloneVersusUnderPaneChrome() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the chat pane probe")
        let c = Self.chat(40)
        let steps = 120, delta: CGFloat = 40
        var bare: [TimeInterval] = [], chrome: [TimeInterval] = []
        var bareMoved: CGFloat = 0, chromeMoved: CGFloat = 0
        var plain: [TimeInterval] = [], isolated: [TimeInterval] = [], reported: [TimeInterval] = []
        var appkitH: [TimeInterval] = []
        for _ in 0..<5 {
            let a = scrollPass(Self.transcriptOnly(c), steps: steps, delta: delta)
            bare.append(a.total); bareMoved = a.moved
            let b = scrollPass(WithChrome { Self.transcriptOnly(c) }, steps: steps, delta: delta)
            chrome.append(b.total); chromeMoved = b.moved
            plain.append(scrollPass(WithPlainChrome { Self.transcriptOnly(c) },
                                    steps: steps, delta: delta).total)
            isolated.append(scrollPass(WithIsolatedChrome { Self.transcriptOnly(c) },
                                       steps: steps, delta: delta).total)
            reported.append(scrollPass(WithReportedHeightChrome { Self.transcriptOnly(c) },
                                       steps: steps, delta: delta).total)
            appkitH.append(scrollPass(WithAppKitHeightChrome { Self.transcriptOnly(c) },
                                      steps: steps, delta: delta).total)
        }
        let valid = bareMoved > CGFloat(steps) * delta * 0.5
            && chromeMoved > CGFloat(steps) * delta * 0.5
        print("chatpane-probe: bare scrolled=\(Int(bareMoved))px chrome scrolled=\(Int(chromeMoved))px "
              + "match=\(String(format: "%.2f", chromeMoved / max(1, bareMoved))) -> knob \(valid ? "VALID" : "INVALID")")
        let bm = bare.sorted()[bare.count / 2], cm = chrome.sorted()[chrome.count / 2]
        print("chatpane-probe: transcript ALONE          median=\(us(bm))us reps=\(bare.sorted().map(us))")
        print("chatpane-probe: transcript UNDER CHROME   median=\(us(cm))us reps=\(chrome.sorted().map(us))")
        if valid, bm > 0 {
            print("chatpane-probe: chrome TAX = \(Int(((cm - bm) / bm * 100).rounded()))% "
                  + "(\(String(format: "%.1f", Double(us(cm)) / Double(max(1, us(bm)))))x), "
                  + "absolute +\(us(cm) - us(bm))us per scroll pass")
        }
        let pm = plain.sorted()[plain.count / 2], im = isolated.sorted()[isolated.count / 2]
        print("chatpane-probe: chrome, NO AppKit controls median=\(us(pm))us reps=\(plain.sorted().map(us))")
        print("chatpane-probe: chrome, ISOLATED host      median=\(us(im))us reps=\(isolated.sorted().map(us))")
        if valid, bm > 0 {
            print("chatpane-probe: plain-chrome tax = \(Int(((pm - bm) / bm * 100).rounded()))% vs bare")
            print("chatpane-probe: isolated-chrome tax = \(Int(((im - bm) / bm * 100).rounded()))% vs bare "
                  + "(recovers \(Int(((cm - im) / max(0.000001, cm - bm) * 100).rounded()))% of the chrome tax)")
        }
        let rm = reported.sorted()[reported.count / 2]
        print("chatpane-probe: chrome, ISOLATED + reported height median=\(us(rm))us reps=\(reported.sorted().map(us))")
        if valid, bm > 0 {
            print("chatpane-probe: reported-height tax = \(Int(((rm - bm) / bm * 100).rounded()))% vs bare "
                  + "(recovers \(Int(((cm - rm) / max(0.000001, cm - bm) * 100).rounded()))% of the chrome tax)")
        }
        let am = appkitH.sorted()[appkitH.count / 2]
        print("chatpane-probe: chrome, ISOLATED + AppKit height  median=\(us(am))us reps=\(appkitH.sorted().map(us))")
        if valid, bm > 0 {
            print("chatpane-probe: appkit-height tax = \(Int(((am - bm) / bm * 100).rounded()))% vs bare "
                  + "(recovers \(Int(((cm - am) / max(0.000001, cm - bm) * 100).rounded()))% of the chrome tax)")
        }
        XCTAssertLessThan(bare.min()!, 30.0, "bare scroll pass ran away")
    }
}
