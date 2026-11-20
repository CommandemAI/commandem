import AppKit
import SwiftUI

// ImportProjectsSheet is the review screen for "scan a whole directory, then
// decide which projects to register" (owner request 2026-10-12). The prior
// path -- the empty-state "Scan for projects" button -- shelled a blind
// `scan --yes` on ~/Code with no chance to deselect a project before it was
// registered. This sheet makes the scan -> review -> apply flow explicit:
// choose a folder + depth, run `commandem scan --json` (which only
// DISCOVERS -- it writes nothing), then let the user tick exactly which
// candidates to register before anything touches the registry.
//
// The two phases map 1:1 onto the CLI's own dry-run/apply split documented
// in cmd/commandem/scan.go: discovery is `scan --json --path P --depth D`
// (always read-only, even without --dry-run), and applying the selection is
// `scan --json --only <path> --only <path> ...` (registers EXACTLY those
// paths through the same manifest/check-detection path the bulk --yes flow
// uses).
//
// Selection state is a plain `Set<String>` of candidate paths -- the SAME
// shape CommandemWindow's sidebar bulk-select (`bulkSelected`) already
// uses for "tick several rows, act on them together". The filtering +
// select-all/deselect-all/default-selection LOGIC lives in `ImportSelection`
// as pure functions with no SwiftUI dependency, so it is unit-testable
// without rendering a view (and so a selection bug surfaces as a fast,
// deterministic test failure rather than something only caught by eye).

/// One discovered candidate, decoded from `commandem scan --json`'s
/// `candidates` array. Equatable + Identifiable (by `path`, which is unique)
/// so a List over `[ScanCandidate]` diffs cheaply.
struct ScanCandidate: Decodable, Equatable, Identifiable, Sendable {
    var id: String { path }
    let path: String
    let name: String
    /// "git" or "workspace" (a conservatively-detected non-git project
    /// folder -- see cmd/commandem/scan.go's isLikelyWorkspace).
    let kind: String
    let alreadyRegistered: Bool
    var detected: Detected = Detected()
    let defaultSelected: Bool
    let reason: String

    struct Detected: Decodable, Equatable, Sendable {
        var checkCommand: String?
        var language: String?

        enum CodingKeys: String, CodingKey {
            case checkCommand = "check_command"
            case language
        }

        init() {}
        init(checkCommand: String? = nil, language: String? = nil) {
            self.checkCommand = checkCommand
            self.language = language
        }
    }

    enum CodingKeys: String, CodingKey {
        case path, name, kind
        case alreadyRegistered = "already_registered"
        case detected
        case defaultSelected = "default_selected"
        case reason
    }
}

/// The top-level `scan --json` discovery object (cmd/commandem/scan.go's
/// `scanJSONOut`).
struct ScanDiscoveryResponse: Decodable, Sendable {
    let schemaVersion: Int
    let root: String
    let candidates: [ScanCandidate]

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case root, candidates
    }
}

/// The `scan --json --only ...` apply-result object (cmd/commandem/scan.go's
/// `scanApplyResult`). The CLI sends `registered`/`already_registered`/
/// `failed` as plain (never `,omitempty`) `[]string` fields -- `nonNilStrings`
/// guarantees each is always `[]`, never a missing key or `null`, even on an
/// ordinary successful apply with nothing already-registered and nothing
/// failed (this was itself a fixed bug: an earlier revision DID omit an
/// empty slice, which is exactly the "keyNotFound" trap a synthesized Swift
/// Decodable falls into -- it does NOT fall back to a property's default
/// value for a MISSING key, only for a present-but-null one). Decoded
/// explicitly here as a defensive floor against that class recurring,
/// pinned by testScanApplyResponseDecodesGoJSONShapeIncludingFailed.
struct ScanApplyResponse: Decodable, Sendable {
    var registered: [String] = []
    var alreadyRegistered: [String] = []
    var failed: [String] = []
    var withCheckCommand: Int = 0

    enum CodingKeys: String, CodingKey {
        case registered
        case alreadyRegistered = "already_registered"
        case failed
        case withCheckCommand = "with_check_command"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        registered = try c.decodeIfPresent([String].self, forKey: .registered) ?? []
        alreadyRegistered = try c.decodeIfPresent([String].self, forKey: .alreadyRegistered) ?? []
        failed = try c.decodeIfPresent([String].self, forKey: .failed) ?? []
        withCheckCommand = try c.decodeIfPresent(Int.self, forKey: .withCheckCommand) ?? 0
    }
}

/// Pure selection-model logic for the Import sheet. No SwiftUI, no file/
/// subprocess I/O -- just Set/Array transforms, so the behavior the owner
/// asked for (search filtering, "Select all"/"Deselect all" acting on the
/// CURRENTLY FILTERED rows, already-registered rows never selectable) is
/// unit-testable directly, independent of rendering.
enum ImportSelection {
    /// Rows whose name or path contains `query` (case-insensitive). An
    /// empty/whitespace-only query matches everything.
    static func matches(_ candidate: ScanCandidate, query: String) -> Bool {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return true }
        return candidate.name.lowercased().contains(q) || candidate.path.lowercased().contains(q)
    }

    static func filtered(_ candidates: [ScanCandidate], query: String) -> [ScanCandidate] {
        candidates.filter { matches($0, query: query) }
    }

    /// Select every row in `filtered` that is actually selectable (not
    /// already registered), leaving any selection OUTSIDE the current
    /// filter untouched. "Acts on the currently filtered rows" is the
    /// contract the Select All button's `.help` states.
    static func selectAll(current: Set<String>, filtered: [ScanCandidate]) -> Set<String> {
        var next = current
        for c in filtered where !c.alreadyRegistered {
            next.insert(c.path)
        }
        return next
    }

    /// Deselect every row in `filtered`, leaving any selection outside the
    /// current filter untouched.
    static func deselectAll(current: Set<String>, filtered: [ScanCandidate]) -> Set<String> {
        var next = current
        for c in filtered {
            next.remove(c.path)
        }
        return next
    }

    /// The selection right after a scan completes: each candidate's own
    /// Go-computed `default_selected` (git repo, not yet registered).
    static func defaultSelection(_ candidates: [ScanCandidate]) -> Set<String> {
        Set(candidates.filter(\.defaultSelected).map(\.path))
    }

    /// How many of `candidates` are actually selected right now (clamped to
    /// candidates that exist -- a stale path in `selected` left over from a
    /// previous scan is never counted). Backs the "N of M selected" label.
    static func selectedCount(_ selected: Set<String>, among candidates: [ScanCandidate]) -> Int {
        candidates.filter { selected.contains($0.path) }.count
    }
}

/// `path` relative to `root`, with the leading separator stripped; falls
/// back to the full path if it isn't actually under root (defensive --
/// should always hold given scan's own root).
func importRelativePath(_ path: String, root: String) -> String {
    guard !root.isEmpty, path.hasPrefix(root) else { return path }
    var rest = String(path.dropFirst(root.count))
    while rest.hasPrefix("/") { rest.removeFirst() }
    return rest.isEmpty ? "." : rest
}

private enum ImportPhase: Equatable {
    case chooseFolder
    case scanning
    case review
    case applying
}

struct ImportProjectsSheet: View {
    let commandemPath: String?
    let model: CommandemModel
    /// Snapshot/test fixture seam (the SharedPermissionsView `preview:`
    /// pattern): when set, the sheet opens directly into the review phase
    /// with this response and never shells the CLI.
    var previewResponse: ScanDiscoveryResponse? = nil

    @Environment(\.dismiss) private var dismiss

    @State private var folder = (NSHomeDirectory() as NSString).appendingPathComponent("Code")
    @State private var depth = 2
    @State private var phase: ImportPhase = .chooseFolder
    @State private var root = ""
    @State private var candidates: [ScanCandidate] = []
    @State private var selected: Set<String> = []
    @State private var searchText = ""
    @State private var errorMessage: String?

    private var filteredCandidates: [ScanCandidate] {
        ImportSelection.filtered(candidates, query: searchText)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text("Import projects from a folder").font(.title2).bold()
            switch phase {
            case .chooseFolder: chooseFolderStep
            case .scanning: scanningStep
            case .review, .applying: reviewStep
            }
        }
        .padding(20)
        .frame(width: 560,
              height: (phase == .review || phase == .applying) ? 540 : 230)
        .task {
            if let previewResponse {
                root = previewResponse.root
                candidates = previewResponse.candidates
                selected = ImportSelection.defaultSelection(previewResponse.candidates)
                phase = .review
            }
        }
    }

    // MARK: Step 1 -- choose a folder + depth

    private var chooseFolderStep: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text("Scan a directory for git repositories and other project folders. Nothing is registered until you choose which ones on the next screen.")
                .font(.callout).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            HStack(spacing: Space.sm) {
                TextField("/path/to/scan", text: $folder)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(.body, design: .monospaced))
                    .autocorrectionDisabled()
                Button("Browse…") {
                    chooseDirectory(message: "Choose a folder to scan for projects") { path in
                        folder = path
                    }
                }
            }

            Stepper("Depth: \(depth) level\(depth == 1 ? "" : "s")", value: $depth, in: 1...6)
                .help("How many directory levels deep to search. Higher finds more nested repos but takes longer.")

            if let errorMessage {
                Label(errorMessage, systemImage: "exclamationmark.triangle.fill")
                    .font(.callout).foregroundStyle(StatusPalette.warn)
                    .fixedSize(horizontal: false, vertical: true)
            }

            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Scan") { Task { await runScan() } }
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
                    .disabled(folder.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
    }

    // MARK: Step 2 -- scanning (brief, async)

    private var scanningStep: some View {
        VStack(spacing: Space.md) {
            ProgressView()
            Text("Scanning \(folder)…").font(.callout).foregroundStyle(.secondary)
            HStack { Spacer(); Button("Cancel") { dismiss() } }
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, Space.xl)
    }

    // MARK: Step 3 -- review + select

    private var reviewStep: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Filter by name or path", text: $searchText)
                    .textFieldStyle(.plain)
                if !searchText.isEmpty {
                    Button { searchText = "" } label: { Image(systemName: "xmark.circle.fill") }
                        .buttonStyle(.plain).foregroundStyle(.secondary)
                }
            }
            .padding(Space.sm)
            .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))

            HStack(spacing: Space.sm) {
                Button("Select all") {
                    selected = ImportSelection.selectAll(current: selected, filtered: filteredCandidates)
                }
                .help("Select every project currently shown below (the search filter above, if any).")
                .disabled(filteredCandidates.isEmpty)
                Button("Deselect all") {
                    selected = ImportSelection.deselectAll(current: selected, filtered: filteredCandidates)
                }
                .help("Deselect every project currently shown below (the search filter above, if any).")
                .disabled(filteredCandidates.isEmpty)
                Spacer()
                Text("\(ImportSelection.selectedCount(selected, among: candidates)) of \(candidates.count) selected")
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("import.selection.count")
            }

            candidateList

            if let errorMessage {
                Label(errorMessage, systemImage: "exclamationmark.triangle.fill")
                    .font(.callout).foregroundStyle(StatusPalette.warn)
                    .fixedSize(horizontal: false, vertical: true)
            }

            HStack {
                Button("Scan a different folder") {
                    phase = .chooseFolder
                    candidates = []
                    selected = []
                    searchText = ""
                    errorMessage = nil
                }
                .disabled(phase == .applying)
                Spacer()
                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                    .disabled(phase == .applying)
                Button(addButtonTitle) { Task { await applySelection() } }
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
                    .disabled(selected.isEmpty || phase == .applying)
                if phase == .applying { ProgressView().controlSize(.small) }
            }
        }
    }

    @ViewBuilder private var candidateList: some View {
        if candidates.isEmpty {
            VStack(spacing: Space.sm) {
                Image(systemName: "folder.badge.questionmark")
                    .font(.system(size: 34)).foregroundStyle(.secondary)
                Text("No git repositories or project folders found under\n\(root).")
                    .font(.callout).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if filteredCandidates.isEmpty {
            Text("No projects match \"\(searchText)\".")
                .font(.callout).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            // A real SwiftUI List -- NSTableView-backed and virtualized, so
            // a tree with hundreds of candidates never materializes every
            // row's view at once. Per-row identity IS the affordance here
            // (the doctrine's sidebar/inbox exception to the document-
            // rendering rule): each row is an independent checkbox toggle,
            // not scrolled prose, so there is no single-document rewrite to
            // make.
            List(filteredCandidates) { candidate in
                ImportCandidateRow(
                    name: candidate.name,
                    relativePath: importRelativePath(candidate.path, root: root),
                    kind: candidate.kind,
                    language: candidate.detected.language,
                    checkCommand: candidate.detected.checkCommand,
                    reason: candidate.reason,
                    alreadyRegistered: candidate.alreadyRegistered,
                    isSelected: selected.contains(candidate.path),
                    onToggle: { toggle(candidate.path) }
                )
                .equatable()
            }
            .listStyle(.inset(alternatesRowBackgrounds: true))
            .frame(minHeight: 260, maxHeight: .infinity)
        }
    }

    private var addButtonTitle: String {
        "Add \(selected.count) project\(selected.count == 1 ? "" : "s")"
    }

    private func toggle(_ path: String) {
        if selected.contains(path) { selected.remove(path) } else { selected.insert(path) }
    }

    // MARK: Subprocess calls (never from `body`)

    @MainActor
    private func runScan() async {
        errorMessage = nil
        phase = .scanning
        let expanded = (folder as NSString).expandingTildeInPath
        let result = await CommandemExec.capture(commandemPath: commandemPath,
            ["scan", "--json", "--path", expanded, "--depth", "\(depth)"])
        guard result.ok, let data = result.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(ScanDiscoveryResponse.self, from: data)
        else {
            errorMessage = firstLine(of: result.combined) ?? "Scan failed."
            phase = .chooseFolder
            return
        }
        root = decoded.root
        candidates = decoded.candidates
        selected = ImportSelection.defaultSelection(decoded.candidates)
        phase = .review
    }

    @MainActor
    private func applySelection() async {
        guard !selected.isEmpty else { return }
        errorMessage = nil
        phase = .applying
        var args = ["scan", "--json"]
        for path in selected { args += ["--only", path] }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        // Decode the JSON body regardless of the process exit code: a
        // non-empty "failed" array (checked below) is itself reported via a
        // non-zero exit (cmd/commandem/scan.go's cmdScanApply), so a
        // well-formed response with failures must still be read, not
        // treated as a transport error.
        guard let data = result.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(ScanApplyResponse.self, from: data)
        else {
            errorMessage = firstLine(of: result.combined) ?? "Registration failed."
            phase = .review
            return
        }
        guard decoded.failed.isEmpty else {
            errorMessage = "Registered \(decoded.registered.count), but \(decoded.failed.count) failed: "
                + decoded.failed.map { ($0 as NSString).lastPathComponent }.joined(separator: ", ")
            phase = .review
            return
        }
        model.refreshProjectsFromStatus()
        model.flash("Added \(decoded.registered.count) project\(decoded.registered.count == 1 ? "" : "s")")
        dismiss()
    }

    private func firstLine(of s: String) -> String? {
        let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        return trimmed.split(separator: "\n").first.map(String.init)
    }
}

/// One review-screen row: a checkbox (disabled + marked when already
/// registered) + name + kind badge + relative path + detected tooling.
/// Equatable over value data only (closures excluded), the ChatMessageRow/
/// SelectableProjectRow pattern -- a toggle on one row must not re-render
/// every other row in the list.
struct ImportCandidateRow: View, Equatable {
    let name: String
    let relativePath: String
    let kind: String // "git" | "workspace"
    let language: String?
    let checkCommand: String?
    let reason: String
    let alreadyRegistered: Bool
    let isSelected: Bool
    var onToggle: () -> Void = {}

    static func == (a: Self, b: Self) -> Bool {
        a.name == b.name && a.relativePath == b.relativePath && a.kind == b.kind
            && a.language == b.language && a.checkCommand == b.checkCommand
            && a.reason == b.reason && a.alreadyRegistered == b.alreadyRegistered
            && a.isSelected == b.isSelected
    }

    private var checkboxSymbol: String {
        if alreadyRegistered { return "checkmark.circle.fill" }
        return isSelected ? "checkmark.square.fill" : "square"
    }

    private var subtitle: String? {
        if alreadyRegistered { return reason }
        if let checkCommand { return "check: \(checkCommand)" }
        if kind == "workspace" { return reason }
        return nil
    }

    var body: some View {
        Button(action: onToggle) {
            HStack(alignment: .top, spacing: Space.sm) {
                Image(systemName: checkboxSymbol)
                    .foregroundStyle(alreadyRegistered ? .secondary : (isSelected ? Color.accentColor : .secondary))
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(name).font(.callout.weight(.medium))
                        kindBadge
                        if alreadyRegistered {
                            Text("already added").font(.caption2).foregroundStyle(.secondary)
                                .padding(.horizontal, 5).padding(.vertical, 1)
                                .background(Color.secondary.opacity(0.12), in: Capsule())
                        } else if let language {
                            Text(language).font(.caption2).foregroundStyle(.secondary)
                        }
                    }
                    Text(relativePath).font(.caption).foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .lineLimit(1).truncationMode(.middle)
                    if let subtitle {
                        Text(subtitle).font(.caption2).foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
            .opacity(alreadyRegistered ? 0.55 : 1)
        }
        .buttonStyle(.plain)
        .disabled(alreadyRegistered)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(accessibilityLabelText)
    }

    private var accessibilityLabelText: String {
        let kindText = kind == "git" ? "git repository" : "possible project folder"
        let stateText = alreadyRegistered ? "already added" : (isSelected ? "selected" : "not selected")
        return "\(name), \(kindText), \(stateText)"
    }

    @ViewBuilder private var kindBadge: some View {
        Text(kind == "git" ? "git" : "folder")
            .font(.caption2.weight(.semibold))
            .padding(.horizontal, 5).padding(.vertical, 1)
            .background((kind == "git" ? Color.accentColor : Color.secondary).opacity(0.15), in: Capsule())
            .foregroundStyle(kind == "git" ? Color.accentColor : .secondary)
    }
}
