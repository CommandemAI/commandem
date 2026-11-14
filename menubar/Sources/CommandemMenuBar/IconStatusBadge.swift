import AppKit
import SwiftUI

/// Ratios of the owner's existing collapsed28pt-avatar treatment.
enum IconStatusBadgeGeometry {
    static let referenceSide: CGFloat = 28
    struct Metrics: Equatable {
        let diameter: CGFloat
        let ringWidth: CGFloat
        let offset: CGFloat
    }
    static func metrics(for iconSide: CGFloat) -> Metrics {
        let scale = iconSide / referenceSide
        return Metrics(diameter: 9 * scale, ringWidth: 1.5 * scale, offset: 2 * scale)
    }
    static func frame(on icon: CGRect, flipped: Bool) -> CGRect {
        let m = metrics(for: min(icon.width, icon.height))
        return CGRect(x: icon.maxX - m.diameter + m.offset,
                      y: flipped ? icon.maxY - m.diameter + m.offset : icon.minY - m.offset,
                      width: m.diameter, height: m.diameter)
    }
}

struct IconStatusBadge: View {
    let colour: Color
    let ground: Color
    let iconSide: CGFloat
    var body: some View {
        let m = IconStatusBadgeGeometry.metrics(for: iconSide)
        Circle().fill(colour)
            .frame(width: m.diameter, height: m.diameter)
            .overlay(Circle().stroke(ground, lineWidth: m.ringWidth))
            .offset(x: m.offset, y: m.offset)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

/// The same centred, ratio-scaled stroke as the actual SwiftUI badge.
@MainActor
final class NativeIconStatusBadge: NSView {
    private let disc = CAShapeLayer()
    private let iconSide: CGFloat
    init(iconSide: CGFloat) {
        self.iconSide = iconSide
        super.init(frame: .zero)
        wantsLayer = true
        layer?.masksToBounds = false
        layer?.addSublayer(disc)
        setAccessibilityElement(false)
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    override func layout() {
        super.layout()
        disc.frame = bounds
        let metrics = IconStatusBadgeGeometry.metrics(for: iconSide)
        // Keep the physical circle exact when Auto Layout pixel-snaps its view.
        let circle = CGRect(x: bounds.midX - metrics.diameter / 2,
                            y: bounds.midY - metrics.diameter / 2,
                            width: metrics.diameter, height: metrics.diameter)
        disc.path = CGPath(ellipseIn: circle, transform: nil)
        disc.lineWidth = metrics.ringWidth
    }
    func update(colour: NSColor, ground: NSColor) {
        disc.fillColor = colour.cgColor
        disc.strokeColor = ground.cgColor
    }
    // Passive reads of the actual layer, for native geometry/legacy-test ports.
    var fillColorForTesting: CGColor? { disc.fillColor }
    var ringWidthForTesting: CGFloat { disc.lineWidth }
#if DEBUG
    /// Actual configured shape-layer path, expressed in this view's coordinates.
    /// This does not recalculate the intended geometry or force a layout pass.
    var drawnPathBoundsForTesting: CGRect? {
        guard let path = disc.path, let layer else { return nil }
        return disc.convert(path.boundingBoxOfPath, to: layer)
    }
#endif
}
