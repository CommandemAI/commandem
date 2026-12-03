import Foundation

/// Typed proof that one Admiral-authorized staff seat launch produced exactly
/// this chat proxy. Written once, after the proxy's FIRST successful chat
/// ledger registration, so a Go-side reader can match it to the prior verified
/// intent. It carries no seat claim and no authorizing lane: authority comes
/// from the intent the Go side already verified (DRAFT contract, schema 1).
///
/// Path: <support>/orchestration/staff/launch-receipts/<intent_id>.json,
/// file mode 0600, directory mode 0700, atomic rename.
struct StaffLaunchReceipt: Codable, Equatable {
    static let schemaVersion = 1
    let schemaVersion: Int
    let intentID: String
    let laneKey: String
    let pid: Int
    let processBirth: String
    let role: String
    let authorizingLaneKey: String

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case intentID = "intent_id"
        case laneKey = "lane_key"
        case pid
        case processBirth = "process_birth"
        case role
        case authorizingLaneKey = "authorizing_lane_key"
    }

    init(intentID: String, laneKey: String, pid: Int, processBirth: String,
         role: String = "auditor", authorizingLaneKey: String = "Fixture\u{1}admiral") {
        self.role = role
        self.authorizingLaneKey = authorizingLaneKey
        self.schemaVersion = Self.schemaVersion
        self.intentID = intentID
        self.laneKey = laneKey
        self.pid = pid
        self.processBirth = processBirth
    }

    /// 32 lowercase hex digits, a positive pid, and non-blank key and birth.
    var isValid: Bool {
        schemaVersion == Self.schemaVersion && Self.validIntentID(intentID) && pid > 0
            && !laneKey.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && !processBirth.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && !role.isEmpty && !authorizingLaneKey.isEmpty
    }

    static func validIntentID(_ value: String) -> Bool {
        value.utf8.count == 32 && value.utf8.allSatisfy { ($0 >= 48 && $0 <= 57) || ($0 >= 97 && $0 <= 102) }
    }

    /// Tests get a private directory; production uses the canonical support root.
    static var defaultRoot: URL {
        if NSClassFromString("XCTestCase") != nil
            || ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil {
            return FileManager.default.temporaryDirectory
                .appendingPathComponent("commandem-test-\(getpid())-staff-support", isDirectory: true)
        }
        return CommandemSupportDir.resolved
    }

    static func directory(root: URL) -> URL {
        root.appendingPathComponent("orchestration", isDirectory: true)
            .appendingPathComponent("staff", isDirectory: true)
            .appendingPathComponent("launch-receipts", isDirectory: true)
    }

    /// Blocking file I/O: call only from the ledger writer queue.
    @discardableResult
    static func write(_ receipt: StaffLaunchReceipt, root: URL = defaultRoot) -> Bool {
        guard receipt.isValid else { return false }
        let dir = directory(root: root)
        let fm = FileManager.default
        do {
            try fm.createDirectory(at: dir, withIntermediateDirectories: true,
                                   attributes: [.posixPermissions: 0o700])
            // createDirectory applies the mode to the leaf only when it is new;
            // enforce it every time.
            try fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir.path)
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.sortedKeys]
            var data = try encoder.encode(receipt)
            data.append(0x0A)
            let final = dir.appendingPathComponent(receipt.intentID + ".json")
            let temp = dir.appendingPathComponent("." + receipt.intentID + ".tmp")
            try? fm.removeItem(at: temp)
            guard fm.createFile(atPath: temp.path, contents: data, attributes: [.posixPermissions: 0o600]) else {
                return false
            }
            if rename(temp.path, final.path) != 0 {
                try? fm.removeItem(at: temp)
                return false
            }
            return true
        } catch {
            return false
        }
    }
}

/// What an authority-verified intent file granted this one chat startup.
/// Built only by `StaffLaunchIntentStore` from the file the Go verb wrote; a
/// URL, environment variable, note or label can never construct one.
struct StaffLaunchContext: Equatable {
    let intentID: String
    let role: String
    let laneKey: String          // expected_lane_key, the exact raw preference key
    let authorizingLaneKey: String
}

/// A context carried by ONE startup generation of one chat. The receipt is
/// written only when that generation is still current at first registration.
struct StaffLaunchAttachment {
    let context: StaffLaunchContext
    let isCurrentGeneration: () -> Bool
    let sink: (StaffLaunchReceipt) -> Bool

    init(context: StaffLaunchContext,
         isCurrentGeneration: @escaping () -> Bool = { true },
         sink: @escaping (StaffLaunchReceipt) -> Bool = { StaffLaunchReceipt.write($0) }) {
        self.context = context
        self.isCurrentGeneration = isCurrentGeneration
        self.sink = sink
    }
}
