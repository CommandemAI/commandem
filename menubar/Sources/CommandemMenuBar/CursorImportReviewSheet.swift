import AppKit
import SwiftUI

struct CursorImportReviewContent: View {
    let selection: CursorImportReviewSelection
    let reviewedPreview: CursorImportReviewedPreview?
    let loading: Bool
    let error: String?
    let connected: Bool
    let change: (CursorImportReviewSelection) -> Void
    let acknowledge: (Bool) -> Void
    let chooseSourceRoot: () -> Void
    let chooseArchiveRoot: () -> Void
    let chooseFiles: () -> Void
    let preview: () -> Void
    let close: () -> Void

    private func field(_ key: KeyPath<CursorImportReviewSelection, String>) -> Binding<String> {
        Binding(get: { selection[keyPath: key] }, set: { value in
            if key == \.sourceRoot { change(selection.replacing(sourceRoot: value)) }
            else if key == \.archiveRoot { change(selection.replacing(archiveRoot: value)) }
            else if key == \.ownerID { change(selection.replacing(ownerID: value)) }
            else if key == \.workspaceID { change(selection.replacing(workspaceID: value)) }
            else if key == \.projectID { change(selection.replacing(projectID: value)) }
        })
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            Text("Preview selected Cursor files").font(.headline)
            Text("Read-only · opaque Markdown and inactive rules · no Apply, archive setup, directory scan or provider call")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                TextField("Explicit source directory", text: field(\.sourceRoot))
                    .textFieldStyle(.roundedBorder).accessibilityIdentifier("cursor-review.source-root")
                Button("Choose…", action: chooseSourceRoot)
            }
            HStack {
                TextField("Existing private archive directory", text: field(\.archiveRoot))
                    .textFieldStyle(.roundedBorder).accessibilityIdentifier("cursor-review.archive-root")
                Button("Choose…", action: chooseArchiveRoot)
            }
            HStack {
                TextField("Source owner label", text: field(\.ownerID))
                    .accessibilityIdentifier("cursor-review.owner")
                TextField("Workspace label", text: field(\.workspaceID))
                    .accessibilityIdentifier("cursor-review.workspace")
                TextField("Project association", text: field(\.projectID))
                    .accessibilityIdentifier("cursor-review.project")
            }.textFieldStyle(.roundedBorder)
            HStack {
                Button("Select files…", action: chooseFiles)
                    .disabled(selection.sourceRoot.isEmpty)
                    .accessibilityIdentifier("cursor-review.select-files")
                Text("\(selection.sources.count) explicitly selected")
                    .font(.caption).foregroundStyle(.secondary)
                Button("Clear selection") {
                    change(selection.replacing(sources: []))
                }.disabled(selection.sources.isEmpty)
            }
            Toggle("I reviewed these source labels and selected files (not import consent)",
                   isOn: Binding(get: { selection.reviewedAssociation }, set: acknowledge))
                .font(.caption).accessibilityIdentifier("cursor-review.association")
            HStack {
                Button(reviewedPreview == nil ? "Preview selected files" : "Reload preview", action: preview)
                    .disabled(loading || !connected || !selection.reviewedAssociation || selection.sources.isEmpty)
                    .accessibilityIdentifier("cursor-review.preview")
                if loading { ProgressView().controlSize(.small) }
                Text("No files are retained or modified by Preview.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            if let error {
                Text(error).font(.caption).foregroundStyle(.red)
                    .accessibilityIdentifier("cursor-review.error")
            }
            let document = reviewedPreview.map(CursorImportReviewDocument.init)
                ?? CursorImportReviewDocument(selection: selection)
            DecoratedDocView(text: document.text, onLink: { _ in true })
                .accessibilityIdentifier("cursor-review.document")
            if document.bounded {
                Text("Display bounded: 64 KiB document and 512-byte metadata. The proposal and declared losses are unchanged.")
                    .font(.caption).foregroundStyle(.orange)
                    .accessibilityIdentifier("cursor-review.bounded")
            }
            HStack {
                Text("Missing archive setup requires a separate explicit action; this sheet never creates it.")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                Button("Close", action: close).keyboardShortcut(.cancelAction)
            }
        }
        .padding(16).frame(width: 820, height: 720)
    }
}

@MainActor
struct CursorImportReviewSheet: View {
    @StateObject private var model: CursorImportReviewModel
    @State private var selectionError: String?
    let close: () -> Void

    init(model: CursorImportReviewModel, close: @escaping () -> Void) {
        _model = StateObject(wrappedValue: model)
        self.close = close
    }

    init(commandemPath: String?, close: @escaping () -> Void) {
        self.init(model: CursorImportReviewModel(commandemPath: commandemPath ?? ""), close: close)
    }

    var body: some View {
        CursorImportReviewContent(
            selection: model.selection, reviewedPreview: model.reviewedPreview,
            loading: model.loading, error: selectionError ?? model.error,
            connected: !model.commandemPath.isEmpty,
            change: { selectionError = nil; model.setSelection($0) },
            acknowledge: model.setAssociationReviewed,
            chooseSourceRoot: { chooseRoot(source: true) },
            chooseArchiveRoot: { chooseRoot(source: false) },
            chooseFiles: chooseFiles,
            preview: { selectionError = nil; Task { await model.preview() } },
            close: { model.cancel(); close() })
            .onDisappear { model.cancel() }
    }

    private func chooseRoot(source: Bool) {
        let panel = NSOpenPanel()
        panel.title = source ? "Choose the explicit source directory" : "Choose an existing private archive directory"
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        guard panel.runModal() == .OK, let url = panel.url else { return }
        let edited: CursorImportReviewSelection
        if source {
            edited = model.selection.replacing(sourceRoot: url.path, sources: [])
        } else { edited = model.selection.replacing(archiveRoot: url.path) }
        selectionError = nil
        model.setSelection(edited)
    }

    private func chooseFiles() {
        let captured = model.selection
        guard !captured.sourceRoot.isEmpty else { return }
        let panel = NSOpenPanel()
        panel.title = "Select exact Markdown or .cursor/rules .mdc files"
        panel.directoryURL = URL(fileURLWithPath: captured.sourceRoot, isDirectory: true)
        panel.canChooseDirectories = false
        panel.canChooseFiles = true
        panel.allowsMultipleSelection = true
        guard panel.runModal() == .OK else { return }
        // An attempted replacement must not leave a prior preview looking
        // current when the new batch is refused by this picker admission.
        model.cancel()
        model.setAssociationReviewed(false)
        var sources = [CursorImportReviewSource]()
        guard !panel.urls.isEmpty, panel.urls.count <= 256 else {
            selectionError = "Select between 1 and 256 exact files. No new Preview was started."
            return
        }
        for url in panel.urls {
            do {
                sources.append(try CursorImportReviewFileSelection.source(forPath: url.path, root: captured.sourceRoot))
            } catch {
                selectionError = "Choose exact .md or .cursor/rules .mdc files inside the source directory. No new Preview was started."
                return
            }
        }
        selectionError = nil
        model.setSelection(captured.replacing(sources: sources))
    }
}

/// Pure projection of the explicit panel selection. This performs no read,
/// scan or filesystem qualification; the model and Go retain those owners.
enum CursorImportReviewFileSelection {
    enum Refusal: Error { case invalid }
    static func source(forPath path: String, root: String) throws -> CursorImportReviewSource {
        let prefix = Data((root == "/" ? "/" : root + "/").utf8)
        let bytes = Data(path.utf8)
        guard bytes.starts(with: prefix), bytes.count > prefix.count else { throw Refusal.invalid }
        let relative = String(decoding: bytes.dropFirst(prefix.count), as: UTF8.self)
        let kind: String
        if relative.utf8.suffix(3).elementsEqual(".md".utf8) { kind = "chat_markdown" }
        else if relative.utf8.suffix(4).elementsEqual(".mdc".utf8) { kind = "project_rule" }
        else { throw Refusal.invalid }
        return CursorImportReviewSource(kind: kind, path: relative)
    }
}

private extension CursorImportReviewSelection {
    func replacing(sourceRoot: String? = nil, archiveRoot: String? = nil,
                   ownerID: String? = nil, workspaceID: String? = nil,
                   projectID: String? = nil, sources: [CursorImportReviewSource]? = nil) -> Self {
        Self(sourceRoot: sourceRoot ?? self.sourceRoot, archiveRoot: archiveRoot ?? self.archiveRoot,
             ownerID: ownerID ?? self.ownerID, workspaceID: workspaceID ?? self.workspaceID,
             projectID: projectID ?? self.projectID, reviewedAssociation: reviewedAssociation,
             sources: sources ?? self.sources, privacyContext: privacyContext)
    }
}
