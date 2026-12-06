import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AdmiralLaunchReportTests: XCTestCase {
    func testReportTextUsesObservedOutcomeAndCounts() {
        let online = AdmiralLaunchReport(outcome: .online(restored: 6, expected: 6))
        let partial = AdmiralLaunchReport(outcome: .online(restored: 5, expected: 6), pendingWakes: 2, ownerSteps: 1)
        let unavailable = AdmiralLaunchReport(outcome: .unavailable(.signInRequired))
        XCTAssertEqual(online.greeting, "Admiral online. 6 of 6 lanes back.")
        XCTAssertEqual(partial.greeting, "Admiral online. 5 of 6 lanes back, 1 needs you.")
        XCTAssertEqual(unavailable.greeting, "Admiral unavailable: sign-in required. Sign in from Settings.")
        XCTAssertEqual(partial.wake(interrupted: true),
                       "@Admiral Relaunch complete. Admiral online. 5 of 6 lanes back, 1 needs you. Pending Lookout wakes: 2. Owner steps: 1. Continue where you left off.")
        XCTAssertTrue(online.wake(interrupted: false).contains("Pending Lookout wakes: unknown"))
    }

    func testGreetingSnapshotCasesRenderInBothThemes() {
        for (name, report) in AdmiralSnapshotCatalog.launchGreetings {
            for scheme: ColorScheme in [.light, .dark] {
                let label = scheme == .light ? "light" : "dark"
                XCTAssertTrue(AdmiralSnapshotCatalog.names.contains("admiral-launch-\(name)-\(label).png"))
                let renderer = ImageRenderer(content: AdmiralLaunchBubble(report: report) {}
                    .frame(width: 380).environment(\.colorScheme, scheme))
                XCTAssertNotNil(renderer.cgImage)
            }
        }
        XCTAssertEqual(AdmiralSnapshotCatalog.launchGreetings.count, 3)
    }
}
