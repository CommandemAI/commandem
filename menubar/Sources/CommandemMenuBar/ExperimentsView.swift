import SwiftUI

enum ExperimentsDoc {
    struct Index: Decodable {
        let schema_version: Int
        let suites: [Suite]
    }
    struct Suite: Decodable, Identifiable {
        var id: String { name }
        let name: String
        let metric: String
        let arms: [String]
        let paired: Bool?
        let hypothesis: String?
        let decision: String?
        let threshold: String?
        let stopping_rule: String?
        let design: String?
        let controls: [String]?
        let amendments: [String]?
		let subject: [String: String]?
		let caps: Caps?
        let unit_kind: String?
        let external: Bool?
        let drift: Bool
        let claim: String
        let protocol_hash: String?
        let protocol_hash_actual: String?
        let report_error: String?
        let cells: [Cell]
        let cost_usd: Double
        let last_updated: String?
        let report: Report?
    }
	struct Caps: Decodable {
		let max_turns: Int?
		let max_budget_usd: Double?
		let study_ceiling_usd: Double?
	}
    struct Cell: Decodable, Identifiable {
        let id: String
        let run_id: String?
        let arm: String?
        let model: String?
        let status: String?
        let value: Int?
        let cost_usd: Double?
        let source: String
        let open_replay: String?
        let pair_id: String?
        let compare_replay: String?
        let archived: String?
    }
    struct Report: Decodable {
		let sources: [Source]?
        let groups: [Group]
        let comparisons: [Comparison]?
        let limitation: String
    }
	struct Source: Decodable { let path: String; let sha256: String; let rows: Int }
    struct Group: Decodable {
        let model: String; let arm: String; let observed: Int; let positive: Int
        let infrastructure_failures: Int; let rate: Double?; let wilson95: [Double]?
    }
    struct Comparison: Decodable {
        let model: String; let arm_a: String; let arm_b: String; let pairs: Int
        let mcnemar_exact_p: Double; let verdict: String; let excluded_incomplete: Int
    }

    static let suiteBudget = 120
    static let cellBudget = 160
    static let lineSlice = 240

    static func decode(_ data: Data) -> Index? {
        decodeJSON(Index.self, from: data, context: "experiments")
    }

    static func indexText(_ index: Index) -> AttributedString {
        var out = heading(ProductWorkspace.experiments.title + "\n")
        var intro = AttributedString("Declared studies · read-only · \(index.suites.count) suites\n\n")
        intro.font = .caption; intro.foregroundColor = .secondary; out += intro
        for suite in index.suites.prefix(suiteBudget) {
            var name = AttributedString(suite.name)
            name.font = .system(.body, design: .monospaced, weight: .semibold)
            name.link = URL(string: "commandem://experiments/" + urlPart(suite.name))
            out += name
            var flags = [suite.decision ?? "unclassified", "\(suite.cells.count) cells", suite.claim]
            if suite.unit_kind == "human" { flags.append("human study") }
            if suite.external == true { flags.append("external") }
            if suite.drift { flags.append("DRIFT") }
			if suite.cost_usd > 0 { flags.append(String(format: "$%.2f", suite.cost_usd)) }
            var detail = AttributedString("\n  " + flags.joined(separator: " · ") + "\n")
            detail.font = .caption
            detail.foregroundColor = suite.drift ? StatusPalette.bad : .secondary
            out += detail
            if let hypothesis = suite.hypothesis, !hypothesis.isEmpty {
                var hypothesisLine = AttributedString("  " + slice(hypothesis) + "\n\n")
                hypothesisLine.font = .caption; out += hypothesisLine
            }
        }
        if index.suites.count > suiteBudget {
            out += note("… \(index.suites.count - suiteBudget) suite(s) omitted by the render budget.")
        }
        return out
    }

    static func suiteText(_ suite: Suite) -> AttributedString {
        var out = heading(suite.name + "\n")
        out += metadata("\(suite.claim.uppercased()) · \(suite.decision ?? "unclassified") · \(suite.cells.count) cells · \(suite.unit_kind ?? "task")\n\n")
        appendField("Hypothesis", suite.hypothesis, to: &out)
        appendField("Threshold", suite.threshold, to: &out)
        appendField("Stopping rule", suite.stopping_rule, to: &out)
        appendField("Arms", suite.arms.joined(separator: " · "), to: &out)
        appendField("Protocol", suite.drift ? "DRIFT. The declared revision does not match sources" : (suite.protocol_hash_actual ?? "not frozen"), to: &out)
        appendField("Design", suite.design, to: &out)
		if let subject = suite.subject, !subject.isEmpty {
			appendField("Subject", subject.keys.sorted().map { "\($0)=\(subject[$0]!)" }.joined(separator: " · "), to: &out)
		}
		if let caps = suite.caps {
			var values: [String] = []
			if let turns = caps.max_turns { values.append("\(turns) turns") }
			if let budget = caps.max_budget_usd { values.append(String(format: "$%.2f per cell", budget)) }
			if let ceiling = caps.study_ceiling_usd { values.append(String(format: "$%.2f study ceiling", ceiling)) }
			appendField("Caps", values.joined(separator: " · "), to: &out)
		}
        if let controls = suite.controls, !controls.isEmpty {
            appendField("Controls", controls.joined(separator: " | "), to: &out)
        }
        if let amendments = suite.amendments, !amendments.isEmpty {
            appendField("Amendments", amendments.joined(separator: " | "), to: &out)
        }
        if let report = suite.report {
            out += section("\nResults\n")
			for source in report.sources ?? [] {
				out += metadata("source · \(source.path) · \(source.rows) rows · \(source.sha256.prefix(12))…\n")
			}
            for group in report.groups {
                let rate = group.rate.map { String(format: "%.0f%%", $0 * 100) } ?? "n/a"
                let interval = group.wilson95.flatMap { $0.count == 2 ? String(format: " [%.0f–%.0f%%]", $0[0] * 100, $0[1] * 100) : nil } ?? ""
                out += metadata("\(group.model) · \(group.arm): \(group.positive)/\(group.observed) · \(rate)\(interval) · infra \(group.infrastructure_failures)\n")
            }
            for comparison in report.comparisons ?? [] {
                out += metadata("\(comparison.model) · \(comparison.arm_a) vs \(comparison.arm_b): n=\(comparison.pairs), p=\(String(format: "%.4g", comparison.mcnemar_exact_p)) · \(comparison.verdict) · excluded \(comparison.excluded_incomplete)\n")
            }
            out += note(slice(report.limitation) + "\n")
        } else if let warning = suite.report_error, !warning.isEmpty {
            out += note("Native validator statistics are not reinterpreted: " + slice(warning) + "\n")
        } else if suite.cells.isEmpty {
            out += note("Not run · 0 cells. This is a preregistered design, not a result.\n")
        }
        out += section("\nCells\n")
        for cell in suite.cells.prefix(cellBudget) {
            var line = AttributedString("\(cell.id)  \(cell.arm ?? "?")  \(cell.model ?? "")  \(cell.status ?? "")")
            line.font = .system(.caption, design: .monospaced)
            if let replay = cell.open_replay { line.link = URL(string: replay) }
            out += line
            if cell.open_replay != nil {
                out += metadata("  Open \(ProductWorkspace.replay.title)\n")
            } else {
                out += metadata("  archived · \(cell.archived ?? cell.source)\n")
            }
            if let compare = cell.compare_replay {
                var link = AttributedString("  Compare paired Replays\n")
                link.font = .caption.bold(); link.link = URL(string: compare); out += link
            }
        }
        if suite.cells.count > cellBudget {
            out += note("… \(suite.cells.count - cellBudget) cell(s) omitted by the render budget.")
        }
        return out
    }

    private static func appendField(_ label: String, _ value: String?, to out: inout AttributedString) {
        guard let value, !value.isEmpty else { return }
        var key = AttributedString(label + "  "); key.font = .caption.bold(); out += key
        var body = AttributedString(slice(value) + "\n"); body.font = .caption; out += body
    }
    private static func heading(_ value: String) -> AttributedString { var x = AttributedString(value); x.font = .title2.bold(); return x }
    private static func section(_ value: String) -> AttributedString { var x = AttributedString(value); x.font = .headline; return x }
    private static func metadata(_ value: String) -> AttributedString { var x = AttributedString(value); x.font = .caption; x.foregroundColor = .secondary; return x }
    private static func note(_ value: String) -> AttributedString { metadata(value) }
    private static func slice(_ value: String) -> String {
        let one = value.replacingOccurrences(of: "\n", with: " ")
        return one.count > lineSlice ? String(one.prefix(lineSlice)) + "…" : one
    }
    private static func urlPart(_ value: String) -> String {
        value.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? value
    }
}

struct ExperimentsView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    var fixture: ExperimentsDoc.Index? = nil
    @Environment(\.dismiss) private var dismiss
    /// Non-nil when mounted as a main-window super-pane (WorkPane); the chrome owns title and close.
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    @State private var index: ExperimentsDoc.Index?
    @State private var selectedName: String?
    @State private var document = AttributedString("Loading \(ProductWorkspace.experiments.title)…")
    @State private var replayRunID: String?
    @State private var replayCompareID: String?

    init(model: CommandemModel, fixture: ExperimentsDoc.Index? = nil, initialSuite: String? = nil,
         paneHost: WorkPaneHost? = nil) {
        self.model = model; self.fixture = fixture; self.paneHost = paneHost
        _index = State(initialValue: fixture)
		_selectedName = State(initialValue: initialSuite)
    }

    var body: some View {
        let _ = RenderWatch.tick("ExperimentsView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                if selectedName != nil { Button("All \(ProductWorkspace.experiments.title)") { selectedName = nil; rebuild() } }
                if !inPane {
                    Label(ProductWorkspace.experiments.title, systemImage: ProductWorkspace.experiments.systemImage)
                        .font(.title2).bold()
                }
                Spacer()
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                    .help("Refresh declared suites")
                if !inPane { Button("Close") { dismiss() }.keyboardShortcut(.cancelAction) }
            }.padding()
            Divider()
            ScrollView {
                Text(document).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading).padding()
                    .environment(\.openURL, OpenURLAction { url in
                        if url.scheme == "commandem", url.host == "experiments" {
                            selectedName = url.pathComponents.dropFirst().joined(separator: "/").removingPercentEncoding
                            rebuild(); return .handled
                        }
                        if url.scheme == "commandem", url.host == "replay",
                           let id = url.pathComponents.dropFirst().first {
                            replayRunID = id
                            replayCompareID = URLComponents(url: url, resolvingAgainstBaseURL: false)?
                                .queryItems?.first(where: { $0.name == "compare" })?.value
                            return .handled
                        }
                        return LinkOpen.openURLResult(url)
                    })
            }
        }
        .frame(minWidth: inPane ? nil : 760, idealWidth: inPane ? nil : 900,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 520, idealHeight: inPane ? nil : 700,
               maxHeight: inPane ? .infinity : nil)
        .task { if fixture != nil { rebuild() } else { await load() } }
        .sheet(isPresented: Binding(get: { replayRunID != nil }, set: {
            if !$0 { replayRunID = nil; replayCompareID = nil }
        })) {
            if let replayRunID { ReplayView(model: model, runID: replayRunID, compareRunID: replayCompareID) }
        }
    }

    private func rebuild() {
        guard let index else { return }
        if let selectedName, let suite = index.suites.first(where: { $0.name == selectedName }) {
            document = ExperimentsDoc.suiteText(suite)
        } else {
            selectedName = nil; document = ExperimentsDoc.indexText(index)
        }
    }

    private func load() async {
        guard let project = model.projects.first(where: { $0.name == "Commandem" }) else {
            document = AttributedString("Commandem is not present in the project registry."); return
        }
        let manifest = URL(fileURLWithPath: project.workingDir).appendingPathComponent("commandem.toml").path
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
                                                  ["experiment", "--list", "--json", "--manifest", manifest])
        guard let decoded = ExperimentsDoc.decode(Data(result.output.utf8)) else {
            document = AttributedString(result.output.isEmpty ? "\(ProductWorkspace.experiments.title) could not be loaded." : result.output)
            return
        }
        index = decoded
        if selectedName == nil {
            selectedName = UserDefaults.standard.string(forKey: "commandem.experimentsSuite")
            UserDefaults.standard.removeObject(forKey: "commandem.experimentsSuite")
        }
        rebuild()
    }
}
