import SwiftUI

// WorkspaceSwitcher: the in-app control for purpose-scoped workspaces. It shells
// the Go core (`commandem workspace ls --json` to read, `workspace use` to
// switch) exactly like ManageGroups -- no business logic Swift-side. Switching
// persists the active workspace; the already-scoped `commandem stream`
// (snapshot.Fetch filters to the active workspace) re-renders the sidebar/status
// on the next tick, so the app follows the CLI/env with no extra wiring.

struct WorkspaceInfo: Decodable, Identifiable, Hashable {
    let name: String
    let projects: [String]?
    let smartgroup: String?
    var id: String { name }
    var count: Int { projects?.count ?? 0 }
}

private struct WorkspaceList: Decodable {
    let workspaces: [WorkspaceInfo]?
    let active: String?
}

enum WorkspaceStore {
    /// Reads the workspaces + the active name (nil path or a decode failure
    /// yields an empty list, not a crash -- degrade, don't blank the menu).
    static func list(commandemPath: String?) async -> (items: [WorkspaceInfo], active: String) {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["workspace", "ls", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let parsed = try? JSONDecoder().decode(WorkspaceList.self, from: data) else {
            return ([], "")
        }
        return (parsed.workspaces ?? [], parsed.active ?? "")
    }
}

// WorkspaceMenuContent is the submenu body: "All projects" (clear) + one entry
// per workspace (checkmarked when active) + a create action. Drop it inside a
// `Menu("Workspace") { ... }` in the menu bar or a toolbar.
struct WorkspaceMenuContent: View {
    let model: CommandemModel
    @State private var items: [WorkspaceInfo] = []
    @State private var active: String = ""
    @State private var showCreate = false

    var body: some View {
        Button {
            CommandemDispatch.workspaceUse(commandemPath: model.commandemPath, name: "")
            model.flash("Workspace cleared — all projects")
            active = ""
        } label: {
            Label(active.isEmpty ? "✓ All projects" : "All projects", systemImage: "square.grid.2x2")
        }
        if !items.isEmpty { Divider() }
        ForEach(items) { w in
            Button {
                CommandemDispatch.workspaceUse(commandemPath: model.commandemPath, name: w.name)
                model.flash("Workspace: \(w.name)")
                active = w.name
            } label: {
                let mark = active.caseInsensitiveCompare(w.name) == .orderedSame ? "✓ " : ""
                Text("\(mark)\(w.name)  (\(w.count))")
            }
        }
        Divider()
        Button("New workspace…") { showCreate = true }
        Button("Reload") { Task { await reload() } }
        // onAppear on menu content is unreliable across AppKit menu hosting; a
        // hidden probe drives the initial + refresh loads.
        Color.clear.frame(width: 0, height: 0)
            .task { await reload() }
            .sheet(isPresented: $showCreate) {
                CreateWorkspaceSheet(model: model) { Task { await reload() } }
            }
    }

    private func reload() async {
        let (i, a) = await WorkspaceStore.list(commandemPath: model.commandemPath)
        items = i
        active = a
    }
}

// WorkspacePopoverButton is the WINDOW-hosted switcher -- the reliable path.
// WorkspaceMenuContent lives inside the menu-bar NSMenu, where SwiftUI cannot
// reliably run its `.task` list-load (empty list -> nothing to switch to) nor
// present a `.sheet` (the create view came up buggy). A popover anchored to a
// real window button has neither limitation: its `.task` runs, and the create
// form is INLINE (no nested sheet). This is the same lesson the roadmap/perf
// campaign kept learning -- window-level SwiftUI is trustworthy, NSMenu-hosted
// SwiftUI is not.
struct WorkspacePopoverButton: View {
    let model: CommandemModel
    @State private var show = false
    @State private var items: [WorkspaceInfo] = []
    @State private var active = ""
    @State private var creating = false
    @State private var newName = ""
    @State private var picked: Set<String> = []

    var body: some View {
        Button { show.toggle() } label: {
            Image(systemName: active.isEmpty ? "rectangle.3.group" : "rectangle.3.group.fill")
        }
        .help(active.isEmpty ? "Workspaces (scope the sidebar to a project set)"
                             : "Workspace: \(active) — click to switch")
        .task { await reload() }
        .popover(isPresented: $show, arrowEdge: .bottom) {
            popoverBody.frame(width: 300)
        }
    }

    @ViewBuilder private var popoverBody: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Workspaces").font(.headline)
            row(label: "All projects", checked: active.isEmpty) {
                CommandemDispatch.workspaceUse(commandemPath: model.commandemPath, name: "")
                active = ""; model.flash("All projects"); show = false
            }
            if !items.isEmpty { Divider() }
            ForEach(items) { w in
                row(label: "\(w.name)  (\(w.count))",
                    checked: active.caseInsensitiveCompare(w.name) == .orderedSame) {
                    CommandemDispatch.workspaceUse(commandemPath: model.commandemPath, name: w.name)
                    active = w.name; model.flash("Workspace: \(w.name)"); show = false
                }
            }
            Divider()
            if creating { createForm } else {
                Button { creating = true } label: {
                    Label("New workspace…", systemImage: "plus")
                }.buttonStyle(.plain)
            }
        }
        .padding(12)
    }

    private func row(label: String, checked: Bool, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: checked ? "checkmark" : "").frame(width: 12)
                Text(label); Spacer()
            }.contentShape(Rectangle())
        }.buttonStyle(.plain)
    }

    @ViewBuilder private var createForm: some View {
        VStack(alignment: .leading, spacing: 6) {
            TextField("Name (e.g. client-x)", text: $newName).textFieldStyle(.roundedBorder)
            Text("Projects").font(.caption).foregroundStyle(.secondary)
            ScrollView {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(model.projects.map { $0.name }.sorted(), id: \.self) { p in
                        Toggle(isOn: Binding(
                            get: { picked.contains(p) },
                            set: { if $0 { picked.insert(p) } else { picked.remove(p) } })) {
                            Text(p).font(.caption)
                        }
                    }
                }
            }.frame(maxHeight: 180)  // bounded-scroller: one Toggle per project name (~dozens), own create-sheet host, no streaming churn
            HStack {
                Button("Cancel") { creating = false; newName = ""; picked = [] }
                Spacer()
                Button("Create & activate") {
                    let n = newName.trimmingCharacters(in: .whitespaces)
                    guard !n.isEmpty, !picked.isEmpty else { return }
                    CommandemDispatch.workspaceCreate(commandemPath: model.commandemPath,
                                                      name: n, projects: Array(picked).sorted(),
                                                      activate: true)
                    active = n; model.flash("Workspace: \(n)")
                    creating = false; newName = ""; picked = []; show = false
                    Task { await reload() }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(newName.trimmingCharacters(in: .whitespaces).isEmpty || picked.isEmpty)
            }
        }
    }

    private func reload() async {
        let (i, a) = await WorkspaceStore.list(commandemPath: model.commandemPath)
        items = i; active = a
    }
}

// CreateWorkspaceSheet: name + a checklist of the currently-known projects, then
// `workspace new <name> <projects...>` and activate.
struct CreateWorkspaceSheet: View {
    let model: CommandemModel
    var onDone: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var picked: Set<String> = []

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("New workspace").font(.headline)
            TextField("Name (e.g. client-x)", text: $name)
                .textFieldStyle(.roundedBorder)
            Text("Projects").font(.caption).foregroundStyle(.secondary)
            ScrollView {
                VStack(alignment: .leading, spacing: 4) {
                    ForEach(model.projects.map { $0.name }.sorted(), id: \.self) { p in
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
                Button("Cancel") { dismiss() }
                Button("Create & Activate") {
                    let n = name.trimmingCharacters(in: .whitespaces)
                    guard !n.isEmpty, !picked.isEmpty else { return }
                    CommandemDispatch.workspaceCreate(commandemPath: model.commandemPath,
                                                      name: n, projects: Array(picked).sorted(), activate: true)
                    model.flash("Workspace: \(n)")
                    onDone()
                    dismiss()
                }
                .keyboardShortcut(.defaultAction)
                .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || picked.isEmpty)
            }
        }
        .padding(16)
        .frame(width: 340)
    }
}
