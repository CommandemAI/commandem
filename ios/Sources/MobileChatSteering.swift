import Foundation

// A transport receipt is not provider uptake. Unknown delivery never enters
// an automatic retry queue, even when a subsequent HTTP request could succeed.
enum MobileCorrectionState: Equatable {
    case submitting, submitted, steering, delivered, queued, nextTurn, failed, unknown

    var label: String {
        switch self {
        case .submitting: return "Submitting correction…"
        case .submitted: return "Submitted; awaiting delivery"
        case .steering: return "Accepted into the active Codex turn"
        case .delivered: return "Sent to Claude; may run next"
        case .queued: return "Queued for the next turn"
        case .nextTurn: return "Started as the next turn"
        case .failed: return "Not delivered. You can send it again."
        case .unknown: return "Delivery unknown. Check the reply before resending."
        }
    }

    var refusalNotice: String? {
        switch self {
        case .failed: return "Correction was not delivered. Your text is preserved above."
        case .unknown: return "Correction delivery is unknown. Check the reply before sending it again."
        default: return nil
        }
    }
}

struct MobileChatSteering {
    private(set) var available = false
    private(set) var states: [String: MobileCorrectionState] = [:]
    var provider: String

    mutating func availableReset() { available = false }

    static func eligible(_ text: String) -> Bool {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return !trimmed.isEmpty && !trimmed.hasPrefix("/") && text.utf8.count <= 256 * 1024
    }

    mutating func begin(_ id: String) { states[id] = .submitting }

    mutating func submitted(_ id: String) {
        // The stream acknowledgement can outrun the POST receipt.
        if states[id] == .submitting { states[id] = .submitted }
    }

    mutating func refused(_ id: String, uncertain: Bool) {
        if states[id] == .submitting || states[id] == .submitted {
            states[id] = uncertain ? .unknown : .failed
        }
    }

    mutating func consume(_ event: ChatEvent) {
        if event.event == "hello" {
            available = event.capabilities?.contains("mobile_steer") == true
                && (provider == "claude" || provider == "codex")
        }
        guard let id = event.userMessageID, states[id] != nil else { return }
        switch event.event {
        case "accepted_mid_turn" where provider == "codex": states[id] = .steering
        case "input_delivered" where provider == "claude": states[id] = .delivered
        case "steer_queued": states[id] = .queued
        case "input_started": states[id] = .nextTurn
        case "steer_failed": states[id] = .unknown
        default: break
        }
    }

    mutating func finish() {
        available = false
        for (id, state) in states where state == .submitting || state == .submitted || state == .queued {
            states[id] = .unknown
        }
    }
}
