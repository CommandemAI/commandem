import Foundation
import XCTest
@testable import CommandemMenuBar

final class ChatRecoveryIdentityTests: XCTestCase {
    private let digestA = String(repeating: "a", count: 64)
    private let digestB = String(repeating: "b", count: 64)

    private func node(_ bytes: Data) throws -> SavedDeliveryJSON.Node {
        try SavedDeliveryJSON(data: bytes, limit: 1 << 20, numberDomain: .unsignedUInt64).root
    }
    private func node(_ text: String) throws -> SavedDeliveryJSON.Node { try node(Data(text.utf8)) }
    private func scope(_ project: String = "synthetic-project") -> ChatRecoveryScope {
        .init(namespace: "synthetic-namespace", project: project, tab: "synthetic-tab", provider: "codex",
              account: "synthetic-account", home: "synthetic-home", privacy: "standard")
    }
    private func intent(payload: Data = Data("{\"text\":\"synthetic\"}".utf8),
                        ordinal: UInt64 = 1, requestID: String = "synthetic-request",
                        encoding: String = ChatRecoveryPreparedIntent.encodingID,
                        digest: String? = nil, disposition: ChatRecoveryPreparedIntent.Disposition = .new,
                        receipt: ChatRecoveryPreparedIntent.AdmissionReceipt? = nil,
                        innerFrameBytes: UInt64 = 203) -> ChatRecoveryPreparedIntent {
        .init(payload: payload, encoding: encoding, digest: digest ?? ChatRecoveryPreparedIntent.payloadDigest(payload),
              ordinal: ordinal, requestID: requestID, kind: .userInput, disposition: disposition,
              preparationGeneration: 1, innerFrameBytes: innerFrameBytes, admissionReceipt: receipt)
    }

    func testScopeAndEpochUseExactUTF8RatherThanUnicodeCanonicalEquivalence() throws {
        let composed = "caf\u{e9}"
        let decomposed = "cafe\u{301}"
        XCTAssertEqual(composed, decomposed, "opposed control: Swift String equality canonicalizes")
        XCTAssertNotEqual(scope(composed), scope(decomposed))
        let left = ChatRecoveryBinding(scope: scope(), epoch: composed)
        let right = ChatRecoveryBinding(scope: scope(), epoch: decomposed)
        XCTAssertNotEqual(left, right)
        XCTAssertEqual(try ChatRecoveryScope.decode(node(JSONEncoder().encode(scope(decomposed)))), scope(decomposed))
        let decoded = try ChatRecoveryBinding.decode(node(JSONEncoder().encode(right)))
        XCTAssertTrue(decoded.epoch.utf8.elementsEqual(decomposed.utf8))
    }

    func testScopeMatchesGoWhitespaceAndByteLimitsWithoutTrimming() throws {
        let preserved = scope(" \u{85}synthetic\u{3000} ")
        try preserved.validate()
        let decoded = try ChatRecoveryScope.decode(node(JSONEncoder().encode(preserved)))
        XCTAssertTrue(decoded.project.utf8.elementsEqual(preserved.project.utf8))
        for blank in ["", " \t\r\n", "\u{85}\u{1680}\u{2007}\u{2028}\u{3000}"] {
            XCTAssertThrowsError(try scope(blank).validate())
        }
        try scope(String(repeating: "x", count: 256)).validate()
        XCTAssertThrowsError(try scope(String(repeating: "é", count: 129)).validate())
        // Epoch has the Go consumer's nonempty byte bound, not Scope's trim rule.
        try ChatRecoveryBinding(scope: scope(), epoch: " ").validate()
    }

    func testClosedObjectsRejectUnknownNestedDuplicateMissingAndNullFields() throws {
        let encoded = try JSONEncoder().encode(ChatRecoveryBinding(scope: scope(), epoch: "synthetic-epoch"))
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        var nested = try XCTUnwrap(object["scope"] as? [String: Any])
        nested["extra"] = "unmodeled"; object["scope"] = nested
        XCTAssertThrowsError(try ChatRecoveryBinding.decode(node(JSONSerialization.data(withJSONObject: object))))
        let duplicate = "{\"scope\":{\"namespace\":\"n\",\"namespace\":\"other\"},\"epoch\":\"e\"}"
        XCTAssertThrowsError(try node(duplicate))
        XCTAssertThrowsError(try ChatRecoveryBinding.decode(node("{\"scope\":null,\"epoch\":\"e\"}")))
        XCTAssertThrowsError(try ChatRecoveryBinding.decode(node("{\"epoch\":\"e\"}")))
        object = try XCTUnwrap(JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        object["extra"] = true
        XCTAssertThrowsError(try ChatRecoveryBinding.decode(node(JSONSerialization.data(withJSONObject: object))))
    }

    func testAcknowledgementPreservesFullUInt64AndCommittedOffsetZero() throws {
        let subject = ChatRecoveryAcknowledgement(epoch: "synthetic-epoch", generation: .max,
            batchID: .max, offset: .max, checkpointDigest: digestA)
        XCTAssertEqual(try ChatRecoveryAcknowledgement.decode(node(JSONEncoder().encode(subject))), subject)
        let zero = ChatRecoveryAcknowledgement(epoch: "synthetic-epoch", generation: 1,
            batchID: 1, offset: 0, checkpointDigest: digestA)
        XCTAssertEqual(try ChatRecoveryAcknowledgement.decode(node(JSONEncoder().encode(zero))), zero)
        for spelling in ["-1", "true", "null", "1.0", "1e0", "18446744073709551616"] {
            let raw = "{\"epoch\":\"e\",\"generation\":1,\"batch_id\":1,\"offset\":\(spelling),\"checkpoint_digest\":\"\(digestA)\"}"
            XCTAssertThrowsError(try ChatRecoveryAcknowledgement.decode(node(raw)))
        }
        XCTAssertThrowsError(try ChatRecoveryAcknowledgement(epoch: "e", generation: 0,
            batchID: 1, offset: 0, checkpointDigest: digestA).validate())
        XCTAssertThrowsError(try ChatRecoveryAcknowledgement(epoch: "e", generation: 1,
            batchID: 0, offset: 0, checkpointDigest: digestA).validate())
    }

    func testOriginalAckDigestRemainsD1WhileIndependentLocalReceiptBecomesD2() throws {
        let acknowledgement = ChatRecoveryAcknowledgement(epoch: "e", generation: 1,
            batchID: 1, offset: 0, checkpointDigest: digestA)
        let originalBytes = try JSONEncoder().encode(acknowledgement)
        let laterLocalDigest = digestB
        XCTAssertNotEqual(acknowledgement.checkpointDigest, laterLocalDigest)
        let restored = try ChatRecoveryAcknowledgement.decode(node(originalBytes))
        XCTAssertEqual(restored, acknowledgement)
        XCTAssertEqual(restored.checkpointDigest, digestA)
        XCTAssertEqual(restored.offset, 0)
    }

    func testPreparedIntentRetainsExactOpaqueBytesWithoutCodecOrAdmissionAuthority() throws {
        // Intentionally not a Go codec fixed point. A pure persisted value must
        // neither rewrite it nor pretend its hash establishes wire stability.
        let payload = Data(" {\"text\":\"line\u{2028}separator\",\"n\":1.00} ".utf8)
        let subject = intent(payload: payload, ordinal: .max)
        let restored = try ChatRecoveryPreparedIntent.decode(node(JSONEncoder().encode(subject)))
        XCTAssertEqual(restored, subject)
        XCTAssertEqual(restored.payload, payload)
        XCTAssertEqual(restored.ordinal, .max)
        XCTAssertEqual(restored.preparationGeneration, 1)
        XCTAssertEqual(restored.innerFrameBytes, 203)
        XCTAssertNil(restored.admissionReceipt)
    }

    func testPreparedIntentRefusesCorruptionUnknownEncodingAndInvalidRequestOrOrdinal() throws {
        XCTAssertThrowsError(try intent(digest: digestA).validate())
        XCTAssertThrowsError(try intent(encoding: "unknown").validate())
        XCTAssertThrowsError(try intent(ordinal: 0).validate())
        XCTAssertThrowsError(try intent(requestID: "").validate())
        XCTAssertThrowsError(try intent(requestID: "nonprintable\n").validate())
        XCTAssertThrowsError(try intent(requestID: "é").validate())
        XCTAssertThrowsError(try intent(requestID: String(repeating: "x", count: 129)).validate())
        try intent(requestID: " " + String(repeating: "~", count: 127)).validate()
        XCTAssertThrowsError(try intent(payload: Data()).validate())
        // Direct construction is checked on encode as well as on decode.
        XCTAssertThrowsError(try JSONEncoder().encode(intent(digest: digestB)))
    }

    func testHistoricalInnerFrameMetadataMustStrictlyExceedPayloadBytes() throws {
        let payload = Data("{\"text\":\"synthetic\"}".utf8)
        let count = UInt64(payload.count)
        for impossible in [UInt64(0), UInt64(1), count - 1, count] {
            let subject = intent(payload: payload, innerFrameBytes: impossible)
            XCTAssertThrowsError(try subject.validate())
            XCTAssertThrowsError(try JSONEncoder().encode(subject))
        }
        // This is only a necessary historical consistency bound. Neither this
        // value nor decoding it proves the actual Go frame or current wire fit.
        let minimallyConsistent = intent(payload: payload, innerFrameBytes: count + 1)
        XCTAssertEqual(try ChatRecoveryPreparedIntent.decode(node(JSONEncoder().encode(minimallyConsistent))), minimallyConsistent)
        try intent(payload: payload, innerFrameBytes: 203).validate()
    }

    func testPreparedCanonicalBase64AndRecursiveReceiptMembership() throws {
        let subject = intent()
        let encoded = try JSONEncoder().encode(subject)
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        let canonical = try XCTUnwrap(object["payload_base64"] as? String)
        for changed in [canonical + "\n", canonical.replacingOccurrences(of: "=", with: ""), "!!!!"] where changed != canonical {
            object["payload_base64"] = changed
            XCTAssertThrowsError(try ChatRecoveryPreparedIntent.decode(node(JSONSerialization.data(withJSONObject: object))))
        }
        object = try XCTUnwrap(JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        object["admission_receipt"] = ["epoch": "e", "generation": 2, "request_id": subject.requestID,
            "ordinal": 1, "digest": subject.digest, "duplicate": false, "extra": true] as [String: Any]
        XCTAssertThrowsError(try ChatRecoveryPreparedIntent.decode(node(JSONSerialization.data(withJSONObject: object))))
        object.removeValue(forKey: "admission_receipt"); object["kind"] = "unmodeled_producer"
        XCTAssertThrowsError(try ChatRecoveryPreparedIntent.decode(node(JSONSerialization.data(withJSONObject: object))))
    }

    func testReceiptMatchesExactIntentAndDispositionWithoutRebindingPreparationGeneration() throws {
        let subject = intent()
        let receipt = ChatRecoveryPreparedIntent.AdmissionReceipt(epoch: "synthetic-epoch", generation: 2,
            requestID: subject.requestID, ordinal: 1, digest: subject.digest, duplicate: true)
        let reconciled = intent(disposition: .reconcile, receipt: receipt)
        XCTAssertEqual(try ChatRecoveryPreparedIntent.decode(node(JSONEncoder().encode(reconciled))), reconciled)
        XCTAssertEqual(reconciled.preparationGeneration, 1)
        XCTAssertEqual(reconciled.admissionReceipt?.generation, 2)
        XCTAssertThrowsError(try intent(disposition: .new, receipt: receipt).validate())
        for mismatched in [
            ChatRecoveryPreparedIntent.AdmissionReceipt(epoch: "e", generation: 2, requestID: "other", ordinal: 1, digest: subject.digest, duplicate: true),
            ChatRecoveryPreparedIntent.AdmissionReceipt(epoch: "e", generation: 2, requestID: subject.requestID, ordinal: 2, digest: subject.digest, duplicate: true),
            ChatRecoveryPreparedIntent.AdmissionReceipt(epoch: "e", generation: 2, requestID: subject.requestID, ordinal: 1, digest: digestB, duplicate: true)
        ] {
            XCTAssertThrowsError(try intent(disposition: .reconcile, receipt: mismatched).validate())
        }
    }
}
