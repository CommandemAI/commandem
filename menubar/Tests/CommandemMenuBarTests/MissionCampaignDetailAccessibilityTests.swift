import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission 608 Task 4 (the icon/copy audit) froze a provider-neutral
/// vocabulary (ConversationLanguage) specifically so a Comment action and a
/// Work-in-Chat action can never read as the same control -- a speech-bubble
/// icon that silently dispatches to an agent instead of opening the local
/// thread was the exact confusion the Mission's trigger note names. These two
/// detail sheets pair both actions in one toolbar row, so this is the one
/// place a mislabeled or identically-labeled pair would be most dangerous.
///
/// This proves the distinction against the REAL rendered AX tree (reusing
/// SavedCommentDeliveryWiringTests' hardened SavedCommentControlMetadataProbe,
/// which exists because a naive formal-protocol AX walk does not reliably see
/// SwiftUI's controls -- "calibration 5" in that file's own history), not by
/// reading the SwiftUI source and trusting it compiles.
@MainActor
final class MissionCampaignDetailAccessibilityTests: XCTestCase {
    private func mission(title: String) -> RoadmapMission {
        RoadmapMission(title: title, status: "now", note: nil, campaign: nil,
                       tasks: nil, due: nil, comments: nil)
    }

    private func campaign(title: String) -> RoadmapCampaign {
        RoadmapCampaign(title: title, why: nil, status: "now", due: nil,
                        missions_done: nil, missions_total: nil, comments: nil)
    }

    func testMissionCommentAndWorkInChatHaveDistinctTargetNamingLabelsAndWiring() {
        var commentCalls = 0, chatCalls = 0
        let host = SheetHost(rootView: MissionDetailSheet(
            mission: mission(title: "Audit the release gate"), index: 0, campaigns: [],
            localCommentCount: 2,
            onOpenLocalComments: { commentCalls += 1 },
            onWorkOnIt: { chatCalls += 1 },
            onClose: {}))
        defer { host.close() }

        let probe = SavedCommentControlMetadataProbe()
        let tree = probe.calibrationTree(host.host, order: .children)
        let comment = probe.uniqueCalibrationButton("mission-detail.comment", in: [tree])
        let chat = probe.uniqueCalibrationButton("mission-detail.work-in-chat", in: [tree])
        guard let comment, let chat else {
            XCTFail("expected both AX-distinct controls to be present and unique")
            return
        }

        let commentLabel = try? XCTUnwrap(comment.accessibilityLabel())
        let chatLabel = try? XCTUnwrap(chat.accessibilityLabel())
        XCTAssertEqual(commentLabel, "2 comments for Audit the release gate")
        XCTAssertEqual(chatLabel, "Work in Chat: Audit the release gate")
        XCTAssertNotEqual(commentLabel, chatLabel)
        // The Comment label must never read as a Chat affordance, and vice
        // versa -- the literal confusion the Mission's trigger describes.
        XCTAssertFalse(commentLabel?.lowercased().contains("chat") ?? true)
        XCTAssertTrue(chatLabel?.lowercased().contains("chat") ?? false)

        XCTAssertTrue(comment.isEnabled)
        XCTAssertTrue(chat.isEnabled)
        comment.publicPress()
        XCTAssertEqual(commentCalls, 1)
        XCTAssertEqual(chatCalls, 0, "pressing Comment must never start an agent turn")
        chat.publicPress()
        XCTAssertEqual(chatCalls, 1)
        XCTAssertEqual(commentCalls, 1, "pressing Work in Chat must not also touch the local thread")
    }

    func testMissionCommentLabelNamesTargetEvenWithNoCommentsYet() {
        let host = SheetHost(rootView: MissionDetailSheet(
            mission: mission(title: "Ship the audit"), index: 0, campaigns: [],
            onOpenLocalComments: {}, onWorkOnIt: {}, onClose: {}))
        defer { host.close() }
        let probe = SavedCommentControlMetadataProbe()
        let tree = probe.calibrationTree(host.host, order: .children)
        let comment = try? XCTUnwrap(probe.uniqueCalibrationButton("mission-detail.comment", in: [tree]))
        XCTAssertEqual(comment?.accessibilityLabel(), "Comments for Ship the audit")
    }

    func testCampaignCommentLabelNamesTargetAndIsDistinctFromGenericCommentText() {
        let host = SheetHost(rootView: CampaignDetailSheet(
            campaign: campaign(title: "Ship v1"), index: 0, missions: [],
            localCommentCount: 1, onOpenLocalComments: {},
            onSaveWhy: { _ in }, onOpenMission: { _ in }, onClose: {}))
        defer { host.close() }
        let probe = SavedCommentControlMetadataProbe()
        let tree = probe.calibrationTree(host.host, order: .children)
        let comment = try? XCTUnwrap(probe.uniqueCalibrationButton("campaign-detail.comment", in: [tree]))
        let label = comment?.accessibilityLabel()
        XCTAssertEqual(label, "1 comment for Ship v1")
        XCTAssertNotEqual(label, "Comment", "a bare generic label would be indistinguishable out of context")
    }

    @MainActor
    private final class SheetHost<Content: View> {
        let host: NSHostingView<AnyView>
        private let window: NSWindow
        init(rootView: Content) {
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(rootView.environment(\.accessibilityEnabled, true)))
            host.frame = NSRect(x: 0, y: 0, width: 640, height: 600)
            window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 640, height: 600),
                styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.initialFirstResponder = nil
            window.setIsVisible(true)
            window.makeFirstResponder(nil)
            host.layoutSubtreeIfNeeded()
        }
        func close() {
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
    }
}
