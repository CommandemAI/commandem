import Foundation

// NotificationOutbox: the app side of internal/outbox (owner decision
// 2026-11-04).
//
// Trigger: Go posted several banners through osascript, so they were
// attributed to Script Editor, a click opened a broken Script Editor
// document, and the quiet-by-default policy was bypassed. Go now appends a
// Note to <support>/notification_outbox.jsonl and this watcher posts it
// natively with its kind and destination.
//
// Exactly once: a note is delivered by whoever appends the first `claim` line
// for its id while holding the file's flock (<file>.lck, the same lock
// internal/store takes in Go). The app claims, then posts (at-most-once, like
// internal/deployalert: a crash between the two loses that banner and never
// repeats it). Claims live in the file, so a relaunch cannot repost.
//
// Bounds, stated: a note older than `staleAfter` is not a banner (the app was
// closed or busy when it was written); it goes to Notification Center quietly.
// A note older than `dropAfter` is claimed and dropped. A note trimmed by the
// file's 1000-line cap before the app ran is lost.
//
// Off-main by construction: the stat, read and claim run on AnnounceWatch's
// background task; nothing here is on a render path.

struct OutboxNote: Decodable, Equatable {
    var v: Int?
    var type: String?
    var id: String
    var ts: String?
    var kind: String?
    var level: String?
    var title: String?
    var body: String?
    var destination: String?
    var project: String?
    var reference: String?
}

/// What the watcher hands to the notification manager.
struct OutboxPost: Equatable {
    let identifier: String
    let kind: NotifKind
    let title: String
    let body: String
    let destination: String?
    let reference: String?
    let project: String?
    let presentation: NativeNotificationPresentation
}

enum NotificationOutbox {
    static let fileName = "notification_outbox.jsonl"
    static let presenceFileName = ".app-running.lock"
    static let staleAfter: TimeInterval = 15 * 60
    static let dropAfter: TimeInterval = 7 * 24 * 3600
    /// Notes handled per tick; the rest stay unclaimed for the next one.
    static let batch = 50

    // MARK: Mapping and policy

    /// Outbox kind (the Go wire string) to the app's own notification kind,
    /// so the user's per-kind delivery settings and the evidence journal apply.
    /// Unknown kinds are quiet `.update` rather than lost.
    static func notifKind(for kind: String?) -> NotifKind {
        switch kind {
        case "directive_sync": return .directiveSync
        default: return .update // cli_health, claude_version, screenshot, sign_in_expired, deployment_cap, unknown
        }
    }

    /// The presentation for one note, or nil to post nothing (muted).
    ///  - An explicit per-kind "Off" in Settings mutes it.
    ///  - A stale note is always quiet.
    ///  - level "alert" (sign-in expired, deployment cap) banners regardless of
    ///    the interrupt mode, unless the banner master switch is off.
    ///  - level "quiet" follows the ordinary per-kind policy (so
    ///    `interrupts = all` and Settings apply).
    static func presentation(for note: OutboxNote, stale: Bool,
                             defaults: any NotificationPreferenceStore = UserDefaults.standard)
        -> NativeNotificationPresentation? {
        let kind = notifKind(for: note.kind)
        if defaults.string(forKey: NotificationPreferences.deliveryKey(kind)) == NotificationDelivery.off.rawValue {
            return nil
        }
        let quiet = NativeNotificationPresentation(playsSound: false, passive: true)
        if stale { return quiet }
        if note.level == "alert" {
            return NotificationPreferences.bannersEnabled(defaults)
                ? NativeNotificationPresentation(playsSound: false, passive: false) : quiet
        }
        return NotificationPreferences.nativePresentation(for: kind, defaults: defaults)
    }

    /// nil means drop (too old, or muted).
    static func post(for note: OutboxNote, now: Date,
                     defaults: any NotificationPreferenceStore = UserDefaults.standard) -> OutboxPost? {
        let age = noteDate(note).map { now.timeIntervalSince($0) }
        if let age, age > dropAfter { return nil }
        let stale = age.map { $0 > staleAfter } ?? true // unreadable time: never a banner
        guard let p = presentation(for: note, stale: stale, defaults: defaults) else { return nil }
        let title = (note.title ?? "").isEmpty ? "Commandem" : note.title!
        return OutboxPost(
            identifier: "commandem-outbox:" + note.id, kind: notifKind(for: note.kind),
            title: title, body: note.body ?? "",
            destination: (note.destination ?? "").isEmpty ? nil : note.destination,
            reference: (note.reference ?? "").isEmpty ? nil : note.reference,
            project: (note.project ?? "").isEmpty ? nil : note.project,
            presentation: p)
    }

    static func noteDate(_ note: OutboxNote) -> Date? {
        guard let ts = note.ts else { return nil }
        let frac = ISO8601DateFormatter()
        frac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = frac.date(from: ts) { return d }
        return ISO8601DateFormatter().date(from: ts) // Go omits a zero fraction
    }

    // MARK: File protocol (mirror of internal/outbox)

    /// Unclaimed notes in file order. Torn, foreign and unreadable lines are skipped.
    static func unclaimed(in data: Data) -> [OutboxNote] {
        var claimed = Set<String>()
        var notes: [OutboxNote] = []
        let dec = JSONDecoder()
        for line in data.split(separator: 0x0A, omittingEmptySubsequences: true) {
            guard let n = try? dec.decode(OutboxNote.self, from: Data(line)), !n.id.isEmpty else { continue }
            if n.type == "claim" { claimed.insert(n.id) } else if n.type == "note" { notes.append(n) }
        }
        return notes.filter { !claimed.contains($0.id) }
    }

    /// Claims up to `batch` unclaimed notes under the shared flock and returns
    /// the ones this caller won. Returns [] if the lock cannot be taken (never
    /// risk a double delivery to make progress).
    static func claimPending(file: URL, now: Date) -> [OutboxNote] {
        let lockFD = open(file.path + ".lck", O_CREAT | O_RDWR, 0o644)
        guard lockFD >= 0 else { return [] }
        defer { close(lockFD) }
        guard flock(lockFD, LOCK_EX) == 0 else { return [] }
        defer { flock(lockFD, LOCK_UN) }

        guard let data = try? Data(contentsOf: file) else { return [] }
        let won = Array(unclaimed(in: data).prefix(batch))
        guard !won.isEmpty else { return [] }

        let stamp = ISO8601DateFormatter()
        stamp.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        var out = Data()
        if let last = data.last, last != 0x0A { out.append(0x0A) } // torn tail: start a fresh line
        for n in won {
            let claim: [String: Any] = ["v": 1, "type": "claim", "id": n.id, "by": "app", "ts": stamp.string(from: now)]
            guard let line = try? JSONSerialization.data(withJSONObject: claim, options: [.sortedKeys]) else { continue }
            out.append(line)
            out.append(0x0A)
        }
        guard let h = try? FileHandle(forWritingTo: file) else { return [] }
        defer { try? h.close() }
        do {
            try h.seekToEnd()
            try h.write(contentsOf: out)
        } catch {
            return [] // nothing claimed, nothing posted
        }
        return won
    }
}

/// The app-running signal Go reads (internal/outbox.AppRunning): an exclusive
/// flock on <support>/.app-running.lock held for the life of the primary
/// instance. The kernel drops it when the process exits or crashes, so a stale
/// file cannot claim the app is running.
enum AppPresence {
    private static var fd: Int32 = -1

    /// Acquires the lock and holds it for the life of the process. Go's probe
    /// holds it for microseconds, so a short bounded retry is enough. Returns
    /// the descriptor (tests close it to simulate exit), or -1.
    @discardableResult
    static func acquire(in dir: URL, retries: Int = 200) -> Int32 {
        let path = dir.appendingPathComponent(NotificationOutbox.presenceFileName).path
        let f = open(path, O_CREAT | O_RDWR, 0o644)
        guard f >= 0 else { return -1 }
        for _ in 0..<retries {
            if flock(f, LOCK_EX | LOCK_NB) == 0 { fd = f; return f }
            usleep(10_000)
        }
        close(f)
        return -1
    }
}

/// Polls the outbox. Started from AnnounceWatch's existing background loop.
enum NotificationOutboxWatch {
    nonisolated(unsafe) static var fileOverride: URL?
    /// Last (mtime,size) seen, so an unchanged file costs one stat per tick.
    nonisolated(unsafe) private static var lastSignature: String?

    static var file: URL {
        fileOverride ?? CommandemSupportDir.resolved.appendingPathComponent(NotificationOutbox.fileName)
    }

    private static var isTestOrSnapshotProcess: Bool {
        if NSClassFromString("XCTestCase") != nil { return true }
        let env = ProcessInfo.processInfo.environment
        return env["XCTestConfigurationFilePath"] != nil || env["POLARIS_SNAPSHOT"] != nil
            || env["COMMANDEM_SNAPSHOT"] != nil
    }

    static func resetForTesting() { lastSignature = nil }

    private static func signature(_ url: URL) -> String? {
        guard let a = try? FileManager.default.attributesOfItem(atPath: url.path) else { return nil }
        let m = (a[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0
        return "\(m)|\(a[.size] as? Int ?? 0)"
    }

    /// One poll. `deliver` defaults to the real notification manager; tests pass a sink.
    static func tick(now: Date = Date(),
                     defaults: any NotificationPreferenceStore = UserDefaults.standard,
                     deliver: (OutboxPost) -> Void = { p in
                         NotificationManager.shared.post(
                             kind: p.kind, title: p.title, body: p.body, identifier: p.identifier,
                             destination: p.destination, reference: p.reference, project: p.project,
                             presentationOverride: p.presentation)
                     }) {
        // A test or snapshot process must never read the real outbox and post
        // for real; only an explicit override file is allowed there.
        if fileOverride == nil, isTestOrSnapshotProcess { return }
        let url = file
        guard let sig = signature(url), sig != lastSignature else { return }
        let won = NotificationOutbox.claimPending(file: url, now: now)
        // Our own claim lines change the signature; remember the post-claim state.
        lastSignature = signature(url)
        for note in won {
            guard let post = NotificationOutbox.post(for: note, now: now, defaults: defaults) else { continue }
            deliver(post)
        }
        // A full batch means more may be waiting: read again next tick.
        if won.count >= NotificationOutbox.batch { lastSignature = nil }
    }
}
