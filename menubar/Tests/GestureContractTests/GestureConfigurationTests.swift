import Foundation
import GestureContract
import XCTest

final class GestureConfigurationTests: XCTestCase {
    private typealias Object = [String: Any]

    private func entry(platform: String = "macOS", surface: String = "paneChrome",
                       family: String = "extraButton", value: Any = "middle",
                       actionFamily: String = "keyboardAction", id: String = "unresolved-action",
                       disabled: Bool = false) -> Object {
        ["input": ["platform": platform, "surface": surface,
                   "pattern": ["family": family, "value": value]],
         "action": ["family": actionFamily, "id": id], "disabled": disabled]
    }

    private func document(defaults: [Object] = [], overrides: [Object] = [],
                          schemaVersion: Int = 1) -> Object {
        ["schema_version": schemaVersion, "defaults": defaults, "overrides": overrides]
    }

    private func bytes(_ object: Object) throws -> Data {
        try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
    }

    private func decode(_ object: Object) throws -> GestureConfigurationDocument {
        try GestureConfigurationCodec.decode(bytes(object))
    }

    private func input(platform: GesturePlatform = .macOS, surface: GestureSurface = .paneChrome,
                       pattern: GesturePattern = .button(.middle)) -> GestureInput {
        GestureInput(platform: platform, surface: surface, pattern: pattern)
    }

    private func replace(_ object: inout Object, path: [String], with value: Any?) {
        guard let key = path.first else { return }
        if path.count == 1 { object[key] = value; return }
        var child = object[key] as? Object ?? [:]
        replace(&child, path: Array(path.dropFirst()), with: value)
        object[key] = child
    }

    private func assertError(_ expected: GestureConfigurationCodecError, data: Data,
                             file: StaticString = #filePath, line: UInt = #line) {
        let before = data
        XCTAssertThrowsError(try GestureConfigurationCodec.decode(data), file: file, line: line) { error in
            XCTAssertEqual(error as? GestureConfigurationCodecError, expected, file: file, line: line)
        }
        XCTAssertEqual(data, before, "Refusal must leave the caller's bytes untouched", file: file, line: line)
    }

    private func assertError(_ expected: GestureConfigurationCodecError, object: Object,
                             file: StaticString = #filePath, line: UInt = #line) throws {
        assertError(expected, data: try bytes(object), file: file, line: line)
    }

    func testCurrentSchemaInspectsAllFamiliesPlatformsAndSurfacesWithoutResolvingIDs() throws {
        let patterns: [(String, Any, GesturePattern)] = [
            ("directionalStroke", ["left", "up"], .stroke(try GestureStroke(directions: [.left, .up]))),
            ("extraButton", "back", .button(.back)),
            ("customTap", "longPress", .tap(.longPress)),
            ("discreteSwipe", "down", .swipe(.down)),
        ]
        var authored: [Object] = []
        var expected: [GestureConfigurationEntry] = []
        for platform in GesturePlatform.allCases {
            for surface in GestureSurface.allCases {
                for (family, value, pattern) in patterns {
                    let id = "deliberately-unregistered-\(authored.count)"
                    authored.append(entry(platform: platform.rawValue, surface: surface.rawValue,
                                          family: family, value: value,
                                          actionFamily: "mobileRootDestination", id: id))
                    expected.append(.binding(GestureBinding(
                        input: input(platform: platform, surface: surface, pattern: pattern),
                        action: ActionRef(family: .mobileRootDestination, id: id))))
                }
            }
        }
        let data = try bytes(document(defaults: authored))
        let parsed = try GestureConfigurationCodec.decode(data)
        XCTAssertEqual(parsed.schemaVersion, 1)
        XCTAssertEqual(parsed.status, .currentSchema)
        XCTAssertEqual(parsed.defaults, expected)
        XCTAssertEqual(parsed.defaults.count, 36)
        XCTAssertTrue(parsed.overrides.isEmpty)
        XCTAssertEqual(parsed.reexport(), data)
    }

    func testMissingOverrideMeansInheritanceAndDisabledOverrideIsExplicitMetadata() throws {
        let inherited = entry(id: "original-action")
        let emptyOverrides = try decode(document(defaults: [inherited]))
        XCTAssertEqual(emptyOverrides.defaults, [.binding(GestureBinding(
            input: input(), action: ActionRef(family: .keyboardAction, id: "original-action")))])
        XCTAssertTrue(emptyOverrides.overrides.isEmpty)
        let disabled = try decode(document(defaults: [inherited], overrides: [entry(
            actionFamily: "keyboardCommand", id: "replacement", disabled: true)]))
        XCTAssertEqual(disabled.defaults, emptyOverrides.defaults)
        XCTAssertEqual(disabled.overrides, [.binding(GestureBinding(
            input: input(), action: ActionRef(family: .keyboardCommand, id: "replacement"), disabled: true))])
        XCTAssertEqual(disabled.status, .currentSchema)
    }

    func testDuplicateRecognizedInputsRejectIdenticalConflictingAndInertEntriesWithinEachLayer() throws {
        let known = entry()
        var unknownField = known
        unknownField["future_guard"] = true
        let unknownAction = entry(actionFamily: "futureActionFamily")
        let conflicting = entry(id: "different-action", disabled: true)
        let pairs: [[Object]] = [
            [known, known], [known, conflicting], [known, unknownField],
            [unknownAction, known], [unknownField, unknownAction], [unknownAction, unknownAction],
        ]
        for pair in pairs {
            try assertError(.duplicateInput(layer: .defaults), object: document(defaults: pair))
            try assertError(.duplicateInput(layer: .overrides), object: document(overrides: pair))
        }
        let differentKey = entry(value: "forward")
        // A cross-layer exception cannot make two override owners valid.
        try assertError(.duplicateInput(layer: .overrides), object: document(
            defaults: [known, differentKey], overrides: [conflicting, unknownAction]))
    }

    func testSameKeyAcrossLayersAndSameActionAcrossDifferentKeysAreAllowed() throws {
        let known = entry(id: "shared-reference")
        let second = entry(value: "forward", id: "shared-reference")
        var inertOverride = known
        inertOverride["future_guard"] = true
        let parsed = try decode(document(defaults: [known, second], overrides: [inertOverride]))
        XCTAssertEqual(parsed.defaults.count, 2)
        XCTAssertEqual(parsed.overrides, [.inert(reason: .unknownFields, recognizedInput: input())])
        XCTAssertEqual(parsed.status, .currentSchema)
    }

    func testUnknownFieldsAtEveryEntryLevelKeepRecognizedOwnershipAndExactBytes() throws {
        let paths = [["future_guard"], ["input", "future_guard"],
                     ["input", "pattern", "future_guard"], ["action", "future_guard"]]
        for path in paths {
            var unknown = entry()
            replace(&unknown, path: path, with: ["opaque": [true, false]])
            let data = try bytes(document(overrides: [unknown]))
            let parsed = try GestureConfigurationCodec.decode(data)
            XCTAssertEqual(parsed.status, .currentSchema)
            XCTAssertEqual(parsed.overrides, [.inert(reason: .unknownFields, recognizedInput: input())],
                           path.joined(separator: "."))
            XCTAssertEqual(parsed.reexport(), data)
            try assertError(.duplicateInput(layer: .overrides), object: document(overrides: [unknown, entry()]))
        }
    }

    func testUnknownDiscriminatorsAreInertWithReasonPrecedence() throws {
        let futureInputs = [
            entry(platform: "futureOS"), entry(surface: "futureSurface"),
            entry(family: "futurePattern", value: "opaque"),
            entry(family: "directionalStroke", value: ["left", "futureDirection"]),
            entry(value: "primary"), entry(family: "customTap", value: "triple"),
            entry(family: "discreteSwipe", value: "diagonal"),
        ]
        for future in futureInputs {
            let data = try bytes(document(overrides: [future]))
            let parsed = try GestureConfigurationCodec.decode(data)
            XCTAssertEqual(parsed.overrides, [.inert(reason: .unknownInput, recognizedInput: nil)])
            XCTAssertEqual(parsed.reexport(), data)
        }
        let unknownAction = entry(actionFamily: "futureActionFamily")
        XCTAssertEqual(try decode(document(overrides: [unknownAction])).overrides,
                       [.inert(reason: .unknownActionFamily, recognizedInput: input())])
        var both = entry(platform: "futureOS", actionFamily: "futureActionFamily")
        XCTAssertEqual(try decode(document(overrides: [both])).overrides,
                       [.inert(reason: .unknownInput, recognizedInput: nil)])
        both["future_guard"] = true
        XCTAssertEqual(try decode(document(overrides: [both])).overrides,
                       [.inert(reason: .unknownFields, recognizedInput: nil)])
        var knownInput = unknownAction
        knownInput["future_guard"] = true
        XCTAssertEqual(try decode(document(overrides: [knownInput])).overrides,
                       [.inert(reason: .unknownFields, recognizedInput: input())])
    }

    func testUnknownPatternFamilyRetainsOpaqueValuesButStillRequiresAValue() throws {
        let values: [Any] = [NSNull(), 7, true, "future", [], ["opaque", 4], ["future": ["nested": 2]]]
        for value in values {
            let data = try bytes(document(overrides: [entry(family: "futurePattern", value: value)]))
            let parsed = try GestureConfigurationCodec.decode(data)
            XCTAssertEqual(parsed.overrides, [.inert(reason: .unknownInput, recognizedInput: nil)])
            XCTAssertEqual(parsed.reexport(), data)
        }
        var missing = entry(family: "futurePattern")
        replace(&missing, path: ["input", "pattern", "value"], with: nil)
        try assertError(.invalidBinding, object: document(overrides: [missing]))
    }

    func testUnknownRootFieldWithholdsBothLayersAfterValidatingKnownPayload() throws {
        var root = document(defaults: [entry()], overrides: [entry(disabled: true)])
        root["future_activation_guard"] = ["enabled": false]
        let data = try bytes(root)
        let parsed = try GestureConfigurationCodec.decode(data)
        XCTAssertEqual(parsed.schemaVersion, 1)
        XCTAssertEqual(parsed.status, .unknownFields)
        XCTAssertTrue(parsed.defaults.isEmpty)
        XCTAssertTrue(parsed.overrides.isEmpty)
        XCTAssertEqual(parsed.reexport(), data)

        root["overrides"] = [entry(), entry()]
        try assertError(.duplicateInput(layer: .overrides), object: root)
        root["overrides"] = []
        root.removeValue(forKey: "defaults")
        try assertError(.invalidBinding, object: root)
        root["defaults"] = "not a layer"
        try assertError(.invalidBinding, object: root)
    }

    func testFutureSchemaDoesNotInterpretVersionOnePayloadOrDowngradeIt() throws {
        let raw = Data(" {\n \"future_field\": {\"shape\":true}, \"schema_version\": 9, \"defaults\": \"not-v1\", \"overrides\": null\n } ".utf8)
        let parsed = try GestureConfigurationCodec.decode(raw)
        XCTAssertEqual(parsed.schemaVersion, 9)
        XCTAssertEqual(parsed.status, .futureSchema)
        XCTAssertTrue(parsed.defaults.isEmpty)
        XCTAssertTrue(parsed.overrides.isEmpty)
        XCTAssertEqual(parsed.reexport(), raw)
        let headerOnly = Data("{\"schema_version\":2}".utf8)
        XCTAssertEqual(try GestureConfigurationCodec.decode(headerOnly).status, .futureSchema)
    }

    func testMalformedKnownBindingsRefuseEvenWhenUnknownSiblingsExist() throws {
        let missingPaths = [["input"], ["action"], ["disabled"], ["input", "platform"],
                            ["input", "surface"], ["input", "pattern"],
                            ["input", "pattern", "family"], ["input", "pattern", "value"],
                            ["action", "family"], ["action", "id"]]
        let wrongTypes: [([String], Any)] = [
            (["input"], []), (["action"], []), (["disabled"], 1), (["disabled"], "false"),
            (["input", "platform"], 1), (["input", "surface"], true),
            (["input", "pattern"], "extraButton"), (["input", "pattern", "family"], []),
            (["input", "pattern", "value"], ["middle"]),
            (["action", "family"], NSNull()), (["action", "id"], 7),
        ]
        for path in missingPaths {
            var invalid = entry()
            invalid["future_guard"] = true
            replace(&invalid, path: path, with: nil)
            try assertError(.invalidBinding, object: document(defaults: [invalid]))
        }
        for (path, value) in wrongTypes {
            var invalid = entry()
            invalid["future_guard"] = true
            replace(&invalid, path: path, with: value)
            try assertError(.invalidBinding, object: document(overrides: [invalid]))
        }
        for family in ["extraButton", "customTap", "discreteSwipe"] {
            for value in [NSNull(), 7, [], ["future": true]] as [Any] {
                var invalid = entry(family: family, value: value, actionFamily: "futureActionFamily")
                invalid["future_guard"] = true
                try assertError(.invalidBinding, object: document(defaults: [invalid]))
            }
        }
    }

    func testStrokeCanonicalBoundsApplyToKnownAndUnknownDirectionStrings() throws {
        let values: [Any] = [[], ["left", "up", "right", "down", "left"],
                             ["left", "left"], ["futureDirection", "futureDirection"],
                             ["left", 7], "left", NSNull()]
        for value in values {
            var invalid = entry(family: "directionalStroke", value: value)
            invalid["future_guard"] = true
            try assertError(.invalidBinding, object: document(defaults: [invalid]))
        }
        let maximum = try decode(document(defaults: [entry(
            family: "directionalStroke", value: ["left", "up", "right", "down"])]))
        XCTAssertEqual(maximum.defaults, [.binding(GestureBinding(
            input: input(pattern: .stroke(try GestureStroke(directions: [.left, .up, .right, .down]))),
            action: ActionRef(family: .keyboardAction, id: "unresolved-action")))])
        let futureMaximum = try decode(document(defaults: [entry(
            family: "directionalStroke", value: ["futureA", "futureB", "futureA", "futureB"])]))
        XCTAssertEqual(futureMaximum.defaults, [.inert(reason: .unknownInput, recognizedInput: nil)])
    }

    func testMalformedJSONAndInvalidHeadersHaveDistinctFixedErrors() throws {
        for raw in ["", "{", "{\"schema_version\" 1}", "{\"schema_version\":2} trailing", "[]", "null", "42", "\"root\""] {
            assertError(.invalidDocument, data: Data(raw.utf8))
        }
        for version in [NSNull(), true, "1", 0, -1, 1.5, []] as [Any] {
            var root = document()
            root["schema_version"] = version
            try assertError(.invalidSchemaVersion, object: root)
        }
        var missing = document()
        missing.removeValue(forKey: "schema_version")
        try assertError(.invalidSchemaVersion, object: missing)
        assertError(.invalidSchemaVersion, data: Data("{\"schema_version\":999999999999999999999999999999}".utf8))
        for key in ["defaults", "overrides"] {
            var root = document()
            root.removeValue(forKey: key)
            try assertError(.invalidBinding, object: root)
            root[key] = NSNull()
            try assertError(.invalidBinding, object: root)
        }
    }

    func testActionIDsUseUTF8ByteBudgetAndRejectEmptyWhitespaceAndControls() throws {
        XCTAssertEqual(GestureConfigurationCodec.maximumActionIDBytes, 256)
        let accepted = [String(repeating: "a", count: 256), String(repeating: "é", count: 128),
                        "cafe\u{0301}", "id with internal spaces"]
        for id in accepted {
            let parsed = try decode(document(defaults: [entry(id: id)]))
            guard case .binding(let binding) = try XCTUnwrap(parsed.defaults.first) else {
                return XCTFail("An unresolved valid identifier remains metadata")
            }
            XCTAssertTrue(binding.action.id.utf8.elementsEqual(id.utf8))
        }
        let refused = [String(repeating: "a", count: 257), String(repeating: "é", count: 129),
                       "", "   ", "\n\t", "safe\nunsafe", "safe\u{0000}unsafe", "safe\u{007F}unsafe"]
        for id in refused {
            try assertError(.invalidBinding, object: document(defaults: [entry(id: id)]))
            var inert = entry(actionFamily: "futureActionFamily", id: id)
            inert["future_guard"] = true
            try assertError(.invalidBinding, object: document(overrides: [inert]))
        }
    }

    func testEntryBudgetCountsBothLayersAndValidatesUnknownRootPayload() throws {
        XCTAssertEqual(GestureConfigurationCodec.maximumEntries, 256)
        let entries = distinctEntries(count: 257)
        let accepted = try decode(document(defaults: Array(entries.prefix(128)),
                                           overrides: Array(entries.dropFirst(128).prefix(128))))
        XCTAssertEqual(accepted.defaults.count + accepted.overrides.count, 256)
        try assertError(.tooManyEntries, object: document(defaults: Array(entries.prefix(128)),
                                                        overrides: Array(entries.dropFirst(128))))
        var unknown = document(defaults: entries)
        unknown["future_guard"] = true
        try assertError(.tooManyEntries, object: unknown)
        let future = try decode(document(defaults: entries, schemaVersion: 2))
        XCTAssertEqual(future.status, .futureSchema)
        XCTAssertTrue(future.defaults.isEmpty)
    }

    func testDocumentByteLimitIsInclusiveAndAppliesToFutureSchemas() throws {
        XCTAssertEqual(GestureConfigurationCodec.maximumDocumentBytes, 1_048_576)
        let prefix = "{\"schema_version\":2,\"opaque\":\""
        let suffix = "\"}"
        let available = 1_048_576 - prefix.utf8.count - suffix.utf8.count
        let atLimit = Data((prefix + String(repeating: "x", count: available) + suffix).utf8)
        XCTAssertEqual(atLimit.count, 1_048_576)
        let parsed = try GestureConfigurationCodec.decode(atLimit)
        XCTAssertEqual(parsed.status, .futureSchema)
        XCTAssertEqual(parsed.reexport(), atLimit)
        let overLimit = Data((prefix + String(repeating: "x", count: available + 1) + suffix).utf8)
        assertError(.documentTooLarge, data: overLimit)
    }

    func testStructuralDepthIncludesUnknownObjectsAndArraysWithoutScalarConversion() throws {
        XCTAssertEqual(GestureConfigurationCodec.maximumNestingDepth, 32)
        for arrays in [false, true] {
            let atLimit = nestedDocument(depth: 32, arrays: arrays)
            let parsed = try GestureConfigurationCodec.decode(atLimit)
            XCTAssertEqual(parsed.status, .futureSchema)
            XCTAssertEqual(parsed.reexport(), atLimit)
            assertError(.nestingTooDeep, data: nestedDocument(depth: 33, arrays: arrays))
        }
        let hugeInteger = String(repeating: "9", count: 10_000)
        let raw = Data(("{\"schema_version\":2,\"opaque\":[" + hugeInteger + ",1e1000000,-1e-1000000]}").utf8)
        XCTAssertEqual(try GestureConfigurationCodec.decode(raw).reexport(), raw)
        let currentUnknown = Data(("{\"schema_version\":1,\"defaults\":[],\"overrides\":[],\"opaque\":" + hugeInteger + "}").utf8)
        let parsed = try GestureConfigurationCodec.decode(currentUnknown)
        XCTAssertEqual(parsed.status, .unknownFields)
        XCTAssertEqual(parsed.reexport(), currentUnknown)
    }

    func testReexportPreservesWhitespaceKeyOrderUnicodeLexemesAndImmutableDataSnapshots() throws {
        let raw = """
          { "overrides" : [], "schema_version" : 1,
            "defaults" : [ { "disabled":false,
              "action":{"id":"caf\\u00e9","family":"keyboardAction"},
              "input":{"surface":"paneChrome","pattern":{"value":"middle","family":"extraButton"},"platform":"macOS"}
            } ] }

        """
        var supplied = Data(raw.utf8)
        let original = supplied
        let parsed = try GestureConfigurationCodec.decode(supplied)
        XCTAssertEqual(supplied, original)
        XCTAssertEqual(parsed.reexport(), original)
        supplied[0] = 0
        XCTAssertNotEqual(supplied, original)
        XCTAssertEqual(parsed.reexport(), original)
        var exported = parsed.reexport()
        exported[0] = 0
        XCTAssertEqual(parsed.reexport(), original)
        guard case .binding(let binding) = try XCTUnwrap(parsed.defaults.first) else {
            return XCTFail("The version-one fixture must remain inspectable")
        }
        XCTAssertTrue(binding.action.id.utf8.elementsEqual("caf\u{00E9}".utf8))
        XCTAssertEqual(GestureConfigurationCodec.currentSchemaVersion, 1)
    }

    func testDecodedDocumentSnapshotsExternallyAliasedInputBytes() throws {
        let original = Array("{ \"schema_version\":2, \"opaque\":\"long-enough-for-external-data-storage\" }".utf8)
        let independentCopy = Data(original)
        let pointer = UnsafeMutablePointer<UInt8>.allocate(capacity: original.count)
        original.withUnsafeBufferPointer { buffer in
            pointer.initialize(from: buffer.baseAddress!, count: buffer.count)
        }
        defer {
            pointer.deinitialize(count: original.count)
            pointer.deallocate()
        }
        do {
            let supplied = Data(bytesNoCopy: UnsafeMutableRawPointer(pointer), count: original.count,
                                deallocator: .none)
            let document = try GestureConfigurationCodec.decode(supplied)
            XCTAssertEqual(document.reexport(), independentCopy)
            pointer[1] = 10 // Change caller-owned whitespace through the external alias.
            XCTAssertNotEqual(supplied, independentCopy, "The alias must actually change the supplied Data")
            XCTAssertEqual(document.reexport(), independentCopy,
                           "An immutable inspection must own its original bytes, including externally backed input")
        }
    }

    private func distinctEntries(count: Int) -> [Object] {
        let directions = ["left", "right", "up", "down"]
        var result: [Object] = []
        for platform in ["macOS", "iOS", "iPadOS"] {
            for surface in ["paneChrome", "transcriptPadding", "shortcutPad"] {
                for first in directions {
                    for second in directions where second != first {
                        for third in directions where third != second {
                            result.append(entry(platform: platform, surface: surface,
                                                family: "directionalStroke", value: [first, second, third]))
                            if result.count == count { return result }
                        }
                    }
                }
            }
        }
        return result
    }

    private func nestedDocument(depth: Int, arrays: Bool) -> Data {
        var value = "0"
        for _ in 1..<depth {
            value = arrays ? "[\(value)]" : "{\"next\":\(value)}"
        }
        return Data("{\"schema_version\":2,\"future\":\(value)}".utf8)
    }
}
