import AppKit
import XCTest
@testable import CommandemMenuBar

/// Actual builder -> native NSTextStorage receivers. No owner window, provider
/// or screenshots. Owned component rendering is a separate fixture below.
@MainActor
final class UserQuestionCalloutReceivingTests: XCTestCase {
    private var previousDefaults: UserDefaults?
    private var defaults: UserDefaults!
    private var suite = ""
    private enum Surface: String, CaseIterable { case settled, liveTail }
    private struct Received {
        let text: NSAttributedString
        let body: NSRange
        let inferredOrExplicitCallouts: Int
        let totalCallouts: Int
        let bubble: BubbleDecoration?
    }

    override func setUp() {
        super.setUp()
        _ = NSApplication.shared
        suite = "UserQuestionCalloutReceivingTests." + UUID().uuidString
        previousDefaults = TestPrefsOverride.active
        defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
    }
    override func tearDown() {
        TestPrefsOverride.active = previousDefaults
        defaults?.removePersistentDomain(forName: suite)
        defaults = nil
        super.tearDown()
    }

    private func style(_ level: ChatColourLevel = .vivid, dark: Bool = true,
                       userFill: TranscriptLookPrefs.UserFill = .solid) -> TranscriptDoc.Style {
        var result = TranscriptDoc.Style(bodySize: 14, designName: "System", bubbleName: "Blue",
            showSender: true, showStamp: false, agentName: "Codex")
        result.colour = level; result.dark = dark; result.userFill = userFill
        result.agentFill = .soft; result.measure = 680; result.column = .centered
        result.longUserStyle = .block; result.noteLook = .shipped; result.thinkLook = .shipped
        return result
    }

    private func message(_ role: String, text: String) -> CommandemChat.ChatMessage {
        var result = CommandemChat.ChatMessage(role: role, text: text)
        result.timestamp = Date(timeIntervalSince1970: 1_800_000_000)
        return result
    }

    private func receive(_ message: CommandemChat.ChatMessage, body: String,
                         style: TranscriptDoc.Style, surface: Surface) throws -> Received {
        let raw: NSAttributedString
        switch surface {
        case .settled:
            raw = TranscriptDoc.buildWithRanges([message], style: style, newMarker: nil,
                policy: .init(canRetry: false, expanded: [], expandedTools: [])).text
        case .liveTail:
            raw = TranscriptFragmentHost.fragment([message], style: style, expanded: [], expandedRuns: [],
                single: .init(grouped: false))
        }
        let input = surface == .liveTail ? TranscriptFragmentHost.hosted(raw).text : raw
        let view = TranscriptFragmentHost.makeTextView()
        defer { view.textStorage?.setAttributedString(NSAttributedString(string: "")) }
        view.frame = NSRect(x: 0, y: 0, width: 700, height: 300)
        let container = try XCTUnwrap(view.textContainer)
        let layout = try XCTUnwrap(view.layoutManager as? BubbleLayoutManager)
        (container as? TranscriptBubbleTextContainer)?.lane = style.rowLook.lane
        layout.bubbleVerticalPad = 5 * style.densityScale
        container.size = NSSize(width: 700, height: CGFloat.greatestFiniteMagnitude)
        view.textStorage?.setAttributedString(input)
        layout.ensureLayout(for: container)
        let storage = try XCTUnwrap(view.textStorage)
        let range = (storage.string as NSString).range(of: body)
        guard range.location != NSNotFound, range.length > 0 else {
            XCTFail("INSTRUMENT_INVALID: exact owned body missing from actual native storage")
            throw NSError(domain: "UserCalloutReceiving", code: 1)
        }
        let glyphs = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        let bounds = layout.boundingRect(forGlyphRange: glyphs, in: container)
        guard bounds.width > 0, bounds.height > 0, bounds.width.isFinite, bounds.height.isFinite else {
            XCTFail("INSTRUMENT_INVALID: actual body did not receive native glyph layout")
            throw NSError(domain: "UserCalloutReceiving", code: 2)
        }
        var callouts = Set<ObjectIdentifier>()
        storage.enumerateAttribute(TranscriptDoc.blockAttr, in: range) { value, _, _ in
            if let block = value as? BlockDecoration, block.kind == .callout {
                callouts.insert(ObjectIdentifier(block))
            }
        }
        // Markdown emits explicit alert marker and quoted body as separate
        // blocks. Receive the whole actual message for authored alert presence;
        // the exact body range/glyph and bubble/card admissions above stay.
        var allCallouts = Set<ObjectIdentifier>()
        storage.enumerateAttribute(TranscriptDoc.blockAttr, in: NSRange(location: 0, length: storage.length)) { value, _, _ in
            if let block = value as? BlockDecoration, block.kind == .callout {
                allCallouts.insert(ObjectIdentifier(block))
            }
        }
        let bubble = storage.attribute(TranscriptDoc.bubbleAttr, at: range.location, effectiveRange: nil) as? BubbleDecoration
        return Received(text: NSAttributedString(attributedString: storage), body: range,
                        inferredOrExplicitCallouts: callouts.count, totalCallouts: allCallouts.count, bubble: bubble)
    }

    /// The baseline run logs actual storage counts before the desired policy
    /// assertions fail. This is not a separately mirrored question parser.
    func testActualUserQuestionHasNoInferredCalloutInEitherNativeSurface() throws {
        let body = "OWNED_SAME_QUESTION Should this fixture keep a question mark?"
        for dark in [false, true] {
            for surface in Surface.allCases {
                let row = try receive(message("user", text: body), body: body, style: style(dark: dark), surface: surface)
                XCTAssertEqual(row.bubble?.isUser, true, "Admission: the actual user bubble must remain")
                print("USER_CALLOUT_RECEIPT kind=user surface=\(surface.rawValue) dark=\(dark) callouts=\(row.inferredOrExplicitCallouts) chars=\(row.text.length)")
                XCTAssertEqual(row.inferredOrExplicitCallouts, 0,
                    "USER_INFERRED_CALLOUT_MUST_BE_ABSENT surface=\(surface.rawValue) dark=\(dark)")
            }
        }
    }

    func testAssistantQuestionKeepsItsCalloutInBothNativeSurfaces() throws {
        let body = "OWNED_SAME_QUESTION Should this fixture keep a question mark?"
        for surface in Surface.allCases {
            let row = try receive(message("assistant", text: body), body: body, style: style(), surface: surface)
            XCTAssertEqual(row.bubble?.isUser, false)
            print("USER_CALLOUT_RECEIPT kind=assistant surface=\(surface.rawValue) callouts=\(row.inferredOrExplicitCallouts)")
            XCTAssertEqual(row.inferredOrExplicitCallouts, 1, "Assistant's final-question cue stays")
        }
    }

    func testSteeringAndHistoricalFlagsDoNotAddAQuestionBar() throws {
        let body = "OWNED_FLAGGED_QUESTION Is this still ordinary user prose?"
        for historical in [false, true] { for steering in [false, true] {
            var value = message("user", text: body); value.historical = historical; value.steering = steering
            for surface in Surface.allCases {
                let row = try receive(value, body: body, style: style(), surface: surface)
                XCTAssertEqual(row.bubble?.isUser, true)
                XCTAssertEqual(row.inferredOrExplicitCallouts, 0,
                    "USER_FLAGS_DO_NOT_AUTHOR_A_CALLOUT historical=\(historical) steering=\(steering) surface=\(surface.rawValue)")
            }
        } }
    }

    func testPipeWithoutQuestionMarkNeverCreatesTheBar() throws {
        let body = "OWNED_LITERAL_PIPE This | is plain user text."
        for surface in Surface.allCases {
            XCTAssertEqual(try receive(message("user", text: body), body: body,
                style: style(), surface: surface).inferredOrExplicitCallouts, 0)
        }
    }

    func testNoteQuestionLosesOnlyTheInferredInnerBarNotTheCardRail() throws {
        let body = "OWNED_NOTE_QUESTION Is this fixture note awaiting a reply?"
        var value = message("user", text: ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @fixture-lane] " + body)
        value.automaticReason = .operatorNote
        XCTAssertNotNil(OperatorNoteCard.card(for: value), "Admission: actual note parser must recognize the fixture")
        for surface in Surface.allCases {
            let row = try receive(value, body: body, style: style(), surface: surface)
            XCTAssertEqual(row.bubble?.treatment, .accentCard, "The legitimate note-card rail remains")
            print("USER_CALLOUT_RECEIPT kind=note surface=\(surface.rawValue) callouts=\(row.inferredOrExplicitCallouts)")
            XCTAssertEqual(row.inferredOrExplicitCallouts, 0,
                "NOTE_INFERRED_INNER_CALLOUT_MUST_BE_ABSENT surface=\(surface.rawValue)")
        }
    }

    func testExplicitUserAlertAndStripeLookRemain() throws {
        let alert = "> [!WARNING]\n> OWNED_EXPLICIT_ALERT Keep this authored alert."
        for surface in Surface.allCases {
            let row = try receive(message("user", text: alert), body: "OWNED_EXPLICIT_ALERT Keep this authored alert.",
                style: style(), surface: surface)
            XCTAssertEqual(row.totalCallouts, 1, "Explicit quoted alert marker remains in the actual message, separately from its quoted body")
            let plain = "OWNED_STRIPE_QUESTION Is the user's chosen stripe still present?"
            let striped = try receive(message("user", text: plain), body: plain,
                style: style(userFill: .stripe), surface: surface)
            XCTAssertEqual(striped.bubble?.treatment, .stripe)
            XCTAssertEqual(striped.inferredOrExplicitCallouts, 0)
        }
    }

    func testExplicitNoteAlertKeepsItsAuthoredBarAndCardRail() throws {
        let body = "> [!WARNING]\n> OWNED_NOTE_ALERT Keep this authored note alert."
        var value = message("user", text: ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @fixture-lane] " + body)
        value.automaticReason = .operatorNote
        XCTAssertNotNil(OperatorNoteCard.card(for: value))
        for surface in Surface.allCases {
            let row = try receive(value, body: "OWNED_NOTE_ALERT Keep this authored note alert.", style: style(), surface: surface)
            XCTAssertEqual(row.bubble?.treatment, .accentCard)
            XCTAssertEqual(row.totalCallouts, 1, "Explicit note alert marker remains in actual message storage with its card rail")
        }
    }

    func testAssistantOptionsAndSidecarAnswerKeepTheirExistingMeaning() throws {
        let question = "OWNED_OPTION_QUESTION Choose a fixture approach"
        let text = question + "\n\n```options\nFirst fixture\nSecond fixture\n```"
        for level in [ChatColourLevel.calm, .balanced, .vivid] {
            for surface in Surface.allCases {
                XCTAssertEqual(try receive(message("assistant", text: text), body: question,
                    style: style(level), surface: surface).inferredOrExplicitCallouts, 1)
            }
        }
        let answer = "OWNED_SIDECAR_QUESTION Shall the fixture answer stay highlighted?"
        var sidecar = message("sidecar", text: "A fixture sidecar request.")
        sidecar.sidecarAnswer = answer
        // Sidecar has its own live SwiftUI row. This pins only its actual document answer path.
        XCTAssertEqual(try receive(sidecar, body: answer, style: style(), surface: .settled).inferredOrExplicitCallouts, 1)
        for role in ["user", "assistant"] {
            let body = "OWNED_OFF_QUESTION Does legacy Off stay neutral?"
            XCTAssertEqual(try receive(message(role, text: body), body: body,
                style: style(.off), surface: .settled).inferredOrExplicitCallouts, 0)
        }
    }
}
