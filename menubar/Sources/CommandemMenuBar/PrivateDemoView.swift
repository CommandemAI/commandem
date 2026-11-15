import SwiftUI

/// A supported product path, not a snapshot fixture. Go owns the real private
/// registry and queued plans; this view exposes creation and staging only.
@MainActor
final class PrivateDemoViewStore: ObservableObject {
    let config: PrivateDemoConfiguration
    let model: CommandemModel
    @Published private(set) var runs: [CommandemAgentRuns.Run] = []
    @Published private(set) var error = ""
    @Published private(set) var busy = false
    @Published private(set) var projects: [CommandemProject] = []
    @Published private(set) var notice = ""
    private let capture: ([String]) async -> CommandemExec.Result

    init(config: PrivateDemoConfiguration,
         capture: (([String]) async -> CommandemExec.Result)? = nil) {
        self.config = config
        model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                               synchronizeManifestPreferences: false)
        model.commandemPath = config.cli.path
        self.capture = capture ?? { args in
            await CommandemExec.capture(commandemPath: config.cli.path, args, timeout: 5,
                environment: CommandemDispatchPrivacy.environment(privacyMode: .standard))
        }
    }

    struct Status: Decodable {
        let schema_version: Int
        let private_demo: Bool
        let scope: String
        let runner_stopped: Bool
        let projects: [CommandemProject]
        let runs: [CommandemAgentRuns.Run]

        // Go's non-pointer time.Time fields encode the canonical zero date.
        // Any other nonempty timestamp is outside queued-only scope.
        //
        // Deliberately an EXACT literal match, not the looser
        // `!GoTime.hasRealYear(...)` guard other render paths use
        // (ISODateCache.swift): this is a strict wire-shape validator for
        // the private/demo admission boundary, not a display fallback --
        // testQueuedGoZeroTimestampWireAdmitsOnlyUnstartedRuns pins that an
        // offset-equivalent-but-differently-formatted zero
        // ("0001-01-01T00:00:00+00:00") or any other non-canonical string
        // must be REFUSED, not admitted as "close enough to unstarted".
        private static func isUnstarted(_ value: String?) -> Bool {
            value == nil || value == "" || value == "0001-01-01T00:00:00Z"
        }

        static func admitted(_ data: Data) throws -> Self {
            let value = try JSONDecoder().decode(Self.self, from: data)
            guard value.schema_version == 1, value.private_demo,
                  value.scope == "private_registry_and_queued_plans", value.runner_stopped,
                  Set(value.projects.map(\.name)).count == value.projects.count,
                  Set(value.runs.map(\.runID)).count == value.runs.count,
                  value.runs.allSatisfy({ run in
                      run.phase == "queued" && run.mode == "plan" && (run.pid ?? 0) == 0
                          && (run.account ?? "").isEmpty && (run.plan ?? "").isEmpty
                          && (run.live ?? "").isEmpty && isUnstarted(run.startedAt)
                          && isUnstarted(run.endedAt) && (run.err ?? "").isEmpty
                          && value.projects.contains(where: { $0.name == run.project })
                  }) else {
                throw PrivateDemoConfiguration.Refusal(reason: "CLI response is outside private creation and plan scope")
            }
            return value
        }
    }

    func refresh() async {
        guard !busy else { return }
        busy = true
        defer { busy = false }
        await readStatus()
    }

    private func readStatus() async {
        let result = await capture(["status", "--json"])
        guard result.ok else {
            error = "Private status refused (exit \(result.exitCode))."
            return
        }
        do {
            let status = try Status.admitted(Data(result.output.utf8))
            projects = status.projects
            runs = status.runs
            model.projects = status.projects
            error = ""
        } catch {
            self.error = "Private status refused: invalid scope or state."
        }
    }

    func enqueue(target: String, task: String) async {
        guard !busy else { return }
        notice = ""
        let task = task.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !task.isEmpty else { error = "Enter a task to queue."; return }
        let args: [String]
        let expected: Set<String>
        if target == "all:private", !projects.isEmpty {
            args = ["enqueue", "--mode", "plan", "--all", task]
            expected = Set(projects.map(\.name))
        } else if target.hasPrefix("project:"), projects.contains(where: { "project:" + $0.name == target }) {
            args = ["enqueue", "--mode", "plan", String(target.dropFirst(8)), task]
            expected = [String(target.dropFirst(8))]
        } else if target.hasPrefix("group:"), projects.contains(where: { "group:" + ($0.group ?? "") == target && !($0.group ?? "").isEmpty }) {
            args = ["enqueue", "--mode", "plan", "--group", String(target.dropFirst(6)), task]
            expected = Set(projects.filter { $0.group == String(target.dropFirst(6)) }.map(\.name))
        } else { error = "Choose a registered project or group."; return }
        busy = true
        let previousIDs = Set(runs.map(\.runID))
        defer { busy = false }
        let result = await capture(args)
        guard result.ok else { error = "Queue refused (exit \(result.exitCode))."; return }
        await readStatus()
        guard error.isEmpty else { return }
        let added = runs.filter { !previousIDs.contains($0.runID) }
        guard added.count == expected.count, Set(added.map(\.project)) == expected,
              added.allSatisfy({ $0.task == task }) else {
            error = "Queue write could not be confirmed. Refresh before continuing."
            return
        }
        notice = "Task queued in plan mode. The runner remains stopped."
    }
}

@MainActor
struct PrivateDemoView: View {
    @ObservedObject var store: PrivateDemoViewStore
    @State private var showGuided = false
    @State private var target = ""
    @State private var taskText = ""

    private var groups: [String] {
        Array(Set(store.projects.compactMap(\.group).filter { !$0.isEmpty })).sorted()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack {
                Image(systemName: "square.grid.2x2.fill").font(.title).foregroundStyle(.blue)
                VStack(alignment: .leading, spacing: 4) {
                    CommandemWordmark().font(.title.weight(.bold))
                    Text("Private creation and plan mode").foregroundStyle(.secondary)
                }
                Spacer()
                Button { showGuided = true } label: { Label("New project", systemImage: "wand.and.stars") }
                    .accessibilityIdentifier("private-demo.new-project")
                    .buttonStyle(.borderedProminent)
            }
            Text("Create workspaces and stage real tasks. Runner stopped; chat and execution are unavailable.")
                .font(.callout).foregroundStyle(.secondary)
            Divider()
            HStack(alignment: .top, spacing: 24) {
                VStack(alignment: .leading, spacing: 12) {
                    Text("Projects · \(store.projects.count)").font(.headline)
                    if store.projects.isEmpty { Text("Start with a new workspace.").foregroundStyle(.secondary) }
                    ScrollView {
                        VStack(alignment: .leading, spacing: 12) {
                            ForEach(store.projects, id: \.name) { project in
                                ProjectRow(name: project.name, detail: "Registered workspace", dotColor: .secondary,
                                           statusText: "registered", group: project.group)
                                    .padding(12).frame(maxWidth: .infinity, alignment: .leading)
                                    .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
                            }
                        }
                    }
                }.frame(width: 300)
                Divider()
                VStack(alignment: .leading, spacing: 12) {
                    Text(ProductWorkspace.commandCenter.title).font(.headline)
                    Picker("Queue for", selection: $target) {
                        Text("Choose scope").tag("")
                        if !store.projects.isEmpty { Text("All private projects").tag("all:private") }
                        ForEach(groups, id: \.self) { Text("Group: \($0)").tag("group:" + $0) }
                        ForEach(store.projects, id: \.name) { Text($0.name).tag("project:" + $0.name) }
                    }.accessibilityIdentifier("private-demo.queue-target")
                    HStack {
                        TextField("Task to stage", text: $taskText, axis: .vertical)
                            .textFieldStyle(.roundedBorder).lineLimit(1...3)
                            .accessibilityIdentifier("private-demo.queue-task")
                        Button("Queue plan") {
                            Task { await store.enqueue(target: target, task: taskText) }
                        }.disabled(store.busy || target.isEmpty || taskText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                            .accessibilityIdentifier("private-demo.queue-submit")
                    }
                    if !store.error.isEmpty { Text(store.error).foregroundStyle(.red) }
                    if !store.notice.isEmpty { Text(store.notice).foregroundStyle(.secondary) }
                    HStack {
                        Text("Queued plans · \(store.runs.count)").font(.headline)
                        Spacer()
                        Button("Refresh") { Task { await store.refresh() } }.disabled(store.busy)
                    }
                    ScrollView {
                        VStack(alignment: .leading, spacing: 12) {
                            ForEach(store.runs) { run in
                                ProjectRow(name: run.project, detail: run.task, dotColor: .blue, statusText: "queued plan")
                                    .padding(12).frame(maxWidth: .infinity, alignment: .leading)
                                    .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
                            }
                        }
                    }
                }
            }
        }
        .padding(24).frame(minWidth: 900, minHeight: 600)
        .sheet(isPresented: $showGuided, onDismiss: { Task { await store.refresh() } }) {
            GuidedNewView(model: store.model, privateDemoParentDirectory: store.config.workspaces.path)
        }
        .task {
            while !Task.isCancelled {
                await store.refresh()
                do { try await Task.sleep(nanoseconds: 3_000_000_000) } catch { break }
            }
        }
    }
}
