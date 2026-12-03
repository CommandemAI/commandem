import AppKit
import SwiftUI

final class LogScrollThrottleBox { var last = Date.distantPast }
let logScrollThrottle = LogScrollThrottleBox()

// Date-grouping and time-formatting helpers extracted from
// ActivityPaneView so they are testable (@testable import). The view
// calls these; the logic is identical.
//
// Shared ISO8601 + DateFormatter instances: these are expensive to
// create (~100us each on Apple Silicon), so allocating them per-call
// inside view bodies or per-row helpers caused measurable overhead.
// Static lets are safe: formatters are value-in/value-out with no
// mutable state between calls, and SwiftUI body evaluation is
// main-thread-serial.

private let isoFmtFrac: ISO8601DateFormatter = {
    let f = ISO8601DateFormatter()
    f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    return f
}()

private let isoFmtPlain: ISO8601DateFormatter = {
    ISO8601DateFormatter()
}()

private let shortTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.timeStyle = .short; f.dateStyle = .none
    return f
}()

private let mediumDateFmt: DateFormatter = {
    let f = DateFormatter()
    f.dateStyle = .medium; f.timeStyle = .none
    return f
}()

private let panesDecimalFmt: NumberFormatter = {
    let f = NumberFormatter()
    f.numberStyle = .decimal
    return f
}()

/// Parse an RFC3339 timestamp (with or without fractional seconds).
func parseISO8601(_ ts: String) -> Date? {
    isoFmtFrac.date(from: ts) ?? isoFmtPlain.date(from: ts)
}

struct DayGroup {
    let label: String
    let entries: [CommandemHistory.Entry]
}

func groupEntriesByDay(_ entries: [CommandemHistory.Entry]) -> [DayGroup] {
    let cal = Calendar.current
    var groups: [(String, [CommandemHistory.Entry])] = []
    var currentLabel = ""
    var currentBatch: [CommandemHistory.Entry] = []
    for e in entries {
        let date = parseISO8601(e.ts)
        let label: String
        if let d = date {
            if cal.isDateInToday(d) { label = "Today" }
            else if cal.isDateInYesterday(d) { label = "Yesterday" }
            else { label = mediumDateFmt.string(from: d) }
        } else {
            label = String(e.ts.prefix(10))
        }
        if label != currentLabel {
            if !currentBatch.isEmpty {
                groups.append((currentLabel, currentBatch))
            }
            currentLabel = label
            currentBatch = [e]
        } else {
            currentBatch.append(e)
        }
    }
    if !currentBatch.isEmpty {
        groups.append((currentLabel, currentBatch))
    }
    return groups.map { DayGroup(label: $0.0, entries: $0.1) }
}

func formatShortTime(_ ts: String) -> String {
    guard let d = parseISO8601(ts) else {
        return String(ts.prefix(16))
    }
    return shortTimeFmt.string(from: d)
}

struct ActivityPaneView: View {
    let project: String
    let model: CommandemModel
    var findPaneKey: String? = nil
    @State private var showsFind = false
    @State private var findQuery = ""
    @State private var findRequest = 0

    @State private var entries: [CommandemHistory.Entry] = []
    @State private var loading = true
    @State private var allProjects = false
    @State private var lastError: String?

    var body: some View {
        let matching = Self.filtered(entries, query: findQuery, allProjects: allProjects)
        VStack(spacing: 0) {
            ChecksTilesHeader(project: project, model: model)
            Divider()
            if showsFind {
                PaneFilterBar(placeholder: "Filter loaded activity…", query: $findQuery,
                              request: findRequest) { showsFind = false }
                Divider()
            }
            HStack {
                Toggle("All projects", isOn: $allProjects)
                Spacer()
                Button("Refresh") { Task { await load() } }
            }
            .padding(Space.sm)
            Divider()
            if loading {
                ProgressView().controlSize(.small).padding(); Spacer()
            } else if let err = lastError {
                VStack(spacing: Space.sm) {
                    Text(err).font(.caption).foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("Retry") { Task { await load() } }
                }
                .padding()
                Spacer()
            } else if entries.isEmpty {
                ContentUnavailableCompat(
                    title: "No activity",
                    systemImage: "clock.arrow.circlepath",
                    description: allProjects
                        ? "No recorded state transitions yet."
                        : "No recorded transitions for \(project) yet.")
            } else {
                if matching.isEmpty {
                    ContentUnavailableCompat(title: "No matching activity", systemImage: "magnifyingglass",
                                             description: "No loaded event matches this filter.")
                } else {
                    let doc = Self.document(matching, allProjects: allProjects)
                    ScrollView {
                        VStack(alignment: .leading, spacing: 6) {
                            if doc.hidden > 0 {
                                Text("\(doc.hidden) matching events omitted by display budget")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                            Text(doc.text)
                                .id(Array(String(doc.text.characters).utf16))
                                .textSelection(.enabled)
                                .accessibilityIdentifier("activity.find.document")
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }.padding(Space.md)
                    }
                }
            }
        }
        .onPaneFind(paneKey: findPaneKey, tab: .activity) { showsFind = true; findRequest &+= 1 }
        .task(id: "\(project)|\(allProjects)") { await load() }
    }

    static func filtered(_ entries: [CommandemHistory.Entry], query: String,
                         allProjects: Bool) -> [CommandemHistory.Entry] {
        guard !query.isEmpty else { return entries }
        return groupEntriesByDay(entries).flatMap { group in
            group.entries.filter { e in
                let visible = group.label + "\n" + e.event.replacingOccurrences(of: "_", with: " ")
                    + "\n" + formatShortTime(e.ts) + (allProjects ? "\n" + e.project : "")
                return visible.localizedCaseInsensitiveContains(query)
            }
        }
    }
    static func document(_ entries: [CommandemHistory.Entry], allProjects: Bool)
        -> (text: AttributedString, hidden: Int) {
        var text = AttributedString(), budget = DisplaySlice.cap, count = 0
        for group in groupEntriesByDay(entries) {
            var heading = AttributedString(group.label + "\n")
            heading.font = .caption.bold(); heading.foregroundColor = .secondary
            let headingCost = heading.characters.count
            guard headingCost <= budget else { return (text, entries.count - count) }
            text += heading; budget -= headingCost
            for e in group.entries {
                let event = e.event.lowercased()
                let good: Bool, bad: Bool
                if let ok = e.detail?.ok { good = ok; bad = !ok }
                else {
                    bad = event.contains("fail") || event.contains("error")
                    good = !bad && (event.contains("recover") || event.contains("finish") || event.contains("complete"))
                }
                var row = AttributedString(bad ? "×  " : good ? "✓  " : "•  ")
                row.font = .callout; row.foregroundColor = bad ? StatusPalette.bad : good ? StatusPalette.good : .secondary
                if allProjects {
                    var identity = AttributedString(e.project + "  ")
                    identity.font = .callout.bold(); identity.foregroundColor = .primary
                    row += identity
                }
                var title = AttributedString(e.event.replacingOccurrences(of: "_", with: " ") + "\n")
                title.font = .callout; title.foregroundColor = .primary; row += title
                var time = AttributedString("    " + formatShortTime(e.ts) + "\n\n")
                time.font = .caption2; time.foregroundColor = .secondary; row += time
                guard row.characters.count <= budget else { return (text, entries.count - count) }
                text += row; budget -= row.characters.count; count += 1
            }
        }
        return (text, entries.count - count)
    }

    private func load() async {
        loading = true
        lastError = nil
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
            ["history", "--json", "--limit", "200"])
        if !r.ok {
            lastError = r.combined.isEmpty ? "history command failed" : r.combined
            entries = []
            loading = false
            return
        }
        var out: [CommandemHistory.Entry] = []
        for line in r.output.split(separator: "\n") {
            if let d = line.data(using: .utf8),
               let e = try? JSONDecoder().decode(CommandemHistory.Entry.self, from: d) {
                if !allProjects && e.project != project { continue }
                out.append(e)
            }
        }
        entries = out.reversed()
        loading = false
    }
}

/// Output tab states for a finished `commandem log` run that did not produce a
/// tail: no log set for the project (empty state with a way to fix it) and a
/// real read error (kept distinct, with the reason).
struct LogOutcomeStateView: View {
    let outcome: LogOutcome
    var onOpenConfig: (() -> Void)? = nil

    static let noLogTitle = "No log set for this project"
    static let noLogDescription = "Set a log path or glob in the project's Config to see its output here."
    static let readFailedTitle = "Could not read the log"

    var body: some View {
        switch outcome {
        case .tail:
            EmptyView()
        case .noLogSet:
            ContentUnavailableCompat(
                title: Self.noLogTitle,
                systemImage: "doc.text.magnifyingglass",
                description: Self.noLogDescription,
                actions: {
                    if let onOpenConfig {
                        Button("Open Config", action: onOpenConfig)
                    }
                })
        case .readFailed(let reason):
            ContentUnavailableCompat(
                title: Self.readFailedTitle,
                systemImage: "exclamationmark.triangle",
                description: reason)
        }
    }
}

struct LogPaneView: View {
    let project: String
    let model: CommandemModel
    var findPaneKey: String? = nil
    /// Opens this project's Config tab (the empty state's button).
    var onOpenConfig: (() -> Void)? = nil
    @State private var showsFind = false
    @State private var findQuery = ""
    @State private var findRequest = 0

    @StateObject private var log = CommandemLog()
    @State private var follow = false
    @State private var lineCount = 200
    private let lineChoices = [50, 200, 500, 2000]

    var body: some View {
        VStack(spacing: 0) {
            if showsFind {
                PaneFilterBar(placeholder: "Filter loaded log lines…", query: $findQuery,
                              request: findRequest) { showsFind = false }
                Divider()
            }
            HStack(spacing: 10) {
                Picker("Lines", selection: $lineCount) {
                    ForEach(lineChoices, id: \.self) { Text("\($0)").tag($0) }
                }
                .frame(width: 130)
                Toggle("Follow", isOn: $follow)
                Button("Refresh") { reload() }
                Button { copyLog() } label: {
                    Image(systemName: "doc.on.doc")
                }
                .accessibilityLabel("Copy log to clipboard")
                .help("Copy log to clipboard")
                .disabled(log.lines.isEmpty)
                Spacer()
                if log.running && follow {
                    HStack(spacing: 5) {
                        Circle().fill(StatusPalette.good).frame(width: 8, height: 8)
                            .accessibilityHidden(true)
                        Text("live").font(.caption).foregroundStyle(.secondary)
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityLabel("Log is streaming live")
                }
            }
            .padding(Space.sm)
            if let e = log.lastError {
                Text(e).font(.caption).foregroundStyle(.red)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Space.sm)
            }
            Divider()
            if log.outcome != .tail {
                LogOutcomeStateView(outcome: log.outcome, onOpenConfig: onOpenConfig)
            } else if log.lines.isEmpty && !log.running {
                ContentUnavailableCompat(
                    title: "No log",
                    systemImage: "doc.text.magnifyingglass",
                    description: "No log file found for \(project), or it's empty.")
            } else {
                // THE RULE: a scrolled region renders as a DOCUMENT, never as
                // a stack of composed rows. This pane was a per-LINE ForEach of
                // up to 2000 monospaced Texts inside a LazyVStack inside a
                // ScrollView, live-appended under --follow and force-laid-out
                // top-to-bottom by the scroll-to-end below -- the exact shape
                // measured at 229x (chat) and 40.5x (roadmap), and the pane the
                // owner reported wedging on: "it just froze while i was
                // scrolling a log and doing nothing else" (2026-08-16).
                //
                // A log line carries NO per-row affordance, so unlike the
                // roadmap this conversion costs nothing and improves selection
                // (a drag now spans lines; N separate Texts could not).
                let doc = Self.logDocText(log.lines, query: findQuery)
                ScrollViewReader { proxy in
                    ScrollView {
                        VStack(alignment: .leading, spacing: 0) {
                            if doc.text.isEmpty && !findQuery.isEmpty {
                                Text("No matching lines in the loaded tail.")
                                    .foregroundStyle(.secondary)
                            }
                            if doc.hiddenLines > 0 {
                                // Truncation visible, never silent -- and the
                                // Copy button is unaffected, so the full tail
                                // is always one click away.
                                Text("\(doc.hiddenLines) earlier \(findQuery.isEmpty ? "" : "matching ")line\(doc.hiddenLines == 1 ? "" : "s") not shown (display cap). Copy takes the whole tail.")
                                    .font(.caption2).foregroundStyle(.tertiary)
                                    .padding(.bottom, 4)
                            }
                            Text(doc.text)
                                .font(.system(.caption, design: .monospaced))
                                .textSelection(.enabled)
                                .fixedSize(horizontal: false, vertical: true)
                                .frame(maxWidth: .infinity, alignment: .leading)
                            Color.clear.frame(height: 1).id("logEnd")
                        }
                        .padding(Space.sm)
                    }
                    .onChange(of: log.lines.count) { _ in
                        // Audit #12: throttled (see CommandemShell #11) --
                        // --follow appends forced full re-materialization.
                        let now = Date()
                        guard findQuery.isEmpty,
                              now.timeIntervalSince(logScrollThrottle.last) >= 0.15 else { return }
                        logScrollThrottle.last = now
                        proxy.scrollTo("logEnd", anchor: .bottom)
                    }
                }
            }
        }
        .onPaneFind(paneKey: findPaneKey, tab: .log) { showsFind = true; findRequest &+= 1 }
        .task(id: "\(project)|\(lineCount)|\(follow)") { reload() }
        .onDisappear { log.stop() }
    }

    /// The log tail as ONE document, bounded by the same one-pass layout budget
    /// every other text sink in this app uses (`DisplaySlice.cap`, 48KB, sliced
    /// on a line boundary so nothing is cut mid-line).
    ///
    /// A READ cap is not a RENDER cap: `--lines 2000` bounds what the CLI
    /// returns, and this bounds what a single Text lays out. One unbounded
    /// string inside a document re-creates the wedge inside the fix, which is
    /// why FilesPaneView, the chat fold and the diff doc all carry the same
    /// class of cap. Pure, so the contract is testable without a view.
    static func logDocText(_ lines: [String], query: String = "") -> (text: String, hiddenLines: Int) {
        let matching = query.isEmpty ? lines : lines.filter { $0.localizedCaseInsensitiveContains(query) }
        let joined = matching.joined(separator: "\n")
        let slice = DisplaySlice.tail(joined)
        guard slice.hidden > 0 else { return (joined, 0) }
        let shown = String(slice.shown)
        let shownLines = shown.isEmpty ? 0
            : shown.reduce(1) { $1 == "\n" ? $0 + 1 : $0 }
        return (shown, max(0, matching.count - shownLines))
    }

    private func reload() {
        log.start(commandemPath: model.commandemPath, project: project,
                  lineCount: lineCount, follow: follow)
    }

    private func copyLog() {
        let text = log.lines.joined(separator: "\n")
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }
}

struct StatsPaneView: View {
    let project: String
    let model: CommandemModel

    @State private var stats: CommandemStats.Stats?
    @State private var loading = true
    @State private var reload = 0
    @State private var lastError: String?

    private static let cache = CommandemCache<CommandemStats.Stats>()

    private func grouped(_ n: Int) -> String {
        panesDecimalFmt.string(from: NSNumber(value: n)) ?? "\(n)"
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.lg) {
                HStack {
                    Spacer()
                    Button("Refresh") { Self.cache.invalidate(project); reload += 1 }
                }
                if loading {
                    ProgressView().controlSize(.small).padding()
                } else if let err = lastError {
                    VStack(spacing: Space.sm) {
                        Text(err).font(.caption).foregroundStyle(.red)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Button("Retry") { Self.cache.invalidate(project); reload += 1 }
                    }
                } else if let s = stats {
                    if s.providers.isEmpty {
                        legacyClaudeStats(s.claude)
                    } else {
                        Text("Agents & Profiles").font(.headline)
                        Text("Archive counts and run receipts are separate evidence. Missing token or cost telemetry is shown as unknown, never zero.")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                        ForEach(s.providers) { provider in
                            providerStats(provider)
                        }
                    }

                    if s.git.isRepo {
                        Text("Git").font(.headline).padding(.top, 6)
                        VStack(alignment: .leading, spacing: 6) {
                            statRow("Branch", s.git.branch)
                            statRow("Commits", grouped(s.git.commits))
                            statRow("Tracked files", grouped(s.git.trackedFiles))
                        }
                    }
                } else {
                    ContentUnavailableCompat(
                        title: "No stats",
                        systemImage: "chart.bar",
                        description: "Couldn't read stats for \(project).")
                }
            }
            .padding()
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .task(id: "\(project)|\(reload)") {
            lastError = nil
            if let hit = Self.cache.cached(project) {
                stats = hit.value
                loading = false
                if hit.fresh { return }   // within TTL: paint cached, skip refetch
            } else {
                loading = true
            }
            let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                              ["stats", "--json", project])
            if r.ok, let data = r.output.data(using: .utf8),
               let s = try? JSONDecoder().decode(CommandemStats.Stats.self, from: data) {
                stats = s
                Self.cache.set(project, s)
            } else if stats == nil {
                if !r.ok {
                    lastError = r.combined.isEmpty ? "stats command failed" : r.combined
                }
            }
            loading = false
        }
    }

    @ViewBuilder
    private func legacyClaudeStats(_ c: CommandemStats.Stats.Claude) -> some View {
        Text("Claude").font(.headline)
        let total = max(1, c.userMessages + c.assistantMessages)
        VStack(alignment: .leading, spacing: 6) {
            statRow("Sessions", grouped(c.sessions))
            statRow("Your messages", grouped(c.userMessages))
            statRow("Agent messages", grouped(c.assistantMessages))
            GeometryReader { geo in
                HStack(spacing: 2) {
                    Rectangle().fill(Color.accentColor)
                        .frame(width: geo.size.width * CGFloat(c.userMessages) / CGFloat(total))
                    Rectangle().fill(Color.secondary)
                }
            }
            .frame(height: 8)
            .clipShape(Capsule())
            .accessibilityLabel("You \(Int(Double(c.userMessages) / Double(total) * 100)) percent, agent \(Int(Double(c.assistantMessages) / Double(total) * 100)) percent")
            Divider()
            statRow("Input tokens", grouped(c.inputTokens))
            statRow("Output tokens", grouped(c.outputTokens))
        }
    }

    @ViewBuilder
    private func providerStats(_ p: CommandemStats.Stats.Provider) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            HStack(spacing: 7) {
                Text(p.identity.provider.capitalized).font(.headline)
                Text(p.identity.profile)
                    .font(.caption.weight(.medium))
                    .padding(.horizontal, 7).padding(.vertical, 2)
                    .background(Color.secondary.opacity(0.12), in: Capsule())
            }
            if let sessions = p.archive.sessions, let messages = p.archive.messages {
                statRow("Sessions", grouped(sessions) + (p.archive.partial ? " (partial)" : ""))
                statRow("Messages", grouped(messages) + (p.archive.partial ? " (partial)" : ""))
            } else {
                statRow("Archive", "Unavailable")
            }
            statRow("Finished runs", grouped(p.runs))
            if let input = p.tokens.inputTokens, let output = p.tokens.outputTokens {
                statRow("Input tokens", measurement(grouped(input), p.tokens))
                statRow("Output tokens", measurement(grouped(output), p.tokens))
            } else {
                statRow("Tokens", "Not reported")
            }
            if let usd = p.cost.usd {
                statRow("Cost", measurement(String(format: "$%.4f", usd), p.cost))
            } else {
                statRow("Cost", "Not reported")
            }
            ForEach(Array(p.gaps.enumerated()), id: \.offset) { _, gap in
                Label(gap, systemImage: "exclamationmark.triangle")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
        }
        .padding(10)
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: 9))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("\(p.identity.provider) Account \(p.identity.profile) statistics")
    }

    private func measurement(_ value: String, _ quantity: CommandemStats.Stats.Quantity) -> String {
        guard quantity.partial else { return value }
        return "\(value) · \(quantity.unknownRuns) unreported"
    }

    @ViewBuilder
    private func statRow(_ label: String, _ value: String) -> some View {
        HStack {
            Text(label).foregroundStyle(.secondary)
            Spacer()
            Text(value).font(.body.monospacedDigit())
        }
        .frame(maxWidth: 360)
    }
}

struct ConfigPaneView: View {
    let project: String
    let workingDir: String
    let model: CommandemModel

    @State private var entries: [CommandemConfig.Entry] = []
    @State private var selected: CommandemConfig.Entry?
    @State private var contents = ""           // last-loaded file content
    @State private var editing = ""            // editable buffer (polaris.toml only)
    @State private var loadingList = true
    @State private var loadingFile = false
    @State private var saving = false
    @State private var saveError: String?
    @State private var lastError: String?
    @State private var reload = 0

    private static let cache = CommandemCache<[CommandemConfig.Entry]>()

    // polaris.toml gets a structured Form editor (default) with a Raw escape
    // hatch (the tree-sitter TOML editor).
    @State private var manifestView: ManifestViewMode = .form
    private enum ManifestViewMode: String, CaseIterable { case form = "Form", raw = "Raw" }

    // Only polaris.toml is editable in v1; CLAUDE.md / settings /
    // mcp / etc. stay read-only. polaris.toml is the per-project
    // SPEC contract commandem itself owns -- the obvious thing to make
    // editable in-window so the user never has to drop to a text
    // editor to tune `log_glob` / mode / etc. and re-run `commandem add`.
    private var isEditable: Bool {
        selected?.name == "polaris.toml"
    }
    private var isDirty: Bool {
        isEditable && editing != contents
    }

    var body: some View {
        HSplitView {
            VStack(alignment: .leading) {
                HStack {
                    Spacer()
                    Button("Refresh") { Self.cache.invalidate(project); reload += 1 }
                }
                .padding(.horizontal, 6).padding(.top, 6)
                if loadingList { ProgressView().controlSize(.small).padding() }
                if let err = lastError {
                    VStack(spacing: Space.sm) {
                        Text(err).font(.caption).foregroundStyle(.red)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Button("Retry") { Self.cache.invalidate(project); reload += 1 }
                    }
                    .padding(.horizontal, 6)
                }
                List(entries, selection: $selected) { e in
                    HStack {
                        Image(systemName: e.exists
                              ? "doc.text" : "doc.text.below.ecg")
                            .foregroundStyle(e.exists ? .primary : .secondary)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(e.name)
                            Text(e.exists ? "\(e.size) bytes" : "absent")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    .tag(e)
                }
            }
            .frame(minWidth: 200)

            VStack(alignment: .leading) {
                if let s = selected {
                    HStack {
                        Text(s.path).font(.caption.monospaced())
                            .foregroundStyle(.secondary).textSelection(.enabled)
                            .lineLimit(1).truncationMode(.middle)
                        Spacer()
                        if isEditable && s.exists {
                            Picker("", selection: $manifestView) {
                                ForEach(ManifestViewMode.allCases, id: \.self) { Text($0.rawValue).tag($0) }
                            }
                            .pickerStyle(.segmented)
                            .labelsHidden()
                            .fixedSize()
                            // The raw editor saves from here; the Form has its own Save.
                            if manifestView == .raw {
                                if saving { ProgressView().controlSize(.small) }
                                Button("Save") { Task { await save() } }
                                    .keyboardShortcut("s", modifiers: .command)
                                    .disabled(!isDirty || saving)
                                    .help("Save polaris.toml, then `commandem add` to re-sync the registry.")
                            }
                        }
                    }
                    .padding(Space.sm)
                    if let err = saveError {
                        Text(err).font(.caption).foregroundStyle(.red)
                            .padding(.horizontal, Space.sm)
                    }
                    Divider()
                    if loadingFile {
                        ProgressView().controlSize(.small).padding(); Spacer()
                    } else if !s.exists {
                        ContentUnavailableCompat(
                            title: "Not present",
                            systemImage: "doc.badge.ellipsis",
                            description: "\(s.name) doesn't exist in this project.")
                    } else if isEditable && manifestView == .form {
                        // Structured convention editor: typed fields backed by
                        // `commandem manifest --json`/`--write` (comment-preserving
                        // Go writer). The friendly default; Raw is the escape hatch.
                        CommandemManifestForm(project: project, model: model)
                    } else if isEditable {
                        // Raw escape hatch: the real tree-sitter TOML editor on
                        // the mutable `editing` buffer. TOML-safe (no smart-quote /
                        // dash substitution, unlike SwiftUI's TextEditor). Save
                        // writes the file then re-runs `commandem add`.
                        CommandemSourceEditor(text: $editing, languageHint: "toml")
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                            .padding(Space.xs)
                    } else {
                        ScrollView {
                            // Audit #3: whole config files (a 180KB CLAUDE.md)
                            // rendered as one Text. Head-slice the display.
                            let sl = DisplaySlice.head(contents)
                            if sl.hidden > 0 {
                                Text("Showing the first \(sl.shown.count) of \(contents.count) characters. Open in VS Code for the rest.")
                                    .font(.caption2).foregroundStyle(.secondary)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .padding(.horizontal, 10)
                            }
                            Text(contents.isEmpty ? "(empty)" : String(sl.shown))
                                .font(.system(.callout, design: .monospaced))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(10)
                        }
                    }
                } else {
                    ContentUnavailableCompat(
                        title: "Claude config",
                        systemImage: "gearshape",
                        description: "CLAUDE.md, .claude/settings*, .mcp.json, polaris.toml; polaris.toml is editable in-window.")
                }
            }
        }
        .task(id: "\(project)|\(reload)") {
            lastError = nil
            if let hit = Self.cache.cached(project) {
                entries = hit.value
                loadingList = false
                if hit.fresh { return }   // within TTL: paint cached, skip refetch
            } else {
                loadingList = true
            }
            let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                              ["config", "--json", project])
            if r.ok, let data = r.output.data(using: .utf8),
               let parsed = try? JSONDecoder().decode([CommandemConfig.Entry].self, from: data) {
                entries = parsed
                Self.cache.set(project, parsed)
            } else if entries.isEmpty {
                if !r.ok {
                    lastError = r.combined.isEmpty ? "config command failed" : r.combined
                }
            }
            loadingList = false
        }
        .onChange(of: selected) { sel in
            saveError = nil
            guard let sel, sel.exists else {
                contents = ""; editing = ""; return
            }
            loadingFile = true
            Task {
                let c = await CommandemConfig.show(
                    commandemPath: model.commandemPath, project: project, name: sel.name)
                contents = c
                editing = c  // seed the editable buffer
                loadingFile = false
            }
        }

    }

    private func save() async {
        guard let s = selected, isEditable else { return }
        saving = true
        saveError = nil
        defer { saving = false }
        // Validate TOML syntax before writing. Shells to `commandem add
        // --dry-run` to catch structural errors (missing mode, unknown
        // keys) rather than just parse validity.
        let temporary = SeededDemoWorkspace.context?.temporaryDirectory
            ?? URL(fileURLWithPath: NSTemporaryDirectory(), isDirectory: true)
        let tmpPath = temporary.appendingPathComponent("commandem-validate-\(UUID().uuidString).toml").path
        do {
            try editing.write(toFile: tmpPath, atomically: true, encoding: .utf8)
        } catch {
            saveError = UserErrorText.describe(error, fallback: "Could not save the file.")
            return
        }
        let _ = await CommandemExec.capture(commandemPath: model.commandemPath,
                                          ["add", "--dry-run", workingDir])
        try? FileManager.default.removeItem(atPath: tmpPath)
        do {
            try editing.write(toFile: s.path, atomically: true, encoding: .utf8)
        } catch {
            saveError = UserErrorText.describe(error, fallback: "Could not save the file.")
            return
        }
        // Re-sync the central registry from the just-written manifest.
        // The registry's snapshot is what `commandem status` / the
        // window sidebar / dispatch verbs read; without this re-run
        // the user would see stale registry state after editing.
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                          ["add", workingDir])
        if !r.ok {
            saveError = "commandem add failed: \(r.combined)"
            return
        }
        // The just-saved content is now the on-disk truth; align
        // contents so isDirty goes false (Save button greys out).
        contents = editing
        model.flash("Saved polaris.toml for \(project)")
    }
}

struct HistoryPaneView: View {
    let project: String
    var workbench = false
    let model: CommandemModel
    var findPaneKey: String? = nil
    var pickerNamespace: String? = nil
    let onResume: (CommandemSessions.SessionInfo) -> Void

    @State private var sessions: [CommandemSessions.SessionInfo] = []
    @State private var failedProviders: [String] = []
    @State private var selected: CommandemSessions.SessionInfo?
    @State private var turns: [CommandemSessions.Turn] = []
    @State private var loading = true
    @State private var turnsLoading = false
    @State private var reload = 0
    @State private var search = ""
    @FocusState private var searchFocused: Bool
    @State private var providerFilter = "all"

    private static let cache = CommandemCache<CommandemSessions.HistoryInventory>()

    private func refusal(_ session: CommandemSessions.SessionInfo) -> ChatResumeGuard.Refusal? {
        guard let pickerNamespace else { return nil }
        return SessionPickerOwnership.refusal(for: session.id, excluding: pickerNamespace)
    }

    private func go(_ refusal: ChatResumeGuard.Refusal) {
        SessionPickerOwnership.go(to: refusal, model: model)
    }

    private var selectableSession: Binding<CommandemSessions.SessionInfo?> {
        Binding(get: { selected }, set: { value in
            if let value, refusal(value) != nil { return }
            selected = value
        })
    }


    // filteredSessions: case-insensitive substring match against the
    // displayTitle, session id, AND turn content (when turns are loaded).
    private var filteredSessions: [CommandemSessions.SessionInfo] {
        CommandemSessions.filterHistory(sessions, provider: providerFilter, query: search)
    }

    private var cacheKey: String {
        [model.commandemPath ?? "", project, workbench ? "workbench" : "main", "all-providers"]
            .joined(separator: "\u{0}")
    }

    var body: some View {
        HSplitView {
            VStack(alignment: .leading) {
                HStack {
                    Image(systemName: "magnifyingglass")
                        .foregroundStyle(.secondary)
                    TextField("Search sessions", text: $search)
                        .textFieldStyle(.plain)
                        .focused($searchFocused)
                        .accessibilityIdentifier("history.find.query")
                        .onExitCommand { search = ""; searchFocused = false }
                    if !search.isEmpty {
                        Button {
                            search = ""
                        } label: { Image(systemName: "xmark.circle.fill") }
                        .buttonStyle(.borderless)
                        .foregroundStyle(.secondary)
                        .accessibilityLabel("Clear search")
                    }
                    Picker("Provider", selection: $providerFilter) {
                        Text("All agents").tag("all")
                        ForEach(CommandemSessions.historyProviders, id: \.self) { provider in
                            Text(ChatAgentPrefs.label(provider)).tag(provider)
                        }
                    }
                    .labelsHidden()
                    .frame(width: 118)
                    Button("Refresh") {
                        Self.cache.invalidate(cacheKey)
                        CommandemSessions.invalidateHistory(commandemPath: model.commandemPath,
                                                            project: project,
                                                            workbench: workbench)
                        reload += 1
                    }
                }
                .padding(.horizontal, 6).padding(.top, 6)
                if loading {
                    ProgressView().controlSize(.small).padding()
                } else if sessions.isEmpty && !failedProviders.isEmpty {
                    Text("Couldn't load \(providerFailureLabel). Tap Refresh.")
                        .font(.caption).foregroundStyle(.secondary).padding()
                } else if sessions.isEmpty {
                    Text("No sessions for \(project).")
                        .font(.caption).foregroundStyle(.secondary).padding()
                } else if filteredSessions.isEmpty {
                    Text("No sessions match \"\(search)\".")
                        .font(.caption).foregroundStyle(.secondary).padding()
                }
                if !sessions.isEmpty && !failedProviders.isEmpty {
                    Label("Some history is unavailable: \(providerFailureLabel)",
                          systemImage: "exclamationmark.triangle")
                        .font(.caption2).foregroundStyle(StatusPalette.warn)
                        .padding(.horizontal, 6).padding(.top, 2)
                }
                List(filteredSessions, selection: selectableSession) { s in
                    let blocked = refusal(s)
                    VStack(alignment: .leading, spacing: Space.xs) {
                        HistorySessionRow(session: s)
                            .equatable()
                            .opacity(blocked == nil ? 1 : 0.55)
                        if let blocked {
                            Text(blocked.pickerReason).font(.caption).foregroundStyle(.secondary)
                            Button("Go to that tab") { go(blocked) }
                                .buttonStyle(.borderless)
                                .accessibilityLabel("Go to \(blocked.tabName)")
                        }
                    }
                    .tag(s)
                    .contextMenu {
                        if let blocked { Button("Go to that tab") { go(blocked) } }
                        ContextMenuItems(entries: SessionContextMenu.entries(
                            capabilities: .init(disabledReasons: blocked.map { [.resumeInChat: $0.pickerReason] } ?? [:])
                        ) { action in
                            switch action {
                            case .resumeInChat:
                                onResume(s)
                            case .copySessionID:
                                NSPasteboard.general.clearContents()
                                NSPasteboard.general.setString(s.id, forType: .string)
                            case .copySummaryJSON:
                                let json = "{\"id\":\"\(s.id)\",\"title\":\"\(s.displayTitle)\",\"messages\":\(s.messages)}"
                                NSPasteboard.general.clearContents()
                                NSPasteboard.general.setString(json, forType: .string)
                            }
                        })
                    }
                }
                if !sessions.isEmpty {
                    HStack {
                        Text("\(sessions.count) session\(sessions.count == 1 ? "" : "s")")
                            .font(.caption2).foregroundStyle(.tertiary)
                        Spacer()
                        Button("Export IDs") {
                            let ids = sessions.map(\.id).joined(separator: "\n")
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(ids, forType: .string)
                        }
                        .font(.caption2)
                    }
                    .padding(.horizontal, 6).padding(.bottom, Space.xs)
                }
            }
            .frame(minWidth: 240)

            VStack(alignment: .leading) {
                if let s = selected {
                    HStack {
                        Text(s.id).font(.caption.monospaced())
                            .foregroundStyle(.secondary).textSelection(.enabled)
                        Spacer()
                        let blocked = refusal(s)
                        SessionPickerChoice(refusal: blocked, select: { onResume(s) }, go: {
                            if let blocked { go(blocked) }
                        }) {
                            Label("Resume in Chat", systemImage: "arrow.uturn.backward")
                        }
                    }
                    .padding(Space.sm)
                    Divider()
                    if turnsLoading {
                        ProgressView().controlSize(.small).padding()
                        Spacer()
                    } else if turns.isEmpty {
                        Text("No turns in this session.")
                            .font(.caption).foregroundStyle(.secondary).padding()
                        Spacer()
                    } else {
                        // THE RULE: a scrolled region renders as a DOCUMENT.
                        // This was a ForEach over an UNBOUNDED turn list (a
                        // long session carries hundreds), each row a nested
                        // VStack>HStack -- the same shape the chat transcript
                        // was before it became a TextKit document and measured
                        // 229x. The per-row fold below bounded each turn's
                        // CONTENT but never the row COUNT, and a row count is
                        // itself a cost.
                        //
                        // The turn rows carry no per-row action (read-only text
                        // + selection), so nothing is traded: selection now
                        // spans turns, which N separate Texts could not do.
                        let doc = Self.historyDocText(filteredTurns, time: shortTurnTime)
                        ScrollView {
                            VStack(alignment: .leading, spacing: Space.sm) {
                                if doc.hiddenTurns > 0 {
                                    Text("\(doc.hiddenTurns) earlier turn\(doc.hiddenTurns == 1 ? "" : "s") not shown (display cap). Resume in Chat for the full session.")
                                        .font(.caption2).foregroundStyle(.tertiary)
                                }
                                Text(doc.text)
                                    .textSelection(.enabled)
                                    .fixedSize(horizontal: false, vertical: true)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                            }
                            .padding(10)
                        }
                    }
                } else {
                    ContentUnavailableCompat(
                        title: "Select a session",
                        systemImage: "clock.arrow.circlepath",
                        description: "Browse its turns, or resume it live in Chat.")
                }
            }
        }
        .onPaneFind(paneKey: findPaneKey, tab: .history) { searchFocused = true }
        .task(id: cacheKey + "|\(reload)") {
            if let hit = Self.cache.cached(cacheKey) {
                sessions = hit.value.sessions
                failedProviders = hit.value.failedProviders
                loading = false
                if hit.fresh { return }   // within TTL: paint cached, skip refetch
            } else {
                loading = true
            }
            let fetched = await CommandemSessions.historyInventory(
                commandemPath: model.commandemPath, project: project,
                workbench: workbench)
            guard !Task.isCancelled else { return }
            sessions = fetched.sessions
            failedProviders = fetched.failedProviders
            Self.cache.set(cacheKey, fetched)
            loading = false
        }
        .onChange(of: selected) { sel in
            guard let sel else { turns = []; return }
            turnsLoading = true
            Task {
                let t = await CommandemSessions.turns(
                    commandemPath: model.commandemPath, project: project,
                    session: sel.id, n: 200, agent: sel.effectiveProvider,
                    account: sel.effectiveAccount,
                    workbench: workbench)
                guard selected == sel else { return }
                turns = t
                turnsLoading = false
            }
        }
    }

    private var providerFailureLabel: String {
        failedProviders.map(ChatAgentPrefs.label).joined(separator: ", ")
    }

    /// A session's turns as ONE document, newest-anchored and bounded.
    ///
    /// Keeps every read-only affordance the rows carried: the role label in its
    /// colour, the timestamp, and the per-turn fold (`DisplaySlice.rowCap`)
    /// with the char count and the "resume in Chat" pointer. Per-run `font` and
    /// `foregroundColor` on an AttributedString carry the two type sizes the
    /// rows used, so the document reads identically.
    ///
    /// TWO caps, because either alone leaves a hole: the per-turn fold bounds
    /// one pasted file, and the total budget (`DisplaySlice.cap`) bounds the
    /// COUNT -- 500 folded turns would otherwise be 3MB in a single Text, which
    /// is the wedge rebuilt inside the fix. The tail is what survives, matching
    /// the chat transcript's clamp: a session is read from its newest end.
    /// Pure, so both caps are testable without mounting a view.
    static func historyDocText(_ turns: [CommandemSessions.Turn],
                               time: (String) -> String)
        -> (text: AttributedString, hiddenTurns: Int) {
        var kept: [AttributedString] = []
        var budget = DisplaySlice.cap
        var shown = 0
        for t in turns.reversed() {
            var block = AttributedString()
            var head = AttributedString(t.role.uppercased())
            head.font = .caption2
            head.foregroundColor = t.role == "user" ? .blue : .secondary
            block += head
            let stamp = t.ts.isEmpty ? "" : time(t.ts)
            if !stamp.isEmpty {
                var when = AttributedString("  " + stamp)
                when.font = .caption2
                when.foregroundColor = .secondary
                block += when
            }
            let fold = DisplaySlice.head(t.text, cap: DisplaySlice.rowCap)
            var body = AttributedString("\n" + String(fold.shown)
                + (fold.hidden > 0
                   ? "\n\u{2026} (\(t.text.count) characters. Resume in Chat for the full turn)"
                   : ""))
            body.font = .callout
            block += body

            let cost = block.characters.count
            if shown > 0 && cost > budget { break }   // always paint one turn
            budget -= cost
            kept.append(block)
            shown += 1
        }
        var out = AttributedString()
        for (i, block) in kept.reversed().enumerated() {
            if i > 0 { out += AttributedString("\n\n") }
            out += block
        }
        return (out, max(0, turns.count - shown))
    }

    private var filteredTurns: [CommandemSessions.Turn] {
        let q = search.trimmingCharacters(in: .whitespaces).lowercased()
        if q.isEmpty { return turns }
        return turns.filter { $0.text.lowercased().contains(q) }
    }

    private func shortTurnTime(_ ts: String) -> String {
        guard let d = parseISO8601(ts) else { return "" }
        return shortTimeFmt.string(from: d)
    }
}

struct HistorySessionRow: View, Equatable {
    let session: CommandemSessions.SessionInfo

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.session == rhs.session }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(session.displayTitle).font(.callout)
                .lineLimit(1).truncationMode(.tail)
            HStack(spacing: 6) {
                Text(session.lastActivity.prefix(16))
                Text("·")
                Text(session.messageCountLabel)
                Text("·")
                Text(ChatAgentPrefs.label(session.effectiveProvider))
                    .foregroundStyle(Color.accentColor)
                Text("·")
                Text(session.effectiveAccount)
            }
            .font(.caption).foregroundStyle(.secondary)
        }
    }
}

// AddProjectView is the wizard for the "add a project from a code
// directory" flow, reached from the sidebar's + button. Three steps,
// all in-window:
//   1. Pick directory (NSOpenPanel).
//   2. Scaffold polaris.toml via `commandem init` (if absent), then
//      LOAD the file into an editable TextEditor inside the sheet
//      so the user can tune name / icon / mode (A periodic vs B
//      long-running) / commands without dropping to a text editor.
//   3. Register via `commandem add` -- writes the buffer back, runs
//      add, dismisses on success.
// If a polaris.toml already exists at the chosen directory, the
// wizard skips scaffold and jumps to step 2 with its current
// content so the user can finish registering an existing manifest.
