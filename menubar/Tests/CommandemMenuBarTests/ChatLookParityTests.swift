import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Design review 11 sections 1b and 6: the settled TextKit document and the
/// newest SwiftUI rows must draw the same look. Before this change the tail
/// gave an agent a grey 0.22 fill and a fixed 560pt width; the document gave
/// it no fill and a pane-relative width, and nothing compared them.
///
/// Each test reads the DOCUMENT's real output (attributes, decorations, the
/// text container's own line-fragment rect) and the TAIL's real output (the
/// resolver the row calls, the layout it hosts in) and asserts they agree.
@MainActor
final class ChatLookParityTests: XCTestCase {

    private struct Case { let name: String; var look: TranscriptLookPrefs.Values; var colour: String
                          var expectedUser: TranscriptRowLook.User = .solid }

    /// What unset preferences resolve to in the shipped app (Conversation).
    private func shippedDefault() -> TranscriptLookPrefs.Values {
        let suite = "parity-default-\(UUID().uuidString)"
        let d = ScratchDefaults(suiteName: suite)!
        defer { d.removePersistentDomain(forName: suite) }
        return TranscriptLookPrefs.Values.read(from: d)
    }

    private func cases() -> [Case] {
        func v(_ u: TranscriptLookPrefs.UserFill, _ a: TranscriptLookPrefs.AgentFill, _ m: CGFloat,
               _ c: TranscriptLookPrefs.Column) -> TranscriptLookPrefs.Values {
            var x = TranscriptLookPrefs.Values()
            x.userFill = u; x.agentFill = a; x.measure = m; x.column = c
            return x
        }
        return [
            .init(name: "shipped default", look: shippedDefault(), colour: "Blue", expectedUser: .tint),
            .init(name: "legacy solid blue", look: .init(), colour: "Blue", expectedUser: .solid),
            .init(name: "legacy flat", look: .init(), colour: "None", expectedUser: .plain),
            .init(name: "legacy solid green", look: .init(), colour: "Green", expectedUser: .solid),
            .init(name: "conversation", look: v(.tint, .soft, 680, .centered), colour: "Blue", expectedUser: .tint),
            .init(name: "page", look: v(.stripe, .none, 640, .centered), colour: "Blue", expectedUser: .stripe),
            .init(name: "console", look: v(.stripe, .none, 780, .leading), colour: "None", expectedUser: .rule),
        ]
    }

    private func style(_ c: Case, size: CGFloat = 14) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: size, designName: "System", bubbleName: c.colour,
                                    showSender: true, showStamp: false, agentName: "Claude")
        s.apply(look: c.look)
        s.colour = .calm
        return s
    }

    private func decoration(_ f: NSAttributedString, role: String) -> BubbleDecoration? {
        var found: BubbleDecoration?
        f.enumerateAttribute(TranscriptDoc.bubbleAttr, in: NSRange(location: 0, length: f.length)) { v, _, stop in
            if let d = v as? BubbleDecoration, d.isUser == (role == "user") { found = d; stop.pointee = true }
        }
        return found
    }

    // MARK: Fill and treatment

    func testDocumentAndTailResolveTheSameFillAndTextForEveryLook() throws {
        for c in cases() {
            let rowLook = TranscriptRowLook.resolve(look: c.look, bubbleName: c.colour, bodySize: 14,
                                                    radius: ChatAppearancePrefs.bubbleRadius)
            let s = style(c)
            XCTAssertEqual(s.rowLook, rowLook, "\(c.name): both renderers read one resolver")
            XCTAssertEqual(rowLook.user, c.expectedUser, "\(c.name): the resolver gives the expected treatment")

            // USER: decoration treatment and text colour in the real fragment.
            let user = TranscriptDoc.fragment(CommandemChat.ChatMessage(role: "user", text: "hello there"), style: s)
            let ud = try XCTUnwrap(decoration(user, role: "user"), c.name)
            switch rowLook.user {
            case .tint: XCTAssertEqual(ud.treatment, .tint, c.name)
            case .stripe: XCTAssertEqual(ud.treatment, .stripe, c.name)
            case .rule: XCTAssertEqual(ud.treatment, .rule, c.name)
            case .solid, .plain: XCTAssertEqual(ud.treatment, .legacy, c.name)
            }
            let at = (user.string as NSString).range(of: "hello").location
            let ink = try XCTUnwrap(user.attribute(.foregroundColor, at: at, effectiveRange: nil) as? NSColor)
            XCTAssertEqual(ink == .white, rowLook.userTextInverse, "\(c.name): user text is white only on the solid fill")

            // AGENT: soft fill in the document <=> agentSoft in the tail.
            let agent = TranscriptDoc.fragment(CommandemChat.ChatMessage(role: "assistant", text: "reply text"), style: s)
            let ad = try XCTUnwrap(decoration(agent, role: "assistant"), c.name)
            XCTAssertEqual(ad.treatment == .soft, rowLook.agentSoft, c.name)
            XCTAssertEqual(ad.fill.alphaComponent > 0, rowLook.agentSoft, "\(c.name): no fill unless soft")
        }
    }

    func testSenderLabelSizeMatchesAtEveryZoom() throws {
        for size in [11.2, 14, 16.8, 21] as [CGFloat] {
            let c = Case(name: "z\(size)", look: .init(), colour: "Blue")
            let s = style(c, size: size)
            let f = TranscriptDoc.fragment(CommandemChat.ChatMessage(role: "assistant", text: "x"), style: s)
            let at = (f.string as NSString).range(of: "Claude").location
            let font = try XCTUnwrap(f.attribute(.font, at: at, effectiveRange: nil) as? NSFont)
            let tail = TranscriptRowLook.resolve(look: c.look, bubbleName: c.colour, bodySize: size,
                                                 radius: ChatAppearancePrefs.bubbleRadius)
            XCTAssertEqual(font.pointSize, tail.labelSize, accuracy: 0.001, "zoom \(size)")
        }
    }

    func testTheShippedDefaultResolvesToConversationInBothRenderers() {
        let rl = TranscriptRowLook.resolve(look: shippedDefault(), bubbleName: "Blue", bodySize: 14, radius: 14)
        XCTAssertEqual(rl.user, .tint)
        XCTAssertTrue(rl.agentSoft)
        XCTAssertEqual(rl.agentFillAlpha, 0.14, accuracy: 0.0001, "the soft agent fill, not the old gray 0.22")
        // Pane-relative, never the old fixed 560pt: a 704pt bubble at any wide pane.
        let wide = TranscriptLane.bubbleLane(pane: 1400, look: rl.lane, isUser: false, intrinsic: 5000)
        XCTAssertEqual(wide.width, 680 + 24, accuracy: 0.001)
        XCTAssertEqual(wide.x, (1400 - 920) / 2, accuracy: 0.001, "agent bubbles sit at the column's leading end")
        let user = TranscriptLane.bubbleLane(pane: 1400, look: rl.lane, isUser: true, intrinsic: 5000)
        XCTAssertEqual(user.x + user.width, (1400 - 920) / 2 + 920, accuracy: 0.001, "user at the trailing end")
        let narrow = TranscriptLane.bubbleLane(pane: 600, look: rl.lane, isUser: false, intrinsic: 5000)
        XCTAssertEqual(narrow.width, 600, accuracy: 0.001, "a narrow pane fills")
    }

    // MARK: Width: the document's container against the tail's layout

    private func docLane(pane: CGFloat, lane: TranscriptLane.Look, isUser: Bool, intrinsic: CGFloat) -> CGRect {
        let storage = NSTextStorage(string: "x")
        let layout = NSLayoutManager()
        let container = TranscriptBubbleTextContainer(size: NSSize(width: pane, height: 10_000))
        container.lane = lane
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        storage.addAttribute(TranscriptDoc.bubbleAttr,
            value: BubbleDecoration(fill: .systemBlue, isUser: isUser, intrinsicTextWidth: intrinsic),
            range: NSRange(location: 0, length: 1))
        var remaining = NSRect.zero
        return withExtendedLifetime((storage, layout)) {
            container.lineFragmentRect(forProposedRect: NSRect(x: 0, y: 0, width: pane, height: 20), at: 0,
                writingDirection: .leftToRight, remaining: &remaining)
        }
    }

    private func tailChildFrame(pane: CGFloat, look: TranscriptRowLook, isUser: Bool, constrained: Bool) -> CGRect {
        final class Box { var frame = CGRect.zero }
        let box = Box()
        let root = TranscriptLaneLayout(look: look, isUser: isUser, constrained: constrained) {
            Color.red.frame(minWidth: 0, idealWidth: 5000, maxWidth: 5000, minHeight: 20, maxHeight: 20)
                .background(GeometryReader { g in
                    Color.clear.onAppear { box.frame = g.frame(in: .named("pane")) }
                })
        }
        .frame(width: pane, height: 40)
        .coordinateSpace(name: "pane")
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(x: 0, y: 0, width: pane, height: 40)
        let win = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = host
        host.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.15))
        return box.frame
    }

    func testTailLayoutPlacesTheBubbleWhereTheDocumentsContainerPutsIt() {
        for c in cases() where TranscriptRowLook.resolve(look: c.look, bubbleName: c.colour, bodySize: 14, radius: 14).userBubbled
            || c.name.hasPrefix("default") {
            let rl = TranscriptRowLook.resolve(look: c.look, bubbleName: c.colour, bodySize: 14, radius: 14)
            guard rl.lane.bubbled else { continue }
            for pane in [600, 900, 1400] as [CGFloat] {
                for isUser in [true, false] {
                    let doc = docLane(pane: pane, lane: rl.lane, isUser: isUser, intrinsic: 5000)
                    let tail = tailChildFrame(pane: pane, look: rl, isUser: isUser, constrained: true)
                    XCTAssertEqual(tail.width, doc.width, accuracy: 0.5, "\(c.name) pane \(pane) user=\(isUser): width")
                    XCTAssertEqual(tail.minX, doc.minX, accuracy: 0.5, "\(c.name) pane \(pane) user=\(isUser): x")
                }
            }
        }
    }

    func testDocumentLooksConfineTextToTheMeasureColumnInBothRenderers() {
        let c = cases().first { $0.name == "page" }!
        let rl = TranscriptRowLook.resolve(look: c.look, bubbleName: c.colour, bodySize: 14, radius: 14)
        XCTAssertFalse(rl.lane.bubbled)
        for pane in [900, 1400] as [CGFloat] {
            let col = TranscriptLane.column(pane: pane, look: rl.lane)
            XCTAssertEqual(col.width, 640, accuracy: 0.001)
            XCTAssertEqual(col.x, (pane - 640) / 2, accuracy: 0.001, "centred")
            let tail = tailChildFrame(pane: pane, look: rl, isUser: false, constrained: false)
            XCTAssertEqual(tail.width, col.width, accuracy: 0.5)
            XCTAssertEqual(tail.minX, col.x, accuracy: 0.5)
        }
    }

    func testTheNeutralLookIsUnchangedByTheLaneWork() {
        // Non-chat surfaces use Values() (neutral): the original rule, 1:1.
        let rl = TranscriptRowLook.resolve(look: .init(), bubbleName: "Blue", bodySize: 14, radius: 14)
        XCTAssertTrue(rl.lane.isDefault)
        let col = TranscriptLane.column(pane: 1000, look: rl.lane)
        XCTAssertEqual(col, TranscriptLane.Column(x: 0, width: 1000))
        for pane in [200, 400, 900, 1400, 3000] as [CGFloat] {
            XCTAssertEqual(TranscriptBubbleTextContainer.maximumTextWidth(for: pane),
                           max(1, min(pane - 24, min(840, max(220, pane * 0.78)))), accuracy: 0.0001)
        }
    }
    // MARK: Layout measure count (audit item 4)

    func testTheLaneLayoutMeasuresTheChildOncePerQuestionWhenUnconstrained() {
        let rl = TranscriptRowLook.resolve(look: .init(), bubbleName: "Blue", bodySize: 14, radius: 14)
        TranscriptLaneLayout.childMeasureCount = 0
        _ = tailChildFrame(pane: 900, look: rl, isUser: false, constrained: false)
        let unconstrained = TranscriptLaneLayout.childMeasureCount
        TranscriptLaneLayout.childMeasureCount = 0
        _ = tailChildFrame(pane: 900, look: rl, isUser: false, constrained: true)
        let constrained = TranscriptLaneLayout.childMeasureCount
        // Unconstrained rows (Page, Console, every tool row) need no ideal width and the
        // size is reused for placement: one measure. Constrained rows add one cached ideal.
        XCTAssertLessThanOrEqual(unconstrained, 1, "unconstrained measured \(unconstrained) times")
        XCTAssertLessThanOrEqual(constrained, 2, "constrained measured \(constrained) times")
    }
}
