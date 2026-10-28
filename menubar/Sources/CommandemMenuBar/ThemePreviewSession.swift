import Foundation
import Combine

/// A single open picker owns one preview lease. Preview changes are memory-only;
/// `persist` is invoked exactly once per Keep click and never by navigation.
@MainActor
final class ThemePreviewSession: ObservableObject {
    struct Catalog {
        let choices: [ThemeStore.Choice]
        let activeID: String
    }

    struct Dependencies {
        var catalog: () async throws -> Catalog
        var palette: (String) async throws -> LoadedTheme
        var acquire: () -> UUID
        var owns: (UUID) -> Bool
        var preview: (UUID, LoadedTheme?) -> Bool
        var release: (UUID) -> Void
        /// Persists and reloads the durable selection. Success ends this lease.
        /// Failure must leave the lease and its last valid preview intact.
        var persist: (UUID, String) async throws -> Void
    }

    @Published private(set) var choices: [ThemeStore.Choice] = []
    @Published private(set) var selectedID = ""
    @Published private(set) var loading = false
    @Published private(set) var saving = false
    @Published private(set) var error: String?
    @Published private(set) var hasCatalog = false
    @Published private(set) var previewReady = false
    @Published private(set) var closed = false

    private let dependencies: Dependencies
    private var lease: UUID?
    private var epoch: UInt = 0
    private var paletteTask: Task<Void, Never>?

    /// Optional synchronous display fixture. It seeds catalogue presentation
    /// only: no lease is acquired, no preview is applied, and Keep remains
    /// unavailable. Normal production callers omit initialCatalog and call begin().
    init(dependencies: Dependencies, initialCatalog: Catalog? = nil) {
        self.dependencies = dependencies
        if let catalog = initialCatalog {
            var seen: Set<String> = []
            choices = catalog.choices.filter { !$0.id.isEmpty && seen.insert($0.id).inserted }
            if catalog.activeID.isEmpty || choices.contains(where: { $0.id == catalog.activeID }) {
                selectedID = catalog.activeID
                hasCatalog = true
            } else {
                error = "The display catalogue does not contain its selected theme."
            }
        }
    }

    var canKeep: Bool {
        !closed && hasCatalog && previewReady && !loading && !saving
            && lease.map(dependencies.owns) == true
    }

    /// The explicit empty ID is the existing appearance/accent preset, not a
    /// particular light/dark palette or an instruction to reset those prefs.
    var orderedIDs: [String] { [""] + choices.map(\.id) }

    func begin() async {
        guard lease == nil, !closed else { return }
        let token = dependencies.acquire()
        lease = token
        guard dependencies.owns(token) else { invalidateLease(); return }
        loading = true
        epoch &+= 1
        let request = epoch
        do {
            let catalog = try await dependencies.catalog()
            guard current(token, request: request) else { return }
            var seen: Set<String> = []
            choices = catalog.choices.filter { !$0.id.isEmpty && seen.insert($0.id).inserted }
            guard catalog.activeID.isEmpty || choices.contains(where: { $0.id == catalog.activeID }) else {
                throw Failure("The current theme is not in the theme list. Close and reopen the picker after checking your theme files.")
            }
            hasCatalog = true
            selectedID = catalog.activeID
            loading = false
            select(selectedID)
        } catch {
            guard current(token, request: request) else { return }
            loading = false
            self.error = error.localizedDescription
        }
    }

    func retryCatalog() async {
        guard !closed, !saving, !hasCatalog else { return }
        if let lease { dependencies.release(lease) }
        lease = nil
        error = nil
        await begin()
    }

    @discardableResult
    func select(_ id: String) -> Task<Void, Never>? {
        guard !closed, !saving, hasCatalog, orderedIDs.contains(id), let token = lease else { return nil }
        guard dependencies.owns(token) else { invalidateLease(); return nil }
        paletteTask?.cancel()
        epoch &+= 1
        let request = epoch
        selectedID = id
        error = nil
        previewReady = false
        if id.isEmpty {
            loading = false
            previewReady = dependencies.preview(token, nil)
            if !previewReady { invalidateLease() }
            return nil
        }
        loading = true
        paletteTask = Task { [weak self] in
            guard let self else { return }
            do {
                let palette = try await dependencies.palette(id)
                guard current(token, request: request) else { return }
                loading = false
                previewReady = dependencies.preview(token, palette)
                if !previewReady { invalidateLease() }
            } catch {
                guard current(token, request: request) else { return }
                loading = false
                self.error = error.localizedDescription
            }
        }
        return paletteTask
    }

    func cycle(_ delta: Int) {
        guard !saving, hasCatalog, !closed else { return }
        let ids = orderedIDs
        guard let index = ids.firstIndex(of: selectedID), !ids.isEmpty else { return }
        let next = ((index + delta) % ids.count + ids.count) % ids.count
        select(ids[next])
    }

    @discardableResult
    func keep() async -> Bool {
        validateOwnership()
        guard canKeep, let token = lease else { return false }
        guard dependencies.owns(token) else { invalidateLease(); return false }
        saving = true
        error = nil
        do {
            try await dependencies.persist(token, selectedID)
            saving = false
            // A successful persistence operation owns lease removal. It reloads
            // durable state before publishing the final redraw.
            lease = nil
            closed = true
            return true
        } catch {
            saving = false
            if dependencies.owns(token) {
                self.error = error.localizedDescription
            } else {
                invalidateLease()
            }
            return false
        }
    }

    /// While Keep is pending, the panel must remain open and disable close,
    /// Escape, selection and Cancel. An already launched CLI persistence write
    /// cannot honestly be undone merely by cancelling a Swift Task.
    @discardableResult
    func cancel() -> Bool {
        guard !saving else { return false }
        paletteTask?.cancel()
        epoch &+= 1
        if let token = lease { dependencies.release(token) }
        lease = nil
        closed = true
        loading = false
        return true
    }

    private func current(_ token: UUID, request: UInt) -> Bool {
        guard !closed && lease == token && epoch == request else { return false }
        guard dependencies.owns(token) else { invalidateLease(); return false }
        return true
    }

    func validateOwnership() {
        guard !closed, let lease, !dependencies.owns(lease) else { return }
        invalidateLease()
    }

    private func invalidateLease() {
        paletteTask?.cancel()
        epoch &+= 1
        lease = nil
        loading = false
        previewReady = false
        error = "The theme changed elsewhere. Close and reopen this picker to preview the current selection."
    }

    struct Failure: LocalizedError {
        let message: String
        init(_ message: String) { self.message = message }
        var errorDescription: String? { message }
    }
}
