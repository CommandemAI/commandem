import Foundation
import GestureContract
import XCTest

/// Public-module document inspection only. These fixtures do not establish
/// action eligibility, capture activation, persistence, or mobile input support.
final class MobileGestureConfigurationTests: XCTestCase {
    func testAllFamiliesRetainCrossPlatformMetadataWithoutRemapping() throws {
        let bytes = Data(#"""
        {
          "schema_version": 1,
          "defaults": [
            {"input":{"platform":"macOS","surface":"paneChrome","pattern":{"family":"directionalStroke","value":["left","up"]}},"action":{"family":"keyboardCommand","id":"previousTab"},"disabled":false},
            {"input":{"platform":"iPadOS","surface":"shortcutPad","pattern":{"family":"extraButton","value":"back"}},"action":{"family":"mobileRootDestination","id":"fleet"},"disabled":false},
            {"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"longPress"}},"action":{"family":"keyboardAction","id":"command\u0050alette"},"disabled":false},
            {"input":{"platform":"iPadOS","surface":"shortcutPad","pattern":{"family":"discreteSwipe","value":"right"}},"action":{"family":"keyboardCommand","id":"nextTab"},"disabled":false}
          ],
          "overrides": []
        }
        """#.utf8)
        let document = try GestureConfigurationCodec.decode(bytes)
        XCTAssertEqual(document.schemaVersion, 1)
        XCTAssertEqual(document.status, .currentSchema)
        XCTAssertEqual(document.defaults.count, 4)
        XCTAssertTrue(document.overrides.isEmpty)
        let expected: [GestureBinding] = [
            GestureBinding(input: GestureInput(platform: .macOS, surface: .paneChrome,
                                               pattern: .stroke(try GestureStroke(directions: [.left, .up]))),
                           action: ActionRef(family: .keyboardCommand, id: "previousTab")),
            GestureBinding(input: GestureInput(platform: .iPadOS, surface: .shortcutPad, pattern: .button(.back)),
                           action: ActionRef(family: .mobileRootDestination, id: "fleet")),
            GestureBinding(input: GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .tap(.longPress)),
                           action: ActionRef(family: .keyboardAction, id: "commandPalette")),
            GestureBinding(input: GestureInput(platform: .iPadOS, surface: .shortcutPad, pattern: .swipe(.right)),
                           action: ActionRef(family: .keyboardCommand, id: "nextTab")),
        ]
        for (entry, binding) in zip(document.defaults, expected) {
            assertBinding(entry, equals: binding)
        }
        XCTAssertEqual(Set(expected.map(\.input.family)), Set(GestureFamily.allCases))
        XCTAssertEqual(document.reexport(), bytes,
                       "Inspection must preserve original whitespace and Unicode escape spelling")
    }

    func testDisabledOverrideAndInheritedMetadataRemainAnImmutableDocument() throws {
        var callerBytes = Data(#"""
        { "overrides": [
          {"disabled":true,"action":{"id":"chat","family":"mobileRootDestination"},"input":{"pattern":{"value":"single","family":"customTap"},"surface":"shortcutPad","platform":"iOS"}}
        ], "defaults": [
          {"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false}
        ], "schema_version": 1 }
        """#.utf8)
        let originalBytes = callerBytes
        let document = try GestureConfigurationCodec.decode(callerBytes)
        let key = GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .tap(.single))
        XCTAssertEqual(document.status, .currentSchema)
        XCTAssertEqual(document.defaults.count, 1)
        XCTAssertEqual(document.overrides.count, 1)
        assertBinding(try XCTUnwrap(document.defaults.first),
                      equals: GestureBinding(input: key, action: ActionRef(family: .mobileRootDestination, id: "status")))
        assertBinding(try XCTUnwrap(document.overrides.first),
                      equals: GestureBinding(input: key, action: ActionRef(family: .mobileRootDestination, id: "chat"),
                                             disabled: true))
        callerBytes.append(contentsOf: Array("changed after decode".utf8))
        XCTAssertNotEqual(callerBytes, originalBytes)
        XCTAssertEqual(document.reexport(), originalBytes,
                       "The caller's later mutation must not change the decoded snapshot")
    }

    func testUnknownEntriesStayInertAndRetainRecognizableInputOwnership() throws {
        let bytes = Data(#"""
        {"schema_version":1,"defaults":[
          {"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"directionalStroke","value":["right"]}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false}
        ],"overrides":[
          {"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"directionalStroke","value":["right"]}},"action":{"family":"futureRootDestination","id":"status"},"disabled":false},
          {"input":{"platform":"iPadOS","surface":"shortcutPad","pattern":{"family":"extraButton","value":"back"}},"action":{"family":"mobileRootDestination","id":"fleet"},"disabled":false,"futureGuard":{"opaque":9007199254740993123456789}},
          {"input":{"platform":"futureTablet","surface":"shortcutPad","pattern":{"family":"discreteSwipe","value":"up"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false},
          {"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"futureTap"}},"action":{"family":"futureRootDestination","id":"status"},"disabled":false,"futureGuard":true}
        ]}
        """#.utf8)
        let document = try GestureConfigurationCodec.decode(bytes)
        let inheritedKey = GestureInput(platform: .iOS, surface: .shortcutPad,
                                        pattern: .stroke(try GestureStroke(directions: [.right])))
        XCTAssertEqual(document.status, .currentSchema)
        XCTAssertEqual(document.defaults.count, 1)
        XCTAssertEqual(document.overrides.count, 4)
        assertBinding(try XCTUnwrap(document.defaults.first),
                      equals: GestureBinding(input: inheritedKey,
                                             action: ActionRef(family: .mobileRootDestination, id: "status")))
        assertInert(document.overrides[0], reason: .unknownActionFamily, recognizedInput: inheritedKey)
        assertInert(document.overrides[1], reason: .unknownFields,
                    recognizedInput: GestureInput(platform: .iPadOS, surface: .shortcutPad, pattern: .button(.back)))
        assertInert(document.overrides[2], reason: .unknownInput, recognizedInput: nil)
        assertInert(document.overrides[3], reason: .unknownFields, recognizedInput: nil)
        XCTAssertEqual(document.reexport(), bytes,
                       "Inert entries and large numeric lexemes must remain in the original document")
    }

    func testFutureSchemaAndUnknownRootFieldsWithholdInspectionEntries() throws {
        let controls: [(Data, Int, GestureConfigurationStatus)] = [
            (Data(#"{ "schema_version": 2, "defaults": "future payload", "opaque": 9007199254740993123456789 }"#.utf8),
             2, .futureSchema),
            (Data(#"{"schema_version":1,"defaults":[{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false}],"overrides":[],"capture_enabled":true}"#.utf8),
             1, .unknownFields),
        ]
        for (bytes, version, status) in controls {
            let document = try GestureConfigurationCodec.decode(bytes)
            XCTAssertEqual(document.schemaVersion, version)
            XCTAssertEqual(document.status, status)
            XCTAssertTrue(document.defaults.isEmpty)
            XCTAssertTrue(document.overrides.isEmpty)
            XCTAssertEqual(document.reexport(), bytes)
        }
    }

    func testUnknownSiblingsCannotHideMalformedKnownPayloads() {
        let malformedEntries = [
            #"{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"futureGuard":true}"#,
            #"{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":"false","futureGuard":true}"#,
            #"{"input":{"platform":7,"surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false,"futureGuard":true}"#,
            #"{"input":{"platform":"futureTablet","surface":"shortcutPad","pattern":{"family":"directionalStroke","value":[]}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false}"#,
            #"{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"directionalStroke","value":["up","left","down","right","up"]}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false,"futureGuard":true}"#,
            #"{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"directionalStroke","value":["left","left"]}},"action":{"family":"futureRootDestination","id":"status"},"disabled":false}"#,
            #"{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"futureRootDestination","id":"bad\nID"},"disabled":false}"#,
        ]
        for entry in malformedEntries {
            let bytes = Data("{\"schema_version\":1,\"defaults\":[\(entry)],\"overrides\":[],\"futureRoot\":true}".utf8)
            let originalBytes = bytes
            XCTAssertThrowsError(try GestureConfigurationCodec.decode(bytes)) { error in
                guard case .invalidBinding? = error as? GestureConfigurationCodecError else {
                    return XCTFail("Malformed known entry must produce the fixed invalidBinding diagnostic")
                }
            }
            XCTAssertEqual(bytes, originalBytes, "Refusal must leave caller-owned recovery bytes unchanged")
        }
    }

    func testPublicBudgetsCountActionIDsInUTF8Bytes() throws {
        XCTAssertEqual(GestureConfigurationCodec.currentSchemaVersion, 1)
        XCTAssertEqual(GestureConfigurationCodec.maximumDocumentBytes, 1_048_576)
        XCTAssertEqual(GestureConfigurationCodec.maximumEntries, 256)
        XCTAssertEqual(GestureConfigurationCodec.maximumActionIDBytes, 256)
        XCTAssertEqual(GestureConfigurationCodec.maximumNestingDepth, 32)
        let boundaryID = String(repeating: "é", count: 128)
        XCTAssertEqual(boundaryID.utf8.count, 256)
        let boundaryBytes = actionIDDocument(boundaryID)
        let document = try GestureConfigurationCodec.decode(boundaryBytes)
        assertBinding(try XCTUnwrap(document.defaults.first),
                      equals: GestureBinding(input: GestureInput(platform: .iPadOS, surface: .shortcutPad,
                                                                 pattern: .tap(.double)),
                                             action: ActionRef(family: .mobileRootDestination, id: boundaryID)))
        XCTAssertEqual(document.reexport(), boundaryBytes)

        let oversizedID = boundaryID + "x"
        XCTAssertEqual(oversizedID.utf8.count, 257)
        XCTAssertThrowsError(try GestureConfigurationCodec.decode(actionIDDocument(oversizedID))) { error in
            guard case .invalidBinding? = error as? GestureConfigurationCodecError else {
                return XCTFail("An oversized ID must produce the fixed invalidBinding diagnostic")
            }
        }
    }

    private func actionIDDocument(_ id: String) -> Data {
        // This fixture uses only the unescaped UTF-8 letters generated above.
        Data("{\"schema_version\":1,\"defaults\":[{\"input\":{\"platform\":\"iPadOS\",\"surface\":\"shortcutPad\",\"pattern\":{\"family\":\"customTap\",\"value\":\"double\"}},\"action\":{\"family\":\"mobileRootDestination\",\"id\":\"\(id)\"},\"disabled\":false}],\"overrides\":[]}".utf8)
    }

    private func assertBinding(_ entry: GestureConfigurationEntry, equals expected: GestureBinding,
                               file: StaticString = #filePath, line: UInt = #line) {
        guard case .binding(let binding) = entry else {
            return XCTFail("Expected recognized binding metadata", file: file, line: line)
        }
        XCTAssertEqual(binding, expected, file: file, line: line)
    }

    private func assertInert(_ entry: GestureConfigurationEntry, reason: GestureConfigurationInertReason,
                             recognizedInput: GestureInput?, file: StaticString = #filePath, line: UInt = #line) {
        guard case .inert(let actualReason, let actualInput) = entry else {
            return XCTFail("Expected an inert inspection entry", file: file, line: line)
        }
        XCTAssertEqual(actualReason, reason, file: file, line: line)
        XCTAssertEqual(actualInput, recognizedInput, file: file, line: line)
    }
}
