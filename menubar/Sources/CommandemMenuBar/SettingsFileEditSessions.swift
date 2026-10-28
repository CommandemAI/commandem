// One app-lifetime memory session; tests inject a fresh owner.
// No file/defaults draft persistence, logging, writer, or app/model mutation.
import Foundation

struct SettingsFileEditSource: Hashable {
    // The store-admission layer supplies a canonical admitted absolute source.
    // This type deliberately performs no filesystem access/normalization.
    let admittedPath: String
    init?(admittedPath: String) {
        guard admittedPath.hasPrefix("/"), !admittedPath.utf8.contains(0) else { return nil }
        self.admittedPath = admittedPath
    }
}

@MainActor
protocol SettingsFileRetainedSession: AnyObject {
    var hasRecoverableDraft: Bool { get }
}

extension SettingsFileAutosaveAdapter: SettingsFileRetainedSession {}

@MainActor
final class SettingsFileEditSessions {
    static let shared = SettingsFileEditSessions()
    // Tests must inject a new owner, never shared app state.
    init() {}

    enum AdmissionFailure: Error {
        case retainedDifferentSource
        case incompatibleSessionType
    }

    @MainActor
    private final class Entry {
        let id = UUID()
        let source: SettingsFileEditSource
        let session: any SettingsFileRetainedSession
        var attachments = 0
        init(source: SettingsFileEditSource, session: any SettingsFileRetainedSession) {
            self.source = source
            self.session = session
        }
    }

    @MainActor
    final class Lease<Session: SettingsFileRetainedSession> {
        private weak var owner: SettingsFileEditSessions?
        private let entryID: UUID
        private let retainedSession: Session
        private(set) var isActive = true
        fileprivate init(owner: SettingsFileEditSessions, entryID: UUID, session: Session) {
            self.owner = owner
            self.entryID = entryID
            retainedSession = session
        }
        var session: Session? { isActive ? retainedSession : nil }
        // UI calls this on disappearance. Dropping an unreleased lease is a
        // conservative retention leak, never silent draft eviction.
        func release() {
            guard isActive else { return }
            isActive = false
            owner?.release(entryID: entryID)
        }
    }

    // Exactly one retained source/session; no abandoned-source dictionary.
    private var retained: Entry?
    var retainedSourceCount: Int { retained == nil ? 0 : 1 }

    func acquire<Session: SettingsFileRetainedSession>(
        source: SettingsFileEditSource, make: () throws -> Session
    ) throws -> Lease<Session> {
        retireCompletedUnmountedSession()
        if let entry = retained {
            if entry.source == source { return try lease(entry) }
            // A dirty OR still-mounted source can never be implicitly replaced.
            guard entry.attachments == 0, !entry.session.hasRecoverableDraft else {
                throw AdmissionFailure.retainedDifferentSource
            }
        }
        // Completed/unmounted cache was already retired above. A failed fresh
        // factory installs no replacement. Dirty or still-mounted entries were
        // preserved/refused before this point, never silently evicted.
        let entry = Entry(source: source, session: try make())
        retained = entry
        return try lease(entry)
    }

    // Reopen the exact retained draft when CLI/path discovery is temporarily
    // unavailable. The app owner is global; isolated tests get their own owner.
    // No new source is inferred, file read, or writer action performed here.
    func resumeRetained<Session: SettingsFileRetainedSession>() throws -> Lease<Session>? {
        retireCompletedUnmountedSession()
        guard let entry = retained else { return nil }
        return try lease(entry)
    }

    // Last release can precede a writer's completion. Lazily retire that
    // now-clean entry only on the next explicit attach/resume request, so a
    // fresh UI load can observe disk. No observer, timer or draft eviction.
    private func retireCompletedUnmountedSession() {
        guard let entry = retained, entry.attachments == 0,
              !entry.session.hasRecoverableDraft else { return }
        retained = nil
    }

    private func lease<Session: SettingsFileRetainedSession>(_ entry: Entry) throws -> Lease<Session> {
        guard let typed = entry.session as? Session else { throw AdmissionFailure.incompatibleSessionType }
        entry.attachments += 1
        return Lease(owner: self, entryID: entry.id, session: typed)
    }

    private func release(entryID: UUID) {
        guard let entry = retained, entry.id == entryID, entry.attachments > 0 else { return }
        entry.attachments -= 1
        if entry.attachments == 0, !entry.session.hasRecoverableDraft {
            retained = nil
        }
    }
}
