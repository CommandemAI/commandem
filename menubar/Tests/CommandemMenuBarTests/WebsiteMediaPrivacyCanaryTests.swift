import AppKit
import SwiftUI
import Vision
import XCTest
@testable import CommandemMenuBar

// Mission 697 (m-914cd4b5), task t-d61afc5c: a standing, reusable CALIBRATED
// SENTINEL self-check for the website/marketing screenshot pipeline.
//
// Recovered from an abandoned workbench (agent/codex-experience-integration)
// that built its OWN small two-card "Table" fixture + an OCR privacy-canary
// check. That fixture duplicated what main already ships: `renderWebsiteShowcaseSamples`
// already captures "23-plan-current" in Table mode (the default
// `commandem.plan.view`) from the real `Snapshot.websiteShowcaseFixture()`
// (Mission m-4af0507b). So this file does NOT reintroduce a second fixture --
// it ports only the genuinely new piece: an automated OCR pass over the
// ACTUAL rendered pixels of that real fixture, checking the recognized text
// against two exact, fixed sentinel strings, with a discriminating control
// (per "Validate discrimination, not plumbing" / CLAUDE.md's "Validate an
// experiment on a sample before the full run": a check that can only ever
// pass validates nothing, so a synthetic canary is injected and must be
// CAUGHT before the healthy case is trusted to pass for the right reason).
//
// SCOPE, NARROWED after Codex source review (codex-agy-approval-fixes-20261028,
// finding "privacy_claim_exceeds_detector"): this is NOT a general secret/PII
// scanner. `validateObservedStrings` only recognizes the two fixed sentinels
// below (`privacyCanary`, `ownerPathCanary`) via a per-observation substring
// match on normalized OCR output. A real credential, a different owner path,
// or any other privacy-sensitive-shaped string that does not contain one of
// these two exact sentinels passes undetected. The bounded test-only OCR path
// can add a joined candidate from ONE crop when its observations together
// contain a fixed sentinel; it never joins full-frame observations or text
// across crops/images. Other splits can still escape. Calibrated
// ONLY for this one fixture (websiteShowcaseFixture), this one view
// (RoadmapBoardView, Table mode), and the light theme at 1160x730 -- it is
// not a proof that no privacy-sensitive text of any shape can ever reach a
// published image, only that these two named sentinels, rendered as this
// fixture renders them, are caught. Every existing one-off "Vision readback"
// review described in docs/website-media-status.md was a manual, per-capture
// spot check; this is the repeatable regression test that formalizes THAT
// SAME narrow scope, not a broader guarantee. Writes nothing to disk and
// spawns no subprocess (previewCards/previewTasks/previewGateEntries bypass
// RoadmapBoardView's real `refresh()`, same as the shipped
// renderWebsiteShowcaseSamples path), so it carries none of the real-artifact
// isolation requirements WebsiteShowcaseFixtureTests's disk-writing cases do.
@MainActor
final class WebsiteMediaPrivacyCanaryTests: XCTestCase {
    /// A string that must never survive into a published website asset.
    /// Deliberately NOT the real owner's username/home directory -- a fixed,
    /// recognizable marker is enough to prove the OCR path can see it, and
    /// never risks a real credential/path appearing in a test log on failure.
    private let privacyCanary = "WEBSITE_SYNTHETIC_PRIVACY_CANARY_DO_NOT_PUBLISH"
    private let ownerPathCanary = "/Users/owner-private/"

    // Isolation note (Codex source review, codex-agy-approval-fixes-20261028,
    // finding "unrestored_global_project_names"): mounting the real
    // websiteShowcaseFixture() drives CommandemModel.projects.didSet, which
    // unconditionally overwrites the process-wide TranscriptDoc.knownProjectNames
    // with the fixture's 30 synthetic names (CommandemModel.swift). The
    // existing showcase wrappers (WebsiteShowcaseFixtureTests.withPrivatePreferences,
    // Snapshot.renderWebsiteShowcaseSamples) already save and restore that
    // exact global; this helper previously did not, so a run of this test
    // class could leak fictional project names into a later test's linkifier
    // identity state in the same process. Fixed by saving/restoring it
    // alongside TestPrefsOverride, in the same defer.
    private func withPrivatePreferences(_ body: (UserDefaults) async throws -> Void) async throws {
        let suiteName = "website-media-privacy-canary-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName))
        let prior = TestPrefsOverride.active
        let priorProjectNames = TranscriptDoc.knownProjectNames
        TestPrefsOverride.active = defaults
        defer {
            TranscriptDoc.knownProjectNames = priorProjectNames
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suiteName)
        }
        try await body(defaults)
    }

    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private func normalized(_ text: String) -> String {
        String(text.uppercased().filter { $0.isLetter || $0.isNumber })
    }

    private enum PrivacyRefusal: Error { case canary(String) }

    /// The actual detector: never `XCTAssert`-only logic in isolation --
    /// the OCR tests below feed it REAL recognized pixel strings. Matches
    /// ONLY these two exact sentinels (substring, case/punctuation-stripped,
    /// per OCR observation) -- see the file header's narrowed scope note.
    private func validateObservedStrings(_ observed: [String]) throws {
        for candidate in [privacyCanary, ownerPathCanary] {
            if observed.contains(where: { normalized($0).contains(normalized(candidate)) }) {
                throw PrivacyRefusal.canary(candidate)
            }
        }
    }

    // RED-first logic control: a check that can only ever pass is not known
    // to work (CLAUDE.md "Validate an experiment on a sample before the full
    // run"). Cheap, no rendering -- proves the matcher itself discriminates
    // before the slower actual-pixel tests below lean on it.
    func testDetectorDiscriminatesBeforeAnyRenderingIsTrusted() {
        XCTAssertNoThrow(try validateObservedStrings(["Review a synthetic release checklist", "Now", "Next"]))
        XCTAssertThrowsError(try validateObservedStrings(["prefix " + privacyCanary + " suffix"]))
        XCTAssertThrowsError(try validateObservedStrings([ownerPathCanary + "secret.toml"]))
        // Case/punctuation must not defeat the match.
        XCTAssertThrowsError(try validateObservedStrings(["website_synthetic_privacy_canary_do-not-publish"]))
    }

    private func renderedBitmap(_ host: NSView, width: Int, height: Int) throws -> NSBitmapImageRep {
        let rep = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: width,
            pixelsHigh: height, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true,
            isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
        rep.size = NSSize(width: width, height: height)
        host.cacheDisplay(in: host.bounds, to: rep)
        return rep
    }

    // Only this calibrated test path changes. Full-frame per-observation OCR
    // runs first; the fixed coordinate-free wide grid is bounded at nine crops.
    // New per-image limits include raw duplicates from every attempted region.
    private enum OCRGuardFailure: Error, Equatable {
        case unsupportedDimensions, observationLimit, characterLimit, cropUnavailable, recognitionUnavailable
    }

    private func guardedRegions(width: Int, height: Int) throws -> [CGRect] {
        guard width == 1160 && height == 730 else { throw OCRGuardFailure.unsupportedDimensions }
        var regions = [CGRect(x: 0, y: 0, width: 1160, height: 730)]
        for y in [0, 112, 218] {
            for x in [0, 368, 392] {
                regions.append(CGRect(x: Double(x), y: Double(y), width: 768, height: 512))
            }
        }
        guard regions.count == 10 else { throw OCRGuardFailure.unsupportedDimensions }
        return regions
    }

    private func guardedPixelStrings(width: Int, height: Int,
                                     recognizeRegion: (CGRect) throws -> [String]) throws -> [String] {
        let regions = try guardedRegions(width: width, height: height)
        let sentinels = [normalized(privacyCanary), normalized(ownerPathCanary)]
        var rawObservationCount = 0, normalizedCharacterCount = 0
        var candidates: [String] = []
        for (index, region) in regions.enumerated() {
            let observed = try recognizeRegion(region)
            guard observed.count <= 4096 - rawObservationCount else { throw OCRGuardFailure.observationLimit }
            var normalizedRegion: [String] = []
            // Validate the WHOLE raw batch before any positive/early return.
            for text in observed {
                let text = normalized(text)
                guard text.count <= 1_000_000 - normalizedCharacterCount else { throw OCRGuardFailure.characterLimit }
                normalizedCharacterCount += text.count
                normalizedRegion.append(text)
            }
            rawObservationCount += observed.count
            candidates.append(contentsOf: observed)
            if normalizedRegion.contains(where: { candidate in sentinels.contains(where: candidate.contains) }) {
                return candidates
            }
            // No full-frame join and no cross-crop/frame concatenation. A
            // synthetic joined candidate is needed only for this one tile's
            // positive, so the original per-candidate assertions stay intact.
            if index > 0 {
                let joined = normalizedRegion.joined()
                if sentinels.contains(where: joined.contains) {
                    candidates.append(joined)
                    return candidates
                }
            }
        }
        return candidates
    }

    private func pixelStrings(_ rep: NSBitmapImageRep) throws -> [String] {
        let image = try XCTUnwrap(rep.cgImage)
        let fullFrame = CGRect(x: 0, y: 0, width: Double(rep.pixelsWide), height: Double(rep.pixelsHigh))
        return try guardedPixelStrings(width: rep.pixelsWide, height: rep.pixelsHigh) { region in
            if region == fullFrame { return try recognizeImageStrings(image) }
            guard let crop = image.cropping(to: region),
                  crop.width == Int(region.width), crop.height == Int(region.height)
                else { throw OCRGuardFailure.cropUnavailable }
            return try recognizeImageStrings(crop)
        }
    }

    private func recognizeImageStrings(_ image: CGImage) throws -> [String] {
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = .accurate
        request.recognitionLanguages = ["en-US"]
        request.usesLanguageCorrection = true
        let handler = VNImageRequestHandler(cgImage: image, options: [:])
        try handler.perform([request])
        return (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }
    }

    /// Mounts the REAL public-media fixture (Snapshot.websiteShowcaseFixture,
    /// the same one renderWebsiteShowcaseSamples captures as "23-plan-current")
    /// off-screen, with an optional canary overlaid on top of it, and runs
    /// actual Vision OCR over the actual rendered pixels. No file is written;
    /// this is a self-check, not a capture.
    private func renderPlanTableStrings(defaults: UserDefaults, injectCanary: Bool) async throws -> [String] {
        let fixture = Snapshot.websiteShowcaseFixture()
        let root = AnyView(
            RoadmapBoardView(model: fixture.model, previewCards: fixture.cards,
                             previewCapacity: [], previewTasks: fixture.tasks, previewGateEntries: [:])
                .overlay(alignment: .topLeading) {
                    if injectCanary {
                        Text(privacyCanary).font(.system(size: 13, design: .monospaced))
                            .foregroundColor(.black).padding(6).background(Color.white)
                    }
                }
                .defaultAppStorage(defaults)
                .preferredColorScheme(.light)
                .frame(width: 1160, height: 730)
                .background(Color(nsColor: .windowBackgroundColor))
        )
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(x: 0, y: 0, width: 1160, height: 730)
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 1160, height: 730),
                                     styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.initialFirstResponder = nil
        window.setIsVisible(true)
        defer { window.contentView = nil; window.close() }
        window.makeFirstResponder(nil)
        try await Task.sleep(nanoseconds: 800_000_000)
        host.layoutSubtreeIfNeeded()
        let observed = try pixelStrings(try renderedBitmap(host, width: 1160, height: 730))
        window.contentView = nil
        window.close()
        try require(!window.isVisible, "owned privacy-control window must close")
        return observed
    }


    func testGuardFullFrameFixedSentinelsUseOneRecognition() throws {
        for sentinel in [privacyCanary, ownerPathCanary] {
            var calls = 0
            let observed = try guardedPixelStrings(width: 1160, height: 730) { _ in
                calls += 1
                return [sentinel]
            }
            XCTAssertEqual(calls, 1)
            XCTAssertThrowsError(try validateObservedStrings(observed))
        }
    }

    func testGuardDoesNotJoinFullFrameObservations() throws {
        let halves = [String(privacyCanary.prefix(20)), String(privacyCanary.dropFirst(20))]
        var calls = 0
        let observed = try guardedPixelStrings(width: 1160, height: 730) { _ in
            calls += 1
            return calls == 1 ? halves : []
        }
        XCTAssertEqual(calls, 10)
        XCTAssertNoThrow(try validateObservedStrings(observed))
    }

    func testGuardStopsAfterFirstTileHit() throws {
        var calls = 0
        let observed = try guardedPixelStrings(width: 1160, height: 730) { region in
            calls += 1
            if calls == 1 { return [] }
            XCTAssertEqual(calls, 2)
            XCTAssertEqual(region, CGRect(x: 0, y: 0, width: 768, height: 512))
            return [self.privacyCanary]
        }
        XCTAssertEqual(calls, 2)
        XCTAssertThrowsError(try validateObservedStrings(observed))
    }

    func testGuardStopsAfterLastTileWithinTenRecognitions() throws {
        var calls = 0
        let observed = try guardedPixelStrings(width: 1160, height: 730) { region in
            calls += 1
            if calls < 10 { return [] }
            XCTAssertEqual(region, CGRect(x: 392, y: 218, width: 768, height: 512))
            return [self.privacyCanary]
        }
        XCTAssertEqual(calls, 10)
        XCTAssertThrowsError(try validateObservedStrings(observed))
    }

    func testGuardJoinedWithinTileIsDetected() throws {
        let halves = [String(privacyCanary.prefix(20)), String(privacyCanary.dropFirst(20))]
        var calls = 0
        let observed = try guardedPixelStrings(width: 1160, height: 730) { _ in
            calls += 1
            return calls == 1 ? [] : halves
        }
        XCTAssertEqual(calls, 2)
        XCTAssertEqual(observed.count, 3) // two raw strings plus one bounded positive candidate
        XCTAssertThrowsError(try validateObservedStrings(observed))
    }

    func testGuardHealthyImageUsesExactlyTenRecognitions() throws {
        var expected = [CGRect(x: 0, y: 0, width: 1160, height: 730)]
        for y in [0, 112, 218] {
            for x in [0, 368, 392] { expected.append(CGRect(x: Double(x), y: Double(y), width: 768, height: 512)) }
        }
        var regions: [CGRect] = []
        let observed = try guardedPixelStrings(width: 1160, height: 730) { region in
            regions.append(region)
            return ["Cedar synthetic release checklist"]
        }
        XCTAssertEqual(regions, expected)
        XCTAssertEqual(observed.count, 10)
        XCTAssertNoThrow(try validateObservedStrings(observed))
    }

    func testGuardNeverJoinsAcrossRegions() throws {
        let halves = [String(privacyCanary.prefix(20)), String(privacyCanary.dropFirst(20))]
        for offset in [0, 1] { // full-frame→tile and tile→tile
            var calls = 0
            let observed = try guardedPixelStrings(width: 1160, height: 730) { _ in
                defer { calls += 1 }
                if calls == offset { return [halves[0]] }
                if calls == offset + 1 { return [halves[1]] }
                return []
            }
            XCTAssertEqual(calls, 10)
            XCTAssertNoThrow(try validateObservedStrings(observed))
        }
    }

    func testGuardNeverJoinsAcrossImages() throws {
        for half in [String(privacyCanary.prefix(20)), String(privacyCanary.dropFirst(20))] {
            var calls = 0
            let observed = try guardedPixelStrings(width: 1160, height: 730) { _ in
                calls += 1
                return calls == 2 ? [half] : []
            }
            XCTAssertEqual(calls, 10)
            XCTAssertNoThrow(try validateObservedStrings(observed))
        }
    }

    func testGuardRefusesRecognitionAndCropErrors() {
        for (failure, failAt) in [(OCRGuardFailure.recognitionUnavailable, 1), (.recognitionUnavailable, 6), (.cropUnavailable, 2)] {
            var calls = 0
            XCTAssertThrowsError(try guardedPixelStrings(width: 1160, height: 730) { _ in
                calls += 1
                if calls == failAt { throw failure }
                return ["Cedar"]
            }) { XCTAssertEqual($0 as? OCRGuardFailure, failure) }
            XCTAssertEqual(calls, failAt)
        }
    }

    func testGuardRefusesUnsupportedDimensionsBeforeRecognition() {
        for (width, height) in [(1161, 730), (1160, 731), (1159, 730), (0, 0)] {
            var calls = 0
            XCTAssertThrowsError(try guardedPixelStrings(width: width, height: height) { _ in
                calls += 1
                return [self.privacyCanary]
            }) { XCTAssertEqual($0 as? OCRGuardFailure, .unsupportedDimensions) }
            XCTAssertEqual(calls, 0)
        }
    }

    func testGuardRefusesObservationAndCharacterCaps() {
        var calls = 0
        var accepted: [String] = []
        // Inclusive healthy boundaries must not be refused off by one.
        XCTAssertNoThrow(accepted = try guardedPixelStrings(width: 1160, height: 730) { _ in
            calls += 1
            return calls == 1 ? [String](repeating: "", count: 4096) : []
        })
        XCTAssertEqual(calls, 10)
        XCTAssertEqual(accepted.count, 4096)
        calls = 0
        accepted = []
        XCTAssertNoThrow(accepted = try guardedPixelStrings(width: 1160, height: 730) { _ in
            calls += 1
            return calls == 1 ? [String(repeating: "A", count: 1_000_000)] : []
        })
        XCTAssertEqual(calls, 10)
        XCTAssertEqual(accepted.count, 1)
        XCTAssertEqual(accepted.first?.count, 1_000_000)
        calls = 0
        XCTAssertThrowsError(try guardedPixelStrings(width: 1160, height: 730) { _ in
            calls += 1
            return [self.privacyCanary] + [String](repeating: "", count: 4096)
        }) { XCTAssertEqual($0 as? OCRGuardFailure, .observationLimit) }
        XCTAssertEqual(calls, 1)
        calls = 0
        XCTAssertThrowsError(try guardedPixelStrings(width: 1160, height: 730) { _ in
            calls += 1
            return [String](repeating: "", count: calls == 1 ? 3000 : 2000)
        }) { XCTAssertEqual($0 as? OCRGuardFailure, .observationLimit) }
        XCTAssertEqual(calls, 2)
        calls = 0
        XCTAssertThrowsError(try guardedPixelStrings(width: 1160, height: 730) { _ in
            calls += 1
            return [self.privacyCanary, String(repeating: "A", count: 1_000_000)]
        }) { XCTAssertEqual($0 as? OCRGuardFailure, .characterLimit) }
        XCTAssertEqual(calls, 1)
        calls = 0
        XCTAssertThrowsError(try guardedPixelStrings(width: 1160, height: 730) { _ in
            calls += 1
            return [String(repeating: "A", count: 600_000)]
        }) { XCTAssertEqual($0 as? OCRGuardFailure, .characterLimit) }
        XCTAssertEqual(calls, 2)
    }

    func testPlainMarkerUsesActualGuardedPixelPath() async throws {
        if ProcessInfo.processInfo.environment["COMMANDEM_IN_VM"] == "1" {
            try await OCRWarmupFixture.prepare()
        }
        try await withPrivatePreferences { defaults in
            let root = AnyView(
                Color.white.overlay(alignment: .topLeading) {
                    Text(privacyCanary).font(.system(size: 13, design: .monospaced))
                        .foregroundColor(.black).padding(6).background(Color.white)
                }
                .defaultAppStorage(defaults)
                .preferredColorScheme(.light)
                .frame(width: 1160, height: 730)
                .background(Color(nsColor: .windowBackgroundColor))
            )
            let host = NSHostingView(rootView: root)
            host.frame = NSRect(x: 0, y: 0, width: 1160, height: 730)
            let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 1160, height: 730),
                                         styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.initialFirstResponder = nil
            window.setIsVisible(true)
            defer { window.contentView = nil; window.close() }
            window.makeFirstResponder(nil)
            try await Task.sleep(nanoseconds: 800_000_000)
            host.layoutSubtreeIfNeeded()
            let observed = try pixelStrings(try renderedBitmap(host, width: 1160, height: 730))
            window.contentView = nil
            window.close()
            try require(!window.isVisible, "owned privacy-control window must close")
            try require(observed.contains { normalized($0).contains(normalized(privacyCanary)) },
                        "the plain marker must reach the actual guarded pixel/OCR path")
            XCTAssertThrowsError(try validateObservedStrings(observed))
        }
    }

    private func require(_ condition: Bool, _ reason: String, file: StaticString = #filePath, line: UInt = #line) throws {
        XCTAssertTrue(condition, reason, file: file, line: line)
        guard condition else { throw NSError(domain: "website-media-privacy-canary-invalid", code: 1,
            userInfo: [NSLocalizedDescriptionKey: reason]) }
    }

    /// Discrimination control: an injected canary over the SAME real fixture
    /// must be CAUGHT. If this failed, a pass on the healthy case below would
    /// prove nothing (the "gate never seen red" trap).
    func testInjectedCanaryOverRealFixtureIsCaught() async throws {
        if ProcessInfo.processInfo.environment["COMMANDEM_IN_VM"] == "1" {
            try await OCRWarmupFixture.prepare()
        }
        try await withPrivatePreferences { defaults in
            let observed = try await renderPlanTableStrings(defaults: defaults, injectCanary: true)
            try require(observed.contains { normalized($0).contains(normalized(privacyCanary)) },
                        "the bad treatment must reach the actual rendered pixel/OCR path")
            XCTAssertThrowsError(try validateObservedStrings(observed))
        }
    }

    /// The healthy case: the real public-media fixture, un-tampered. Must
    /// render actual synthetic content (proving the view genuinely mounted,
    /// not an empty/blank pane) and must never surface either of the two
    /// exact fixed sentinels this detector recognizes -- not a guarantee
    /// against every privacy-sensitive-shaped string (see file header).
    func testRealFixtureNeverLeaksAPrivacyCanary() async throws {
        if ProcessInfo.processInfo.environment["COMMANDEM_IN_VM"] == "1" {
            try await OCRWarmupFixture.prepare()
        }
        try await withPrivatePreferences { defaults in
            let observed = try await renderPlanTableStrings(defaults: defaults, injectCanary: false)
            try require(observed.contains { normalized($0).contains(normalized("Review request validation")) }
                || observed.contains { normalized($0).contains(normalized("Cedar")) },
                "the healthy treatment must reach the actual real fixture content, not a blank pane")
            XCTAssertNoThrow(try validateObservedStrings(observed))
        }
    }
}
