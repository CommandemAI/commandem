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
            lastError = "JSON decode: \(error.localizedDescription)"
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

                Spacer()
                matchCount
            }
        }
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
            Button("Open in VS Code") {
                openInVSCode(file: match.file, line: match.line,
                             workingDir: workingDir)
            }
            Button("Copy path") {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(
                    "\(workingDir)/\(match.file)", forType: .string)
            }
            Button("Copy path:line") {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(
                    "\(workingDir)/\(match.file):\(match.line)", forType: .string)
            }
            Button("Copy match text") {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(match.text, forType: .string)
            }
            Button("Reveal in Finder") {
                NSWorkspace.shared.activateFileViewerSelecting(
                    [URL(fileURLWithPath: "\(workingDir)/\(match.file)")])
            }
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
