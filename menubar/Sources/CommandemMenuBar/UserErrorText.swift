import Foundation

/// One plain-words mapper for a failure the owner sees (a flash, a pane
/// banner, a dialog line). It uses the same words as web, iOS and Android
/// (contract/vocab.json read_failure_words; UserErrorTextTests asserts them)
/// and never shows Foundation boilerplate such as "The operation couldn't be
/// completed. (NSPOSIXErrorDomain error 2.)" or decoder jargon. The technical
/// error belongs in the log, not in the UI.
enum UserErrorText {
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

    /// `fallback` says what failed in the action's own words ("Could not save
    /// the file."); a known cause is appended in plain words.
    static func describe(_ error: Error, fallback: String) -> String {
        if let reason = reason(for: error) { return "\(fallback) \(reason)" }
        return fallback
    }

    private static func reason(for error: Error) -> String? {
        let ns = error as NSError
        switch ns.domain {
        case NSURLErrorDomain:
            switch URLError.Code(rawValue: ns.code) {
            case .notConnectedToInternet, .networkConnectionLost, .cannotFindHost, .dnsLookupFailed,
                 .dataNotAllowed, .internationalRoamingOff: return words["offline"]
            case .cannotConnectToHost: return words["refused"]
            case .timedOut: return words["timeout"]
            case .userAuthenticationRequired: return words["unauthorized"]
            default: return nil
            }
        case NSPOSIXErrorDomain:
            switch POSIXErrorCode(rawValue: Int32(ns.code)) {
            case .ENOENT: return "The file was not found."
            case .EACCES, .EPERM: return "Permission was denied."
            case .ENOSPC: return "The disk is full."
            case .EPIPE: return "The process disconnected."
            default: return nil
            }
        case NSCocoaErrorDomain:
            switch CocoaError.Code(rawValue: ns.code) {
            case .fileNoSuchFile, .fileReadNoSuchFile: return "The file was not found."
            case .fileReadNoPermission, .fileWriteNoPermission: return "Permission was denied."
            case .fileWriteOutOfSpace: return "The disk is full."
            default: return nil
            }
        default:
            // An app error that carries its own plain text keeps it; a bare
            // Error or a decoder error has none, so only the fallback shows.
            if let own = (error as? LocalizedError)?.errorDescription, !own.isEmpty { return own }
            return nil
        }
    }
}
