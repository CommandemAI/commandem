import SwiftUI

// Quick Actions: the composer-level menu the owner asked for (2026-10-29):
// "the actions menu seems like a dud so far ... frequent and useful
// messages, user scripts, stuff like that ... down here in the chat input
// area." Go computes every section (`commandem quick <project> --json`);
// this file only renders + dispatches taps. See internal/quick's package
// doc (Go side) for the full section contract.
//
// Perf doctrine followed: data is fetched lazily (only when the popover
// opens, via `.task(id: isPresented)`), cached per-project with a short TTL
// (QuickActionsCache), never on a keystroke or render path. All state is
// local to this file's own views -- nothing here is added to
// ChatComposerViews.swift's composerBar IsolatedHost key. Rows are
// equatable child structs (QuickActionRow) with closures excluded from
// equality, per CLAUDE.md's render-performance doctrine. No new
// @AppStorage key is introduced (nothing here needs Settings-reset
// classification).

// MARK: - Wire types (mirror internal/quick's JSON contract exactly)

struct QuickActionsSection<Item: Decodable & Equatable>: Decodable, Equatable {
    var status: String
    var reason: String?
    var items: [Item]
}

struct QuickFrequentItem: Decodable, Equatable, Identifiable {
    var text: String
    var reason: String?
    var score: Double?
    var id: String { text }
}

struct QuickSavedItem: Decodable, Equatable, Identifiable {
    var name: String
    var title: String?
    var description: String?
    var builtin: Bool
    var needsInput: Bool
    var id: String { name }
    enum CodingKeys: String, CodingKey {
        case name, title, description, builtin
        case needsInput = "needs_input"
    }
    var displayTitle: String {
        if let title, !title.isEmpty { return title }
        return name
    }
}

struct QuickScriptItem: Decodable, Equatable, Identifiable {
    var id: String
    var name: String
    var kind: String
    var command: String?
    var description: String?
    var outward: Bool?
    var isOutward: Bool { outward ?? false }
}

struct QuickContextItem: Decodable, Equatable, Identifiable {
    var key: String
    var label: String
    var preview: String
    var bytes: Int
    var truncated: Bool?
    var id: String { key }
}

struct QuickActionsPayload: Decodable, Equatable {
    var project: String
    var frequent: QuickActionsSection<QuickFrequentItem>
    var saved: QuickActionsSection<QuickSavedItem>
    var scripts: QuickActionsSection<QuickScriptItem>
    var context: QuickActionsSection<QuickContextItem>
}

private struct QuickActionsEnvelope: Decodable {
    var quick: QuickActionsPayload
}

private struct QuickRenderResult: Decodable {
    struct InputRange: Decodable { var start: Int; var end: Int }
    var rendered: String
    var needsInput: Bool
    var inputRange: InputRange?
    enum CodingKeys: String, CodingKey {
        case rendered
        case needsInput = "needs_input"
        case inputRange = "input_range"
    }
}

private struct QuickRunResult: Decodable {
    struct Inner: Decodable {
        var output: String
        var exitCode: Int
        var error: String?
        enum CodingKeys: String, CodingKey {
            case output, exitCode = "exit_code", error
        }
    }
    var result: Inner
}

// MARK: - Pure helpers (unit-testable without a view or a subprocess)

/// Typing "/" as the first character of an EMPTY draft opens Quick Actions,
/// UNLESS the connected agent already advertises its own native slash
/// commands (claude's `/clear`, `/compact`, ... -- ComposerField's existing
/// autocomplete owns "/" in that case). This file does not own
/// ComposerField's internals, so it deliberately steps aside rather than
/// risk a double-popup on the one surface both systems would otherwise
/// compete for.
enum QuickActionsSlashTrigger {
    static func shouldOpen(old: String, new: String, nativeSlashCommandsAvailable: Bool) -> Bool {
        guard !nativeSlashCommandsAvailable else { return false }
        return old.isEmpty && new == "/"
    }
}

/// Replaces the exact UTF-8 byte range `start..<end` (as reported by
/// `commandem quick --render`'s `input_range`) with a visible placeholder,
/// so a saved template that needs `{{input}}` shows an obvious,
/// easily-double-click-selectable fill-in slot. ComposerField exposes no
/// API to place the caret mid-text today, so this is the deliberately
/// simple stand-in for "place the cursor at the slot" -- falls back to
/// appending the placeholder when the byte range doesn't land on a valid
/// UTF-8 boundary (should not happen in practice; the range comes from the
/// same string it is applied to).
func quickActionsApplyInputPlaceholder(to text: String, start: Int, end: Int, placeholder: String) -> String {
    guard start >= 0, end >= start else { return text + " " + placeholder }
    let utf8 = text.utf8
    guard let lowerUTF8 = utf8.index(utf8.startIndex, offsetBy: start, limitedBy: utf8.endIndex),
          let upperUTF8 = utf8.index(utf8.startIndex, offsetBy: end, limitedBy: utf8.endIndex),
          let lower = String.Index(lowerUTF8, within: text),
          let upper = String.Index(upperUTF8, within: text)
    else {
        return text + " " + placeholder
    }
    var out = text
    out.replaceSubrange(lower..<upper, with: placeholder)
    return out
}

/// Mirrors internal/recipe's `nameRe` (`^[a-z0-9][a-z0-9-]*$`) so an invalid
/// save name is caught client-side before a subprocess round trip.
func quickActionsIsValidSaveName(_ s: String) -> Bool {
    guard !s.isEmpty else { return false }
    return s.range(of: #"^[a-z0-9][a-z0-9-]*$"#, options: .regularExpression) != nil
}

// MARK: - Cache

/// Short-TTL, per-project cache so re-opening the popover within a few
/// seconds (the common "oh wait, let me check again" case) doesn't re-spawn
/// a subprocess. MainActor-isolated: every call site is a UI action.
@MainActor
final class QuickActionsCache {
    static let shared = QuickActionsCache()
    private var entries: [String: (payload: QuickActionsPayload, fetchedAt: Date)] = [:]
    private let ttl: TimeInterval = 20

    func cached(project: String, now: Date = Date()) -> QuickActionsPayload? {
        guard let e = entries[project], now.timeIntervalSince(e.fetchedAt) < ttl else { return nil }
        return e.payload
    }
    func store(project: String, payload: QuickActionsPayload) {
        entries[project] = (payload, Date())
    }
    func invalidate(project: String) {
        entries[project] = nil
    }
}

// MARK: - Menu state

private enum QuickActionsPhase: Equatable {
    case browsing
    case confirmingScript(QuickScriptItem)
    case running(String)
    case result(name: String, output: String, ok: Bool, exitCode: Int)
    case saving(draftSnapshot: String)
}

// MARK: - Equatable leaf row (closures excluded from equality by design)

struct QuickActionRow: View, Equatable {
    let title: String
    let subtitle: String?
    var accessory: String?
    let action: () -> Void

    static func == (lhs: QuickActionRow, rhs: QuickActionRow) -> Bool {
        lhs.title == rhs.title && lhs.subtitle == rhs.subtitle && lhs.accessory == rhs.accessory
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.caption).lineLimit(1)
                    if let subtitle, !subtitle.isEmpty {
                        Text(subtitle).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                    }
                }
                Spacer(minLength: 4)
                if let accessory {
                    Image(systemName: accessory).font(.caption2).foregroundStyle(.secondary)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

// MARK: - Browsing content (standalone + fixture-drivable, so the off-
// screen snapshot harness can render it directly with realistic data
// instead of spawning the real `commandem quick` subprocess).

struct QuickActionsBrowsingView: View {
    let payload: QuickActionsPayload?
    let isLoading: Bool
    let loadError: String?
    let canSaveDraft: Bool
    var onSaveDraft: () -> Void = {}
    var onPickFrequent: (QuickFrequentItem) -> Void = { _ in }
    var onPickSaved: (QuickSavedItem) -> Void = { _ in }
    var onPickScript: (QuickScriptItem) -> Void = { _ in }
    var onPickContext: (QuickContextItem) -> Void = { _ in }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("Quick Actions").font(.headline)
                Spacer()
                Button("Save draft…", action: onSaveDraft)
                    .buttonStyle(.borderless)
                    .font(.caption)
                    .disabled(!canSaveDraft)
            }
            if isLoading, payload == nil {
                HStack(spacing: 6) {
                    ProgressView().controlSize(.small)
                    Text("Loading…").font(.caption).foregroundStyle(.secondary)
                }
            } else if let loadError, payload == nil {
                Text(loadError).font(.caption).foregroundStyle(.secondary)
            } else if let payload {
                sectionView(title: "Frequent", section: payload.frequent) {
                    ForEach(payload.frequent.items) { item in
                        QuickActionRow(title: item.text, subtitle: item.reason) {
                            onPickFrequent(item)
                        }
                    }
                }
                sectionView(title: "Saved", section: payload.saved) {
                    ForEach(payload.saved.items) { item in
                        QuickActionRow(title: item.displayTitle, subtitle: item.description,
                                       accessory: item.needsInput ? "square.and.pencil" : nil) {
                            onPickSaved(item)
                        }
                    }
                }
                sectionView(title: "Scripts", section: payload.scripts) {
                    ForEach(payload.scripts.items) { item in
                        QuickActionRow(title: item.name, subtitle: item.description,
                                       accessory: item.isOutward ? "arrow.up.forward.circle" : "play.fill") {
                            onPickScript(item)
                        }
                    }
                }
                sectionView(title: "Context", section: payload.context) {
                    ForEach(payload.context.items) { item in
                        QuickActionRow(title: item.label,
                                       subtitle: "\(item.bytes) bytes" + (item.truncated == true ? " (truncated)" : "")) {
                            onPickContext(item)
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func sectionView<Item, Content: View>(
        title: String, section: QuickActionsSection<Item>, @ViewBuilder rows: () -> Content
    ) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title).font(.caption).fontWeight(.semibold).foregroundStyle(.secondary)
            switch section.status {
            case "ok":
                rows()
            case "empty":
                Text(section.reason ?? "Nothing here yet.").font(.caption2).foregroundStyle(.secondary)
            default:
                Text(section.reason ?? "Unavailable.").font(.caption2).foregroundStyle(.secondary)
            }
        }
    }
}

// MARK: - The button + popover

struct QuickActionsButton: View {
    let project: String
    let workingDir: String
    let commandemPath: String?
    @Binding var draft: String
    @Binding var composerFocusNonce: Int
    @Binding var isPresented: Bool
    var onNotice: (String) -> Void = { _ in }

    @State private var payload: QuickActionsPayload?
    @State private var loadError: String?
    @State private var isLoading = false
    @State private var phase: QuickActionsPhase = .browsing
    @State private var saveDraftName = ""

    var body: some View {
        Button {
            isPresented = true
        } label: {
            Label("Quick Actions", systemImage: "bolt.fill")
                .labelStyle(.iconOnly)
                .frame(width: 30, height: 30)
                .contentShape(Rectangle())
        }
        .buttonStyle(HoverFillButtonStyle())
        .accessibilityLabel("Quick Actions")
        .help("Quick Actions — frequent messages, saved templates, scripts, and context to insert.")
        .popover(isPresented: $isPresented, arrowEdge: .top) {
            content
                .frame(width: 340)
                .padding(12)
        }
        .task(id: isPresented) {
            guard isPresented else { return }
            if phase == .browsing { await loadIfNeeded() }
        }
        .onChange(of: isPresented) { _, open in
            if !open { phase = .browsing }
        }
    }

    @ViewBuilder
    private var content: some View {
        switch phase {
        case .browsing:
            browsingView
        case .confirmingScript(let script):
            confirmScriptView(script)
        case .running(let name):
            runningView(name)
        case .result(let name, let output, let ok, let exitCode):
            resultView(name: name, output: output, ok: ok, exitCode: exitCode)
        case .saving(let snapshot):
            savingView(draftSnapshot: snapshot)
        }
    }

    // MARK: Browsing

    private var browsingView: some View {
        QuickActionsBrowsingView(
            payload: payload, isLoading: isLoading, loadError: loadError,
            canSaveDraft: !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
            onSaveDraft: { phase = .saving(draftSnapshot: draft) },
            onPickFrequent: { insertIntoDraft($0.text) },
            onPickSaved: { item in Task { await applySavedTemplate(item) } },
            onPickScript: { item in
                if item.isOutward {
                    phase = .confirmingScript(item)
                } else {
                    Task { await runScript(item, confirmed: false) }
                }
            },
            onPickContext: { appendContext($0) })
    }

    // MARK: Actions

    private func insertIntoDraft(_ text: String) {
        draft = text
        composerFocusNonce += 1
        isPresented = false
    }

    private func appendContext(_ item: QuickContextItem) {
        let block = (draft.isEmpty ? "" : draft + "\n\n") + "\(item.label):\n```\n\(item.preview)\n```\n"
        draft = block
        composerFocusNonce += 1
        isPresented = false
    }

    private func applySavedTemplate(_ item: QuickSavedItem) async {
        guard let data = await runQuick(["quick", project, "--render", item.name, "--json"]) else {
            onNotice("Could not render \"\(item.name)\".")
            return
        }
        guard let decoded = try? JSONDecoder().decode(QuickRenderResult.self, from: data) else {
            onNotice("Could not parse the rendered template.")
            return
        }
        var text = decoded.rendered
        if decoded.needsInput, let range = decoded.inputRange {
            text = quickActionsApplyInputPlaceholder(
                to: text, start: range.start, end: range.end, placeholder: "⟨fill in⟩")
        }
        insertIntoDraft(text)
    }

    private func runScript(_ item: QuickScriptItem, confirmed: Bool) async {
        phase = .running(item.name)
        var args = ["quick", project, "--run", item.id, "--json"]
        if confirmed { args.append("--yes") }
        guard let data = await runQuick(args, timeout: 130),
              let decoded = try? JSONDecoder().decode(QuickRunResult.self, from: data)
        else {
            phase = .result(name: item.name, output: "Could not run this script.", ok: false, exitCode: -1)
            return
        }
        phase = .result(name: item.name, output: decoded.result.output,
                         ok: decoded.result.error == nil && decoded.result.exitCode == 0,
                         exitCode: decoded.result.exitCode)
    }

    private func confirmScriptView(_ item: QuickScriptItem) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Run \"\(item.name)\"?").font(.headline)
            Text("This script is outward-facing (it deploys). It will run for real.")
                .font(.caption).foregroundStyle(.secondary)
            HStack {
                Button("Cancel") { phase = .browsing }
                Spacer()
                Button("Run") { Task { await runScript(item, confirmed: true) } }
                    .buttonStyle(.borderedProminent)
            }
        }
    }

    private func runningView(_ name: String) -> some View {
        HStack(spacing: 6) {
            ProgressView().controlSize(.small)
            Text("Running \(name)…").font(.caption)
        }
        .padding(.vertical, 6)
    }

    private func resultView(name: String, output: String, ok: Bool, exitCode: Int) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: ok ? "checkmark.circle.fill" : "xmark.circle.fill")
                    .foregroundStyle(ok ? StatusPalette.good : StatusPalette.bad)
                Text(ok ? "\(name) finished" : "\(name) exited \(exitCode)").font(.subheadline)
            }
            ScrollView {
                Text(output.isEmpty ? "(no output)" : output)
                    .font(.system(.caption2, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(maxHeight: 160)
            HStack {
                Button("Close") { phase = .browsing }
                Spacer()
                Button("Insert output into draft") {
                    insertOutputIntoDraft(output: output)
                }
                .disabled(output.isEmpty)
            }
        }
    }

    private func insertOutputIntoDraft(output: String) {
        let capped = String(output.prefix(4000))
        let block = (draft.isEmpty ? "" : draft + "\n\n") + "```\n\(capped)\n```\n"
        draft = block
        composerFocusNonce += 1
        isPresented = false
        phase = .browsing
    }

    private func savingView(draftSnapshot: String) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Save draft as a quick message").font(.headline)
            TextField("Name (e.g. review-diff)", text: $saveDraftName)
                .textFieldStyle(.roundedBorder)
            if !saveDraftName.isEmpty, !quickActionsIsValidSaveName(saveDraftName) {
                Text("Lowercase letters, digits, and dashes only.")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            HStack {
                Button("Cancel") { phase = .browsing; saveDraftName = "" }
                Spacer()
                Button("Save") { Task { await saveDraft(text: draftSnapshot) } }
                    .buttonStyle(.borderedProminent)
                    .disabled(!quickActionsIsValidSaveName(saveDraftName))
            }
        }
    }

    private func saveDraft(text: String) async {
        let name = saveDraftName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let path = commandemPath else { return }
        let result = await CommandemExec.capture(
            commandemPath: path, ["quick", project, "--save", name, "--json"], stdin: text)
        if result.ok {
            onNotice("Saved quick message \"\(name)\".")
            QuickActionsCache.shared.invalidate(project: project)
            payload = nil
            saveDraftName = ""
            phase = .browsing
            await loadIfNeeded()
        } else {
            onNotice("Could not save \"\(name)\".")
        }
    }

    // MARK: Data

    private func loadIfNeeded() async {
        if let cached = QuickActionsCache.shared.cached(project: project) {
            payload = cached
            return
        }
        isLoading = true
        loadError = nil
        guard let data = await runQuick(["quick", project, "--json"]) else {
            isLoading = false
            loadError = "Could not load quick actions."
            return
        }
        defer { isLoading = false }
        guard let decoded = try? JSONDecoder().decode(QuickActionsEnvelope.self, from: data) else {
            loadError = "Could not parse quick actions."
            return
        }
        payload = decoded.quick
        QuickActionsCache.shared.store(project: project, payload: decoded.quick)
    }

    /// Runs `commandem <args>` and returns stdout as Data on success, nil on
    /// a non-zero exit or missing binary. CommandemExec.capture runs the
    /// subprocess off the main thread.
    private func runQuick(_ args: [String], timeout: TimeInterval? = nil, stdin: String? = nil) async -> Data? {
        guard let commandemPath else { return nil }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args, stdin: stdin, timeout: timeout)
        guard result.ok else { return nil }
        return result.output.data(using: .utf8)
    }
}
