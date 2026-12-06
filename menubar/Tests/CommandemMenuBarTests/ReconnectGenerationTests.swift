import Foundation
import XCTest
@testable import CommandemMenuBar

/// "Retry now" carries the reconnect generation of the wait it was clicked for
/// (Mission: chat reconnect wire). A click from an earlier wait never resends;
/// an untagged proxy keeps the legacy retry.
@MainActor
final class ReconnectGenerationTests: XCTestCase {
    private func status(_ generation: String) -> CommandemChat.ReconnectStatus {
        .init(reason: "dns", attempt: 1, maxAttempts: 4, retryAt: Date(), generation: generation)
    }

    private func object(_ data: Data?) throws -> [String: Any]? {
        guard let data else { return nil }
        return try JSONSerialization.jsonObject(with: data) as? [String: Any]
    }

    func testCurrentGenerationClickSendsItBesideRetryNow() throws {
        let sent = try XCTUnwrap(object(ReconnectRetry.line(shown: "g1", current: status("g1"))))
        XCTAssertEqual(sent["retry_now"] as? Bool, true)
        XCTAssertEqual(sent["reconnect_generation"] as? String, "g1")
    }

    func testStaleClickFromAnEarlierWaitDoesNotResend() {
        XCTAssertNil(ReconnectRetry.line(shown: "g1", current: status("g2")),
                     "a banner rendered for wait g1 must not skip wait g2")
    }

    func testUntaggedProxyKeepsTheLegacyRetry() throws {
        for shown in [nil, ""] as [String?] {
            let data = try XCTUnwrap(ReconnectRetry.line(shown: shown, current: status("")))
            XCTAssertEqual(String(decoding: data, as: UTF8.self), "{\"retry_now\":true}\n")
        }
    }

    func testNoActiveWaitSendsNothing() {
        XCTAssertNil(ReconnectRetry.line(shown: "g1", current: nil))
        XCTAssertNil(ReconnectRetry.line(shown: nil, current: nil))
    }

    func testReconnectingEventStoresTheLatestGenerationOnly() throws {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"reconnecting","message":"dns","attempt":1,"max_attempts":4,"retry_in_seconds":5,"reconnect_generation":"g1"}"#.utf8))
        XCTAssertEqual(chat.reconnectStatus?.generation, "g1")
        chat.handle(Data(#"{"event":"reconnecting","message":"dns","attempt":2,"max_attempts":4,"retry_in_seconds":5,"reconnect_generation":"g2"}"#.utf8))
        XCTAssertEqual(chat.reconnectStatus?.generation, "g2")
        chat.handle(Data(#"{"event":"reconnecting","message":"dns","attempt":3,"max_attempts":4,"retry_in_seconds":5}"#.utf8))
        XCTAssertEqual(chat.reconnectStatus?.generation, "", "an event without a token is untagged, not the previous token")
    }

    func testWireKeyMatchesTheContractVocabulary() throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract/vocab.json")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        XCTAssertEqual(json["chat_reconnect_generation_field"] as? String, ReconnectRetry.generationField)
    }
}
