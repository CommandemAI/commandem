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
        XCTAssertNil(chat.negotiatedImages)
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"acp:fake""#))
        XCTAssertEqual(chat.negotiatedImages, true)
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
        XCTAssertNil(plain.negotiatedImages, "absence is never recorded as true")
        let other = session("antigravity")
        XCTAssertFalse(other.supportsAction("images", agent: "antigravity"), "a peer that does not negotiate stays static")
    }

    @MainActor func testStaleSessionOrProviderIsIgnored() {
        let chat = session()
        // Main scopes by provider and the first negotiated session; a stale
        // session id alone is not rejected (see ChatNegotiatedImagesTests).
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"grok""#))
        XCTAssertNil(chat.negotiatedImages)
    }

    @MainActor func testReconnectAndNewSessionResetToStatic() {
        let chat = session()
        chat.handle(caps(#""images_available":true,"session_id":"s1","provider":"acp:fake""#))
        chat.handle(Data(#"{"event":"hello","provider":"acp:fake","capabilities":["interrupt"]}"#.utf8))
        XCTAssertNil(chat.negotiatedImages, "a respawn drops the prior grant")
    }

    @MainActor func testUnknownEventIsIgnored() {
        let chat = session()
        chat.handle(Data(#"{"event":"capabilities_v9","images_available":true}"#.utf8))
        XCTAssertNil(chat.negotiatedImages)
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
        XCTAssertTrue(chat.supportsAction("images", agent: "gemini"), "unknown again, so staging is allowed")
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

    // First-turn negotiation: the peer answers only after the first send, so
    // an unknown answer must allow staging instead of refusing up front.
    @MainActor func testUnknownNegotiatingPeersAllowImagesButOthersStayStatic() {
        for provider in ["acp:fake", "grok", "gemini"] {
            let chat = session(provider)
            XCTAssertNil(chat.negotiatedImages)
            XCTAssertTrue(chat.supportsAction("images", agent: provider), provider)
            XCTAssertTrue(ComposerChatState(chat).supports("images", agent: provider), provider)
        }
        for provider in ["antigravity", "local"] {
            let chat = session(provider)
            XCTAssertFalse(chat.supportsAction("images", agent: provider), provider)
        }
    }

    @MainActor func testDeclineAfterUnknownStillRefusesWithTheNotice() {
        let chat = session()
        XCTAssertTrue(chat.supportsAction("images", agent: "acp:fake"))
        chat.handle(caps(#""images_available":false,"session_id":"s1","provider":"acp:fake""#))
        XCTAssertFalse(chat.supportsAction("images", agent: "acp:fake"))
        XCTAssertFalse(CommandemChat.imagesDeclinedNotice.contains("\u{2014}"))
    }

    @MainActor func testTextFallbackNoticeIsShownAsIs() {
        let chat = session()
        let text = "This agent does not accept images. Sent the text only."
        chat.handle(Data(#"{"event":"notice","session_id":"s1","text":"\#(text)"}"#.utf8))
        XCTAssertEqual(chat.notice, text)
    }

    @MainActor func testImageOnlyDeclineRestoresTextAndImageKeyedOnBlockedSend() {
        let chat = session()
        chat.seedSentTurnForTesting(text: "look at this", images: ["b64-image"])
        // Different prose on purpose: the class and the pending image decide.
        chat.handle(Data(#"{"event":"error","error_class":"blocked_send","message":"peer said no"}"#.utf8))
        XCTAssertEqual(chat.pendingImages, ["b64-image"])
        XCTAssertEqual(chat.pendingDraft, "look at this")
        XCTAssertEqual(chat.notice, "This agent does not accept images, so nothing was sent.")
        XCTAssertFalse(chat.busy)
        XCTAssertNil(chat.lastError, "restored, not a generic red error")
        XCTAssertFalse(chat.messages.contains { $0.role == "user" && $0.text == "look at this" },
                       "the unsent bubble is taken back")
    }

    @MainActor func testBlockedSendWithoutAPendingImageKeepsTheOrdinaryError() {
        let chat = session()
        chat.seedSentTurnForTesting(text: "text only", images: [])
        chat.handle(Data(#"{"event":"error","error_class":"blocked_send","message":"some other refusal"}"#.utf8))
        XCTAssertTrue(chat.pendingImages.isEmpty)
        XCTAssertNil(chat.pendingDraft)
        XCTAssertNotNil(chat.lastError)
    }

    @MainActor func testNonBlockedSendErrorWithAnImageKeepsTheOrdinaryError() {
        let chat = session()
        chat.seedSentTurnForTesting(text: "look", images: ["b64-image"])
        chat.handle(Data(#"{"event":"error","error_class":"turn_failed","message":"This agent does not accept images"}"#.utf8))
        XCTAssertTrue(chat.pendingImages.isEmpty, "prose alone never triggers the restore")
        XCTAssertNotNil(chat.lastError)
    }
}
