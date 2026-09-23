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
    var previewEntry: CommandemGate.Entry? = nil
    @State private var catalog: CommandemGate.Catalog?
    @State private var loading = true
    @State private var working = false
    @State private var showComposer = false
    @State private var confirmPreflight = false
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
                    Button("Open contract") { openContract() }
                    Button("Preflight…") { confirmPreflight = true }
                        .disabled(working || !contract.provenance.reviewed)
                }
                .buttonStyle(.bordered)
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
        NSWorkspace.shared.open(url)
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
