import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Composer redesign (Mission: composer glass-dock + two-tier strip, owner
/// 2026-10-20): pure-logic coverage for the narrow-width strip collapse, the
/// density-scaled shared pill token, and the merged-pill label combinators --
/// plus the Equatable boundary the merged mode pill's new `compact` field
/// must actually move (the "an index-matched instrument must assert its own
/// count" doctrine, applied to a boolean instead of an array this time).
@MainActor
final class ComposerRedesignTests: XCTestCase {

    // MARK: ComposerStripMetrics -- the narrow-width collapse threshold

    func testStripIsNotCompactAtTheRealSplitPaneWidth() {
        // The project's own prior measurement of the real split-pane width
        // the old ViewThatFits fallback existed to handle.
        XCTAssertFalse(ComposerStripMetrics.isCompact(width: 720),
                       "the full-label strip must fit at the measured real pane width")
    }

    func testStripIsCompactAtANarrowSecondaryPaneWidth() {
        XCTAssertTrue(ComposerStripMetrics.isCompact(width: 360),
                      "a narrow secondary pane must collapse to compact labels, not clip")
    }

    func testStripCompactThresholdIsExclusiveOnBothSides() {
        let t = ComposerStripMetrics.compactThreshold
        XCTAssertFalse(ComposerStripMetrics.isCompact(width: t))
        XCTAssertTrue(ComposerStripMetrics.isCompact(width: t - 1))
    }

    // MARK: ComposerStripMetrics -- round 2, the Loadout overflow collapse
    // ("drop whole chips, never partial ones", coordinator review 2026-10-20)

    func testLoadoutShowsInlineAtARealisticNarrowPaneWidth() {
        // The coordinator's own "roughly 360pt" narrow case: Loadout must
        // still render (icon-only, by the compact test above) rather than
        // collapsing into the overflow menu -- there is real headroom at
        // this width.
        XCTAssertTrue(ComposerStripMetrics.showsLoadoutInline(width: 360))
    }

    func testLoadoutFoldsIntoOverflowOnlyBelowItsOwnNarrowerThreshold() {
        let t = ComposerStripMetrics.loadoutOverflowThreshold
        XCTAssertTrue(ComposerStripMetrics.showsLoadoutInline(width: t))
        XCTAssertFalse(ComposerStripMetrics.showsLoadoutInline(width: t - 1),
                       "below the threshold Loadout must fold WHOLE into the overflow menu, never render partially")
    }

    func testStripNeverClipsAtTheNarrowCaseByArithmetic() {
        // The worst-case ALWAYS-visible width (provider pill + telemetry
        // glyph + exactly one of {Loadout inline, the overflow trigger} --
        // never both, never neither) must fit inside the coordinator's
        // ~360pt narrow case with real headroom, proving "never clips" by
        // arithmetic rather than by eyeballing a screenshot.
        XCTAssertLessThan(ComposerStripMetrics.worstCaseAlwaysVisibleWidth(), 360)
    }

    // MARK: ComposerChip -- density scaling (the design-notes "open question" fix)

    func testComposerChipFontSizeScalesWithDensity() {
        let compact = ComposerChip.fontSize(density: "compact")
        let regular = ComposerChip.fontSize(density: "regular")
        let large = ComposerChip.fontSize(density: "large")
        XCTAssertLessThan(compact, regular, "compact must shrink the pill font, not leave it fixed")
        XCTAssertGreaterThan(large, regular, "large must grow the pill font, not leave it fixed")
    }

    func testComposerChipSymbolSizeScalesWithDensity() {
        let compact = ComposerChip.symbolSize(density: "compact")
        let regular = ComposerChip.symbolSize(density: "regular")
        let large = ComposerChip.symbolSize(density: "large")
        XCTAssertLessThan(compact, regular)
        XCTAssertGreaterThan(large, regular)
    }

    func testComposerChipDensityDefaultsMatchTheOldFixedConstants() {
        // Regular density must reproduce the pre-redesign fixed values
        // within a point, so Compact/Regular/Large stays additive, not a
        // silent visual regression for anyone already on the default.
        XCTAssertEqual(ComposerChip.fontSize(density: "regular"), 11, accuracy: 0.5)
        XCTAssertEqual(ComposerChip.symbolSize(density: "regular"), 9, accuracy: 0.5)
    }

    // MARK: ComposerControlsCluster -- the merged mode + auto-continue pill

    func testCombinedModeLabelAppendsLoopOnlyWhenArmed() {
        XCTAssertEqual(ComposerControlsCluster.combinedModeLabel(modeLabel: "Standard", autoContinueOn: false),
                      "Standard", "the default mode's own name is never blank")
        XCTAssertEqual(ComposerControlsCluster.combinedModeLabel(modeLabel: "Full", autoContinueOn: true),
                      "Full · loop")
        XCTAssertEqual(ComposerControlsCluster.combinedModeLabel(modeLabel: "Plan", autoContinueOn: false),
                      "Plan")
    }

    func testComposerControlsClusterEqualityExcludesReferencesIncludesCompact() {
        let chatA = CommandemChat(), chatB = CommandemChat()
        let modelA = CommandemModel(), modelB = CommandemModel()
        let sessions: [CommandemSessions.SessionInfo] = []
        let a = ComposerControlsCluster(chat: chatA, model: modelA, mode: .constant("default"),
                                        pick: .constant(.auto), sessions: sessions,
                                        sessionLabel: "Auto", chatAgent: "claude", compact: false)
        let b = ComposerControlsCluster(chat: chatB, model: modelB, mode: .constant("default"),
                                        pick: .constant(.auto), sessions: sessions,
                                        sessionLabel: "Auto", chatAgent: "claude", compact: false)
        XCTAssertEqual(a, b, "a different chat/model REFERENCE with identical value data must still compare equal")
        let c = ComposerControlsCluster(chat: chatA, model: modelA, mode: .constant("default"),
                                        pick: .constant(.auto), sessions: sessions,
                                        sessionLabel: "Auto", chatAgent: "claude", compact: true)
        XCTAssertNotEqual(a, c, "compact must move the key or the merged pill's label collapse freezes stale")
    }

    // MARK: ComposerProviderPill -- the merged agent/model/effort label

    func testProviderPillCombinedLabelOmitsEffortWhenNotShown() {
        XCTAssertEqual(ComposerProviderPill.combinedLabel(agentLabel: "Claude", modelLabel: "Opus", effortLabel: nil),
                      "Claude · Opus")
    }

    func testProviderPillCombinedLabelIncludesEffortWhenShown() {
        XCTAssertEqual(ComposerProviderPill.combinedLabel(agentLabel: "Claude", modelLabel: "Opus", effortLabel: "High"),
                      "Claude · Opus · High")
    }

    // Coordinator review round 4 (2026-10-21, live-capture evidence): a
    // default model/effort spelled its own long name and truncated
    // unreadably in the real app ("Claude · Claude's default · Provi…").
    // The chip must collapse an unset (nil) model/effort to JUST the
    // agent name -- never spell out a default on the visible chip.
    func testProviderPillCombinedLabelCollapsesToJustTheAgentWhenModelAndEffortAreDefault() {
        XCTAssertEqual(ComposerProviderPill.combinedLabel(agentLabel: "Claude", modelLabel: nil, effortLabel: nil),
                      "Claude")
    }

    func testProviderPillCombinedLabelShowsOnlyTheNonDefaultParts() {
        XCTAssertEqual(ComposerProviderPill.combinedLabel(agentLabel: "Claude", modelLabel: "Opus 5", effortLabel: "High"),
                      "Claude · Opus 5 · High")
        XCTAssertEqual(ComposerProviderPill.combinedLabel(agentLabel: "Codex", modelLabel: nil, effortLabel: "High"),
                      "Codex · High",
                      "a non-default effort must still surface even when the model itself is left at its default")
    }

    // MARK: PrivacyPreflightHeader -- the pill's own short, neutral label
    // (coordinator review round 2, 2026-10-20: hide the chip entirely while
    // unavailable/checking/failed -- enforced by the caller,
    // `privacyHeaderControlVisible` -- so this view only ever needs to
    // render a MEANINGFUL, neutral label; orange is reserved for "blocked".)

    func testPrivacyPillLabelNamesTheActiveModeWhenNotBlocked() {
        XCTAssertEqual(PrivacyPreflightHeader.pillLabel(mode: .incognito, blocked: false), PrivacyMode.incognito.label)
        XCTAssertEqual(PrivacyPreflightHeader.pillLabel(mode: .strict, blocked: false), PrivacyMode.strict.label)
    }

    func testPrivacyPillLabelIsBlockedOnlyWhenBlocked() {
        XCTAssertEqual(PrivacyPreflightHeader.pillLabel(mode: .incognito, blocked: true), "Blocked",
                      "orange/\"Blocked\" is reserved for the one state that needs the user to act")
    }

    func testPrivacyPillShortLabelsNeverTruncateMidWord() {
        // Every real short form must fit the pill's cap (14) WHOLE -- the
        // coordinator's "never a truncated sentence" requirement.
        for (mode, blocked) in [(PrivacyMode.standard, false), (.incognito, false), (.strict, false), (.incognito, true)] {
            let label = PrivacyPreflightHeader.pillLabel(mode: mode, blocked: blocked)
            XCTAssertEqual(ChatPaneView.compactHeaderValue(label, cap: 14), label,
                          "\(label.debugDescription) must fit the pill cap whole, not mid-word-truncate")
        }
    }
}
