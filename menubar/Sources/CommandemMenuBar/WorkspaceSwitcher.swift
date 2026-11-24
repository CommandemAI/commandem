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
        await read(commandemPath: commandemPath) ?? ([], "")
    }

    /// The window selector must distinguish an unavailable listing from a
    /// successfully loaded empty workspace. Keep the legacy menu's fallback.
    fileprivate static func read(commandemPath: String?) async -> (items: [WorkspaceInfo], active: String)? {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["workspace", "ls", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let parsed = try? JSONDecoder().decode(WorkspaceList.self, from: data) else {
            return nil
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
            model.flash("Workspace cleared. Showing all projects.")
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
#if DEBUG
/// Passive lifecycle receipt. A nil sink does no I/O; fixtures scope receipts to
/// their exact model and supply width/phase outside the production view.
enum WorkspacePopoverLifecycleProbe {
    struct Event {
        let kind: String
        let owner: UUID
        let model: ObjectIdentifier
        let path: String?
        let loadedPath: String?
        let listing: UUID?
        let selection: UUID?
        let taskCancelled: Bool
        let showing: Bool
        let creating: Bool
    }
    nonisolated(unsafe) static var sink: ((Event) -> Void)?
}
#endif

struct WorkspacePopoverButton: View {
    let model: CommandemModel
    @Environment(\.sidebarFilterHeaderVisible) private var headerVisible
    @State private var show = false
    @State private var items: [WorkspaceInfo] = []
    @State private var active = ""
    @State private var creating = false
    @State private var newName = ""
    @State private var picked: Set<String> = []
    @State private var loadedPath: String?
    @State private var loadID: UUID?
    @State private var loading = false
    @State private var loadFailed = false
    @State private var pendingSelection: UUID?
    @State private var selectionTask: Task<Void, Never>?
    @State private var editing: WorkspaceInfo?
    @State private var deleting: WorkspaceInfo?
    #if DEBUG
    @State private var lifecycleOwner = UUID()

    private func traceLifecycle(_ kind: String) {
        guard let sink = WorkspacePopoverLifecycleProbe.sink else { return }
        sink(.init(kind: kind, owner: lifecycleOwner, model: ObjectIdentifier(model),
                   path: model.commandemPath, loadedPath: loadedPath, listing: loadID,
                   selection: pendingSelection, taskCancelled: Task.isCancelled,
                   showing: show, creating: creating))
    }
    #endif

    private var hasCurrentListing: Bool {
        loadedPath != nil && loadedPath == model.commandemPath && !loading
    }
    private var currentActive: String { hasCurrentListing ? active : "" }

    var body: some View {
        Button { show.toggle() } label: {
            Image(systemName: currentActive.isEmpty ? "rectangle.3.group" : "rectangle.3.group.fill")
        }
        .help(currentActive.isEmpty ? "Workspaces (scope the sidebar to a project set)"
                                    : "Workspace: \(currentActive). Click to switch.")
        .accessibilityLabel("Workspaces")
        .onChange(of: headerVisible) { visible in
            if !visible { show = false }
        }
        .task(id: model.commandemPath) {
            #if DEBUG
            traceLifecycle("task_begin")
            defer { traceLifecycle("task_end") }
            #endif
            await reload()
        }
        .onDisappear {
            #if DEBUG
            traceLifecycle("disappear")
            #endif
            loadID = nil
            cancelSelection()
        }
        .popover(isPresented: $show, arrowEdge: .bottom) {
            popoverBody.frame(width: 300)
        }
        .sheet(item: $editing) { w in
            EditWorkspaceSheet(model: model, original: w) { Task { await reload() } }
        }
        .confirmationDialog("Delete workspace \(deleting?.name ?? "")?",
                            isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                            presenting: deleting) { w in
            Button("Delete workspace", role: .destructive) { delete(w) }
            Button("Cancel", role: .cancel) {}
        } message: { _ in
            Text("The projects stay registered. If this workspace is active, the sidebar goes back to all projects.")
        }
    }

    private func delete(_ w: WorkspaceInfo) {
        let path = model.commandemPath
        Task { @MainActor in
            let r = await CommandemExec.capture(commandemPath: path, ["workspace", "rm", w.name])
            if r.ok {
                // `workspace rm` clears the persisted active pointer when it
                // pointed here; mirror that locally before the reload lands.
                if active.caseInsensitiveCompare(w.name) == .orderedSame { active = "" }
                model.flash("Deleted workspace \(w.name)")
            } else {
                model.flash("Couldn't delete workspace. Try again.")
            }
            await reload()
        }
    }

    @ViewBuilder private var popoverBody: some View {
        let listingID = loadID
        let listingPath = loadedPath
        VStack(alignment: .leading, spacing: 6) {
            Text("Workspaces").font(.headline)
            if loading {
                Text("Loading workspaces…").font(.caption).foregroundStyle(.secondary)
            } else if loadFailed {
                Text("Couldn't load workspaces.").font(.caption).foregroundStyle(.secondary)
                Button("Retry") { Task { await reload() } }
            }
            row(label: "All projects", checked: hasCurrentListing && active.isEmpty) {
                selectWorkspace("", from: listingID, path: listingPath)
            }
            if hasCurrentListing && !items.isEmpty { Divider() }
            ForEach(hasCurrentListing ? items : []) { w in
                HStack(spacing: 4) {
                    row(label: "\(w.name)  (\(w.count))",
                        checked: active.caseInsensitiveCompare(w.name) == .orderedSame) {
                        selectWorkspace(w.name, from: listingID, path: listingPath)
                    }
                    Menu {
                        Button("Edit workspace…") { show = false; editing = w }
                        Button("Delete workspace…", role: .destructive) { show = false; deleting = w }
                    } label: { Image(systemName: "ellipsis.circle") }
                    .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
                    .accessibilityLabel("Workspace actions for \(w.name)")
                    .disabled(pendingSelection != nil)
                }
            }
            Divider()
            if creating { createForm.disabled(pendingSelection != nil) } else {
                Button {
                    guard pendingSelection == nil else { return }
                    creating = true
                } label: {
                    Label("New workspace…", systemImage: "plus")
                }.buttonStyle(.plain).disabled(pendingSelection != nil)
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
        .disabled(!hasCurrentListing || pendingSelection != nil)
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
                    guard pendingSelection == nil else { return }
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

    private func cancelSelection() {
        #if DEBUG
        traceLifecycle("selection_cancel")
        #endif
        pendingSelection = nil
        selectionTask?.cancel()
        selectionTask = nil
    }

    private func selectWorkspace(_ name: String, from listingID: UUID?, path: String?) {
        guard hasCurrentListing, pendingSelection == nil,
              let listingID, listingID == loadID,
              let path, path == loadedPath, path == model.commandemPath,
              name.isEmpty || items.contains(where: { $0.name == name }) else { return }
        let request = UUID()
        pendingSelection = request
        selectionTask = Task { @MainActor in
            guard !Task.isCancelled, pendingSelection == request,
                  loadID == listingID, loadedPath == path, model.commandemPath == path else { return }
            let arguments = name.isEmpty ? ["workspace", "use", "--clear"] : ["workspace", "use", name]
            let result = await CommandemExec.capture(commandemPath: path, arguments)
            // Cancellation invalidates publication, not the capture's child.
            // Never publish a result into a different CLI's workspace list.
            guard !Task.isCancelled, pendingSelection == request,
                  loadID == listingID, loadedPath == path, model.commandemPath == path else { return }
            pendingSelection = nil
            selectionTask = nil
            guard result.ok else {
                model.flash("Couldn't switch workspace. Try again.")
                return
            }
            active = name
            model.flash(name.isEmpty ? "All projects" : "Workspace: \(name)")
            show = false
        }
    }

    @MainActor private func reload() async {
        #if DEBUG
        traceLifecycle("reload_begin")
        defer { traceLifecycle("reload_end") }
        #endif
        let path = model.commandemPath
        let request = UUID()
        loadID = request
        cancelSelection()
        loadedPath = nil
        loading = true
        loadFailed = false
        let listing = await WorkspaceStore.read(commandemPath: path)
        guard !Task.isCancelled, loadID == request, model.commandemPath == path else { return }
        loading = false
        guard let listing, let path else {
            loadFailed = true
            return
        }
        items = listing.items
        active = listing.active
        loadedPath = path
        WorkspaceDirectory.shared.items = listing.items
        WorkspaceDirectory.shared.active = listing.active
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
