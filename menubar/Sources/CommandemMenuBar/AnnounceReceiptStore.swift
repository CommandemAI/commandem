import Foundation

// Closed, content-free causes for an announce routing result. Persisting only
// these codes prevents message text and raw provider/I/O errors from entering
// outcome history.
enum AnnounceReceiptReason: String, Codable, Equatable {
    case liveLaneAccepted = "live_lane_accepted"
    case pendingNoteSaved = "pending_note_saved"
    case noMatchingLiveLane = "no_matching_live_lane"
    case deliveryWindowExpired = "delivery_window_expired"
}

// Durable, provider-neutral outcomes for records drained by AnnounceWatch.
// The message and reply options are deliberately absent: history proves the
// routing result without becoming a second transcript.
struct AnnounceOutcomeReceipt: Codable, Equatable {
    let schema_version: Int
    let id: String
    let project: String
    let outcome: AnnounceWatch.Outcome
    let staged_at: String
    let resolved_at: String
    let to: String?
    let from: String?
    let draft_requested: Bool
    let matching_lanes: Int
    let reason: AnnounceReceiptReason
}

enum AnnounceReceiptStoreError: Error {
    case invalidReceipt
    case oversizedReceipt
}

enum AnnounceReceiptStore {
    static let schemaVersion = 1
    static let maxReceipts = 500
    static let maxReceiptBytes = 16 * 1024
    static let maxIDBytes = 128
    static let maxLaneBytes = 128
    static let maxProjectBytes = 512
    static let maxMatchingLanes = 1024

    // Tests redirect both stage and receipt stores without changing HOME, which
    // is process-global and unsafe under parallel XCTest execution.
    nonisolated(unsafe) static var dirOverride: URL?

    static var dir: URL {
        dirOverride ?? ThemeStore.supportDir.appendingPathComponent(
            "announce_receipts", isDirectory: true)
    }

    static func path(for id: String, directory: URL = dir) -> URL {
        directory.appendingPathComponent(sanitize(id) + ".json")
    }

    static func receipt(for rec: AnnounceRecord, resolution: AnnounceWatch.Resolution,
                        resolvedAt: Date = Date()) -> AnnounceOutcomeReceipt {
        let resolved = stamp(resolvedAt)
        let staged = rec.createdDate.map(stamp) ?? resolved
        return AnnounceOutcomeReceipt(
            schema_version: schemaVersion, id: rec.id, project: rec.project,
            outcome: resolution.outcome, staged_at: staged,
            resolved_at: resolved, to: nilIfEmpty(rec.to), from: nilIfEmpty(rec.from),
            draft_requested: rec.draft ?? false,
            matching_lanes: resolution.matchingLanes, reason: resolution.reason)
    }

    static func hasValidReceipt(id: String, directory: URL = dir) -> Bool {
        guard validToken(id, maxBytes: maxIDBytes) else { return false }
        let target = path(for: id, directory: directory)
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: target.path),
              let size = (attrs[.size] as? NSNumber)?.intValue,
              size <= maxReceiptBytes,
              let data = try? Data(contentsOf: target, options: .mappedIfSafe),
              data.count <= maxReceiptBytes,
              let rec = try? JSONDecoder().decode(AnnounceOutcomeReceipt.self, from: data) else {
            return false
        }
        return rec.id == id && validate(rec)
    }

    static func write(_ receipt: AnnounceOutcomeReceipt, directory: URL = dir) throws {
        guard validate(receipt) else { throw AnnounceReceiptStoreError.invalidReceipt }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        let data = try encoder.encode(receipt)
        guard data.count <= maxReceiptBytes else {
            throw AnnounceReceiptStoreError.oversizedReceipt
        }

        let fm = FileManager.default
        try fm.createDirectory(at: directory, withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
        try? fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: directory.path)
        let target = path(for: receipt.id, directory: directory)
        let temp = directory.appendingPathComponent(".\(target.lastPathComponent).\(UUID().uuidString).tmp")
        guard fm.createFile(atPath: temp.path, contents: data,
                            attributes: [.posixPermissions: 0o600]) else {
            throw CocoaError(.fileWriteUnknown)
        }
        do {
            if fm.fileExists(atPath: target.path) {
                _ = try fm.replaceItemAt(target, withItemAt: temp)
            } else {
                try fm.moveItem(at: temp, to: target)
            }
            try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
        } catch {
            try? fm.removeItem(at: temp)
            throw error
        }
        prune(directory: directory, fileManager: fm)
    }

    private static func validate(_ rec: AnnounceOutcomeReceipt) -> Bool {
        guard rec.schema_version == schemaVersion,
              validToken(rec.id, maxBytes: maxIDBytes),
              validProject(rec.project),
              validTimestamp(rec.staged_at), validTimestamp(rec.resolved_at),
              rec.matching_lanes >= 0, rec.matching_lanes <= maxMatchingLanes,
              rec.to.map({ validLane($0) }) ?? true,
              rec.from.map({ validLane($0) }) ?? true else {
            return false
        }
        switch rec.outcome {
        case .delivered:
            return rec.reason == .liveLaneAccepted && rec.matching_lanes > 0
        case .drafted:
            return rec.reason == .pendingNoteSaved && rec.matching_lanes == 0
                && rec.draft_requested
        case .skipped:
            return rec.reason == .noMatchingLiveLane && rec.matching_lanes == 0
        case .expired:
            return rec.reason == .deliveryWindowExpired
        }
    }

    private static func validToken(_ value: String, maxBytes: Int) -> Bool {
        let bytes = Array(value.utf8)
        guard !bytes.isEmpty, bytes.count <= maxBytes else { return false }
        return bytes.allSatisfy {
            ($0 >= 48 && $0 <= 57) || ($0 >= 65 && $0 <= 90)
                || ($0 >= 97 && $0 <= 122) || $0 == 45 || $0 == 46 || $0 == 95
        }
    }

    // These fields never become filenames. IDs keep the stricter token grammar.
    private static func validLane(_ value: String) -> Bool {
        guard !value.isEmpty, value.utf8.count <= maxLaneBytes,
              value.utf8.allSatisfy({
                  ($0 >= 48 && $0 <= 57) || ($0 >= 65 && $0 <= 90)
                      || ($0 >= 97 && $0 <= 122) || [45, 46, 58, 64, 95].contains($0)
              }) else { return false }
        if !value.contains("@"), validToken(value, maxBytes: maxLaneBytes) { return true }
        let provider = "(?:[a-z][a-z0-9_:-]*|api:[A-Za-z0-9][A-Za-z0-9_.-]*)"
        let uuid = "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"
        let pattern = value.contains("@") ? "^" + provider + "@" + uuid + "$" : "^" + provider + "$"
        return value.range(of: pattern, options: .regularExpression) != nil
    }

    private static func validProject(_ value: String) -> Bool {
        guard !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              value.utf8.count <= maxProjectBytes else { return false }
        return !value.unicodeScalars.contains { $0.value < 0x20 || $0.value == 0x7f }
    }

    private static func validTimestamp(_ value: String) -> Bool {
        let fractional = ISO8601DateFormatter()
        fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if fractional.date(from: value) != nil { return true }
        let plain = ISO8601DateFormatter()
        plain.formatOptions = [.withInternetDateTime]
        return plain.date(from: value) != nil
    }

    private static func prune(directory: URL, fileManager fm: FileManager) {
        guard let urls = try? fm.contentsOfDirectory(
            at: directory, includingPropertiesForKeys: [.contentModificationDateKey]) else { return }
        let json = urls.filter { $0.pathExtension == "json" }
        guard json.count > maxReceipts else { return }
        let sorted = json.sorted {
            let left = (try? $0.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate ?? .distantPast
            let right = (try? $1.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate ?? .distantPast
            return left > right
        }
        for url in sorted.dropFirst(maxReceipts) {
            // Archive (content-free receipt bytes) before removing; a failed
            // archive keeps the receipt live and is logged by name.
            let id = url.deletingPathExtension().lastPathComponent
            guard let size = (try? fm.attributesOfItem(atPath: url.path))?[.size] as? NSNumber,
                  size.intValue <= maxReceiptBytes,
                  let data = try? Data(contentsOf: url),
                  (try? AnnounceArchive.append(kind: .receipts, id: id, reason: .pruned, record: data,
                                                  directory: AnnounceArchive.directory(forLive: directory))) != nil
            else { continue }
            try? fm.removeItem(at: url)
        }
    }

    private static func stamp(_ date: Date) -> String {
        let formatter = ISO8601DateFormatter()
        formatter.timeZone = TimeZone(identifier: "UTC")
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.string(from: date)
    }

    private static func nilIfEmpty(_ value: String?) -> String? {
        guard let value, !value.isEmpty else { return nil }
        return value
    }

    private static func sanitize(_ id: String) -> String {
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: ".-_"))
        let mapped = id.unicodeScalars.map { allowed.contains($0) ? Character(String($0)) : "-" }
        let result = String(mapped)
        return result.isEmpty ? "x" : result
    }
}
