import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ConvergenceProbePlumbingTests: XCTestCase {
    func testProbeUnderSplit() {
        ConvergenceProbeTests.ProposalProbe.reset()
        struct SplitHost: View {
            @State var fraction = 0.55
            var body: some View {
                DraggableSplit(axis: .horizontal, fraction: $fraction) {
                    Text("first pane").frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(ConvergenceProbeTests.ProposalProbe())
                } second: {
                    Text("second pane")
                }
                .tint(Color.blue)
            }
        }
        let hosting = NSHostingView(rootView: SplitHost())
        hosting.frame = NSRect(x: 0, y: 0, width: 1100, height: 780)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.3))
        print("plumbing-split: updates=\(ConvergenceProbeTests.ProposalProbe.updates) proposals=\(ConvergenceProbeTests.ProposalProbe.proposals)")
    }

    func testProbeUnderTranscriptNoSplit() {
        ConvergenceProbeTests.ProposalProbe.reset()
        let chat = CommandemChat()
        let actions = ChatMessageRowTests.actions(tag: "plumb2")
        let view = ChatTranscriptView(project: "probe-plumb2", chat: chat,
                                      bubbleColorName: "Blue", fontDesignName: "System",
                                      fontSizeName: "100", showAllHistory: false,
                                      expandedTools: [], findScrollTarget: nil,
                                      isResume: true, onShowAllHistory: {}, actions: actions)
        let hosting = NSHostingView(rootView: AnyView(view.frame(width: 700)
            .background(ConvergenceProbeTests.ProposalProbe())))
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 800)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.3))
        print("plumbing-transcript: updates=\(ConvergenceProbeTests.ProposalProbe.updates) proposals=\(ConvergenceProbeTests.ProposalProbe.proposals)")
    }
}
