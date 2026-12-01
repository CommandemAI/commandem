import AppKit
import SwiftUI

enum ContextDoc {
    struct Manifest: Decodable {
        let run_id: String?
        let session_id: String?
        let turn_seq: Int
        let agent: String
        let model: String?
        let account: String?
        let request_bytes: Int
        let token_estimate: Int
        let entries: [Entry]
        let unknown: [String]
        let limits: [Limit]?
    }
    struct Retrieval: Decodable, Equatable {
        let query: String?
        let ranker: String?
        let score: Double?
        let rank: Int?
        let candidates: Int?
    }
    struct Ref: Decodable, Equatable { let kind: String; let id: String; let url: String? }
    struct Entry: Decodable, Identifiable, Equatable {
        let id: String
        let state: String
        let kind: String
        let identity: String
        let project: String?
        let account: String?
        let revision: String?
        let bytes: Int?
        let token_estimate: Int?
        let content: String?
        let truncated: Bool?
        let redacted: Bool?
        let permission: String
        let retrieval: Retrieval?
        let precedence: String?
        let exclusion: String?
        let ref: Ref?
    }
    struct Limit: Decodable, Equatable { let code: String; let detail: String }
    struct Contrast: Decodable { let id: String }

    static func decode(_ data: Data) -> Manifest? {
        decodeJSON(Manifest.self, from: data, context: "context manifest")
    }

    static func docText(_ manifest: Manifest) -> AttributedString {
        var out = AttributedString()
        var title = AttributedString("Context · turn \(manifest.turn_seq) · \(manifest.agent)\n")
        title.font = .headline
        out += title
        var summary = AttributedString("\(manifest.request_bytes) bytes · ~\(manifest.token_estimate) tokens · account \(manifest.account ?? "default")\n")
        summary.font = .caption; summary.foregroundColor = .secondary; out += summary
        if !manifest.unknown.isEmpty {
            var unknown = AttributedString("Unknown: \(manifest.unknown.joined(separator: ", "))\n")
            unknown.font = .caption; unknown.foregroundColor = StatusPalette.warn; out += unknown
        }
        for state in ["delivered", "considered", "available", "referenced"] {
            let entries = manifest.entries.filter { $0.state == state }
            guard !entries.isEmpty else { continue }
            var heading = AttributedString("\n\(state.uppercased()) · \(entries.count)\n")
            heading.font = .caption.bold(); out += heading
            for entry in entries.prefix(2_000) {
                let flags = [entry.permission,
                             entry.redacted == true ? "redacted" : nil,
                             entry.truncated == true ? "truncated" : nil,
                             entry.exclusion].compactMap { $0 }.joined(separator: ", ")
                var line = AttributedString("\(entry.kind)  \(entry.identity)  \(entry.bytes ?? 0) B  [\(flags)]\n")
                line.font = .system(.caption, design: .monospaced)
                line.foregroundColor = state == "delivered" ? StatusPalette.good : .secondary
                line.link = URL(string: "commandem://context-entry/" + urlPart(entry.id))
                out += line
            }
        }
        for limit in manifest.limits ?? [] {
            var line = AttributedString("\nLimit · \(limit.code): \(limit.detail)")
            line.font = .caption; line.foregroundColor = StatusPalette.warn; out += line
        }
        return out
    }

    static func inspectorText(_ entry: Entry) -> AttributedString {
        var out = AttributedString()
        func section(_ title: String, _ value: String) {
            var heading = AttributedString(title + "\n"); heading.font = .caption.bold(); out += heading
            var body = AttributedString((value.isEmpty ? "-" : value) + "\n\n")
            body.font = .caption; body.foregroundColor = .secondary; out += body
        }
        section("STATE", entry.state.uppercased())
        section("SOURCE", "\(entry.kind) · \(entry.identity)")
        section("REVISION", entry.revision ?? "Revision unavailable")
        section("PERMISSION", entry.permission)
        section("PRECEDENCE", entry.precedence ?? "Not declared")
        section("RETRIEVAL", entry.retrieval.map {
            "\($0.ranker ?? "unknown") · rank \($0.rank ?? 0)/\($0.candidates ?? 0) · score \(String(format: "%.3f", $0.score ?? 0)) · query \($0.query ?? "")"
        } ?? "Not retrieved")
        section("EXCLUSION", entry.exclusion ?? "Delivered or no exclusion recorded")
        section("RETENTION", "\(entry.bytes ?? 0) source bytes · ~\(entry.token_estimate ?? 0) tokens · redacted \(entry.redacted == true ? "yes" : "no") · truncated \(entry.truncated == true ? "yes" : "no")")
        if let content = entry.content { section("RETAINED TEXT", content) }
        return out
    }

    private static func urlPart(_ value: String) -> String {
        value.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? value
    }
}

struct ContextInspectorView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    let owner: String
    let turn: Int?
    let previewManifest: ContextDoc.Manifest?
    /// Set when mounted as a main-window work pane (SuperPane.swift).
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    @Environment(\.dismiss) private var dismiss
    @State private var gate = LoadGate()
    @State private var loadError: String?
    @State private var manifest: ContextDoc.Manifest?
    @State private var document = AttributedString("Loading Context…")
    @State private var selectedEntryID: String?
    @State private var forking = false

    init(model: CommandemModel, owner: String, turn: Int? = nil,
         previewManifest: ContextDoc.Manifest? = nil, paneHost: WorkPaneHost? = nil) {
        self.model = model; self.owner = owner; self.turn = turn; self.previewManifest = previewManifest
        self.paneHost = paneHost
        _manifest = State(initialValue: previewManifest)
        _document = State(initialValue: previewManifest.map(ContextDoc.docText) ?? AttributedString("Loading Context…"))
        _selectedEntryID = State(initialValue: previewManifest?.entries.first?.id)
    }

    private var selectedEntry: ContextDoc.Entry? {
        guard let manifest else { return nil }
        return selectedEntryID.flatMap { id in manifest.entries.first { $0.id == id } } ?? manifest.entries.first
    }

    var body: some View {
        let _ = RenderWatch.tick("ContextInspectorView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                if !inPane {
                    Label("Context", systemImage: "books.vertical")
                        .font(.title2).bold()
                }
                Spacer()
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                    .help("Reload this context manifest")
                if !inPane { Button("Close") { dismiss() }.keyboardShortcut(.cancelAction) }
            }.padding()
            if let loadError {
                HStack(spacing: Space.sm) {
                    Image(systemName: "exclamationmark.triangle").foregroundStyle(StatusPalette.warn)
                    Text("The context manifest could not be loaded. \(loadError)")
                        .font(.caption).textSelection(.enabled)
                    Spacer()
                    Button("Try again") { Task { await load() } }
                }
                .padding(.horizontal).padding(.bottom, Space.sm)
                .accessibilityIdentifier("context.loadError")
            }
            Divider()
            HSplitView {
                ScrollView {
                    Text(document).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading).padding()
                        .environment(\.openURL, OpenURLAction { url in
                            guard url.scheme == "commandem", url.host == "context-entry" else { return LinkOpen.openURLResult(url) }
                            let encoded = url.pathComponents.dropFirst().joined(separator: "/")
                            selectedEntryID = encoded.removingPercentEncoding ?? encoded
                            return .handled
                        })
                }.frame(minWidth: inPane ? 300 : 520)
                ScrollView { VStack(alignment: .leading, spacing: Space.sm) {
                    Text("CONTEXT INSPECTOR").font(.caption.bold()).foregroundStyle(.secondary)
                    if let entry = selectedEntry {
                        Text(ContextDoc.inspectorText(entry)).textSelection(.enabled)
                        if let ref = entry.ref {
                            Button("Copy source identity") {
                                NSPasteboard.general.clearContents()
                                NSPasteboard.general.setString("\(ref.kind):\(ref.id)", forType: .string)
                                model.flash("Copied source identity")
                            }
                        }
                        Button("Fork as experiment") { Task { await fork(entry) } }
                            .disabled(forking)
                        Text("Freezes a two-arm draft; it does not run a model or spend quota.")
                            .font(.caption2).foregroundStyle(.secondary)
                    } else {
                        Text("No context entry was captured.").foregroundStyle(.secondary)
                    }
                    Spacer()
                }.padding().frame(maxWidth: .infinity, alignment: .topLeading) }
                .frame(minWidth: inPane ? 220 : 280, idealWidth: 340, maxWidth: 420, alignment: .topLeading)
            }
        }
        .frame(minWidth: inPane ? 0 : 900, idealWidth: inPane ? nil : 1080,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? 0 : 560, idealHeight: inPane ? nil : 700,
               maxHeight: inPane ? .infinity : nil)
        .onDisappear { gate.invalidate() }
        .task { if previewManifest == nil { await load() } }
    }

    private func load() async {
        let ticket = gate.begin()
        var args = ["context-inspect", owner]
        if let turn { args.append(String(turn)) }
        let result = await CommandemExec.capture(commandemPath: model.commandemPath, args, timeout: 30)
        guard gate.isCurrent(ticket) else { return }
        guard let decoded = ContextDoc.decode(Data(result.output.utf8)) else {
            loadError = ReceiptsLoad.failureText(result)
            manifest = nil
            selectedEntryID = nil
            document = AttributedString("Context is not loaded.")
            return
        }
        loadError = nil
        manifest = decoded
        selectedEntryID = decoded.entries.first?.id
        document = ContextDoc.docText(decoded)
    }

    private func fork(_ entry: ContextDoc.Entry) async {
        guard let turn else {
            model.flash("Open a specific context turn before forking")
            return
        }
        forking = true
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
            ["context-inspect", owner, String(turn), "--fork-experiment", entry.id])
        forking = false
        guard result.ok,
              let contrast = decodeJSON(ContextDoc.Contrast.self, from: Data(result.output.utf8), context: "context contrast") else {
            model.flash(result.combined.isEmpty ? "Could not freeze context contrast" : result.combined)
            return
        }
        UserDefaults.standard.set(contrast.id, forKey: "commandem.experimentsSuite")
        if let paneHost { paneHost.close() } else { dismiss() }
        model.pendingWindowCommand = "experiments"
        model.flash("Frozen context contrast added to Experiments")
    }
}
