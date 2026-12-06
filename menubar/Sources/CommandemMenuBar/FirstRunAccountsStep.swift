import AppKit
import Observation
import SwiftUI

@MainActor
@Observable
final class FirstRunAccountsModel {
    enum Status: Equatable {
        case pending, canceled, launchFailed, signedOut, unverified
        case verified(FirstRunAccountEvidence)

        var verifiedIdentity: String? {
            if case .verified(let evidence) = self { return evidence.identity }
            return nil
        }

        var label: String {
            switch self {
            case .pending: "Sign-in pending. Finish in Terminal or your browser, then check again."
            case .canceled: "Sign-in marked canceled. You can retry."
            case .launchFailed: "Could not open native sign-in. Try again."
            case .signedOut: "Signed out."
            case .unverified: "Account identity and billing are unverified."
            case .verified(let evidence): "\(evidence.identity) · \(evidence.billing.label)"
            }
        }
    }

    let providerIDs: [String]
    private(set) var currentProvider: String?
    private(set) var profiles: [FirstRunAccountTarget] = []
    private(set) var status: [FirstRunAccountTarget: Status] = [:]
    private(set) var outstanding: FirstRunAccountTarget?
    private(set) var busy = false
    private(set) var loaded = false
    private(set) var notice: String?

    private let operations: FirstRunAccountOperations
    private let saveOutstanding: @MainActor (FirstRunAccountTarget?) -> Void
    private let saveProvider: @MainActor (String?) -> Void

    init(selectedProviderIDs: [String], installedProviderIDs: Set<String>,
         resumeProvider: String? = nil, outstanding: FirstRunAccountTarget? = nil, operations: FirstRunAccountOperations,
         saveOutstanding: @escaping @MainActor (FirstRunAccountTarget?) -> Void,
         saveProvider: @escaping @MainActor (String?) -> Void = { _ in }) {
        var seen: Set<String> = []
        let providers = selectedProviderIDs.filter {
            installedProviderIDs.contains($0) && seen.insert($0).inserted
        }
        let restored = outstanding.flatMap { target in
            providers.contains(target.provider) && FirstRunAccountTarget.validProfile(target.profile) ? target : nil
        }
        providerIDs = providers
        currentProvider = restored?.provider ?? resumeProvider.flatMap { providers.contains($0) ? $0 : nil }
            ?? providers.first
        self.outstanding = restored
        self.operations = operations
        self.saveOutstanding = saveOutstanding
        self.saveProvider = saveProvider
        if let restored { status[restored] = .pending }
    }

    func prepare() async {
        guard let provider = currentProvider, !busy, !Task.isCancelled else { return }
        busy = true
        defer { busy = false }
        notice = nil
        guard let names = await operations.list(provider), !Task.isCancelled else {
            if !Task.isCancelled { notice = "Could not load account profiles. Try again or continue." }
            return
        }
        var seen: Set<String> = []
        profiles = names.filter {
            FirstRunAccountTarget.validProfile($0) && seen.insert($0.lowercased()).inserted
        }.map { FirstRunAccountTarget(provider: provider, profile: $0) }
        loaded = true
        if let outstanding {
            if profiles.contains(outstanding) {
                await observe(outstanding)
            } else {
                status[outstanding] = .unverified
                setOutstanding(nil)
                notice = "The pending profile is no longer listed."
            }
        }
    }

    func signIn(_ target: FirstRunAccountTarget) async {
        guard !busy, outstanding == nil, profiles.contains(target), !Task.isCancelled else { return }
        busy = true
        defer { busy = false }
        await launch(target)
    }

    func addAndSignIn(_ input: String) async {
        guard let currentProvider, loaded, !busy, outstanding == nil, !Task.isCancelled else { return }
        notice = nil
        let name = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard FirstRunAccountTarget.validProfile(name) else {
            notice = "Use 1 to 48 letters, numbers, dots, underscores, or hyphens. Start with a letter or number."
            return
        }
        guard name.lowercased() != "default",
              !profiles.contains(where: { $0.profile.lowercased() == name.lowercased() }) else {
            notice = "Choose a different profile name."
            return
        }
        let target = FirstRunAccountTarget(provider: currentProvider, profile: name)
        busy = true
        defer { busy = false }
        guard await operations.add(target) else {
            notice = "Could not create the profile. Reload profiles or try a different name."
            return
        }
        profiles.append(target)
        guard !Task.isCancelled else { return }
        await launch(target)
    }

    func check(_ target: FirstRunAccountTarget) async {
        guard !busy, profiles.contains(target), !Task.isCancelled else { return }
        busy = true
        defer { busy = false }
        notice = nil
        await observe(target)
    }

    func recheckOutstanding() async {
        guard let outstanding else { return }
        if loaded { await check(outstanding) }
        else { await prepare() }
    }

    func cancelPending() {
        guard !busy, let outstanding else { return }
        status[outstanding] = .canceled
        setOutstanding(nil)
    }

    func advance() {
        guard !busy, let currentProvider,
              let index = providerIDs.firstIndex(of: currentProvider) else { return }
        if let outstanding {
            status[outstanding] = .unverified
            setOutstanding(nil)
        }
        self.currentProvider = providerIDs.dropFirst(index + 1).first
        saveProvider(self.currentProvider)
        profiles = []
        loaded = false
        notice = nil
    }

    private func launch(_ target: FirstRunAccountTarget) async {
        notice = nil
        status[target] = .pending
        setOutstanding(target)
        let opened = await operations.launch(target)
        // Cancellation can race the Terminal handoff. Keep the saved target so
        // returning to the wizard only checks its status.
        guard !Task.isCancelled, !opened else { return }
        status[target] = .launchFailed
        setOutstanding(nil)
    }

    private func observe(_ target: FirstRunAccountTarget) async {
        let result = await operations.probe(target)
        guard !Task.isCancelled else { return }
        if case .verified(let evidence) = result, evidence.target == target,
           !evidence.identity.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            status[target] = .verified(evidence)
            if outstanding == target { setOutstanding(nil) }
        } else if outstanding == target {
            // A temporarily signed-out check can race a native login in progress.
            status[target] = .pending
            if result != .signedOut { notice = "Account identity and billing are unverified for this profile." }
        } else {
            status[target] = result == .signedOut ? .signedOut : .unverified
        }
    }

    private func setOutstanding(_ target: FirstRunAccountTarget?) {
        outstanding = target
        saveOutstanding(target)
    }
}

@MainActor
struct FirstRunAccountsStep: View {
    let model: FirstRunAccountsModel
    let providerLabel: (String) -> String
    let onComplete: () -> Void
    @State private var adding = false
    @State private var name = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let provider = model.currentProvider {
                Text("Sign in to \(providerLabel(provider))").font(.headline)
                ForEach(model.profiles, id: \.self) { target in
                    profileRow(target)
                }
                if let notice = model.notice { Text(notice).foregroundStyle(.secondary) }
                if model.loaded, FirstRunAccountOperations.nativeProfileProviders.contains(provider) {
                    if adding {
                        HStack {
                            TextField("Profile name", text: $name)
                            Button("Create and sign in") {
                                let requestedName = name
                                Task {
                                    await model.addAndSignIn(requestedName)
                                    if model.notice == nil {
                                        adding = false
                                        name = ""
                                    }
                                }
                            }
                            Button("Cancel") { adding = false; name = "" }
                        }
                        .disabled(model.busy || model.outstanding != nil)
                    } else {
                        Button("Add another account") { adding = true }
                            .disabled(model.busy || model.outstanding != nil)
                    }
                } else if !model.loaded {
                    Button("Reload profiles") { Task { await model.prepare() } }
                        .disabled(model.busy)
                }
                if model.outstanding != nil {
                    if !model.loaded, let outstanding = model.outstanding {
                        Text(outstanding.profile).font(.subheadline.weight(.semibold))
                        Text(FirstRunAccountsModel.Status.pending.label).foregroundStyle(.secondary)
                    }
                    Button("Mark sign-in canceled", action: model.cancelPending)
                        .disabled(model.busy)
                }
                Button(model.outstanding == nil ? "Continue" : "Continue without verification") {
                    model.advance()
                    if model.currentProvider == nil { onComplete() }
                }.disabled(model.busy)
            } else {
                Button("Continue", action: onComplete)
            }
        }
        .task(id: model.currentProvider) { await model.prepare() }
        .onChange(of: model.currentProvider) { _, _ in adding = false; name = "" }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            Task { await model.recheckOutstanding() }
        }
    }

    private func profileRow(_ target: FirstRunAccountTarget) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(target.profile).font(.subheadline.weight(.semibold))
            if let status = model.status[target] {
                Text(status.label).foregroundStyle(.secondary)
                    .textSelection(.enabled)
            }
            HStack {
                Button("Open native sign-in") { Task { await model.signIn(target) } }
                    .disabled(model.busy || model.outstanding != nil)
                Button("Check status") { Task { await model.check(target) } }
                    .disabled(model.busy)
            }
        }
    }
}
