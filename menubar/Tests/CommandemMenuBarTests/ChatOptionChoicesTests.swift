import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Renderer parity: the ordinary SwiftUI row path (short chats / live tail)
/// must render ```options / ```options-multi as choices, like the document
/// renderer, not as a CodeBlockView card titled OPTIONS.
final class ChatOptionChoicesTests: XCTestCase {
    private var loaded: [String] = []
    private var selections: [[String]] = []

    private final class OwnedFixture {
        weak var window: NSWindow?
        weak var host: NSView?
        init(host: NSView) { self.host = host }
    }
    private var ownedWindows: [NSWindow] = []
    private var ownedFixtures: [OwnedFixture] = []

    private func host(_ text: String, role: String = "assistant") -> NSWindow {
        TranscriptDoc.resetCopyPayloads()
        TranscriptDoc.clearOptionChecks()
        loaded = []; selections = []
        let actions = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { [unowned self] in loaded.append($0) },
            resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in },
            onOptionsSelectionChanged: { [unowned self] in selections.append($0) })
        let row = ChatMessageRow(
            message: CommandemChat.ChatMessage(role: role, text: text),
            bubbleColorName: "Blue", fontDesignName: "System", fontSizeName: "100",
            densityName: "regular", busy: false, toolExpanded: false,
            userIndex: nil, contextTurn: nil, actions: actions)
        let size = CGSize(width: 520, height: 400)
        let hostView = NSHostingView(rootView: row.frame(width: size.width, height: size.height))
        let owned = OwnedFixture(host: hostView)
        ownedFixtures.append(owned)
        hostView.frame = CGRect(origin: .zero, size: size)
        let w = NSWindow(contentRect: CGRect(x: -10000, y: -10000, width: size.width, height: size.height),
                         styleMask: [.borderless], backing: .buffered, defer: false)
        owned.window = w
        ownedWindows.append(w)
        w.isReleasedWhenClosed = false
        w.contentView = hostView
        w.setIsVisible(true)
        for _ in 0..<6 { RunLoop.current.run(until: Date().addingTimeInterval(0.1)) }
        return w
    }

    private var probed: [(Bool, [String])] = []
    override func setUp() {
        probed = []
        ChatOptionChoices.renderProbe = { [unowned self] in probed.append(($0, $1)) }
    }
    override func tearDown() {
        ChatOptionChoices.renderProbe = nil
        closeOwnedWindows()
        // Drain only the ordinary teardown work already queued by these hosts.
        // This does not discover, admit or close any other window.
        autoreleasepool {
            RunLoop.current.run(until: Date().addingTimeInterval(0.1))
        }
        for owned in ownedFixtures {
            XCTAssertNil(owned.window, "Owned option fixture window survived teardown")
            XCTAssertNil(owned.host, "Owned option fixture host survived teardown")
        }
        ownedFixtures.removeAll()
        super.tearDown()
    }

    private func closeOwnedWindows() {
        autoreleasepool {
            while let window = ownedWindows.popLast() {
                let host = window.contentView
                window.contentView = nil
                window.orderOut(nil)
                window.close()
                XCTAssertNil(window.contentView, "Owned option fixture retained its content")
                XCTAssertNil(host?.window, "Owned option fixture host stayed attached")
                XCTAssertFalse(window.isVisible, "Owned option fixture window stayed visible")
            }
        }
    }
    private func acts() -> ChatOptionActions {
        ChatOptionActions(load: { [unowned self] in loaded.append($0) },
                          selectionChanged: { [unowned self] in selections.append($0) })
    }
    private func ids(_ opts: [String]) -> [Int] { opts.map { TranscriptDoc.registerCopyPayload($0) } }

    func testOptionsFenceRendersChoicesNotCodeCard() {
        _ = host("Which?\n\n```options\nAlpha\n- Beta\n2) Gamma\n```\n")
        XCTAssertEqual(probed.first?.0, false)
        XCTAssertEqual(probed.first?.1, ["Alpha", "Beta", "Gamma"],
                       "options fence must render choice rows (probe saw \(probed))")
    }

    func testOptionsMultiFenceRendersMultiChoices() {
        _ = host("Pick:\n\n```options-multi\nAlpha\nBeta\n```\n")
        XCTAssertEqual(probed.first?.0, true)
        XCTAssertEqual(probed.first?.1, ["Alpha", "Beta"])
    }

    func testUserMessageAndPlainFenceDoNotRenderChoices() {
        _ = host("```swift\nlet x = 1\n```\n")
        _ = host("```options\nAlpha\n```\n", role: "user")
        XCTAssertTrue(probed.isEmpty)
    }

    func testMultiToggleReportsOrderedSelectionAndSendClears() {
        TranscriptDoc.resetCopyPayloads(); TranscriptDoc.clearOptionChecks()
        let i = ids(["Alpha", "Beta"])
        ChatOptionChoices.toggle(ids: i, index: 1, actions: acts())
        ChatOptionChoices.toggle(ids: i, index: 0, actions: acts())
        XCTAssertEqual(selections.last, ["Alpha", "Beta"], "full block selection, in block order")
        XCTAssertTrue(TranscriptDoc.hasPendingOptionSelection)
        XCTAssertTrue(ChatOptionChoices.send(ids: i, actions: acts()))
        XCTAssertEqual(selections.last, ["Alpha", "Beta"])
        XCTAssertFalse(TranscriptDoc.hasPendingOptionSelection)
        XCTAssertFalse(ChatOptionChoices.send(ids: i, actions: acts()), "nothing checked: inert")
    }

    func testSharedParserStripsMarkers() {
        XCTAssertEqual(TranscriptDoc.optionLines("- a\n\n1. b\n(c) d\n  plain "), ["a", "b", "d", "plain"])
    }
}
