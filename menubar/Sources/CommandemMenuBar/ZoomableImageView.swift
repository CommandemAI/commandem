import AppKit
import SwiftUI

// ZoomableImageView -- the image pane's zoomable surface (owner report
// 2026-09-23: chat images "can't be double clicked to zoom"; the pane they
// open in showed a SwiftUI ScrollView with scaledToFit, which has no zoom).
//
// AppKit-hosted on purpose: NSScrollView magnification gives pinch zoom around
// the cursor, scrolling while zoomed, and smooth live magnification for free,
// and the scrolled content is one NSImageView -- no SwiftUI layout inside the
// scrolled region (the render doctrine in CLAUDE.md).
//
// Interaction:
// - opens FIT to the pane (never upscaled past 100%), and stays fit as the
//   pane resizes until the user zooms;
// - pinch zooms; double-click toggles fit <-> 100% centred on the click;
// - the pane header's buttons send ZoomCommand (out / fit / 100% / in).
enum ZoomCommand: Equatable {
    case zoomIn, zoomOut, fit, actual
}

struct ZoomableImageView: NSViewRepresentable {
    let image: NSImage
    /// The last header command and a token that changes on every press, so
    /// pressing the same button twice still applies twice.
    var command: ZoomCommand?
    var commandToken: Int = 0
    /// Reports the magnification after a zoom settles (for the % label).
    var onZoom: ((CGFloat) -> Void)?

    final class Coordinator { var token = 0 }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> ZoomScrollView {
        let scroll = ZoomScrollView()
        scroll.onZoom = onZoom
        scroll.show(image)
        return scroll
    }

    func updateNSView(_ scroll: ZoomScrollView, context: Context) {
        scroll.onZoom = onZoom
        if scroll.imageView.image !== image { scroll.show(image) }
        if commandToken != context.coordinator.token {
            context.coordinator.token = commandToken
            if let command { scroll.apply(command) }
        }
    }
}

final class ZoomScrollView: NSScrollView {
    let imageView = ZoomImageDocView()
    var onZoom: ((CGFloat) -> Void)?
    /// True until the user zooms: while fitting, a resize re-fits.
    private(set) var fitting = true
    static let zoomStep: CGFloat = 1.25

    override init(frame: NSRect) {
        super.init(frame: frame)
        contentView = CenteringClipView()
        hasVerticalScroller = true
        hasHorizontalScroller = true
        autohidesScrollers = true
        drawsBackground = false
        allowsMagnification = true
        minMagnification = 0.05
        maxMagnification = 16
        imageView.imageScaling = .scaleProportionallyUpOrDown
        imageView.onDoubleClick = { [weak self] point in self?.toggle(at: point) }
        documentView = imageView
        NotificationCenter.default.addObserver(self, selector: #selector(liveMagnifyEnded),
            name: NSScrollView.didEndLiveMagnifyNotification, object: self)
    }
    required init?(coder: NSCoder) { nil }

    func show(_ image: NSImage) {
        imageView.image = image
        imageView.frame = NSRect(origin: .zero, size: image.size)
        fitting = true
        needsLayout = true
    }

    override func layout() {
        super.layout()
        if fitting { fit() }
    }

    /// Magnification that shows the whole image, never above 100%.
    var fitMagnification: CGFloat {
        let size = imageView.frame.size
        let box = contentView.frame.size
        guard size.width > 0, size.height > 0, box.width > 0, box.height > 0 else { return 1 }
        return min(1, box.width / size.width, box.height / size.height)
    }

    private func fit() {
        let m = max(minMagnification, fitMagnification)
        guard abs(magnification - m) > 0.0001 else { return }
        magnification = m
        onZoom?(m)
    }

    func apply(_ command: ZoomCommand) {
        switch command {
        case .fit:
            fitting = true
            fit()
            return
        case .actual:
            setZoom(1, centeredAt: nil)
        case .zoomIn:
            setZoom(magnification * Self.zoomStep, centeredAt: nil)
        case .zoomOut:
            setZoom(magnification / Self.zoomStep, centeredAt: nil)
        }
    }

    /// Double-click: from fit (or anything below 100%) go to 100% at the
    /// clicked point; otherwise return to fit.
    func toggle(at point: NSPoint) {
        if fitting || magnification < 0.999 {
            setZoom(1, centeredAt: point)
        } else {
            apply(.fit)
        }
    }

    private func setZoom(_ value: CGFloat, centeredAt point: NSPoint?) {
        fitting = false
        let m = min(maxMagnification, max(minMagnification, value))
        let center = point ?? NSPoint(x: contentView.bounds.midX, y: contentView.bounds.midY)
        setMagnification(m, centeredAt: center)
        onZoom?(m)
    }

    override func magnify(with event: NSEvent) {
        fitting = false
        super.magnify(with: event)
    }

    @objc private func liveMagnifyEnded() {
        fitting = false
        onZoom?(magnification)
    }
}

/// The document view: an image view that reports double-clicks in its own
/// coordinates (the point the zoom centres on).
final class ZoomImageDocView: NSImageView {
    var onDoubleClick: ((NSPoint) -> Void)?

    override func mouseDown(with event: NSEvent) {
        if event.clickCount == 2 {
            onDoubleClick?(convert(event.locationInWindow, from: nil))
        } else {
            super.mouseDown(with: event)
        }
    }
}

/// Keeps a document smaller than the viewport centred instead of pinned to a
/// corner (NSClipView's default).
final class CenteringClipView: NSClipView {
    override func constrainBoundsRect(_ proposedBounds: NSRect) -> NSRect {
        var rect = super.constrainBoundsRect(proposedBounds)
        guard let doc = documentView else { return rect }
        if rect.width > doc.frame.width { rect.origin.x = (doc.frame.width - rect.width) / 2 }
        if rect.height > doc.frame.height { rect.origin.y = (doc.frame.height - rect.height) / 2 }
        return rect
    }
}
