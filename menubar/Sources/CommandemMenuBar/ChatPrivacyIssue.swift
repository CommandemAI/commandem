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

/// The gate's decision branch for a refusal (privacy_decision_causes). Closed
/// vocabulary; an unrecognised value decodes to nil and reads as a generic
/// refusal.
enum ChatPrivacyRefusalCause: String, CaseIterable, Decodable {
    case satisfied
    case credential
    case minimumPosture = "minimum_posture"
    case classificationPosture = "classification_posture"
    case restrictedContext = "restricted_context"
    case providerPosture = "provider_posture"
    case sensitiveCategories = "sensitive_categories"
    case sensitiveFindings = "sensitive_findings"
    case strictMode = "strict_mode"
}

/// Presentation of one refused request, never permission or retry authority.
/// Only closed categories survive the wire boundary; raw diagnostic text is
/// intentionally absent from this value.
struct ChatPrivacyIssueOccurrence: Identifiable, Equatable {
    /// Where an owner's (owner request) stands. Only the owner's click moves it
    /// off `.idle`; nothing in the app acknowledges on its own.
    enum AckState: Equatable { case idle, waiting, refused }

    let id: UUID
    let kind: ChatPrivacyIssueKind
    let phase: ChatPrivacyIssuePhase
    let auditFailed: Bool
    let imagesNotReattached: Bool
    /// The gate's name for this refusal, used only to acknowledge exactly it.
    var occurrenceID: String? = nil
    /// The gate accepts an acknowledgement for this refusal.
    var ackable = false
    /// Finding kinds (never values).
    var kinds: [String] = []
    var ruleID: PrivacyRuleID? = nil
    var ruleSource: PrivacyRuleSource? = nil
    var authorship: ChatPrivacyAuthorship? = nil
    var cause: ChatPrivacyRefusalCause? = nil
    /// The refused message is still held by this chat, so it can be sent again
    /// unchanged. False when the app cannot name the exact message.
    var canResend = false
    var ackState: AckState = .idle

    init(id: UUID = UUID(), kind: ChatPrivacyIssueKind, phase: ChatPrivacyIssuePhase,
         auditFailed: Bool, imagesNotReattached: Bool = false) {
        self.id = id
        self.kind = kind
        self.phase = phase
        self.auditFailed = auditFailed
        self.imagesNotReattached = imagesNotReattached
    }

    /// "Send anyway" is offered only when the gate will accept the answer AND
    /// the exact refused message can be sent again.
    var offersSendAnyway: Bool { ackable && occurrenceID != nil && canResend }

    /// One plain sentence saying why this was not sent, chosen locally from
    /// closed values. Nil when nothing more specific than the title is known.
    var reason: String? {
        switch cause {
        case .credential:
            return "It looks like it contains a credential (a key, token or password). Commandem never sends those. Remove it and send again."
        case .strictMode:
            return "Strict Privacy only sends to a local or no-training provider, and this chat's provider is neither."
        case .minimumPosture, .classificationPosture, .restrictedContext, .providerPosture:
            return "This project is marked confidential or restricted, and this chat's provider does not meet its data-use requirement."
        case .sensitiveCategories:
            return "This project declares sensitive data categories, so each start needs your OK."
        case .sensitiveFindings, .satisfied, nil:
            break
        }
        if let ruleID {
            switch ruleID {
            case .ownerAsk, .ownerBlock, .otherAsk, .otherBlock:
                var text = ruleID.explanation
                if let ruleSource { text += " This comes from \(ruleSource.explanation)." }
                return text
            case .ownerLabel, .coveredValue, .logOnlyDefault, .postureSatisfiedLabel:
                break
            }
        }
        if !kinds.isEmpty {
            return "It contains \(PrivacyFindingKind.list(kinds)), which this project asks to review before sending."
        }
        return nil
    }
}

/// Optional metadata must not make an event undecodable. A valid known privacy
/// kind with an unknown phase keeps a conservative generic privacy boundary:
/// no guessed draft restoration and no automatic queue/ready sends. Unknown
/// kinds, missing fields and malformed objects retain legacy handling. The
/// additive fields are each optional and each validated on their own.
struct ChatPrivacyIssuePayload: Decodable {
    struct Value {
        let kind: ChatPrivacyIssueKind
        let phase: ChatPrivacyIssuePhase
        let auditFailed: Bool
        var occurrenceID: String? = nil
        var ackable = false
        var kinds: [String] = []
        var ruleID: PrivacyRuleID? = nil
        var ruleSource: PrivacyRuleSource? = nil
        var authorship: ChatPrivacyAuthorship? = nil
        var cause: ChatPrivacyRefusalCause? = nil
    }
    let value: Value?

    private enum CodingKeys: String, CodingKey {
        case kind, phase, ackable, categories, authorship, cause
        case auditFailed = "audit_failed"
        case occurrenceID = "occurrence_id"
        case ruleID = "rule_id"
        case ruleSource = "rule_source"
    }

    init(from decoder: Decoder) throws {
        guard let fields = try? decoder.container(keyedBy: CodingKeys.self),
              let kind = try? fields.decode(ChatPrivacyIssueKind.self, forKey: .kind),
              let rawPhase = try? fields.decode(String.self, forKey: .phase),
              let auditFailed = try? fields.decode(Bool.self, forKey: .auditFailed) else {
            value = nil
            return
        }
        var decoded = Value(kind: kind, phase: ChatPrivacyIssuePhase(rawValue: rawPhase) ?? .unknown, auditFailed: auditFailed)
        if let occurrence = try? fields.decode(String.self, forKey: .occurrenceID), Self.validOccurrenceID(occurrence) {
            decoded.occurrenceID = occurrence
        }
        // An acknowledgement needs something to name: no id, not ackable.
        decoded.ackable = ((try? fields.decode(Bool.self, forKey: .ackable)) ?? false) && decoded.occurrenceID != nil
        decoded.kinds = ChatPrivacyLabelPayload.kinds((try? fields.decode([String].self, forKey: .categories)) ?? [])
        decoded.ruleID = (try? fields.decode(String.self, forKey: .ruleID)).flatMap(PrivacyRuleID.init(rawValue:))
        decoded.ruleSource = (try? fields.decode(String.self, forKey: .ruleSource)).flatMap(PrivacyRuleSource.init(rawValue:))
        decoded.authorship = (try? fields.decode(String.self, forKey: .authorship)).flatMap(ChatPrivacyAuthorship.init(rawValue:))
        decoded.cause = (try? fields.decode(String.self, forKey: .cause)).flatMap(ChatPrivacyRefusalCause.init(rawValue:))
        value = decoded
    }

    /// "po-" and 24 lowercase hex digits, exactly as the gate mints it.
    static func validOccurrenceID(_ id: String) -> Bool {
        guard id.hasPrefix("po-") else { return false }
        let hex = id.dropFirst(3)
        return hex.count == 24 && hex.allSatisfy { $0.isHexDigit && !$0.isUppercase }
    }
}
