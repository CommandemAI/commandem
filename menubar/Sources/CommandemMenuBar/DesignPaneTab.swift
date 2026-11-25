import AppKit
import SwiftUI

/// One draft per project, shared by every view of that project's Design tab.
@MainActor
final class DesignDraftRegistry {
    static let shared = DesignDraftRegistry()

    private let root: URL?
    private let mayPersist: (String) -> Bool
    private var drafts: [String: DesignPaneDraft] = [:]

    /// `root` nil means the real support directory, resolved when first used.
    init(root: URL? = nil, mayPersist: @escaping (String) -> Bool = { DesignStorage.mayPersist(project: $0) }) {
        self.root = root
        self.mayPersist = mayPersist
    }

    func draft(for project: String) -> DesignPaneDraft {
        if let existing = drafts[project] { return existing }
        let draft = DesignPaneDraft()
        draft.project = project
        let store = DesignStorage.projectStore(project, root: root ?? DesignStorage.defaultRoot)
        let allowed = mayPersist
        draft.attach(store: store, mayPersist: { allowed(project) })
        drafts[project] = draft
        return draft
    }

    /// Drops the in-memory draft (after its files were cleared in Settings).
    func forget(_ project: String) { drafts[project] = nil }
    func forgetAll() { drafts.removeAll() }
}

/// The shared reference library as the picker sees it. Every disk touch runs in
/// a detached task; the published values are small and already decoded.
@MainActor
final class DesignLibraryModel: ObservableObject {
    struct Entry: Identifiable {
        let item: DesignLibraryIndex.Item
        let thumbnail: CGImage?
        var id: String { item.id }
    }

    static let shared = DesignLibraryModel(store: DesignStorage.library())

    @Published private(set) var entries: [Entry] = []
    @Published private(set) var tokens: DesignLibraryIndex.Tokens?
    @Published var message: String?

    private let store: DesignLibraryStore?

    init(store: DesignLibraryStore?) { self.store = store }

    /// Fixture-only: fixed contents, no disk.
    init(previewEntries: [Entry], tokens: DesignLibraryIndex.Tokens? = nil) {
        store = nil
        entries = previewEntries
        self.tokens = tokens
    }

    func reload() async {
        guard let store else { return }
        let (index, thumbs) = await Task.detached { () -> (DesignLibraryIndex, [String: CGImage]) in
            let index = store.index()
            var thumbs: [String: CGImage] = [:]
            for item in index.items { if let t = store.thumbnail(for: item) { thumbs[item.id] = t } }
            return (index, thumbs)
        }.value
        entries = index.items.sorted { $0.added > $1.added }.map { Entry(item: $0, thumbnail: thumbs[$0.id]) }
        tokens = index.tokens
    }

    func load(_ item: DesignLibraryIndex.Item) async -> DesignImage? {
        guard let store else { return nil }
        return await Task.detached { store.image(for: item) }.value
    }

    func add(_ image: DesignImage) async {
        guard let store else { return }
        let result = await Task.detached { store.add(image) }.value
        switch result {
        case .success: message = nil
        case .failure(.tooLarge): message = "That image is too large for the library."
        case .failure: message = "Could not add that image."
        }
        await reload()
    }

    func addImage(from url: URL) async {
        let loaded = await Task.detached { Result { try DesignImage.load(url) } }.value
        switch loaded {
        case .success(let image): await add(image)
        case .failure: message = "Choose a readable image smaller than 24 MB."
        }
    }

    func remove(_ id: String) async {
        guard let store else { return }
        _ = await Task.detached { store.remove(id: id) }.value
        await reload()
    }

    func addTokens(from url: URL) async {
        guard let store else { return }
        let ok = await Task.detached { () -> Bool in
            let accessed = url.startAccessingSecurityScopedResource()
            defer { if accessed { url.stopAccessingSecurityScopedResource() } }
            guard let data = try? Data(contentsOf: url), data.count <= DesignCaps.tokensBytes,
                  let text = String(data: data, encoding: .utf8) else { return false }
            return store.setTokens(name: url.lastPathComponent, text: text)
        }.value
        message = ok ? nil : "Choose a JSON or CSS text file under 64 KB."
        await reload()
    }

    func removeTokens() async {
        guard let store else { return }
        await Task.detached { store.removeTokens() }.value
        await reload()
    }

    func tokensText() async -> (name: String, text: String)? {
        guard let store else { return nil }
        return await Task.detached { store.tokensText() }.value
    }
}

/// The References picker: the library's images and tokens file. Choosing one
/// copies it into the project's reference slot.
struct DesignReferencePickerView: View {
    @ObservedObject var library: DesignLibraryModel
    let hasReference: Bool
    let use: (DesignLibraryIndex.Item) -> Void
    let addFile: () -> Void
    let addCurrent: () -> Void
    let addTokens: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("References").font(.headline)
            Text("Shared by every project. Choose one to use it as this project's reference image.")
                .font(.caption)
                .foregroundStyle(.secondary)
            if library.entries.isEmpty {
                Text("The library is empty. Add brand images or screenshots of apps you like.")
                    .foregroundStyle(.secondary)
                    .accessibilityIdentifier("design.library.empty")
            } else {
                ForEach(library.entries) { entry in
                    HStack(spacing: 10) {
                        if let thumb = entry.thumbnail {
                            Image(decorative: thumb, scale: 1)
                                .resizable().scaledToFill()
                                .frame(width: 56, height: 40).clipped()
                                .border(Color.primary.opacity(0.2))
                        } else {
                            Image(systemName: "photo").frame(width: 56, height: 40)
                        }
                        Text(entry.item.name).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
                        Button("Use") { use(entry.item) }
                            .accessibilityLabel("Use \(entry.item.name) as the reference")
                        Button("Remove") { Task { await library.remove(entry.item.id) } }
                            .accessibilityLabel("Remove \(entry.item.name) from the library")
                    }
                }
            }
            Divider()
            HStack {
                Button("Add image…") { addFile() }
                Button("Add current reference") { addCurrent() }.disabled(!hasReference)
            }
            if let tokens = library.tokens {
                HStack {
                    Text("Design tokens: \(tokens.name)").lineLimit(1)
                    Button("Remove") { Task { await library.removeTokens() } }
                        .accessibilityLabel("Remove the design tokens file")
                }
            } else {
                Button("Add design tokens file…") { addTokens() }
                    .help("A JSON or CSS custom properties file. It can be added to a handoff as text.")
            }
            if let message = library.message {
                Text(message).font(.caption).foregroundStyle(.red)
            }
        }
        .padding(14)
        .frame(width: 380)
        .accessibilityIdentifier("design.library")
    }
}

struct DesignTokensToggle: View {
    @ObservedObject var library: DesignLibraryModel
    @ObservedObject var draft: DesignPaneDraft

    var body: some View {
        if let tokens = library.tokens {
            Toggle("Include design tokens (\(tokens.name))", isOn: $draft.includeTokens)
                .accessibilityIdentifier("design.includeTokens")
        }
    }
}

enum DesignTabRouting {
    /// The window command the menu item and any saved shortcut send.
    static let command = "design"
    static let tab = ProjectDetailView.Tab.design
    /// Where Capture goes while it photographs the window.
    static let captureDetour = ProjectDetailView.Tab.chat
}

/// The two sections of the Design tab.
enum DesignTabSection: String, CaseIterable, Identifiable {
    case visual = "Visual"
    case bots = "Bots"
    var id: String { rawValue }
}

/// The Design tab of one project: its own draft, the shared library, and the
/// Bots section (personas and squadron templates).
struct DesignTabHost: View {
    let project: String
    let model: CommandemModel
    @ObservedObject var state: ProjectViewState
    @State private var section: DesignTabSection = .visual

    var body: some View {
        VStack(spacing: 0) {
            Picker("Section", selection: $section) {
                ForEach(DesignTabSection.allCases) { Text($0.rawValue).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .frame(maxWidth: 220)
            .padding(.horizontal, Space.lg).padding(.vertical, Space.sm)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityIdentifier("design.section")
            Divider()
            switch section {
            case .visual:
                DesignPaneView(
                    draft: DesignDraftRegistry.shared.draft(for: project), model: model, project: project,
                    library: DesignLibraryModel.shared,
                    actions: DesignTabActions(
                        leave: { state.tab = DesignTabRouting.captureDetour },
                        returnHere: { state.tab = DesignTabRouting.tab }))
            case .bots:
                BotsSectionHost(project: project, commandemPath: model.commandemPath,
                                projects: model.projects.map(\.name))
            }
        }
    }
}
