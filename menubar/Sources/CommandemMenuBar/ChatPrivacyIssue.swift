import Foundation

enum ChatPrivacyIssueKind: String, Decodable {
    case blocked
    case reviewRequired = "review_required"
    case checkFailed = "check_failed"
}

enum ChatPrivacyIssuePhase: String, Decodable {
    case startup, turn, steer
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

/// Optional metadata must not make a legacy event undecodable. Unknown kinds,
/// phases, missing fields and malformed objects all retain legacy handling.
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
              let phase = try? fields.decode(ChatPrivacyIssuePhase.self, forKey: .phase),
              let auditFailed = try? fields.decode(Bool.self, forKey: .auditFailed) else {
            value = nil
            return
        }
        value = Value(kind: kind, phase: phase, auditFailed: auditFailed)
    }
}
