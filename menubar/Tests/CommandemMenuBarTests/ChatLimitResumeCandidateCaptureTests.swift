import AppKit
import Darwin
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Opt-in five-component evidence. No app delegate, live chat, provider,
// user events, preference writer, snapshot batch or owner window is started.
@MainActor
final class ChatLimitResumeCandidateCaptureTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ proposed: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -20000, y: -20000), size: proposed.size)
        }
    }

    private struct Admission {
        let images: URL

        init() throws {
            let environment = ProcessInfo.processInfo.environment
            guard let rawRoot = environment["COMMANDEM_LIMIT_RESUME_CAPTURE_ROOT"],
                  let rawImages = environment["COMMANDEM_LIMIT_RESUME_CAPTURE_DIR"] else {
                throw XCTSkip("opt-in four synthetic limit-resume captures")
            }
            func invalid(_ detail: String) -> NSError {
                NSError(domain: "INVALID_LIMIT_RESUME_CAPTURE", code: 1,
                        userInfo: [NSLocalizedDescriptionKey: detail])
            }
            func checked(_ path: String, kind: FileAttributeType, mode: UInt16) throws -> URL {
                guard path.hasPrefix("/") else { throw invalid("relative private path") }
                let url = URL(fileURLWithPath: path).standardizedFileURL
                guard url.path == url.resolvingSymlinksInPath().path else {
                    throw invalid("private path contains a symlink")
                }
                let attributes = try FileManager.default.attributesOfItem(atPath: url.path)
                guard attributes[.type] as? FileAttributeType == kind,
                      (attributes[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
                      ((attributes[.posixPermissions] as? NSNumber)?.uint16Value ?? 0) == mode else {
                    throw invalid("private path owner/type/mode mismatch")
                }
                return url
            }
            let root = try checked(rawRoot, kind: .typeDirectory, mode: 0o700)
            let home = try checked(root.appendingPathComponent("home").path,
                                   kind: .typeDirectory, mode: 0o700)
            let state = try checked(root.appendingPathComponent("state").path,
                                    kind: .typeDirectory, mode: 0o700)
            let support = try checked(root.appendingPathComponent("support").path,
                                      kind: .typeDirectory, mode: 0o700)
            images = try checked(rawImages, kind: .typeDirectory, mode: 0o700)
            guard images.path == root.appendingPathComponent("images").path,
                  environment["HOME"] == home.path,
                  environment["CFFIXED_USER_HOME"] == home.path,
                  URL(fileURLWithPath: NSHomeDirectory()).resolvingSymlinksInPath().path == home.path,
                  environment["COMMANDEM_HOME"] == state.path,
                  environment["POLARIS_HOME"] == state.path,
                  environment["COMMANDEM_SUPPORT_DIR"] == support.path else {
                throw invalid("private process roots were not delivered")
            }
            let marker = try checked(root.appendingPathComponent("LIMIT_RESUME_CAPTURE_ADMISSION").path,
                                     kind: .typeRegular, mode: 0o600)
            guard try String(contentsOf: marker, encoding: .utf8) == "synthetic-limit-resume-captures-only\n" else {
                throw invalid("private capture marker mismatch")
            }
            guard try FileManager.default.contentsOfDirectory(atPath: images.path).isEmpty else {
                throw invalid("capture directory must be empty; never overwrite earlier evidence")
            }
        }
    }

    private func writePrivate(_ data: Data, to destination: URL) throws {
        try data.write(to: destination, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
    }

    // Same small NSHostingView bitmap instrument as SettingsAutosaveCaptureTests;
    // constrained offscreen geometry follows SpeechVoiceCatalogRenderTests.
    private func capture<V: View>(_ view: V, name: String, into images: URL,
                                  size: NSSize) throws -> Data {
        _ = NSApplication.shared
        let content = AnyView(ZStack { Color.white; view.padding(20) }
            .frame(width: size.width, height: size.height)
            .preferredColorScheme(.light)
            .environment(\.locale, Locale(identifier: "en_US_POSIX"))
            .environment(\.timeZone, TimeZone(secondsFromGMT: 0)!))
        let host = NSHostingView(rootView: content)
        host.frame = NSRect(origin: .zero, size: size)
        let window = OffscreenWindow(contentRect:
            NSRect(x: -20000, y: -20000, width: size.width, height: size.height),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.isOpaque = true
        window.contentView = host
        // An offscreen backing surface only. Never key/main/front/activate.
        window.setIsVisible(true)
        defer { window.contentView = nil; window.orderOut(nil); window.close() }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.35))
        host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        try validateBitmap(bitmap)
        let data = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        try writePrivate(data, to: images.appendingPathComponent(name + ".png"))
        return data
    }

    private func validateBitmap(_ bitmap: NSBitmapImageRep) throws {
        guard bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0 else {
            throw NSError(domain: "INVALID_CAPTURE", code: 1)
        }
        // A blank white/transparent surface must fail, even if PNG encoding works.
        var low = CGFloat(1), high = CGFloat(0), opaqueSamples = 0
        for y in stride(from: 0, to: bitmap.pixelsHigh, by: max(1, bitmap.pixelsHigh / 100)) {
            for x in stride(from: 0, to: bitmap.pixelsWide, by: max(1, bitmap.pixelsWide / 180)) {
                guard let color = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { continue }
                if color.alphaComponent > 0.95 { opaqueSamples += 1 }
                let luma = (color.redComponent + color.greenComponent + color.blueComponent) / 3
                low = min(low, luma); high = max(high, luma)
            }
        }
        guard opaqueSamples > 100, high - low > 0.15 else {
            throw NSError(domain: "INVALID_CAPTURE", code: 2)
        }
    }

    private func captureSettings(enabled: Bool?, name: String, into images: URL) throws -> Data {
        let suite = "commandem.limit-resume-capture." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        defaults.removePersistentDomain(forName: suite)
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        if let enabled { defaults.set(enabled, forKey: ChatLimitResumePrefs.defaultKey) }
        XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, enabled)
        // Actual shipped Settings view. Construction/appear hydrate memory only;
        // no edit is delivered, and pristine onDisappear.flush has no writer work.
        return try capture(ChatLimitResumeSettings(commandemPath: nil).defaultAppStorage(defaults),
                           name: name, into: images, size: NSSize(width: 720, height: 220))
    }

    private enum DisclosureCaptureFailure: Error { case stage, unexpectedAction }

    private func captureActualStageFailureHold(into images: URL) async throws -> Data {
        let suite = "commandem.limit-resume-hold-capture." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        defaults.removePersistentDomain(forName: suite)
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        // The issue comes from the treated production controller, not a pasted
        // expected-looking message. All client replies are immediate and fake.
        let instant = Date(timeIntervalSince1970: 1_793_228_400)
        let reset = instant.addingTimeInterval(3600)
        let formatter = ISO8601DateFormatter()
        let spec = ChatLimitResumeSpec(project: "Fixture", preferenceKey: "Fixture\u{1}tab:capture",
            binding: .init(episode: "synthetic-failed-stage", ownerAddress: "synthetic-tab",
                           sessionID: "synthetic-session", agent: "claude", account: "default",
                           rejectedAt: formatter.string(from: instant), resetAt: formatter.string(from: reset)))
        let client = ChatLimitResumeClient(perform: { request in
            switch request.action {
            case .stage: throw DisclosureCaptureFailure.stage
            case .cancel:
                return ChatLimitResumeReply(schemaVersion: 1,
                    result: .init(id: request.id, name: nil, ready: false,
                                  reason: "synthetic cancellation acknowledgement", outcome: "cancelled", expiresAt: nil))
            case .check, .release: throw DisclosureCaptureFailure.unexpectedAction
            }
        })
        let controller = ChatLimitResumeController(client: client, enabled: { _ in true }, restart: { _, _ in
            XCTFail("INVALID_CAPTURE: failed synthetic stage must not restart")
            return false
        })
        await controller.stage(spec, now: instant)
        XCTAssertNil(controller.pending, "synthetic cancellation must finish before the hold capture")
        let issue = try XCTUnwrap(controller.schedulingIssue,
                                 "LIMIT_STAGE_FAILURE_HIDDEN: capture requires actual treated disclosure")
        XCTAssertFalse(issue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        let hold = CommandemChat.QuotaHold(kind: .limit, reason: "Synthetic provider limit",
            resetsAt: reset, hits: 1, startedAt: instant, sendAtReset: false, midTurn: true)
        // Actual root-owned banner detail seam, rendered as one composite row.
        return try capture(ChatQuotaHoldBanner(hold: hold, heldCount: 0, currentAgent: "claude",
            window: "five_hour", now: instant, combineCount: nil, resumeDetail: issue,
            onSendAtReset: { _ in }, onCombine: {}, onSendNow: {}, onSwitchAgent: { _ in }, onDismiss: {})
            .defaultAppStorage(defaults), name: "limit-resume-hold-stage-failed", into: images,
            size: NSSize(width: 720, height: 220))
    }

    func testCaptureFiveSyntheticLimitResumeCandidates() async throws {
        let admission = try Admission() // Must precede any AppKit/defaults work.
        // Known-bad control runs through the same validation as every real PNG.
        let blank = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil,
            pixelsWide: 32, pixelsHigh: 32, bitsPerSample: 8, samplesPerPixel: 4,
            hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0))
        let blankBytes = try XCTUnwrap(blank.bitmapData)
        blankBytes.initialize(repeating: 0, count: blank.bytesPerRow * blank.pixelsHigh)
        XCTAssertThrowsError(try validateBitmap(blank)) {
            XCTAssertEqual(($0 as NSError).domain, "INVALID_CAPTURE")
        }
        let reset = Date(timeIntervalSince1970: 1_793_232_000)
        let pending = ChatLimitResumeController.Pending(
            episode: "synthetic-pending", recordID: "synthetic-record", agent: "claude",
            resetAt: reset, phase: .pending,
            detail: "This reply is paused. After the reset, fresh usage must confirm that allowance is available.")
        let failed = ChatLimitResumeController.Pending(
            episode: "synthetic-cancel-failed", recordID: "synthetic-record", agent: "claude",
            resetAt: reset, phase: .cancelFailed,
            detail: "Could not confirm cancellation. The reply stays paused; retry cancellation before leaving this tab.")
        let cardSize = NSSize(width: 720, height: 180)
        let pendingData = try capture(ChatLimitResumeCard(pending: pending, onCancel: {}, onDisableForTab: {}),
                                      name: "limit-resume-card-pending", into: admission.images, size: cardSize)
        let failedData = try capture(ChatLimitResumeCard(pending: failed, onCancel: {}, onDisableForTab: {}),
                                     name: "limit-resume-card-cancel-failed", into: admission.images, size: cardSize)
        let onData = try captureSettings(enabled: nil, name: "limit-resume-settings-default-on", into: admission.images)
        let offData = try captureSettings(enabled: false, name: "limit-resume-settings-off", into: admission.images)
        XCTAssertNotEqual(pendingData, failedData, "INVALID_CAPTURE: card state was not delivered")
        XCTAssertNotEqual(onData, offData, "INVALID_CAPTURE: default-on/off control did not discriminate")
        let holdData = try await captureActualStageFailureHold(into: admission.images)
        let expected = ["limit-resume-card-pending.png", "limit-resume-card-cancel-failed.png",
                        "limit-resume-settings-default-on.png", "limit-resume-settings-off.png",
                        "limit-resume-hold-stage-failed.png"]
        XCTAssertEqual(Set(try FileManager.default.contentsOfDirectory(atPath: admission.images.path)), Set(expected))
        let manifest: [String: Any] = [
            "kind": "synthetic-components-only", "privateAdmission": true,
            "blankControlRejected": true,
            "files": expected, "cardPoints": [720, 180], "settingsPoints": [720, 220], "holdPoints": [720, 220],
            "settingsInput": ["default-on": "key absent; effective true", "off": "explicit false"],
            "cardBytes": [pendingData.count, failedData.count], "settingsBytes": [onData.count, offData.count],
            "holdStageFailureBytes": holdData.count, "holdDetailFromActualSyntheticStageFailure": true,
            "requiresHumanVisualReview": true, "liveRecoveryEvidence": false]
        try writePrivate(JSONSerialization.data(withJSONObject: manifest, options: [.prettyPrinted, .sortedKeys]),
                         to: admission.images.appendingPathComponent("CAPTURE_MANIFEST.json"))
    }
}
