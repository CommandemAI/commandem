import Foundation
import Observation
import SwiftUI

enum FirstRunExternalAccount: String, CaseIterable, Identifiable {
    case github, wrangler, notion, linear

    var id: String { rawValue }
    var selector: String { self == .github ? "gh" : rawValue }
    var kind: String { self == .github ? "forge" : "infra" }
    var scope: String { "\(kind).\(rawValue)" }

    var label: String {
        switch self {
        case .github: "GitHub"
        case .wrangler: "Wrangler"
        case .notion: "Notion"
        case .linear: "Linear"
        }
    }
}

struct FirstRunExternalAccountStatus: Equatable {
    enum State: Equatable {
        case ready, needsSetup, unverified

        var label: String {
            switch self {
            case .ready: "Check passed"
            case .needsSetup: "Setup needed"
            case .unverified: "Unverified"
            }
        }
    }

    let state: State
    let remediation: String?

    static let unverified = Self(state: .unverified, remediation: nil)

    static func project(_ output: String, account: FirstRunExternalAccount) -> Self {
        guard let report = try? JSONDecoder().decode(Report.self, from: Data(output.utf8)),
              report.schema_version == 1, report.inventory_scope == account.scope,
              report.items.count == 1, let item = report.items.first,
              item.id == account.scope, item.kind == account.kind,
              item.vendor == account.rawValue, item.profile == "" else { return .unverified }
        let state: State
        switch item.state {
        case "ok": state = .ready
        case "not_configured", "needs_setup", "needs_attention": state = .needsSetup
        case "unknown": state = .unverified
        default: return .unverified
        }
        return Self(state: state, remediation: item.fix)
    }

    private struct Report: Decodable {
        let schema_version: Int
        let inventory_scope: String
        let items: [Item]
    }

    private struct Item: Decodable {
        let id: String
        let kind: String
        let vendor: String
        let profile: String
        let state: String
        let fix: String?
    }
}

@MainActor
@Observable
final class FirstRunExternalAccountsModel {
    var expanded = false
    private(set) var results: [FirstRunExternalAccount: FirstRunExternalAccountStatus] = [:]
    private(set) var checking: Set<FirstRunExternalAccount> = []

    private let commandemPath: String?
    private let runner: AgentSetupController.Runner

    init(commandemPath: String?, runner: AgentSetupController.Runner? = nil) {
        self.commandemPath = commandemPath
        self.runner = runner ?? { path, args, timeout in
            let result = await CommandemExec.capture(commandemPath: path, args, timeout: timeout)
            return .init(stdout: result.output, exitCode: result.exitCode)
        }
    }

    func check(_ account: FirstRunExternalAccount) async {
        guard !checking.contains(account), !Task.isCancelled else { return }
        guard let commandemPath, commandemPath.hasPrefix("/"), !commandemPath.contains("\0") else {
            results[account] = .unverified
            return
        }
        checking.insert(account)
        defer { checking.remove(account) }
        let result = await runner(commandemPath, ["setup", "--json", "--only", account.selector], 15)
        guard !Task.isCancelled else { return }
        guard result.exitCode == 0, let output = result.stdout else {
            results[account] = .unverified
            return
        }
        results[account] = .project(output, account: account)
    }
}

@MainActor
struct FirstRunExternalAccountsStep: View {
    @Bindable var model: FirstRunExternalAccountsModel

    var body: some View {
        DisclosureGroup("External accounts (optional)", isExpanded: $model.expanded) {
            VStack(alignment: .leading, spacing: 12) {
                ForEach(FirstRunExternalAccount.allCases) { account in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            Text(account.label)
                            Button(model.checking.contains(account) ? "Checking…" : "Check status") {
                                Task { await model.check(account) }
                            }
                            .disabled(model.checking.contains(account))
                        }
                        if let result = model.results[account] {
                            Text(result.state.label).foregroundStyle(.secondary)
                            if let remediation = result.remediation {
                                Text(verbatim: remediation).textSelection(.enabled)
                            }
                        }
                    }
                }
            }
        }
    }
}
