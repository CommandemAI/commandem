import Foundation
import SwiftUI

struct FirstRunSetupProgress: Codable, Equatable {
    enum Step: String, Codable {
        case agents, accounts, externalAccounts, tour, project
    }

    var step: Step = .agents
    var providers: [String] = []
    var defaultSignInProviders: Set<String> = []
    var accountProvider: String?
    var outstanding: FirstRunAccountTarget?
}

@MainActor
struct FirstRunSetupWizard: View {
    let commandemPath: String?
    let addProject: () -> Void

    @AppStorage("firstRun.setupProgress", store: TestPrefsOverride.active)
    private var encodedProgress = Data()

    private var progress: FirstRunSetupProgress {
        (try? JSONDecoder().decode(FirstRunSetupProgress.self, from: encodedProgress)) ?? .init()
    }

    var body: some View {
        let saved = progress
        switch saved.step {
        case .agents:
            FirstRunAgentSetupCard(commandemPath: commandemPath, onInstalled: openAccounts, addProject: addProject)
        case .accounts:
            card("Connect accounts") {
                FirstRunAccountsStage(progress: saved, commandemPath: commandemPath,
                    saveOutstanding: { target in updateAccounts { $0.outstanding = target } },
                    saveProvider: { provider in
                        if let provider { updateAccounts { $0.accountProvider = provider } }
                        else { openExternalAccounts() }
                    },
                    onComplete: openExternalAccounts)
                    .id(commandemPath)
            }
        case .externalAccounts:
            card("Connect external accounts") {
                FirstRunExternalAccountsStage(commandemPath: commandemPath)
                    .id(commandemPath)
                Button("Continue", action: openTour).buttonStyle(.borderedProminent)
            }
        case .tour:
            card(FirstRunTour.title) {
                FirstRunTourCard(onFinish: openProject)
            }
        case .project:
            card("Add a project") {
                Text("Add a project to start a chat.").foregroundStyle(.secondary)
                Button("Add a project", action: addProject).buttonStyle(.borderedProminent)
            }
        }
    }

    private func card<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text(title).font(.headline)
            content()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
    }

    private func openAccounts(_ installed: [AgentInstallWire.Row]) {
        guard progress.step == .agents else { return }
        let native = FirstRunAccountOperations.nativeProfileProviders
        let signIn = Set(installed.filter { $0.signInCommand != nil }.map(\.id))
        let providers = installed.map(\.id).filter { native.contains($0) || signIn.contains($0) }
        save(.init(step: providers.isEmpty ? .externalAccounts : .accounts, providers: providers,
                   defaultSignInProviders: signIn.subtracting(native), accountProvider: providers.first))
    }

    private func updateAccounts(_ update: (inout FirstRunSetupProgress) -> Void) {
        var next = progress
        guard next.step == .accounts else { return }
        update(&next)
        save(next)
    }

    private func openExternalAccounts() {
        guard progress.step == .accounts else { return }
        save(.init(step: .externalAccounts))
    }

    private func openTour() {
        guard progress.step == .externalAccounts else { return }
        save(.init(step: .tour))
    }

    /// Skip, Done, or an old saved externalAccounts step all lead to the project step.
    private func openProject() {
        guard progress.step == .externalAccounts || progress.step == .tour else { return }
        save(.init(step: .project))
    }

    private func save(_ next: FirstRunSetupProgress) {
        if let encoded = try? JSONEncoder().encode(next) { encodedProgress = encoded }
    }
}

@MainActor
private struct FirstRunAccountsStage: View {
    @State private var model: FirstRunAccountsModel
    let onComplete: () -> Void

    init(progress: FirstRunSetupProgress, commandemPath: String?,
         saveOutstanding: @escaping @MainActor (FirstRunAccountTarget?) -> Void,
         saveProvider: @escaping @MainActor (String?) -> Void, onComplete: @escaping () -> Void) {
        _model = State(initialValue: FirstRunAccountsModel(
            selectedProviderIDs: progress.providers, installedProviderIDs: Set(progress.providers),
            resumeProvider: progress.accountProvider, outstanding: progress.outstanding,
            operations: .live(commandemPath: commandemPath, defaultSignInProviders: progress.defaultSignInProviders),
            saveOutstanding: saveOutstanding, saveProvider: saveProvider))
        self.onComplete = onComplete
    }

    var body: some View {
        FirstRunAccountsStep(model: model, providerLabel: { ChatAgentPrefs.label($0) }, onComplete: onComplete)
    }
}

@MainActor
private struct FirstRunExternalAccountsStage: View {
    @State private var model: FirstRunExternalAccountsModel

    init(commandemPath: String?) {
        _model = State(initialValue: FirstRunExternalAccountsModel(commandemPath: commandemPath))
    }

    var body: some View { FirstRunExternalAccountsStep(model: model) }
}
