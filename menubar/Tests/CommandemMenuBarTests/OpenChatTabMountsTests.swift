import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class OpenChatTabMountsTests: XCTestCase {
    private func tab(_ key: String = "Harbor", started: Bool = false,
                     ephemeral: Bool = false, file: Bool = false) -> OpenChatTabMount {
        OpenChatTabMount(project: "Harbor", preferenceKey: key, agent: "codex",
                         chatStarted: started, ephemeral: ephemeral, fileTab: file)
    }

    func testMountedIdleTabIsReportedWithoutStartingAChat() {
        let mounts = OpenChatTabMounts(), lease = OpenChatTabMounts.Lease()
        let idle = tab()
        mounts.update(lease, tabs: [idle, tab("Harbor\u{1}started", started: true),
            tab("Harbor\u{1}private", ephemeral: true), tab("Harbor\u{1}file", file: true)])
        XCTAssertEqual(mounts.reportedIdleTabs, [idle], "actual open idle projection is missing or includes ineligible tabs")
        XCTAssertTrue(mounts.isMounted(project: "Harbor", preferenceKey: "Harbor"))
        XCTAssertFalse(mounts.isMounted(project: "Other", preferenceKey: "Harbor"))
        mounts.remove(lease)
        XCTAssertTrue(mounts.reportedIdleTabs.isEmpty)
        XCTAssertFalse(mounts.isMounted(project: "Harbor", preferenceKey: "Harbor"))
    }

    func testNoMountDoesNotInferAnOpenTab() {
        let mounts = OpenChatTabMounts()
        XCTAssertTrue(mounts.reportedIdleTabs.isEmpty)
        XCTAssertFalse(mounts.isMounted(project: "Harbor", preferenceKey: "Harbor"))
        mounts.remove(OpenChatTabMounts.Lease())
        XCTAssertTrue(mounts.reportedIdleTabs.isEmpty)
    }

    func testReplacementAndRemovalAreLeaseScopedAndByteExact() {
        let mounts = OpenChatTabMounts(), first = OpenChatTabMounts.Lease(), second = OpenChatTabMounts.Lease()
        let nfc = "Harbor\u{1}caf\u{e9}", nfd = "Harbor\u{1}cafe\u{301}"
        XCTAssertNotEqual(Data(nfc.utf8), Data(nfd.utf8))
        mounts.update(first, tabs: [tab(nfc)])
        XCTAssertTrue(mounts.isMounted(project: "Harbor", preferenceKey: nfc))
        XCTAssertFalse(mounts.isMounted(project: "Harbor", preferenceKey: nfd))
        mounts.update(first, tabs: [tab(nfd)])
        XCTAssertFalse(mounts.isMounted(project: "Harbor", preferenceKey: nfc))
        XCTAssertTrue(mounts.isMounted(project: "Harbor", preferenceKey: nfd))
        mounts.update(second, tabs: [tab(nfd)])
        XCTAssertEqual(mounts.reportedIdleTabs.count, 1, "two views of one exact tab must not create two publisher rows")
        mounts.remove(first)
        XCTAssertTrue(mounts.isMounted(project: "Harbor", preferenceKey: nfd), "another window still owns its mount")
        mounts.remove(second)
        XCTAssertFalse(mounts.isMounted(project: "Harbor", preferenceKey: nfd))
    }

    func testRemovedLeaseCannotBeRevivedByALateUpdate() {
        let mounts = OpenChatTabMounts(), old = OpenChatTabMounts.Lease()
        mounts.update(old, tabs: [tab()])
        mounts.remove(old)
        mounts.update(old, tabs: [tab()])
        XCTAssertFalse(mounts.isMounted(project: "Harbor", preferenceKey: "Harbor"))
        XCTAssertTrue(mounts.reportedIdleTabs.isEmpty)
        let fresh = OpenChatTabMounts.Lease()
        mounts.update(fresh, tabs: [tab()])
        XCTAssertEqual(mounts.reportedIdleTabs, [tab()])
    }

    func testConflictingHostsRefuseInsteadOfPickingAProviderOrPrivacyState() {
        let mounts = OpenChatTabMounts(), first = OpenChatTabMounts.Lease(), second = OpenChatTabMounts.Lease()
        mounts.update(first, tabs: [tab()])
        let other = OpenChatTabMount(project: "Harbor", preferenceKey: "Harbor", agent: "claude",
                                    chatStarted: false, ephemeral: false, fileTab: false)
        for conflict in [other, tab(ephemeral: true), tab(started: true), tab(file: true)] {
            mounts.update(second, tabs: [conflict])
            XCTAssertTrue(mounts.reportedIdleTabs.isEmpty)
            XCTAssertFalse(mounts.isMounted(project: "Harbor", preferenceKey: "Harbor"))
        }
        mounts.remove(second)
        XCTAssertEqual(mounts.reportedIdleTabs, [tab()])
    }

    func testMountObservationDoesNotTurnPrivateOrStartedTabsIntoIdleReports() {
        let mounts = OpenChatTabMounts(), lease = OpenChatTabMounts.Lease()
        mounts.update(lease, tabs: [tab("Harbor\u{1}private", ephemeral: true),
                                  tab("Harbor\u{1}started", started: true), tab("Harbor\u{1}file", file: true)])
        XCTAssertTrue(mounts.reportedIdleTabs.isEmpty)
        XCTAssertTrue(mounts.isMounted(project: "Harbor", preferenceKey: "Harbor\u{1}private"))
        XCTAssertTrue(mounts.isMounted(project: "Harbor", preferenceKey: "Harbor\u{1}started"))
        XCTAssertFalse(mounts.isMounted(project: "Harbor", preferenceKey: "Harbor\u{1}file"))
    }

    func testCapturedMountSurvivesItsOwnStartButNotRemovalOrReplacement() throws {
        let mounts = OpenChatTabMounts(), lease = OpenChatTabMounts.Lease()
        mounts.update(lease, tabs: [tab()])
        let witness = try XCTUnwrap(mounts.captureIdle(project: "Harbor", preferenceKey: "Harbor"))
        mounts.update(lease, tabs: [tab(started: true)])
        XCTAssertTrue(mounts.isCurrent(witness), "owned startup is not an unmount")
        XCTAssertNil(mounts.captureIdle(project: "Harbor", preferenceKey: "Harbor"))
        mounts.remove(lease)
        mounts.update(OpenChatTabMounts.Lease(), tabs: [tab()])
        XCTAssertFalse(mounts.isCurrent(witness), "reopened identical text is a different mount lifetime")
    }

    func testUnrelatedTabChangesDoNotInvalidateTheCapturedTarget() throws {
        let mounts = OpenChatTabMounts(), lease = OpenChatTabMounts.Lease()
        mounts.update(lease, tabs: [tab()])
        let witness = try XCTUnwrap(mounts.captureIdle(project: "Harbor", preferenceKey: "Harbor"))
        mounts.update(lease, tabs: [tab(), tab("Harbor\u{1}other")])
        XCTAssertTrue(mounts.isCurrent(witness), "adding an unrelated tab must not lose a claimed note")
        mounts.update(lease, tabs: [tab("Harbor\u{1}other"), tab()])
        XCTAssertTrue(mounts.isCurrent(witness), "reordering tabs does not change the target's lifetime")
        mounts.update(lease, tabs: [tab("Harbor\u{1}other")])
        mounts.update(lease, tabs: [tab("Harbor\u{1}other"), tab()])
        XCTAssertFalse(mounts.isCurrent(witness), "closing and reopening the target must still invalidate it")
    }
}
