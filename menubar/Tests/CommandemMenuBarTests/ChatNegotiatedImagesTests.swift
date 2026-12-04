import Foundation
import XCTest
@testable import CommandemMenuBar

/// The composer's image picker and paste key off CommandemChat.supportsAction("images").
/// ACP peers (Grok, configured ACP, watched Gemini) only learn whether they accept
/// images after `initialize`, so the engine publishes a session-scoped
/// {"event":"capabilities","images_available":bool} event (internal/agents
/// acp_peer_images.go). The app must project it, and revoke it on disconnect.
final class ChatNegotiatedImagesTests: XCTestCase {
    @MainActor func testNegotiatedImagesEnableThenRevokeForTheSameProvider() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"grok","capabilities":["interrupt"]}"#.utf8))
        XCTAssertFalse(chat.supportsAction("images", agent: "grok"), "no negotiation yet")

        chat.handle(Data(#"{"event":"capabilities","provider":"grok","session_id":"s1","images_available":true}"#.utf8))
        XCTAssertTrue(chat.supportsAction("images", agent: "grok"), "peer advertised image input")
        XCTAssertFalse(chat.supportsAction("compact", agent: "grok"), "only images is projected")

        chat.handle(Data(#"{"event":"capabilities","provider":"grok","session_id":"s1","images_available":false}"#.utf8))
        XCTAssertFalse(chat.supportsAction("images", agent: "grok"), "an explicit false revokes it")
    }

    @MainActor func testAnotherProvidersCapabilityEventIsIgnored() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"grok","capabilities":["interrupt"]}"#.utf8))
        chat.handle(Data(#"{"event":"capabilities","provider":"gemini","images_available":true}"#.utf8))
        XCTAssertFalse(chat.supportsAction("images", agent: "grok"))
        XCTAssertFalse(chat.supportsAction("images", agent: "gemini"))
    }

    @MainActor func testMissingFlagAndNewHelloDoNotKeepStaleNegotiation() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"grok","capabilities":["interrupt"]}"#.utf8))
        chat.handle(Data(#"{"event":"capabilities","provider":"grok","images_available":true}"#.utf8))
        // An event without the flag changes nothing.
        chat.handle(Data(#"{"event":"capabilities","provider":"grok"}"#.utf8))
        XCTAssertTrue(chat.supportsAction("images", agent: "grok"))
        // A new process spawn describes itself afresh.
        chat.handle(Data(#"{"event":"hello","provider":"grok","capabilities":["interrupt"]}"#.utf8))
        XCTAssertFalse(chat.supportsAction("images", agent: "grok"))
    }

    @MainActor func testStaticallyAdvertisedImagesStillWork() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"codex","capabilities":["interrupt","images"]}"#.utf8))
        XCTAssertTrue(chat.supportsAction("images", agent: "codex"))
    }
}
