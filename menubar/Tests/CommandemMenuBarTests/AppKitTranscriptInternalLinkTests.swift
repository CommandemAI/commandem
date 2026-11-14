import AppKit
import XCTest
@testable import CommandemMenuBar

/// A parsed commandem-msg link can still be unhandled: its message is stale,
/// its action has no callback, or the action name is unknown. Returning false
/// from the actual delegate lets AppKit try its default external URL handling.
/// These calls stop at the delegate return; they never ask AppKit to follow it.
final class AppKitTranscriptInternalLinkTests: XCTestCase {
    private final class Effects {
        var external: [String] = []
        var explanations: [String] = []
    }

    @MainActor
    private func recording(_ body: (Effects) throws -> Void) rethrows {
        let prior = LinkOpen.system
        let effects = Effects()
        LinkOpen.system = LinkOpen.System(
            open: { _, _, _, _ in effects.external.append("open") },
            handler: { _ in effects.external.append("handler"); return nil },
            ask: { _ in effects.external.append("ask"); return .cancel },
            notice: { effects.explanations.append($0) },
            openFile: { _ in effects.external.append("openFile"); return false },
            openWith: { _, _, _ in effects.external.append("openWith") },
            openInEditor: { _, _ in effects.external.append("openInEditor") },
            confirmLaunch: { _ in effects.external.append("confirmLaunch"); return false },
            pickApplication: { effects.external.append("pickApplication"); return nil },
            reveal: { _ in effects.external.append("reveal") },
            copy: { _ in effects.external.append("copy"); return false })
        defer { LinkOpen.system = prior }
        try body(effects)
    }

    @MainActor
    func testUnknownParsedActionIsConsumedAndExplainedWithoutExternalHandoff() throws {
        let id = try XCTUnwrap(UUID(uuidString: "2C21CB5E-E1B4-4DF6-B562-CB203B785E3D"))
        // A long unknown host proves the explanation does not echo an
        // arbitrarily large agent-authored action. Both URL and String values
        // use the same real delegate branch, not a helper-only approximation.
        let url = try XCTUnwrap(URL(string: "commandem-msg://unknown-" + String(repeating: "x", count: 512) + "/" + id.uuidString))
        XCTAssertNotNil(TranscriptDoc.parseLink(url), "delivery witness: this reaches parsed-action dispatch")
        let coordinator = AppKitTranscriptView.Coordinator()
        recording { effects in
            let links: [Any] = [url, url.absoluteString]
            for link in links {
                XCTAssertTrue(coordinator.textView(NSTextView(), clickedOnLink: link, at: 0),
                              "unknown parsed actions must not fall through to AppKit")
            }
            XCTAssertEqual(effects.explanations, Array(repeating: "Commandem has no action for this link (commandem-msg).", count: 2))
            XCTAssertTrue(effects.explanations.allSatisfy { $0.count < 220 }, "the explanation is bounded")
            XCTAssertTrue(effects.external.isEmpty, "no system handoff, chooser, clipboard or launch is attempted")
        }
    }

    @MainActor
    func testStaleParsedActionIsConsumedAndExplainedWithoutExternalHandoff() throws {
        let id = try XCTUnwrap(UUID(uuidString: "6DFA3A93-B011-4B4A-BD01-1C5793012B36"))
        let url = TranscriptDoc.linkURL(action: "copy", message: id)
        XCTAssertEqual(TranscriptDoc.parseLink(url)?.action, "copy", "delivery witness: a recognized action with a missing message")
        let coordinator = AppKitTranscriptView.Coordinator()
        recording { effects in
            XCTAssertTrue(coordinator.textView(NSTextView(), clickedOnLink: url, at: 0),
                          "stale actions must not fall through to AppKit")
            XCTAssertEqual(effects.explanations, ["Commandem has no action for this link (commandem-msg)."])
            XCTAssertTrue(effects.external.isEmpty)
        }
    }

    @MainActor
    func testHandledParsedActionStillRunsWithoutARefusalOrExternalHandoff() throws {
        let id = try XCTUnwrap(UUID(uuidString: "21E182BD-9E13-4A1B-97C1-CC2D79DD68AF"))
        let url = TranscriptDoc.linkURL(action: "fold", message: id)
        let coordinator = AppKitTranscriptView.Coordinator()
        recording { effects in
            XCTAssertFalse(coordinator.expanded.contains(id))
            XCTAssertTrue(coordinator.textView(NSTextView(), clickedOnLink: url, at: 0))
            XCTAssertTrue(coordinator.expanded.contains(id), "healthy opposite: actual fold dispatch still runs")
            XCTAssertTrue(effects.explanations.isEmpty)
            XCTAssertTrue(effects.external.isEmpty)
        }
    }
}
