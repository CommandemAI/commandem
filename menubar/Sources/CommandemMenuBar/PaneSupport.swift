import Foundation

// Small, pure helpers shared by the views that open as main-window WorkPanes
// (Discover, Review & Merge, Git rollup, Brief, Insights, Matrix). They exist so
// each defect found in review has a decidable, unit-testable fix.

/// Unsaved-text bookkeeping for Brief. `saved` is what is on disk (set when
/// loaded and after every successful write); `current` is the editor text.
struct BriefDraft: Equatable {
    var saved: String
    var current: String
    var isDirty: Bool { saved != current }
    mutating func markSaved() { saved = current }
}

/// In-memory stash of an unsaved Brief draft, for dismissals that bypass the
/// close guard (another super-pane opening clears the pane directly). It is
/// restored on the next open when it differs from the file. Process lifetime
/// only; never written to disk.
enum BriefDraftStash {
    nonisolated(unsafe) private static var stashed: String?
    static func stash(_ text: String) { stashed = text }
    static func take() -> String? { defer { stashed = nil }; return stashed }
    static func clear() { stashed = nil }
}

/// Plain-language mapping for the Matrix's refresh failure. The CLI's
/// "refresh is already in progress" is what a stacked open-close-open produces;
/// it is not an error the owner can act on.
enum MatrixLoadMessage {
    static func isBusy(_ raw: String) -> Bool {
        raw.lowercased().contains("already in progress")
    }

    /// The text to show. A failed refresh over an older result keeps that result
    /// on screen and says so.
    static func text(raw: String, hasData: Bool, title: String) -> String? {
        if isBusy(raw) {
            return hasData ? "A refresh is running. Showing the last result."
                           : "A refresh is running. Try again in a moment."
        }
        if hasData { return "Couldn't refresh the \(title). Showing the last result." }
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? "Couldn't load the \(title)." : trimmed
    }
}

/// What a Matrix load leaves on screen (audit 2026-12-03, source review item 5).
/// An unreadable result is never drawn as a blank or stale graph without saying so.
struct MatrixLoadResolution {
    var graph: SessionGraphData?
    /// Full-pane read-failure state (no graph to fall back on).
    var error: String?
    /// One line over a still-shown older graph.
    var notice: String?

    static func resolve(ok: Bool, output: String, combined: String, hasData: Bool, title: String) -> MatrixLoadResolution {
        guard ok else {
            let m = MatrixLoadMessage.text(raw: combined, hasData: hasData, title: title)
            return hasData ? MatrixLoadResolution(notice: m) : MatrixLoadResolution(error: m)
        }
        if let d = output.data(using: .utf8), let g = try? JSONDecoder().decode(SessionGraphData.self, from: d) {
            return MatrixLoadResolution(graph: g)
        }
        return hasData
            ? MatrixLoadResolution(notice: "Couldn't read the refreshed \(title). Showing the last result.")
            : MatrixLoadResolution(error: "Couldn't read the \(title). Its output was not valid.")
    }
}

/// Stable action handle for the Matrix pane, handed to the view INSTEAD of two
/// fresh closures per window-body evaluation (see WorkPaneHost). The window
/// assigns the closures; the view reads them at tap time.
@MainActor
final class MatrixPaneActions {
    var selectProject: (String) -> Void
    var openSession: (SessionGraphNode) -> Void
    var goToSessionOwner: ((ChatResumeGuard.Refusal) -> Void)?
    init(selectProject: @escaping (String) -> Void = { _ in },
         openSession: @escaping (SessionGraphNode) -> Void = { _ in }) {
        self.selectProject = selectProject
        self.openSession = openSession
    }

    /// Breaks window -> state -> actions -> closure -> window when the window closes.
    func detach() {
        selectProject = { _ in }
        openSession = { _ in }
        goToSessionOwner = nil
    }
}

// MARK: Review & Merge confirmation

/// The one app-only preference for the merge confirmation. Stored as UserDefaults
/// (per user), default ASK (key absent). Read at click time through these
/// helpers, never through an @AppStorage in a row (rows must not subscribe to
/// defaults). Settings shows it as "Ask before merging an agent branch" and
/// Settings reset clears it (it is in resettableKeys).
enum BranchMergePrefs {
    static let skipConfirmKey = "commandem.skipBranchMergeConfirm"
    static func skipsConfirmation(_ defaults: UserDefaults = .standard) -> Bool {
        defaults.bool(forKey: skipConfirmKey)
    }
    static func rememberSkip(_ defaults: UserDefaults = .standard) {
        defaults.set(true, forKey: skipConfirmKey)
    }
    static func askAgain(_ defaults: UserDefaults = .standard) {
        defaults.removeObject(forKey: skipConfirmKey)
    }
}

/// What a click on Merge does: either run now (the owner chose "Don't ask
/// again") or hold a pending confirmation that names exactly what will happen.
/// Only an explicit Merge with the toggle on is remembered; Cancel never is.
@MainActor
final class BranchMergeConfirmation: ObservableObject {
    struct Pending: Identifiable, Equatable {
        let id = UUID()
        let project: String
        let branch: String
        let target: String
        let dir: String
        var question: String { "Merge \(branch) into \(target) in \(project)?" }
    }
    @Published var pending: Pending?
    private let defaults: UserDefaults
    init(defaults: UserDefaults = .standard) { self.defaults = defaults }

    /// True when the merge should run immediately (preference read NOW).
    var runsWithoutAsking: Bool { BranchMergePrefs.skipsConfirmation(defaults) }

    func ask(project: String, branch: String, target: String, dir: String) {
        pending = Pending(project: project, branch: branch, target: target, dir: dir)
    }

    /// The owner pressed Merge. Returns what to merge; remembers only if asked.
    func confirm(remember: Bool) -> Pending? {
        defer { pending = nil }
        if remember, pending != nil { BranchMergePrefs.rememberSkip(defaults) }
        return pending
    }

    /// Cancel: nothing runs and nothing is remembered.
    func cancel() { pending = nil }
}
