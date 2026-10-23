import Foundation

/// One reported authorization attempt, never evidence of provider delivery or
/// permission for another request. Display copy contains no wire-supplied text.
struct ChatPrivacyOverrideUse: Hashable, Identifiable {
    let id: String
    let route: String
    let classification: String
    let phase: String
    let messageIDs: [String]

    var summary: String {
        let attempt: String
        switch route {
        case "ordinary_sensitive_review":
            attempt = "Project privacy override authorized this attempt for sensitive-content review."
        case "classified_posture":
            switch classification {
            case "confidential":
                attempt = "Project privacy override authorized this attempt for Confidential classification."
            case "restricted":
                attempt = "Project privacy override authorized this attempt for Restricted classification."
            default:
                attempt = "Project privacy override authorized this attempt."
            }
        default:
            attempt = "Project privacy override authorized this attempt."
        }
        return attempt + " Provider delivery is unconfirmed."
    }

    func accepts(topLevelMessageID: String?) -> Bool {
        guard let topLevelMessageID else { return true }
        return messageIDs.count == 1 && messageIDs[0] == topLevelMessageID
    }
}

/// Invalid optional metadata stays local to this payload; the containing event
/// remains decodable. Future routes and phases cannot assert a known override.
struct ChatPrivacyOverridePayload: Decodable {
    let value: ChatPrivacyOverrideUse?

    private enum CodingKeys: String, CodingKey {
        case occurrenceID = "occurrence_id"
        case route, classification, phase
        case messageIDs = "message_ids"
    }

    init(from decoder: Decoder) throws {
        guard let fields = try? decoder.container(keyedBy: CodingKeys.self),
              let occurrenceID = try? fields.decode(String.self, forKey: .occurrenceID),
              Self.validOccurrenceID(occurrenceID),
              let route = try? fields.decode(String.self, forKey: .route),
              let classification = try? fields.decode(String.self, forKey: .classification),
              ["public", "internal", "confidential", "restricted"].contains(classification),
              let phase = try? fields.decode(String.self, forKey: .phase) else {
            value = nil
            return
        }

        switch route {
        case "ordinary_sensitive_review":
            break
        case "classified_posture" where classification == "confidential" || classification == "restricted":
            break
        default:
            value = nil
            return
        }

        let messageIDs: [String]
        if fields.contains(.messageIDs) {
            guard let decoded = try? fields.decode([String].self, forKey: .messageIDs) else {
                value = nil
                return
            }
            messageIDs = decoded
        } else {
            messageIDs = []
        }
        guard messageIDs.count <= 128,
              messageIDs.allSatisfy(Self.validMessageID),
              Set(messageIDs).count == messageIDs.count else {
            value = nil
            return
        }
        switch phase {
        case "startup" where messageIDs.isEmpty:
            break
        case "turn" where !messageIDs.isEmpty:
            break
        case "steer" where messageIDs.count == 1:
            break
        default:
            value = nil
            return
        }
        value = ChatPrivacyOverrideUse(id: occurrenceID, route: route,
                                      classification: classification, phase: phase,
                                      messageIDs: messageIDs)
    }

    private static func validOccurrenceID(_ value: String) -> Bool {
        value.utf8.count == 64 && value.utf8.allSatisfy {
            (48...57).contains($0) || (97...102).contains($0)
        }
    }

    private static func validMessageID(_ value: String) -> Bool {
        (1...128).contains(value.utf8.count) && value.utf8.allSatisfy {
            (48...57).contains($0) || (65...90).contains($0) || (97...122).contains($0)
                || $0 == 45 || $0 == 95 || $0 == 46 || $0 == 58
        }
    }
}
