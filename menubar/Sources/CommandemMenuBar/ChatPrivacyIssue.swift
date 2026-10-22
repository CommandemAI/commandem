import Foundation

enum ChatPrivacyIssueKind: String, Decodable {
    case blocked
    case reviewRequired = "review_required"
    case checkFailed = "check_failed"
}

enum ChatPrivacyIssuePhase: String, Decodable {
    case startup, turn, steer, continuation
    // Presentation-only sentinel, never emitted as a canonical wire phase.
    case unknown
}

/// Presentation of one refused request, never permission or retry authority.
/// Only closed categories survive the wire boundary; raw diagnostic text is
/// intentionally absent from this value.
struct ChatPrivacyIssueOccurrence: Identifiable, Equatable {
    let id: UUID
    let kind: ChatPrivacyIssueKind
    let phase: ChatPrivacyIssuePhase
    let auditFailed: Bool
    let imagesNotReattached: Bool

    init(id: UUID = UUID(), kind: ChatPrivacyIssueKind, phase: ChatPrivacyIssuePhase,
         auditFailed: Bool, imagesNotReattached: Bool = false) {
        self.id = id
        self.kind = kind
        self.phase = phase
        self.auditFailed = auditFailed
        self.imagesNotReattached = imagesNotReattached
    }
}

/// Optional metadata must not make an event undecodable. A valid known privacy
/// kind with an unknown phase keeps a conservative generic privacy boundary:
/// no guessed draft restoration and no automatic queue/ready sends. Unknown
/// kinds, missing fields and malformed objects retain legacy handling.
struct ChatPrivacyIssuePayload: Decodable {
    struct Value {
        let kind: ChatPrivacyIssueKind
        let phase: ChatPrivacyIssuePhase
        let auditFailed: Bool
    }
    let value: Value?

    private enum CodingKeys: String, CodingKey {
        case kind, phase
        case auditFailed = "audit_failed"
    }

    init(from decoder: Decoder) throws {
        guard let fields = try? decoder.container(keyedBy: CodingKeys.self),
              let kind = try? fields.decode(ChatPrivacyIssueKind.self, forKey: .kind),
              let rawPhase = try? fields.decode(String.self, forKey: .phase),
              let auditFailed = try? fields.decode(Bool.self, forKey: .auditFailed) else {
            value = nil
            return
        }
        value = Value(kind: kind, phase: ChatPrivacyIssuePhase(rawValue: rawPhase) ?? .unknown, auditFailed: auditFailed)
    }
}
