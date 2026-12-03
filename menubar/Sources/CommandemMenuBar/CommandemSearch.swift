import AppKit
import SwiftUI

// CommandemSearch is the backing model for cross-project (or per-project)
// code search. Shells `commandem search --json <query>` which runs
// `git grep` in parallel across all registered projects. Non-git
// projects are skipped on the Go side. Pure transport: the Go verb
// owns the search; this decodes + renders.
@MainActor
final class CommandemSearch: ObservableObject {
    @Published var results: [ProjectGroup] = []
    @Published var totalMatches = 0
    @Published var loading = false
    @Published var lastError: String?
    @Published var replacePlan: ReplacePlan?
    @Published var replaceLoading = false

    struct SearchResult: Identifiable, Hashable {
        let id = UUID()
        let project: String
        let workingDir: String
        let file: String
        let line: Int
        let text: String
    }

    struct ProjectGroup: Identifiable {
        let project: String
        let workingDir: String
        let matches: [SearchResult]
        let truncated: Bool
        var id: String { project }
    }

    struct ReplacePlan: Decodable, Identifiable, Equatable {
        let project: String
        let find: String
        let replacement: String
        let files: Int
        let replacements: Int
        let planHash: String
        let diff: String
        let diffTruncated: Bool
        let skippedBinary: [String]
        let skippedLarge: [String]
        let applied: Bool
        var id: String { planHash }

        enum CodingKeys: String, CodingKey {
            case project, find, replacement, files, replacements, diff, applied
            case planHash = "plan_hash"
            case diffTruncated = "diff_truncated"
            case skippedBinary = "skipped_binary"
            case skippedLarge = "skipped_large"
        }

        init(project: String, find: String, replacement: String, files: Int,
             replacements: Int, planHash: String, diff: String,
             diffTruncated: Bool = false, skippedBinary: [String] = [],
             skippedLarge: [String] = [], applied: Bool = false) {
            self.project = project
            self.find = find
            self.replacement = replacement
            self.files = files
            self.replacements = replacements
            self.planHash = planHash
            self.diff = diff
            self.diffTruncated = diffTruncated
            self.skippedBinary = skippedBinary
            self.skippedLarge = skippedLarge
            self.applied = applied
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            project = try c.decode(String.self, forKey: .project)
            find = try c.decode(String.self, forKey: .find)
            replacement = try c.decode(String.self, forKey: .replacement)
            files = try c.decode(Int.self, forKey: .files)
            replacements = try c.decode(Int.self, forKey: .replacements)
            planHash = try c.decode(String.self, forKey: .planHash)
            diff = try c.decode(String.self, forKey: .diff)
            diffTruncated = try c.decodeIfPresent(Bool.self, forKey: .diffTruncated) ?? false
            skippedBinary = try c.decodeIfPresent([String].self, forKey: .skippedBinary) ?? []
            skippedLarge = try c.decodeIfPresent([String].self, forKey: .skippedLarge) ?? []
            applied = try c.decode(Bool.self, forKey: .applied)
        }
    }

    // Wire types matching the Go JSON output:
    //   {"query":"…","results":[{project,working_dir,matches:[{file,line,text}],truncated}],"skipped_non_git":[…]}
    private struct SearchResponse: Decodable {
        let query: String?
        let results: [ProjectResult]
        let skippedNonGit: [String]?
        enum CodingKeys: String, CodingKey {
            case query, results
            case skippedNonGit = "skipped_non_git"
        }
    }

    private struct ProjectResult: Decodable {
        let project: String
        let workingDir: String
        let matches: [MatchEntry]
        let truncated: Bool?
        enum CodingKeys: String, CodingKey {
            case project, matches, truncated
            case workingDir = "working_dir"
        }
    }

    private struct MatchEntry: Decodable {
        let file: String
        let line: Int
        let text: String
    }

    func search(commandemPath: String?, query: String, ext: String,
                caseInsensitive: Bool) async {
        let trimmed = query.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty else { return }

        loading = true
        lastError = nil
        defer { loading = false }

        var args = ["search", "--json"]
        if !ext.isEmpty { args += ["--ext", ext] }
        if caseInsensitive { args.append("-i") }
        args.append(trimmed)

        let r = await CommandemExec.capture(commandemPath: commandemPath, args)

        guard r.ok else {
            // Exit 0 with empty results is "no matches"; non-zero is an
            // actual error worth surfacing.
            let msg = r.combined.split(separator: "\n").first
                .map(String.init) ?? "search failed (exit \(r.exitCode))"
            lastError = msg
            results = []
            totalMatches = 0
            return
        }

        guard let data = r.output.data(using: .utf8) else {
            lastError = "could not decode search output."
            results = []
            totalMatches = 0
            return
        }

        do {
            let resp = try JSONDecoder().decode(SearchResponse.self, from: data)
            var groups: [ProjectGroup] = []
            var total = 0
            for pr in resp.results {
                let matches = pr.matches.map { m in
                    SearchResult(project: pr.project, workingDir: pr.workingDir,
                                 file: m.file, line: m.line, text: m.text)
                }
                total += matches.count
                groups.append(ProjectGroup(
                    project: pr.project, workingDir: pr.workingDir,
                    matches: matches, truncated: pr.truncated ?? false))
            }
            results = groups
            totalMatches = total
        } catch {
            NSLog("commandem: search decode failed: %@", String(describing: error))
            lastError = UserErrorText.describe(error, fallback: "Could not read search results. Try again.")
            results = []
            totalMatches = 0
        }
    }

    func searchLocal(project: String, workingDir: String, query: String,
                     ext: String, caseInsensitive: Bool) async {
        let trimmed = query.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty else { return }

        loading = true
        lastError = nil
        defer { loading = false }

        var args = ["grep", "-n", "--no-color"]
        if caseInsensitive { args.append("-i") }
        if !ext.isEmpty {
            args += ["--", trimmed, "--", "*\(ext)"]
        } else {
            args.append(trimmed)
        }

        let output = await runGitGrep(args: args, in: workingDir)
        guard let output else {
            results = []
            totalMatches = 0
            return
        }

        var matches: [SearchResult] = []
        for line in output.split(separator: "\n") {
            let s = String(line)
            guard let colonIdx = s.firstIndex(of: ":"),
                  let lineEnd = s[s.index(after: colonIdx)...].firstIndex(of: ":") else {
                continue
            }
            let file = String(s[s.startIndex..<colonIdx])
            let lineNum = Int(s[s.index(after: colonIdx)..<lineEnd]) ?? 0
            let text = String(s[s.index(after: lineEnd)...])
            matches.append(SearchResult(
                project: project, workingDir: workingDir,
                file: file, line: lineNum, text: text))
        }

        if matches.isEmpty {
            results = []
            totalMatches = 0
        } else {
            results = [ProjectGroup(project: project, workingDir: workingDir,
                                    matches: matches, truncated: false)]
            totalMatches = matches.count
        }
    }

    func previewReplace(commandemPath: String?, project: String, find: String,
                        replacement: String, ext: String,
                        caseInsensitive: Bool) async -> Bool {
        replaceLoading = true
        lastError = nil
        replacePlan = nil
        defer { replaceLoading = false }
        let r = await CommandemExec.capture(
            commandemPath: commandemPath,
            Self.replacementArgs(project: project, find: find, replacement: replacement,
                            ext: ext, caseInsensitive: caseInsensitive))
        guard r.ok else {
            lastError = r.combined.split(separator: "\n").first.map(String.init)
                ?? "replacement preview failed (exit \(r.exitCode))"
            return false
        }
        guard let data = r.output.data(using: .utf8),
              let plan = try? JSONDecoder().decode(ReplacePlan.self, from: data) else {
            lastError = "could not decode replacement preview."
            return false
        }
        replacePlan = plan
        return true
    }

    func applyReplace(commandemPath: String?, plan: ReplacePlan, ext: String,
                      caseInsensitive: Bool) async -> Bool {
        replaceLoading = true
        lastError = nil
        defer { replaceLoading = false }
        var args = Self.replacementArgs(project: plan.project, find: plan.find,
                                   replacement: plan.replacement, ext: ext,
                                   caseInsensitive: caseInsensitive)
        args.insert(contentsOf: ["--apply", "--expect", plan.planHash], at: args.count - 1)
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard r.ok else {
            lastError = r.combined.split(separator: "\n").first.map(String.init)
                ?? "replacement failed (exit \(r.exitCode))"
            return false
        }
        return true
    }

    static func replacementArgs(project: String, find: String, replacement: String,
                                ext: String, caseInsensitive: Bool) -> [String] {
        var args = ["search", "--json", "--in", project, "--replace=\(replacement)"]
        if !ext.isEmpty { args += ["--ext", ext] }
        if caseInsensitive { args.append("-i") }
        args.append(find)
        return args
    }

    private func runGitGrep(args: [String], in wd: String) async -> String? {
        await withCheckedContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
                p.arguments = ["git"] + args
                p.currentDirectoryURL = URL(fileURLWithPath: wd)
                let pipe = Pipe()
                p.standardOutput = pipe
                // Discard stderr: an unread Pipe() can deadlock the child
                // if git writes >64KB of warnings (we only drain stdout).
                p.standardError = FileHandle.nullDevice
                do {
                    try p.run()
                    let data = pipe.fileHandleForReading.readDataToEndOfFile()
                    p.waitUntilExit()
                    cont.resume(returning: String(data: data, encoding: .utf8))
                } catch {
                    cont.resume(returning: nil)
                }
            }
        }
    }

    func clear() {
        results = []
        totalMatches = 0
        lastError = nil
        replacePlan = nil
    }
}

// SearchPaneView is the cross-project search tab. When `project` is
// non-empty, the Go CLI implicitly scopes to that project (commandem
// search still works - it just returns results from all registered
// projects; the view groups by project so single-project use is clear).
struct SearchPaneView: View {
    let project: String
    let workingDir: String
    let model: CommandemModel
    var compact = false
    @StateObject private var searcher = CommandemSearch()
    @State private var query = ""
    @State private var ext = ""
    @State private var caseInsensitive = false
    @State private var projectOnly = true
    @State private var replaceVisible = false
    @State private var replacement = ""
    @State private var showReplacePreview = false

    private let extOptions = [
        "", ".swift", ".go", ".py", ".js", ".ts", ".json", ".toml", ".md",
    ]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // Toolbar: search field + filters
            VStack(spacing: 6) {
                HStack(spacing: Space.sm) {
                    Image(systemName: "magnifyingglass")
                        .foregroundStyle(.secondary)
                        .accessibilityHidden(true)
                    TextField(projectOnly ? "Search in \(project)…" : "Search across projects…",
                              text: $query)
                        .textFieldStyle(.plain)
                        .onSubmit { runSearch() }
                    if !query.isEmpty {
                        Button { query = ""; searcher.clear() } label: {
                            Image(systemName: "xmark.circle.fill")
                                .foregroundStyle(.secondary)
                        }
                        .buttonStyle(.borderless)
                        .accessibilityLabel("Clear search")
                    }
                    if searcher.loading {
                        ProgressView().controlSize(.small)
                    }
                }

                searchFilters
                if replaceVisible && projectOnly && !project.isEmpty {
                    replaceBar
                }
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.sm)

            Divider()

            // Error
            if let err = searcher.lastError {
                HStack(spacing: 6) {
                    Image(systemName: "exclamationmark.triangle")
                        .foregroundStyle(.orange)
                        .accessibilityHidden(true)
                    Text(err)
                        .font(.caption)
                        .foregroundStyle(.red)
                }
                .padding(.horizontal, Space.md).padding(.vertical, 6)
                .accessibilityElement(children: .combine)
                .accessibilityLabel("Search error: \(err)")
            }

            // Results
            if !searcher.results.isEmpty {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(searcher.results) { group in
                            projectSection(group)
                        }
                    }
                    .padding(.vertical, Space.xs)
                }
            } else if !searcher.loading && query.isEmpty {
                ContentUnavailableCompat(
                    title: "Code search",
                    systemImage: "magnifyingglass",
                    description: "Search across all registered projects using git grep.")
            } else if !searcher.loading && !query.isEmpty && searcher.lastError == nil {
                ContentUnavailableCompat(
                    title: "No results",
                    systemImage: "magnifyingglass",
                    description: "No matches for \"\(query)\".")
            }
        }
        .sheet(isPresented: $showReplacePreview) {
            if let plan = searcher.replacePlan {
                SearchReplacePreviewSheet(
                    plan: plan, applying: searcher.replaceLoading,
                    onCancel: { showReplacePreview = false },
                    onApply: applyReplacement)
            }
        }
    }

    @ViewBuilder
    private var searchFilters: some View {
        if compact {
            HStack(spacing: 8) {
                Menu {
                    Section("Extension") {
                        Button { ext = "" } label: {
                            menuCheck("All files", selected: ext.isEmpty)
                        }
                        ForEach(extOptions.dropFirst(), id: \.self) { extensionName in
                            Button { ext = extensionName } label: {
                                menuCheck(extensionName, selected: ext == extensionName)
                            }
                        }
                    }
                    Divider()
                    Button { caseInsensitive.toggle() } label: {
                        menuCheck("Case insensitive", selected: caseInsensitive)
                    }
                    if !project.isEmpty {
                        Button { projectOnly.toggle() } label: {
                            menuCheck("This project only", selected: projectOnly)
                        }
                    }
                    Button { replaceVisible.toggle() } label: {
                        menuCheck("Replace in files", selected: replaceVisible)
                    }
                    .disabled(project.isEmpty || !projectOnly)
                } label: {
                    Label("Search filters", systemImage: "line.3.horizontal.decrease.circle")
                }
                .menuStyle(.borderlessButton)
                .fixedSize()
                Spacer()
                matchCount
            }
        } else {
            HStack(spacing: 10) {
                Picker("Extension", selection: $ext) {
                    Text("All files").tag("")
                    ForEach(extOptions.dropFirst(), id: \.self) { e in
                        Text(e).tag(e)
                    }
                }
                .frame(maxWidth: 130)

                Toggle("Case insensitive", isOn: $caseInsensitive)
                    .toggleStyle(.checkbox)

                if !project.isEmpty {
                    Toggle("This project only", isOn: $projectOnly)
                        .toggleStyle(.checkbox)
                }

                Button {
                    replaceVisible.toggle()
                } label: {
                    Label("Replace", systemImage: "character.cursor.ibeam")
                }
                .buttonStyle(.borderless)
                .disabled(!projectOnly)
                .help(projectOnly ? "Preview a literal replacement across tracked files" : "Choose This project only before replacing")

                Spacer()
                matchCount
            }
        }
    }

    private var replaceBar: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "arrow.triangle.2.circlepath")
                .foregroundStyle(.secondary)
                .accessibilityHidden(true)
            TextField("Replace with…", text: $replacement)
                .textFieldStyle(.roundedBorder)
            Button("Preview") { previewReplacement() }
                .disabled(query.isEmpty || project.isEmpty || !projectOnly || searcher.replaceLoading)
            if searcher.replaceLoading {
                ProgressView().controlSize(.small)
            }
        }
        .accessibilityElement(children: .contain)
    }

    @ViewBuilder
    private var matchCount: some View {
        if searcher.totalMatches > 0 {
            Text("\(searcher.totalMatches) match\(searcher.totalMatches == 1 ? "" : "es")")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }

    @ViewBuilder
    private func projectSection(_ group: CommandemSearch.ProjectGroup) -> some View {
        // Project header
        HStack(spacing: 6) {
            Image(systemName: "folder.fill")
                .font(.caption)
                .foregroundStyle(Color.accentColor)
                .accessibilityHidden(true)
            Text(group.project)
                .font(.callout).bold()
            Text("\(group.matches.count)")
                .font(.caption2)
                .foregroundStyle(.secondary)
                .padding(.horizontal, 5).padding(.vertical, 1)
                .background(Color.secondary.opacity(0.15),
                            in: Capsule())
            if group.truncated {
                Text("(truncated)")
                    .font(.caption2)
                    .foregroundStyle(.orange)
            }
            Spacer()
        }
        .padding(.horizontal, Space.md).padding(.top, 10).padding(.bottom, Space.xs)

        // Group matches by file within the project
        let fileGroups = groupByFile(group.matches)
        ForEach(fileGroups, id: \.file) { fg in
            fileSection(fg, workingDir: group.workingDir)
        }
    }

    private struct FileGroup {
        let file: String
        let matches: [CommandemSearch.SearchResult]
    }

    private func groupByFile(_ matches: [CommandemSearch.SearchResult]) -> [FileGroup] {
        var dict: [String: [CommandemSearch.SearchResult]] = [:]
        var order: [String] = []
        for m in matches {
            if dict[m.file] == nil { order.append(m.file) }
            dict[m.file, default: []].append(m)
        }
        return order.map { FileGroup(file: $0, matches: dict[$0]!) }
    }

    @ViewBuilder
    private func fileSection(_ fg: FileGroup, workingDir: String) -> some View {
        // File header
        HStack(spacing: Space.xs) {
            Image(systemName: fileIcon(fg.file))
                .font(.caption2)
                .foregroundStyle(fileColor(fg.file))
                .accessibilityHidden(true)
            Text(fg.file)
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)
        }
        .padding(.leading, Space.xl).padding(.trailing, Space.md)
        .padding(.top, Space.xs).padding(.bottom, 2)

        // Match rows
        ForEach(fg.matches) { match in
            matchRow(match, workingDir: workingDir)
        }
    }

    private func matchRow(_ match: CommandemSearch.SearchResult,
                          workingDir: String) -> some View {
        Button {
            openInVSCode(file: match.file, line: match.line,
                         workingDir: workingDir)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text("\(match.line)")
                    .font(.system(.caption, design: .monospaced))
                    .foregroundStyle(.tertiary)
                    .frame(minWidth: 32, alignment: .trailing)
                highlightedText(match.text)
                    .font(.system(.callout, design: .monospaced))
                    .lineLimit(1)
                    .truncationMode(.tail)
                Spacer()
            }
            .padding(.leading, 32).padding(.trailing, Space.md)
            .padding(.vertical, 2)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .contextMenu {
            ContextMenuItems(entries: FileContextMenu.entries(for: .searchResult) { action in
                switch action {
                case .openInVSCode:
                    openInVSCode(file: match.file, line: match.line,
                                 workingDir: workingDir)
                case .copyPath:
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(
                        "\(workingDir)/\(match.file)", forType: .string)
                case .copyPathLine:
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(
                        "\(workingDir)/\(match.file):\(match.line)", forType: .string)
                case .copyMatchText:
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(match.text, forType: .string)
                case .revealInFinder:
                    NSWorkspace.shared.activateFileViewerSelecting(
                        [URL(fileURLWithPath: "\(workingDir)/\(match.file)")])
                case .newFile, .newFolder, .rename, .moveToTrash:
                    break // Sidebar-only operations are not emitted for search rows.
                }
            })
        }
    }

    // highlightedText renders the match text with the query portion
    // emphasized. Simple substring highlight (case-insensitive when
    // the toggle is on). Falls back to plain text if no match found
    // (e.g. regex patterns that matched on the Go side but don't
    // trivially substring-match here).
    private func highlightedText(_ text: String) -> Text {
        let trimmed = text.trimmingCharacters(in: .whitespaces)
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return Text(trimmed) }

        let options: String.CompareOptions = caseInsensitive
            ? [.caseInsensitive] : []
        guard let range = trimmed.range(of: q, options: options) else {
            return Text(trimmed)
        }

        let before = String(trimmed[trimmed.startIndex..<range.lowerBound])
        let match = String(trimmed[range])
        let after = String(trimmed[range.upperBound..<trimmed.endIndex])

        return Text(before)
            + Text(match).foregroundColor(.accentColor).bold()
            + Text(after)
    }

    private func runSearch() {
        Task {
            if projectOnly && !project.isEmpty {
                await searcher.searchLocal(
                    project: project, workingDir: workingDir,
                    query: query, ext: ext,
                    caseInsensitive: caseInsensitive)
            } else {
                await searcher.search(commandemPath: model.commandemPath,
                                      query: query, ext: ext,
                                      caseInsensitive: caseInsensitive)
            }
        }
    }

    private func previewReplacement() {
        Task {
            showReplacePreview = await searcher.previewReplace(
                commandemPath: model.commandemPath, project: project,
                find: query, replacement: replacement, ext: ext,
                caseInsensitive: caseInsensitive)
        }
    }

    private func applyReplacement() {
        guard let plan = searcher.replacePlan else { return }
        Task {
            if await searcher.applyReplace(commandemPath: model.commandemPath,
                                           plan: plan, ext: ext,
                                           caseInsensitive: caseInsensitive) {
                showReplacePreview = false
                model.flash("Replaced \(plan.replacements) occurrence\(plan.replacements == 1 ? "" : "s") across \(plan.files) file\(plan.files == 1 ? "" : "s").")
                runSearch()
            }
        }
    }

    private func openInVSCode(file: String, line: Int, workingDir: String) {
        openFileInVSCode("\(workingDir)/\(file):\(line)") { model.flash($0) }
    }

    private func fileIcon(_ path: String) -> String {
        fileIconForExtension(path)
    }

    private func fileColor(_ path: String) -> Color {
        fileColorForExtension(path)
    }
}

struct SearchReplacePreviewSheet: View {
    let plan: CommandemSearch.ReplacePlan
    let applying: Bool
    let onCancel: () -> Void
    let onApply: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Replace in \(plan.project)").font(.headline)
                    Text("\(plan.replacements) occurrence\(plan.replacements == 1 ? "" : "s") in \(plan.files) tracked file\(plan.files == 1 ? "" : "s")")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Button("Cancel", action: onCancel).keyboardShortcut(.cancelAction)
                Button {
                    onApply()
                } label: {
                    if applying { ProgressView().controlSize(.small) }
                    else { Text("Replace \(plan.replacements)") }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(applying || plan.replacements == 0)
            }
            .padding()

            if plan.diffTruncated || !plan.skippedBinary.isEmpty || !plan.skippedLarge.isEmpty {
                Text(notice)
                    .font(.caption).foregroundStyle(.orange)
                    .padding(.horizontal).padding(.bottom, Space.sm)
            }
            Divider()
            if plan.diff.isEmpty {
                ContentUnavailableCompat(
                    title: "No replacements",
                    systemImage: "text.magnifyingglass",
                    description: "The literal search text was not found in matching tracked files.")
            } else {
                ScrollView {
                    DiffText(raw: plan.diff)
                        .padding(Space.sm)
                }
            }
        }
        .frame(width: 820, height: 600)
    }

    private var notice: String {
        var parts: [String] = []
        if plan.diffTruncated { parts.append("Preview capped at 2 MiB; counts still cover the full plan.") }
        if !plan.skippedBinary.isEmpty { parts.append("Skipped \(plan.skippedBinary.count) binary or non-regular file(s).") }
        if !plan.skippedLarge.isEmpty { parts.append("Skipped \(plan.skippedLarge.count) file(s) over 8 MiB.") }
        return parts.joined(separator: " ")
    }
}
