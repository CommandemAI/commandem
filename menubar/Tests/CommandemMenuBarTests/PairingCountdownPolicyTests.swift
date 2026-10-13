import XCTest
@testable import CommandemMenuBar

// Owner request (2026-10-13): a more generous pairing timer, with a visible
// indicator and automatic refresh while the panel is open. These assert the
// PURE decision core (PairingCountdownPolicy) the ticking leaf
// (PairingCountdownView) and the panes (PairingSection/ConnectPhonePanel)
// both defer to -- formatting, phase transitions at the expiry/cap/paired
// boundaries, and the re-arm/baseline bookkeeping. No SwiftUI, no timers, no
// subprocess calls: every case is a plain Date/array in, value out.
final class PairingCountdownPolicyTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 1_000_000)

    func testFormattedRemainingBoundaries() {
        for (seconds, expected) in [
            (0, "Expires in 0:00"),
            (5, "Expires in 0:05"),
            (59, "Expires in 0:59"),
            (60, "Expires in 1:00"),
            (299, "Expires in 4:59"),
            (300, "Expires in 5:00"),
            (-1, "Expires in 0:00"),
        ] {
            XCTAssertEqual(PairingCountdownPolicy.formattedRemaining(seconds), expected,
                           "seconds=\(seconds)")
        }
    }

    func testSecondsRemainingRoundsUpSoDisplayNeverShowsZeroWhileStillActive() {
        // 4.2s left must read as "5" (ceil), not "4" -- a floor here would
        // show "0:00" for nearly a full second before actually expiring.
        let expiresAt = epoch.addingTimeInterval(4.2)
        XCTAssertEqual(PairingCountdownPolicy.secondsRemaining(expiresAt: expiresAt, now: epoch), 5)
        XCTAssertEqual(PairingCountdownPolicy.secondsRemaining(expiresAt: epoch, now: epoch), 0)
        XCTAssertEqual(PairingCountdownPolicy.secondsRemaining(expiresAt: epoch.addingTimeInterval(-1), now: epoch), 0)
    }

    func testPhaseActiveWhileTimeRemains() {
        let state = PairingCountdownPolicy.State.initial(
            expiresAt: epoch.addingTimeInterval(300), currentDeviceNames: [])
        let phase = PairingCountdownPolicy.phase(for: state, now: epoch, currentDeviceNames: [])
        XCTAssertEqual(phase, .active(secondsRemaining: 300))
        XCTAssertFalse(PairingCountdownPolicy.shouldAutoRearm(phase))
    }

    func testPhaseExpiredUnderTheCapRequestsAutoRearm() {
        let state = PairingCountdownPolicy.State(
            expiresAt: epoch, autoRefreshCount: 0, baselineDeviceNames: [])
        let phase = PairingCountdownPolicy.phase(for: state, now: epoch.addingTimeInterval(1), currentDeviceNames: [])
        XCTAssertEqual(phase, .expired)
        XCTAssertTrue(PairingCountdownPolicy.shouldAutoRearm(phase))
    }

    func testPhaseCapReachedStopsRequestingAutoRearm() {
        // Exactly at the cap (not one past it) must already stop -- an
        // off-by-one here would mean a 7th silent refresh.
        let atCap = PairingCountdownPolicy.State(
            expiresAt: epoch, autoRefreshCount: PairingCountdownPolicy.maxAutoRefreshes, baselineDeviceNames: [])
        let phase = PairingCountdownPolicy.phase(for: atCap, now: epoch.addingTimeInterval(1), currentDeviceNames: [])
        XCTAssertEqual(phase, .capReached)
        XCTAssertFalse(PairingCountdownPolicy.shouldAutoRearm(phase))

        let justUnderCap = PairingCountdownPolicy.State(
            expiresAt: epoch, autoRefreshCount: PairingCountdownPolicy.maxAutoRefreshes - 1, baselineDeviceNames: [])
        XCTAssertEqual(
            PairingCountdownPolicy.phase(for: justUnderCap, now: epoch.addingTimeInterval(1), currentDeviceNames: []),
            .expired)
    }

    func testPhasePairedOutranksExpiredAndCapReached() {
        // Even an expired, cap-reached session must report success the
        // instant a new device shows up -- the job is done regardless of
        // the clock.
        let state = PairingCountdownPolicy.State(
            expiresAt: epoch, autoRefreshCount: PairingCountdownPolicy.maxAutoRefreshes,
            baselineDeviceNames: ["Desk"])
        let phase = PairingCountdownPolicy.phase(
            for: state, now: epoch.addingTimeInterval(1), currentDeviceNames: ["Desk", "iPhone"])
        XCTAssertEqual(phase, .paired(deviceName: "iPhone"))
        XCTAssertFalse(PairingCountdownPolicy.shouldAutoRearm(phase))
    }

    func testPhasePairedAlsoOutranksAnActiveUnexpiredCode() {
        // A phone can pair well before the code would have expired on its
        // own; success must not wait for expiry.
        let state = PairingCountdownPolicy.State.initial(
            expiresAt: epoch.addingTimeInterval(250), currentDeviceNames: [])
        let phase = PairingCountdownPolicy.phase(for: state, now: epoch, currentDeviceNames: ["iPhone"])
        XCTAssertEqual(phase, .paired(deviceName: "iPhone"))
    }

    func testOnlyADeviceAbsentFromTheSessionBaselineCountsAsNewlyPaired() {
        // A device that was ALREADY paired before this session started must
        // never be mistaken for a fresh pairing (e.g. re-opening the panel
        // with an existing device still listed).
        let state = PairingCountdownPolicy.State.initial(
            expiresAt: epoch.addingTimeInterval(300), currentDeviceNames: ["Desk"])
        let phase = PairingCountdownPolicy.phase(for: state, now: epoch, currentDeviceNames: ["Desk"])
        XCTAssertEqual(phase, .active(secondsRemaining: 300))
    }

    func testInitialResetsBaselineAndCount() {
        let state = PairingCountdownPolicy.State.initial(
            expiresAt: epoch, currentDeviceNames: ["Desk", "iPad"])
        XCTAssertEqual(state.autoRefreshCount, 0)
        XCTAssertEqual(state.baselineDeviceNames, ["Desk", "iPad"])
    }

    func testAfterAutoRearmAdvancesCountButPreservesBaseline() {
        let started = PairingCountdownPolicy.State.initial(
            expiresAt: epoch, currentDeviceNames: ["Desk"])
        let rearmedOnce = started.afterAutoRearm(expiresAt: epoch.addingTimeInterval(300))
        XCTAssertEqual(rearmedOnce.autoRefreshCount, 1)
        XCTAssertEqual(rearmedOnce.baselineDeviceNames, ["Desk"],
                       "the baseline must stay session-start devices, not the latest poll")
        XCTAssertEqual(rearmedOnce.expiresAt, epoch.addingTimeInterval(300))

        // Driving it to exactly the cap must read as capReached once expired,
        // not one refresh later or earlier.
        var state = started
        for _ in 0..<PairingCountdownPolicy.maxAutoRefreshes {
            state = state.afterAutoRearm(expiresAt: epoch)
        }
        XCTAssertEqual(state.autoRefreshCount, PairingCountdownPolicy.maxAutoRefreshes)
        XCTAssertEqual(
            PairingCountdownPolicy.phase(for: state, now: epoch.addingTimeInterval(1), currentDeviceNames: []),
            .capReached)
    }

    func testStatusTextNamesTheDeviceOnSuccess() {
        XCTAssertEqual(
            PairingCountdownPolicy.statusText(for: .paired(deviceName: "Jonathan's iPhone")),
            "Paired Jonathan's iPhone.")
        XCTAssertEqual(
            PairingCountdownPolicy.statusText(for: .active(secondsRemaining: 65)),
            "Expires in 1:05")
        XCTAssertEqual(
            PairingCountdownPolicy.statusText(for: .capReached),
            "Code expired. Generate a new code to keep pairing.")
    }
}
