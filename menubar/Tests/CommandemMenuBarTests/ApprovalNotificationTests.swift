import XCTest
@testable import CommandemMenuBar

final class ApprovalNotificationTests: XCTestCase {
    private func item(_ id: String, project: String = "Commandem") -> ApprovalItem {
        ApprovalItem(id: id, project: project, tool: "Bash", preview: "go test ./...")
    }

    func testOnlyNewApprovalIDsProduceNotifications() {
        let incoming = [item("seen"), item("fresh"), item("other", project: "Pathem")]
        XCTAssertEqual(
            approvalNotificationCandidates(notified: ["seen"], incoming: incoming).map(\.id),
            ["fresh", "other"])
    }

    func testCapApprovalProducesTouchIDNotificationCopy() {
        let cap = ApprovalItem(id: "cap-1", project: "Commandem", tool: "CapBroker",
                               preview: "git push origin main", kind: "cap")
        XCTAssertEqual(approvalNotificationCandidates(notified: [], incoming: [cap]).map(\.id),
                       ["cap-1"])
        let copy = approvalNotificationCopy(cap)
        XCTAssertEqual(copy.title, "Touch ID needed · Commandem")
        XCTAssertTrue(copy.body.contains("fingerprint"))
    }

    func testClickRouteRequiresFreshExactApproval() throws {
        let data = try JSONEncoder().encode([item("a1"), item("a2", project: "Pathem")])
        XCTAssertTrue(ApprovalNotificationRoute.contains(
            data, reference: "a1", project: "Commandem"))
        XCTAssertFalse(ApprovalNotificationRoute.contains(
            data, reference: "a1", project: "Pathem"))
        XCTAssertFalse(ApprovalNotificationRoute.contains(
            data, reference: "stale", project: "Commandem"))
        XCTAssertFalse(ApprovalNotificationRoute.contains(
            Data("not json".utf8), reference: "a1", project: "Commandem"))
    }

    func testNativeContentCarriesOnlyTheApprovalRoute() {
        let content = NotificationManager.content(
            title: "Approval needed", body: "Bash is waiting.",
            destination: "approval", reference: "a1", project: "Commandem")
        XCTAssertEqual(content.userInfo["destination"] as? String, "approval")
        XCTAssertEqual(content.userInfo["reference"] as? String, "a1")
        XCTAssertEqual(content.userInfo["project"] as? String, "Commandem")
        XCTAssertEqual(content.userInfo["commandem_kind"] as? String, "system")
        XCTAssertEqual(content.userInfo["commandem_attempt"] as? String, "1")
        XCTAssertEqual(content.categoryIdentifier, NotificationManager.evidenceCategory)
        XCTAssertNotNil(content.sound)
        XCTAssertFalse(content.userInfo.values.contains { String(describing: $0).contains("go test") })
    }

    func testAlertContentCanSuppressSound() {
        let content = NotificationManager.content(
            title: "Attention", body: "A project needs you.", playsSound: false)
        XCTAssertNil(content.sound)
    }

    func testNotificationEvidenceIdentityIsContentFreeAndFeedPrefixStable() {
        let plain = NotificationEvidence.token("observation-1")
        let feed = NotificationEvidence.token("commandem-feed:observation-1")
        XCTAssertEqual(plain, feed)
        XCTAssertTrue(plain.hasPrefix("notification-"))
        XCTAssertFalse(plain.contains("observation"))
    }

    func testAttemptCounterIsBoundedAndCountsOnlyRetainedIdentities() {
        let counter = NotificationAttemptCounter(limit: 2)
        XCTAssertEqual(counter.next(for: "notification-a"), 1)
        XCTAssertEqual(counter.next(for: "notification-a"), 2)
        XCTAssertEqual(counter.next(for: "notification-b"), 1)
        XCTAssertEqual(counter.next(for: "notification-c"), 1)
        XCTAssertEqual(counter.next(for: "notification-a"), 1,
                       "an evicted identity starts a new bounded observation window")
    }

    func testDeliveredObservationRequiresTheExactRequestIdentity() {
        XCTAssertTrue(NotificationManager.delivered(
            identifier: "request-2", among: ["request-1", "request-2"]))
        XCTAssertFalse(NotificationManager.delivered(
            identifier: "request", among: ["request-1", "request-2"]))
    }

    func testPrivateRequestsCannotInfluenceLaterStandardAttemptOrdinals() {
        // ISOLATION: PrivacyModePrefs has an injectable `defaults:` param
        // defaulting to TestPrefsOverride.defaults -- armed here so this
        // write lives in an isolated suite instead of racing other
        // `swift test` processes on the real, shared UserDefaults.standard
        // domain.
        let project = "notification-privacy-" + UUID().uuidString
        let key = PrivacyModePrefs.projectKey(project)
        let suiteName = "commandem-approval-notification-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        defaults.set(PrivacyMode.strict.rawValue, forKey: key)
        XCTAssertEqual(NotificationEvidence.beginRequest(
            identifier: project, kind: .plan, project: project), 1)
        XCTAssertEqual(NotificationEvidence.beginRequest(
            identifier: project, kind: .plan, project: project), 1)

        defaults.set(PrivacyMode.standard.rawValue, forKey: key)
        XCTAssertEqual(NotificationEvidence.beginRequest(
            identifier: project, kind: .plan, project: project), 1)
        XCTAssertEqual(NotificationEvidence.beginRequest(
            identifier: project, kind: .plan, project: project), 2)
    }
}
