import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class MascotFailureClockTests: XCTestCase {
    private final class Clock {
        var now: Date
        init(_ now: Date) { self.now = now }
    }
    private let epoch = Date(timeIntervalSince1970: 1_800_000_000)

    private func project(_ name: String, bucket: String = "quiet", stamp: String? = nil) throws -> CommandemProject {
        var json: [String: Any] = ["name": name, "working_dir": "/tmp/mascot-owned/\(name)", "bucket": bucket]
        if let stamp { json["agent"] = ["phase": "failed", "updated_at": stamp] }
        return try JSONDecoder().decode(CommandemProject.self, from: JSONSerialization.data(withJSONObject: json))
    }
    private func fractional(_ fraction: String) -> String {
        ISO8601DateFormatter().string(from: epoch).replacingOccurrences(of: "Z", with: ".\(fraction)Z")
    }
    func testFractionalTimestampStaysFreshUntilItsExactBoundary() throws {
        let p = try project("fractional", stamp: fractional("125"))
        XCTAssertTrue(BearMoodFailureFreshness.contains(p, now: epoch.addingTimeInterval(600.124)))
        XCTAssertFalse(BearMoodFailureFreshness.contains(p, now: epoch.addingTimeInterval(600.125)))
    }
    func testFutureTimestampWithinTheSameWholeSecondIsNotFresh() throws {
        let p = try project("future", stamp: fractional("900"))
        XCTAssertFalse(BearMoodFailureFreshness.contains(p, now: epoch.addingTimeInterval(0.125)))
        XCTAssertTrue(BearMoodFailureFreshness.contains(p, now: epoch.addingTimeInterval(0.901)),
                      "one millisecond after the literal avoids binary Date rounding at exact equality")
    }
    func testReasonNamesExcludeStaleFailuresUsingTheSameClock() throws {
        let suite = "MascotFailureClockTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let previous = TranscriptDoc.knownProjectNames
        defer { TranscriptDoc.knownProjectNames = previous }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
        let format = ISO8601DateFormatter()
        model.projects = [try project("fresh", stamp: format.string(from: epoch.addingTimeInterval(-30))),
                          try project("stale", stamp: format.string(from: epoch.addingTimeInterval(-600)))]
        XCTAssertEqual(moodContributors(.failed(1), model: model, now: epoch), ["fresh"])
    }
    func testTimeOnlyTickExpiresFailureAndPreservesExistingDockAndNeedsYouBadges() async throws {
        _ = NSApplication.shared
        let suite = "MascotFailureClockTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        let previousNames = TranscriptDoc.knownProjectNames
        let previousBadge = NSApp.dockTile.badgeLabel
        TestPrefsOverride.active = defaults
        defer {
            MascotDock.resetForTesting()
            NSApp.dockTile.badgeLabel = previousBadge
            TranscriptDoc.knownProjectNames = previousNames
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        defaults.set(20, forKey: "commandem.trayIconSize")
        let center = NotificationCenterStore(defaults: defaults)
        center.loading = false
        let model = CommandemModel(notificationCenter: center, synchronizeManifestPreferences: false)
        model.streamConnected = true
        model.commandemPath = nil
        model.projects = [try project("busy", bucket: "active"),
                          try project("failed", stamp: ISO8601DateFormatter().string(from: epoch)),
                          try project("review", bucket: "attention")]
        model.refreshNotificationCount()
        let clock = Clock(epoch)
        XCTAssertEqual(MenuBarLabel(model: model).moodRefreshInterval, .seconds(15))
        XCTAssertEqual(bearMood(model, now: clock.now), .failed(1))
        let beforeProjects = model.projects
        let beforeNotifications = model.notificationCount
        let beforeNeedsYou = model.needsYouBadgeCount
        XCTAssertGreaterThan(beforeNotifications, 0, "INSTRUMENT_INVALID: owned attention row must produce a positive badge")
        MascotDock.resetForTesting(minGap: 0)
        let view = MenuBarLabel(model: model, moodNow: { clock.now }, moodRefreshInterval: .milliseconds(20))
            .defaultAppStorage(defaults)
        let host = NSHostingView(rootView: AnyView(view))
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 80, height: 40),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        window.contentView = host
        window.orderFront(nil)
        defer {
            host.rootView = AnyView(EmptyView())
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
        var deadline = ContinuousClock.now.advanced(by: .seconds(2))
        while MascotDock.appliedForTesting != .worried && ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTAssertEqual(MascotDock.appliedForTesting, .worried, "INSTRUMENT_INVALID: actual hosted label did not adopt its fresh failure")
        let beforeBadge = NSApp.dockTile.badgeLabel
        XCTAssertEqual(beforeBadge, String(beforeNotifications))
        let beforePrefs = defaults.persistentDomain(forName: suite) ?? [:]
        // Plain reference type, not Observable: this change cannot invalidate
        // SwiftUI. Only the actual off-render task can deliver the transition.
        clock.now = epoch.addingTimeInterval(600)
        deadline = ContinuousClock.now.advanced(by: .seconds(2))
        while MascotDock.appliedForTesting != .commanding && ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTAssertEqual(MascotDock.appliedForTesting, .commanding)
        XCTAssertEqual(model.projects, beforeProjects)
        XCTAssertEqual(model.notificationCount, beforeNotifications)
        XCTAssertEqual(model.needsYouBadgeCount, beforeNeedsYou)
        XCTAssertEqual(NSApp.dockTile.badgeLabel, beforeBadge)
        XCTAssertTrue(NSDictionary(dictionary: beforePrefs).isEqual(to: defaults.persistentDomain(forName: suite) ?? [:]))
        XCTAssertNil(model.commandemPath)
    }
}
