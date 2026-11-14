import Foundation

/// The quiet label on a message that carried personal data and was sent.
/// Content-free: finding kinds and closed rule vocabulary only, never a value,
/// a line or a path. It is presentation, not permission.
struct ChatPrivacyLabel: Hashable {
    /// Finding kinds as the gate names them (email_address, ...), sorted.
    let kinds: [String]
    /// The text was placed in the composer by something else and the owner sent it.
    let insertedContent: Bool
    let ruleID: PrivacyRuleID?
    let ruleSource: PrivacyRuleSource?
    let authorship: ChatPrivacyAuthorship

    static let openSettingsNotification = Notification.Name("commandem.chat.privacyLabel.openSettings")
    /// Where the setting lives, in words (no em-dash, no arrow glyphs).
    static let settingsPath = "Settings, Security, Personal data"

    /// The chip: "Personal data: email".
    var chipText: String {
        "Personal data: " + PrivacyFindingKind.list(kinds)
    }

    /// Why the chip is there, for a hover: what happened, the rule and where
    /// the rule comes from, and where to change it.
    var explanation: String {
        var parts = ["Sent with a label, not blocked. Commandem found \(PrivacyFindingKind.list(kinds)) in this message and recorded that, never the value."]
        if insertedContent {
            parts.append("Some of this text was inserted into the composer, not typed.")
        }
        if let ruleID { parts.append(ruleID.explanation) }
        if let ruleSource { parts.append("This comes from \(ruleSource.explanation).") }
        parts.append("Click to change it in \(Self.settingsPath).")
        return parts.joined(separator: " ")
    }

    /// Folded into the transcript fragment key so a label repaints its message.
    var cacheToken: String {
        kinds.joined(separator: ",") + "|\(insertedContent)|\(ruleID?.rawValue ?? "-")|\(ruleSource?.rawValue ?? "-")"
    }

    /// One chip per message: a second label for the same message adds its
    /// kinds to the first instead of adding a second chip.
    func merging(_ other: ChatPrivacyLabel) -> ChatPrivacyLabel {
        ChatPrivacyLabel(kinds: Array(Set(kinds + other.kinds)).sorted(),
                         insertedContent: insertedContent || other.insertedContent,
                         ruleID: ruleID ?? other.ruleID, ruleSource: ruleSource ?? other.ruleSource,
                         authorship: authorship)
    }
}

/// `privacy_label` on a `notice` event. Invalid optional metadata stays local
/// to this payload: the containing event still decodes, and a label that does
/// not name its message or carries anything but kind-shaped tokens is dropped.
struct ChatPrivacyLabelPayload: Decodable {
    struct Value {
        let messageID: UUID
        let label: ChatPrivacyLabel
    }
    let value: Value?

    private enum CodingKeys: String, CodingKey {
        case categories, authorship, covered
        case messageID = "message_id"
        case insertedContent = "inserted_content"
        case ruleID = "rule_id"
        case ruleSource = "rule_source"
    }

    init(from decoder: Decoder) throws {
        guard let fields = try? decoder.container(keyedBy: CodingKeys.self),
              let rawID = try? fields.decode(String.self, forKey: .messageID),
              let messageID = UUID(uuidString: rawID),
              let categories = try? fields.decode([String].self, forKey: .categories) else {
            value = nil
            return
        }
        let kinds = Self.kinds(categories)
        guard !kinds.isEmpty else { value = nil; return }
        let authorship = (try? fields.decode(String.self, forKey: .authorship))
            .flatMap(ChatPrivacyAuthorship.init(rawValue:)) ?? .unknown
        value = Value(messageID: messageID, label: ChatPrivacyLabel(
            kinds: kinds,
            insertedContent: (try? fields.decode(Bool.self, forKey: .insertedContent)) ?? false,
            ruleID: (try? fields.decode(String.self, forKey: .ruleID)).flatMap(PrivacyRuleID.init(rawValue:)),
            ruleSource: (try? fields.decode(String.self, forKey: .ruleSource)).flatMap(PrivacyRuleSource.init(rawValue:)),
            authorship: authorship))
    }

    /// Keep only kind-shaped tokens (lowercase letters, digits, underscore, at
    /// most 40 characters, at most 8 of them), so nothing that is not a
    /// category name can reach the transcript through this field.
    static func kinds(_ raw: [String]) -> [String] {
        let allowed = Set("abcdefghijklmnopqrstuvwxyz0123456789_")
        let kept = raw.filter { !$0.isEmpty && $0.count <= 40 && $0.allSatisfy(allowed.contains) }
        return Array(Set(kept)).sorted().prefix(8).map { $0 }
    }
}

/// `privacy_ack` on a `notice` event: the proxy's reply to an acknowledgement
/// the owner sent. The reason text is never shown; the card uses fixed prose.
struct ChatPrivacyAckPayload: Decodable {
    struct Value {
        let occurrenceID: String
        let accepted: Bool
    }
    let value: Value?

    private enum CodingKeys: String, CodingKey {
        case accepted
        case occurrenceID = "occurrence_id"
    }

    init(from decoder: Decoder) throws {
        guard let fields = try? decoder.container(keyedBy: CodingKeys.self),
              let occurrenceID = try? fields.decode(String.self, forKey: .occurrenceID),
              ChatPrivacyIssuePayload.validOccurrenceID(occurrenceID),
              let accepted = try? fields.decode(Bool.self, forKey: .accepted) else {
            value = nil
            return
        }
        value = Value(occurrenceID: occurrenceID, accepted: accepted)
    }
}
