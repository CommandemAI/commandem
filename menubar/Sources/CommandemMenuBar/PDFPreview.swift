import PDFKit
import SwiftUI

// PDFPreview renders a PDF with Apple's PDFKit (PDFView) rather than
// hand-rolling a renderer -- the same "route, don't rebuild" call as taking
// SwiftTerm for the terminal and CodeEditSourceEditor for code. A PDF in a repo
// (a spec, a datasheet, an exported design, a paper) used to dead-end at
// "Unable to read file" because .pdf is classed binary; now it's a real viewer.
//
// PDFView loads the file URL itself (no string round-trip through the 256KB
// preview path), scrolls continuously, and honors theme: under dark mode the
// page backdrop follows the app so a white PDF doesn't glare on a dark pane.
struct PDFPreview: NSViewRepresentable {
    let url: URL
    var isDark: Bool

    func makeNSView(context: Context) -> PDFView {
        let v = PDFView()
        v.autoScales = true
        v.displayMode = .singlePageContinuous
        v.displayDirection = .vertical
        // Let the greedy SwiftUI frame drive size; PDFView has no stable
        // intrinsic size, so pin it low and let the container propose (the
        // ComposerField/source-editor lesson: never negotiate against an
        // NSView's bounds-dependent fitting size).
        v.setContentHuggingPriority(.defaultLow, for: .horizontal)
        v.setContentHuggingPriority(.defaultLow, for: .vertical)
        applyTheme(v)
        v.document = PDFDocument(url: url)
        return v
    }

    func updateNSView(_ v: PDFView, context: Context) {
        // Reload only when the URL actually changed (a PDFDocument load is not
        // free; re-running it every SwiftUI update would jump the scroll).
        if v.document?.documentURL != url {
            v.document = PDFDocument(url: url)
        }
        applyTheme(v)
    }

    private func applyTheme(_ v: PDFView) {
        v.backgroundColor = isDark ? NSColor(white: 0.12, alpha: 1) : NSColor(white: 0.92, alpha: 1)
    }
}
