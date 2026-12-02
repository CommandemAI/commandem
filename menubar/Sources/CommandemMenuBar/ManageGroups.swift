import SwiftUI

// GroupInfo is one group's full record from `commandem group ls --json`
// (the menubar's project stream only carries each project's group NAME,
// not metadata, so Manage Groups fetches it explicitly).
struct GroupInfo: Decodable, Identifiable, Hashable {
    let name: String
    let emoji: String?
    let description: String?
    let members: [String]
    var id: String { name }
}

enum CommandemGroups {
    // nil = the command failed (vs an empty array for "no groups yet").
    static func list(commandemPath: String?) async -> [GroupInfo]? {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["group", "ls", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let groups = try? JSONDecoder().decode([GroupInfo].self, from: data)
        else { return nil }
        return groups
    }
}

// ManageGroupsView is the management half of groups: rename, edit
// emoji/description, and delete each group (create/add live elsewhere).
// It fetches the full group list on appear and after each edit.
struct ManageGroupsView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    @State private var groups: [GroupInfo] = []
    @State private var loading = true
    @State private var loadFailed = false
    // Inline edit state for the group being renamed/edited.
    @State private var editing: GroupInfo?
    @State private var editName = ""
    @State private var editEmoji = ""
    @State private var editDesc = ""
    @State private var pickEmoji = false
    @State private var deleteTarget: GroupInfo?
    @State private var showCreate = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Manage groups", systemImage: "folder.badge.gearshape")
                    .font(.headline)
                Spacer()
                Button { showCreate = true } label: {
                    Label("New group…", systemImage: "folder.badge.plus")
                }
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
            .padding()
            Divider()

            if loading {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity).padding(40)
            } else if loadFailed {
                VStack(spacing: Space.sm) {
                    Image(systemName: "exclamationmark.triangle").font(.largeTitle).foregroundStyle(.secondary)
                    Text("Couldn't load groups.").foregroundStyle(.secondary)
                    Button("Reload") { Task { await reload() } }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity).padding(40)
            } else if groups.isEmpty {
                VStack(spacing: Space.sm) {
                    Image(systemName: "folder").font(.largeTitle).foregroundStyle(.secondary)
                    Text("No groups yet").foregroundStyle(.secondary)
                    Text("Create one with New group above or from a project's right-click menu.")
                        .font(.caption).foregroundStyle(.tertiary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity).padding(30)
            } else {
                List {
                    ForEach(groups) { g in
                        HStack(spacing: Space.sm) {
                            Text(g.emoji?.isEmpty == false ? g.emoji! : "📁")
                            VStack(alignment: .leading, spacing: 1) {
                                Text(g.name)
                                let n = g.members.count
                                Text("\(n) project\(n == 1 ? "" : "s")"
                                     + (g.description?.isEmpty == false ? " · \(g.description!)" : ""))
                                    .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                            }
                            Spacer()
                            Button("Edit") { beginEdit(g) }
                            Button(role: .destructive) { deleteTarget = g } label: {
                                Image(systemName: "trash")
                            }
                            .help("Delete group (projects become ungrouped)")
                        }
                        .padding(.vertical, 2)
                    }
                }
            }
        }
        .frame(width: 480, height: 420)
        .task { await reload() }
        .sheet(isPresented: $showCreate, onDismiss: { scheduleReload() }) {
            CreateGroupView(model: model)
        }
        // A sheet (not an alert) so the emoji field gets the same picker the
        // project avatar + New-group flow use -- group-emoji consistency.
        .sheet(isPresented: Binding(
            get: { editing != nil }, set: { if !$0 { editing = nil } })) {
            VStack(alignment: .leading, spacing: 12) {
                Text("Edit group").font(.headline)
                TextField("Name", text: $editName).textFieldStyle(.roundedBorder)
                HStack(spacing: 8) {
                    TextField("⭐︎", text: $editEmoji).frame(width: 48).textFieldStyle(.roundedBorder)
                    Button { pickEmoji = true } label: { Image(systemName: "face.smiling") }
                        .buttonStyle(.borderless).help("Pick an emoji")
                    Text("Emoji").font(.caption).foregroundStyle(.secondary)
                }
                TextField("Description", text: $editDesc).textFieldStyle(.roundedBorder)
                HStack {
                    Spacer()
                    Button("Cancel") { editing = nil }
                    Button("Save") { commitEdit() }
                        .buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction)
                }
            }
            .padding(18).frame(width: 360)
            .sheet(isPresented: $pickEmoji) {
                IconPickerSheet(project: editName.isEmpty ? "group" : editName, current: editEmoji,
                                onSet: { editEmoji = $0; pickEmoji = false },
                                onClear: { editEmoji = ""; pickEmoji = false },
                                onCancel: { pickEmoji = false })
            }
        }
        .alert("Delete \(deleteTarget?.name ?? "")?", isPresented: Binding(
            get: { deleteTarget != nil }, set: { if !$0 { deleteTarget = nil } })) {
            Button("Cancel", role: .cancel) { deleteTarget = nil }
            Button("Delete", role: .destructive) {
                if let g = deleteTarget {
                    CommandemDispatch.groupDelete(commandemPath: model.commandemPath, name: g.name)
                    model.flash("Deleted \(g.name)")
                    scheduleReload()
                }
                deleteTarget = nil
            }
        } message: {
            Text("Its projects become ungrouped. No project is removed from commandem.")
        }
    }

    private func beginEdit(_ g: GroupInfo) {
        editName = g.name
        editEmoji = g.emoji ?? ""
        editDesc = g.description ?? ""
        editing = g
    }

    private func commitEdit() {
        guard let g = editing else { return }
        let newName = editName.trimmingCharacters(in: .whitespaces)
        if !newName.isEmpty && newName != g.name {
            CommandemDispatch.groupRename(commandemPath: model.commandemPath, old: g.name, new: newName)
        }
        let target = newName.isEmpty ? g.name : newName
        CommandemDispatch.groupEdit(commandemPath: model.commandemPath, name: target,
                                  emoji: editEmoji.trimmingCharacters(in: .whitespaces),
                                  desc: editDesc.trimmingCharacters(in: .whitespaces))
        model.flash("Updated \(target)")
        editing = nil
        scheduleReload()
    }

    // The CLI edits are fire-and-forget; give them a beat to land, then
    // refetch the authoritative list.
    private func scheduleReload() {
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 400_000_000)
            await reload()
        }
    }

    private func reload() async {
        let g = await CommandemGroups.list(commandemPath: model.commandemPath)
        loadFailed = g == nil
        groups = g ?? []
        loading = false
    }
}
