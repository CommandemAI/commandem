import XCTest
@testable import CommandemMenuBar

/// Matching-only draft for a new pure type. Not an old-API RED baseline.
final class ChatNoticeOccurrenceRevisionsTests: XCTestCase {
    func testFreshKindsHaveNoOccurrence() {
        let ids = ChatNoticeOccurrenceRevisions()
        for kind in ChatNoticeOccurrenceRevisions.Kind.allCases {
            XCTAssertNil(ids.current(kind))
            XCTAssertFalse(ids.identityExhausted(kind))
        }
    }
    func testEqualContentPublicationHasANewIdentityWithoutReadingContent() {
        var ids = ChatNoticeOccurrenceRevisions()
        ids.published(.lastError)
        let old = ids.current(.lastError)
        ids.published(.lastError)
        XCTAssertNotEqual(ids.current(.lastError), old)
        XCTAssertEqual(ids.current(.lastError)?.revision, 2)
    }
    func testClearedAndRepublishedIdentityNeverMatchesStaleAction() {
        var ids = ChatNoticeOccurrenceRevisions()
        ids.published(.pendingAnnounceNote)
        let old = ids.current(.pendingAnnounceNote)
        ids.cleared(.pendingAnnounceNote)
        XCTAssertNil(ids.current(.pendingAnnounceNote))
        ids.published(.pendingAnnounceNote)
        XCTAssertNotEqual(ids.current(.pendingAnnounceNote), old)
    }
    func testDifferentKindsCannotCollideAtSameRevision() {
        var ids = ChatNoticeOccurrenceRevisions()
        ids.published(.restoredUnsent)
        ids.published(.lastError)
        XCTAssertEqual(ids.current(.restoredUnsent)?.revision, 1)
        XCTAssertEqual(ids.current(.lastError)?.revision, 1)
        XCTAssertNotEqual(ids.current(.restoredUnsent), ids.current(.lastError))
    }
    func testEndingAndBeginningEpisodeRenewsIdentity() {
        var ids = ChatNoticeOccurrenceRevisions()
        ids.beganEpisode(.quotaHold)
        let first = ids.current(.quotaHold)
        ids.cleared(.quotaHold)
        XCTAssertNil(ids.current(.quotaHold))
        ids.beganEpisode(.quotaHold)
        XCTAssertNotEqual(ids.current(.quotaHold), first)
        XCTAssertNil(ids.current(.reconnect))
    }
    func testClearingInactiveKindDoesNotMutateAnotherKind() {
        var ids = ChatNoticeOccurrenceRevisions()
        ids.published(.interrupted)
        let before = ids
        ids.cleared(.reconnect)
        XCTAssertEqual(ids, before)
    }
}
