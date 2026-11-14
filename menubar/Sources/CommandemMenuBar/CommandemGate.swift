import AppKit
import Foundation
import SwiftUI

// Typed transport for the project-owned Gate contract. The Go CLI owns
// validation, readiness, hashing, preflight, and writes; Plan only composes a
// small draft and renders the causal vocabulary returned by that authority.
enum CommandemGate {
    struct Catalog: Decodable, Equatable {
        let schemaVersion: Int
        let project: String
        let contracts: [Entry]

        enum CodingKeys: String, CodingKey {
            case project, contracts
            case schemaVersion = "schema_version"
        }
    }

    struct Entry: Decodable, Equatable {
        let path: String
        let readiness: String?
        let contract: Contract?
        let issues: [Issue]
        let written: Bool
    }

    struct Issue: Decodable, Equatable, Identifiable {
        let path: String
        let code: String
        let message: String
        var id: String { path + "\t" + code + "\t" + message }
    }

    struct Contract: Decodable, Equatable {
        let id: String
        let revision: String
        let title: String
        let missionRef: String?
        let goal: String
        let claims: [Claim]
        let protectedInputs: [ProtectedInput]
        let failurePolicy: String
        let limitations: [String]
        let provenance: Provenance
        let preflight: Preflight?

        enum CodingKeys: String, CodingKey {
            case id, revision, title, goal, claims, limitations, provenance, preflight
            case missionRef = "mission_ref"
            case protectedInputs = "protected_inputs"
            case failurePolicy = "failure_policy"
        }
    }

    struct Claim: Decodable, Equatable, Identifiable {
        let id: String
        let statement: String
        let evidence: [Evidence]
        let checks: [Check]
    }

    struct Evidence: Decodable, Equatable, Identifiable {
        let id: String
        let kind: String
        let path: String?
        let description: String
    }

    struct Check: Decodable, Equatable, Identifiable {
        let id: String
        let kind: String
        let command: String?
        let timeoutSeconds: Int?

        enum CodingKeys: String, CodingKey {
            case id, kind, command
            case timeoutSeconds = "timeout_seconds"
        }
    }

    struct ProtectedInput: Codable, Equatable, Identifiable {
        let kind: String
        let path: String?
        let revision: String?
        let sha256: String?
        var id: String { kind + "\t" + (path ?? revision ?? sha256 ?? "") }
    }

    struct Provenance: Decodable, Equatable {
        let source: String
        let reviewed: Bool
    }

    struct Preflight: Decodable, Equatable {
        let status: String
        let finishedAt: String

        enum CodingKeys: String, CodingKey {
            case status
            case finishedAt = "finished_at"
        }
    }

    struct Draft: Encodable, Equatable {
        let title: String
        let goal: String
        let missionRef: String
        let claim: String
        let evidenceDescription: String
        let command: String
        let timeoutSeconds: Int
        let mutationPolicy: MutationPolicy
        let limitation: String
        let failurePolicy: String

        enum CodingKeys: String, CodingKey {
            case title, goal, claim, command, limitation
            case missionRef = "mission_ref"
            case evidenceDescription = "evidence_description"
            case timeoutSeconds = "timeout_seconds"
            case mutationPolicy = "mutation_policy"
            case failurePolicy = "failure_policy"
        }
    }

    struct MutationPolicy: Encodable, Equatable {
        let change: [String]
    }

    /// The exact execution route reviewed in Plan. A Loadout is resolved into
    /// concrete fields before queueing so the durable AgentRun never depends
    /// on mutable UserDefaults state after the operator closes this sheet.
    struct DispatchRoute: Equatable {
        var role = "worker"
        var agent = ""
        var model = ""
        var effort = ""
        var account = ""

        static func resolved(from loadout: WorkMode) -> DispatchRoute {
            let role = ["super", "worker", "research", "trivial"].contains(loadout.taskRoles["implement"] ?? "")
                ? loadout.taskRoles["implement"]! : "worker"
            let rawBinding = loadout.roleBindings[role] ?? ""
            let binding = rawBinding.split(separator: ";", maxSplits: 1).first.map(String.init) ?? rawBinding
            let effortParts = binding.split(separator: "@", maxSplits: 1).map(String.init)
            let routePart = effortParts.first ?? ""
            let routeParts = routePart.split(separator: "/", maxSplits: 1).map(String.init)
            let agent = routeParts.first.flatMap { $0.isEmpty ? nil : $0 } ?? loadout.agent
            let model = routeParts.count > 1 ? routeParts[1] : (agent == loadout.agent ? loadout.model : "")
            let effort = effortParts.count > 1 ? effortParts[1] : (agent == loadout.agent ? loadout.effort : "")
            let account = loadout.dispatchAccount(for: agent)
            return DispatchRoute(role: role, agent: agent,
                                 model: model == "default" ? "" : model,
                                 effort: effort == "default" ? "" : effort,
                                 account: account == "default" ? "" : account)
        }

        var arguments: [String] {
            var out = ["--role", role]
            if !agent.isEmpty { out += ["--agent", agent] }
            if !model.isEmpty { out += ["--model", model] }
            if !effort.isEmpty { out += ["--effort", effort] }
            if !account.isEmpty { out += ["--account", account] }
            return out
        }

        var summary: String {
            let provider = agent.isEmpty ? "project binding" : agent
            let modelText = model.isEmpty ? "role model" : model
            let effortText = effort.isEmpty ? "default effort" : effort + " effort"
            let accountText = account.isEmpty ? "default Profile" : account + " Profile"
            return "\(role) · \(provider) / \(modelText) · \(effortText) · \(accountText)"
        }
    }

    static func attachedEntry(_ catalog: Catalog, to mission: CommandemRoadmapBoard.Mission) -> Entry? {
        let refs = Set([mission.ref, "\(mission.project)#\(mission.index)"])
        if let exact = catalog.contracts.first(where: { entry in
            guard let contract = entry.contract else { return false }
            return contract.missionRef.map(refs.contains) == true
        }) {
            return exact
        }
        guard let missionID = mission.missionID else { return nil }
        return catalog.contracts.first { $0.contract?.id == missionID }
    }

    static func draftID(for mission: CommandemRoadmapBoard.Mission) -> String {
        mission.missionID ?? "mission-\(mission.index)"
    }

    static func dispatchArgs(for mission: CommandemRoadmapBoard.Mission,
                             contract: Contract,
                             route: DispatchRoute = DispatchRoute()) -> [String] {
        ["enqueue", "--gate", contract.id, "--gate-revision", contract.revision]
            + route.arguments + [mission.project, mission.title]
    }

    /// The Gate confirmation retains the origin captured when review opened.
    static func dispatch(commandemPath: String?, mission: CommandemRoadmapBoard.Mission,
                         contract: Contract, route: DispatchRoute,
                         privacyMode: PrivacyMode) async -> CommandemExec.Result {
        await CommandemExec.capture(commandemPath: commandemPath,
            dispatchArgs(for: mission, contract: contract, route: route),
            environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))
    }

    static func shortRevision(_ revision: String) -> String {
        let digest = revision.hasPrefix("sha256:") ? String(revision.dropFirst(7)) : revision
        return String(digest.prefix(12))
    }

    static func fetch(commandemPath: String?, project: String) async -> Catalog? {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["gate", "list", project, "--json"])
        guard let data = result.output.data(using: .utf8) else { return nil }
        return decodeJSON(Catalog.self, from: data, context: "gate list")
    }
}

struct GateComposerCard: View {
    let model: CommandemModel
    let mission: CommandemRoadmapBoard.Mission
    var dispatchPrivacyMode: PrivacyMode = .standard
    var previewEntry: CommandemGate.Entry? = nil
    @State private var catalog: CommandemGate.Catalog?
    @State private var loading = true
    @State private var working = false
    @State private var showComposer = false
    @State private var confirmPreflight = false
    @State private var showDispatchReview = false
    @State private var pendingDispatchPrivacyMode: PrivacyMode = .standard
    @State private var outcome: String?

    private var entry: CommandemGate.Entry? {
        previewEntry ?? catalog.flatMap { CommandemGate.attachedEntry($0, to: mission) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                Label("Gate", systemImage: "checkmark.shield")
                    .font(.caption).fontWeight(.semibold)
                Spacer()
                if (loading && previewEntry == nil) || working { ProgressView().controlSize(.small) }
                readinessBadge
            }
            if let contract = entry?.contract {
                Text(contract.goal).font(.caption).fixedSize(horizontal: false, vertical: true)
                ForEach(contract.claims) { claim in
                    VStack(alignment: .leading, spacing: 3) {
                        Text("CLAIM").font(.caption2).foregroundStyle(.tertiary)
                        Text(claim.statement).font(.caption)
                        if let evidence = claim.evidence.first {
                            Text("Evidence · \(evidence.description)")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                        if let check = claim.checks.first {
                            Text("Check · \(check.command ?? check.kind)")
                                .font(.caption2.monospaced()).foregroundStyle(.secondary)
                                .lineLimit(2)
                        }
                    }
                }
                if !contract.protectedInputs.isEmpty {
                    Text("Protection · \(contract.protectedInputs.count) frozen input\(contract.protectedInputs.count == 1 ? "" : "s")")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                if let limitation = contract.limitations.first {
                    Text("Limit · \(limitation)").font(.caption2).foregroundStyle(.secondary)
                }
                Text("Failure · \(contract.failurePolicy.replacingOccurrences(of: "-", with: " "))")
                    .font(.caption2).foregroundStyle(.secondary)
                if let preflight = contract.preflight {
                    Text("Preflight · \(preflight.status) · \(monitorAgo(preflight.finishedAt))")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                HStack {
                    Button("Contract") { openContract() }
                    Button("Preflight…") { confirmPreflight = true }
                        .disabled(working || !contract.provenance.reviewed)
                }
                .buttonStyle(.bordered)
                Button("Review & queue with Gate…") {
                    pendingDispatchPrivacyMode = dispatchPrivacyMode
                    showDispatchReview = true
                }
                    .buttonStyle(.borderedProminent)
                    .disabled(working || entry?.readiness != "preflighted")
                if !contract.provenance.reviewed {
                    Text("Needs review. Open the project-owned contract, review its checks and protections, then mark provenance reviewed before preflight.")
                        .font(.caption2).foregroundStyle(StatusPalette.warn)
                }
            } else if !loading || previewEntry != nil {
                Text("No evidence contract is attached. Define what must be true before dispatch.")
                    .font(.caption).foregroundStyle(.secondary)
                Button("Compose Gate…") { showComposer = true }
                    .buttonStyle(.bordered)
            }
            if let outcome {
                Text(outcome).font(.caption2).foregroundStyle(.secondary)
            }
        }
        .padding(Space.sm)
        .background(RoundedRectangle(cornerRadius: Radius.sm).fill(Color.secondary.opacity(0.07)))
        .task(id: mission.id) {
            if previewEntry == nil { await refresh() }
        }
        .sheet(isPresented: $showComposer) {
            GateDraftSheet(model: model, mission: mission) {
                showComposer = false
                Task { await refresh() }
            }
        }
        .confirmationDialog("Run this Gate's checks and save preflight evidence?",
                            isPresented: $confirmPreflight, titleVisibility: .visible) {
            Button("Run and save preflight") { Task { await preflight() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Commandem will execute the reviewed contract's red/green controls in the project and save bounded evidence only if the contract did not change.")
        }
        .sheet(isPresented: $showDispatchReview) {
            if let contract = entry?.contract {
                let privacyMode = pendingDispatchPrivacyMode
                GateDispatchReviewSheet(mission: mission, contract: contract, working: working) { route in
                    showDispatchReview = false
                    Task { await dispatch(contract, route: route, privacyMode: privacyMode) }
                }
            }
        }
    }

    @ViewBuilder private var readinessBadge: some View {
        let readiness = entry?.readiness ?? "missing"
        Text(readiness.replacingOccurrences(of: "_", with: " ").uppercased())
            .font(.caption2.monospaced()).padding(.horizontal, 6).padding(.vertical, 2)
            .background(Capsule().fill(readinessColor(readiness).opacity(0.16)))
            .foregroundStyle(readinessColor(readiness))
    }

    private func readinessColor(_ readiness: String) -> Color {
        switch readiness {
        case "preflighted": return StatusPalette.good
        case "draft", "needs_review", "stale": return StatusPalette.warn
        case "failed": return StatusPalette.bad
        default: return .secondary
        }
    }

    private func refresh() async {
        loading = true
        catalog = await CommandemGate.fetch(commandemPath: model.commandemPath, project: mission.project)
        loading = false
    }

    private func openContract() {
        guard let path = entry?.path else { return }
        let url = URL(fileURLWithPath: mission.workingDir).appendingPathComponent(path)
        // A project file named by the gate entry: through LinkOpen, so the
        // launchable prompt applies before the default application opens it.
        LinkOpen.open(url)
    }

    private func preflight() async {
        working = true
        let id = entry?.contract?.id ?? CommandemGate.draftID(for: mission)
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
            ["gate", "preflight", mission.project, "--id", id, "--apply", "--json"], timeout: 900)
        outcome = result.ok ? "Preflight evidence saved." : "Preflight failed: \(commandFailureDetail(result))"
        await refresh()
        working = false
    }

    private func dispatch(_ contract: CommandemGate.Contract,
                          route: CommandemGate.DispatchRoute, privacyMode: PrivacyMode) async {
        working = true
        defer { working = false }
        let result = await CommandemGate.dispatch(commandemPath: model.commandemPath, mission: mission,
            contract: contract, route: route, privacyMode: privacyMode)
        if result.ok {
            let revision = CommandemGate.shortRevision(contract.revision)
            outcome = "Queued with frozen Gate revision \(revision). Review the plan before execution."
            model.flash("Queued \(mission.project)#\(mission.index) with Gate \(revision)")
        } else {
            outcome = "Dispatch refused: \(commandFailureDetail(result))"
            await refresh()
        }
    }
}

struct GateDispatchReviewSheet: View {
    let mission: CommandemRoadmapBoard.Mission
    let contract: CommandemGate.Contract
    let working: Bool
    let onQueue: (CommandemGate.DispatchRoute) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var selectedLoadoutID = ""
    @State private var route = CommandemGate.DispatchRoute()

    private var checkCount: Int { contract.claims.reduce(0) { $0 + $1.checks.count } }
    private var loadouts: [WorkMode] { WorkModeStore.all() }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            HStack(alignment: .firstTextBaseline) {
                VStack(alignment: .leading, spacing: Space.xs) {
                    Text("Review gated dispatch").font(.title2).bold()
                    Text("\(mission.project)#\(mission.index) · \(mission.title)")
                        .font(.callout).foregroundStyle(.secondary).lineLimit(2)
                }
                Spacer()
                Text("READY").font(.caption2.monospaced().weight(.bold))
                    .foregroundStyle(StatusPalette.good)
                    .padding(.horizontal, 7).padding(.vertical, 3)
                    .background(Capsule().fill(StatusPalette.good.opacity(0.15)))
            }

            ScrollView {
                VStack(alignment: .leading, spacing: Space.md) {
                    reviewBlock("FROZEN REVISION") {
                        Text(contract.revision).font(.caption.monospaced())
                            .textSelection(.enabled).lineLimit(1).help(contract.revision)
                    }
                    reviewBlock("GOAL") {
                        Text(contract.goal).font(.callout)
                    }
                    reviewBlock("EXECUTION ROUTE") {
                        HStack {
                            Picker("Loadout", selection: $selectedLoadoutID) {
                                Text("Project defaults").tag("")
                                Text("Custom route").tag("__custom__")
                                ForEach(loadouts) { loadout in Text(loadout.name).tag(loadout.id) }
                            }
                            .onChange(of: selectedLoadoutID) { id in
                                if id == "__custom__" { return }
                                guard let loadout = loadouts.first(where: { $0.id == id }) else {
                                    route = CommandemGate.DispatchRoute()
                                    return
                                }
                                route = CommandemGate.DispatchRoute.resolved(from: loadout)
                            }
                            Picker("Role", selection: routeBinding(\.role)) {
                                ForEach(["worker", "super", "research", "trivial"], id: \.self) { Text($0.capitalized).tag($0) }
                            }
                            Picker("Provider", selection: routeBinding(\.agent)) {
                                Text("Role binding").tag("")
                                ForEach(["claude", "codex", "gemini", "antigravity", "goose", "local"], id: \.self) {
                                    Text($0.capitalized).tag($0)
                                }
                            }
                        }
                        HStack {
                            TextField("Role model", text: routeBinding(\.model))
                            Picker("Effort", selection: routeBinding(\.effort)) {
                                Text("Provider default").tag("")
                                ForEach(["low", "medium", "high", "xhigh", "max", "ultra"], id: \.self) {
                                    Text($0.capitalized).tag($0)
                                }
                            }
                            .labelsHidden().accessibilityLabel("Effort")
                            TextField("Default Profile", text: routeBinding(\.account))
                        }
                        Text(route.summary).font(.caption2).foregroundStyle(.secondary)
                    }
                    reviewBlock("CLAIMS · \(contract.claims.count)  /  CHECKS · \(checkCount)") {
                        ForEach(contract.claims) { claim in
                            VStack(alignment: .leading, spacing: 6) {
                                Text(claim.statement).font(.callout.weight(.semibold))
                                ForEach(claim.evidence) { evidence in
                                    Label(evidence.description, systemImage: "doc.text.magnifyingglass")
                                        .font(.caption).foregroundStyle(.secondary)
                                }
                                ForEach(claim.checks) { check in
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text("\(check.kind.uppercased()) · \(check.id)")
                                            .font(.caption2.weight(.semibold)).foregroundStyle(.tertiary)
                                        Text(check.command ?? check.kind)
                                            .font(.caption.monospaced()).textSelection(.enabled)
                                        if let timeout = check.timeoutSeconds {
                                            Text("Timeout · \(timeout)s").font(.caption2).foregroundStyle(.secondary)
                                        }
                                    }
                                }
                            }
                            .padding(Space.sm)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.sm))
                        }
                    }
                    reviewBlock("PROTECTED INPUTS · \(contract.protectedInputs.count)") {
                        if contract.protectedInputs.isEmpty {
                            Text("None declared").foregroundStyle(.secondary)
                        } else {
                            ForEach(contract.protectedInputs) { input in
                                Text("\(input.kind) · \(input.path ?? input.revision ?? input.sha256 ?? "unspecified")")
                                    .font(.caption.monospaced()).textSelection(.enabled)
                            }
                        }
                    }
                    reviewBlock("LIMITS") {
                        ForEach(contract.limitations, id: \.self) { limitation in
                            Label(limitation, systemImage: "exclamationmark.triangle")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                        Text("Failure policy · \(contract.failurePolicy.replacingOccurrences(of: "-", with: " "))")
                            .font(.caption.weight(.semibold))
                    }
                }
            }

            Label("This queues plan-only work with the revision above. Nothing executes until the runner and approval path accept it; if the Gate changed after this review, queueing is refused.",
                  systemImage: "lock.shield")
                .font(.caption).foregroundStyle(.secondary)
                .padding(Space.sm)
                .background(StatusPalette.info.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))

            HStack {
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Spacer()
                Button("Queue exact revision \(CommandemGate.shortRevision(contract.revision))") { onQueue(route) }
                    .buttonStyle(.borderedProminent).disabled(working)
            }
        }
        .padding(Space.lg)
        .frame(minWidth: 580, idealWidth: 640, minHeight: 520, idealHeight: 620)
    }

    private func reviewBlock<Content: View>(_ title: String,
                                             @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Text(title).font(.caption2.weight(.semibold)).foregroundStyle(.tertiary)
            content()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func routeBinding(_ keyPath: WritableKeyPath<CommandemGate.DispatchRoute, String>) -> Binding<String> {
        Binding(get: { route[keyPath: keyPath] }, set: { value in
            route[keyPath: keyPath] = value
            selectedLoadoutID = "__custom__"
        })
    }
}

private struct GateDraftSheet: View {
    let model: CommandemModel
    let mission: CommandemRoadmapBoard.Mission
    let onSaved: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var claim = ""
    @State private var evidence = ""
    @State private var command = ""
    @State private var limitation = ""
    @State private var working = false
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text("Compose Gate").font(.title2).bold()
            Text(mission.title).font(.headline)
            field("CLAIM", "What must be true when this finishes?", text: $claim)
            field("EVIDENCE", "What would demonstrate the claim?", text: $evidence)
            field("CHECK", "Deterministic command, for example: go test ./...", text: $command)
            field("LIMIT", "What would a passing check not prove?", text: $limitation)
            Text("The draft allows project changes, stops honestly on failure, and remains unarmed until you review its project-owned JSON and successfully preflight it.")
                .font(.caption).foregroundStyle(.secondary)
            if let error { Text(error).font(.caption).foregroundStyle(StatusPalette.bad) }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                Button("Create draft") { Task { await save() } }
                    .buttonStyle(.borderedProminent).disabled(!valid || working)
            }
        }
        .padding(20).frame(width: 520)
    }

    private func field(_ label: String, _ prompt: String, text: Binding<String>) -> some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Text(label).font(.caption2).fontWeight(.semibold).foregroundStyle(.tertiary)
            TextField(prompt, text: text).textFieldStyle(.roundedBorder)
        }
    }

    private var valid: Bool {
        [claim, evidence, command, limitation].allSatisfy { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    }

    private func save() async {
        working = true
        defer { working = false }
        let draft = CommandemGate.Draft(title: mission.title, goal: mission.title,
            missionRef: mission.ref, claim: claim, evidenceDescription: evidence,
            command: command, timeoutSeconds: 600,
            mutationPolicy: .init(change: ["**"]), limitation: limitation,
            failurePolicy: "stop-honestly")
        guard let data = try? JSONEncoder().encode(draft), let json = String(data: data, encoding: .utf8) else {
            error = "Could not encode the draft."
            return
        }
        let id = CommandemGate.draftID(for: mission)
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
            ["gate", "draft", mission.project, "--id", id, "--apply", "--json"], stdin: json)
        guard result.ok else {
            error = commandFailureDetail(result)
            return
        }
        onSaved()
    }
}
