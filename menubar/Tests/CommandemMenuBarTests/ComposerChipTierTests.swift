import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Chip label tiers and the Admiral identity (owner-approved 2026-11-29).
@MainActor
final class ComposerChipTierTests: XCTestCase {
    private func label(_ agent: String, _ model: String?, _ effort: String, wide: Bool) -> String {
        ComposerProviderPill.visibleLabel(agent: agent, model: model, effort: effort, compact: !wide)
    }

    func testTierBoundaryIsTheExistingFiveHundredSixtyPointThreshold() {
        XCTAssertFalse(ComposerStripMetrics.isCompact(width: 560))
        XCTAssertTrue(ComposerStripMetrics.isCompact(width: 559))
    }

    func testWideTierKeepsTheFullLabel() {
        XCTAssertEqual(label("claude", "Opus 5.5", "high", wide: true), "Claude Opus 5.5 · High")
        XCTAssertEqual(label("codex", "gpt-6.1-sol", "high", wide: true), "Codex GPT-6.1-Sol · High")
        XCTAssertEqual(label("claude", "Opus 5.5", "default", wide: true), "Claude Opus 5.5 · Default reasoning")
        XCTAssertEqual(label("claude", nil, "high", wide: true), "Claude Default model · High")
    }

    func testNarrowTierDropsTheAgentNameOnceAModelIsSet() {
        XCTAssertEqual(label("claude", "Opus 5.5", "high", wide: false), "Opus 5.5 · High")
        XCTAssertEqual(label("codex", "gpt-6.1-sol", "xhigh", wide: false), "GPT-6.1-Sol · Extra high")
        XCTAssertEqual(label("gemini", "synthetic", "high", wide: false), "synthetic",
                       "a provider without an effort choice shows no suffix")
    }

    func testNarrowTierDropsTheDefaultEffortSuffix() {
        XCTAssertEqual(label("claude", "Opus 5.5", "default", wide: false), "Opus 5.5")
        XCTAssertEqual(label("claude", "Opus 5.5", "", wide: false), "Opus 5.5")
    }

    func testNarrowTierKeepsTheAgentWhenNoModelIsSet() {
        XCTAssertEqual(label("claude", nil, "high", wide: false), "Claude Default model · High")
        XCTAssertEqual(label("claude", "default", "default", wide: false), "Claude Default model")
    }

    func testNarrowTierStaysWithinItsCap() {
        let long = String(repeating: "synthetic-model-", count: 10)
        let value = label("claude", long, "high", wide: false)
        XCTAssertLessThanOrEqual(value.count, 40)
        XCTAssertTrue(value.hasSuffix(" · High"))
        XCTAssertFalse(value.hasPrefix("Claude "))
    }

    func testTheAdmiralShowsItsBadgeThenTheModelLabelWithoutAnyToggle() {
        _ = NSApplication.shared
        func width<V: View>(_ view: V) -> CGFloat {
            let host = NSHostingView(rootView: view)
            host.layoutSubtreeIfNeeded()
            return host.fittingSize.width
        }
        let badgeOnly = width(AdmiralComposerIdentity(isAdmiral: true) { EmptyView() })
        let withModel = width(AdmiralComposerIdentity(isAdmiral: true) {
            Text("Opus 5.5 · High").font(.caption).composerChip()
        })
        XCTAssertGreaterThan(withModel, badgeOnly + 40, "the model label is visible at first paint, with no click")
        let ordinary = width(AdmiralComposerIdentity(isAdmiral: false) { Text("Opus 5.5 · High").font(.caption) })
        XCTAssertLessThan(ordinary, withModel, "other chats show only the pill, without the Admiral badge")
    }
}
