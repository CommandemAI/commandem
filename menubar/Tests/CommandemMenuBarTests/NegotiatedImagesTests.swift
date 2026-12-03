import XCTest
@testable import CommandemMenuBar

/// The negotiated per-session images value (draft `capabilities` event) beats
/// the static hello only once it arrives, for the session and provider it names.
final class NegotiatedImagesTests: XCTestCase {
    @MainActor private func session(_ provider: String = "acp:fake", caps: String = #"["interrupt"]"#,
                                    sid: String = "s1") -> CommandemChat {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"\#(provider)","capabilities":\#(caps)}"#.utf8))
        chat.handle(Data(#"{"event":"session","session_id":"\#(sid)"}"#.utf8))
        return chat
    }
    private func caps(_ extra: String) -> Data {
        Data(#"{"event":"capabilities",\#(extra)}"#.utf8)
    }

    @MainActor func testNegotiatedTrueAllowsImages() {
        let chat = session()
        XCTAssertFalse(chat.supportsAction("images", agent: "acp:fake"))
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"acp:fake""#))
        XCTAssertTrue(chat.supportsAction("images", agent: "acp:fake"))
        XCTAssertTrue(ComposerChatState(chat).supports("images", agent: "acp:fake"))
    }

    @MainActor func testNegotiatedFalseRefusesEvenWhenHelloAdvertisedImages() {
        let chat = session(caps: #"["interrupt","images"]"#)
        XCTAssertTrue(chat.supportsAction("images", agent: "acp:fake"))
        chat.handle(caps(#""images_available":false,"session_id":"s1","provider":"acp:fake""#))
        XCTAssertFalse(chat.supportsAction("images", agent: "acp:fake"))
        XCTAssertFalse(ComposerChatState(chat).supports("images", agent: "acp:fake"))
    }

    @MainActor func testNoNegotiationKeepsStaticBehaviorAndAbsenceIsNotTrue() {
        let chat = session(caps: #"["interrupt","images"]"#)
        XCTAssertTrue(chat.supportsAction("images", agent: "acp:fake"))
        chat.handle(caps(#""session_id":"s1","provider":"acp:fake""#)) // no images_available
        XCTAssertTrue(chat.supportsAction("images", agent: "acp:fake"), "static hello still applies")
        let plain = session()
        plain.handle(caps(#""session_id":"s1","provider":"acp:fake""#))
        XCTAssertFalse(plain.supportsAction("images", agent: "acp:fake"), "absence is never true")
    }

    @MainActor func testStaleSessionOrProviderIsIgnored() {
        let chat = session()
        // Main scopes by provider and the first negotiated session; a stale
        // session id alone is not rejected (see ChatNegotiatedImagesTests).
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"grok""#))
        XCTAssertFalse(chat.supportsAction("images", agent: "acp:fake"))
    }

    @MainActor func testReconnectAndNewSessionResetToStatic() {
        let chat = session()
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"acp:fake""#))
        chat.handle(Data(#"{"event":"hello","provider":"acp:fake","capabilities":["interrupt"]}"#.utf8))
        XCTAssertFalse(chat.supportsAction("images", agent: "acp:fake"), "a respawn drops the prior grant")
    }

    @MainActor func testUnknownEventIsIgnored() {
        let chat = session()
        chat.handle(Data(#"{"event":"capabilities_v9","images_available":true}"#.utf8))
        XCTAssertFalse(chat.supportsAction("images", agent: "acp:fake"))
    }

    @MainActor func testGeminiPerTurnPeerClaimIsUnknownAgainOnTheNextTurn() {
        let chat = session("gemini", caps: #"["interrupt"]"#)
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"gemini""#))
        XCTAssertTrue(chat.supportsAction("images", agent: "gemini"))
        chat.handle(caps(#""images_available":false,"session_id":"s1","provider":"gemini""#)) // peer closed
        XCTAssertFalse(chat.supportsAction("images", agent: "gemini"))
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"gemini""#))
        chat.send("next turn")
        XCTAssertNil(chat.negotiatedImages, "unknown until the next turn's event")
        XCTAssertFalse(chat.supportsAction("images", agent: "gemini"), "static hello answer again")
    }

    @MainActor func testLateRevokeDoesNotDisturbReconnectProgress() {
        let chat = session()
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"acp:fake""#))
        chat.handle(Data(#"{"event":"reconnecting","message":"synthetic reconnect","attempt":1,"max_attempts":3,"retry_in_seconds":5}"#.utf8))
        XCTAssertNotNil(chat.reconnectStatus)
        chat.handle(caps(#""images_available":false,"session_id":"s1","provider":"acp:fake""#))
        XCTAssertNotNil(chat.reconnectStatus, "metadata must not clear reconnect progress")
        XCTAssertEqual(chat.negotiatedImages, false)
    }

    /// Pinned to the Go producer's contract fixture (same file the Go and
    /// generated clients use), so a key or type drift fails here too.
    @MainActor func testContractFixtureFalseIsHonored() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/fixtures/chat_event/capabilities_false.json")
        let fixture = try Data(contentsOf: url)
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"acp:fixture","capabilities":["interrupt","images"]}"#.utf8))
        chat.handle(Data(#"{"event":"session","session_id":"synthetic-session"}"#.utf8))
        XCTAssertTrue(chat.supportsAction("images", agent: "acp:fixture"))
        chat.handle(fixture)
        XCTAssertEqual(chat.negotiatedImages, false)
        XCTAssertFalse(chat.supportsAction("images", agent: "acp:fixture"))
    }

    @MainActor func testSessionIDKeyIsAlsoAccepted() {
        let chat = session()
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"acp:fake""#))
        XCTAssertTrue(chat.supportsAction("images", agent: "acp:fake"))
    }
}
