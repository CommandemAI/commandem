import AppKit
import SwiftUI

// ReplayDoc renders commandem replay's bounded causal projection as one text
// document. The CLI owns joins and grades; Swift never upgrades a reconstructed
// relationship or descriptive comparison into a measured effect.
enum ReplayDoc {
    enum ViewMode: String, CaseIterable, Identifiable {
        case timeline
        case narrative
        var id: String { rawValue }
        var title: String { rawValue.capitalized }
    }

    struct Snapshot: Decodable {
        let run: Run
        let transcript_trace: TranscriptTrace?
        let events: [Event]
        let limits: [Limit]
        let truncated: Bool?
        let dropped: Int?
        let comparison: Comparison?
        let context_manifest_ref: String?
    }
    struct Run: Decodable { let run_id: String; let project: String; let phase: String }
    struct TranscriptTrace: Decodable, Equatable {
        let schema_version: Int
        let identity: TraceIdentity
        let session_id: String
        let fidelity: TraceFidelity
        let gaps: [TraceGap]?
    }
    struct TraceIdentity: Decodable, Equatable { let provider: String; let profile: String }
    struct TraceFidelity: Decodable, Equatable {
        let messages: String; let tools: String; let results: String
    }
    struct TraceGap: Decodable, Equatable { let area: String; let reason: String }
    struct Ref: Decodable, Equatable { let kind: String; let id: String; let url: String? }
    struct Event: Decodable, Identifiable, Equatable {
        let id: String; let seq: Int; let ts: String?; let source: String; let kind: String
        let actor: String; let parent: String?; let grade: String
        let relation: String; let summary: String
        let ref: Ref?; let hash: String?; let redacted: Bool
    }
    struct Limit: Decodable, Equatable { let code: String; let detail: String }
    struct Difference: Decodable, Equatable { let field: String; let left: String?; let right: String? }
    struct Alignment: Decodable, Equatable {
        let key: String; let left_event_id: String?; let right_event_id: String?
        let kind: String; let source: String; let relation: String; let summary_equal: Bool
    }
    struct Comparison: Decodable, Equatable {
        let run_id: String; let project: String; let grade: String; let rule: String
        let differences: [Difference]; let alignments: [Alignment]
        let only_left: [String]; let only_right: [String]; let limits: [Limit]
    }

    static let maxRows = 2_000
    static let summarySlice = 180
    static let maxTraceGaps = 4
    static let maxTraceLimits = 4

    static func decode(_ data: Data) -> Snapshot? {
        decodeJSON(Snapshot.self, from: data, context: "replay")
    }

    static func docText(_ snapshot: Snapshot, mode: ViewMode = .timeline) -> AttributedString {
        var out = AttributedString()
        var heading = AttributedString("\(ProductWorkspace.replay.title) · \(snapshot.run.project) · \(snapshot.run.phase)\n")
        heading.font = .headline
        out += heading
        for event in snapshot.events.prefix(maxRows) {
            var line: AttributedString
            switch mode {
            case .timeline:
                line = AttributedString("\(time(event.ts))  \(event.grade.uppercased())  \(event.kind)  \(slice(event.summary))\n")
            case .narrative:
                line = AttributedString("\(event.grade.capitalized): \(event.actor) recorded \(event.kind) · \(slice(event.summary))\n")
            }
            line.font = .system(.caption, design: mode == .timeline ? .monospaced : .default)
            line.foregroundColor = event.grade == "observed" ? StatusPalette.good : StatusPalette.warn
            line.link = URL(string: "commandem://replay-event/" + urlPart(event.id))
            out += line
            if let parent = event.parent, !parent.isEmpty {
                var causal = AttributedString("          ↳ \(event.relation) · trigger \(short(parent))\n")
                causal.font = .system(.caption2, design: .monospaced)
                causal.foregroundColor = .secondary
                out += causal
            }
        }
        for limit in snapshot.limits {
            var line = AttributedString("\nLimit · \(limit.code): \(slice(limit.detail))")
            line.font = .caption
            line.foregroundColor = .secondary
            out += line
        }
        if snapshot.truncated == true {
            var line = AttributedString("\n… \(snapshot.dropped ?? 0) event(s) omitted by the replay budget.")
            line.font = .caption
            line.foregroundColor = .secondary
            out += line
        }
        if let comparison = snapshot.comparison {
            var title = AttributedString("\n\nCompare · \(comparison.run_id) · \(comparison.grade.uppercased())\n")
            title.font = .headline; out += title
            var rule = AttributedString("Rule · \(comparison.rule)\n")
            rule.font = .caption; rule.foregroundColor = .secondary; out += rule
            for difference in comparison.differences.prefix(24) {
                var line = AttributedString("Δ \(difference.field): \(difference.left ?? "∅") → \(difference.right ?? "∅")\n")
                line.font = .system(.caption, design: .monospaced); out += line
            }
            var totals = AttributedString("Aligned \(comparison.alignments.count) · only this run \(comparison.only_left.count) · only compared run \(comparison.only_right.count)\n")
            totals.font = .caption; totals.foregroundColor = .secondary; out += totals
            for limit in comparison.limits {
                var line = AttributedString("Comparison limit · \(limit.code): \(slice(limit.detail))\n")
                line.font = .caption; line.foregroundColor = StatusPalette.warn; out += line
            }
        }
        return out
    }

    static func inspectorText(_ snapshot: Snapshot, event: Event) -> AttributedString {
        var out = AttributedString()
        func section(_ title: String, _ value: String) {
            var heading = AttributedString(title + "\n"); heading.font = .caption.bold(); out += heading
            var body = AttributedString(slice(value) + "\n\n"); body.font = .caption; body.foregroundColor = .secondary; out += body
        }
        section("TRIGGER", event.parent.flatMap { id in snapshot.events.first(where: { $0.id == id })?.summary } ?? "No explicit parent is recorded.")
        let evidence = [event.source, event.ref.map { "\($0.kind):\($0.id)" }, event.hash].compactMap { $0 }.joined(separator: " · ")
        section("OBSERVED EVIDENCE", evidence + (event.redacted ? " · content redacted" : ""))
        section("DECLARED MECHANISM", "\(event.relation). This edge is \(event.grade); Replay does not infer a cognitive cause from temporal order.")
        let children = snapshot.events.filter { $0.parent == event.id }.prefix(8).map { "\($0.kind): \($0.summary)" }
        section("DOWNSTREAM EFFECTS", children.isEmpty ? "No explicitly linked child event." : children.joined(separator: " | "))
        section("ALTERNATIVES", "No alternative parent candidate was recorded; absence is not proof that alternatives did not exist.")
        section("CLAIM GRADE", event.grade.uppercased())
        return out
    }

    // This is a projection inspector, not a second transcript model. Transcript
    // turns remain the Replay events above; this bounded block exposes the
    // provider-owned identity and fidelity metadata that grades those events.
    static func traceInspectorText(_ snapshot: Snapshot) -> AttributedString? {
        let lookupLimits = snapshot.limits.filter { limit in
            limit.code.hasPrefix("transcript_") ||
                (limit.code == "permission" && limit.detail.localizedCaseInsensitiveContains("transcript"))
        }
        guard let trace = snapshot.transcript_trace else {
            guard !lookupLimits.isEmpty else { return nil }
            var out = AttributedString("TRACE UNAVAILABLE\n")
            out.font = .caption.bold()
            out.foregroundColor = StatusPalette.warn
            appendTraceLimits(lookupLimits, to: &out)
            return out
        }

        var out = AttributedString("\(trace.identity.provider.capitalized) @ \(trace.identity.profile)\n")
        out.font = .caption.bold()
        var session = AttributedString("Session · \(slice(trace.session_id))\n")
        session.font = .system(.caption2, design: .monospaced)
        session.foregroundColor = .secondary
        out += session
        var fidelity = AttributedString("Messages \(trace.fidelity.messages.uppercased()) · Tools \(trace.fidelity.tools.uppercased()) · Results \(trace.fidelity.results.uppercased())\n")
        fidelity.font = .caption
        fidelity.foregroundColor = trace.fidelity.messages == "observed" && trace.fidelity.tools == "observed" && trace.fidelity.results == "observed"
            ? StatusPalette.good : StatusPalette.warn
        out += fidelity

        let gaps = trace.gaps ?? []
        for gap in gaps.prefix(maxTraceGaps) {
            var line = AttributedString("Gap · \(gap.area): \(slice(gap.reason))\n")
            line.font = .caption2
            line.foregroundColor = .secondary
            out += line
        }
        if gaps.count > maxTraceGaps {
            var line = AttributedString("… \(gaps.count - maxTraceGaps) more trace gap(s)\n")
            line.font = .caption2
            line.foregroundColor = .secondary
            out += line
        }
        appendTraceLimits(lookupLimits, to: &out)
        return out
    }

    private static func appendTraceLimits(_ limits: [Limit], to out: inout AttributedString) {
        for limit in limits.prefix(maxTraceLimits) {
            var line = AttributedString("Lookup · \(limit.code): \(slice(limit.detail))\n")
            line.font = .caption2
            line.foregroundColor = StatusPalette.warn
            out += line
        }
        if limits.count > maxTraceLimits {
            var line = AttributedString("… \(limits.count - maxTraceLimits) more transcript lookup limit(s)\n")
            line.font = .caption2
            line.foregroundColor = .secondary
            out += line
        }
    }

    private static func time(_ value: String?) -> String {
        guard let value, value.count >= 19 else { return "--:--:--" }
        return String(value.dropFirst(11).prefix(8))
    }
    private static func short(_ value: String) -> String { value.count > 28 ? String(value.suffix(28)) : value }
    private static func slice(_ value: String) -> String {
        let one = value.replacingOccurrences(of: "\n", with: " ")
        return one.count > summarySlice ? String(one.prefix(summarySlice)) + "…" : one
    }
    private static func urlPart(_ value: String) -> String {
        value.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? value
    }
}

struct ReplayView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    let runID: String
    let previewSnapshot: ReplayDoc.Snapshot?
    /// Set when mounted as a main-window work pane (SuperPane.swift).
    var paneHost: WorkPaneHost? = nil
    /// Names the pane this Replay was opened from (Run Reports, Monitor) so the
    /// header can offer a way back to it; nil when opened from nowhere in particular.
    var backTitle: String? = nil
    private var inPane: Bool { paneHost != nil }
    @Environment(\.dismiss) private var dismiss
    @State private var gate = LoadGate()
    /// Why the last read failed, or nil: a failed read says so, never reads as empty.
    @State private var loadError: String?
    @State private var snapshot: ReplayDoc.Snapshot?
    @State private var document = AttributedString("Loading \(ProductWorkspace.replay.title)…")
    @State private var selectedEventID: String?
    @State private var mode: ReplayDoc.ViewMode = .timeline
    @State private var compareRunID: String
    @State private var loading = false
    @State private var contextTarget: (owner: String, turn: Int)?

    init(model: CommandemModel, runID: String, compareRunID: String? = nil,
         previewSnapshot: ReplayDoc.Snapshot? = nil, paneHost: WorkPaneHost? = nil,
         backTitle: String? = nil) {
        self.model = model; self.runID = runID; self.paneHost = paneHost
        self.backTitle = backTitle
        self.previewSnapshot = previewSnapshot
        _snapshot = State(initialValue: previewSnapshot)
        _document = State(initialValue: previewSnapshot.map { ReplayDoc.docText($0) } ?? AttributedString("Loading \(ProductWorkspace.replay.title)…"))
        _selectedEventID = State(initialValue: previewSnapshot?.events.first?.id)
        _compareRunID = State(initialValue: compareRunID ?? "")
    }

    private var selectedEvent: ReplayDoc.Event? {
        guard let snapshot else { return nil }
        return selectedEventID.flatMap { id in snapshot.events.first { $0.id == id } } ?? snapshot.events.first
    }

    var body: some View {
        let _ = RenderWatch.tick("ReplayView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                if inPane, let backTitle {
                    Button { paneHost?.handoff(.backFromReplay) } label: {
                        Label("Back to \(backTitle)", systemImage: "chevron.left")
                    }
                    .accessibilityIdentifier("replay.back")
                    .help("Return to \(backTitle) as you left it")
                }
                if !inPane {
                    Label(ProductWorkspace.replay.title, systemImage: ProductWorkspace.replay.systemImage)
                        .font(.title2).bold()
                }
                Picker("", selection: $mode) {
                    ForEach(ReplayDoc.ViewMode.allCases) { Text($0.title).tag($0) }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .accessibilityLabel("View")
                .frame(width: 190)
                Spacer()
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                    .help("Reload this replay")
                if !inPane { Button("Close") { dismiss() }.keyboardShortcut(.cancelAction) }
            }.padding()
            HStack {
                TextField("Compare with run ID", text: $compareRunID).textFieldStyle(.roundedBorder)
                    .frame(minWidth: 160)
                Button("Compare") { Task { await load() } }.disabled(compareRunID.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || loading)
                if snapshot?.comparison != nil {
                    Button("Clear") { compareRunID = ""; Task { await load() } }
                }
                Text("Structural alignment is descriptive; Experiments owns measured effects.")
                    .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
            }
            .padding(.horizontal).padding(.bottom, Space.sm)
            .paneHorizontallyScrollable(minWidth: 640, enabled: inPane, showsIndicators: false)
            if let loadError {
                HStack(spacing: Space.sm) {
                    Image(systemName: "exclamationmark.triangle").foregroundStyle(StatusPalette.warn)
                    Text("\(ProductWorkspace.replay.title) could not be loaded. \(loadError)")
                        .font(.caption).textSelection(.enabled)
                    Spacer()
                    Button("Try again") { Task { await load() } }
                }
                .padding(.horizontal).padding(.bottom, Space.sm)
                .accessibilityIdentifier("replay.loadError")
            }
            Divider()
            HSplitView {
                ScrollView {
                    Text(document).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading).padding()
                        .environment(\.openURL, OpenURLAction { url in
                            guard url.scheme == "commandem", url.host == "replay-event" else { return LinkOpen.openURLResult(url) }
                            let encoded = url.pathComponents.dropFirst().joined(separator: "/")
                            selectedEventID = encoded.removingPercentEncoding ?? encoded
                            return .handled
                        })
                }.frame(minWidth: inPane ? 300 : 500)
                ScrollView {
                    VStack(alignment: .leading, spacing: Space.sm) {
                        if let snapshot, let trace = ReplayDoc.traceInspectorText(snapshot) {
                            Text("TRANSCRIPT TRACE").font(.caption.bold()).foregroundStyle(.secondary)
                            Text(trace).textSelection(.enabled)
                                .accessibilityIdentifier("replay-transcript-trace")
                            Divider()
                        }
                        Text("CAUSAL INSPECTOR").font(.caption.bold()).foregroundStyle(.secondary)
                        if let snapshot, let event = selectedEvent {
                            Text(ReplayDoc.inspectorText(snapshot, event: event)).textSelection(.enabled)
                            if let ref = event.ref {
                                Button("Copy raw source identity") {
                                    NSPasteboard.general.clearContents()
                                    NSPasteboard.general.setString("\(ref.kind):\(ref.id)", forType: .string)
                                    model.flash("Copied source identity")
                                }
                                if ref.kind == "context_manifest", let target = contextTarget(from: ref.id) {
                                    Button("Open Context inspector") { contextTarget = target }
                                }
                            }
                        } else {
                            Text("Select an event in the Replay document.").foregroundStyle(.secondary)
                        }
                        Spacer()
                    }
                    .padding()
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                }.frame(minWidth: inPane ? 220 : 270, idealWidth: 320, maxWidth: 380, alignment: .topLeading)
            }
        }
        .frame(minWidth: inPane ? 0 : 860, idealWidth: inPane ? nil : 1040,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? 0 : 520, idealHeight: inPane ? nil : 680,
               maxHeight: inPane ? .infinity : nil)
        .onDisappear { gate.invalidate() }
        .onChange(of: mode) { _ in rebuild() }
        .task { if previewSnapshot == nil { await load() } }
        .sheet(isPresented: Binding(get: { contextTarget != nil }, set: { if !$0 { contextTarget = nil } })) {
            if let target = contextTarget {
                ContextInspectorView(model: model, owner: target.owner, turn: target.turn)
            }
        }
    }

    private func rebuild() {
        guard let snapshot else { return }
        document = ReplayDoc.docText(snapshot, mode: mode)
        if selectedEventID == nil { selectedEventID = snapshot.events.first?.id }
    }

    private func load() async {
        let ticket = gate.begin()
        loading = true
        var args = ["replay", runID, "--json"]
        let compare = compareRunID.trimmingCharacters(in: .whitespacesAndNewlines)
        if !compare.isEmpty { args += ["--compare", compare] }
        let result = await CommandemExec.capture(commandemPath: model.commandemPath, args, timeout: 30)
        // A newer load (or the pane closing) owns the state now.
        guard gate.isCurrent(ticket) else { return }
        loading = false
        guard let decoded = ReplayDoc.decode(Data(result.output.utf8)) else {
            loadError = ReceiptsLoad.failureText(result)
            snapshot = nil
            selectedEventID = nil
            document = AttributedString("\(ProductWorkspace.replay.title) is not loaded.")
            return
        }
        loadError = nil
        snapshot = decoded
        if selectedEventID.flatMap({ id in decoded.events.first(where: { $0.id == id }) }) == nil {
            selectedEventID = decoded.events.first?.id
        }
        rebuild()
    }

    private func contextTarget(from value: String) -> (owner: String, turn: Int)? {
        let pieces = value.split(separator: "/", omittingEmptySubsequences: true)
        guard pieces.count >= 2, let turn = Int(pieces.last!) else { return nil }
        return (pieces.dropLast().joined(separator: "/"), turn)
    }
}
