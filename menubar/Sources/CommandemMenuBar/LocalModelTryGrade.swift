import SwiftUI

/// Zero-setup "does this model actually work" actions for one local model
/// row in Agents & Models Settings' Local models surface (owner request,
/// 2026-10-13): Try sends one ad-hoc prompt (`commandem model <name> --try
/// "<prompt>" --json`), Grade runs the deterministic battery
/// (`commandem model <name> --grade --json`). Both shell the Go CLI only --
/// no business logic here, matching "the shell owns no business logic".
/// These actions use the configured server. It may be remote or metered;
/// neither action certifies locality, price, or production tool safety.
enum LocalModelTryGrade {
    struct ActionFailure: Error { let message: String }
    /// Mirrors internal/llm.TryResult (cmd/commandem/model.go's `--try`).
    struct TryResult: Decodable, Equatable {
        let model: String
        let reply: String
        let latencySecs: Double
        var promptTokens: Int?
        var completionTokens: Int?
        var tokensPerSec: Double?

        enum CodingKeys: String, CodingKey {
            case model, reply
            case latencySecs = "latency_secs"
            case promptTokens = "prompt_tokens"
            case completionTokens = "completion_tokens"
            case tokensPerSec = "tokens_per_sec"
        }

        var caption: String {
            var parts = [String(format: "%.1fs", latencySecs)]
            if let tokensPerSec, tokensPerSec > 0 {
                parts.append(String(format: "%.1f tok/s", tokensPerSec))
            }
            return parts.joined(separator: " · ")
        }
    }

    /// Mirrors internal/llm.Grade (cmd/commandem/model.go's `--grade --json`).
    struct GradeResult: Decodable, Equatable {
        struct Item: Decodable, Equatable {
            let name: String
            var kind: String?
            let pass: Bool
            let secs: Int
        }
        let score: Int
        let total: Int
        var chatScore: Int?
        var chatTotal: Int?
        var toolScore: Int?
        var toolTotal: Int?
        var `class`: String?
        let tier: String
        var items: [Item] = []

        enum CodingKeys: String, CodingKey {
            case score, total, tier, items
            case chatScore = "chat_score"
            case chatTotal = "chat_total"
            case toolScore = "tool_score"
            case toolTotal = "tool_total"
            case `class`
        }
    }

    @MainActor static func tryModel(_ model: String, prompt: String,
                                    commandemPath: String?) async -> Result<TryResult, ActionFailure> {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
            ["model", "--try", "-", "--json", "--", model], stdin: prompt, timeout: 135)
        guard result.ok else { return .failure(.init(message: (result.stderr.isEmpty ? result.output : result.stderr).trimmingCharacters(in: .whitespacesAndNewlines))) }
        guard let data = result.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(TryResult.self, from: data)
        else { return .failure(.init(message: "Could not read the model's reply.")) }
        return .success(decoded)
    }

    @MainActor static func grade(_ model: String,
                                 commandemPath: String?) async -> Result<GradeResult, ActionFailure> {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
            ["model", "--grade", "--json", "--", model], timeout: 615)
        guard result.ok else { return .failure(.init(message: (result.stderr.isEmpty ? result.output : result.stderr).trimmingCharacters(in: .whitespacesAndNewlines))) }
        guard let data = result.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(GradeResult.self, from: data)
        else { return .failure(.init(message: "Could not read the grading result.")) }
        return .success(decoded)
    }
}

/// One model row's Try/Grade controls. Self-contained @State so a long-running
/// grade on one row never touches another row's view identity -- a short,
/// shallow row inside an already-cold Settings pane (the "a scrolled region
/// renders as a document" rule applies to hot/streaming panes, not a handful
/// of static settings rows).
struct LocalModelActionsRow: View {
    let model: String
    let commandemPath: String?
    /// Called after a successful grade so the parent can re-fetch the
    /// catalog (the grade just wrote model_grades.json; the badge/tier the
    /// parent shows should reflect it on the next refresh).
    var onGraded: (() -> Void)? = nil
    /// "Chat with it": the parent sets this model as the default Local agent
    /// and tells the user to open Chat (the same mechanism "Use globally"
    /// already uses, just also switching the AGENT -- no new window-command
    /// plumbing, matching how useModel()/setGlobalAgent() already work here).
    var onChat: (() -> Void)? = nil

    @State private var showTry = false
    @State private var prompt = ""
    @State private var trying = false
    @State private var tryResult: LocalModelTryGrade.TryResult?
    @State private var tryError = ""
    @State private var tryTask: Task<Void, Never>?

    @State private var grading = false
    @State private var gradeResult: LocalModelTryGrade.GradeResult?
    @State private var gradeError = ""
    @State private var gradeTask: Task<Void, Never>?
    @State private var showGradeDetails = false

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                Button("Try…") { showTry = true }
                    .help("Send one prompt to \(model) (configured server) and see the reply, latency, and tokens/sec.")
                    .popover(isPresented: $showTry) { tryPopover }
                Button(grading ? "Grading…" : "Grade") { runGrade() }
                    .disabled(grading)
                    .help("Run the deterministic 13-task battery against \(model)\n(uses your configured server; billing may apply)\nand cache the measured tier.")
                if grading { ProgressView().controlSize(.small) }
                if let gradeResult {
                    Button("\(gradeResult.score)/\(gradeResult.total) · \(gradeResult.tier)") {
                        showGradeDetails.toggle()
                    }
                    .font(.caption).foregroundStyle(.secondary)
                } else if !gradeError.isEmpty {
                    Text(gradeError).font(.caption).foregroundStyle(.red)
                }
                if let onChat {
                    Button("Chat with it") { onChat() }
                        .help("Make \(model) the default Local agent and close Settings -- open Chat to start talking to it.")
                }
            }
            if showGradeDetails, let gradeResult {
                VStack(alignment: .leading, spacing: 1) {
                    ForEach(Array(gradeResult.items.enumerated()), id: \.offset) { _, item in
                        HStack(spacing: 4) {
                            Image(systemName: item.pass ? "checkmark.circle.fill" : "xmark.circle")
                                .foregroundStyle(item.pass ? Color.green : Color.red)
                            Text(item.name)
                        }
                    }
                }
                .font(.caption).foregroundStyle(.secondary)
                .padding(.leading, 4)
            }
        }
        .buttonStyle(.borderless)
        .onDisappear {
            tryTask?.cancel()
            gradeTask?.cancel()
        }
    }

    private var tryPopover: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Try \(model)").font(.headline)
            TextField("Prompt", text: $prompt)
                .onSubmit { runTry() }
            Button(trying ? "Sending…" : "Send") { runTry() }
                .disabled(trying || prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            if let tryResult {
                Divider()
                // Fixed height, not maxHeight: a max-only frame must measure the
                // model's (unbounded) reply on every proposal pass -- the
                // nested-scroller wedge class NestedScrollGuardTests bans.
                ScrollView { Text(tryResult.reply).textSelection(.enabled) }
                    .frame(height: 180)
                Text(tryResult.caption).font(.caption).foregroundStyle(.secondary)
            } else if !tryError.isEmpty {
                Text(tryError).font(.caption).foregroundStyle(.red)
            }
        }
        .padding().frame(width: 320)
    }

    private func runTry() {
        let value = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty, !trying else { return }
        trying = true
        tryError = ""
        tryResult = nil
        tryTask?.cancel()
        tryTask = Task {
            let outcome = await LocalModelTryGrade.tryModel(model, prompt: value, commandemPath: commandemPath)
            guard !Task.isCancelled else { return }
            trying = false
            switch outcome {
            case .success(let result): tryResult = result
            case .failure(let error): tryError = error.message
            }
        }
    }

    private func runGrade() {
        guard !grading else { return }
        grading = true
        gradeError = ""
        gradeResult = nil
        gradeTask?.cancel()
        gradeTask = Task {
            let outcome = await LocalModelTryGrade.grade(model, commandemPath: commandemPath)
            guard !Task.isCancelled else { return }
            grading = false
            switch outcome {
            case .success(let result):
                gradeResult = result
                onGraded?()
            case .failure(let error):
                gradeError = error.message
            }
        }
    }
}
