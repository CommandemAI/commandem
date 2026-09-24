import AppKit
import SwiftUI

// PaneContent is what a pane hosts. Phase 1 made each pane an independent
// (project, view); Phase 2 generalizes the *content* itself: a pane can show a
// project's detail (its tabs) OR a standalone artifact -- starting with an
// image preview, for reviewing screenshots, mockups, and diagrams alongside the
// code/chat. The enum is the extension point: `.file`, `.web`, etc. slot in here
// without re-plumbing the split.
// Hashable so the pane can serve as (part of) an IsolatedHost identity key —
// the encoded string can't do that job because a transient .image encodes ""
// (two different image previews would collide and the pane would not retarget).
enum PaneContent: Equatable, Hashable {
    case project(String)        // project name -> ProjectDetailView (with its tabs)
    case image(URL)             // a standalone image preview
    case file(String, String)   // (project, relativePath) -> FilePaneView, from the
                                // sidebar file browser

    // encoded / init?(encoded:) serialize a pane to a string so the window can
    // persist the second pane across a relaunch (a \u{1} separator can't appear
    // in a project name). A transient image preview is deliberately NOT persisted
    // (restoring a stale screenshot on launch would be surprising) -> "".
    var encoded: String {
        switch self {
        case .project(let n):      return "project\u{1}\(n)"
        case .file(let p, let rel): return "file\u{1}\(p)\u{1}\(rel)"
        case .image:               return ""
        }
    }

    init?(encoded: String) {
        let parts = encoded.components(separatedBy: "\u{1}")
        switch parts.first {
        case "project" where parts.count == 2:
            self = .project(parts[1])
        case "file" where parts.count == 3:
            self = .file(parts[1], parts[2])
        default:
            return nil
        }
    }
}

// ImagePaneView previews an image inside a pane and offers the review actions
// that make it useful next to a chat/diff: reveal it in Finder, or analyze it
// with Claude (`commandem analyze`). The image loads off the main thread so a
// large screenshot can't stall the UI -- an image pane is otherwise STATIC
// (no streaming), so it adds no layout-cascade pressure to the split.
struct ImagePaneView: View {
    let url: URL
    var commandemPath: String?
    var onClose: () -> Void

    @State private var image: NSImage?
    @State private var loadError = false
    @State private var analyzing = false
    @State private var analysis: String?
    @State private var analysisFailed = false
    @State private var saveError: String?
    // Zoom: the header buttons send a command; the token makes a repeated
    // press re-apply. `zoom` is only the % label, reported back when a zoom
    // settles (never per frame).
    @State private var zoomCommand: ZoomCommand?
    @State private var zoomToken = 0
    @State private var zoom: CGFloat = 1

    var body: some View {
        VStack(spacing: 0) {
            header
            if let analysis {
                Divider()
                ScrollView {
                    Text(analysisFailed ? "Analysis failed: \(analysis)"
                         : String(DisplaySlice.head(analysis, cap: 16 * 1024).shown))  // audit #20
                        .font(.callout).textSelection(.enabled)
                        .foregroundStyle(analysisFailed ? AnyShapeStyle(.red) : AnyShapeStyle(.primary))
                        .frame(maxWidth: .infinity, alignment: .leading).padding(Space.sm)
                }
                .frame(maxHeight: 180)  // bounded-scroller: single Text, 16KB display slice
            }
            Divider()
            preview
        }
        .task(id: url) { await load() }
        .alert("Couldn't save image", isPresented: Binding(
            get: { saveError != nil }, set: { if !$0 { saveError = nil } })) {
            Button("OK") { saveError = nil }
        } message: {
            Text(saveError ?? "Unknown error")
        }
    }

    private var header: some View {
        HStack(spacing: 6) {
            Image(systemName: "photo").foregroundStyle(.secondary)
            Text(url.lastPathComponent)
                .font(.caption).lineLimit(1).truncationMode(.middle)
            Spacer()
            if image != nil {
                zoomButton("minus.magnifyingglass", "Zoom out", .zoomOut)
                Button { send(.fit) } label: {
                    Text("\(Int((zoom * 100).rounded()))%").font(.caption.monospacedDigit())
                        .frame(minWidth: 36)
                }
                .buttonStyle(.borderless).help("Fit to pane (double-click the image to toggle 100%)")
                .accessibilityLabel("Zoom \(Int((zoom * 100).rounded())) percent, fit to pane")
                zoomButton("1.magnifyingglass", "Actual size", .actual)
                zoomButton("plus.magnifyingglass", "Zoom in", .zoomIn)
                Divider().frame(height: 12)
            }
            Button { NSWorkspace.shared.activateFileViewerSelecting([url]) } label: {
                Image(systemName: "folder")
            }
            .buttonStyle(.borderless).help("Reveal in Finder")
            .accessibilityLabel("Reveal in Finder")
            Button { saveCopy() } label: {
                Image(systemName: "square.and.arrow.down")
            }
            .buttonStyle(.borderless).help("Save a Copy…")
            .accessibilityLabel("Save a copy of image")
            Button { analyze() } label: {
                if analyzing { ProgressView().controlSize(.small) }
                else { Image(systemName: "sparkles") }
            }
            .buttonStyle(.borderless).disabled(analyzing)
            .help("Analyze this image with Claude (commandem analyze; spends quota)")
            .accessibilityLabel("Analyze image with Claude")
            Button { onClose() } label: { Image(systemName: "xmark.circle.fill") }
                .buttonStyle(.borderless).help("Close pane")
                .accessibilityLabel("Close pane")
        }
        .padding(.horizontal, Space.sm).padding(.vertical, Space.xs).themedSurface(.surface, fallback: .bar)
    }

    @ViewBuilder private var preview: some View {
        if let image {
            ZoomableImageView(image: image, command: zoomCommand, commandToken: zoomToken,
                              onZoom: { value in if abs(value - zoom) > 0.001 { zoom = value } })
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if loadError {
            VStack(spacing: 6) {
                Image(systemName: "photo.badge.exclamationmark")
                    .font(.title).foregroundStyle(.secondary)
                Text("Couldn't load image").font(.caption).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func zoomButton(_ symbol: String, _ label: String, _ command: ZoomCommand) -> some View {
        Button { send(command) } label: { Image(systemName: symbol) }
            .buttonStyle(.borderless).help(label).accessibilityLabel(label)
    }

    private func send(_ command: ZoomCommand) {
        zoomCommand = command
        zoomToken &+= 1
    }

    private func load() async {
        let u = url
        let img = await Task.detached(priority: .userInitiated) {
            NSImage(contentsOf: u)
        }.value
        if let img { image = img } else { loadError = true }
    }

    private func analyze() {
        guard !analyzing else { return }
        analyzing = true
        analysis = nil
        Task {
            let res = await CommandemExec.capture(commandemPath: commandemPath, ["analyze", url.path])
            analyzing = false
            analysisFailed = !res.ok
            let text = (res.ok ? res.output : res.combined)
                .trimmingCharacters(in: .whitespacesAndNewlines)
            analysis = text.isEmpty ? (res.ok ? "(no output)" : "the analyze command failed") : text
        }
    }

    private func saveCopy() {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = url.lastPathComponent
        guard panel.runModal() == .OK, let destination = panel.url else { return }
        do {
            if FileManager.default.fileExists(atPath: destination.path) {
                try FileManager.default.removeItem(at: destination)
            }
            try FileManager.default.copyItem(at: url, to: destination)
        } catch {
            saveError = error.localizedDescription
        }
    }
}
