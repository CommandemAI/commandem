import SwiftUI
import AppKit

// Picture generation for an agent profile. The Go verbs own the provider
// setting, the plan, the cost estimate and the call (`profile image-provider`,
// `profile generate`); this file decodes their output and renders the sheet.
// Nothing here calls a provider, holds a key or runs on the main thread: the
// verb runs through the injected runner (off the main actor) and the preview
// image is read off the main actor.

/// The image provider setting as `profile image-provider --json` reports it.
struct AgentImageProviderSetting: Decodable, Equatable {
    struct Plan: Decodable, Equatable {
        var provider: String
        var model: String?
        var size: String
        var estimated_cost_usd: Double
        var price_source: String
    }
    var provider: String
    var model: String?
    var credential_ref: String?
    var command: String?
    var ready: Bool
    var reason: String?
    var plan: Plan?

    static let providers = ["none", "gemini", "openai", "local"]

    static func label(_ provider: String) -> String {
        switch provider {
        case "gemini": return "Gemini"
        case "openai": return "OpenAI"
        case "local": return "Local command"
        default: return "None"
        }
    }

    /// "about $0.02" for a priced provider, "no provider charge" for a local one.
    static func costText(_ usd: Double) -> String {
        usd <= 0 ? "no provider charge" : String(format: "about $%.3f", usd)
    }

    /// The one line shown before anything runs.
    var summaryLine: String? {
        guard let p = plan else { return nil }
        let model = (p.model ?? "").isEmpty ? "" : " (\(p.model!))"
        return "\(Self.label(p.provider))\(model), \(p.size), \(Self.costText(p.estimated_cost_usd)) per picture."
    }
}

enum AgentPictureGenerator {
    static let creditsNote = "Generating a picture spends credits at the provider you choose. Nothing runs until you press Generate."
    static let noProviderNote = "No picture provider is set. Choose one under Picture provider in the Agents card, then try again."
}

/// What the sheet shows. Pure state so a test or snapshot can set each one.
enum AgentPicturePhase: Equatable {
    case loading
    case noProvider(String)
    case ready(String)
    case running
    case preview
    case failed(String)
}

@MainActor
final class AgentPictureGeneratorModel: ObservableObject {
    @Published var prompt = ""
    @Published private(set) var phase: AgentPicturePhase = .loading
    @Published private(set) var previewImage: NSImage?

    let agentID: String
    private let run: SquadronCLIRunner
    private let previous: AgentProfileRow.Picture
    private var generatedPath: String?
    private var fixed = false

    init(agentID: String, previous: AgentProfileRow.Picture, run: @escaping SquadronCLIRunner) {
        self.agentID = agentID
        self.previous = previous
        self.run = run
    }

    /// Snapshot harness only.
    func preloadForSnapshot(phase: AgentPicturePhase, prompt: String, image: NSImage? = nil) {
        fixed = true
        self.phase = phase
        self.prompt = prompt
        previewImage = image
    }

    /// Reads the provider setting and the plan; shows the refusal's own words
    /// when there is no usable provider.
    func loadPlan() async {
        if fixed { return }
        let r = await run(["profile", "image-provider", "--json"])
        struct Envelope: Decodable { var image_provider: AgentImageProviderSetting }
        guard r.ok, let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) else {
            phase = .failed(Self.message(r))
            return
        }
        let s = e.image_provider
        if s.ready, let line = s.summaryLine {
            phase = .ready(line)
        } else {
            phase = .noProvider(s.reason ?? AgentPictureGenerator.noProviderNote)
        }
    }

    var canGenerate: Bool {
        if case .ready = phase, !prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return true }
        if case .failed = phase, !prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return true }
        if case .preview = phase, !prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return true }
        return false
    }

    /// Runs the verb off the main actor. The verb saves the image and sets the
    /// profile picture; Discard puts the previous picture back.
    func generate() async {
        let text = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
        guard canGenerate else { return }
        phase = .running
        let r = await run(["profile", "generate", agentID, "--prompt", text, "--json"])
        struct Envelope: Decodable {
            struct G: Decodable { var path: String }
            var generation: G
        }
        guard r.ok, let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) else {
            phase = .failed(Self.message(r))
            return
        }
        generatedPath = e.generation.path
        let path = e.generation.path
        previewImage = await Task.detached(priority: .userInitiated) { NSImage(contentsOfFile: path) }.value
        phase = .preview
    }

    /// The picture was already set by the verb; keep it.
    func use() { generatedPath = nil }

    /// Put the previous picture back. Returns true when the verb accepted it.
    @discardableResult
    func discard() async -> Bool {
        guard generatedPath != nil else { return true }
        let spec: String
        if previous.kind == "image", let p = previous.path, !p.isEmpty { spec = p }
        else if let s = previous.seed, !s.isEmpty { spec = "robot:\(s)" }
        else { spec = "robot" }
        let r = await run(["profile", "set-picture", agentID, spec, "--json"])
        if r.ok { generatedPath = nil }
        return r.ok
    }

    private static func message(_ r: CommandemExec.Result) -> String {
        let t = r.combined.trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? "commandem exited with code \(r.exitCode)." : String(t.prefix(600))
    }
}

/// The sheet: prompt, provider and cost before running, a preview, Use / Discard.
struct AgentPictureSheet: View {
    @ObservedObject var model: AgentPictureGeneratorModel
    let agentName: String
    let onClose: (_ changed: Bool) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Picture for \(agentName)").font(.headline)
            TextField("Describe the picture (a friendly lighthouse keeper robot)", text: $model.prompt, axis: .vertical)
                .lineLimit(3...5)
                .textFieldStyle(.roundedBorder)
                .accessibilityIdentifier("picture.prompt")
            switch model.phase {
            case .loading:
                ProgressView().controlSize(.small)
            case .noProvider(let reason):
                BotsNote(text: reason, bad: true)
                BotsNote(text: AgentPictureGenerator.noProviderNote)
            case .ready(let line):
                BotsNote(text: line)
                BotsNote(text: AgentPictureGenerator.creditsNote)
            case .running:
                HStack(spacing: Space.sm) {
                    ProgressView().controlSize(.small)
                    Text("Generating. This can take a minute.").font(.caption).foregroundStyle(.secondary)
                }
            case .preview:
                if let img = model.previewImage {
                    Image(nsImage: img).resizable().interpolation(.high)
                        .frame(width: 160, height: 160)
                        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .accessibilityLabel("Generated picture preview")
                        .accessibilityIdentifier("picture.preview")
                }
                BotsNote(text: "Use keeps it as the picture. Discard puts the old picture back. Generate again spends credits again.")
            case .failed(let message):
                BotsNote(text: message, bad: true)
            }
            HStack {
                Button("Close") { Task { await closeAndRestore() } }
                    .keyboardShortcut(.cancelAction)
                Spacer()
                if case .preview = model.phase {
                    Button("Discard") { Task { await closeAndRestore() } }
                        .accessibilityIdentifier("picture.discard")
                    Button("Use") { model.use(); onClose(true) }
                        .keyboardShortcut(.defaultAction)
                        .accessibilityIdentifier("picture.use")
                }
                Button(previewing ? "Generate again" : "Generate") { Task { await model.generate() } }
                    .disabled(!model.canGenerate)
                    .accessibilityIdentifier("picture.generate")
            }
        }
        .padding(Space.md)
        .frame(width: 440)
        .task { await model.loadPlan() }
    }

    private var previewing: Bool { if case .preview = model.phase { return true } else { return false } }

    /// Closing without Use puts the old picture back.
    private func closeAndRestore() async {
        await model.discard()
        onClose(false)
    }
}

extension AgentPictureGeneratorModel: Identifiable {
    nonisolated var id: String { agentID }
}
