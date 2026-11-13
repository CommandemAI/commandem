import AppKit
import CryptoKit
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Section-only pixels. Expected text remains a required personal image-review
/// criterion; hashes/nonempty bitmaps never stand in for observed labels.
@MainActor
final class SpeechVoiceCatalogPixelTests: XCTestCase {
    private static let outputEnvironment = "COMMANDEM_AUDIO_PIXEL_OUTPUT"
    private static let substantivePixelFloor = 300

    private final class ProviderProbe: @unchecked Sendable {
        private let lock = NSLock()
        private var count = 0

        func call() -> [SpeechVoiceValue] {
            lock.lock()
            count += 1
            lock.unlock()
            return []
        }

        var calls: Int {
            lock.lock()
            defer { lock.unlock() }
            return count
        }
    }

    private final class UnshownWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ proposed: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: proposed.size)
        }
    }

    private struct Preferences: Codable, Equatable {
        let voiceID: String
        let rate: Double
        let volume: Double
        let autoRead: Bool

        init(voiceID: String) {
            self.voiceID = voiceID
            rate = 0.42
            volume = 0.61
            autoRead = false
        }

        init(reading defaults: UserDefaults) {
            voiceID = defaults.string(forKey: SpeechPlaybackPrefs.voiceKey) ?? ""
            rate = defaults.double(forKey: SpeechPlaybackPrefs.rateKey)
            volume = defaults.double(forKey: SpeechPlaybackPrefs.volumeKey)
            autoRead = defaults.bool(forKey: SpeechPlaybackPrefs.autoReadKey)
        }

        func store(in defaults: UserDefaults) {
            defaults.set(voiceID, forKey: SpeechPlaybackPrefs.voiceKey)
            defaults.set(rate, forKey: SpeechPlaybackPrefs.rateKey)
            defaults.set(volume, forKey: SpeechPlaybackPrefs.volumeKey)
            defaults.set(autoRead, forKey: SpeechPlaybackPrefs.autoReadKey)
        }
    }

    private struct Fixture {
        let name: String
        let state: SpeechVoiceCatalogState
        let stateDescription: String
        let savedID: String
        let expectedStatus: String
        let expectedSelectedLabel: String
        let height: CGFloat
    }

    private struct Raster {
        let png: Data
        let pixelsWide: Int
        let pixelsHigh: Int
        let changedPixels: Int
        let visiblePixelSHA256: String
    }

    private struct EmptyControl: Codable {
        let logicalWidth: Int
        let logicalHeight: Int
        let changedPixels: Int
        let visiblePixelSHA256: String
    }

    private struct ImageRecord: Codable {
        let name: String
        let state: String
        let logicalWidth: Int
        let logicalHeight: Int
        let pixelsWide: Int
        let pixelsHigh: Int
        let changedPixels: Int
        let pngSHA256: String
        let visiblePixelSHA256: String
        let expectedStatus: String
        let expectedSelectedLabel: String
        let expectedPendingDisclosure: String?
        let expectedRefreshEnabled: Bool
        let providerCalls: Int
        let preferencesAfter: Preferences
    }

    private struct Manifest: Encodable {
        let schemaVersion = 1
        let renderingScope = "actual_speech_section_only; no Settings/Dictation/Mic"
        let personalLabelReview = "pending; expected labels are criteria, not extracted observations"
        let substantivePixelFloor = 300
        let emptyControls: [EmptyControl]
        let images: [ImageRecord]
    }

    func testArtifactOutputAcceptsPrivateTempAliasesAndRefusesEscapingRoots() throws {
        let name = "commandem-audio-output-check-" + UUID().uuidString
        let base = "/private/var/tmp/" + name
        try FileManager.default.createDirectory(atPath: base, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(atPath: base) }
        let first = try XCTUnwrap(explicitOutputDirectory(raw: base))
        let alias = try XCTUnwrap(explicitOutputDirectory(raw: "/var/tmp/" + name))
        XCTAssertTrue(FileManager.default.fileExists(atPath: first.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: alias.path))
        try FileManager.default.createSymbolicLink(atPath: base + "/escape", withDestinationPath: "/tmp")
        for refused in ["relative-output", "/tmp", "/private/var/tmp/../../tmp",
                        base + "/escape", base + "/missing-root", "/private/var/tmp-sibling/audio-output"] {
            XCTAssertThrowsError(try explicitOutputDirectory(raw: refused))
        }
    }

    func testFiveSyntheticSpeechTruthStatesRasterizeWithoutVoiceProviderCalls() async throws {
        let output = try explicitOutputDirectory(raw: ProcessInfo.processInfo.environment[Self.outputEnvironment])
        let voice = SpeechVoiceValue(identifier: "fixture.catalog.voice",
                                     name: "Fixture voice", language: "en-US")
        let fixtures: [Fixture] = [
            .init(name: "26b-settings-audio", state: .loaded([voice]),
                  stateDescription: "loaded fixture voice", savedID: voice.identifier,
                  expectedStatus: "Voice list loaded.",
                  expectedSelectedLabel: "Fixture voice — en-US", height: 620),
            .init(name: "26b-settings-audio-loading", state: .loading(previous: nil),
                  stateDescription: "loading; previous nil", savedID: "fixture.saved.unchecked",
                  expectedStatus: "Loading voice list. Availability has not been checked.",
                  expectedSelectedLabel: "Saved voice (availability not yet checked)", height: 860),
            .init(name: "26b-settings-audio-verified-empty", state: .loaded([]),
                  stateDescription: "loaded empty", savedID: "",
                  expectedStatus: "The last completed check returned no voices.",
                  expectedSelectedLabel: "System default", height: 860),
            .init(name: "26b-settings-audio-cached-refresh", state: .loading(previous: [voice]),
                  stateDescription: "loading; previous fixture voice", savedID: voice.identifier,
                  expectedStatus: "Refreshing voice list. Showing the last loaded list.",
                  expectedSelectedLabel: "Fixture voice — en-US", height: 860),
            .init(name: "26b-settings-audio-missing-saved-id", state: .loaded([voice]),
                  stateDescription: "loaded; saved ID absent", savedID: "fixture.saved.missing",
                  expectedStatus: "Voice list loaded.",
                  expectedSelectedLabel: "Saved voice (not in last loaded voice list)", height: 860),
        ]
        var emptyControls: [EmptyControl] = []
        for height in [620, 860] {
            let empty = try await rasterize(Color.clear,
                size: CGSize(width: 640, height: CGFloat(height)))
            XCTAssertLessThanOrEqual(empty.changedPixels, Self.substantivePixelFloor,
                "instrument_invalid: empty same-host control was classified as substantive")
            emptyControls.append(.init(logicalWidth: 640, logicalHeight: height,
                changedPixels: empty.changedPixels, visiblePixelSHA256: empty.visiblePixelSHA256))
        }

        var images: [ImageRecord] = []
        for fixture in fixtures {
            let suite = "commandem.audio-pixel-fixture." + UUID().uuidString
            let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            defer { defaults.removePersistentDomain(forName: suite) }
            let expectedPreferences = Preferences(voiceID: fixture.savedID)
            expectedPreferences.store(in: defaults)
            let provider = ProviderProbe()
            let catalog = SpeechVoiceCatalog.readOnlySnapshot(state: fixture.state,
                                                               provider: { provider.call() })
            XCTAssertEqual(catalog.state, fixture.state)
            XCTAssertTrue(catalog.isReadOnly)
            XCTAssertFalse(catalog.isReadPending)
            XCTAssertEqual(provider.calls, 0)

            let content = SpeechPlaybackSettingsSection(catalog: catalog)
                .defaultAppStorage(defaults)
            let raster = try await rasterize(content,
                size: CGSize(width: 640, height: fixture.height))
            if let output {
                try writePrivate(raster.png, to: output.appendingPathComponent(fixture.name + ".png"))
            }
            XCTAssertGreaterThan(raster.changedPixels, Self.substantivePixelFloor,
                "\(fixture.name): empty/uniform output is not section pixel evidence")
            let empty = try XCTUnwrap(emptyControls.first { $0.logicalHeight == Int(fixture.height) })
            XCTAssertNotEqual(raster.visiblePixelSHA256, empty.visiblePixelSHA256,
                "\(fixture.name): actual section matched its empty control")
            XCTAssertEqual(catalog.state, fixture.state, fixture.name)
            XCTAssertTrue(catalog.isReadOnly, fixture.name)
            XCTAssertFalse(catalog.isReadPending, fixture.name)
            XCTAssertEqual(provider.calls, 0, fixture.name)
            let after = Preferences(reading: defaults)
            XCTAssertEqual(after, expectedPreferences, fixture.name)
            images.append(.init(name: fixture.name, state: fixture.stateDescription,
                logicalWidth: 640, logicalHeight: Int(fixture.height),
                pixelsWide: raster.pixelsWide, pixelsHigh: raster.pixelsHigh,
                changedPixels: raster.changedPixels, pngSHA256: Self.hash(raster.png),
                visiblePixelSHA256: raster.visiblePixelSHA256,
                expectedStatus: fixture.expectedStatus,
                expectedSelectedLabel: fixture.expectedSelectedLabel,
                expectedPendingDisclosure: fixture.state.isLoading
                    ? "The macOS voice lookup may remain pending. Refresh is unavailable until it returns." : nil,
                expectedRefreshEnabled: false, providerCalls: provider.calls, preferencesAfter: after))
        }
        XCTAssertEqual(Set(images.map(\.visiblePixelSHA256)).count, fixtures.count,
                       "state-insensitive/repeated output is not five-state pixel evidence")
        if let output {
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            let manifest = Manifest(emptyControls: emptyControls, images: images)
            try writePrivate(encoder.encode(manifest), to: output.appendingPathComponent("manifest.json"))
            print("AUDIO_PIXEL_OUTPUT manifest=\(output.appendingPathComponent("manifest.json").path)")
        }
        print("AUDIO_PIXEL_OBSERVATION images=\(images.count) injected_voice_supplier_calls=\(images.reduce(0) { $0 + $1.providerCalls }) personal_label_review=pending")
    }

    private func rasterize<Content: View>(_ content: Content, size: CGSize) async throws -> Raster {
        _ = NSApplication.shared
        let root = content.padding(20)
            .frame(width: size.width, height: size.height, alignment: .topLeading)
            .background(Color.white)
            .environment(\.colorScheme, .light)
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(origin: .zero, size: size)
        let window = UnshownWindow(contentRect:
            NSRect(x: -10000, y: -10000, width: size.width, height: size.height),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: .aqua)
        window.contentView = host
        window.initialFirstResponder = nil
        defer {
            window.contentView = nil
            window.close()
            XCTAssertNil(window.contentView)
            XCTAssertFalse(window.isVisible)
        }
        XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
        XCTAssertTrue(host.window === window)
        XCTAssertFalse(window.isVisible)
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertFalse(window.isMainWindow)
        host.layoutSubtreeIfNeeded()
        // Yield only for local SwiftUI delivery; no real platform provider is used.
        try await Task.sleep(for: .milliseconds(40))
        host.layoutSubtreeIfNeeded()
        let rep = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds),
                                "instrument_invalid: no bitmap representation")
        host.cacheDisplay(in: host.bounds, to: rep)
        XCTAssertFalse(window.isVisible)
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertFalse(window.isMainWindow)
        let png = try XCTUnwrap(rep.representation(using: .png, properties: [:]),
                               "instrument_invalid: PNG encoding failed")
        XCTAssertFalse(png.isEmpty)
        guard rep.pixelsWide > 0, rep.pixelsHigh > 0,
              rep.bitsPerSample == 8, !rep.isPlanar,
              rep.bitsPerPixel % 8 == 0, rep.bitsPerPixel / 8 >= 3,
              let bytes = rep.bitmapData else {
            throw PixelInstrumentError.unsupportedBitmap
        }
        let stride = rep.bitsPerPixel / 8
        let reference = Array(UnsafeBufferPointer(start: bytes, count: stride))
        var changedPixels = 0
        var visibleBytes = Data()
        visibleBytes.reserveCapacity(rep.pixelsWide * rep.pixelsHigh * stride)
        for y in 0..<rep.pixelsHigh {
            let row = bytes.advanced(by: y * rep.bytesPerRow)
            visibleBytes.append(row, count: rep.pixelsWide * stride)
            for x in 0..<rep.pixelsWide {
                let pixel = row.advanced(by: x * stride)
                if (0..<stride).contains(where: { pixel[$0] != reference[$0] }) {
                    changedPixels += 1
                }
            }
        }
        return .init(png: png, pixelsWide: rep.pixelsWide, pixelsHigh: rep.pixelsHigh,
                     changedPixels: changedPixels, visiblePixelSHA256: Self.hash(visibleBytes))
    }

    private func explicitOutputDirectory(raw: String?) throws -> URL? {
        guard let raw else { return nil }
        // Resolve only a caller-prepared existing root. Foundation can leave
        // nonexistent suffixes unresolved, including an escaping symlink parent.
        var isDirectory: ObjCBool = false
        guard raw.hasPrefix("/"),
              FileManager.default.fileExists(atPath: raw, isDirectory: &isDirectory),
              isDirectory.boolValue else { throw PixelInstrumentError.outputRootMustBeExistingDirectory }
        let base = URL(fileURLWithPath: raw).standardizedFileURL.resolvingSymlinksInPath()
        // Foundation may canonicalize /private/var to /var. Canonicalize both
        // sides; a valid alias must not bypass or accidentally fail containment.
        let root = URL(fileURLWithPath: "/private/var/tmp", isDirectory: true)
            .standardizedFileURL.resolvingSymlinksInPath()
        guard base.path == root.path || base.path.hasPrefix(root.path + "/") else {
            throw PixelInstrumentError.outputMustBePrivateAbsolutePath
        }
        let output = base.appendingPathComponent("speech-section-" + UUID().uuidString,
                                                isDirectory: true)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true,
                                               attributes: [.posixPermissions: 0o700])
        return output
    }

    private func writePrivate(_ data: Data, to url: URL) throws {
        try data.write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }

    private static func hash(_ data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }

    private enum PixelInstrumentError: Error {
        case unsupportedBitmap
        case outputMustBePrivateAbsolutePath
        case outputRootMustBeExistingDirectory
    }
}
