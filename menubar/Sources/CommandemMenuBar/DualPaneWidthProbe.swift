#if DEBUG
import AppKit
import SwiftUI

/// The assembled-window receiver for Mission m-92ecc379.
@MainActor
enum DualPaneWidthProbe {
    static let enabled = ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "dual-pane-width"

    struct Proposal: NSViewRepresentable {
        let available: CGFloat
        let left: CGFloat
        let right: CGFloat
        let divider: CGFloat

        final class Witness: NSView {
            var proposal: Proposal?
            override func hitTest(_ point: NSPoint) -> NSView? { nil }
        }

        func makeNSView(context: Context) -> Witness { Witness() }
        func updateNSView(_ view: Witness, context: Context) { view.proposal = self }
    }

    @MainActor private struct Measurement {
        let sidebar: NSRect
        let detail: NSRect
        let nativeDetail: NSRect
        let stack: NSRect
        let leftHost: NSRect
        let rightHost: NSRect
        let leftContent: NSRect
        let rightContent: NSRect
        let proposedLeft: NSRect
        let proposedRight: NSRect
        let proposedAvailable: CGFloat
        let leftID: ObjectIdentifier
        let rightView: NSView
        var rightID: ObjectIdentifier { ObjectIdentifier(rightView) }

        var underlaps: Bool { min(leftHost.minX, leftContent.minX) < detail.minX - 0.5 }

        var details: String {
            func frame(_ rect: NSRect) -> String {
                String(format: "x=%.2f w=%.2f", rect.minX - detail.minX, rect.width)
            }
            return "sidebar[\(frame(sidebar))] detail[\(frame(detail))] nativeDetail[\(frame(nativeDetail))] stack[\(frame(stack))] "
                + "available=\(proposedAvailable) leftProposal[\(frame(proposedLeft))] rightProposal[\(frame(proposedRight))] "
                + "leftHost[\(frame(leftHost))] rightHost[\(frame(rightHost))] "
                + "leftContent[\(frame(leftContent))] rightContent[\(frame(rightContent))] rightHidden=\(rightView.isHidden)"
        }
    }

    private static func descendants(_ root: NSView) -> [NSView] {
        var queue = [root]
        var index = 0
        while index < queue.count {
            queue.append(contentsOf: queue[index].subviews)
            index += 1
        }
        return queue
    }

    private static func read(_ split: NSSplitView) -> Measurement? {
        guard let sidebar = split.arrangedSubviews.first,
              let detail = split.arrangedSubviews.dropFirst().first else { return nil }
        let nodes = descendants(detail)
        let witness = nodes.compactMap { $0 as? Proposal.Witness }.first
        let left = nodes.first { $0.identifier?.rawValue == "dual-pane.primary" }
        let right = nodes.first { $0.identifier?.rawValue == "dual-pane.second" }
        guard let witness, let proposal = witness.proposal, proposal.left > 0,
              let left, let right,
              let leftContent = PaneMarkerNSView.all(in: left).first,
              let rightContent = PaneMarkerNSView.all(in: right, includingHidden: true).first,
              let root = split.window?.contentView else { return nil }
        func frame(_ view: NSView) -> NSRect { view.convert(view.bounds, to: root) }
        let stack = frame(witness)
        let height = stack.height
        let sidebarFrame = frame(sidebar)
        let nativeDetail = frame(detail)
        // NavigationSplitView's backing detail may extend underneath its
        // sidebar. The divider edge is the start of visible detail content.
        let detailStart = max(sidebarFrame.maxX, nativeDetail.minX)
        let visibleDetail = NSRect(x: detailStart, y: nativeDetail.minY,
                                   width: nativeDetail.maxX - detailStart, height: nativeDetail.height)
        return Measurement(sidebar: sidebarFrame, detail: visibleDetail, nativeDetail: nativeDetail, stack: stack,
            leftHost: frame(left), rightHost: frame(right),
            leftContent: frame(leftContent), rightContent: frame(rightContent),
            proposedLeft: NSRect(x: stack.minX, y: stack.minY, width: proposal.left, height: height),
            proposedRight: NSRect(x: stack.minX + proposal.left + proposal.divider, y: stack.minY,
                                  width: proposal.right, height: height),
            proposedAvailable: proposal.available, leftID: ObjectIdentifier(left), rightView: right)
    }

    /// An invalid fixture exits separately from a valid geometry regression.
    static func run(model: CommandemModel, window: NSWindow, log: (String) -> Void) async -> Int32 {
        guard let project = model.projects.first?.name, let root = window.contentView else {
            log("DUAL_PANE_INVALID: missing assembled window or fixture project")
            return 2
        }
        HarnessPrefs.store.set(false, forKey: "commandem.paneSplitVertical")
        HarnessPrefs.store.set(0.5, forKey: "commandem.paneSplit")
        model.navigate(to: project)
        model.pendingWindowCommand = "sidebar:expanded"
        try? await Task.sleep(for: .milliseconds(400))
        model.pendingWindowCommand = "dualPaneWidth:pair"
        try? await Task.sleep(for: .milliseconds(400))
        ChatRegistry.shared.viewState(for: project).tab = .chat
        ChatRegistry.shared.viewState(for: project, secondary: true).tab = .chat
        try? await Task.sleep(for: .milliseconds(400))
        guard let split = descendants(root).compactMap({ $0 as? NSSplitView }).first(where: {
            $0.isVertical && $0.arrangedSubviews.count == 2
        }) else {
            log("DUAL_PANE_INVALID: missing native navigation split")
            return 2
        }
        var violations = 0
        var layoutViolations = 0
        var originalHosts: (left: ObjectIdentifier, right: ObjectIdentifier)?
        for width in [1600, 1280, 1080, 900] {
            window.setContentSize(NSSize(width: CGFloat(width), height: root.bounds.height))
            for sidebar in [258, 318, 360] {
                split.setPosition(CGFloat(sidebar), ofDividerAt: 0)
                try? await Task.sleep(for: .milliseconds(350))
                root.layoutSubtreeIfNeeded()
                guard let sample = read(split),
                      abs(root.bounds.width - CGFloat(width)) <= 2,
                      abs(sample.sidebar.width - CGFloat(sidebar)) <= 2 else {
                    log("DUAL_PANE_INVALID: requested window=\(width) sidebar=\(sidebar) actualWindow=\(root.bounds.width) actualSidebar=\(split.arrangedSubviews.first?.frame.width ?? 0)")
                    return 2
                }
                if let originalHosts {
                    guard originalHosts == (sample.leftID, sample.rightID) else {
                        log("DUAL_PANE_INVALID: native pane host identity changed on resize")
                        return 2
                    }
                } else {
                    originalHosts = (sample.leftID, sample.rightID)
                    guard let composer = descendants(sample.rightView).compactMap({ $0 as? ComposerTextView }).first,
                          window.makeFirstResponder(composer), window.firstResponder === composer else {
                        log("DUAL_PANE_INVALID: secondary composer did not receive focus")
                        return 2
                    }
                }
                if sample.underlaps { violations += 1 }
                let spaceForBoth = width == 1600 || (width == 1280 && sidebar != 360)
                let focusHidden = (window.firstResponder as? NSView)?.isDescendant(of: sample.rightView) == true
                if sample.rightView.isHidden == spaceForBoth || (sample.rightView.isHidden && focusHidden) {
                    layoutViolations += 1
                }
                log("DUAL_PANE window=\(width) sidebar=\(sidebar) underlap=\(sample.underlaps) " + sample.details)
                if sidebar == 318 && width <= 1080 {
                    LiveSnapshot.capture("live-dual-pane-\(width)-sidebar-\(sidebar)", window: window)
                }
            }
        }
        window.setContentSize(NSSize(width: 1600, height: root.bounds.height))
        split.setPosition(318, ofDividerAt: 0)
        try? await Task.sleep(for: .milliseconds(350))
        guard let restored = read(split), let originalHosts,
              originalHosts == (restored.leftID, restored.rightID), !restored.rightView.isHidden else {
            log("DUAL_PANE_INVALID: wider window did not restore the same secondary host")
            return 2
        }
        log("DUAL_PANE restored: " + restored.details)
        log("CAPTURE SUMMARY: dual-pane geometry 12/12 cases, \(violations) left underlap(s), \(layoutViolations) visibility or focus violation(s)")
        return violations == 0 && layoutViolations == 0 ? 0 : 1
    }
}
#endif
