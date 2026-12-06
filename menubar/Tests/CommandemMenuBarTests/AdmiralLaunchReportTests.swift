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
                // Rendered at its own size (no outer frame): the bubble must
                // carry its width, or a titlebar squeezes it to nothing.
                let renderer = ImageRenderer(content: AdmiralLaunchBubble(report: report) {}
                    .environment(\.colorScheme, scheme))
                renderer.scale = 1
                let image = renderer.cgImage
                XCTAssertGreaterThan(image?.width ?? 0, 120, "\(name)-\(label) rendered too narrow")
                XCTAssertGreaterThan(image?.height ?? 0, 14, "\(name)-\(label) rendered too short")
            }
        }
        XCTAssertEqual(AdmiralSnapshotCatalog.launchGreetings.count, 3)
    }
}
