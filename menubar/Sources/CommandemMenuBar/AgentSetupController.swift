import Foundation
import Observation

/// Explicit, read-only checks for one immutable selected target. Constructing
/// or displaying this controller starts no work and proves no authentication.
@Observable
@MainActor
final class AgentSetupController {
    struct Result: Sendable {
        let stdout: String?
        let exitCode: Int32?
    }

    typealias Runner = @MainActor (String, [String], TimeInterval) async -> Result

    let identity: AgentSetupIdentity
    private(set) var snapshot: AgentSetupObservation.Snapshot
    private(set) var dependenciesCLI: AgentSetupObservation.CLIAvailability = .unknown
    // Latest explicit observation, separate from the older raw dependency row.
    // Both event orders reproduced contradictory UI state in the R3 baseline.
    private(set) var cliAvailability: AgentSetupObservation.CLIAvailability = .unknown
    private(set) var busy = false
    private(set) var errorMessage: String?
    private(set) var catalogNotice: String?

    @ObservationIgnored private let runner: Runner
    @ObservationIgnored private var pending: Task<Result, Never>?
    @ObservationIgnored private var revision: UInt64 = 0
    @ObservationIgnored private var invalidated = false

    static let unavailableMessage = "Could not complete this check. Check availability and try again."

    init(identity: AgentSetupIdentity, runner: Runner? = nil) {
        self.identity = identity
        self.snapshot = .init(provider: identity.provider, profile: identity.profile)
        self.runner = runner ?? Self.capture
    }

    func checkProfile() async { await check(.profile) }
    func checkDependencies() async { await check(.dependencies) }
    func checkCatalog() async { await check(.catalog) }

    /// Sticky: this presentation is retired. A later presentation owns a new
    /// controller; a runner ignoring cancellation still cannot publish here.
    func invalidate() {
        guard !invalidated else { return }
        invalidated = true
        revision &+= 1
        pending?.cancel()
        pending = nil
        busy = false
    }

    private enum Check { case profile, dependencies, catalog }

    private func check(_ kind: Check) async {
        guard !invalidated, !busy, !Task.isCancelled else { return }
        guard Self.validTarget(identity, for: kind),
              let path = identity.commandemPath, path.hasPrefix("/"),
              !path.contains("\0") else {
            unavailable(kind)
            return
        }
        // The setup identity names the profile whose catalogue this check owns.
        let catalogAccount = identity.profile.isEmpty ? "default" : identity.profile
        let arguments: [String]
        switch kind {
        case .profile:
            // --json reports readiness without --check's expected exit 1.
            arguments = ["setup", "--json", "--only", "agent.\(identity.provider).\(identity.profile)"]
        case .dependencies:
            arguments = ["doctor", "--deps", "--json"]
        case .catalog:
            arguments = ["model", "--agent", "antigravity", "--json"] + (catalogAccount == "default" ? [] : ["--account", catalogAccount])
        }
        let catalogTicket: UInt64?
        if case .catalog = kind { catalogTicket = ChatProviderModels.beginAntigravityCatalogObservation(account: catalogAccount) }
        else { catalogTicket = nil }
        busy = true
        errorMessage = nil
        revision &+= 1
        let ticket = revision
        // The Go-owned Antigravity catalog has a 30-second native timeout.
        let timeout: TimeInterval
        switch kind { case .catalog: timeout = 35; default: timeout = 15 }
        let task = Task { await runner(path, arguments, timeout) }
        pending = task
        let result = await withTaskCancellationHandler(operation: {
            await task.value
        }, onCancel: {
            task.cancel()
        })
        guard !invalidated, ticket == revision else { return }
        pending = nil
        busy = false
        guard !Task.isCancelled else { return }
        if let catalogTicket,
           !ChatProviderModels.isCurrentAntigravityCatalogObservation(catalogTicket, account: catalogAccount) { return }
        guard result.exitCode == 0, let output = result.stdout else {
            if case .catalog = kind { ChatProviderModels.markAntigravityCatalogUnavailable(ticket: catalogTicket, account: catalogAccount) }
            unavailable(kind)
            return
        }
        switch kind {
        case .profile:
            snapshot = AgentSetupObservation.setup(output, provider: identity.provider, profile: identity.profile)
            cliAvailability = snapshot.cli
            if snapshot.account == .unavailable { errorMessage = Self.unavailableMessage }
        case .dependencies:
            dependenciesCLI = AgentSetupObservation.dependencies(output, provider: identity.provider)
            cliAvailability = dependenciesCLI
            if dependenciesCLI == .missing, snapshot.account == .checkPassed {
                // A newer executable-absence result retires current account
                // success. It cannot establish that the Profile is signed out.
                snapshot = .init(provider: identity.provider, profile: identity.profile,
                    account: .notChecked, catalog: snapshot.catalog,
                    reason: "account_check_retired_cli_missing")
            }
            // Unknown is absence of proof, never a claim of a missing CLI.
            if dependenciesCLI == .unknown { errorMessage = Self.unavailableMessage }
        case .catalog:
            // This guard is deliberately after the presentation revision and
            // cancellation checks above: retired setup cannot publish globally.
            guard let catalogTicket, ChatProviderModels.acceptAntigravityCatalog(Data(output.utf8), ticket: catalogTicket, account: catalogAccount) else {
                unavailable(kind)
                return
            }
            let catalog = ChatProviderModels.antigravityCatalog
            switch catalog.state(for: catalogAccount) {
            case .available:
                snapshot.catalog = .available
                catalogNotice = "\(catalog.models(for: catalogAccount).count) Antigravity models are available in the model picker."
            case .empty:
                snapshot.catalog = .unavailable
                catalogNotice = "Antigravity returned an empty model catalog. Keep the provider default or check again."
            case .unrecognized:
                snapshot.catalog = .unavailable
                catalogNotice = "Antigravity returned catalog text, but its model IDs could not be verified. Keep the provider default or enter a model ID explicitly."
            case .notChecked, .unavailable:
                unavailable(kind)
            }
            // A catalog response is not an account-status report. It never
            // changes snapshot.account to signed-in, signed-out or failed.
        }
    }

    private func unavailable(_ kind: Check) {
        errorMessage = Self.unavailableMessage
        switch kind {
        case .profile:
            cliAvailability = .unknown
            snapshot = AgentSetupObservation.unavailable(provider: identity.provider, profile: identity.profile)
        case .dependencies:
            cliAvailability = .unknown
            dependenciesCLI = .unknown
        case .catalog:
            snapshot.catalog = .unavailable
            catalogNotice = "The Antigravity catalog check could not complete. This does not establish an authentication failure."
        }
    }

    private static func validTarget(_ identity: AgentSetupIdentity, for kind: Check) -> Bool {
        let providers: Set<String>
        switch kind {
        case .profile: providers = ["claude", "codex", "gemini"]
        case .dependencies: providers = ["claude", "codex", "gemini", "antigravity"]
        case .catalog: providers = ["antigravity"]
        }
        guard providers.contains(identity.provider) else { return false }
        // Same ASCII vocabulary and 48-byte bound as Go account registration.
        let bytes = Array(identity.profile.utf8)
        guard (1...48).contains(bytes.count), let first = bytes.first else { return false }
        func alphanumeric(_ byte: UInt8) -> Bool {
            (48...57).contains(byte) || (65...90).contains(byte) || (97...122).contains(byte)
        }
        guard alphanumeric(first), bytes.allSatisfy({ alphanumeric($0) || $0 == 95 || $0 == 46 || $0 == 45 }) else { return false }
        // A named catalogue check needs a profile the registry still lists.
        // Until the first successful account read the Go verb is the authority;
        // after it, a forgotten or unknown name is refused before any subprocess.
        if case .catalog = kind, identity.profile != "default", AgentAccountProfiles.isLoaded("antigravity") {
            return AgentAccountProfiles.accounts(for: "antigravity").contains { $0.name == identity.profile }
        }
        return true
    }

    private static func capture(_ path: String, _ arguments: [String], _ timeout: TimeInterval) async -> Result {
        let result = await CommandemExec.capture(commandemPath: path, arguments, timeout: timeout)
        // Raw stderr/provider diagnostics never enter this presentation model.
        return Result(stdout: result.output, exitCode: result.exitCode)
    }
}
