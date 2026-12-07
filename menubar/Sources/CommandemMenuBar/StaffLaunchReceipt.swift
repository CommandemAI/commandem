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

    /// Every field is required: a production caller can never write a
    /// receipt stamped with placeholder values.
    init(intentID: String, laneKey: String, pid: Int, processBirth: String, role: String, authorizingLaneKey: String) {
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

    /// Blocking file I/O: call only from the ledger writer queue. Write-once:
    /// a receipt for an intent id that already has one is never replaced. The
    /// directory chain is opened with O_NOFOLLOW; the temp file has a random
    /// name, is created O_EXCL|O_NOFOLLOW at 0600, fsynced, then renamed to the
    /// final name only if that name does not exist.
    @discardableResult
    static func write(_ receipt: StaffLaunchReceipt, root: URL = defaultRoot) -> Bool {
        guard receipt.isValid else { return false }
        guard case .success(let dirfd) = StaffLaunchFiles.openDirectory(
            root: root, components: ["orchestration", "staff", "launch-receipts"], create: true) else { return false }
        defer { close(dirfd) }
        // Enforce 0700 on the directory we hold open (never through a path).
        guard fchmod(dirfd, 0o700) == 0 else { return false }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard var data = try? encoder.encode(receipt) else { return false }
        data.append(0x0A)
        let final = receipt.intentID + ".json"
        let temp = ".tmp-" + StaffLaunchFiles.randomSuffix()
        let fd = openat(dirfd, temp, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { return false }
        var ok = data.withUnsafeBytes { raw -> Bool in
            var offset = 0
            while offset < raw.count {
                let n = Darwin.write(fd, raw.baseAddress!.advanced(by: offset), raw.count - offset)
                if n <= 0 { return false }
                offset += n
            }
            return true
        }
        ok = ok && fsync(fd) == 0
        close(fd)
        if ok { ok = renameatx_np(dirfd, temp, dirfd, final, StaffLaunchFiles.renameExclusive) == 0 }
        if !ok { unlinkat(dirfd, temp, 0) }
        return ok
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
