import Foundation

/// Decode the integer strictly: NSNumber bridging must not treat JSON `true`
/// as schema version 1.
struct CollaborationContractVersion: Decodable {
    let schemaVersion: Int
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version" }
}

/// Confirms the shared CLI's content-free delivery result, not just its exit
/// code. This does not grant write authority or reimplement provider policy.
struct ReviewedCollaborationDelivery: Decodable {
    let schemaVersion: Int
    let operationID: String
    let bindingID: String
    let state: String
    let previewDigest: String
    let reviewDigest: String
    let remoteID: String?
    let remoteRevision: String?

    enum CodingKeys: String, CodingKey {
        case state
        case schemaVersion = "schema_version"
        case operationID = "operation_id"
        case bindingID = "binding_id"
        case previewDigest = "preview_digest"
        case reviewDigest = "review_digest"
        case remoteID = "remote_id"
        case remoteRevision = "remote_revision"
    }

    static func confirmed(response: String, resultKey: String, bindingID: String,
                          previewDigest: String, reviewDigest: String) throws -> Self {
        guard let data = response.data(using: .utf8),
              let version = try? JSONDecoder().decode(CollaborationContractVersion.self, from: data),
              version.schemaVersion == 1,
              let envelope = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              envelope["action"] as? String == "apply",
              let payload = envelope[resultKey] as? [String: Any],
              let encoded = try? JSONSerialization.data(withJSONObject: payload),
              let result = try? JSONDecoder().decode(Self.self, from: encoded),
              result.schemaVersion == 1,
              !result.operationID.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        else { throw ReviewedCollaborationDeliveryError.invalidResult }

        guard !bindingID.isEmpty, !previewDigest.isEmpty, !reviewDigest.isEmpty,
              result.bindingID == bindingID, result.previewDigest == previewDigest,
              result.reviewDigest == reviewDigest
        else { throw ReviewedCollaborationDeliveryError.mismatchedReview }

        switch result.state {
        case "done":
            guard let remoteID = result.remoteID, let revision = result.remoteRevision,
                  !remoteID.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                  !revision.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            else { throw ReviewedCollaborationDeliveryError.invalidResult }
            return result
        case "queued", "executing", "retry", "failed":
            throw ReviewedCollaborationDeliveryError.notCompleted(result.state)
        default:
            throw ReviewedCollaborationDeliveryError.invalidResult
        }
    }
}

enum ReviewedCollaborationDeliveryError: LocalizedError {
    case invalidResult
    case mismatchedReview
    case notCompleted(String)

    var errorDescription: String? {
        switch self {
        case .invalidResult:
            return "Delivery was not confirmed by a valid versioned result. Your draft and reviewed plan are preserved."
        case .mismatchedReview:
            return "The delivery result does not match this reviewed destination and content. Your draft and reviewed plan are preserved."
        case let .notCompleted(state):
            return "Delivery is \(state), not complete. Your draft and reviewed plan are preserved."
        }
    }
}
