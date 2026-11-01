import XCTest
@testable import CommandemMenuBar

// Original six-method source baseline qualified five healthy passes and one
// HEADER_SINGLE_ROW_BUDGET RED. Matching keeps every legacy delivery admission
// then applies the same pure one-row projection used by ChatNoticeRow.
// This is not actual-view or callback acceptance.
final class ChatNoticeHeaderEligibilityBaselineTests: XCTestCase {
    typealias Input = ChatNoticeHeaderEligibility.Input
    typealias Source = ChatNoticeHeaderEligibility.Source

    func testIndependentInterruptionAndGenericExceedSingleRowBudget() {
        let input = Input(interrupted: true, generic: true)
        XCTAssertTrue(input.interrupted && input.generic, "INPUT_ADMISSION")
        let actual = ChatNoticeHeaderEligibility.legacySources(input)
        XCTAssertEqual(actual, [.interrupted, .generic], "LEGACY_SLOT_DELIVERY_ADMISSION")
        let items = actual.map { source in
            ChatNoticeItem(id: String(describing: source),
                kind: source == .interrupted ? .interrupted : .information,
                title: String(describing: source),
                primaryActionTitle: source == .interrupted ? "Continue" : nil)
        }
        let presentation = ChatNoticeSelection.project(items, state: .init())
        XCTAssertLessThanOrEqual(presentation.visible.count, 1, "HEADER_SINGLE_ROW_BUDGET")
        XCTAssertEqual(presentation.primary?.kind, .interrupted)
        XCTAssertEqual(presentation.remaining.map(\.kind), [.information], "SECONDARY_NOTICE_REACHABLE")
    }

    func testEmptyHasNoHeaderSlots() {
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input()), [])
    }

    func testEverySourceRetainsItsDeclaredHeaderPolicy() {
        let cases: [(WritableKeyPath<Input, Bool>, Source)] = [
            (\.flaggedRefusal, .flaggedRefusal), (\.restoredUnsent, .restoredUnsent),
            (\.interrupted, .interrupted), (\.pendingPeerNote, .pendingPeerNote),
            (\.privacyIssue, .privacyIssue), (\.privacyOverride, .privacyOverride),
            (\.reconnect, .reconnect), (\.limitResume, .limitResume), (\.quotaHold, .quotaHold),
            (\.error, .error), (\.generic, .generic),
            (\.headroom, .headroom), (\.vscode, .vscode)
        ]
        XCTAssertEqual(cases.count, Source.allCases.count, "SOURCE_COVERAGE_ADMISSION")
        for (keyPath, source) in cases {
            var input = Input()
            input[keyPath: keyPath] = true
            XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(input), source == .headroom ? [] : [source])
        }
    }

    func testLegacyRecoveryChainMasksLowerSources() {
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(
            reconnect: true, quotaHold: true, error: true, generic: true)), [.reconnect])
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(
            quotaHold: true, error: true, generic: true)), [.quotaHold])
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(
            error: true, generic: true)), [.error])
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(generic: true)), [.generic])
    }

    func testActualQuotaStateSuppressesHeadroomEvenWhenReconnectMasksQuota() {
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(
            quotaHold: true, headroom: true)), [.quotaHold])
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(
            reconnect: true, quotaHold: true, headroom: true)), [.reconnect])
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(
            reconnect: true, headroom: true)), [.reconnect])
    }

    // Owner feature (ChatLimitResumeCard's own doc comment): "Replaces the
    // quota row while one interrupted reply owns a pending resume." A typed
    // follow-up resume REPLACES the quota banner, it does not stack beside
    // it, and it also masks headroom the same way an active quota hold does.
    func testLimitResumeReplacesQuotaHoldAndSuppressesHeadroom() {
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(
            limitResume: true, quotaHold: true, headroom: true)), [.limitResume])
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(
            reconnect: true, limitResume: true)), [.reconnect],
            "reconnect still masks a pending resume the same way it masks quotaHold")
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(Input(
            limitResume: true, error: true, generic: true)), [.limitResume])
    }

    func testIndependentSiblingsPreserveLegacyOrderAroundExclusiveChain() {
        let input = Input(flaggedRefusal: true, restoredUnsent: true,
            interrupted: true, pendingPeerNote: true, privacyIssue: true,
            privacyOverride: true, reconnect: true, error: true, generic: true,
            headroom: true, vscode: true)
        XCTAssertEqual(ChatNoticeHeaderEligibility.legacySources(input), [
            .flaggedRefusal, .restoredUnsent, .interrupted, .pendingPeerNote,
            .privacyIssue, .privacyOverride, .reconnect, .vscode
        ])
    }
}
