import Foundation
import GestureContract
import XCTest

final class GestureConfigurationEditorTests: XCTestCase {
    private typealias Object = [String: Any]

    private func input(platform: GesturePlatform = .macOS, surface: GestureSurface = .paneChrome,
                       pattern: GesturePattern = .button(.middle)) -> GestureInput {
        GestureInput(platform: platform, surface: surface, pattern: pattern)
    }

    private func binding(_ key: GestureInput, id: String = "unresolved-action",
                         family: ActionRef.Family = .keyboardAction,
                         disabled: Bool = false) -> GestureBinding {
        GestureBinding(input: key, action: ActionRef(family: family, id: id), disabled: disabled)
    }

    private func entry(id: String = "unresolved-action") -> Object {
        ["input": ["platform": "macOS", "surface": "paneChrome",
                   "pattern": ["family": "extraButton", "value": "middle"]],
         "action": ["family": "keyboardAction", "id": id], "disabled": false]
    }

    private func decode(defaults: [Object] = [], overrides: [Object] = [],
                        rootFields: Object = [:]) throws -> GestureConfigurationDocument {
        var object: Object = ["schema_version": 1, "defaults": defaults, "overrides": overrides]
        for (key, value) in rootFields { object[key] = value }
        return try GestureConfigurationCodec.decode(JSONSerialization.data(withJSONObject: object))
    }

    private func decode(_ json: String) throws -> GestureConfigurationDocument {
        try GestureConfigurationCodec.decode(Data(json.utf8))
    }

    private func bindings(_ entries: [GestureConfigurationEntry], file: StaticString = #filePath,
                          line: UInt = #line) -> [GestureBinding] {
        entries.compactMap { entry in
            guard case .binding(let value) = entry else {
                XCTFail("This fixture must contain only recognized bindings", file: file, line: line)
                return nil
            }
            return value
        }
    }

    private func assertError(_ expected: GestureConfigurationEditorError,
                             in document: GestureConfigurationDocument? = nil,
                             file: StaticString = #filePath, line: UInt = #line,
                             operation: () throws -> GestureConfigurationDocument) {
        let original = document?.reexport()
        let defaults = document?.defaults
        let overrides = document?.overrides
        XCTAssertThrowsError(try operation(), file: file, line: line) { error in
            XCTAssertEqual(error as? GestureConfigurationEditorError, expected, file: file, line: line)
        }
        XCTAssertEqual(document?.reexport(), original, file: file, line: line)
        XCTAssertEqual(document?.defaults, defaults, file: file, line: line)
        XCTAssertEqual(document?.overrides, overrides, file: file, line: line)
    }

    private func assertAllEditsRefuse(_ expected: GestureConfigurationEditorError,
                                     document: GestureConfigurationDocument,
                                     file: StaticString = #filePath, line: UInt = #line) {
        let occupied = input()
        let unrelated = input(platform: .iPadOS, surface: .shortcutPad, pattern: .tap(.double))
        assertError(expected, in: document, file: file, line: line) {
            try GestureConfigurationEditor.setOverride(binding(unrelated), in: document, mode: .insert)
        }
        assertError(expected, in: document, file: file, line: line) {
            try GestureConfigurationEditor.setOverride(binding(occupied), in: document, mode: .replace)
        }
        assertError(expected, in: document, file: file, line: line) {
            try GestureConfigurationEditor.disable(occupied, in: document)
        }
        assertError(expected, in: document, file: file, line: line) {
            try GestureConfigurationEditor.resetOverride(for: unrelated, in: document)
        }
    }

    func testCreateEmitsFlatV1WireSchemaForEveryFamilyPlatformAndSurface() throws {
        let patterns: [(GesturePattern, String, Any)] = [
            (.stroke(try GestureStroke(directions: [.left, .up])), "directionalStroke", ["left", "up"]),
            (.button(.back), "extraButton", "back"),
            (.tap(.longPress), "customTap", "longPress"),
            (.swipe(.down), "discreteSwipe", "down"),
        ]
        var authored: [GestureBinding] = []
        var expectedPatterns: [(String, Any)] = []
        for platform in GesturePlatform.allCases {
            for surface in GestureSurface.allCases {
                for (pattern, family, value) in patterns {
                    authored.append(binding(input(platform: platform, surface: surface, pattern: pattern),
                                            id: "unregistered-\(authored.count)",
                                            family: .mobileRootDestination, disabled: authored.count.isMultiple(of: 2)))
                    expectedPatterns.append((family, value))
                }
            }
        }
        let sourceBindings = authored
        let document = try GestureConfigurationEditor.create(defaults: authored, overrides: [])
        XCTAssertEqual(document.schemaVersion, 1)
        XCTAssertEqual(document.status, .currentSchema)
        XCTAssertEqual(bindings(document.defaults), authored)
        XCTAssertTrue(document.overrides.isEmpty)
        XCTAssertEqual(authored, sourceBindings)
        XCTAssertEqual(authored.count, 36)
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: document.reexport()) as? Object)
        XCTAssertEqual(Set(root.keys), Set(["schema_version", "defaults", "overrides"]))
        XCTAssertEqual(root["schema_version"] as? Int, 1)
        let wire = try XCTUnwrap(root["defaults"] as? [Object])
        XCTAssertEqual((root["overrides"] as? [Object])?.count, 0)
        XCTAssertEqual(wire.count, authored.count)
        for (index, object) in wire.enumerated() {
            XCTAssertEqual(Set(object.keys), Set(["input", "action", "disabled"]))
            let key = try XCTUnwrap(object["input"] as? Object)
            XCTAssertEqual(Set(key.keys), Set(["platform", "surface", "pattern"]))
            XCTAssertEqual(key["platform"] as? String, authored[index].input.platform.rawValue)
            XCTAssertEqual(key["surface"] as? String, authored[index].input.surface.rawValue)
            let pattern = try XCTUnwrap(key["pattern"] as? Object)
            XCTAssertEqual(Set(pattern.keys), Set(["family", "value"]))
            XCTAssertEqual(pattern["family"] as? String, expectedPatterns[index].0)
            if let directions = expectedPatterns[index].1 as? [String] {
                XCTAssertEqual(pattern["value"] as? [String], directions)
            } else {
                XCTAssertEqual(pattern["value"] as? String, expectedPatterns[index].1 as? String)
            }
            let action = try XCTUnwrap(object["action"] as? Object)
            XCTAssertEqual(Set(action.keys), Set(["family", "id"]))
            XCTAssertEqual(action["family"] as? String, "mobileRootDestination")
            XCTAssertEqual(action["id"] as? String, authored[index].action.id)
            XCTAssertEqual(object["disabled"] as? Bool, authored[index].disabled)
        }
        let reloaded = try GestureConfigurationCodec.decode(document.reexport())
        XCTAssertEqual(reloaded.defaults, document.defaults)
        XCTAssertEqual(reloaded.reexport(), document.reexport())

        // Synthesized GestureBinding Codable is a different format, even with a v1 envelope.
        struct SynthesizedEnvelope: Encodable {
            let schema_version = 1
            let defaults: [GestureBinding]
            let overrides: [GestureBinding] = []
        }
        let synthesized = try JSONEncoder().encode(SynthesizedEnvelope(defaults: authored))
        XCTAssertThrowsError(try GestureConfigurationCodec.decode(synthesized)) { error in
            XCTAssertEqual(error as? GestureConfigurationCodecError, .invalidBinding)
        }
    }

    func testInsertRequiresAbsenceInBothLayersAndUsesTheFullInputKey() throws {
        let inherited = binding(input(), id: "inherited")
        let disabled = binding(input(pattern: .button(.back)), id: "disabled", disabled: true)
        let source = try GestureConfigurationEditor.create(defaults: [inherited], overrides: [disabled])
        let originalBytes = source.reexport()
        for key in [inherited.input, disabled.input] {
            assertError(.occupiedInput, in: source) {
                try GestureConfigurationEditor.setOverride(binding(key, id: "insert"), in: source, mode: .insert)
            }
        }
        let distinctKeys = [input(platform: .iOS), input(surface: .shortcutPad), input(pattern: .tap(.single))]
        var edited = source
        var expected = [disabled]
        for key in distinctKeys {
            let newBinding = binding(key, id: "same-action-is-allowed")
            edited = try GestureConfigurationEditor.setOverride(newBinding, in: edited, mode: .insert)
            expected.append(newBinding)
            XCTAssertEqual(bindings(edited.defaults), [inherited])
            XCTAssertEqual(bindings(edited.overrides), expected)
        }
        XCTAssertEqual(source.reexport(), originalBytes)
        XCTAssertEqual(bindings(source.overrides), [disabled])
    }

    func testReplacePreservesOrderAndSnapshotsAndRefusesUnboundInputs() throws {
        let inherited = binding(input(), id: "default")
        let other = binding(input(pattern: .tap(.single)), id: "other")
        let winner = binding(inherited.input, id: "old-override")
        let tail = binding(input(pattern: .swipe(.right)), id: "tail", disabled: true)
        let source = try GestureConfigurationEditor.create(defaults: [inherited], overrides: [other, winner, tail])
        let sourceBytes = source.reexport()
        let replacement = binding(inherited.input, id: "new-override", family: .keyboardCommand)
        let replaced = try GestureConfigurationEditor.setOverride(replacement, in: source, mode: .replace)
        XCTAssertEqual(bindings(replaced.defaults), [inherited])
        XCTAssertEqual(bindings(replaced.overrides), [other, replacement, tail])
        let defaultOnly = try GestureConfigurationEditor.create(defaults: [inherited], overrides: [other])
        let appended = try GestureConfigurationEditor.setOverride(replacement, in: defaultOnly, mode: .replace)
        XCTAssertEqual(bindings(appended.overrides), [other, replacement])
        assertError(.unboundInput, in: source) {
            try GestureConfigurationEditor.setOverride(binding(input(platform: .iPadOS)), in: source, mode: .replace)
        }
        assertError(.invalidConfiguration(.invalidBinding), in: source) {
            try GestureConfigurationEditor.setOverride(binding(inherited.input, id: "\n"), in: source, mode: .replace)
        }
        XCTAssertEqual(source.reexport(), sourceBytes)
        XCTAssertEqual(bindings(source.overrides), [other, winner, tail])
        XCTAssertEqual(bindings(replaced.overrides), [other, replacement, tail])
    }

    func testDisableWritesSuppressionInsteadOfResettingToInheritedDefault() throws {
        let inherited = binding(input(), id: "inherited")
        let source = try GestureConfigurationEditor.create(defaults: [inherited], overrides: [])
        let originalBytes = source.reexport()
        let prior = try GestureBindingResolver(defaults: bindings(source.defaults), overrides: [])
        XCTAssertEqual(prior.resolve(inherited.input) { _, _ in nil }, .candidate(inherited.action))
        let disabled = try GestureConfigurationEditor.disable(inherited.input, in: source)
        XCTAssertEqual(bindings(disabled.defaults), [inherited])
        XCTAssertEqual(bindings(disabled.overrides), [binding(inherited.input, id: "inherited", disabled: true)])
        let resolver = try GestureBindingResolver(defaults: bindings(disabled.defaults),
                                                  overrides: bindings(disabled.overrides))
        var calls = 0
        XCTAssertEqual(resolver.resolve(inherited.input) { _, _ in calls += 1; return nil },
                       .unavailable(.disabledBinding))
        XCTAssertEqual(calls, 0, "A disabled override must suppress even an eligible default")
        XCTAssertEqual(source.reexport(), originalBytes)
        XCTAssertTrue(source.overrides.isEmpty)
    }

    func testDisableCopiesWinningOverrideActionAndRetainsOtherEntries() throws {
        let inherited = binding(input(), id: "default")
        let before = binding(input(pattern: .tap(.double)), id: "before")
        let winner = binding(input(), id: "winner", family: .keyboardCommand)
        let after = binding(input(pattern: .swipe(.left)), id: "after")
        let source = try GestureConfigurationEditor.create(defaults: [inherited], overrides: [before, winner, after])
        let disabled = try GestureConfigurationEditor.disable(winner.input, in: source)
        let expected = binding(winner.input, id: "winner", family: .keyboardCommand, disabled: true)
        XCTAssertEqual(bindings(disabled.overrides), [before, expected, after])
        XCTAssertEqual(bindings(disabled.defaults), [inherited])
        let repeatDisable = try GestureConfigurationEditor.disable(winner.input, in: disabled)
        XCTAssertEqual(repeatDisable.reexport(), disabled.reexport())
        assertError(.unboundInput, in: source) {
            try GestureConfigurationEditor.disable(input(platform: .iPadOS), in: source)
        }
        XCTAssertEqual(bindings(source.overrides), [before, winner, after])
    }

    func testResetRemovesOnlyExactOverrideAndRestoresCallerCheckedInheritance() throws {
        let inherited = binding(input(), id: "default")
        let unrelated = binding(input(platform: .iOS), id: "mobile")
        let disabled = binding(input(), id: "override", disabled: true)
        let tail = binding(input(surface: .transcriptPadding), id: "tail")
        let source = try GestureConfigurationEditor.create(defaults: [inherited], overrides: [unrelated, disabled, tail])
        let sourceBytes = source.reexport()
        let reset = try GestureConfigurationEditor.resetOverride(for: inherited.input, in: source)
        XCTAssertEqual(bindings(reset.defaults), [inherited])
        XCTAssertEqual(bindings(reset.overrides), [unrelated, tail])
        let resolver = try GestureBindingResolver(defaults: bindings(reset.defaults), overrides: bindings(reset.overrides))
        var seenInputs: [GestureInput] = []
        var seenActions: [ActionRef] = []
        XCTAssertEqual(resolver.resolve(inherited.input) { key, action in
            seenInputs.append(key); seenActions.append(action); return nil
        }, .candidate(inherited.action))
        XCTAssertEqual(seenInputs, [inherited.input])
        XCTAssertEqual(seenActions, [inherited.action])
        XCTAssertEqual(source.reexport(), sourceBytes)
        XCTAssertEqual(bindings(source.overrides), [unrelated, disabled, tail])
    }

    func testAbsentOverrideResetPreservesExactImportedBytesAfterAudit() throws {
        let raw = " { \"overrides\" : [ ], \"defaults\" : [ ], \"schema_version\" : 1 } \n"
        let source = try decode(raw)
        let reset = try GestureConfigurationEditor.resetOverride(for: input(), in: source)
        XCTAssertEqual(reset.reexport(), Data(raw.utf8))
        XCTAssertEqual(source.reexport(), Data(raw.utf8))
        var exported = reset.reexport()
        exported[0] = 0x0A
        XCTAssertNotEqual(exported, reset.reexport())
        XCTAssertEqual(source.reexport(), Data(raw.utf8))
    }

    func testFutureSchemasAndUnknownRootFieldsRefuseEvenUnrelatedNoOpReset() throws {
        let future = try decode(#"{"schema_version":2,"future_guard":{"keep":true}}"#)
        XCTAssertEqual(future.status, .futureSchema)
        XCTAssertTrue(future.defaults.isEmpty)
        assertAllEditsRefuse(.futureSchema, document: future)
        let unknownRoot = try decode(defaults: [entry()], rootFields: ["future_guard": ["keep": true]])
        XCTAssertEqual(unknownRoot.status, .unknownFields)
        XCTAssertTrue(unknownRoot.defaults.isEmpty)
        assertAllEditsRefuse(.unknownRootFields, document: unknownRoot)
    }

    func testInertEntriesRefuseAllEditsInsteadOfDroppingUnknownOverrides() throws {
        var unknownField = entry(); unknownField["future_guard"] = ["keep": true]
        var unknownInput = entry()
        var key = try XCTUnwrap(unknownInput["input"] as? Object)
        key["platform"] = "future-platform"; unknownInput["input"] = key
        var unknownAction = entry()
        unknownAction["action"] = ["family": "future-action", "id": "guard"]
        let fixtures: [(Object, GestureConfigurationInertReason, GestureInput?)] = [
            (unknownField, .unknownFields, input()),
            (unknownInput, .unknownInput, nil),
            (unknownAction, .unknownActionFamily, input()),
        ]
        for (opaque, reason, recognized) in fixtures {
            for inDefaults in [true, false] {
                let source = try decode(defaults: inDefaults ? [opaque] : [entry(id: "eligible-default")],
                                        overrides: inDefaults ? [] : [opaque])
                XCTAssertEqual(source.status, .currentSchema)
                let layer = inDefaults ? source.defaults : source.overrides
                XCTAssertEqual(layer, [.inert(reason: reason, recognizedInput: recognized)])
                assertAllEditsRefuse(.inertEntries, document: source)
            }
        }
    }

    func testDuplicateRawRootActionAndInputMembersRefuseInBothOrdersBeforeEditing() throws {
        let knownInput = #"{"platform":"macOS","surface":"paneChrome","pattern":{"family":"extraButton","value":"middle"}}"#
        let guardedInput = #"{"platform":"macOS","surface":"paneChrome","pattern":{"family":"extraButton","value":"middle"},"future_guard":true}"#
        let knownAction = #"{"family":"keyboardAction","id":"known"}"#
        let guardedAction = #"{"family":"keyboardAction","id":"known","future_guard":true}"#
        let known = "{\"input\":\(knownInput),\"action\":\(knownAction),\"disabled\":false}"
        let guarded = "{\"input\":\(knownInput),\"action\":\(guardedAction),\"disabled\":false}"
        for guardFirst in [false, true] {
            let actions = guardFirst ? [guardedAction, knownAction] : [knownAction, guardedAction]
            let inputs = guardFirst ? [guardedInput, knownInput] : [knownInput, guardedInput]
            let roots = guardFirst ? [guarded, known] : [known, guarded]
            let duplicateAction = "{\"input\":\(knownInput),\"action\":\(actions[0]),\"action\":\(actions[1]),\"disabled\":false}"
            let duplicateInput = "{\"input\":\(inputs[0]),\"input\":\(inputs[1]),\"action\":\(knownAction),\"disabled\":false}"
            let rawDocuments = [
                "{\"schema_version\":1,\"defaults\":[\(roots[0])],\"defaults\":[\(roots[1])],\"overrides\":[]}",
                "{\"schema_version\":1,\"defaults\":[],\"overrides\":[\(duplicateAction)]}",
                "{\"schema_version\":1,\"defaults\":[],\"overrides\":[\(duplicateInput)]}",
            ]
            for raw in rawDocuments {
                let source = try decode(raw)
                XCTAssertEqual(source.reexport(), Data(raw.utf8))
                assertAllEditsRefuse(.duplicateMember, document: source)
            }
        }
        // Duplicate auditing must precede schema/root editability too.
        for raw in [#"{"schema_version":2,"guard":true,"guard":false}"#,
                    #"{"schema_version":1,"defaults":[],"overrides":[],"guard":true,"guard":false}"#] {
            assertAllEditsRefuse(.duplicateMember, document: try decode(raw))
        }
    }

    func testEscapedMemberAliasesAreDuplicatesButQuotedMemberLookalikesAreValues() throws {
        let aliases = [
            #"{"schema_version":1,"defaults":[],"default\u0073":[],"overrides":[]}"#,
            #"{"schema_version":1,"defaults":[{"input":{"platform":"macOS","\u0070latform":"macOS","surface":"paneChrome","pattern":{"family":"extraButton","value":"middle"}},"action":{"family":"keyboardAction","id":"one"},"disabled":false}],"overrides":[]}"#,
            #"{"schema_version":1,"defaults":[{"input":{"platform":"macOS","surface":"paneChrome","pattern":{"family":"extraButton","value":"middle"}},"action":{"family":"keyboardAction","id":"one","\u0069d":"two"},"disabled":false}],"overrides":[]}"#,
        ]
        for raw in aliases { assertAllEditsRefuse(.duplicateMember, document: try decode(raw)) }
        let stringValue = #"id:{"id":"one","id":"two"} literal\u0061 : [ ] \"#
        let source = try decode(defaults: [entry(id: stringValue)])
        let reset = try GestureConfigurationEditor.resetOverride(for: input(), in: source)
        XCTAssertEqual(reset.reexport(), source.reexport())
        let replacement = binding(input(), id: stringValue, family: .keyboardCommand)
        let edited = try GestureConfigurationEditor.setOverride(replacement, in: source, mode: .replace)
        XCTAssertEqual(bindings(edited.overrides), [replacement])
        XCTAssertEqual(bindings(try GestureConfigurationCodec.decode(edited.reexport()).overrides), [replacement])
    }

    func testDiscardedTooDeepDuplicateBranchesCannotBeDroppedByNoOpReset() throws {
        let deep = String(repeating: "[", count: 40) + "null" + String(repeating: "]", count: 40)
        let values = [["null", deep], [deep, "null"]]
        var acceptedOrders = 0
        for pair in values {
            let raw = "{\"schema_version\":1,\"defaults\":[],\"overrides\":[],\"opaque\":\(pair[0]),\"opaque\":\(pair[1])}"
            let source: GestureConfigurationDocument
            do { source = try decode(raw) }
            catch let error as GestureConfigurationCodecError {
                XCTAssertEqual(error, .nestingTooDeep)
                continue
            }
            acceptedOrders += 1
            let original = source.reexport()
            XCTAssertThrowsError(try GestureConfigurationEditor.resetOverride(for: input(), in: source)) { error in
                let verdict = error as? GestureConfigurationEditorError
                XCTAssertTrue(verdict == .duplicateMember || verdict == .invalidConfiguration(.nestingTooDeep),
                              "Audit must refuse the original discarded branch before root/no-op handling")
            }
            XCTAssertEqual(source.reexport(), original)
            XCTAssertEqual(source.reexport(), Data(raw.utf8))
        }
        XCTAssertGreaterThanOrEqual(acceptedOrders, 1, "Deliver a hidden branch through the actual inspection codec")
    }

    func testOpaqueHugeNumbersDoNotChangeAuditRefusalIntoNumericParsingFailure() throws {
        let hugeInteger = String(repeating: "9", count: 400)
        for value in [hugeInteger, "1e99999", "-1e99999"] {
            let future = try decode("{\"schema_version\":2,\"opaque\":\(value)}")
            assertAllEditsRefuse(.futureSchema, document: future)
            let unknownRoot = try decode("{\"schema_version\":1,\"defaults\":[],\"overrides\":[],\"opaque\":\(value)}")
            assertAllEditsRefuse(.unknownRootFields, document: unknownRoot)
        }
    }

    func testCreateRejectsSameLayerOwnershipButAllowsCrossLayerAndSharedActions() throws {
        let first = binding(input(), id: "shared")
        let conflicting = binding(first.input, id: "different", disabled: true)
        for duplicate in [first, conflicting] {
            assertError(.invalidConfiguration(.duplicateInput(layer: .defaults))) {
                try GestureConfigurationEditor.create(defaults: [first, duplicate], overrides: [])
            }
            assertError(.invalidConfiguration(.duplicateInput(layer: .overrides))) {
                try GestureConfigurationEditor.create(defaults: [], overrides: [first, duplicate])
            }
        }
        let other = binding(input(pattern: .tap(.single)), id: "shared")
        let allowed = try GestureConfigurationEditor.create(defaults: [first, other], overrides: [conflicting])
        XCTAssertEqual(bindings(allowed.defaults), [first, other])
        XCTAssertEqual(bindings(allowed.overrides), [conflicting])
    }

    private func distinctBindings() throws -> [GestureBinding] {
        var result: [GestureBinding] = []
        for platform in GesturePlatform.allCases {
            for surface in GestureSurface.allCases {
                for a in GestureDirection.allCases {
                    for b in GestureDirection.allCases where b != a {
                        for c in GestureDirection.allCases where c != b {
                            let stroke = try GestureStroke(directions: [a, b, c])
                            result.append(binding(input(platform: platform, surface: surface, pattern: .stroke(stroke))))
                        }
                    }
                }
            }
        }
        return result
    }

    func testCombinedEntryBudgetAccepts256AndRejects257Transactionally() throws {
        let fixtures = try distinctBindings()
        XCTAssertEqual(Set(fixtures.map(\.input)).count, 324)
        let defaults = Array(fixtures.prefix(128))
        let overrides = Array(fixtures[128..<256])
        let source = try GestureConfigurationEditor.create(defaults: defaults, overrides: overrides)
        XCTAssertEqual(source.defaults.count + source.overrides.count, 256)
        XCTAssertEqual(bindings(source.defaults), defaults)
        XCTAssertEqual(bindings(source.overrides), overrides)
        assertError(.invalidConfiguration(.tooManyEntries)) {
            try GestureConfigurationEditor.create(defaults: defaults, overrides: Array(fixtures[128..<257]))
        }
        assertError(.invalidConfiguration(.tooManyEntries), in: source) {
            try GestureConfigurationEditor.setOverride(fixtures[256], in: source, mode: .insert)
        }
        assertError(.invalidConfiguration(.tooManyEntries), in: source) {
            try GestureConfigurationEditor.setOverride(binding(fixtures[0].input, id: "replacement"),
                                                       in: source, mode: .replace)
        }
        let replaced = try GestureConfigurationEditor.setOverride(binding(fixtures[128].input, id: "replacement"),
                                                                 in: source, mode: .replace)
        XCTAssertEqual(replaced.defaults.count + replaced.overrides.count, 256)
        XCTAssertEqual(bindings(replaced.overrides).first?.action.id, "replacement")
        XCTAssertEqual(bindings(source.overrides), overrides)
    }

    func testActionIDBudgetUsesUTF8BytesAndRefusalsKeepTheOriginalDocument() throws {
        let source = try GestureConfigurationEditor.create(defaults: [binding(input(), id: "original")], overrides: [])
        for valid in [String(repeating: "a", count: 256), String(repeating: "é", count: 128)] {
            XCTAssertEqual(valid.utf8.count, 256)
            let created = try GestureConfigurationEditor.create(defaults: [binding(input(), id: valid)], overrides: [])
            XCTAssertEqual(bindings(created.defaults).first?.action.id, valid)
            let edited = try GestureConfigurationEditor.setOverride(binding(input(), id: valid), in: source, mode: .replace)
            XCTAssertEqual(bindings(edited.overrides).first?.action.id, valid)
        }
        for invalid in ["", " \t ", "line\nbreak", "control\u{7F}", String(repeating: "a", count: 257),
                        String(repeating: "é", count: 129)] {
            assertError(.invalidConfiguration(.invalidBinding)) {
                try GestureConfigurationEditor.create(defaults: [binding(input(), id: invalid)], overrides: [])
            }
            assertError(.invalidConfiguration(.invalidBinding), in: source) {
                try GestureConfigurationEditor.setOverride(binding(input(), id: invalid), in: source, mode: .replace)
            }
        }
        XCTAssertEqual(bindings(source.defaults).first?.action.id, "original")
        XCTAssertTrue(source.overrides.isEmpty)
    }

    func testExactDocumentByteBoundaryNoOpAndMutationPreserveOriginalSnapshot() throws {
        let prefix = Data(#"{"schema_version":1,"defaults":[],"overrides":[]}"#.utf8)
        let data = prefix + Data(repeating: 0x20, count: 1_048_576 - prefix.count)
        XCTAssertEqual(data.count, 1_048_576)
        let source = try GestureConfigurationCodec.decode(data)
        let reset = try GestureConfigurationEditor.resetOverride(for: input(), in: source)
        XCTAssertEqual(reset.reexport(), data)
        let inserted = try GestureConfigurationEditor.setOverride(binding(input()), in: source, mode: .insert)
        XCTAssertEqual(bindings(inserted.overrides), [binding(input())])
        XCTAssertLessThan(inserted.reexport().count, data.count)
        XCTAssertEqual(source.reexport(), data)
        XCTAssertTrue(source.overrides.isEmpty)
    }
}
