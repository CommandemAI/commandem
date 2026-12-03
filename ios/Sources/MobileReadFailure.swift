import Foundation

/// Plain words for a failed read, one block on web, iOS and Android: title,
/// reason, Try again. The kinds, words and labels mirror contract/vocab.json
/// read_failure_*; MobileReadFailureTests fails if either side drifts.
enum MobileReadFailure {
    enum Kind: String, CaseIterable {
        case offline, refused, timeout, unauthorized, server, unknown
    }

    static let words: [String: String] = [
        "offline": "Cannot reach Commandem. Check your network connection.",
        "refused": "Commandem refused the connection. Check that it is running.",
        "timeout": "Commandem took too long to answer.",
        "unauthorized": "This device is not signed in. Pair it again.",
        "server": "Commandem hit an error while answering.",
        "unknown": "Something went wrong.",
    ]
    static let title = "Could not load this"
    static let retryLabel = "Try again"

    static func kind(for error: Error) -> Kind {
        if let url = error as? URLError {
            switch url.code {
            case .notConnectedToInternet, .networkConnectionLost, .cannotFindHost, .dnsLookupFailed,
                 .dataNotAllowed, .internationalRoamingOff:
                return .offline
            case .cannotConnectToHost: return .refused
            case .timedOut: return .timeout
            default: return .unknown
            }
        }
        if let api = error as? APIError, case .status(let code) = api {
            if code == 401 { return .unauthorized }
            if code == 408 || code == 504 { return .timeout }
            if code >= 500 { return .server }
        }
        return .unknown
    }

    /// The reason shown to the owner. A server's own message (APIError.message)
    /// and an unmapped 4xx keep their specific text; everything else uses the
    /// shared plain words.
    static func reason(for error: Error, pairing: Bool = false) -> String {
        let kind = kind(for: error)
        // Pairing a device with a bad code is a 401 too; there the specific
        // text ("Invalid token.") is the useful one, not "pair it again".
        if pairing, let api = error as? APIError, case .status(401) = api { return api.errorDescription ?? words["unauthorized"]! }
        if kind == .unknown, let api = error as? APIError {
            switch api {
            case .message(let text) where !text.isEmpty: return text
            case .status, .badURL: return api.errorDescription ?? words["unknown"]!
            default: break
            }
        }
        return words[kind.rawValue] ?? words["unknown"]!
    }
}
