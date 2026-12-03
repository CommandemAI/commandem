import Darwin
import Foundation

/// A launch intent as the Go verb writes it (schema 1), decoded tolerantly:
/// unknown extra keys are ignored, every key below is required.
/// Assumed fields (final contract from the reader owner): schema_version (int 1);
/// strings intent_id, board_id, role, project, expected_prior_lane_key (may be
/// empty), expected_lane_key, authorizing_lane_key, created_at, expires_at
/// (RFC3339 UTC). Adjust only this decoder if the shape moves.
struct StaffLaunchIntentRecord: Equatable {
    let intentID: String
    let boardID: String
    let role: String
    let project: String
    let expectedPriorLaneKey: String
    let expectedLaneKey: String
    let authorizingLaneKey: String
    let createdAt: Date
    let expiresAt: Date

    var context: StaffLaunchContext {
        StaffLaunchContext(intentID: intentID, role: role, laneKey: expectedLaneKey,
                           authorizingLaneKey: authorizingLaneKey)
    }
}

enum StaffLaunchRefusal: Error, Equatable {
    case badLink, invalidID, missing, unreadable, unsafeFile, malformed, unknownSchema
    case idMismatch, missingField(String), expired, notStarted, badLifetime, alreadyUsed

    /// Self-describing text for the log and the notice.
    var message: String {
        switch self {
        case .badLink: return "Staff launch refused: the link must be commandem://staff/launch?intent=<id> and nothing else."
        case .invalidID: return "Staff launch refused: the intent id must be 32 lowercase hex digits."
        case .missing: return "Staff launch refused: no such launch intent. Start the seat again from the Admiral."
        case .unreadable: return "Staff launch refused: the launch intent could not be read."
        case .unsafeFile: return "Staff launch refused: the launch intent file is not private to you (it must be owned by you, mode 0600, in a directory only you can write)."
        case .malformed: return "Staff launch refused: the launch intent is not valid JSON."
        case .unknownSchema: return "Staff launch refused: the launch intent has an unknown schema version."
        case .idMismatch: return "Staff launch refused: the launch intent's id does not match its file name."
        case .missingField(let name): return "Staff launch refused: the launch intent is missing \(name)."
        case .expired: return "Staff launch refused: the launch intent has expired. Start the seat again from the Admiral."
        case .badLifetime: return "Staff launch refused: the launch intent's lifetime is longer than 5 minutes or it was created in the future."
        case .alreadyUsed: return "Staff launch refused: this launch intent was already used."
        case .notStarted: return "Staff launch refused: the seat chat could not be started."
        }
    }
}

enum StaffLaunchIntentStore {
    static func directory(root: URL) -> URL {
        root.appendingPathComponent("orchestration", isDirectory: true)
            .appendingPathComponent("staff", isDirectory: true)
            .appendingPathComponent("launch-intents", isDirectory: true)
    }

    /// An intent may live at most 5 minutes, and may not be created more than
    /// 30 seconds in the future of this Mac's clock (allowed clock skew).
    static let maxLifetime: TimeInterval = 300
    static let allowedClockSkew: TimeInterval = 30
    /// Intent files are small JSON; refuse anything larger.
    static let maxBytes = 64 * 1024

    /// The only source of a `StaffLaunchContext`: the verified intent FILE. It
    /// is read through ONE descriptor (O_NOFOLLOW, then fstat on that fd) and
    /// consumed on success: renamed to `<id>.used`, so a second open of the
    /// same link, or a rename back before expiry, starts nothing.
    static func load(id: String, root: URL, now: Date = Date()) -> Result<StaffLaunchIntentRecord, StaffLaunchRefusal> {
        guard StaffLaunchReceipt.validIntentID(id) else { return .failure(.invalidID) }
        let dirfd: Int32
        switch StaffLaunchFiles.openDirectory(root: root, components: ["orchestration", "staff", "launch-intents"], create: false) {
        case .failure(.missing): return .failure(.missing)
        case .failure(.unsafe): return .failure(.unsafeFile)
        case .success(let fd): dirfd = fd
        }
        defer { close(dirfd) }
        let name = id + ".json"
        let fd = openat(dirfd, name, O_RDONLY | O_NOFOLLOW)
        guard fd >= 0 else {
            switch errno {
            case ENOENT: return .failure(.missing)
            case ELOOP: return .failure(.unsafeFile)
            default: return .failure(.unreadable)
            }
        }
        defer { close(fd) }
        var st = stat()
        // A regular file, ours, exactly 0600, with no other hard links.
        guard fstat(fd, &st) == 0, (st.st_mode & S_IFMT) == S_IFREG, st.st_uid == getuid(),
              st.st_mode & 0o777 == 0o600, st.st_nlink == 1 else { return .failure(.unsafeFile) }
        guard let data = StaffLaunchFiles.read(fd: fd, limit: maxBytes) else { return .failure(.unreadable) }
        guard let object = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] else {
            return .failure(.malformed)
        }
        guard let version = object["schema_version"] as? NSNumber,
              CFGetTypeID(version) != CFBooleanGetTypeID(), version.intValue == 1,
              version.doubleValue == 1 else { return .failure(.unknownSchema) }
        func text(_ key: String, allowEmpty: Bool = false) -> String? {
            guard let value = object[key] as? String, allowEmpty || !value.isEmpty else { return nil }
            return value
        }
        guard let intentID = text("intent_id") else { return .failure(.missingField("intent_id")) }
        guard intentID == id else { return .failure(.idMismatch) }
        var fields: [String: String] = [:]
        for key in ["board_id", "role", "project", "expected_lane_key", "authorizing_lane_key", "created_at", "expires_at"] {
            guard let value = text(key) else { return .failure(.missingField(key)) }
            fields[key] = value
        }
        guard let prior = text("expected_prior_lane_key", allowEmpty: true) else {
            return .failure(.missingField("expected_prior_lane_key"))
        }
        guard let created = parseDate(fields["created_at"]!) else { return .failure(.missingField("created_at")) }
        guard let expires = parseDate(fields["expires_at"]!) else { return .failure(.missingField("expires_at")) }
        // Expired when now >= expires_at.
        guard now < expires else { return .failure(.expired) }
        guard created <= expires, expires.timeIntervalSince(created) <= maxLifetime,
              created <= now.addingTimeInterval(allowedClockSkew) else { return .failure(.badLifetime) }
        // A receipt already exists for this id: the intent was used.
        if case .success(let receipts) = StaffLaunchFiles.openDirectory(
            root: root, components: ["orchestration", "staff", "launch-receipts"], create: false) {
            var existing = stat()
            let used = fstatat(receipts, name, &existing, AT_SYMLINK_NOFOLLOW) == 0
            close(receipts)
            if used { return .failure(.alreadyUsed) }
        }
        // Consume atomically: the entry we rename must be the inode we read.
        var current = stat()
        guard fstatat(dirfd, name, &current, AT_SYMLINK_NOFOLLOW) == 0,
              current.st_ino == st.st_ino, current.st_dev == st.st_dev,
              renameatx_np(dirfd, name, dirfd, id + ".used", StaffLaunchFiles.renameExclusive) == 0 else {
            return .failure(.missing)
        }
        return .success(StaffLaunchIntentRecord(
            intentID: intentID, boardID: fields["board_id"]!, role: fields["role"]!, project: fields["project"]!,
            expectedPriorLaneKey: prior, expectedLaneKey: fields["expected_lane_key"]!,
            authorizingLaneKey: fields["authorizing_lane_key"]!, createdAt: created, expiresAt: expires))
    }

    private static func parseDate(_ text: String) -> Date? {
        let plain = ISO8601DateFormatter()
        if let d = plain.date(from: text) { return d }
        let fractional = ISO8601DateFormatter()
        fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return fractional.date(from: text)
    }
}

/// Starts a seat's chat through the normal chat start path. The live
/// implementation is not connected yet; tests inject a fake.
protocol StaffSeatChatStarting {
    /// Returns false when the chat could not be started.
    func startSeatChat(intent: StaffLaunchIntentRecord, context: StaffLaunchContext) -> Bool
}

struct UnwiredStaffSeatStarter: StaffSeatChatStarting {
    func startSeatChat(intent: StaffLaunchIntentRecord, context: StaffLaunchContext) -> Bool { false }
}

/// `commandem://staff/launch?intent=<id>`: the id is only a pointer to the
/// intent file the Go verb wrote after its authority check. Never activates
/// the app or takes focus.
enum StaffLaunchRouter {
    static func isStaffLaunch(_ url: URL) -> Bool {
        url.scheme == "commandem" && url.host == "staff"
    }

    /// Accepts exactly `commandem://staff/launch?intent=<32 lowercase hex>`:
    /// no fragment, port, user, password, extra or doubled path segment, extra
    /// or duplicate parameter, or percent-encoding. The whole string must equal
    /// the canonical form for the id it carries.
    static func intentID(from url: URL) -> Result<String, StaffLaunchRefusal> {
        guard isStaffLaunch(url),
              let parts = URLComponents(url: url, resolvingAgainstBaseURL: false),
              parts.scheme == "commandem", parts.host == "staff", parts.path == "/launch",
              parts.port == nil, parts.user == nil, parts.password == nil, parts.fragment == nil,
              let items = parts.queryItems, items.count == 1, items[0].name == "intent",
              let id = items[0].value, StaffLaunchReceipt.validIntentID(id) else {
            // Distinguish a malformed id from a malformed link for the notice.
            if let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems, items.count == 1,
               items[0].name == "intent", isStaffLaunch(url), url.pathComponents.filter({ $0 != "/" }) == ["launch"],
               url.fragment == nil, url.port == nil, url.user == nil, url.password == nil {
                return .failure(.invalidID)
            }
            return .failure(.badLink)
        }
        return url.absoluteString == "commandem://staff/launch?intent=" + id ? .success(id) : .failure(.badLink)
    }

    @discardableResult
    static func handle(_ url: URL, root: URL, now: Date = Date(), starter: StaffSeatChatStarting,
                       notice: (String) -> Void) -> Result<StaffLaunchContext, StaffLaunchRefusal> {
        func refuse(_ r: StaffLaunchRefusal) -> Result<StaffLaunchContext, StaffLaunchRefusal> {
            ChatTrace.note("STAFF-LAUNCH refused: \(r.message)")
            notice(r.message)
            return .failure(r)
        }
        switch intentID(from: url) {
        case .failure(let r): return refuse(r)
        case .success(let id):
            switch StaffLaunchIntentStore.load(id: id, root: root, now: now) {
            case .failure(let r): return refuse(r)
            case .success(let intent):
                let context = intent.context
                guard starter.startSeatChat(intent: intent, context: context) else { return refuse(.notStarted) }
                return .success(context)
            }
        }
    }
}
