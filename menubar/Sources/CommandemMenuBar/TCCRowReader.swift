import Foundation
import Security
import SQLite3

/// Reads this app's rows from the SYSTEM TCC database, read-only
/// (design-accounts-wizard.md 5.3, roadmap 778 S1). Precedent:
/// internal/sysmon/axclients.go opens the same file `mode=ro&immutable=1`.
///
/// - Never prompts and never writes: an unreadable database (no Full Disk
///   Access, which Commandem never requests) just yields no rows.
/// - Never call it on the main thread; PermissionProbe runs it detached.
/// - The code requirement (`csreq`) is used only to check it against this
///   running app; no requirement text, certificate name or client is kept.
enum TCCRowReader {
    static let systemDatabase = "/Library/Application Support/com.apple.TCC/TCC.db"

    /// The system-db services the wizard reads (user-db services need FDA).
    static let systemServices = ["kTCCServiceAccessibility",
                                 "kTCCServiceScreenCapture",
                                 "kTCCServiceListenEvent"]

    struct Result: Sendable {
        let row: TCCRow
        let matchesSelf: Bool?
    }

    /// Rows for `bundleID` (client_type 0 = bundle id) keyed by service.
    /// `matches` decides whether a requirement blob describes this process;
    /// tests inject it, production uses `requirementMatchesSelf`.
    static func read(bundleID: String, path: String = systemDatabase,
                     matches: (Data) -> Bool? = requirementMatchesSelf) -> [String: Result] {
        var db: OpaquePointer?
        let uri = "file:\(path)?mode=ro&immutable=1"
        guard sqlite3_open_v2(uri, &db, SQLITE_OPEN_READONLY | SQLITE_OPEN_URI, nil) == SQLITE_OK, let db else {
            if db != nil { sqlite3_close(db) }
            return [:]
        }
        defer { sqlite3_close(db) }
        let placeholders = systemServices.map { _ in "?" }.joined(separator: ",")
        let sql = "SELECT service, auth_value, csreq, last_modified FROM access "
            + "WHERE client = ? AND client_type = 0 AND service IN (\(placeholders))"
        var stmt: OpaquePointer?
        guard sqlite3_prepare_v2(db, sql, -1, &stmt, nil) == SQLITE_OK, let stmt else { return [:] }
        defer { sqlite3_finalize(stmt) }
        let transient = unsafeBitCast(-1, to: sqlite3_destructor_type.self)
        sqlite3_bind_text(stmt, 1, bundleID, -1, transient)
        for (index, service) in systemServices.enumerated() {
            sqlite3_bind_text(stmt, Int32(index + 2), service, -1, transient)
        }
        var out: [String: Result] = [:]
        var seen = Set<String>(), ambiguous = Set<String>()
        while sqlite3_step(stmt) == SQLITE_ROW {
            guard let servicePtr = sqlite3_column_text(stmt, 0) else { continue }
            let service = String(cString: servicePtr)
            let auth = Int(sqlite3_column_int(stmt, 1))
            var requirement: Data?
            if let blob = sqlite3_column_blob(stmt, 2) {
                requirement = Data(bytes: blob, count: Int(sqlite3_column_bytes(stmt, 2)))
            }
            let seconds = sqlite3_column_int64(stmt, 3)
            let modified = seconds > 0 ? Date(timeIntervalSince1970: TimeInterval(seconds)) : nil
            // A duplicate service row is ambiguous: keep none of them.
            if !seen.insert(service).inserted { out[service] = nil; ambiguous.insert(service); continue }
            if ambiguous.contains(service) { continue }
            out[service] = Result(row: TCCRow(service: service, authValue: auth, lastModified: modified),
                                  matchesSelf: requirement.flatMap(matches))
        }
        return out
    }

    /// Whether a TCC `csreq` blob is satisfied by this running process
    /// (SecRequirementCreateWithData + SecCodeCopySelf + SecCodeCheckValidity).
    /// nil when either side cannot be evaluated.
    static func requirementMatchesSelf(_ blob: Data) -> Bool? {
        var requirement: SecRequirement?
        guard SecRequirementCreateWithData(blob as CFData, [], &requirement) == errSecSuccess,
              let requirement else { return nil }
        var code: SecCode?
        guard SecCodeCopySelf([], &code) == errSecSuccess, let code else { return nil }
        return SecCodeCheckValidity(code, [], requirement) == errSecSuccess
    }
}
