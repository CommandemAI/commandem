import Foundation
import GestureContract
import XCTest

/// Public shared-module reads of caller-selected fixture files only. These
/// controls do not establish an app state path, activation, or device support.
final class MobileGestureConfigurationFileReaderTests: XCTestCase {
    func testRealFilePreservesAllFamilyCrossPlatformDisabledAndInertMetadata() throws {
        let directory = try fixtureDirectory()
        let url = directory.appendingPathComponent("bindings.json")
        let bytes = Data(#"""
        {
          "schema_version":1,
          "defaults":[
            {"input":{"platform":"macOS","surface":"paneChrome","pattern":{"family":"directionalStroke","value":["left"]}},"action":{"family":"keyboardCommand","id":"previousTab"},"disabled":false},
            {"input":{"platform":"iPadOS","surface":"shortcutPad","pattern":{"family":"extraButton","value":"back"}},"action":{"family":"mobileRootDestination","id":"fleet"},"disabled":false},
            {"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"longPress"}},"action":{"family":"keyboardAction","id":"command\u0050alette"},"disabled":false},
            {"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"discreteSwipe","value":"up"}},"action":{"family":"mobileRootDestination","id":"roadmap"},"disabled":false}
          ],
          "overrides":[
            {"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"longPress"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":true},
            {"input":{"platform":"macOS","surface":"paneChrome","pattern":{"family":"directionalStroke","value":["left"]}},"action":{"family":"futureActionFamily","id":"future"},"disabled":false}
          ]
        }
        """#.utf8)
        try writeFixture(bytes, to: url)
        let before = try tree(directory)
        let document = try readDocument(url)
        let strokeInput = GestureInput(platform: .macOS, surface: .paneChrome,
                                       pattern: .stroke(try GestureStroke(directions: [.left])))
        let tapInput = GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .tap(.longPress))
        let expected: [GestureBinding] = [
            GestureBinding(input: strokeInput, action: ActionRef(family: .keyboardCommand, id: "previousTab")),
            GestureBinding(input: GestureInput(platform: .iPadOS, surface: .shortcutPad, pattern: .button(.back)),
                           action: ActionRef(family: .mobileRootDestination, id: "fleet")),
            GestureBinding(input: tapInput, action: ActionRef(family: .keyboardAction, id: "commandPalette")),
            GestureBinding(input: GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .swipe(.up)),
                           action: ActionRef(family: .mobileRootDestination, id: "roadmap")),
        ]
        XCTAssertEqual(document.schemaVersion, 1)
        XCTAssertEqual(document.status, .currentSchema)
        XCTAssertEqual(document.defaults, expected.map(GestureConfigurationEntry.binding))
        XCTAssertEqual(Set(expected.map(\.input.family)), Set(GestureFamily.allCases))
        XCTAssertEqual(document.overrides, [
            .binding(GestureBinding(input: tapInput, action: ActionRef(family: .mobileRootDestination, id: "status"),
                                    disabled: true)),
            .inert(reason: .unknownActionFamily, recognizedInput: strokeInput),
        ])
        XCTAssertEqual(document.reexport(), bytes)
        XCTAssertEqual(try tree(directory), before)
    }

    func testReloadReadsExternalEditWhileEarlierDocumentKeepsOwnedBytes() throws {
        let directory = try fixtureDirectory()
        let url = directory.appendingPathComponent("reload.json")
        let original = Data(#"{"schema_version":1,"defaults":[{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false}],"overrides":[]}"#.utf8)
        let replacement = Data(#"{ "schema_version":1, "defaults":[{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"chat"},"disabled":true}], "overrides":[] }"#.utf8)
        try writeFixture(original, to: url)
        let beforeFirstRead = try tree(directory)
        let first = try readDocument(url)
        XCTAssertEqual(try tree(directory), beforeFirstRead)

        // The test acts as the external file author; the reader never writes.
        try writeFixture(replacement, to: url)
        let afterExternalEdit = try tree(directory)
        XCTAssertNotEqual(afterExternalEdit, beforeFirstRead)
        let reloaded = try readDocument(url)
        let key = GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .tap(.single))
        XCTAssertEqual(first.defaults, [.binding(GestureBinding(
            input: key, action: ActionRef(family: .mobileRootDestination, id: "status")))])
        XCTAssertEqual(reloaded.defaults, [.binding(GestureBinding(
            input: key, action: ActionRef(family: .mobileRootDestination, id: "chat"), disabled: true))])
        XCTAssertEqual(first.reexport(), original)
        XCTAssertEqual(reloaded.reexport(), replacement)
        XCTAssertEqual(try tree(directory), afterExternalEdit)
    }

    func testCorruptImportIsDistinctFromMissingAndPreservesRecoveryFile() throws {
        let directory = try fixtureDirectory()
        let url = directory.appendingPathComponent("corrupt.json")
        let beforeMissingRead = try tree(directory)
        assertMissing(try GestureConfigurationFileReader.read(from: url))
        XCTAssertEqual(try tree(directory), beforeMissingRead)

        let corruptBytes = Data("{ retained corrupt import".utf8)
        try writeFixture(corruptBytes, to: url, permissions: 0o640)
        let beforeInvalidRead = try tree(directory)
        assertInvalid(try GestureConfigurationFileReader.read(from: url), reason: .invalidDocument)
        assertInvalid(try GestureConfigurationFileReader.read(from: url), reason: .invalidDocument)
        XCTAssertEqual(try Data(contentsOf: url), corruptBytes)
        XCTAssertEqual(try tree(directory), beforeInvalidRead,
                       "Invalid imports must not be replaced, quarantined, chmodded, or converted to empty state")
    }

    func testFutureAndUnknownRootFilesRemainInertAndByteExactWithoutMutations() throws {
        let directory = try fixtureDirectory()
        let fixtures: [(String, Data, GestureConfigurationStatus)] = [
            ("future.json", Data(#" {"schema_version":2,"defaults":"future wire","opaque":9007199254740993123456789} "#.utf8),
             .futureSchema),
            ("unknown.json", Data(#"{"schema_version":1,"defaults":[],"overrides":[],"capture_enabled":true}"#.utf8),
             .unknownFields),
        ]
        for (name, bytes, status) in fixtures {
            let url = directory.appendingPathComponent(name)
            try writeFixture(bytes, to: url)
            let before = try tree(directory)
            let document = try readDocument(url)
            XCTAssertEqual(document.status, status)
            XCTAssertTrue(document.defaults.isEmpty)
            XCTAssertTrue(document.overrides.isEmpty)
            XCTAssertEqual(document.reexport(), bytes)
            XCTAssertEqual(try tree(directory), before)
        }
    }

    func testMissingParentAndLocalhostURLDoNotCreateDirectoriesOrDefaults() throws {
        let directory = try fixtureDirectory()
        let parent = directory.appendingPathComponent("not-created", isDirectory: true)
            .appendingPathComponent("child", isDirectory: true)
        let url = parent.appendingPathComponent("bindings.json")
        let before = try tree(directory)
        assertMissing(try GestureConfigurationFileReader.read(from: url))
        var components = try XCTUnwrap(URLComponents(url: url, resolvingAgainstBaseURL: false))
        components.host = "localhost"
        let localhostURL = try XCTUnwrap(components.url)
        assertMissing(try GestureConfigurationFileReader.read(from: localhostURL))
        XCTAssertFalse(FileManager.default.fileExists(atPath: parent.path))
        XCTAssertEqual(try tree(directory), before)
    }

    func testPublicReaderRefusesNonlocalURLsURLModifiersAndDirectories() throws {
        let directory = try fixtureDirectory()
        let url = directory.appendingPathComponent("valid.json")
        let bytes = Data(#"{"schema_version":1,"defaults":[],"overrides":[]}"#.utf8)
        try writeFixture(bytes, to: url)
        let before = try tree(directory)
        XCTAssertEqual(try readDocument(url).reexport(), bytes)
        var query = try XCTUnwrap(URLComponents(url: url, resolvingAgainstBaseURL: false))
        query.query = "selection=fixture"
        var fragment = try XCTUnwrap(URLComponents(url: url, resolvingAgainstBaseURL: false))
        fragment.fragment = "fixture"
        let invalidURLs = [
            try XCTUnwrap(URL(string: "https://reader.invalid/unused.json")),
            try XCTUnwrap(URL(string: "file://remote.invalid/unused.json")),
            try XCTUnwrap(query.url),
            try XCTUnwrap(fragment.url),
        ]
        for invalidURL in invalidURLs {
            assertFileError(.invalidFileURL, from: invalidURL)
        }
        assertFileError(.notRegularFile, from: directory)
        XCTAssertEqual(try tree(directory), before)
    }

    private func fixtureDirectory() throws -> URL {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("gesture-file-reader-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                 attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
        try writeFixture(Data("unrelated fixture canary".utf8),
                         to: directory.appendingPathComponent("canary.txt"), permissions: 0o640)
        return directory
    }

    private func writeFixture(_ bytes: Data, to url: URL, permissions: Int = 0o600) throws {
        try bytes.write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: permissions], ofItemAtPath: url.path)
    }

    private func readDocument(_ url: URL) throws -> GestureConfigurationDocument {
        let result = try GestureConfigurationFileReader.read(from: url)
        let document: GestureConfigurationDocument?
        if case .document(let value) = result { document = value } else { document = nil }
        return try XCTUnwrap(document, "Expected an inspected document from the real fixture file")
    }

    private func assertMissing(_ result: GestureConfigurationFileReadResult,
                               file: StaticString = #filePath, line: UInt = #line) {
        guard case .missing = result else {
            return XCTFail("Expected missing input, not invalid data or a synthesized document", file: file, line: line)
        }
    }

    private func assertInvalid(_ result: GestureConfigurationFileReadResult, reason: GestureConfigurationCodecError,
                               file: StaticString = #filePath, line: UInt = #line) {
        guard case .invalid(let actualReason) = result else {
            return XCTFail("Expected preserved invalid input, not missing or empty state", file: file, line: line)
        }
        XCTAssertEqual(actualReason, reason, file: file, line: line)
    }

    private func assertFileError(_ expected: GestureConfigurationFileReadError, from url: URL,
                                 file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertThrowsError(try GestureConfigurationFileReader.read(from: url), file: file, line: line) { error in
            XCTAssertEqual(error as? GestureConfigurationFileReadError, expected, file: file, line: line)
        }
    }

    private struct FilesystemWitness: Equatable {
        let type: FileAttributeType
        let permissions: Int
        let modified: Date
        let bytes: Data
    }

    private func tree(_ root: URL) throws -> [String: FilesystemWitness] {
        var result: [String: FilesystemWitness] = [:]
        func visit(_ url: URL, relative: String) throws {
            let attributes = try FileManager.default.attributesOfItem(atPath: url.path)
            let type = try XCTUnwrap(attributes[.type] as? FileAttributeType)
            let permissions = try XCTUnwrap(attributes[.posixPermissions] as? NSNumber).intValue
            let modified = try XCTUnwrap(attributes[.modificationDate] as? Date)
            let bytes = type == .typeRegular ? try Data(contentsOf: url) : Data()
            result[relative] = FilesystemWitness(type: type, permissions: permissions, modified: modified, bytes: bytes)
            if type == .typeDirectory {
                for child in try FileManager.default.contentsOfDirectory(at: url, includingPropertiesForKeys: nil)
                    .sorted(by: { $0.lastPathComponent < $1.lastPathComponent }) {
                    try visit(child, relative: relative + "/" + child.lastPathComponent)
                }
            }
        }
        try visit(root, relative: ".")
        return result
    }
}
