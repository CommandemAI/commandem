import AppKit
import ImageIO
import SwiftUI
import UniformTypeIdentifiers

enum DesignImageSlot: String, CaseIterable, Identifiable, Sendable {
    case reference = "Reference"
    case evidence = "Build capture"

    var id: String { rawValue }
}

struct DesignImage: Sendable {
    static let maxPixel = 1800

    let name: String
    let thumbnail: CGImage
    /// The stored file's stem. A new image gets a new id; a saved one keeps it,
    /// so saving writes only images that are not on disk yet.
    var fileID: String = UUID().uuidString

    enum ImportError: LocalizedError {
        case invalidImage

        var errorDescription: String? {
            "Choose a readable image smaller than 24 MB."
        }
    }

    static func load(_ url: URL) throws -> DesignImage {
        let accessed = url.startAccessingSecurityScopedResource()
        defer { if accessed { url.stopAccessingSecurityScopedResource() } }

        let values = try url.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
        guard values.isRegularFile == true, let bytes = values.fileSize,
              bytes > 0, bytes <= 24 * 1024 * 1024,
              let source = CGImageSourceCreateWithURL(url as CFURL, nil),
              let image = CGImageSourceCreateThumbnailAtIndex(source, 0, [
                  kCGImageSourceCreateThumbnailFromImageAlways: true,
                  kCGImageSourceCreateThumbnailWithTransform: true,
                  kCGImageSourceThumbnailMaxPixelSize: maxPixel,
              ] as CFDictionary)
        else { throw ImportError.invalidImage }
        return DesignImage(name: url.lastPathComponent, thumbnail: image)
    }

    /// An image on the clipboard (a system screenshot of any app or site
    /// window), bounded like an imported file.
    @MainActor
    static func fromPasteboard(_ pasteboard: NSPasteboard = .general, name: String = "Pasted image") -> DesignImage? {
        guard let image = (pasteboard.readObjects(forClasses: [NSImage.self], options: nil) as? [NSImage])?.first,
              let cg = image.cgImage(forProposedRect: nil, context: nil, hints: nil) else { return nil }
        let longest = max(cg.width, cg.height)
        guard longest > maxPixel else { return DesignImage(name: name, thumbnail: cg) }
        let scale = CGFloat(maxPixel) / CGFloat(longest)
        guard let bounded = DesignPixels(cg, width: max(1, Int(CGFloat(cg.width) * scale)),
                                         height: max(1, Int(CGFloat(cg.height) * scale)))?.image() else { return nil }
        return DesignImage(name: name, thumbnail: bounded)
    }
}


/// Which earlier image the build capture is compared with.
enum DesignDiffBase: String, CaseIterable, Identifiable {
    case reference = "Reference"
    case previous = "Previous capture"

    var id: String { rawValue }
}

/// One project's Design draft. The registry hands the same draft to every view
/// of that project, so it survives a tab switch (and a capture, which leaves the
/// tab and returns). When a store is attached it is also saved to disk, off the
/// main actor, unless the project's privacy mode keeps nothing.
final class DesignPaneDraft: ObservableObject {
    @Published private(set) var images: [DesignImageSlot: DesignImage] = [:]
    /// The build capture that the current one replaced, kept for comparison.
    @Published private(set) var previousCapture: DesignImage?
    @Published var note = "" { didSet { if note != oldValue { brief = nil; changed() } } }
    @Published private(set) var annotations: [DesignAnnotation] = []
    @Published var selectedAnnotation: UUID?
    @Published var diffBase: DesignDiffBase = .reference { didSet { if diffBase != oldValue { changed() } } }
    /// Include the library's design tokens file in the handoff text.
    @Published var includeTokens = false { didSet { if includeTokens != oldValue { brief = nil; changed() } } }
    @Published var diff: DesignDiffResult?
    /// The reviewed handoff. Any change to what it describes clears it, so
    /// what is staged in a chat is always what the preview showed.
    @Published var brief: DesignBrief?
    @Published var project = ""
    @Published var status: String?
    @Published var capturing = false

    /// Where this draft is saved; nil keeps it in memory only (snapshots, tests).
    private var store: DesignProjectStore?
    /// Asked at every save and load, so a project switched to incognito stops saving.
    private var mayPersist: () -> Bool = { true }
    private var restoring = false
    private var saveTask: Task<Void, Never>?
    private var loadTask: Task<Void, Never>?
    private(set) var loaded = false
    /// Debounce so typing a note is not a write per keystroke.
    var saveDelay: UInt64 = 700_000_000

    func attach(store: DesignProjectStore, mayPersist: @escaping () -> Bool) {
        self.store = store
        self.mayPersist = mayPersist
    }

    /// Reads the saved draft off the main actor, once. A draft the owner already
    /// began in this session wins over the file.
    func loadSaved() async {
        guard !loaded, let store else { return }
        loaded = true
        guard mayPersist() else { return }
        let contents = await Task.detached { store.load() }.value
        guard let snap = contents?.snapshot, images.isEmpty, annotations.isEmpty, note.isEmpty else { return }
        restoring = true
        defer { restoring = false }
        if let image = snap.reference { images[.reference] = image }
        if let image = snap.evidence { images[.evidence] = image }
        previousCapture = snap.previous
        annotations = snap.annotations
        selectedAnnotation = snap.annotations.last?.id
        note = snap.note
        diffBase = snap.diffBase
        includeTokens = snap.includeTokens
    }

    var snapshot: DesignDraftSnapshot {
        DesignDraftSnapshot(note: note, diffBase: diffBase, includeTokens: includeTokens,
                            annotations: annotations, reference: images[.reference],
                            evidence: images[.evidence], previous: previousCapture)
    }

    /// Debounced save of the current state. A no-op when no store is attached,
    /// while restoring, or when the privacy mode keeps nothing on disk.
    private func changed() {
        guard !restoring, store != nil else { return }
        saveTask?.cancel()
        let delay = saveDelay
        saveTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: delay)
            guard !Task.isCancelled else { return }
            await self?.saveNow()
        }
    }

    /// Writes immediately (off the main actor). Also the test seam.
    @MainActor
    func saveNow() async {
        saveTask?.cancel()
        guard let store, mayPersist() else { return }
        let snap = snapshot
        await Task.detached { _ = store.save(snap) }.value
    }

    func image(_ slot: DesignImageSlot) -> DesignImage? { images[slot] }

    /// Replacing an image drops its regions (they described other pixels).
    /// A replaced build capture becomes the previous capture.
    func setImage(_ image: DesignImage?, for slot: DesignImageSlot) {
        if slot == .evidence, let current = images[slot], image != nil { previousCapture = current }
        images[slot] = image
        annotations.removeAll { $0.slot == slot }
        if let selectedAnnotation, !annotations.contains(where: { $0.id == selectedAnnotation }) {
            self.selectedAnnotation = nil
        }
        diff = nil
        brief = nil
        changed()
    }

    @discardableResult
    func addAnnotation(slot: DesignImageSlot, rect: CGRect) -> Bool {
        guard images[slot] != nil, annotations.count < DesignRegion.limit else { return false }
        let annotation = DesignAnnotation(slot: slot, rect: rect)
        annotations.append(annotation)
        selectedAnnotation = annotation.id
        brief = nil
        changed()
        return true
    }

    func setNote(_ note: String, for id: UUID) {
        guard let index = annotations.firstIndex(where: { $0.id == id }), annotations[index].note != note else { return }
        annotations[index].note = String(note.prefix(DesignRegion.noteLimit))
        brief = nil
        changed()
    }

    func removeAnnotation(_ id: UUID) {
        annotations.removeAll { $0.id == id }
        if selectedAnnotation == id { selectedAnnotation = annotations.last?.id }
        brief = nil
        changed()
    }

    func setDiff(_ result: DesignDiffResult?) {
        diff = result
        brief = nil
    }

    var diffPair: (before: DesignImage, after: DesignImage)? {
        guard let after = images[.evidence] else { return nil }
        switch diffBase {
        case .reference: return images[.reference].map { ($0, after) }
        case .previous: return previousCapture.map { ($0, after) }
        }
    }

    /// The numbered list under the images, as one text document.
    var regionList: AttributedString {
        var text = AttributedString()
        for (index, annotation) in annotations.enumerated() {
            var number = AttributedString("\(index + 1)  ")
            number.font = .body.monospacedDigit().bold()
            let note = annotation.note.trimmingCharacters(in: .whitespacesAndNewlines)
            var line = AttributedString("\(annotation.slot.rawValue): \(note.isEmpty ? "no note yet" : note)")
            if annotation.id == selectedAnnotation { line.font = .body.bold() }
            if note.isEmpty { line.foregroundColor = .secondary }
            text += number + line
            if index < annotations.count - 1 { text += AttributedString("\n") }
        }
        return text
    }
}

/// An image with its marked regions. Dragging marks a new region.
struct DesignAnnotationCanvas: View {
    let image: CGImage
    let annotations: [(number: Int, annotation: DesignAnnotation)]
    let selected: UUID?
    let onCreate: (CGRect) -> Void
    let onSelect: (UUID) -> Void
    @State private var dragStart: CGPoint?
    @State private var dragEnd: CGPoint?

    var body: some View {
        Image(decorative: image, scale: 1)
            .resizable()
            .aspectRatio(CGSize(width: image.width, height: image.height), contentMode: .fit)
            .overlay {
                GeometryReader { geometry in
                    let size = geometry.size
                    ZStack(alignment: .topLeading) {
                        Color.clear
                        ForEach(annotations, id: \.annotation.id) { entry in
                            box(entry.annotation.rect, in: size, number: entry.number,
                                selected: entry.annotation.id == selected)
                                .onTapGesture { onSelect(entry.annotation.id) }
                        }
                        if let dragStart, let dragEnd,
                           let rect = DesignRegion.unitRect(from: dragStart, to: dragEnd, in: size) {
                            box(rect, in: size, number: nil, selected: true)
                        }
                    }
                    .contentShape(Rectangle())
                    .gesture(DragGesture(minimumDistance: 3)
                        .onChanged { value in
                            dragStart = value.startLocation
                            dragEnd = value.location
                        }
                        .onEnded { value in
                            if let rect = DesignRegion.unitRect(from: value.startLocation, to: value.location, in: size) {
                                onCreate(rect)
                            }
                            dragStart = nil
                            dragEnd = nil
                        })
                }
            }
            .frame(maxWidth: .infinity, maxHeight: 320)
    }

    private func box(_ rect: CGRect, in size: CGSize, number: Int?, selected: Bool) -> some View {
        let frame = CGRect(x: rect.minX * size.width, y: rect.minY * size.height,
                           width: rect.width * size.width, height: rect.height * size.height)
        return Rectangle()
            .fill(Color.accentColor.opacity(selected ? 0.18 : 0.08))
            .overlay(Rectangle().stroke(Color.accentColor, lineWidth: selected ? 3 : 1.5))
            .overlay(alignment: .topLeading) {
                if let number {
                    Text("\(number)")
                        .font(.caption.monospacedDigit().bold())
                        .foregroundStyle(.white)
                        .padding(.horizontal, 5).padding(.vertical, 1)
                        .background(Color.accentColor)
                        .accessibilityLabel("Region \(number)")
                }
            }
            .frame(width: max(frame.width, 1), height: max(frame.height, 1))
            .offset(x: frame.minX, y: frame.minY)
    }
}

/// What the Design tab needs from the window to capture the screen behind it:
/// leave to the tab the owner came from, and come back afterwards.
struct DesignTabActions {
    let leave: () -> Void
    let returnHere: () -> Void
}

struct DesignPaneView: View {
    @ObservedObject var draft: DesignPaneDraft
    var model: CommandemModel? = nil
    /// The project this tab belongs to. The handoff goes to its chat.
    var project: String? = nil
    var library: DesignLibraryModel? = nil
    var actions: DesignTabActions? = nil
    /// Fixture-only: draws the References picker inline instead of in a popover,
    /// which an off-screen render cannot show.
    var previewPickerOpen = false
    @State private var showPicker = false
    @State private var pickingLibraryImage = false
    @State private var pickingTokens = false
    @State private var persists = true
    @State private var slot: DesignImageSlot = .reference
    @State private var pickingImage = false
    @State private var importTask: Task<Void, Never>?
    @State private var importError: String?
    @State private var projects: [String] = []
    @State private var working = false

    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    imageCards(sideBySide: geometry.size.width >= 540)
                    inlinePicker
                    if let importError {
                        Text(importError)
                            .foregroundStyle(.red)
                            .accessibilityIdentifier("design.importError")
                    }
                    if let status = draft.status {
                        Text(status)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .accessibilityIdentifier("design.status")
                    }
                    regionSection
                    Text("Overall note").font(.headline)
                    TextEditor(text: $draft.note)
                        .accessibilityLabel("Overall note")
                        .accessibilityIdentifier("design.feedback")
                        .scrollContentBackground(.hidden)
                        .frame(minHeight: 70)
                        .padding(6)
                        .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 8))
                    diffSection
                    handoffSection
                    Text(persists
                         ? "This draft is saved on this Mac for this project."
                         : "This project is in a private mode, so this draft is not saved.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .accessibilityIdentifier("design.persistence")
                }
                .padding(20)
            }
        }
        .fileImporter(isPresented: $pickingImage, allowedContentTypes: [.image]) { result in
            importTask?.cancel()
            importError = nil
            switch result {
            case .success(let url):
                let target = slot
                importTask = Task {
                    let image = await Task.detached { Result { try DesignImage.load(url) } }.value
                    guard !Task.isCancelled else { return }
                    switch image {
                    case .success(let value): draft.setImage(value, for: target)
                    case .failure(let error):
                        importError = (error as? DesignImage.ImportError)?.errorDescription ?? "Could not open this image."
                    }
                }
            case .failure:
                importError = "Could not open this image."
            }
        }
        .fileImporter(isPresented: $pickingLibraryImage, allowedContentTypes: [.image]) { result in
            guard case .success(let url) = result, let library else { return }
            Task { await library.addImage(from: url) }
        }
        .fileImporter(isPresented: $pickingTokens, allowedContentTypes: [.json, .plainText, .text, .data]) { result in
            guard case .success(let url) = result, let library else { return }
            Task { await library.addTokens(from: url) }
        }
        .onAppear {
            // Read once: the pane must not re-render on every fleet status poll.
            if let project {
                draft.project = project
                persists = DesignStorage.mayPersist(project: project)
            }
            guard project == nil, let model, projects.isEmpty else { return }
            projects = model.projects.map(\.name)
            if draft.project.isEmpty || !projects.contains(draft.project) { draft.project = projects.first ?? "" }
        }
        .task {
            // Disk reads happen here, off the main actor, never in body.
            await draft.loadSaved()
            await library?.reload()
        }
        .onDisappear { importTask?.cancel() }
    }

    @ViewBuilder private func imageCards(sideBySide: Bool) -> some View {
        if sideBySide {
            HStack(alignment: .top, spacing: 16) {
                imageCard(.reference)
                imageCard(.evidence)
            }
        } else {
            VStack(spacing: 16) {
                imageCard(.reference)
                imageCard(.evidence)
            }
        }
    }

    private func numbered(_ target: DesignImageSlot) -> [(number: Int, annotation: DesignAnnotation)] {
        draft.annotations.enumerated().filter { $0.element.slot == target }
            .map { (number: $0.offset + 1, annotation: $0.element) }
    }

    private func imageCard(_ target: DesignImageSlot) -> some View {
        let image = draft.image(target)
        return VStack(alignment: .leading, spacing: 8) {
            Text(target.rawValue).font(.headline)
            if let image {
                DesignAnnotationCanvas(
                    image: image.thumbnail, annotations: numbered(target), selected: draft.selectedAnnotation,
                    onCreate: { rect in
                        if !draft.addAnnotation(slot: target, rect: rect) {
                            draft.status = "A draft holds up to \(DesignRegion.limit) regions. Remove one to add another."
                        }
                    },
                    onSelect: { draft.selectedAnnotation = $0 })
                    .accessibilityLabel(image.name)
                Text("\(image.name)  \(image.thumbnail.width) x \(image.thumbnail.height) px")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            } else {
                Image(systemName: "photo")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                    .frame(maxWidth: .infinity, minHeight: 100)
            }
            HStack {
                Button(image == nil ? "Choose image…" : "Replace…") {
                    slot = target
                    pickingImage = true
                }
                .accessibilityLabel("Choose \(target.rawValue.lowercased()) image")
                Button("Paste") {
                    if let pasted = DesignImage.fromPasteboard() {
                        draft.setImage(pasted, for: target)
                        draft.status = nil
                    } else {
                        draft.status = "The clipboard holds no image."
                    }
                }
                .accessibilityLabel("Paste \(target.rawValue.lowercased()) image from the clipboard")
                if target == .reference, library != nil {
                    Button("References") { showPicker.toggle() }
                        .accessibilityLabel("Pick a reference from the library")
                        .accessibilityIdentifier("design.references")
                        .popover(isPresented: $showPicker, arrowEdge: .bottom) { referencePicker }
                }
                if target == .evidence, actions != nil {
                    Button(draft.capturing ? "Capturing…" : "Capture this window") { captureWindow() }
                        .disabled(draft.capturing)
                        .help("Leaves this tab, captures the Commandem window, then returns here.")
                }
                if image != nil {
                    Button("Mark whole image") { draft.addAnnotation(slot: target, rect: CGRect(x: 0, y: 0, width: 1, height: 1)) }
                        .disabled(draft.annotations.count >= DesignRegion.limit)
                        .accessibilityLabel("Mark the whole \(target.rawValue.lowercased()) as a region")
                    Button("Remove") { draft.setImage(nil, for: target) }
                        .accessibilityLabel("Remove \(target.rawValue.lowercased()) image")
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 10))
    }

    @ViewBuilder private var referencePicker: some View {
        if let library {
            DesignReferencePickerView(
                library: library, hasReference: draft.image(.reference) != nil,
                use: { item in
                    Task {
                        if let image = await library.load(item) {
                            draft.setImage(image, for: .reference)
                            draft.status = nil
                            showPicker = false
                        } else {
                            draft.status = "That library image could not be opened."
                        }
                    }
                },
                addFile: { pickingLibraryImage = true },
                addCurrent: {
                    if let image = draft.image(.reference) { Task { await library.add(image) } }
                },
                addTokens: { pickingTokens = true })
        }
    }

    @ViewBuilder private var regionSection: some View {
        Text("Regions").font(.headline)
        if draft.annotations.isEmpty {
            Text("Drag on an image to mark a region, then say what is wrong there.")
                .foregroundStyle(.secondary)
        } else {
            Text(draft.regionList)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityIdentifier("design.regions")
            if let id = draft.selectedAnnotation,
               let index = draft.annotations.firstIndex(where: { $0.id == id }) {
                HStack {
                    TextField("Note for region \(index + 1)", text: Binding(
                        get: { draft.annotations.first(where: { $0.id == id })?.note ?? "" },
                        set: { draft.setNote($0, for: id) }))
                        .textFieldStyle(.roundedBorder)
                        .accessibilityIdentifier("design.regionNote")
                    Button("Delete region") { draft.removeAnnotation(id) }
                }
            }
        }
    }

    @ViewBuilder private var inlinePicker: some View {
        if previewPickerOpen { referencePicker.padding(12).background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 10)) }
    }

    @ViewBuilder private var diffSection: some View {
        Text("Compare captures").font(.headline)
        HStack {
            Picker("Compare the build capture with", selection: $draft.diffBase) {
                ForEach(DesignDiffBase.allCases) { Text($0.rawValue).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .frame(maxWidth: 320)
            .accessibilityLabel("Compare the build capture with")
            Button(working ? "Comparing…" : "Compare") { compare() }
                .disabled(working || draft.diffPair == nil)
        }
        .onChange(of: draft.diffBase) { _ in draft.setDiff(nil) }
        if draft.diffPair == nil {
            Text(draft.diffBase == .reference
                 ? "Add a reference and a build capture to compare them."
                 : "A previous capture appears after the build capture is replaced.")
                .foregroundStyle(.secondary)
        }
        if let diff = draft.diff {
            Text(diff.summary).accessibilityIdentifier("design.diffSummary")
            Image(decorative: diff.overlay, scale: 1)
                .resizable()
                .scaledToFit()
                .frame(maxWidth: .infinity, maxHeight: 320)
                .accessibilityLabel("Changed pixels marked on \(diff.afterName)")
            Text("Changed pixels are marked in pink on \"\(diff.afterName)\", compared with \"\(diff.beforeName)\".")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }

    @ViewBuilder private var handoffSection: some View {
        Text("Hand off to a chat").font(.headline)
        if let library { DesignTokensToggle(library: library, draft: draft) }
        HStack {
            if project == nil, !projects.isEmpty {
                Picker("Project", selection: $draft.project) {
                    ForEach(projects, id: \.self) { Text($0).tag($0) }
                }
                .frame(maxWidth: 260)
            }
            Button("Preview handoff") { preview() }
                .disabled(working || (draft.annotations.isEmpty
                                      && draft.note.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty))
        }
        if let brief = draft.brief {
            Text(brief.text)
                .font(.callout.monospaced())
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(10)
                .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 8))
                .accessibilityIdentifier("design.handoffPreview")
            if !brief.crops.isEmpty {
                HStack(alignment: .top, spacing: 8) {
                    ForEach(Array(brief.crops.enumerated()), id: \.offset) { index, crop in
                        Image(decorative: crop, scale: 1)
                            .resizable()
                            .scaledToFit()
                            .frame(maxWidth: 96, maxHeight: 72)
                            .border(Color.primary.opacity(0.2))
                            .accessibilityLabel("Attached image for region \(index + 1)")
                    }
                }
            }
            HStack {
                Button("Put in \(draft.project.isEmpty ? "chat" : draft.project) chat") { stage(brief) }
                    .keyboardShortcut(.defaultAction)
                    .disabled(model == nil || draft.project.isEmpty)
                Text("Nothing is sent from here. The text and \(brief.images.count) image\(brief.images.count == 1 ? "" : "s") go into the chat box, where you review and press Send.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        } else {
            Text("Preview shows the exact text and cropped images before anything reaches a chat.")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }

    private func compare() {
        guard let pair = draft.diffPair else { return }
        working = true
        Task {
            let result = await Task.detached { DesignDiff.compare(before: pair.before, after: pair.after) }.value
            draft.setDiff(result)
            if result == nil { draft.status = "Could not compare these images." }
            working = false
        }
    }

    private func preview() {
        let note = draft.note, annotations = draft.annotations, diff = draft.diff
        let wantsTokens = draft.includeTokens
        var images: [DesignImageSlot: DesignImage] = [:]
        for target in DesignImageSlot.allCases { images[target] = draft.image(target) }
        working = true
        Task {
            // Cropping and PNG encoding stay off the main thread.
            let tokens: (name: String, text: String)? = wantsTokens ? await library?.tokensText() : nil
            let brief = await Task.detached {
                DesignHandoff.brief(note: note, annotations: annotations, images: images, diff: diff, tokens: tokens)
            }.value
            draft.brief = brief
            working = false
        }
    }

    private func stage(_ brief: DesignBrief) {
        guard let model, !draft.project.isEmpty else { return }
        let project = draft.project
        DesignHandoff.stage(brief, in: ChatRegistry.shared.chat(for: project))
        ChatRegistry.shared.viewState(for: project).tab = .chat
        model.navigate(to: project, reason: "design handoff")
        model.flash("Design handoff is in \(project)'s chat box. Review and send.")
    }

    private func captureWindow() {
        guard let actions, !draft.capturing else { return }
        let draft = draft
        draft.capturing = true
        draft.status = nil
        // Owned by the draft's lifetime, not the view's: the pane closes mid-capture.
        Task { @MainActor in
            let name = DesignCapture.name()
            let outcome = await DesignCapture.windowBehindPane(
                close: { actions.leave() },
                settle: { try? await Task.sleep(nanoseconds: 450_000_000) },
                capture: { try WindowSelfCapture.captureLatest().url },
                load: { url in DesignImage(name: name, thumbnail: try DesignImage.load(url).thumbnail) },
                reopen: { actions.returnHere() })
            switch outcome {
            case .success(let image): draft.setImage(image, for: .evidence)
            case .failure(let error): draft.status = "Capture failed: \(error.localizedDescription)"
            }
            draft.capturing = false
        }
    }
}
