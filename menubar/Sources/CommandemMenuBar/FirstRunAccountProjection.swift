import Foundation

struct FirstRunAccountTarget: Codable, Equatable, Hashable {
    let provider: String
    let profile: String

    static func validProfile(_ name: String) -> Bool {
        name.range(of: #"\A[A-Za-z0-9][A-Za-z0-9._-]{0,47}\z"#, options: .regularExpression) != nil
    }

    var loginArguments: [String] {
        ["account", "--agent", provider, "login", profile]
    }
}

struct FirstRunAccountEvidence: Equatable {
    enum Billing: String {
        case subscription
        case apiCredits = "api_credits"
        case freeTier = "free_tier"
        case local

        var label: String {
            switch self {
            case .subscription: "Subscription"
            case .apiCredits: "API credits"
            case .freeTier: "Free tier"
            case .local: "Local"
            }
        }
    }

    let target: FirstRunAccountTarget
    let identity: String
    let billing: Billing
}

enum FirstRunAccountProbeResult: Equatable {
    case verified(FirstRunAccountEvidence)
    case signedOut
    case unverified
}

@MainActor
struct FirstRunAccountOperations {
    typealias Probe = @MainActor (FirstRunAccountTarget) async -> FirstRunAccountProbeResult
    let list: @MainActor (String) async -> [String]?
    let add: @MainActor (FirstRunAccountTarget) async -> Bool
    let launch: @MainActor (FirstRunAccountTarget) async -> Bool
    let probe: Probe

    static let nativeProfileProviders: Set<String> = ["claude", "codex", "gemini", "antigravity", "grok"]

    /// The injected probe must bind a fresh vendor identity and billing kind to
    /// the requested runtime profile. It receives no raw credential material.
    static func live(commandemPath: String?, defaultSignInProviders: Set<String> = [],
                     verifiedProbe: Probe? = nil,
                     readinessRunner: AgentSetupController.Runner? = nil) -> Self {
        let path: String? = commandemPath.flatMap { path in
            path.hasPrefix("/") && !path.contains("\0") ? path : nil
        }
        return Self(
            list: { provider in
                guard let path else { return nil }
                if !nativeProfileProviders.contains(provider) {
                    return defaultSignInProviders.contains(provider) ? ["default"] : nil
                }
                guard await AgentAccountProfiles.refreshVerified(provider, commandemPath: path) else { return nil }
                return AgentAccountProfiles.accounts(for: provider).map(\.name)
            },
            add: { target in
                guard let path, nativeProfileProviders.contains(target.provider),
                      FirstRunAccountTarget.validProfile(target.profile) else { return false }
                let error = await AgentAccountProfiles.add(target.profile, provider: target.provider, commandemPath: path)
                return error == nil
            },
            launch: { target in
                guard let path, FirstRunAccountTarget.validProfile(target.profile) else { return false }
                if nativeProfileProviders.contains(target.provider) {
                    return await CommandemExec.capture(commandemPath: path, target.loginArguments, timeout: 15).ok
                }
                guard target.profile == "default", defaultSignInProviders.contains(target.provider) else { return false }
                return await CommandemExec.capture(commandemPath: path,
                    ["model", "--agent", target.provider, "--sign-in"], timeout: 15).ok
            },
            probe: verifiedProbe ?? { target in
                guard ["claude", "codex", "gemini"].contains(target.provider) else { return .unverified }
                let controller = AgentSetupController(identity: .init(
                    provider: target.provider, profile: target.profile, commandemPath: path,
                    scopeKey: "first-run-accounts", generation: 0, ownerID: ""
                ), runner: readinessRunner)
                await controller.checkProfile()
                // Setup reports describe readiness for the registry alias. A
                // successful status and billing kind do not name the vendor identity.
                return controller.snapshot.account == .signedOut ? .signedOut : .unverified
            }
        )
    }
}
