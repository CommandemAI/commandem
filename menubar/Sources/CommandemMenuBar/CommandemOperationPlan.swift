import Combine
import Foundation

/// Thin transport state for the explicit Plan preview and Save draft actions.
/// Go owns planning, admission and persistence; this object never starts work.
@MainActor
final class CommandemOperationPlan: ObservableObject {
    struct Context: Equatable {
        let items: [OperationPlanSelection.Item]
        let commandemPath: String
        let scope: String
        // Threaded in exactly like `scope` above: the Plan board's active
        // theater filter (owner decision 5, docs/design-operation-runner.md;
        // shipped `op plan --theater`, commit 020821481) at the moment the
        // caller configured this preview. It participates in equality the
        // same way `scope` does -- so switching the board's theater filter
        // invalidates an already-fetched preview the same way switching
        // scope already does -- but, like `scope`, it is deliberately NOT
        // added to OperationPlanContract.arguments' CLI argv. The Mission
        // selection (explicit --mission refs) is this preview's one source
        // of authority; adding --theater there would additionally require
        // every explicitly selected Mission to belong to this one theater,
        // which could spuriously refuse a valid cross-theater selection the
        // user deliberately made while browsing an unfiltered board. Empty =
        // "All theaters" (no filter was active).
        let theater: String
    }

    enum Phase: Equatable { case idle, previewing, preview, saving, saved, failure, unknown }
    typealias Runner = (String, [String], TimeInterval) async -> CommandemExec.Result

    @Published private(set) var phase: Phase = .idle
    @Published private(set) var response: OperationPlanContract.Response?
    @Published private(set) var message: String?

    var isBusy: Bool { activeRequest != nil }
    var canPreview: Bool { !isBusy && context != nil }
    var isSaving: Bool { activeRequest?.kind == .save }
    var canSave: Bool {
        !isBusy && phase == .preview && response?.staged == false
            && context != nil && previewContext == context
    }

    private enum RequestKind { case preview, save }
    private struct Request { let epoch: UInt64; let kind: RequestKind }
    private let runner: Runner
    private let timeout: TimeInterval = 30
    private var context: Context?
    private var previewContext: Context?
    private var epoch: UInt64 = 0
    @Published private var activeRequest: Request?
    private var hasUnknownSave = false

    private static let unknownWarning = "A previous Save draft result is unknown. Review Operations with op ls or op show before saving again."
    private static let invalidContextMessage = "Choose valid Missions and an absolute commandem path, then preview again."

    init(runner: @escaping Runner = { path, arguments, timeout in
        await CommandemExec.capture(commandemPath: path, arguments, timeout: timeout)
    }) {
        self.runner = runner
    }

    /// Equality includes exact retained roots, titles, CLI path and UI scope.
    /// Empty scope is a valid local token; it grants no command authority.
    func configure(_ proposed: Context?) {
        let admitted: Context?
        do { admitted = try proposed.map(Self.admit) }
        catch {
            retireContext()
            context = nil
            phase = hasUnknownSave ? .unknown : .failure
            message = joinedMessage(Self.invalidContextMessage)
            return
        }
        guard admitted != context else { return }
        retireContext()
        context = admitted
        phase = hasUnknownSave ? .unknown : .idle
        message = joinedMessage(nil)
    }

    /// Dismissal invalidates response ownership. It does not cancel a possible
    /// disk mutation, and does not release the outstanding transport slot.
    func invalidate() {
        retireContext()
        context = nil
        phase = hasUnknownSave ? .unknown : .idle
        message = joinedMessage("The previous selection is no longer active. Choose the current Missions before previewing again.")
    }

    func preview() async {
        guard !isBusy, !Task.isCancelled else { return }
        guard let current = context else {
            phase = hasUnknownSave ? .unknown : .failure
            message = joinedMessage(Self.invalidContextMessage)
            return
        }
        epoch &+= 1
        let request = Request(epoch: epoch, kind: .preview)
        activeRequest = request
        previewContext = nil
        response = nil
        phase = .previewing
        message = joinedMessage(nil)
        let result = await runner(current.commandemPath,
            OperationPlanContract.arguments(items: current.items, stage: false), timeout)
        finishTransport(request)
        guard owns(request, context: current) else { return }
        guard !Task.isCancelled else {
            phase = .failure
            message = joinedMessage("Preview was interrupted. Preview again to review the current selection.")
            return
        }
        guard result.ok, result.exitCode == 0 else {
            phase = .failure
            message = joinedMessage(commandFailure("Preview", stderr: result.stderr)
                + " No Save draft was requested.")
            return
        }
        do {
            let decoded = try OperationPlanContract.decode(result.output, expectStaged: false, selected: current.items)
            response = decoded
            previewContext = current
            phase = .preview
            message = joinedMessage(nil)
        } catch {
            phase = .failure
            message = joinedMessage("The CLI preview reply is unavailable or incompatible. Update commandem, then inspect op plan --json before trying again. No Save draft was requested.")
        }
    }

    func save() async {
        guard canSave, !Task.isCancelled, let current = context else { return }
        epoch &+= 1
        let request = Request(epoch: epoch, kind: .save)
        activeRequest = request
        previewContext = nil
        phase = .saving
        message = joinedMessage(nil)
        let result = await runner(current.commandemPath,
            OperationPlanContract.arguments(items: current.items, stage: true), timeout)
        finishTransport(request)
        guard owns(request, context: current) else { return }
        guard !Task.isCancelled else {
            recordUnknownSave("Save draft was interrupted. Check op ls or op show before trying again.")
            return
        }
        guard result.ok, result.exitCode == 0 else {
            recordUnknownSave(commandFailure("Save draft", stderr: result.stderr))
            return
        }
        do {
            // A fresh plan is returned by --stage. Never present the preview's
            // operation ID as though it were the saved draft's identity.
            response = try OperationPlanContract.decode(result.output, expectStaged: true, selected: current.items)
            phase = .saved
            message = joinedMessage(nil)
        } catch {
            recordUnknownSave("The CLI reply is unavailable or incompatible. Update commandem, then use op ls or op show to check whether the draft was created.")
        }
    }

    private enum ContextFailure: Error { case invalid }

    private static func admit(_ value: Context) throws -> Context {
        guard Set(value.items).count == value.items.count,
              value.commandemPath.hasPrefix("/"), value.commandemPath.utf8.count <= 4096,
              !value.commandemPath.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }),
              value.scope.utf8.count <= 4096,
              !value.scope.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }),
              value.theater.utf8.count <= 4096,
              !value.theater.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) else {
            throw ContextFailure.invalid
        }
        let items = try OperationPlanSelection.sorted(Set(value.items))
        return Context(items: items, commandemPath: value.commandemPath, scope: value.scope, theater: value.theater)
    }

    private func retireContext() {
        if isSaving { hasUnknownSave = true }
        epoch &+= 1
        previewContext = nil
        response = nil
    }

    private func finishTransport(_ request: Request) {
        if activeRequest?.epoch == request.epoch { activeRequest = nil }
    }

    private func owns(_ request: Request, context original: Context) -> Bool {
        epoch == request.epoch && context == original
    }

    private func recordUnknownSave(_ detail: String? = nil) {
        hasUnknownSave = true
        previewContext = nil
        response = nil
        phase = .unknown
        message = joinedMessage(detail)
    }

    /// stderr is the CLI's diagnostic channel. Bound before scanning, discard
    /// display controls/bidi overrides, and never echo stdout or decode errors.
    private func commandFailure(_ action: String, stderr: String) -> String {
        let limit = 1200
        let prefix = String(decoding: stderr.utf8.prefix(limit), as: UTF8.self)
        var safe = ""
        var bytes = 0
        for scalar in prefix.unicodeScalars {
            let value: String
            if scalar == "\n" { value = "\n" }
            else if scalar == "\t" { value = " " }
            else if CharacterSet.controlCharacters.contains(scalar)
                || (0x202A...0x202E).contains(scalar.value)
                || (0x2066...0x2069).contains(scalar.value) { continue }
            else { value = String(scalar) }
            let extent = value.utf8.count
            guard bytes + extent <= limit else { break }
            safe += value
            bytes += extent
        }
        safe = safe.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !safe.isEmpty else {
            return "\(action) failed without a usable CLI diagnostic. Check the commandem path or update the CLI, then inspect op plan --json, op ls or op show before trying again."
        }
        let truncated = stderr.utf8.count > limit ? "\n[CLI diagnostic truncated.]" : ""
        return "\(action) could not be confirmed. Commandem reported:\n\(safe)\(truncated)"
    }

    private func joinedMessage(_ detail: String?) -> String? {
        let parts = [hasUnknownSave ? Self.unknownWarning : nil, detail].compactMap { $0 }
        return parts.isEmpty ? nil : parts.joined(separator: "\n")
    }
}
