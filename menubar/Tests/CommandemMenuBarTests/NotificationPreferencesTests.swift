import XCTest
@testable import CommandemMenuBar

@MainActor
final class NotificationPreferencesTests: XCTestCase {
    private func isolatedDefaults() -> (UserDefaults, String) {
        let suite = "NotificationPreferencesTests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        return (defaults, suite)
    }

    func testDefaultsMatchTheProductPriorityContract() {
        XCTAssertEqual(NotificationPreferences.defaultDelivery(for: .approval), .critical)
        XCTAssertEqual(NotificationPreferences.defaultDelivery(for: .review), .alert)
        XCTAssertEqual(NotificationPreferences.defaultDelivery(for: .blocked), .alert)
        XCTAssertEqual(NotificationPreferences.defaultDelivery(for: .directiveSync), .alert)
        XCTAssertEqual(NotificationPreferences.defaultDelivery(for: .run), .silent)
        XCTAssertEqual(NotificationPreferences.defaultDelivery(for: .message), .silent)
    }

    // The 2026-10-13 notification-center redesign's headline fix
    // (docs/design-notification-center.md): killed/system previously
    // defaulted .critical despite being structurally non-actionable (every
    // killed run is a deliberate owner-initiated `commandem kill`, never a
    // surprise; system is a developer render/hang diagnostic). Both must
    // default OFF so they no longer count toward the badge/pane by default.
    func testKilledAndSystemDefaultOff() {
        let (defaults, suite) = isolatedDefaults()
        defer { defaults.removePersistentDomain(forName: suite) }
        XCTAssertEqual(NotificationPreferences.defaultDelivery(for: .killed), .off)
        XCTAssertEqual(NotificationPreferences.defaultDelivery(for: .system), .off)
        XCTAssertFalse(NotificationPreferences.includes(.killed, defaults: defaults))
        XCTAssertFalse(NotificationPreferences.includes(.system, defaults: defaults))
    }

    func testDeliveryControlsNativeBannerAndSoundIndependently() {
        let (defaults, suite) = isolatedDefaults()
        defer { defaults.removePersistentDomain(forName: suite) }

        XCTAssertEqual(NotificationPreferences.nativePresentation(
            for: .approval, defaults: defaults),
            NativeNotificationPresentation(playsSound: true))

        NotificationPreferences.setDelivery(.alert, for: .approval, defaults: defaults)
        XCTAssertEqual(NotificationPreferences.nativePresentation(
            for: .approval, defaults: defaults),
            NativeNotificationPresentation(playsSound: false))

        defaults.set(false, forKey: NotificationPreferences.bannerKey)
        XCTAssertNil(NotificationPreferences.nativePresentation(for: .approval, defaults: defaults))
        defaults.set(true, forKey: NotificationPreferences.bannerKey)
        NotificationPreferences.setDelivery(.silent, for: .approval, defaults: defaults)
        XCTAssertNil(NotificationPreferences.nativePresentation(for: .approval, defaults: defaults))
    }

    func testTypePolicyFiltersAndReordersTheSharedFeed() {
        let (defaults, suite) = isolatedDefaults()
        defer { defaults.removePersistentDomain(forName: suite) }
        let review = NotifItem(id: "review", kind: .review, urgency: 90, project: "a",
                               title: "Review", detail: "", age: "", ref: "1",
                               url: nil, node: nil, pattern: nil)
        let message = NotifItem(id: "message", kind: .message, urgency: 10, project: "b",
                                title: "Message", detail: "", age: "", ref: "2",
                                url: nil, node: nil, pattern: nil)

        NotificationPreferences.setDelivery(.critical, for: .message, defaults: defaults)
        XCTAssertEqual(NotificationPreferences.sort([review, message], defaults: defaults).map(\.id),
                       ["message", "review"])
        NotificationPreferences.setDelivery(.off, for: .message, defaults: defaults)
        XCTAssertFalse(NotificationPreferences.includes(.message, defaults: defaults))
        XCTAssertTrue(NotificationPreferences.includes(.review, defaults: defaults))
    }

    func testFeedAndBadgeMastersDoNotStrandClearableItems() {
        let (defaults, suite) = isolatedDefaults()
        defer { defaults.removePersistentDomain(forName: suite) }
        let store = NotificationCenterStore(defaults: defaults)
        let model = CommandemModel()
        store.inboxItems = [.init(kind: "review", urgency: 60, project: "demo",
                                  title: "Ready", detail: nil, ref: "42", action: "review",
                                  url: nil, age: nil, node: nil)]

        defaults.set(false, forKey: NotificationPreferences.feedKey)
        XCTAssertTrue(store.items(model: model).isEmpty)
        XCTAssertEqual(store.clearableItems(model: model).count, 1)
        XCTAssertEqual(store.count(model: model), 1)

        defaults.set(false, forKey: NotificationPreferences.badgeKey)
        XCTAssertEqual(store.count(model: model), 0)
        XCTAssertEqual(store.clearableItems(model: model).count, 1)
    }

    func testEveryTypeHasAResettablePreferenceKey() {
        let typeKeys = Set(NotifKind.allCases.map(NotificationPreferences.deliveryKey))
        XCTAssertTrue(typeKeys.isSubset(of: Set(NotificationPreferences.resettableKeys)))
        XCTAssertEqual(typeKeys.count, NotifKind.allCases.count)
    }

    func testBackgroundFeedAnnouncesOnlyNewNonStreamObservations() {
        let oldReview = item("review", kind: .review)
        let newMessage = item("message", kind: .message)
        let streamApproval = item("approval", kind: .approval)
        let known = [NotificationCenterStore.observationKey(oldReview)]

        XCTAssertEqual(NotificationCenterStore.nativeAnnouncementCandidates(
            [oldReview, newMessage, streamApproval], known: Set(known)).map(\.id),
            ["message"])
        XCTAssertTrue(NotificationCenterStore.independentlyDeliveredKinds.contains(.approval))
        XCTAssertTrue(NotificationCenterStore.independentlyDeliveredKinds.contains(.attention))
        XCTAssertTrue(NotificationCenterStore.independentlyDeliveredKinds.contains(.run))
    }

    private func item(_ id: String, kind: NotifKind) -> NotifItem {
        NotifItem(id: id, kind: kind, urgency: 10, project: "demo",
                  title: id, detail: "", age: "", ref: id,
                  url: nil, node: nil, pattern: nil)
    }
}
