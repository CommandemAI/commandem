import Combine
import Foundation
import GestureContract
import Darwin

/// Local file management only. No document becomes an active input binding.
@MainActor
final class GestureBindingSettingsModel: ObservableObject {
    static let shared = GestureBindingSettingsModel()
    static let captureLimitation = "These imported/exported files are inspection-only. Configure active desktop mouse gestures in the Mouse gestures section above."

    enum PathFailure: Error, Equatable {
        case invalidURL, symlink, notDirectory, unavailable, alreadyExists
    }

    enum OwnedState: Equatable {
        case uninspected, missing, document
        case invalid(GestureConfigurationCodecError)
        case recoveryPresent
        case unavailable(PathFailure)
    }

    enum Notice: Equatable {
        case inspected, imported, loaded, created, recovered, saved, exported
        case dirtyDraft, noDocument, revisionNotLoaded, recoveryRequired, notInRecovery
        case reviewRequired, nothingToSave
        case path(PathFailure)
        case read(GestureConfigurationFileReadError)
        case invalidImport(GestureConfigurationCodecError)
        case protectedDocument(GestureConfigurationEditorError)
        case store(GestureConfigurationStoreError)
        case exportFailed
    }

    struct Row: Identifiable {
        let id: String
        let layer: GestureBindingLayer
        let ordinal: Int
        let input: GestureInput?
        let action: ActionRef?
        let disabled: Bool?
        let inertReason: GestureConfigurationInertReason?
    }

    let supportDirectoryURL: URL
    let directoryURL: URL
    @Published private(set) var ownedState: OwnedState = .uninspected
    @Published private(set) var document: GestureConfigurationDocument?
    @Published private(set) var loadedRevision: GestureConfigurationStoreRevision?
    @Published private(set) var isDirty = false
    @Published private(set) var protection: GestureConfigurationEditorError?
    @Published private(set) var notice: Notice?

    private var ownedDocument: GestureConfigurationDocument?
    private var importedDraft = false
    private var importedSourceURL: URL?
    private var requiresFreshReview = false

    init(supportDirectoryURL: URL? = nil) {
        let support = supportDirectoryURL ?? ThemeStore.supportDir
        self.supportDirectoryURL = support
        directoryURL = support.appendingPathComponent("gestures", isDirectory: true)
    }

    var rows: [Row] {
        guard let document else { return [] }
        func rows(_ entries: [GestureConfigurationEntry], layer: GestureBindingLayer) -> [Row] {
            let name = layer == .defaults ? "defaults" : "overrides"
            return entries.enumerated().map { ordinal, entry in
                switch entry {
                case .binding(let binding):
                    return Row(id: "\(name):\(ordinal)", layer: layer, ordinal: ordinal,
                               input: binding.input, action: binding.action,
                               disabled: binding.disabled, inertReason: nil)
                case .inert(let reason, let input):
                    return Row(id: "\(name):\(ordinal)", layer: layer, ordinal: ordinal,
                               input: input, action: nil, disabled: nil, inertReason: reason)
                }
            }
        }
        return rows(document.defaults, layer: .defaults) + rows(document.overrides, layer: .overrides)
    }

    var canEdit: Bool {
        loadedRevision != nil && document != nil && protection == nil && !requiresFreshReview
    }
    var canSave: Bool { canEdit && isDirty }
    var canCreate: Bool { ownedState == .missing && !isDirty && !requiresFreshReview }
    var canRecover: Bool {
        switch ownedState {
        case .invalid, .recoveryPresent: return true
        default: return false
        }
    }
    var canExport: Bool { document != nil }

    var protectionText: String? {
        guard let protection else { return nil }
        switch protection {
        case .futureSchema: return "A future-format document is preserved for inspection and export. It cannot be edited or replaced here."
        case .unknownRootFields: return "Unknown document fields are preserved. This document is inspection-only."
        case .inertEntries: return "Unrecognized entries are preserved. This document is inspection-only."
        case .duplicateMember: return "Ambiguous duplicate JSON members are preserved. This document is inspection-only."
        default: return "The shared editor refused this document. Its original bytes are preserved."
        }
    }

    var statusText: String {
        switch notice {
        case .inspected: return "Inspected without changing local files. Load for editing before making changes."
        case .imported: return "Imported bytes are staged locally. Their source file was not changed."
        case .loaded: return "Loaded the current local file for editing."
        case .created: return "Created an empty local configuration. No Standard bindings or capture were enabled."
        case .recovered: return "Recovery is ready for an explicit replacement save. Existing archives are retained."
        case .saved: return "Saved local binding metadata. Gesture capture remains unavailable."
        case .exported: return "Exported the exact document to a new file."
        case .dirtyDraft: return "Pending edits were kept. Confirm their discard before replacing or reloading this draft."
        case .noDocument: return "There is no document to edit or export."
        case .revisionNotLoaded: return "Load for editing to review the current local file before saving."
        case .recoveryRequired: return "Recovery archives are present. Choose Recover; Create will not seed defaults or replace them."
        case .notInRecovery: return "The current local file is not in recovery. No replacement was seeded."
        case .reviewRequired: return "The file needs a fresh explicit load and review before another save. Pending edits were kept."
        case .nothingToSave: return "There are no pending edits to save."
        case .path(let reason): return Self.pathText(reason)
        case .read: return "The selected file could not be inspected as a bounded regular local file. The pending draft was kept."
        case .invalidImport: return "The imported file is invalid. Its source and the pending draft were kept."
        case .protectedDocument: return protectionText ?? "The shared editor refused this document. Its bytes were kept."
        case .store(.revisionConflict): return "The local file changed. Pending edits were kept; explicitly reload and review before saving."
        case .store(.saveCommittedButNotDurable), .store(.quarantineCommittedButNotDurable):
            return "The file operation may already be committed, but durability was not confirmed. Reload and review before retrying; rollback is not promised."
        case .store: return "The owned file operation was refused. Pending edits were kept; no success or rollback is assumed."
        case .exportFailed: return "Export could not be completed. A new output file may remain; existing source files were not replaced."
        case nil:
            switch ownedState {
            case .uninspected: return "Local binding files have not been inspected."
            case .missing: return "No local binding file exists. Create is explicit and does not enable capture."
            case .document: return "Local binding metadata is available for inspection."
            case .invalid: return "The local binding file is invalid and remains untouched. Choose Recover to preserve it in an archive."
            case .recoveryPresent: return "Recovery archives are present. No default configuration was restored."
            case .unavailable(let reason): return Self.pathText(reason)
            }
        }
    }

    @discardableResult
    func inspectIfNeeded() -> Bool {
        ownedState == .uninspected ? inspect() : true
    }

    /// No Store.load: even that operation creates a lock and can quarantine.
    @discardableResult
    func inspect() -> Bool {
        do {
            let exists = try inspectOwnedDirectory()
            let recovery = exists ? try recoveryDirectoryExists() : false
            let result: GestureConfigurationFileReadResult = exists
                ? try GestureConfigurationFileReader.read(from: directoryURL.appendingPathComponent(GestureConfigurationStore.fileName))
                : .missing
            switch result {
            case .missing:
                ownedDocument = nil
                ownedState = recovery ? .recoveryPresent : .missing
            case .invalid(let error):
                ownedDocument = nil
                ownedState = .invalid(error)
            case .document(let current):
                ownedDocument = current
                ownedState = .document
            }
            if loadedRevision == nil && !isDirty && !importedDraft { document = ownedDocument }
            updateProtection()
            notice = nil
            return true
        } catch {
            return record(error, inspection: true)
        }
    }

    @discardableResult
    func importFile(from url: URL, discardDraft: Bool = false) -> Bool {
        guard !isDirty || discardDraft else { notice = .dirtyDraft; return false }
        do {
            try Self.validateURL(url)
            guard try Self.directoryExists(url.deletingLastPathComponent()) else {
                throw PathFailure.unavailable
            }
            switch try GestureConfigurationFileReader.read(from: url) {
            case .missing: notice = .noDocument; return false
            case .invalid(let error): notice = .invalidImport(error); return false
            case .document(let imported):
                document = imported
                importedDraft = true
                importedSourceURL = url
                isDirty = true
                updateProtection()
                notice = .imported
                return true
            }
        } catch { return record(error) }
    }

    @discardableResult
    func loadForEditing(discardDraft: Bool = false) -> Bool {
        // A failed first load does not make the imported draft disposable.
        // Only a successful fresh Store.load clears the review barrier below.
        let keepFirstImport = loadedRevision == nil && importedDraft
        guard !isDirty || discardDraft || keepFirstImport else { notice = .dirtyDraft; return false }
        do {
            let store = try openStore(createDirectories: true)
            let snapshot = try store.load()
            apply(snapshot, preservingDraft: keepFirstImport && !discardDraft)
            requiresFreshReview = false
            notice = snapshotIsRecovery(snapshot) ? .recoveryRequired : .loaded
            return true
        } catch { return record(error) }
    }

    @discardableResult
    func create() -> Bool {
        guard !isDirty else { notice = .dirtyDraft; return false }
        guard !requiresFreshReview else { notice = .reviewRequired; return false }
        do {
            let empty = try GestureConfigurationEditor.create(defaults: [], overrides: [])
            let store = try openStore(createDirectories: true)
            let current = try store.load()
            switch current.state {
            case .document(let existing):
                ownedDocument = existing
                ownedState = .document
                updateProtection()
                notice = .path(.alreadyExists)
                return false
            case .recoveryRequired:
                ownedDocument = nil
                ownedState = .recoveryPresent
                notice = .recoveryRequired
                return false
            case .missing: break
            }
            let saved = try store.save(empty, expectedRevision: current.revision)
            apply(saved, preservingDraft: false)
            notice = .created
            return true
        } catch { return record(error) }
    }

    @discardableResult
    func recover() -> Bool {
        do {
            let store = try openStore(createDirectories: false)
            let snapshot = try store.load()
            guard snapshotIsRecovery(snapshot) else { notice = .notInRecovery; return false }
            apply(snapshot, preservingDraft: true)
            requiresFreshReview = false
            notice = .recovered
            return true
        } catch { return record(error) }
    }

    @discardableResult
    func save() -> Bool {
        guard !requiresFreshReview else { notice = .reviewRequired; return false }
        guard let document else { notice = .noDocument; return false }
        guard let revision = loadedRevision else { notice = .revisionNotLoaded; return false }
        guard protection == nil else { notice = .protectedDocument(protection!); return false }
        guard isDirty else { notice = .nothingToSave; return false }
        do {
            let store = try openStore(createDirectories: false)
            let snapshot = try store.save(document, expectedRevision: revision)
            apply(snapshot, preservingDraft: false)
            notice = .saved
            return true
        } catch { return record(error) }
    }

    @discardableResult
    func disable(_ input: GestureInput) -> Bool {
        edit { try GestureConfigurationEditor.disable(input, in: $0) }
    }

    @discardableResult
    func resetOverride(for input: GestureInput) -> Bool {
        edit { try GestureConfigurationEditor.resetOverride(for: input, in: $0) }
    }

    @discardableResult
    func reload(discardDraft: Bool = false) -> Bool {
        loadForEditing(discardDraft: discardDraft)
    }

    func exportData() -> Data? { document?.reexport() }

    /// Exclusive new-file export cannot replace an import or bypass owned CAS.
    @discardableResult
    func export(to url: URL) -> Bool {
        guard let data = exportData() else { notice = .noDocument; return false }
        do {
            try Self.validateURL(url)
            let owned = directoryURL.appendingPathComponent(GestureConfigurationStore.fileName)
            guard !Self.sameConservativeExportPath(url, owned),
                  importedSourceURL.map({ Self.sameConservativeExportPath(url, $0) }) != true else {
                throw PathFailure.alreadyExists
            }
            guard try Self.directoryExists(url.deletingLastPathComponent()) else {
                throw PathFailure.unavailable
            }
            let descriptor = url.withUnsafeFileSystemRepresentation { path -> Int32 in
                guard let path else { return -1 }
                return open(path, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC | O_NOFOLLOW, mode_t(0o600))
            }
            guard descriptor >= 0 else {
                if errno == EEXIST || errno == ELOOP { throw PathFailure.alreadyExists }
                throw PathFailure.unavailable
            }
            defer { _ = close(descriptor) }
            guard fchmod(descriptor, mode_t(0o600)) == 0 else { notice = .exportFailed; return false }
            var offset = 0
            while offset < data.count {
                let count = data.withUnsafeBytes { bytes in
                    Darwin.write(descriptor, bytes.baseAddress!.advanced(by: offset), data.count - offset)
                }
                if count < 0 && errno == EINTR { continue }
                guard count > 0 else { notice = .exportFailed; return false }
                offset += count
            }
            guard fsync(descriptor) == 0 else { notice = .exportFailed; return false }
            notice = .exported
            return true
        } catch { return record(error) }
    }

    private func edit(_ change: (GestureConfigurationDocument) throws -> GestureConfigurationDocument) -> Bool {
        guard !requiresFreshReview else { notice = .reviewRequired; return false }
        guard let document else { notice = .noDocument; return false }
        guard loadedRevision != nil else { notice = .revisionNotLoaded; return false }
        guard protection == nil else { notice = .protectedDocument(protection!); return false }
        do {
            self.document = try change(document)
            importedDraft = false
            isDirty = self.document?.reexport() != ownedDocument?.reexport()
            updateProtection()
            notice = nil
            return true
        } catch { return record(error) }
    }

    private func apply(_ snapshot: GestureConfigurationStoreSnapshot, preservingDraft: Bool) {
        loadedRevision = snapshot.revision
        switch snapshot.state {
        case .missing: ownedDocument = nil; ownedState = .missing
        case .document(let current): ownedDocument = current; ownedState = .document
        case .recoveryRequired: ownedDocument = nil; ownedState = .recoveryPresent
        }
        if !preservingDraft {
            document = ownedDocument
            importedDraft = false
            isDirty = false
        }
        updateProtection()
    }

    private func snapshotIsRecovery(_ snapshot: GestureConfigurationStoreSnapshot) -> Bool {
        if case .recoveryRequired = snapshot.state { return true }
        return false
    }

    private func updateProtection() {
        protection = ownedDocument.flatMap(Self.editabilityFailure)
            ?? document.flatMap(Self.editabilityFailure)
    }

    /// The public editor audits ORIGINAL bytes before every operation. Choose
    /// an absent override key and discard its result; never rebuild known rows.
    private static func editabilityFailure(_ document: GestureConfigurationDocument) -> GestureConfigurationEditorError? {
        let occupied = Set(document.overrides.compactMap { entry -> GestureInput? in
            switch entry {
            case .binding(let binding): return binding.input
            case .inert(_, let input): return input
            }
        })
        do {
            for platform in GesturePlatform.allCases {
                for surface in GestureSurface.allCases {
                    for a in GestureDirection.allCases {
                        for b in GestureDirection.allCases where a != b {
                            for c in GestureDirection.allCases where b != c {
                                for d in GestureDirection.allCases where c != d {
                                    let stroke = try GestureStroke(directions: [a, b, c, d])
                                    let input = GestureInput(platform: platform, surface: surface, pattern: .stroke(stroke))
                                    if !occupied.contains(input) {
                                        _ = try GestureConfigurationEditor.resetOverride(for: input, in: document)
                                        return nil
                                    }
                                }
                            }
                        }
                    }
                }
            }
            return .invalidConfiguration(.tooManyEntries)
        } catch let error as GestureConfigurationEditorError { return error }
        catch { return .encodingFailed }
    }

    private func inspectOwnedDirectory() throws -> Bool {
        guard try Self.directoryExists(supportDirectoryURL) else { return false }
        return try Self.directoryExists(directoryURL)
    }

    private func recoveryDirectoryExists() throws -> Bool {
        try Self.directoryExists(directoryURL.appendingPathComponent(GestureConfigurationStore.quarantineDirectoryName, isDirectory: true))
    }

    private func openStore(createDirectories: Bool) throws -> GestureConfigurationStore {
        // Validate the original authority/encoding before child URL derivation.
        try Self.validateURL(supportDirectoryURL)
        if createDirectories {
            try Self.createPrivateDirectoryIfMissing(supportDirectoryURL)
            try Self.createPrivateDirectoryIfMissing(directoryURL)
        } else {
            guard try inspectOwnedDirectory() else { throw PathFailure.unavailable }
        }
        return try GestureConfigurationStore(directoryURL: directoryURL)
    }

    private static func validateURL(_ url: URL) throws {
        let host = url.host ?? ""
        guard url.isFileURL, host.isEmpty || host.lowercased() == "localhost",
              url.user == nil, url.password == nil, url.port == nil,
              url.query == nil, url.fragment == nil,
              let encoded = URLComponents(url: url, resolvingAgainstBaseURL: false)?.percentEncodedPath,
              !encoded.contains("%00"), !url.path.utf8.contains(0),
              url.path.hasPrefix("/"), url.path != "/" else { throw PathFailure.invalidURL }
        let components = url.path.split(separator: "/", omittingEmptySubsequences: true)
        guard components.count <= 64, !components.contains("."), !components.contains("..") else {
            throw PathFailure.invalidURL
        }
    }

    /// Conservatively refuse case aliases even on case-sensitive volumes. This
    /// only compares validated component names; it never resolves a symlink.
    private static func sameConservativeExportPath(_ lhs: URL, _ rhs: URL) -> Bool {
        let left = lhs.path.split(separator: "/").joined(separator: "/")
        let right = rhs.path.split(separator: "/").joined(separator: "/")
        return left.caseInsensitiveCompare(right) == .orderedSame
    }

    /// Read-only bounded checks include ancestors; final-file O_NOFOLLOW alone
    /// cannot protect a symlinked parent. This is not a path-replacement sandbox.
    private static func directoryExists(_ url: URL) throws -> Bool {
        try validateURL(url)
        let parts = url.path.split(separator: "/", omittingEmptySubsequences: true)
        var path = ""
        for (index, part) in parts.enumerated() {
            path += "/" + part
            var info = stat()
            let result = path.withCString { lstat($0, &info) }
            if result != 0 {
                if errno == ENOENT && index == parts.count - 1 { return false }
                throw PathFailure.unavailable
            }
            if info.st_mode & mode_t(S_IFMT) == mode_t(S_IFLNK) { throw PathFailure.symlink }
            guard info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR) else { throw PathFailure.notDirectory }
            guard path.withCString({ access($0, X_OK) }) == 0 else { throw PathFailure.unavailable }
        }
        guard url.path.withCString({ access($0, R_OK | X_OK) }) == 0 else { throw PathFailure.unavailable }
        return true
    }

    private static func createPrivateDirectoryIfMissing(_ url: URL) throws {
        if try directoryExists(url) { return }
        let parent = url.deletingLastPathComponent()
        // Root is a real existing filesystem directory; no recursive creation.
        if parent.path != "/" {
            guard try directoryExists(parent) else { throw PathFailure.unavailable }
        }
        guard parent.path.withCString({ access($0, W_OK | X_OK) }) == 0 else { throw PathFailure.unavailable }
        let result = url.path.withCString { mkdir($0, mode_t(0o700)) }
        guard result == 0 || errno == EEXIST else { throw PathFailure.unavailable }
        guard try directoryExists(url) else { throw PathFailure.unavailable }
        if result == 0 {
            let descriptor = url.path.withCString { open($0, O_RDONLY | O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW) }
            guard descriptor >= 0 else { throw PathFailure.unavailable }
            defer { _ = close(descriptor) }
            guard fchmod(descriptor, mode_t(0o700)) == 0 else { throw PathFailure.unavailable }
        }
    }

    @discardableResult
    private func record(_ error: Error, inspection: Bool = false) -> Bool {
        switch error {
        case let failure as PathFailure:
            if inspection { ownedState = .unavailable(failure) }
            notice = .path(failure)
        case let failure as GestureConfigurationFileReadError: notice = .read(failure)
        case let failure as GestureConfigurationEditorError: notice = .protectedDocument(failure)
        case let failure as GestureConfigurationStoreError:
            notice = .store(failure)
            if failure == .revisionConflict || failure == .saveCommittedButNotDurable || failure == .quarantineCommittedButNotDurable {
                requiresFreshReview = true
            }
        default: notice = .path(.unavailable)
        }
        return false
    }

    private static func pathText(_ failure: PathFailure) -> String {
        switch failure {
        case .invalidURL: return "The location is not a valid local file URL. No path was repaired."
        case .symlink: return "A path component is a symbolic link. It was not followed or repaired."
        case .notDirectory: return "A required path component is not a directory. It was not replaced."
        case .unavailable: return "The local directory or its authorization is unavailable. No permission repair was attempted."
        case .alreadyExists: return "A file already exists at this location. It was not replaced."
        }
    }
}
