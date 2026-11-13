#if DEBUG
import AppKit

/// Inspect native sibling order, not pixels or an accessibility projection.
/// Later sibling paths paint in front; an ancestor material is not an overlay.
@MainActor enum WindowChromeOcclusion {
    struct Finding {
        let chip: String
        let backdrop: String
        let chipFrame: CGRect
        let backdropFrame: CGRect
    }
    struct Report {
        let findings: [Finding]
        let chipCount: Int
        let backdropCount: Int
        let complete: Bool
    }
    static func inspect(_ root: NSView,
                        isChip: (NSView) -> Bool = { $0 is ChatTabChipView || $0 is ProjectGroupChipView },
                        isBackdrop: (NSView) -> Bool = { ["NSTitlebarBackgroundView", "HarborDisclosureRegionView"].contains(String(describing: type(of: $0))) }) -> Report {
        var pending: [(NSView, [Int])] = [(root, [])]
        var nodes: [(NSView, [Int])] = []
        while !pending.isEmpty, nodes.count < 4000 {
            let item = pending.removeLast()
            nodes.append(item)
            pending.append(contentsOf: item.0.subviews.enumerated().map { ($0.element, item.1 + [$0.offset]) })
        }
        let visible = nodes.filter { !$0.0.isHiddenOrHasHiddenAncestor && $0.0.alphaValue > 0 && !$0.0.bounds.isEmpty }
        let chips = visible.filter { isChip($0.0) }
        let backdrops = visible.filter { isBackdrop($0.0) }
        var findings: [Finding] = []
        for (chip, chipPath) in chips {
            let chipFrame = chip.convert(chip.bounds, to: root)
            for (backdrop, backdropPath) in backdrops {
                guard !chip.isDescendant(of: backdrop), !backdrop.isDescendant(of: chip),
                      chipPath.lexicographicallyPrecedes(backdropPath) else { continue }
                let frame = backdrop.convert(backdrop.bounds, to: root)
                let overlap = chipFrame.intersection(frame)
                if !overlap.isNull && overlap.width * overlap.height > chipFrame.width * chipFrame.height / 2 {
                    findings.append(Finding(chip: String(describing: type(of: chip)), backdrop: String(describing: type(of: backdrop)),
                                            chipFrame: chipFrame, backdropFrame: frame))
                }
            }
        }
        return Report(findings: findings, chipCount: chips.count, backdropCount: backdrops.count, complete: pending.isEmpty)
    }
}
#endif
