import AppKit
import XCTest
@testable import CommandemMenuBar

/// Existing document APIs only: inspect the exact paint attributes consumed by
/// BubbleLayoutManager, without a window, new production seam or pixel decoder.
@MainActor
final class OffNoteProviderMonochromeReceivingTests: XCTestCase {
    private enum Invalid: Error { case fixture(String) }
    private struct Paint {
        let name: NSColor
        let cardSeed: NSColor
        let cardGround: NSColor
        let railInk: NSColor
    }
    private let handle = "@off-provider-receiver"
    private let body = "OFF_PROVIDER_BODY_SENTINEL ordinary note text."

    private func rgb(_ color: NSColor) throws -> [CGFloat] {
        let value = try XCTUnwrap(color.usingColorSpace(.sRGB))
        return [value.redComponent, value.greenComponent, value.blueComponent, value.alphaComponent]
    }
    private func distance(_ a: NSColor, _ b: NSColor) throws -> CGFloat {
        let x = try rgb(a), y = try rgb(b)
        return zip(x, y).map { abs($0 - $1) }.max() ?? 0
    }
    private func compare(_ actual: NSColor, _ expected: NSColor, reason: String,
                         file: StaticString = #filePath, line: UInt = #line) throws {
        XCTAssertLessThanOrEqual(try distance(actual, expected), 2.0 / 255,
            reason, file: file, line: line)
    }
    private func paints(provider: String, level: ChatColourLevel, dark: Bool,
                        queued: Bool) throws -> [(String, Paint)] {
        let address = provider + "@11111111-1111-4111-8111-111111111111"
        guard ChatRegistry.shared.runningChat(announceAddress: address) == nil else {
            throw Invalid.fixture("OFF_NOTE_INSTRUMENT_INVALID: synthetic sender collides with registry")
        }
        let source = "[operator from " + handle + "] " + body
            + "\n\n(To reply to @off-provider-receiver only: commandem announce --to @off-provider-receiver --yes -- Fixture \"<your reply>\"; its current lane address is " + address + ")"
        let card = try XCTUnwrap(OperatorNoteCard.parse(source))
        let sender = OperatorNoteSender.resolve(card: card, directory: .init(lookupAddress: { _ in nil }))
        guard sender.provider == provider, !sender.isOwner, sender.role == nil else {
            throw Invalid.fixture("OFF_NOTE_INSTRUMENT_INVALID: exact supported non-role provider not delivered")
        }
        var message = CommandemChat.ChatMessage(role: "user",
            text: ChatAutomaticReason.operatorNote.wirePrefix + source, automaticReason: .operatorNote)
        message.queued = queued
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: level))
        style.colour = level; style.dark = dark; style.noteLook = .shipped
        guard style.colour == level, style.noteLook == .shipped else {
            throw Invalid.fixture("OFF_NOTE_INSTRUMENT_INVALID: typed level not delivered")
        }
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [message.id], expandedTools: [])
        let live = TranscriptDoc.messageFragment(message, style: style, grouped: false, rule: false,
            answerSteps: nil, policy: policy)
        let settled = TranscriptDoc.buildWithRanges([message], style: style, newMarker: nil, policy: policy).text
        return try [("live", live), ("settled", settled)].map { path, text in
            let name = (text.string as NSString).range(of: handle)
            let bodyRange = (text.string as NSString).range(of: body)
            guard name.location != NSNotFound, bodyRange.location != NSNotFound else {
                throw Invalid.fixture("OFF_NOTE_INSTRUMENT_INVALID: actual note name/body missing")
            }
            let ink = try XCTUnwrap(text.attribute(.foregroundColor, at: name.location, effectiveRange: nil) as? NSColor)
            let deco = try XCTUnwrap(text.attribute(TranscriptDoc.bubbleAttr, at: name.location, effectiveRange: nil) as? BubbleDecoration)
            let bodyDeco = try XCTUnwrap(text.attribute(TranscriptDoc.bubbleAttr, at: bodyRange.location, effectiveRange: nil) as? BubbleDecoration)
            guard deco === bodyDeco, deco.treatment == .accentCard else {
                throw Invalid.fixture("OFF_NOTE_INSTRUMENT_INVALID: actual shared shipped card decoration missing")
            }
            let seal = ChatHistoryViewport.sealNativeBodyReporting(text)
            let sealed = try XCTUnwrap(seal.sealed, seal.rejection ?? "")
            guard ChatHistoryViewport.nativeBodyMatches(sealed, text) else {
                throw Invalid.fixture("OFF_NOTE_INSTRUMENT_INVALID: seal changed actual note")
            }
            // The actual accentCard drawer uses this retained fill for BOTH
            // the card at stripeAlpha and its leading rail at alpha0.85.
            let paint = Paint(name: ink, cardSeed: deco.fill,
                cardGround: TranscriptContrast.blend(deco.fill, over: style.palette.background,
                    alpha: TranscriptRowLook.stripeAlpha),
                railInk: TranscriptContrast.blend(deco.fill, over: style.palette.background, alpha: 0.85))
            return (path, paint)
        }
    }

    func testVividOppositeDeliversProviderNameAndCardRailColour() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        for dark in [false, true] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result {
                    for queued in [false, true] {
                        let normal = try self.paints(provider: "local", level: .vivid, dark: dark, queued: queued)
                        for provider in ["codex", "gemini"] {
                            let actual = try self.paints(provider: provider, level: .vivid, dark: dark, queued: queued)
                            for index in actual.indices {
                                let value = actual[index].1, reference = normal[index].1
                                guard actual[index].0 == normal[index].0,
                                      try self.distance(value.name, reference.name) > 0.04,
                                      try self.distance(value.cardSeed, reference.cardSeed) > 0.04,
                                      try self.distance(value.railInk, reference.railInk) > 0.03 else {
                                    XCTFail("OFF_NOTE_INSTRUMENT_INVALID: Vivid provider/normal ink opposite must discriminate")
                                    throw Invalid.fixture("Vivid opposite not delivered")
                                }
                                print("OFF_NOTE_CONTROL provider=\(provider) path=\(actual[index].0) dark=\(dark) queued=\(queued) vivid_provider_distinct=true")
                            }
                        }
                    }
                }
            }
            try result.get()
        }
    }

    func testOffNoteNameCardAndRailMatchActualUntintedProviderOnBothPaths() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        for dark in [false, true] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result {
                    for queued in [false, true] {
                        let normal = try self.paints(provider: "local", level: .off, dark: dark, queued: queued)
                        for provider in ["claude", "codex", "gemini", "antigravity", "copilot"] {
                            let actual = try self.paints(provider: provider, level: .off, dark: dark, queued: queued)
                            for index in actual.indices {
                                guard actual[index].0 == normal[index].0 else { throw Invalid.fixture("path mismatch") }
                                let tag = "provider=\(provider) path=\(actual[index].0) dark=\(dark) queued=\(queued)"
                                let value = actual[index].1, reference = normal[index].1
                                try self.compare(value.name, reference.name, reason: "OFF_NOTE_NAME_KEPT_PROVIDER_HUE " + tag)
                                try self.compare(value.cardGround, reference.cardGround, reason: "OFF_NOTE_CARD_KEPT_PROVIDER_HUE " + tag)
                                try self.compare(value.railInk, reference.railInk, reason: "OFF_NOTE_RAIL_KEPT_PROVIDER_HUE " + tag)
                                print("OFF_NOTE_PAINT \(tag) name=\(try self.rgb(value.name)) card_seed=\(try self.rgb(value.cardSeed))")
                            }
                        }
                    }
                }
            }
            try result.get()
        }
    }
}
