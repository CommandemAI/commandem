import Foundation
import GestureContract
import XCTest
#if canImport(Darwin)
import Darwin
#elseif canImport(Glibc)
import Glibc
#endif

final class GestureConfigurationFileReaderTests: XCTestCase {
    private struct ItemState: Equatable {
        let type: FileAttributeType
        let permissions: Int
        let modificationTime: Date
        let bytes: Data?
        let linkDestination: String?
    }

    private struct DirectoryState: Equatable {
        let directory: ItemState
        let items: [String: ItemState]
    }

    private struct Fixture {
        let directory: URL
        let selected: URL

        init() throws {
            directory = FileManager.default.temporaryDirectory
                .appendingPathComponent("GestureConfigurationFileReaderTests-\(UUID().uuidString)", isDirectory: true)
            selected = directory.appendingPathComponent("selected-import.json")
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            try Self.write(Data("unrelated text canary\n".utf8), to: directory.appendingPathComponent("keep.txt"))
            try Self.write(Data([0, 1, 127, 255]), to: directory.appendingPathComponent("keep.bin"))
        }

        func write(_ data: Data) throws { try Self.write(data, to: selected) }
        func cleanup() { try? FileManager.default.removeItem(at: directory) }

        private static func write(_ data: Data, to url: URL) throws {
            try data.write(to: url)
            try FileManager.default.setAttributes([
                .posixPermissions: 0o640,
                .modificationDate: Date(timeIntervalSince1970: 1_700_000_000),
            ], ofItemAtPath: url.path)
        }
    }

    private final class ReadAttempt: @unchecked Sendable {
        private let lock = NSLock()
        private var stored: Result<GestureConfigurationFileReadResult, Error>?

        func record(_ result: Result<GestureConfigurationFileReadResult, Error>) {
            lock.lock()
            stored = result
            lock.unlock()
        }

        var result: Result<GestureConfigurationFileReadResult, Error>? {
            lock.lock()
            defer { lock.unlock() }
            return stored
        }
    }

    private enum FixtureError: Error { case expectedDocument }

    private func document(from url: URL, file: StaticString = #filePath, line: UInt = #line) throws
        -> GestureConfigurationDocument {
        guard case .document(let value) = try GestureConfigurationFileReader.read(from: url) else {
            XCTFail("The existing valid file must return an inspected document", file: file, line: line)
            throw FixtureError.expectedDocument
        }
        return value
    }

    private func assertInvalid(_ reason: GestureConfigurationCodecError, from url: URL,
                               file: StaticString = #filePath, line: UInt = #line) throws {
        guard case .invalid(let actual) = try GestureConfigurationFileReader.read(from: url) else {
            return XCTFail("An existing invalid import must remain distinct from missing or valid input",
                           file: file, line: line)
        }
        XCTAssertEqual(actual, reason, file: file, line: line)
    }

    private func assertMissing(_ url: URL, file: StaticString = #filePath, line: UInt = #line) throws {
        guard case .missing = try GestureConfigurationFileReader.read(from: url) else {
            return XCTFail("An absent selected file must return missing", file: file, line: line)
        }
    }

    private func assertReadError(_ expected: GestureConfigurationFileReadError, from url: URL,
                                 file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertThrowsError(try GestureConfigurationFileReader.read(from: url), file: file, line: line) { error in
            XCTAssertEqual(error as? GestureConfigurationFileReadError, expected, file: file, line: line)
        }
    }

    private func state(of url: URL) throws -> ItemState {
        let attributes = try FileManager.default.attributesOfItem(atPath: url.path)
        let type = try XCTUnwrap(attributes[.type] as? FileAttributeType)
        return ItemState(
            type: type,
            permissions: try XCTUnwrap(attributes[.posixPermissions] as? NSNumber).intValue,
            modificationTime: try XCTUnwrap(attributes[.modificationDate] as? Date),
            bytes: type == .typeRegular ? try Data(contentsOf: url) : nil,
            linkDestination: type == .typeSymbolicLink
                ? try FileManager.default.destinationOfSymbolicLink(atPath: url.path) : nil)
    }

    private func snapshot(_ fixture: Fixture) throws -> DirectoryState {
        var items: [String: ItemState] = [:]
        for name in try FileManager.default.contentsOfDirectory(atPath: fixture.directory.path) {
            items[name] = try state(of: fixture.directory.appendingPathComponent(name))
        }
        return DirectoryState(directory: try state(of: fixture.directory), items: items)
    }

    private func currentBytes(id: String = "unresolved-reference") throws -> Data {
        try JSONSerialization.data(withJSONObject: [
            "schema_version": 1, "defaults": [[
                "input": ["platform": "macOS", "surface": "paneChrome",
                          "pattern": ["family": "extraButton", "value": "middle"]],
                "action": ["family": "keyboardAction", "id": id], "disabled": false,
            ]], "overrides": [],
        ], options: [.sortedKeys])
    }

    func testRealImportRetainsEveryFamilyDisabledOverridesAndInertMetadata() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let bytes = Data(#"""
        { "overrides": [
          {"input":{"platform":"macOS","surface":"paneChrome","pattern":{"family":"directionalStroke","value":["left","up"]}},"action":{"family":"keyboardCommand","id":"disabled-command"},"disabled":true},
          {"input":{"platform":"iPadOS","surface":"shortcutPad","pattern":{"family":"extraButton","value":"back"}},"action":{"family":"futureAction","id":"opaque-action"},"disabled":false},
          {"input":{"platform":"futureOS","surface":"shortcutPad","pattern":{"family":"discreteSwipe","value":"up"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false}
        ], "schema_version": 1, "defaults": [
          {"input":{"platform":"macOS","surface":"paneChrome","pattern":{"family":"directionalStroke","value":["left","up"]}},"action":{"family":"keyboardCommand","id":"previousTab"},"disabled":false},
          {"input":{"platform":"iPadOS","surface":"shortcutPad","pattern":{"family":"extraButton","value":"back"}},"action":{"family":"mobileRootDestination","id":"fleet"},"disabled":false},
          {"input":{"platform":"iOS","surface":"transcriptPadding","pattern":{"family":"customTap","value":"double"}},"action":{"family":"keyboardAction","id":"caf\u00e9"},"disabled":false},
          {"input":{"platform":"iPadOS","surface":"shortcutPad","pattern":{"family":"discreteSwipe","value":"right"}},"action":{"family":"keyboardCommand","id":"nextTab"},"disabled":false}
        ] }
        """#.utf8)
        try fixture.write(bytes)
        let before = try snapshot(fixture)
        let parsed = try document(from: fixture.selected)
        let strokeKey = GestureInput(platform: .macOS, surface: .paneChrome,
                                     pattern: .stroke(try GestureStroke(directions: [.left, .up])))
        let buttonKey = GestureInput(platform: .iPadOS, surface: .shortcutPad, pattern: .button(.back))
        XCTAssertEqual(parsed.status, .currentSchema)
        XCTAssertEqual(parsed.defaults, [
            .binding(GestureBinding(input: strokeKey, action: ActionRef(family: .keyboardCommand, id: "previousTab"))),
            .binding(GestureBinding(input: buttonKey, action: ActionRef(family: .mobileRootDestination, id: "fleet"))),
            .binding(GestureBinding(input: GestureInput(platform: .iOS, surface: .transcriptPadding, pattern: .tap(.double)),
                                    action: ActionRef(family: .keyboardAction, id: "caf\u{00E9}"))),
            .binding(GestureBinding(input: GestureInput(platform: .iPadOS, surface: .shortcutPad, pattern: .swipe(.right)),
                                    action: ActionRef(family: .keyboardCommand, id: "nextTab"))),
        ])
        XCTAssertEqual(parsed.overrides, [
            .binding(GestureBinding(input: strokeKey, action: ActionRef(family: .keyboardCommand, id: "disabled-command"),
                                    disabled: true)),
            .inert(reason: .unknownActionFamily, recognizedInput: buttonKey),
            .inert(reason: .unknownInput, recognizedInput: nil),
        ])
        XCTAssertEqual(parsed.reexport(), bytes)
        XCTAssertEqual(try snapshot(fixture), before)
    }

    func testExternalEditReloadsFreshBytesWhileEarlierDocumentRemainsOwned() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let firstBytes = try currentBytes(id: "first-reference")
        try fixture.write(firstBytes)
        let first = try document(from: fixture.selected)
        let replacement = try currentBytes(id: "replacement-reference")
        try fixture.write(replacement)
        let afterExternalEdit = try snapshot(fixture)
        let reloaded = try document(from: fixture.selected)
        XCTAssertEqual(reloaded.reexport(), replacement)
        XCTAssertEqual(first.reexport(), firstBytes)
        XCTAssertNotEqual(first.reexport(), reloaded.reexport())
        XCTAssertNotEqual(first.defaults, reloaded.defaults)
        XCTAssertEqual(try snapshot(fixture), afterExternalEdit)
    }

    func testCorruptImportReturnsInvalidRatherThanMissingAndPreservesSelectedFile() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let corrupt = Data("{\"schema_version\":1,\"defaults\":[broken import".utf8)
        try fixture.write(corrupt)
        let before = try snapshot(fixture)
        try assertInvalid(.invalidDocument, from: fixture.selected)
        XCTAssertEqual(try snapshot(fixture), before,
                       "Foreign corrupt input must not be rewritten, moved into quarantine, or replaced by defaults")
        XCTAssertEqual(try Data(contentsOf: fixture.selected), corrupt)
    }

    func testFutureAndUnknownRootImportsPreserveTheirOriginalBytesAndMetadata() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let cases: [(Data, Int, GestureConfigurationStatus)] = [
            (Data(#" { "schema_version": 7, "future": [900719925474099312345678901, "\u0061"] } "#.utf8),
             7, .futureSchema),
            (Data(#"{"schema_version":1,"defaults":[],"overrides":[],"future_activation_guard":{"enabled":false}}"#.utf8),
             1, .unknownFields),
        ]
        for (bytes, version, status) in cases {
            try fixture.write(bytes)
            let before = try snapshot(fixture)
            let parsed = try document(from: fixture.selected)
            XCTAssertEqual(parsed.schemaVersion, version)
            XCTAssertEqual(parsed.status, status)
            XCTAssertTrue(parsed.defaults.isEmpty)
            XCTAssertTrue(parsed.overrides.isEmpty)
            XCTAssertEqual(parsed.reexport(), bytes)
            XCTAssertEqual(try snapshot(fixture), before)
        }
    }

    func testEmptyNonUTF8AndCodecOwnershipErrorsAreForwardedWithoutFileChanges() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let repeatedEntry = #"{"input":{"platform":"macOS","surface":"paneChrome","pattern":{"family":"extraButton","value":"middle"}},"action":{"family":"keyboardAction","id":"reference"},"disabled":false}"#
        let duplicateDefaults = Data("{\"schema_version\":1,\"defaults\":[\(repeatedEntry),\(repeatedEntry)],\"overrides\":[]}".utf8)
        let duplicateOverrides = Data("{\"schema_version\":1,\"defaults\":[],\"overrides\":[\(repeatedEntry),\(repeatedEntry)]}".utf8)
        let cases: [(Data, GestureConfigurationCodecError)] = [
            (Data(), .invalidDocument), (Data([0xff, 0x80, 0xfe]), .invalidDocument),
            (Data(#"{"schema_version":0,"defaults":[],"overrides":[]}"#.utf8), .invalidSchemaVersion),
            (Data(#"{"schema_version":1,"defaults":[{}],"overrides":[]}"#.utf8), .invalidBinding),
            (duplicateDefaults, .duplicateInput(layer: .defaults)),
            (duplicateOverrides, .duplicateInput(layer: .overrides)),
        ]
        for (bytes, expected) in cases {
            try fixture.write(bytes)
            let before = try snapshot(fixture)
            try assertInvalid(expected, from: fixture.selected)
            XCTAssertEqual(try snapshot(fixture), before)
        }
    }

    func testMissingFileAndMissingParentsCreateNothing() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let before = try snapshot(fixture)
        try assertMissing(fixture.selected)
        let nested = fixture.directory.appendingPathComponent("missing-parent", isDirectory: true)
            .appendingPathComponent("missing-child", isDirectory: true).appendingPathComponent("import.json")
        try assertMissing(nested)
        XCTAssertEqual(try snapshot(fixture), before)
        XCTAssertFalse(FileManager.default.fileExists(atPath: nested.deletingLastPathComponent().path))
    }

    func testLocalhostURLIsAcceptedAndForeignQueryFragmentAndNULURLsAreRefused() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let bytes = try currentBytes()
        try fixture.write(bytes)
        let before = try snapshot(fixture)
        var local = try XCTUnwrap(URLComponents(url: fixture.selected, resolvingAgainstBaseURL: false))
        local.host = "localhost"
        XCTAssertEqual(try document(from: XCTUnwrap(local.url)).reexport(), bytes)
        var foreign = local
        foreign.host = "remote.invalid"
        var queried = local
        queried.query = "mode=unsafe"
        var fragmented = local
        fragmented.fragment = "unsafe"
        var userAuthority = local
        userAuthority.user = "fixture"
        var passwordAuthority = userAuthority
        passwordAuthority.password = "fixture"
        var portAuthority = local
        portAuthority.port = 123
        var encodedNUL = try XCTUnwrap(URLComponents(url: fixture.selected, resolvingAgainstBaseURL: false))
        encodedNUL.percentEncodedPath += "%00suffix"
        let encodedNULURL = try XCTUnwrap(encodedNUL.url)
        let deliveredNUL = try XCTUnwrap(URLComponents(url: encodedNULURL, resolvingAgainstBaseURL: false))
        XCTAssertTrue(deliveredNUL.percentEncodedPath.contains("%00suffix"),
                      "The public URL must actually retain the encoded NUL treatment")
        XCTAssertFalse(encodedNULURL.path.utf8.contains(0),
                       "Foundation's displayed path does not reveal the encoded NUL")
        let refused = [
            try XCTUnwrap(URL(string: "https://example.invalid/import.json")),
            try XCTUnwrap(URL(string: "relative-import.json")),
            try XCTUnwrap(foreign.url), try XCTUnwrap(queried.url), try XCTUnwrap(fragmented.url),
            try XCTUnwrap(userAuthority.url), try XCTUnwrap(passwordAuthority.url), try XCTUnwrap(portAuthority.url),
            encodedNULURL,
            URL(fileURLWithPath: fixture.selected.path + "\u{0000}suffix"),
        ]
        for url in refused { assertReadError(.invalidFileURL, from: url) }
        XCTAssertEqual(try snapshot(fixture), before)
    }

    func testLiteralPercent00FilenameRemainsAReadableRegularImport() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let literal = fixture.directory.appendingPathComponent("literal%00.json")
        let bytes = try currentBytes(id: "literal-percent-reference")
        try bytes.write(to: literal)
        try FileManager.default.setAttributes([
            .posixPermissions: 0o640,
            .modificationDate: Date(timeIntervalSince1970: 1_700_000_000),
        ], ofItemAtPath: literal.path)
        let components = try XCTUnwrap(URLComponents(url: literal, resolvingAgainstBaseURL: false))
        XCTAssertTrue(components.percentEncodedPath.contains("literal%2500.json"))
        XCTAssertFalse(components.percentEncodedPath.contains("%00"),
                       "A literal percent sign is escaped once, so it is not an encoded NUL")
        XCTAssertTrue(literal.path.contains("literal%00.json"),
                      "Decoding the displayed path again would wrongly reject this valid filename")
        let before = try snapshot(fixture)
        XCTAssertEqual(try document(from: literal).reexport(), bytes)
        XCTAssertEqual(try snapshot(fixture), before)
    }

    func testDirectoryAndFinalSymlinksAreRefusedWithoutFollowingOrChangingTargets() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        try fixture.write(currentBytes())
        let link = fixture.directory.appendingPathComponent("import-link.json")
        let dangling = fixture.directory.appendingPathComponent("dangling-import.json")
        try FileManager.default.createSymbolicLink(atPath: link.path, withDestinationPath: fixture.selected.path)
        try FileManager.default.createSymbolicLink(atPath: dangling.path, withDestinationPath: "absent.json")
        let before = try snapshot(fixture)
        assertReadError(.notRegularFile, from: fixture.directory)
        assertReadError(.notRegularFile, from: link)
        assertReadError(.notRegularFile, from: dangling)
        XCTAssertEqual(try snapshot(fixture), before)
        XCTAssertEqual(try document(from: fixture.selected).status, .currentSchema,
                       "The refusal concerns the final symlink, not corruption in its regular target")
    }

    func testFIFOWithoutAWriterIsRefusedWithinABoundedDeadline() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let fifo = fixture.directory.appendingPathComponent("import.fifo")
        XCTAssertEqual(mkfifo(fifo.path, mode_t(0o600)), 0)
        let before = try snapshot(fixture)
        let attempt = ReadAttempt()
        let completed = DispatchSemaphore(value: 0)
        DispatchQueue.global().async {
            do { attempt.record(.success(try GestureConfigurationFileReader.read(from: fifo))) }
            catch { attempt.record(.failure(error)) }
            completed.signal()
        }
        let outcome = completed.wait(timeout: .now() + 2)
        if outcome != .success {
            // Release a faulty blocking open, so the refusal assertion does
            // not strand the harness. The reader's deadline has already failed.
            let writer = open(fifo.path, O_WRONLY | O_NONBLOCK | O_CLOEXEC)
            if writer >= 0 { _ = close(writer) }
            _ = completed.wait(timeout: .now() + 2)
        }
        XCTAssertEqual(outcome, .success, "A final FIFO with no writer must not block the reader")
        guard case .failure(let error)? = attempt.result else {
            return XCTFail("A FIFO must produce the fixed nonregular-file refusal")
        }
        XCTAssertEqual(error as? GestureConfigurationFileReadError, .notRegularFile)
        XCTAssertEqual(try snapshot(fixture), before)
    }

    func testUnprivilegedPermissionFailureIsDistinctFromMissingAndInvalid() throws {
        guard geteuid() != 0 else {
            return XCTFail("Permission-000 control requires an unprivileged test process; UID0 cannot certify it")
        }
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        try fixture.write(currentBytes())
        let before = try snapshot(fixture)
        let original = try Data(contentsOf: fixture.selected)
        try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: fixture.selected.path)
        defer { try? FileManager.default.setAttributes([.posixPermissions: 0o640], ofItemAtPath: fixture.selected.path) }
        assertReadError(.readFailed, from: fixture.selected)
        let unreadableAttributes = try FileManager.default.attributesOfItem(atPath: fixture.selected.path)
        XCTAssertEqual((unreadableAttributes[.posixPermissions] as? NSNumber)?.intValue, 0)
        XCTAssertEqual(unreadableAttributes[.modificationDate] as? Date, before.items["selected-import.json"]?.modificationTime)
        try FileManager.default.setAttributes([.posixPermissions: 0o640], ofItemAtPath: fixture.selected.path)
        XCTAssertEqual(try Data(contentsOf: fixture.selected), original)
        XCTAssertEqual(try snapshot(fixture), before)
    }

    func testRealFileByteLimitAcceptsExactBoundaryAndRefusesOneAdditionalByte() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let prefix = "{\"schema_version\":2,\"opaque\":\""
        let suffix = "\"}"
        let count = 1_048_576 - prefix.utf8.count - suffix.utf8.count
        let atLimit = Data((prefix + String(repeating: "x", count: count) + suffix).utf8)
        XCTAssertEqual(atLimit.count, 1_048_576)
        try fixture.write(atLimit)
        let beforeAccepted = try snapshot(fixture)
        let parsed = try document(from: fixture.selected)
        XCTAssertEqual(parsed.status, .futureSchema)
        XCTAssertEqual(parsed.reexport(), atLimit)
        XCTAssertEqual(try snapshot(fixture), beforeAccepted)
        let overLimit = Data((prefix + String(repeating: "x", count: count + 1) + suffix).utf8)
        XCTAssertEqual(overLimit.count, 1_048_577)
        try fixture.write(overLimit)
        let beforeRefused = try snapshot(fixture)
        try assertInvalid(.documentTooLarge, from: fixture.selected)
        XCTAssertEqual(try snapshot(fixture), beforeRefused)
        XCTAssertEqual(parsed.reexport(), atLimit, "Later refused input must not mutate the earlier owned snapshot")
    }

    func testRepeatedReadsNeverCacheAValidDocumentAcrossCorruptionDeletionOrReplacement() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let bytes = try currentBytes()
        try fixture.write(bytes)
        let before = try snapshot(fixture)
        let earlier = try document(from: fixture.selected)
        for _ in 0..<12 { XCTAssertEqual(try document(from: fixture.selected).reexport(), bytes) }
        XCTAssertEqual(try snapshot(fixture), before)
        try fixture.write(Data("broken document".utf8))
        try assertInvalid(.invalidDocument, from: fixture.selected)
        try FileManager.default.removeItem(at: fixture.selected)
        let afterExternalDeletion = try snapshot(fixture)
        try assertMissing(fixture.selected)
        XCTAssertEqual(try snapshot(fixture), afterExternalDeletion)
        let futureBytes = Data(#"{"schema_version":3,"opaque":"new import"}"#.utf8)
        try fixture.write(futureBytes)
        let replacement = try document(from: fixture.selected)
        XCTAssertEqual(replacement.status, .futureSchema)
        XCTAssertEqual(replacement.reexport(), futureBytes)
        XCTAssertEqual(earlier.reexport(), bytes)
    }
}
