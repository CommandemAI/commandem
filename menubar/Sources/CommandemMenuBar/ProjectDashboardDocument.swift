import AppKit
import SwiftUI

/// Presentation only. Callers supply identity, ordered facts and route admission.
/// No wire decoding, source joins, preferences, resource loading or dispatch authority.
struct ProjectDashboardDocument: NSViewRepresentable {
    struct Key: Hashable {
        let bytes: Data
        init(_ value: String) { bytes = Data(value.utf8) }
        var usable: Bool { !bytes.isEmpty && bytes.count <= 256 }
        fileprivate var token: String {
            bytes.base64EncodedString().replacingOccurrences(of: "+", with: "-")
                .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
        }
    }
    enum Section: String, CaseIterable, Hashable {
        case needsYou, tracker, nowNext, news, health
        var title: String {
            switch self {
            case .needsYou: return "Needs you"
            case .tracker: return "Agent tracker"
            case .nowNext: return "Now / Next"
            case .news: return "Project news"
            case .health: return "Health"
            }
        }
        var limit: Int {
            switch self {
            case .needsYou: return 5
            case .tracker: return 8
            case .nowNext: return 4 // One current plus three next presentation blocks.
            case .news: return 5
            case .health: return 3
            }
        }
    }
    enum Role { case body, secondary, warning }
    struct Action {
        let id: Key
        let title: String
        let enabled: Bool
        let unavailableReason: String?
    }
    struct Block {
        let id: Key
        let text: String
        let role: Role
        var action: Action? = nil
        /// The first line is the row's title; render it with stronger weight.
        var emphasizeFirstLine: Bool = false
    }
    struct SectionInput {
        let section: Section
        let blocks: [Block]
    }
    struct Input {
        let project: Key
        /// Equality token supplied by the caller; changed presentation needs a new token.
        let publication: Key
        let sections: [SectionInput]
    }
    struct Style {
        let key: Key
        let body: NSFont
        let heading: NSFont
        let primary: NSColor
        let secondary: NSColor
        let warning: NSColor
        let link: NSColor
    }
    struct Invocation: Equatable {
        let project: Key
        let publication: Key
        let section: Section
        let block: Key
        let action: Key
    }
    struct BlockKey: Hashable {
        let section: Section
        let supplied: Key
    }
    struct Rendered {
        let text: NSAttributedString
        let ranges: [BlockKey: NSRange]
        let routes: [URL: Invocation]
        let omittedBlocks: Int
    }
    /// Explicit local reading command, issued by the owner only on query/step
    /// events. Never construct a fresh ID from an ordinary render update.
    struct FindRequest {
        let id: UUID
        let issuer: UUID
        let revision: UInt64
        let project: Key
        let query: String
        let step: Int
    }
    static let fieldByteLimit = 1536
    static func blockByteLimit(for section: Section) -> Int {
        section == .tracker ? 2560 : fieldByteLimit
    }
    static let documentByteLimit = 64 * 1024
    static let maximumSectionInputs = 32
    let input: Input
    let style: Style
    var onAction: (Invocation) -> Void
    var onFind: (() -> Void)? = nil
    var findRequest: FindRequest? = nil

    /// Physical scalar bound; does not scan an arbitrarily large combining grapheme.
    static func bounded(_ value: String, bytes: Int) -> String {
        var result = "", used = 0
        for scalar in value.unicodeScalars {
            let value = scalar.value
            let count = value <= 0x7F ? 1 : value <= 0x7FF ? 2 : value <= 0xFFFF ? 3 : 4
            guard used + count <= bytes else { break }
            used += count
            if scalar.value == 0 || (scalar.value < 32 && scalar.value != 10 && scalar.value != 9) {
                result.append(" ")
            } else { result.unicodeScalars.append(scalar) }
        }
        return result
    }

    @MainActor
    static func render(_ input: Input, style: Style, deliveryToken: Key = Key("unmounted"),
                       deliveryRevision: UInt64 = 0) -> Rendered {
        let output = NSMutableAttributedString(string: "")
        var ranges: [BlockKey: NSRange] = [:], routes: [URL: Invocation] = [:]
        var omitted = 0
        let safeSections = Array(input.sections.prefix(maximumSectionInputs))
        // Deliberate hierarchy inside the one-document model: headings get air
        // above and a tight gap below; rows are separated, with their title
        // line heavier; secondary notes are one point smaller.
        func paragraph(before: CGFloat, after: CGFloat) -> NSMutableParagraphStyle {
            let p = NSMutableParagraphStyle()
            // Inner padding: the card adds its own indent; this keeps text well clear of the border.
            p.firstLineHeadIndent = 8; p.headIndent = 8; p.tailIndent = -8
            p.paragraphSpacingBefore = before; p.paragraphSpacing = after
            p.lineBreakMode = .byWordWrapping
            return p
        }
        let manager = NSFontManager.shared
        let titleFont = manager.convert(style.body, toHaveTrait: .boldFontMask)
        let noteFont = NSFont(descriptor: style.body.fontDescriptor, size: max(9, style.body.pointSize - 1)) ?? style.body
        let headingFont = style.heading
        func append(_ text: String, font: NSFont, color: NSColor, link: URL? = nil,
                    before: CGFloat = 0, after: CGFloat = 8) {
            var attributes: [NSAttributedString.Key: Any] = [
                .font: font, .foregroundColor: color, .paragraphStyle: paragraph(before: before, after: after)
            ]
            if let link { attributes[.link] = link }
            output.append(NSAttributedString(string: text, attributes: attributes))
        }
        for section in Section.allCases {
            // A thin spacer OUTSIDE the card separates the groups; the heading sits inside it.
            if output.length > 0 {
                output.append(NSAttributedString(string: "\n", attributes: [.font: NSFont.systemFont(ofSize: 8)]))
            }
            let cardStart = output.length
            output.append(NSAttributedString(string: "\n", attributes: [.font: NSFont.systemFont(ofSize: 5)]))
            append(section.title + "\n", font: headingFont, color: style.primary, before: 0, after: 6)
            // Duplicate section containers are ambiguous, not an opportunity to join facts.
            let containers = safeSections.filter { $0.section == section }
            guard containers.count == 1, let container = containers.first else {
                append(containers.isEmpty ? "Presentation not supplied\n" : "Presentation identity is ambiguous\n",
                       font: style.body, color: style.secondary)
                continue
            }
            let blocks = Array(container.blocks.prefix(section.limit))
            let counts = Dictionary(grouping: blocks, by: \.id).mapValues(\.count)
            for block in blocks {
                let start = output.length
                let text = bounded(block.text, bytes: blockByteLimit(for: section))
                let color: NSColor
                switch block.role {
                case .body: color = style.primary
                case .secondary: color = style.secondary
                case .warning: color = style.warning
                }
                let isNote = block.role == .secondary || block.role == .warning
                if block.emphasizeFirstLine, let split = text.firstIndex(of: "\n") {
                    append(String(text[..<split]) + "\n", font: titleFont, color: color, before: 6, after: 0)
                    // One paragraph for the detail lines (line separators), so only the row gap is wide.
                    let rest = String(text[text.index(after: split)...]).replacingOccurrences(of: "\n", with: "\u{2028}")
                    append(rest + "\n", font: style.body, color: block.role == .body ? style.secondary : color, after: 8)
                } else if block.emphasizeFirstLine {
                    append(text + "\n", font: titleFont, color: color, before: 6, after: 8)
                } else if !text.isEmpty {
                    append(text + "\n", font: isNote ? noteFont : style.body, color: color, after: isNote ? 6 : 8)
                }
                if text.utf8.count < block.text.utf8.count {
                    append("Display excerpt; open the full destination for more\n", font: style.body, color: style.secondary)
                }
                let unique = block.id.usable && counts[block.id] == 1
                if let action = block.action {
                    let title = bounded(action.title, bytes: 128)
                    let available = input.project.usable && input.publication.usable && unique
                        && action.id.usable && action.enabled && action.unavailableReason == nil
                    if available, !title.isEmpty,
                       let url = URL(string: "project-dashboard-action://local/\(input.project.token)/\(input.publication.token)/\(deliveryToken.token)/\(deliveryRevision)/\(section.rawValue)/\(block.id.token)/\(action.id.token)") {
                        append(title + "\n", font: style.body, color: style.link, link: url)
                        routes[url] = Invocation(project: input.project, publication: input.publication,
                                                 section: section, block: block.id, action: action.id)
                    } else {
                        let reason = bounded(action.unavailableReason ?? "Exact route is unavailable", bytes: 256)
                        append((title.isEmpty ? "Action" : title) + " · Unavailable: "
                               + (reason.isEmpty ? "Exact route is unavailable" : reason) + "\n",
                               font: style.body, color: style.secondary)
                    }
                }
                if unique {
                    ranges[BlockKey(section: section, supplied: block.id)] = NSRange(location: start, length: output.length - start)
                }
            }
            let hidden = max(0, container.blocks.count - blocks.count)
            omitted += hidden
            if hidden > 0 {
                append("\(hidden) more not shown; open the full view\n",
                       font: style.body, color: style.secondary)
            }
            let warns = blocks.contains { $0.role == .warning }
            let items = blocks.contains { $0.emphasizeFirstLine } && section == .needsYou
            output.append(NSAttributedString(string: "\n", attributes: [.font: NSFont.systemFont(ofSize: 5)]))
            DocDecor.applyCard(output, CardDecoration(
                fill: NSColor.labelColor.withAlphaComponent(0.045),
                stroke: NSColor.separatorColor.withAlphaComponent(0.5),
                edge: warns ? style.warning : (items ? style.link : nil)),
                range: NSRange(location: cardStart, length: output.length - cardStart))
        }
        if input.sections.count > maximumSectionInputs {
            append("Additional presentation containers not displayed\n", font: style.body, color: style.secondary)
        }
        // 25 bounded blocks, five headings and fixed disclosure lines fit independently
        // of arbitrary input length. This is an output invariant, not a wire cap.
        precondition(output.string.utf8.count <= documentByteLimit)
        return Rendered(text: NSAttributedString(attributedString: output), ranges: ranges,
                        routes: routes, omittedBlocks: omitted)
    }

    final class TextView: NSTextView {
        var localFind: (() -> Void)?
        override func performFindPanelAction(_ sender: Any?) { localFind?() }
        override func performKeyEquivalent(with event: NSEvent) -> Bool {
            guard let localFind, event.type == .keyDown,
                  FindShortcutController.isCommandF(event) else { return super.performKeyEquivalent(with: event) }
            guard let window, event.windowNumber == window.windowNumber,
                  window.firstResponder === self, window.attachedSheet == nil else { return false }
            localFind(); return true
        }
    }
    final class ScrollView: NSScrollView {
        var afterLayout: (() -> Void)?
        var beforeResize: (() -> Void)?
        override func setFrameSize(_ newSize: NSSize) { beforeResize?(); super.setFrameSize(newSize) }
        override func layout() { super.layout(); afterLayout?() }
    }
    @MainActor
    final class Coordinator: NSObject, NSTextViewDelegate {
        struct Pin { let block: BlockKey; let offset: Int }
        struct Anchor { let block: BlockKey; let characterOffset: Int; let offset: CGFloat }
        private(set) var rendered: Rendered?
        private(set) var project: Key?
        private(set) var publication: Key?
        private var styleKey: Key?
        // Transient mount nonce, never a project/lane/news/entity identity.
        private let deliveryToken = Key(UUID().uuidString)
        private var epoch: UInt64 = 0
        private var retired = false
        private var updatingLayout = false
        private var layoutWidth: CGFloat = -1
        private var pendingResizeAnchor: Anchor?
        private weak var ownedScroll: ScrollView?
        private var onAction: ((Invocation) -> Void)?
        private(set) var findQuery = ""
        private(set) var activeFind: Pin?
        private(set) var findRanges: [NSRange] = []
        // Fixed-size per-owner sequencing. UUID identifies a command; revision
        // orders its once-only decision. No receipt collection grows per intent.
        private(set) var findIssuer: UUID?
        private(set) var findHighWater: UInt64 = 0
        private(set) var lastFindRequestID: UUID?

        func attach(_ scroll: ScrollView) {
            guard !retired, ownedScroll == nil else { return }
            epoch &+= 1
            ownedScroll = scroll
            scroll.beforeResize = { [weak self, weak scroll] in
                guard let self, let scroll, !self.updatingLayout, !self.retired else { return }
                self.pendingResizeAnchor = self.captureAnchor(in: scroll)
            }
            scroll.afterLayout = { [weak self, weak scroll] in
                guard let self, let scroll else { return }
                self.resizeIfNeeded(scroll)
            }
        }
        private func pin(_ offset: Int, in document: Rendered, previous: Bool = false) -> Pin? {
            let ordered = document.ranges.sorted { $0.value.location < $1.value.location }
            if previous, let row = ordered.last(where: { $0.value.location < offset && NSMaxRange($0.value) >= offset }) {
                return Pin(block: row.key, offset: offset - row.value.location)
            }
            guard let row = ordered.first(where: { NSLocationInRange(offset, $0.value) }) else { return nil }
            return Pin(block: row.key, offset: offset - row.value.location)
        }
        private func position(_ pin: Pin, in document: Rendered) -> Int? {
            guard let range = document.ranges[pin.block] else { return nil }
            return range.location + min(max(0, pin.offset), range.length)
        }
        private func rectangle(_ range: NSRange, view: NSTextView) -> NSRect? {
            guard let manager = view.layoutManager, let container = view.textContainer,
                  range.length > 0, NSMaxRange(range) <= view.string.utf16.count else { return nil }
            manager.ensureLayout(for: container)
            let glyphs = manager.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            var rect = manager.boundingRect(forGlyphRange: glyphs, in: container)
            rect.origin.x += view.textContainerOrigin.x; rect.origin.y += view.textContainerOrigin.y
            return rect
        }
        func captureAnchor(in scroll: ScrollView) -> Anchor? {
            guard let document = rendered, let view = scroll.documentView as? TextView,
                  let manager = view.layoutManager, let container = view.textContainer,
                  !document.ranges.isEmpty, manager.numberOfGlyphs > 0 else { return nil }
            manager.ensureLayout(for: container)
            let top = scroll.contentView.bounds.minY
            let point = NSPoint(x: 0, y: max(0, top - view.textContainerOrigin.y))
            let glyph = min(manager.numberOfGlyphs - 1, manager.glyphIndex(for: point, in: container))
            let character = manager.characterIndexForGlyph(at: glyph)
            let ordered = document.ranges.sorted { $0.value.location < $1.value.location }
            guard let row = ordered.first(where: { NSMaxRange($0.value) > character }) ?? ordered.last else { return nil }
            let offset = min(max(0, character - row.value.location), max(0, row.value.length - 1))
            let characterRange = NSRange(location: row.value.location + offset, length: 1)
            guard let rect = rectangle(characterRange, view: view) else { return nil }
            return Anchor(block: row.key, characterOffset: offset, offset: rect.minY - top)
        }
        private func restore(_ anchor: Anchor?, in scroll: ScrollView) {
            guard let anchor else { return }
            guard let range = rendered?.ranges[anchor.block] else {
                // Explicit removed-anchor fallback: document start, never an unrelated offset.
                scroll.contentView.scroll(to: .zero)
                scroll.reflectScrolledClipView(scroll.contentView)
                return
            }
            guard range.length > 0, let view = scroll.documentView as? TextView,
                  let rect = rectangle(NSRange(location: range.location + min(anchor.characterOffset, range.length - 1),
                                                length: 1), view: view) else { return }
            let clip = scroll.contentView
            let maxY = max(0, view.bounds.height - clip.bounds.height)
            clip.scroll(to: NSPoint(x: clip.bounds.minX, y: min(max(0, rect.minY - anchor.offset), maxY)))
            scroll.reflectScrolledClipView(clip)
        }
        private func layoutDocument(_ scroll: ScrollView) {
            guard let view = scroll.documentView as? TextView,
                  let manager = view.layoutManager, let container = view.textContainer else { return }
            let width = max(1, scroll.contentView.bounds.width)
            layoutWidth = width
            view.setFrameSize(NSSize(width: width, height: max(1, view.frame.height)))
            container.containerSize = NSSize(width: max(1, width - 2 * view.textContainerInset.width),
                                             height: CGFloat.greatestFiniteMagnitude)
            manager.ensureLayout(for: container)
            let height = max(scroll.contentView.bounds.height,
                             manager.usedRect(for: container).maxY + 2 * view.textContainerInset.height)
            view.setFrameSize(NSSize(width: width, height: height))
        }
        func resizeIfNeeded(_ scroll: ScrollView) {
            guard !retired, scroll === ownedScroll, !updatingLayout,
                  abs(max(1, scroll.contentView.bounds.width) - layoutWidth) > 0.5 else { return }
            updatingLayout = true
            let anchor = pendingResizeAnchor ?? captureAnchor(in: scroll)
            pendingResizeAnchor = nil
            layoutDocument(scroll); restore(anchor, in: scroll)
            updatingLayout = false
        }
        func update(_ input: Input, style: Style, in scroll: ScrollView,
                    onAction: @escaping (Invocation) -> Void, onFind: (() -> Void)? = nil,
                    findRequest: FindRequest? = nil) {
            guard !retired, scroll === ownedScroll, let view = scroll.documentView as? TextView else { return }
            defer { consumeFindRequest(findRequest, in: scroll) }
            self.onAction = onAction; view.localFind = onFind
            guard input.project != project || input.publication != publication || style.key != styleKey else {
                resizeIfNeeded(scroll); return
            }
            updatingLayout = true
            defer { updatingLayout = false }
            let sameProject = project == input.project
            let old = rendered
            let selection = view.selectedRange()
            let start = old.flatMap { pin(selection.location, in: $0) }
            let end = old.flatMap { pin(NSMaxRange(selection), in: $0, previous: selection.length > 0) }
            let anchor = sameProject ? captureAnchor(in: scroll) : nil
            epoch &+= 1
            project = input.project; publication = input.publication; styleKey = style.key
            let next = ProjectDashboardDocument.render(input, style: style, deliveryToken: deliveryToken, deliveryRevision: epoch)
            rendered = next
            view.textStorage?.setAttributedString(next.text)
            layoutDocument(scroll)
            if sameProject, let start, let end, let a = position(start, in: next), let b = position(end, in: next), b >= a {
                view.setSelectedRange(NSRange(location: a, length: b - a))
            } else { view.setSelectedRange(NSRange(location: 0, length: 0)) }
            if sameProject {
                findRanges = PaneDocumentFind.ranges(in: next.text.string, query: findQuery)
                if let activeFind, let p = position(activeFind, in: next),
                   findRanges.contains(where: { $0.location == p }) { self.activeFind = activeFind }
                else { activeFind = nil }
                restore(anchor, in: scroll)
            } else {
                findQuery = ""; findRanges = []; activeFind = nil
                scroll.contentView.scroll(to: .zero)
                scroll.reflectScrolledClipView(scroll.contentView)
            }
        }
        private func consumeFindRequest(_ request: FindRequest?, in scroll: ScrollView) {
            guard !retired, scroll === ownedScroll, rendered != nil, let request,
                  request.revision > 0 else { return }
            if let findIssuer {
                guard request.issuer == findIssuer else { return }
            } else { findIssuer = request.issuer }
            guard request.revision > findHighWater else { return }
            // Consume before project refusal. A rejected old-project command
            // cannot become queued work when that project later returns.
            findHighWater = request.revision
            lastFindRequestID = request.id
            // Max is a terminal exhausted sequence, never a wrapping command.
            guard request.revision < UInt64.max, request.project == project else { return }
            find(request.query, step: request.step, in: scroll)
        }
        /// Explicit local find operation. A publication refresh never jumps to a new hit.
        func find(_ query: String, step: Int = 0, in scroll: ScrollView) {
            guard !retired, scroll === ownedScroll, let document = rendered,
                  let view = scroll.documentView as? TextView else { return }
            let changed = !findQuery.utf16.elementsEqual(query.utf16)
            findQuery = ProjectDashboardDocument.bounded(query, bytes: 256)
            findRanges = PaneDocumentFind.ranges(in: document.text.string, query: findQuery)
            guard !findRanges.isEmpty else { activeFind = nil; return }
            let old = activeFind.flatMap { position($0, in: document) }
            let index = old.flatMap { p in findRanges.firstIndex(where: { $0.location == p }) }
            let selected = changed || index == nil ? 0 : PaneDocumentFind.step(index!, by: step, count: findRanges.count)
            let range = findRanges[selected]
            activeFind = pin(range.location, in: document)
            view.setSelectedRange(range); view.scrollRangeToVisible(range)
        }
        /// Captures the current mount/publication. Retaining it never grants later delivery.
        func actionHandler(for url: URL) -> (() -> Void)? {
            guard !retired, let invocation = rendered?.routes[url] else { return nil }
            let capturedEpoch = epoch
            return { [weak self] in
                guard let self, !self.retired, self.epoch == capturedEpoch,
                      self.project == invocation.project, self.publication == invocation.publication,
                      self.rendered?.routes[url] == invocation, self.ownedScroll != nil else { return }
                self.onAction?(invocation)
            }
        }
        func textView(_ textView: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            guard let scroll = ownedScroll, scroll.documentView === textView,
                  let url = link as? URL, charIndex >= 0, charIndex < textView.string.utf16.count,
                  textView.textStorage?.attribute(.link, at: charIndex, effectiveRange: nil) as? URL == url else { return true }
            actionHandler(for: url)?()
            return true // Never default-open an unknown/file/provider URL.
        }
        func retire(_ scroll: ScrollView) {
            guard scroll === ownedScroll else { return }
            retired = true; epoch &+= 1; onAction = nil
            scroll.afterLayout = nil; scroll.beforeResize = nil; pendingResizeAnchor = nil
            if let view = scroll.documentView as? TextView {
                view.delegate = nil; view.localFind = nil
                view.textStorage?.setAttributedString(NSAttributedString(string: ""))
            }
            rendered = nil; project = nil; publication = nil; styleKey = nil
            findQuery = ""; findRanges = []; activeFind = nil
            findIssuer = nil; findHighWater = 0; lastFindRequestID = nil; ownedScroll = nil
        }
    }
    @MainActor
    static func makeNative(coordinator: Coordinator) -> ScrollView {
        let storage = NSTextStorage()
        let layout = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        storage.addLayoutManager(layout); layout.addTextContainer(container)
        let view = TextView(frame: .zero, textContainer: container)
        view.isEditable = false; view.isSelectable = true; view.drawsBackground = false
        view.isVerticallyResizable = true; view.isHorizontallyResizable = false
        view.minSize = .zero
        view.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        view.autoresizingMask = [.width]
        container.widthTracksTextView = true; container.lineFragmentPadding = 0
        view.textContainerInset = NSSize(width: 12, height: 8)
        view.usesFindBar = false; view.isAutomaticLinkDetectionEnabled = false
        view.delegate = coordinator
        view.setAccessibilityIdentifier("project.dashboard.document")
        let scroll = ScrollView()
        scroll.documentView = view; scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true; scroll.drawsBackground = false
        scroll.setAccessibilityIdentifier("project.dashboard.scroll")
        coordinator.attach(scroll)
        return scroll
    }
    func makeCoordinator() -> Coordinator { Coordinator() }
    func makeNSView(context: Context) -> ScrollView { Self.makeNative(coordinator: context.coordinator) }
    func updateNSView(_ scroll: ScrollView, context: Context) {
        context.coordinator.update(input, style: style, in: scroll, onAction: onAction, onFind: onFind,
                                   findRequest: findRequest)
    }
    static func dismantleNSView(_ scroll: ScrollView, coordinator: Coordinator) { coordinator.retire(scroll) }
}
