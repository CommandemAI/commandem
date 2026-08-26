import SwiftUI

// CreateGroupView is the multi-select "New group" sheet: name (+ optional
// emoji/description) and a checklist of projects to add at once. It
// applies optimistic group overrides so the picked projects regroup in
// the sidebar instantly, then shells out to create + add in one go.
struct CreateGroupView: View {
    let model: CommandemModel
    var preselected: Set<String> = []
    @Environment(\.dismiss) private var dismiss

    @State private var name = ""
    @State private var emoji = ""
    @State private var pickEmoji = false
    @State private var desc = ""
    @State private var selected: Set<String> = []
    @State private var filter = ""
    @State private var seeded = false

    private var projects: [CommandemProject] {
        let q = filter.trimmingCharacters(in: .whitespaces).lowercased()
        return model.projects
            .filter { q.isEmpty || $0.name.lowercased().contains(q) }
            .sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
    }

    private var trimmedName: String {
        name.trimmingCharacters(in: .whitespaces)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("New group", systemImage: "folder.badge.plus")
                    .font(.headline)
                Spacer()
                Button("Cancel") { dismiss() }
                Button("Create") { create() }
                    .buttonStyle(.borderedProminent)
                    .disabled(trimmedName.isEmpty)
                    .keyboardShortcut(.defaultAction)
            }
            .padding()
            Divider()

            VStack(alignment: .leading, spacing: Space.sm) {
                HStack(spacing: Space.sm) {
                    TextField("⭐︎", text: $emoji).frame(width: 48)
                    Button { pickEmoji = true } label: { Image(systemName: "face.smiling") }
                        .buttonStyle(.borderless).help("Pick an emoji")
                    TextField("Group name", text: $name)
                }
                TextField("Description (optional)", text: $desc)
                HStack {
                    Text("Add projects (\(selected.count) selected)")
                        .font(.caption).foregroundStyle(.secondary)
                    Spacer()
                    TextField("Filter", text: $filter).frame(width: 130)
                }
            }
            .padding()

            List {
                ForEach(projects) { p in
                    Toggle(isOn: Binding(
                        get: { selected.contains(p.name) },
                        set: { on in
                            if on { selected.insert(p.name) } else { selected.remove(p.name) }
                        })) {
                        HStack {
                            Text(p.name)
                            if let g = model.effectiveGroup(p), !g.isEmpty {
                                Text(g)
                                    .font(.caption2)
                                    .foregroundStyle(.secondary)
                                    .padding(.horizontal, 5).padding(.vertical, 1)
                                    .background(Color.secondary.opacity(0.12))
                                    .clipShape(Capsule())
                            }
                            Spacer()
                        }
                    }
                }
            }
        }
        .frame(width: 470, height: 470)
        .onAppear {
            // Seed from the bulk selection that opened this (once).
            if !seeded { selected = preselected; seeded = true }
        }
        // Same emoji picker as the project avatar editor -- consistency (owner
        // built the pfp picker; groups get the same vocabulary).
        .sheet(isPresented: $pickEmoji) {
            IconPickerSheet(project: trimmedName.isEmpty ? "group" : trimmedName,
                            current: emoji,
                            onSet: { emoji = $0; pickEmoji = false },
                            onClear: { emoji = ""; pickEmoji = false },
                            onCancel: { pickEmoji = false })
        }
    }

    private func create() {
        let n = trimmedName
        guard !n.isEmpty else { return }
        let projs = Array(selected)
        // Optimistic: move the picked rows into the new group now.
        for proj in projs { model.setGroupOverride(proj, to: n) }
        CommandemDispatch.groupCreateWith(
            commandemPath: model.commandemPath, name: n,
            emoji: emoji.trimmingCharacters(in: .whitespaces),
            desc: desc.trimmingCharacters(in: .whitespaces),
            projects: projs)
        let suffix = projs.isEmpty ? "" : " with \(projs.count) project\(projs.count == 1 ? "" : "s")"
        model.flash("Created \(n)\(suffix)")
        dismiss()
    }
}
