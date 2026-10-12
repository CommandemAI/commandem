import AppKit
import SwiftUI

/// Mounting this separate action container creates no reader and performs no
/// native inspection. The legacy scratchpad retains its own model and commands.
@MainActor
struct NativeNoteReaderLauncher: View {
    let project: String
    let commandemPath: String?
    var runner: LocalCommentSyncRunner?
    var privacy: (@MainActor () -> PrivacyMode)?
    @State private var reader: NativeNoteReaderModel?

    var body: some View {
        HStack(spacing: 10) {
            Text("Stored Notes are separate from this scratchpad.")
                .font(.caption).foregroundStyle(.secondary)
            Spacer()
            Button("Read stored Notes", systemImage: "doc.text.magnifyingglass") {
                guard reader == nil else { return }
                reader = NativeNoteReaderModel(project: project, commandemPath: commandemPath,
                                               runner: runner, privacy: privacy)
            }
            .accessibilityIdentifier("native-note-reader.open")
            .accessibilityLabel("Read stored Notes for " + NativeNoteInventoryDocument.label(project, limit: 120))
        }
        .padding(10)
        .sheet(isPresented: Binding(get: { reader != nil }, set: { presented in
            if !presented { closeReader() }
        })) {
            if let reader {
                NativeNoteReaderSheet(model: reader, commandemPath: commandemPath,
                                      close: closeReader)
            }
        }
        .onChange(of: commandemPath.map { Data($0.utf8) }) { _, _ in
            reader?.updateCommandemPath(commandemPath)
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemPrivacyModeChanged)) { _ in
            reader?.privacyChanged()
        }
        .onDisappear { closeReader() }
    }

    private func closeReader() {
        reader?.close()
        reader = nil
    }
}

@MainActor
struct NativeNoteReaderSheet: View {
    @ObservedObject var model: NativeNoteReaderModel
    let commandemPath: String?
    let close: () -> Void
    @State private var pageIndex = 0

    var body: some View {
        NativeNoteReaderContent(inventory: model.inventory, selectedRowID: model.selectedRowID,
            capture: model.capture, busy: model.busy, phase: model.phase,
            privacyMode: model.privacyMode, error: model.error, pageIndex: $pageIndex,
            select: { pageIndex = 0; _ = model.select(rowKey: $0) },
            refresh: { pageIndex = 0; _ = model.refresh() },
            close: { model.close(); close() })
        .task { _ = model.refresh() }
        .onChange(of: commandemPath.map { Data($0.utf8) }) { _, _ in
            model.updateCommandemPath(commandemPath)
            pageIndex = 0
        }
        .onChange(of: model.capture?.sourceDigest) { _, _ in pageIndex = 0 }
        .onReceive(NotificationCenter.default.publisher(for: .commandemPrivacyModeChanged)) { _ in
            model.privacyChanged()
            pageIndex = 0
        }
        .onDisappear { model.close() }
    }
}

/// A single scrolling document is either bounded inventory navigation or one
/// bounded captured page. Original selector and Source values never come from it.
@MainActor
struct NativeNoteReaderContent: View {
    let inventory: NativeNoteInventory?
    let selectedRowID: Data?
    let capture: NativeNoteCapture?
    let busy: Bool
    let phase: NativeNoteReaderPhase
    let privacyMode: PrivacyMode
    let error: String?
    @Binding var pageIndex: Int
    let select: (Data?) -> Void
    let refresh: () -> Void
    let close: () -> Void

    private var canRead: Bool { !busy && privacyMode != .incognito }
    private var pages: [String] { capture?.pages ?? [] }
    private var shownPage: Int { min(max(0, pageIndex), max(0, pages.count - 1)) }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Label("Read stored Notes", systemImage: "doc.text")
                .font(.title3.weight(.semibold))
            Text("Read-only captured values. A snapshot does not prove later currentness or approve delivery. Native Notes are separate from the scratchpad.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Button("Refresh stored Notes", systemImage: "arrow.clockwise") {
                    guard canRead else { return }
                    refresh()
                }
                .disabled(!canRead)
                .accessibilityIdentifier("native-note-reader.refresh")
                if selectedRowID != nil {
                    Button("Choose another Note") {
                        guard canRead else { return }
                        select(nil)
                    }
                    .disabled(!canRead)
                    .accessibilityIdentifier("native-note-reader.inventory")
                }
                Spacer()
                Text("Privacy: \(privacyMode.label)").font(.caption).foregroundStyle(.secondary)
            }
            Text(stateText).font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("native-note-reader.state")

            if privacyMode != .incognito, let capture, !pages.isEmpty {
                DecoratedDocView(text: Self.document(pages[shownPage]), onLink: { _ in true })
                    .id("capture-page-\(shownPage)")
                    .accessibilityIdentifier("native-note-reader.document")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                HStack {
                    Button("Previous page") { if shownPage > 0 { pageIndex = shownPage - 1 } }
                        .disabled(shownPage == 0)
                        .accessibilityIdentifier("native-note-reader.previous")
                    Text("Page \(shownPage + 1) of \(capture.pages.count)")
                        .font(.caption).monospacedDigit()
                        .accessibilityIdentifier("native-note-reader.page-position")
                    Button("Next page") { if shownPage + 1 < pages.count { pageIndex = shownPage + 1 } }
                        .disabled(shownPage + 1 >= pages.count)
                        .accessibilityIdentifier("native-note-reader.next")
                }
            } else if privacyMode != .incognito, let inventory, !inventory.rows.isEmpty,
                      phase != .capture {
                let navigation = NativeNoteInventoryDocument(rows: inventory.rows)
                DecoratedDocView(text: navigation.text, onLink: { url in
                    // Always consume the link. Only this exact owned mapping can
                    // select an inventory row; no external opening or ID decoding.
                    if canRead, let key = navigation.selections[url] { select(key) }
                    return true
                })
                .accessibilityIdentifier("native-note-reader.inventory-document")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                Spacer(minLength: 0)
            }

            if let error {
                Text(error).font(.caption).foregroundStyle(.red)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("native-note-reader.error")
            }
            Text("Pages show the complete literal document in at most 32 KiB each. Control characters are escaped. Page changes do not read or save anything.")
                .font(.caption2).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Divider()
            HStack {
                Button("Close", action: close)
                    .keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("native-note-reader.close")
                Spacer()
                if busy {
                    ProgressView().controlSize(.small)
                    Text(phase == .idle ? "Waiting for a previous local read to finish…" :
                         phase == .capture ? "Reading selected Note…" : "Reading stored Notes…")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .padding(20)
        .frame(minWidth: 380, idealWidth: 700, minHeight: 460, idealHeight: 620)
    }

    private var stateText: String {
        if privacyMode == .incognito {
            return "Incognito blocks persistent Note reads. Reader content has been cleared. Use Refresh after returning to an allowed mode."
        }
        if phase == .inventory { return "Reading project-scoped stored Note inventory…" }
        if phase == .capture { return "Capturing the exact selected Note and expected revision…" }
        if let capture {
            return capture.tombstone ? "This captured revision is a tombstone. Its stored body remains readable." :
                "Captured Note snapshot. Later edits are not rechecked automatically."
        }
        if selectedRowID != nil { return "The selected snapshot is unavailable. Refresh the inventory before selecting a current revision." }
        if let inventory {
            return inventory.rows.isEmpty ? "No stored Notes were returned for this exact project." :
                "Select a stored Note to read its exact current revision. Nothing is selected automatically."
        }
        return error == nil ? "Stored Notes have not loaded. Use Refresh to read the inventory." :
            "Stored Notes are unavailable. This is not a verified empty inventory."
    }

    fileprivate static func document(_ text: String) -> NSAttributedString {
        NSAttributedString(string: text, attributes: [
            .font: NSFont.systemFont(ofSize: 13), .foregroundColor: NSColor.labelColor,
        ])
    }
}

/// All 256 permitted rows fit within one 32 KiB navigation document. Labels are
/// presentation slices; opaque links retain exact byte identities independently.
@MainActor
struct NativeNoteInventoryDocument {
    let text: NSAttributedString
    let selections: [URL: Data]

    init(rows: [NativeNoteRow]) {
        let document = NSMutableAttributedString(string: "")
        var selections: [URL: Data] = [:]
        for (index, row) in rows.enumerated() {
            let url = URL(string: "commandem://native-note-reader-select/" + UUID().uuidString)!
            selections[url] = row.id
            let title = Self.label(row.title.isEmpty ? row.noteID : row.title, limit: 72)
            let label = "\(index + 1). \(title)\(row.tombstone ? " [tombstone]" : "")\n"
            let run = NSMutableAttributedString(attributedString: NativeNoteReaderContent.document(label))
            run.addAttribute(.link, value: url, range: NSRange(location: 0, length: run.length - 1))
            document.append(run)
        }
        self.text = document
        self.selections = selections
    }

    static func label(_ value: String, limit: Int) -> String {
        var result = "", bytes = 0
        for scalar in value.unicodeScalars {
            let unit = CharacterSet.controlCharacters.contains(scalar)
                ? "\\u{\(String(scalar.value, radix: 16))}" : String(scalar)
            guard bytes + unit.utf8.count <= limit else { return result + "…" }
            result += unit; bytes += unit.utf8.count
        }
        return result
    }
}
