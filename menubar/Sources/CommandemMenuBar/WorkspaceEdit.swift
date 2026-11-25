import SwiftUI

// WorkspaceEdit: the argument building and diff logic behind editing a
// workspace from the app. Pure functions only; every write is a
// `commandem workspace ...` call, so no workspace business logic lives here.
enum WorkspaceEdit {
    /// One project's membership toggled from the sidebar context menu:
    /// a member is dropped, a non-member is added.
    static func toggleArguments(workspace: String, project: String, isMember: Bool) -> [String] {
        ["workspace", isMember ? "drop" : "add", workspace, project]
    }

    /// The member differences between the saved and edited sets, sorted.
    static func diff(old: Set<String>, new: Set<String>) -> (add: [String], drop: [String]) {
        (add: new.subtracting(old).sorted(), drop: old.subtracting(new).sorted())
    }

    /// The ordered CLI calls that turn `oldName`/`oldMembers` into
    /// `newName`/`newMembers`: rename first (later calls use the new name),
    /// then one add and one drop for the differences. Empty when nothing changed.
    static func plan(oldName: String, newName: String,
                     oldMembers: Set<String>, newMembers: Set<String>) -> [[String]] {
        let trimmed = newName.trimmingCharacters(in: .whitespaces)
        let target = trimmed.isEmpty ? oldName : trimmed
        var calls: [[String]] = []
        if target != oldName { calls.append(["workspace", "rename", oldName, target]) }
        let d = diff(old: oldMembers, new: newMembers)
        if !d.add.isEmpty { calls.append(["workspace", "add", target] + d.add) }
        if !d.drop.isEmpty { calls.append(["workspace", "drop", target] + d.drop) }
        return calls
    }

    /// Runs `plan` sequentially, stopping at the first failure.
    static func apply(commandemPath: String?, calls: [[String]]) async -> Bool {
        for call in calls {
            let r = await CommandemExec.capture(commandemPath: commandemPath, call)
            if !r.ok { return false }
        }
        return true
    }
}

/// Shared, observable copy of the workspace listing so the sidebar context menu
/// (NSMenu-hosted, where a `.task` load is unreliable) can render membership
/// checkmarks. The window-hosted switcher button refreshes it.
@MainActor final class WorkspaceDirectory: ObservableObject {
    static let shared = WorkspaceDirectory()
    @Published var items: [WorkspaceInfo] = []
    @Published var active: String = ""

    func refresh(commandemPath: String?) async {
        let (i, a) = await WorkspaceStore.list(commandemPath: commandemPath)
        items = i
        active = a
    }
}

/// The "Workspaces" submenu in a project's right-click menu: every workspace,
/// checkmarked where the project is a member; a click toggles membership.
struct ProjectWorkspacesMenu: View {
    let model: CommandemModel
    let project: String
    @ObservedObject private var directory = WorkspaceDirectory.shared

    var body: some View {
        Menu("Workspaces") {
            if directory.items.isEmpty { Text("No workspaces yet") }
            ForEach(directory.items) { w in
                let member = (w.projects ?? []).contains(project)
                Button {
                    toggle(w, isMember: member)
                } label: {
                    if member { menuCheck(w.name, selected: true) } else { Text(w.name) }
                }
            }
        }
    }

    private func toggle(_ w: WorkspaceInfo, isMember: Bool) {
        Self.toggle(model: model, project: project, workspace: w, isMember: isMember)
    }

    /// Shared with the deferred sidebar row menu (SidebarRowMenu).
    static func toggle(model: CommandemModel, project: String, workspace w: WorkspaceInfo, isMember: Bool) {
        let path = model.commandemPath
        let args = WorkspaceEdit.toggleArguments(workspace: w.name, project: project, isMember: isMember)
        Task { @MainActor in
            let r = await CommandemExec.capture(commandemPath: path, args)
            model.flash(r.ok ? (isMember ? "Removed \(project) from \(w.name)" : "Added \(project) to \(w.name)")
                             : "Couldn't update \(w.name). Try again.")
            await WorkspaceDirectory.shared.refresh(commandemPath: path)
        }
    }
}

/// The edit form: rename plus a member checklist pre-checked with the current
/// members. Pure view over values so a snapshot can render it without a CLI.
struct EditWorkspaceForm: View {
    let original: WorkspaceInfo
    let allProjects: [String]
    var onApply: (_ newName: String, _ members: Set<String>) -> Void
    var onCancel: () -> Void
    @State private var name: String
    @State private var picked: Set<String>

    init(original: WorkspaceInfo, allProjects: [String],
         onApply: @escaping (String, Set<String>) -> Void, onCancel: @escaping () -> Void) {
        self.original = original
        self.allProjects = allProjects
        self.onApply = onApply
        self.onCancel = onCancel
        _name = State(initialValue: original.name)
        _picked = State(initialValue: Set(original.projects ?? []))
    }

    private var trimmed: String { name.trimmingCharacters(in: .whitespaces) }
    private var hasDynamicMembers: Bool { !(original.smartgroup ?? "").isEmpty }
    private var canApply: Bool { !trimmed.isEmpty && (!picked.isEmpty || hasDynamicMembers) }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Edit workspace").font(.headline)
            TextField("Name", text: $name).textFieldStyle(.roundedBorder)
            Text("Projects").font(.caption).foregroundStyle(.secondary)
            ScrollView {
                VStack(alignment: .leading, spacing: 4) {
                    ForEach(allProjects, id: \.self) { p in
                        Toggle(isOn: Binding(
                            get: { picked.contains(p) },
                            set: { if $0 { picked.insert(p) } else { picked.remove(p) } })) {
                            Text(p)
                        }
                    }
                }
            }.frame(maxHeight: 240)  // bounded-scroller: one Toggle per project name (~dozens), own edit-sheet host, no streaming churn
            HStack {
                Spacer()
                Button("Cancel", action: onCancel)
                Button("Apply") { onApply(trimmed, picked) }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!canApply)
            }
        }
        .padding(16)
        .frame(width: 340)
    }
}

/// Sheet wrapper: builds the plan, runs it through the CLI, then reloads.
struct EditWorkspaceSheet: View {
    let model: CommandemModel
    let original: WorkspaceInfo
    var onDone: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var busy = false

    var body: some View {
        EditWorkspaceForm(original: original,
                          allProjects: Array(Set(model.projects.map { $0.name }).union(original.projects ?? [])).sorted(),
                          onApply: { newName, members in
            guard !busy else { return }
            busy = true
            let calls = WorkspaceEdit.plan(oldName: original.name, newName: newName,
                                           oldMembers: Set(original.projects ?? []), newMembers: members)
            let path = model.commandemPath
            Task { @MainActor in
                let ok = await WorkspaceEdit.apply(commandemPath: path, calls: calls)
                model.flash(ok ? "Updated workspace \(newName)" : "Couldn't update workspace. Try again.")
                busy = false
                onDone()
                dismiss()
            }
        }, onCancel: { dismiss() })
        .disabled(busy)
    }
}
