import SwiftUI

// The Profiles part of the Bots section: every agent with its avatar, name
// (one click to rename), tag line and status, a search box that takes any tag,
// and a profile page for the selected agent. Renders and dispatches only; the
// profile verbs own names, tags, ring and record.

struct AgentProfilesCard: View {
    @ObservedObject var model: AgentProfilesModel
    @FocusState private var renameFocus: Bool
    static let rowCap = 60

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                Text("Agents").font(.headline)
                Spacer()
                Text("\(model.rows.count)").font(.caption).foregroundStyle(.secondary)
            }
            Text("Each agent has a name, a face and tags so it is never ambiguous. Click a name to rename it.")
                .font(.caption).foregroundStyle(.secondary)
            TextField("Search by name or tag (role:builder, squadron:dev-team)", text: $model.query)
                .textFieldStyle(.roundedBorder)
                .onSubmit { Task { await model.load() } }
                .accessibilityIdentifier("profiles.search")
            if let e = model.error { BotsNote(text: e, bad: true) }
            ForEach(model.rows.prefix(Self.rowCap)) { row in
                profileRow(row)
                Divider()
            }
            if model.rows.count > Self.rowCap {
                BotsNote(text: "\(model.rows.count - Self.rowCap) more. Narrow the search to see them.")
            }
            if model.rows.isEmpty && model.error == nil {
                BotsNote(text: model.query.isEmpty
                         ? "No agents yet. They appear here when a squadron launches."
                         : "No agent matches that search.")
            }
            providerSetting
            if let selected = model.selected {
                AgentProfilePage(model: model, row: selected)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityIdentifier("bots.profiles")
        .task {
            await model.load()
            await model.loadImageProvider()
        }
    }

    /// The image provider setting: a picker, the key reference or local command
    /// it needs and one honest line about cost. Off by default.
    @ViewBuilder private var providerSetting: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("Picture provider").font(.subheadline.weight(.semibold))
            Picker("Picture provider", selection: Binding(
                get: { model.imageProvider?.provider ?? "none" },
                set: { p in Task { await model.setImageProvider(p) } })) {
                ForEach(AgentImageProviderSetting.providers, id: \.self) { Text(AgentImageProviderSetting.label($0)).tag($0) }
            }
            .pickerStyle(.segmented).labelsHidden()
            .accessibilityIdentifier("profiles.provider")
            if let p = model.imageProvider?.provider, p == "gemini" || p == "openai" {
                TextField("Key reference (environment variable name or keychain:item)", text: $model.providerReference)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit { Task { await model.saveProviderReference() } }
                    .accessibilityIdentifier("profiles.providerReference")
            }
            if model.imageProvider?.provider == "local" {
                TextField("Absolute path of your image command", text: $model.providerCommand)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit { Task { await model.saveProviderCommand() } }
                    .accessibilityIdentifier("profiles.providerCommand")
            }
            if let e = model.providerError { BotsNote(text: e, bad: true) }
            BotsNote(text: model.imageProvider?.summaryLine ?? "No provider is set, so no pictures are generated.")
            BotsNote(text: AgentPictureGenerator.creditsNote)
        }
    }

    private func profileRow(_ row: AgentProfileRow) -> some View {
        HStack(alignment: .center, spacing: Space.sm) {
            AgentAvatarView(seed: row.id, picture: row.picture, role: row.tags.role, ring: row.ringState,
                            squadron: row.tags.squadron, size: 36)
            VStack(alignment: .leading, spacing: 2) {
                if AdmiralProfile.isAdmiral(row.id) {
                    Text(row.name).font(.body.weight(.medium))
                        .help("\(row.name) is a fixed profile: its name and picture are set by Commandem.")
                        .accessibilityIdentifier("profiles.name.\(row.id)")
                } else if model.renamingID == row.id {
                    renameField
                } else {
                    Button { model.beginRename(row) } label: {
                        Text(row.name).font(.body.weight(.medium))
                    }
                    .buttonStyle(.plain)
                    .help("Rename \(row.name)")
                    .accessibilityLabel("Rename \(row.name)")
                    .accessibilityIdentifier("profiles.name.\(row.id)")
                }
                Text(row.tags.line.isEmpty ? row.id : row.tags.line)
                    .font(.caption).foregroundStyle(.secondary)
                    .lineLimit(2)
                    .help(row.hoverText)
            }
            Spacer(minLength: Space.sm)
            Text(row.ringState.word).font(.caption).foregroundStyle(row.ringState.color)
            Button(model.selectedID == row.id ? "Close" : "Open") {
                model.selectedID = model.selectedID == row.id ? nil : row.id
            }
            .accessibilityLabel("Open profile of \(row.name)")
        }
    }

    private var renameField: some View {
        VStack(alignment: .leading, spacing: 2) {
            TextField("Name", text: $model.renameText)
                .textFieldStyle(.roundedBorder)
                .focused($renameFocus)
                .onSubmit { Task { await model.commitRename() } }
                .onExitCommand { model.cancelRename() }
                .onAppear { renameFocus = true }
                .accessibilityIdentifier("profiles.renameField")
            if let e = model.renameError { BotsNote(text: e, bad: true) }
        }
    }
}

struct AgentProfilePage: View {
    @ObservedObject var model: AgentProfilesModel
    let row: AgentProfileRow
    @State private var generating: AgentPictureGeneratorModel?

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(alignment: .top, spacing: Space.md) {
                AgentAvatarView(seed: row.id, picture: row.picture, role: row.tags.role, ring: row.ringState,
                                squadron: row.tags.squadron, size: 72)
                VStack(alignment: .leading, spacing: 3) {
                    Text(row.name).font(.title3.weight(.semibold))
                    Text(row.id).font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
                    Text(row.ringState.word).font(.caption).foregroundStyle(row.ringState.color)
                }
                Spacer()
            }
            Text("Tags").font(.subheadline.weight(.semibold))
            if row.tags.full.isEmpty {
                BotsNote(text: "No tags reported yet.")
            }
            ForEach(Array(row.tags.full.enumerated()), id: \.offset) { _, tag in
                HStack(spacing: Space.sm) {
                    Text(tag.label).font(.caption).foregroundStyle(.secondary).frame(width: 78, alignment: .leading)
                    Button(tag.value) {
                        Task { await model.filter(by: AgentProfileRow.Tags.query(label: tag.label, value: tag.value)) }
                    }
                    .buttonStyle(.link)
                    .help("Show every agent with this \(tag.label.lowercased())")
                }
            }
            Text("Record").font(.subheadline.weight(.semibold))
            Text(Self.recordLine(row.record)).font(.caption).foregroundStyle(.secondary)
            if let missions = row.record.missions, !missions.isEmpty {
                Text("Missions: " + missions.joined(separator: ", ")).font(.caption).textSelection(.enabled)
            }
            if let evidence = row.record.evidence, !evidence.isEmpty {
                Text("Evidence: squadrons " + evidence.joined(separator: ", ")).font(.caption).textSelection(.enabled)
            }
            BotsNote(text: "Counts are what the agent reported. Open a squadron or Mission above for what was checked.")
            Text("Picture").font(.subheadline.weight(.semibold))
            if AdmiralProfile.isAdmiral(row.id) {
                BotsNote(text: "\(row.name) is a fixed profile. Its name and its picture, the Commandem badge, are set by the app and cannot be changed or generated.")
            } else {
                HStack {
                    Button("Generate from a prompt") {
                        generating = model.makePictureGenerator(for: row)
                    }
                    .accessibilityIdentifier("profiles.generate")
                }
                BotsNote(text: AgentPictureGenerator.creditsNote)
            }
        }
        .sheet(item: $generating) { g in
            AgentPictureSheet(model: g, agentName: row.name) { changed in
                generating = nil
                if changed { Task { await model.load() } }
            }
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 8).fill(Color.primary.opacity(0.05)))
        .accessibilityIdentifier("profiles.page")
    }

    /// One honest sentence: these are reports, not verification.
    static func recordLine(_ r: AgentProfileRow.Record) -> String {
        func n(_ k: Int, _ one: String, _ many: String) -> String { "\(k) \(k == 1 ? one : many)" }
        return [n(r.squadrons, "squadron", "squadrons"), n(r.tasks_done, "task done", "tasks done"),
                n(r.tasks_failed, "task failed", "tasks failed"),
                n(r.checks_reported, "check reported", "checks reported")].joined(separator: " \u{00B7} ")
    }
}
