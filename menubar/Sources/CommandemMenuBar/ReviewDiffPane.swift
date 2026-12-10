import AppKit
import SwiftUI

// Review redesign lane C (spec: orchestration/evidence/review-redesign-spec.md
// sections 2, 3, 5C). One component for both scopes: item list | file list |
// diff, an evidence block above the diff and a fixed action bar.
//
// Render rules (CLAUDE.md, docs/render-performance.md): each scrolled region
// is ONE NSTextView in its own NSScrollView; selection is a background
// attribute on a line range; no ForEach of rows anywhere; colors are NSColor;
// the diff document holds one file at a time; no preference write per key.

// MARK: - Layout

enum ReviewDiffLayout: Equatable {
    case threeColumn   // >= 1100: items 260 | files 200 | diff
    case twoColumn     // 760...1099: items 240 | diff, file header stepper
    case itemsOnly     // < 760: items; Return opens the diff, Esc goes back

    static func forWidth(_ width: CGFloat) -> ReviewDiffLayout {
        if width >= 1100 { return .threeColumn }
        if width >= 760 { return .twoColumn }
        return .itemsOnly
    }
}

// MARK: - Keys

enum ReviewDiffKeyEvent: Equatable {
    case model(ReviewKey)
    case focusDiff
    case back
}

enum ReviewDiffKeyRouter {
    /// Pure. No single key merges or rejects; a text field in focus disables
    /// every key; any modifier (Cmd, Ctrl, Option) passes the event through.
    static func event(chars: String, modifiers: NSEvent.ModifierFlags,
                      textInputFocused: Bool) -> ReviewDiffKeyEvent? {
        guard !textInputFocused,
              modifiers.intersection([.command, .control, .option]).isEmpty else { return nil }
        switch chars {
        case "j": return .model(.nextItem)
        case "k": return .model(.prevItem)
        case "n": return .model(.nextFile)
        case "p": return .model(.prevFile)
        case "u": return .model(.unified)
        case "s": return .model(.split)
        case "\r", "\u{3}": return .focusDiff
        case "\u{1b}": return .back
        default: return nil
        }
    }
}

// MARK: - Input

struct ReviewDiffPaneItem: Identifiable, Equatable {
    var id: String
    var project: String
    var headline: String
    var age: String
    var stat: String
    var trustState: String?
    var trustLabel: String
    var knownBy: String
    var agentSays: String? = nil
    var mission: String? = nil
    /// False for an unknown-state branch: listed, but without Merge.
    var canMerge: Bool = true
    /// Set when trust_state is not "verified": says which half is missing.
    var missingHalf: String? = nil

    var listItem: ReviewListItem {
        ReviewListItem(id: id, project: project, headline: headline, age: age, stat: stat, trustState: trustState)
    }
}

enum ReviewDiffContent: Equatable {
    case loading
    case ready(BranchDiff)
    case error(String)
    case branchGone
}

struct ReviewDiffActions {
    var merge: (String) -> Void = { _ in }
    var reject: (String) -> Void = { _ in }
    var retry: (String) -> Void = { _ in }
    var debrief: (String) -> Void = { _ in }
}

// MARK: - Pane

struct ReviewDiffPane: View {
    @Environment(\.colorScheme) private var scheme
    let items: [ReviewDiffPaneItem]
    let content: ReviewDiffContent
    @Binding var selection: ReviewSelection
    var countLine: NSAttributedString? = nil
    /// Shown instead of the panes when there is nothing to decide.
    var emptyLine: String? = nil
    /// The designed empty state (icon, reason, next action); wins over `emptyLine`.
    var emptyState: ReviewEmptyState? = nil
    var emptyAction: () -> Void = {}
    var actions = ReviewDiffActions()
    /// Test and snapshot seam: the width the layout is chosen from. nil reads
    /// the real container width.
    var forcedWidth: CGFloat? = nil
    @State private var diffOpen = false

    private var selectedItem: ReviewDiffPaneItem? {
        items.first { $0.id == selection.item } ?? items.first
    }
    private var files: [BranchDiffFile] {
        if case .ready(let d) = content { return d.files }
        return []
    }

    var body: some View {
        let _ = RenderWatch.tick("ReviewDiffPane")
        GeometryReader { geo in
            let layout = ReviewDiffLayout.forWidth(forcedWidth ?? geo.size.width)
            ReviewKeyContainer(onKey: handle) {
                VStack(spacing: 0) {
                    if let countLine, countLine.length > 0 {
                        ReviewTextRegion(text: countLine).frame(height: 28)
                        Divider()
                    }
                    if let emptyState {
                        VStack(spacing: Space.sm) {
                            Image(systemName: emptyState.icon).font(.system(size: 28)).foregroundStyle(.secondary)
                            Text(emptyState.line).font(.system(size: 13)).foregroundStyle(.secondary)
                                .multilineTextAlignment(.center)
                            Button(emptyState.actionLabel, action: emptyAction).controlSize(.small)
                        }
                        .padding(Space.md)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else if let emptyLine {
                        Text(emptyLine).font(.system(size: 13)).foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else {
                        columns(layout)
                    }
                    Divider()
                    actionBar
                }
            }
        }
    }

    @ViewBuilder
    private func columns(_ layout: ReviewDiffLayout) -> some View {
        switch layout {
        case .threeColumn:
            HStack(spacing: 0) {
                itemRegion.frame(width: 260)
                Divider()
                fileRegion.frame(width: 200)
                Divider()
                diffColumn(showStepper: false)
            }
        case .twoColumn:
            HStack(spacing: 0) {
                itemRegion.frame(width: 240)
                Divider()
                diffColumn(showStepper: true)
            }
        case .itemsOnly:
            if diffOpen { diffColumn(showStepper: true) } else { itemRegion }
        }
    }

    private var itemRegion: some View {
        ReviewTextRegion(text: ReviewDiffDocument.items(items.map(\.listItem), selected: selectedItem?.id),
                         onLineClick: { line in
            guard items.indices.contains(line / 3) else { return }
            selection.item = items[line / 3].id; selection.file = 0
        })
    }

    private var fileRegion: some View {
        ReviewTextRegion(text: ReviewDiffDocument.files(files, selected: selection.file),
                         onLineClick: { line in
            if files.indices.contains(line) { selection.file = line }
        })
    }

    private func diffColumn(showStepper: Bool) -> some View {
        VStack(spacing: 0) {
            if let item = selectedItem { evidenceBlock(item); Divider() }
            fileHeader(showStepper: showStepper)
            ReviewTextRegion(text: ReviewDiffPaneDocs.diff(content, file: selection.file,
                                                       mode: selection.mode, dark: scheme == .dark))
        }
        .frame(maxWidth: .infinity)
    }

    private func evidenceBlock(_ item: ReviewDiffPaneItem) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(item.trustLabel).font(.system(size: 13, weight: .semibold))
            Text(item.knownBy).font(.system(size: 12)).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if let missing = item.missingHalf {
                Text(missing).font(.system(size: 12)).foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let says = item.agentSays {
                Text("Agent says: \(says)").font(.system(size: 12)).foregroundStyle(.secondary)
                    .lineLimit(3)
            }
            HStack(spacing: 10) {
                if let mission = item.mission {
                    Text("Mission \(mission)").font(.system(size: 12)).foregroundStyle(.secondary)
                }
                Spacer()
                Button("Open Debrief") { actions.debrief(item.id) }
                    .buttonStyle(.link).font(.system(size: 12))
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 12).padding(.vertical, 8)
    }

    private func fileHeader(showStepper: Bool) -> some View {
        HStack(spacing: 8) {
            if let file = files.indices.contains(selection.file) ? files[selection.file] : nil {
                if showStepper {
                    Text("file \(selection.file + 1) of \(files.count)").foregroundStyle(.secondary)
                }
                Text(file.path).fontWeight(.semibold).lineLimit(1).truncationMode(.middle)
                Text("+\(file.additions) -\(file.deletions)").foregroundStyle(.secondary)
            }
            Spacer()
            Picker("", selection: Binding(get: { selection.mode },
                                         set: { selection.mode = $0 })) {
                Text("Unified").tag(ReviewDiffMode.unified)
                Text("Split").tag(ReviewDiffMode.split)
            }
            .pickerStyle(.segmented).labelsHidden().frame(width: 130)
        }
        .font(.system(size: 12))
        .padding(.horizontal, 12).padding(.vertical, 5)
    }

    /// Fixed at the pane bottom, never scrolled.
    private var actionBar: some View {
        HStack(spacing: 10) {
            Spacer()
            let id = selectedItem?.id
            Button("Merge") { if let id { actions.merge(id) } }
                .disabled(id == nil || selectedItem?.canMerge == false)
            Button("Reject") { if let id { actions.reject(id) } }.disabled(id == nil)
            Button("Retry") { if let id { actions.retry(id) } }.disabled(id == nil)
            Button("Debrief") { if let id { actions.debrief(id) } }.disabled(id == nil)
            Text("j/k n/p u/s").font(.system(size: 11)).foregroundStyle(.tertiary)
        }
        .padding(.horizontal, 12).padding(.vertical, 8)
    }

    private func handle(_ event: ReviewDiffKeyEvent) {
        switch event {
        case .model(let key):
            selection = ReviewDiffModel.reduce(selection, key: key, itemIDs: items.map(\.id),
                                               fileCount: files.count)
        case .focusDiff: diffOpen = true
        case .back: diffOpen = false
        }
    }
}

// MARK: - One scrolled region = one NSTextView in its own NSScrollView

final class ReviewRegionTextView: NSTextView {
    var onLineClick: ((Int) -> Void)?

    override func mouseDown(with event: NSEvent) {
        if let onLineClick, let lm = layoutManager, let tc = textContainer {
            let p = convert(event.locationInWindow, from: nil)
            let origin = textContainerOrigin
            let glyph = lm.glyphIndex(for: NSPoint(x: p.x - origin.x, y: p.y - origin.y), in: tc)
            let char = lm.characterIndexForGlyph(at: glyph)
            let ns = string as NSString
            var line = 0
            ns.enumerateSubstrings(in: NSRange(location: 0, length: min(char, ns.length)),
                                   options: [.byLines, .substringNotRequired]) { _, r, enclosing, _ in
                if NSMaxRange(enclosing) <= char { line += 1 }
            }
            onLineClick(line)
        }
        super.mouseDown(with: event)
    }

    override func keyDown(with event: NSEvent) {
        var v: NSView? = superview
        while let cur = v {
            if let c = cur as? ReviewKeyContainerView, c.route(event) { return }
            v = cur.superview
        }
        super.keyDown(with: event)
    }
}

struct ReviewTextRegion: NSViewRepresentable {
    let text: NSAttributedString
    var onLineClick: ((Int) -> Void)? = nil

    final class Coordinator { var last: NSAttributedString? }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 6
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let tv = ReviewRegionTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 0, height: 4)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = [.width]
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true
        scroll.drawsBackground = false
        scroll.autohidesScrollers = true
        scroll.documentView = tv
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let tv = scroll.documentView as? ReviewRegionTextView else { return }
        tv.onLineClick = onLineClick
        guard context.coordinator.last?.isEqual(to: text) != true else { return }
        context.coordinator.last = text
        tv.textStorage?.setAttributedString(text)
    }
}

// MARK: - Key container (the one place keys are handled)

final class ReviewKeyContainerView: NSView {
    var onKey: (ReviewDiffKeyEvent) -> Void = { _ in }
    override var acceptsFirstResponder: Bool { true }

    /// True when the event was a review key and was handled.
    func route(_ event: NSEvent) -> Bool {
        let responder = window?.firstResponder
        let typing = (responder as? NSTextView).map { $0.isEditable || $0.isFieldEditor } ?? false
            || responder is NSTextField
        guard event.type == .keyDown,
              let chars = event.charactersIgnoringModifiers,
              let key = ReviewDiffKeyRouter.event(chars: chars, modifiers: event.modifierFlags,
                                                  textInputFocused: typing) else { return false }
        onKey(key)
        return true
    }

    override func keyDown(with event: NSEvent) {
        if !route(event) { super.keyDown(with: event) }
    }
}

struct ReviewKeyContainer<Content: View>: NSViewRepresentable {
    let onKey: (ReviewDiffKeyEvent) -> Void
    @ViewBuilder let content: () -> Content

    func makeNSView(context: Context) -> ReviewKeyContainerView {
        let view = ReviewKeyContainerView()
        let host = NSHostingView(rootView: content())
        host.translatesAutoresizingMaskIntoConstraints = false
        // The host fills the container; it must not report its own ideal height as a minimum, or a tall
        // document pushes the fixed action bar out of the pane (seen when the pane sits in a chrome).
        host.sizingOptions = []
        view.addSubview(host)
        NSLayoutConstraint.activate([
            host.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            host.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            host.topAnchor.constraint(equalTo: view.topAnchor),
            host.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
        return view
    }

    func updateNSView(_ view: ReviewKeyContainerView, context: Context) {
        view.onKey = onKey
        (view.subviews.first as? NSHostingView<Content>)?.rootView = content()
    }
}

// MARK: - Documents the pane owns (states lane B's builders do not cover)

enum ReviewDiffPaneDocs {
    /// Snapshot control: when set the diff document is empty, so a case that
    /// asserts diff ink must fail.
    nonisolated(unsafe) static var plantBlankDocument = false

    static func diff(_ content: ReviewDiffContent, file index: Int, mode: ReviewDiffMode,
                     dark: Bool) -> NSAttributedString {
        func note(_ s: String) -> NSAttributedString {
            NSAttributedString(string: s + "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 12), .foregroundColor: NSColor.systemOrange])
        }
        func firstLine(_ s: String) -> String { s.split(separator: "\n").first.map(String.init) ?? s }
        if plantBlankDocument { return NSAttributedString(string: "") }
        switch content {
        case .loading: return note("Reading the diff...")
        case .branchGone: return note("Branch no longer exists.")
        case .error(let why): return note("Diff could not be read: \(firstLine(why))")
        case .ready(let diff):
            if !diff.error.isEmpty { return note("Diff could not be read: \(firstLine(diff.error))") }
            guard diff.files.indices.contains(index) else { return note("No files changed.") }
            let doc = NSMutableAttributedString()
            if mode == .split { doc.append(note("Side by side is not available in this build; showing unified.")) }
            doc.append(ReviewDiffDocument.file(diff.files[index], mode: mode, dark: dark))
            return doc
        }
    }
}
