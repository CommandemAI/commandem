import Foundation
import GestureContract
import XCTest

/// Public format authoring and caller-authored fixture reloads. These controls
/// do not certify a production writer, activation, registry, or device input.
final class MobileGestureConfigurationEditorTests: XCTestCase {
    func testCreateExportsFlatAllFamilyCrossPlatformDocumentAndReloadsRealFile() throws {
        let defaults = [
            GestureBinding(input: GestureInput(platform: .macOS, surface: .paneChrome,
                                               pattern: .stroke(try GestureStroke(directions: [.left, .up]))),
                           action: ActionRef(family: .keyboardCommand, id: "previousTab")),
            GestureBinding(input: GestureInput(platform: .iPadOS, surface: .shortcutPad, pattern: .button(.back)),
                           action: ActionRef(family: .mobileRootDestination, id: "fleet")),
            GestureBinding(input: mobileTap(), action: ActionRef(family: .keyboardAction, id: "fleet")),
            GestureBinding(input: GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .swipe(.up)),
                           action: ActionRef(family: .mobileRootDestination, id: "roadmap")),
        ]
        let overrides = [GestureBinding(input: mobileTap(),
                                        action: ActionRef(family: .mobileRootDestination, id: "status"), disabled: true)]
        let document = try GestureConfigurationEditor.create(defaults: defaults, overrides: overrides)
        let bytes = document.reexport()
        XCTAssertEqual(document.schemaVersion, GestureConfigurationCodec.currentSchemaVersion)
        XCTAssertEqual(document.status, .currentSchema)
        XCTAssertEqual(document.defaults, defaults.map(GestureConfigurationEntry.binding))
        XCTAssertEqual(document.overrides, overrides.map(GestureConfigurationEntry.binding))
        XCTAssertEqual(Set(defaults.map(\.input.family)), Set(GestureFamily.allCases))
        XCTAssertEqual(try GestureConfigurationEditor.create(defaults: defaults, overrides: overrides).reexport(), bytes)

        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: bytes) as? [String: Any])
        XCTAssertEqual(Set(root.keys), ["schema_version", "defaults", "overrides"])
        XCTAssertEqual(root["schema_version"] as? Int, 1)
        let wire = try XCTUnwrap(root["defaults"] as? [[String: Any]])
        XCTAssertEqual(wire.count, 4)
        let families = ["directionalStroke", "extraButton", "customTap", "discreteSwipe"]
        for (index, entry) in wire.enumerated() {
            XCTAssertEqual(Set(entry.keys), ["input", "action", "disabled"])
            let input = try XCTUnwrap(entry["input"] as? [String: Any])
            XCTAssertEqual(Set(input.keys), ["platform", "surface", "pattern"])
            XCTAssertEqual(input["platform"] as? String, defaults[index].input.platform.rawValue)
            XCTAssertEqual(input["surface"] as? String, defaults[index].input.surface.rawValue)
            let pattern = try XCTUnwrap(input["pattern"] as? [String: Any])
            XCTAssertEqual(Set(pattern.keys), ["family", "value"])
            XCTAssertEqual(pattern["family"] as? String, families[index])
            let action = try XCTUnwrap(entry["action"] as? [String: Any])
            XCTAssertEqual(Set(action.keys), ["family", "id"])
            XCTAssertEqual(action["family"] as? String, defaults[index].action.family.rawValue)
            XCTAssertEqual(action["id"] as? String, defaults[index].action.id)
            XCTAssertEqual(entry["disabled"] as? Bool, false)
        }
        let patterns = try wire.map { try XCTUnwrap(($0["input"] as? [String: Any])?["pattern"] as? [String: Any]) }
        XCTAssertEqual(patterns[0]["value"] as? [String], ["left", "up"])
        XCTAssertEqual(patterns[1]["value"] as? String, "back")
        XCTAssertEqual(patterns[2]["value"] as? String, "single")
        XCTAssertEqual(patterns[3]["value"] as? String, "up")
        let directory = try fixtureDirectory()
        let loaded = try authoredReload(document, at: directory.appendingPathComponent("created.json"), in: directory)
        XCTAssertEqual(loaded.defaults, document.defaults)
        XCTAssertEqual(loaded.overrides, document.overrides)
        XCTAssertEqual(loaded.reexport(), bytes)
    }

    func testInsertReplaceRequireExplicitOccupancyAndPreserveExactKeysAndOrder() throws {
        let base = GestureBinding(input: mobileTap(), action: rootAction("status"))
        let foreign = GestureBinding(input: mobileTap(platform: .iPadOS), action: rootAction("fleet"))
        let otherSurface = GestureBinding(input: mobileTap(surface: .paneChrome), action: rootAction("roadmap"))
        let original = try GestureConfigurationEditor.create(defaults: [base, foreign, otherSurface], overrides: [])
        let originalBytes = original.reexport()
        let replacement = GestureBinding(input: base.input, action: rootAction("chat"))
        assertEditorError(.occupiedInput) {
            try GestureConfigurationEditor.setOverride(replacement, in: original, mode: .insert)
        }
        let fresh = GestureBinding(input: GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .tap(.double)),
                                   action: rootAction("missions"))
        assertEditorError(.unboundInput) {
            try GestureConfigurationEditor.setOverride(fresh, in: original, mode: .replace)
        }
        let replaced = try GestureConfigurationEditor.setOverride(replacement, in: original, mode: .replace)
        let inserted = try GestureConfigurationEditor.setOverride(fresh, in: replaced, mode: .insert)
        let disabledFresh = GestureBinding(input: fresh.input, action: fresh.action, disabled: true)
        let edited = try GestureConfigurationEditor.setOverride(disabledFresh, in: inserted, mode: .replace)
        assertEditorError(.occupiedInput) {
            try GestureConfigurationEditor.setOverride(fresh, in: edited, mode: .insert)
        }
        XCTAssertEqual(edited.defaults, original.defaults)
        XCTAssertEqual(edited.overrides, [.binding(replacement), .binding(disabledFresh)])
        XCTAssertEqual(original.reexport(), originalBytes)
        XCTAssertTrue(original.overrides.isEmpty)
        XCTAssertEqual(replaced.overrides, [.binding(replacement)])
        let resolver = try resolver(edited)
        XCTAssertEqual(resolver.resolve(base.input, eligibility: { _, _ in nil }), .candidate(rootAction("chat")))
        XCTAssertEqual(resolver.resolve(foreign.input, eligibility: { _, _ in nil }), .candidate(foreign.action))
        XCTAssertEqual(resolver.resolve(otherSurface.input, eligibility: { _, _ in nil }), .candidate(otherSurface.action))
        let directory = try fixtureDirectory()
        XCTAssertEqual(try authoredReload(edited, at: directory.appendingPathComponent("edits.json"), in: directory).overrides,
                       edited.overrides)
    }

    func testDisableRetainsWinningActionAndResetRestoresDefaultWithCallerEligibility() throws {
        let base = GestureBinding(input: mobileTap(), action: rootAction("status"))
        let unrelated = GestureBinding(input: mobileTap(platform: .iPadOS), action: rootAction("fleet"))
        let chosen = GestureBinding(input: base.input, action: ActionRef(family: .keyboardCommand, id: "status"))
        let original = try GestureConfigurationEditor.create(defaults: [base, unrelated], overrides: [chosen])
        let originalBytes = original.reexport()
        let disabled = try GestureConfigurationEditor.disable(base.input, in: original)
        XCTAssertEqual(disabled.overrides, [.binding(GestureBinding(input: base.input, action: chosen.action, disabled: true))])
        var calls = 0
        let disabledResult = try resolver(disabled).resolve(base.input, eligibility: { _, _ in
            calls += 1
            return nil
        })
        XCTAssertEqual(disabledResult, .unavailable(.disabledBinding))
        XCTAssertEqual(calls, 0, "Disabled must suppress the default before caller eligibility")
        let reset = try GestureConfigurationEditor.resetOverride(for: base.input, in: disabled)
        XCTAssertTrue(reset.overrides.isEmpty)
        XCTAssertEqual(reset.defaults, original.defaults)
        let resetResolver = try resolver(reset)
        XCTAssertEqual(resetResolver.resolve(base.input, eligibility: { _, action in
            action.family == .mobileRootDestination && action.id == "status" ? nil : .unsupportedPlatform
        }), .candidate(base.action))
        XCTAssertEqual(resetResolver.resolve(base.input, eligibility: { _, _ in .actionUnavailable }),
                       .unavailable(.actionUnavailable))
        XCTAssertEqual(try resolver(original).resolve(base.input, eligibility: { _, action in
            action.family == .mobileRootDestination ? nil : .unsupportedPlatform
        }), .unavailable(.unsupportedPlatform), "Matching IDs do not convert a desktop reference into a mobile action")
        XCTAssertEqual(resetResolver.resolve(unrelated.input, eligibility: { _, _ in nil }), .candidate(unrelated.action))
        XCTAssertEqual(original.reexport(), originalBytes)
        let directory = try fixtureDirectory()
        let url = directory.appendingPathComponent("disable-reset.json")
        XCTAssertEqual(try authoredReload(disabled, at: url, in: directory).overrides, disabled.overrides)
        XCTAssertEqual(try authoredReload(reset, at: url, in: directory).overrides, [])
        XCTAssertEqual(disabled.overrides, [.binding(GestureBinding(input: base.input, action: chosen.action, disabled: true))])
    }

    func testEveryEditRefusesFutureRootAndInertImportsAndPreservesSelectedFile() throws {
        let directory = try fixtureDirectory()
        let knownEntry = #"{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false}"#
        let unknownEntry = #"{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"futureAction","id":"status"},"disabled":false}"#
        let fixtures: [(String, GestureConfigurationEditorError)] = [
            (#"{"schema_version":2,"opaque":"keep future wire"}"#, .futureSchema),
            (#"{"schema_version":1,"defaults":[],"overrides":[],"capture_enabled":false}"#, .unknownRootFields),
            ("{\"schema_version\":1,\"defaults\":[\(knownEntry)],\"overrides\":[\(unknownEntry)]}", .inertEntries),
            (#"{"schema_version":1,"defaults":[{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false,"future_guard":{"allowed":false}}],"overrides":[]}"#, .inertEntries),
        ]
        for (index, fixture) in fixtures.enumerated() {
            let bytes = Data(fixture.0.utf8)
            let url = directory.appendingPathComponent("refused-\(index).json")
            try writeFixture(bytes, to: url)
            let before = try tree(directory)
            let document = try readDocument(url)
            assertAllEditsRefused(document, expected: fixture.1)
            XCTAssertEqual(document.reexport(), bytes)
            XCTAssertEqual(try tree(directory), before)
        }
    }

    func testDuplicateMembersAndEscapedAliasesRefuseButJSONLikeStringValuesRemainEditable() throws {
        let directory = try fixtureDirectory()
        let prefix = #"{"schema_version":1,"defaults":[{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"#
        let suffix = #"}],"overrides":[]}"#
        let ambiguous = [
            prefix + #""disabled":true,"disabled":false"# + suffix,
            prefix + #""disabled":false,"disabled":true"# + suffix,
            prefix + #""disabled":false,"dis\u0061bled":true"# + suffix,
            #"{"schema_version":1,"defaults":[],"defaults":[{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"futureAction","id":"guard"},"disabled":true}],"overrides":[]}"#,
            #"{"schema_version":1,"defaults":[{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"futureAction","id":"guard"},"disabled":true}],"defaults":[],"overrides":[]}"#,
        ]
        for (index, text) in ambiguous.enumerated() {
            let bytes = Data(text.utf8)
            let url = directory.appendingPathComponent("ambiguous-\(index).json")
            try writeFixture(bytes, to: url)
            let before = try tree(directory)
            let inspected = try readDocument(url)
            assertAllEditsRefused(inspected, expected: .duplicateMember)
            XCTAssertEqual(inspected.reexport(), bytes, "Inspection remains permissive and byte exact")
            XCTAssertEqual(try tree(directory), before)
        }
        let literalID = #"literal {"disabled":true,"id":"guard"} : \ %00"#
        let literal = GestureBinding(input: mobileTap(), action: ActionRef(family: .keyboardAction, id: literalID))
        let source = try GestureConfigurationEditor.create(defaults: [literal], overrides: [])
        let edited = try GestureConfigurationEditor.setOverride(literal, in: source, mode: .replace)
        XCTAssertEqual(edited.overrides, [.binding(literal)])
        XCTAssertEqual(try authoredReload(edited, at: directory.appendingPathComponent("literal.json"), in: directory).overrides,
                       [.binding(literal)])
    }

    func testInvalidEditsAndUnboundDisableLeaveOriginalIntactAndAbsentResetIsByteExact() throws {
        let directory = try fixtureDirectory()
        let bytes = Data(#" { "overrides" : [], "schema_version" : 1, "defaults" : [{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"mobileRootDestination","id":"status"},"disabled":false}] } "#.utf8)
        let url = directory.appendingPathComponent("original.json")
        try writeFixture(bytes, to: url)
        let original = try readDocument(url)
        let before = try tree(directory)
        let invalid = GestureBinding(input: mobileTap(), action: rootAction(" \n "))
        assertEditorError(.invalidConfiguration(.invalidBinding)) {
            try GestureConfigurationEditor.setOverride(invalid, in: original, mode: .replace)
        }
        let oversized = GestureBinding(input: mobileTap(), action: rootAction(String(repeating: "é", count: 129)))
        assertEditorError(.invalidConfiguration(.invalidBinding)) {
            try GestureConfigurationEditor.setOverride(oversized, in: original, mode: .replace)
        }
        let absent = GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .swipe(.down))
        assertEditorError(.unboundInput) { try GestureConfigurationEditor.disable(absent, in: original) }
        XCTAssertEqual(try GestureConfigurationEditor.resetOverride(for: absent, in: original).reexport(), bytes)
        XCTAssertEqual(original.reexport(), bytes)
        XCTAssertEqual(try tree(directory), before)
        let atBoundary = GestureBinding(input: mobileTap(), action: rootAction(String(repeating: "é", count: 128)))
        let valid = try GestureConfigurationEditor.setOverride(atBoundary, in: original, mode: .replace)
        XCTAssertEqual(try authoredReload(valid, at: directory.appendingPathComponent("valid-boundary.json"), in: directory).overrides,
                       [.binding(atBoundary)])
        XCTAssertEqual(original.reexport(), bytes)
    }

    private func mobileTap(platform: GesturePlatform = .iOS, surface: GestureSurface = .shortcutPad) -> GestureInput {
        GestureInput(platform: platform, surface: surface, pattern: .tap(.single))
    }

    private func rootAction(_ id: String) -> ActionRef { ActionRef(family: .mobileRootDestination, id: id) }

    private func assertEditorError(_ expected: GestureConfigurationEditorError,
                                   file: StaticString = #filePath, line: UInt = #line,
                                   _ operation: () throws -> GestureConfigurationDocument) {
        XCTAssertThrowsError(try operation(), file: file, line: line) { error in
            XCTAssertEqual(error as? GestureConfigurationEditorError, expected, file: file, line: line)
        }
    }

    private func assertAllEditsRefused(_ document: GestureConfigurationDocument,
                                     expected: GestureConfigurationEditorError,
                                     file: StaticString = #filePath, line: UInt = #line) {
        let replacement = GestureBinding(input: mobileTap(), action: rootAction("chat"))
        let fresh = GestureBinding(input: GestureInput(platform: .iPadOS, surface: .shortcutPad, pattern: .tap(.longPress)),
                                   action: rootAction("fleet"))
        assertEditorError(expected, file: file, line: line) {
            try GestureConfigurationEditor.setOverride(fresh, in: document, mode: .insert)
        }
        assertEditorError(expected, file: file, line: line) {
            try GestureConfigurationEditor.setOverride(replacement, in: document, mode: .replace)
        }
        assertEditorError(expected, file: file, line: line) {
            try GestureConfigurationEditor.disable(replacement.input, in: document)
        }
        assertEditorError(expected, file: file, line: line) {
            try GestureConfigurationEditor.resetOverride(for: fresh.input, in: document)
        }
    }

    private func resolver(_ document: GestureConfigurationDocument) throws -> GestureBindingResolver {
        func known(_ entries: [GestureConfigurationEntry]) throws -> [GestureBinding] {
            try entries.map { entry in
                let binding: GestureBinding?
                if case .binding(let value) = entry { binding = value } else { binding = nil }
                return try XCTUnwrap(binding, "Test resolver consumes wholly known editor output only")
            }
        }
        return try GestureBindingResolver(defaults: known(document.defaults), overrides: known(document.overrides))
    }

    private func fixtureDirectory() throws -> URL {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("gesture-editor-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
        try writeFixture(Data("unrelated editor canary".utf8), to: directory.appendingPathComponent("canary.txt"))
        return directory
    }

    private func writeFixture(_ bytes: Data, to url: URL) throws {
        try bytes.write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o640], ofItemAtPath: url.path)
    }

    private func readDocument(_ url: URL) throws -> GestureConfigurationDocument {
        let result = try GestureConfigurationFileReader.read(from: url)
        let document: GestureConfigurationDocument?
        if case .document(let value) = result { document = value } else { document = nil }
        return try XCTUnwrap(document, "Expected an inspected document from the actual fixture file")
    }

    private func authoredReload(_ document: GestureConfigurationDocument, at url: URL, in directory: URL) throws
        -> GestureConfigurationDocument {
        let bytes = document.reexport()
        let decoded = try GestureConfigurationCodec.decode(bytes)
        XCTAssertEqual(decoded.defaults, document.defaults)
        XCTAssertEqual(decoded.overrides, document.overrides)
        // The test explicitly authors the fixture; editor and reader do not write.
        try writeFixture(bytes, to: url)
        let before = try tree(directory)
        let loaded = try readDocument(url)
        XCTAssertEqual(loaded.reexport(), bytes)
        XCTAssertEqual(try tree(directory), before)
        return loaded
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
            result[relative] = FilesystemWitness(type: type, permissions: permissions, modified: modified,
                                               bytes: type == .typeRegular ? try Data(contentsOf: url) : Data())
            if type == .typeDirectory {
                for child in try FileManager.default.contentsOfDirectory(at: url, includingPropertiesForKeys: nil) {
                    try visit(child, relative: relative + "/" + child.lastPathComponent)
                }
            }
        }
        try visit(root, relative: ".")
        return result
    }
}
