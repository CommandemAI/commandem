import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class MCPConfirmationTests: XCTestCase {
    @MainActor private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    private func request(_ fields: [MCPField] = [], mode: String = "form", url: String? = nil,
                         unsupported: String? = nil) -> MCPRequest {
        .init(serverName: "fixture-server", mode: mode, message: "Synthetic server request",
              url: url, fields: fields, unsupportedReason: unsupported)
    }

    func testWireCodingKeysAndOmittedOptionalFields() throws {
        let bytes = Data(#"{"server_name":"fixture","mode":"form","message":"Fixture","elicitation_id":"e-1","fields":[{"name":"pick","type":"array","required":true,"options":["a","b"],"option_labels":["First","Second"],"default_text":"[\"a\"]","min_items":1,"max_items":2}]}"#.utf8)
        let decoded = try JSONDecoder().decode(MCPRequest.self, from: bytes)
        XCTAssertEqual(decoded.elicitationID, "e-1")
        XCTAssertEqual(decoded.fields.first?.optionLabels, ["First", "Second"])
        XCTAssertEqual(decoded.fields.first?.minItems, 1)
        XCTAssertEqual(try JSONDecoder().decode(MCPRequest.self, from: JSONEncoder().encode(decoded)), decoded)
        let omitted = try JSONDecoder().decode(MCPRequest.self,
            from: Data(#"{"server_name":"fixture","mode":"url","message":"Fixture","url":"https://example.invalid/continue"}"#.utf8))
        XCTAssertEqual(omitted.fields, [])
        XCTAssertNil(omitted.unsupportedReason)
    }

    func testNormalizedOpenAIFormUsesTheSameValidationAndResponse() {
        let r = request([.init(name: "answer", type: "string", required: true)], mode: "openai/form")
        var draft = MCPConfirmationDraft()
        XCTAssertFalse(draft.validation(for: r).canAccept)
        draft.values["answer"] = .string("synthetic")
        XCTAssertEqual(draft.response(for: r, action: .allow)?.content, ["answer": .string("synthetic")])
    }

    func testPrimitiveAnswersEncodeWithoutEnumWrapperObjects() throws {
        let answers: [String: MCPConfirmationValue] = ["text": .string("fixture"), "no": .bool(false),
            "number": .number(1.25), "integer": .integer(4), "many": .strings(["a", "b"])]
        let encoded = try JSONEncoder().encode(answers)
        XCTAssertEqual(try JSONDecoder().decode([String: MCPConfirmationValue].self, from: encoded), answers)
        XCTAssertThrowsError(try JSONDecoder().decode(MCPConfirmationValue.self, from: Data(#"{"nested":"no"}"#.utf8)))
    }

    func testRequiredBooleanFalseIsAValueAndOptionalMissingIsOmitted() throws {
        let r = request([.init(name: "ready", type: "boolean", required: true),
                         .init(name: "optional", type: "string")])
        var draft = MCPConfirmationDraft()
        XCTAssertFalse(draft.validation(for: r).canAccept)
        XCTAssertNil(draft.response(for: r, action: .allow))
        draft.values["ready"] = .bool(false)
        draft.values["unrequested"] = .string("must not leave")
        let result = try XCTUnwrap(draft.response(for: r, action: .allow))
        XCTAssertEqual(result.content, ["ready": .bool(false)])
    }

    func testStringScalarLimitsAndFormatAreValidated() {
        let r = request([.init(name: "value", type: "string", required: true, minLength: 2, maxLength: 3)])
        var draft = MCPConfirmationDraft()
        for text in ["", "a", "four"] {
            draft.values["value"] = .string(text)
            XCTAssertFalse(draft.validation(for: r).canAccept, text)
        }
        draft.values["value"] = .string("éx")
        XCTAssertTrue(draft.validation(for: r).canAccept)
        draft.values["value"] = .string("e\u{301}") // Two Unicode scalars, matching JSON schema length.
        XCTAssertTrue(draft.validation(for: r).canAccept)
    }

    func testNumbersMustBeFiniteAndIntegersWholeAndWithinBounds() {
        var draft = MCPConfirmationDraft()
        let numeric = request([.init(name: "n", type: "number", required: true, minimum: 1, maximum: 2)])
        for invalid in ["nan", "inf", "1e999", "0.9", "2.1", ""] {
            draft.values["n"] = .string(invalid)
            XCTAssertFalse(draft.validation(for: numeric).canAccept, invalid)
        }
        draft.values["n"] = .string("1.25")
        XCTAssertEqual(draft.validation(for: numeric).content?["n"], .number(1.25))
        let integer = request([.init(name: "n", type: "integer", required: true, minimum: 1, maximum: 2)])
        for invalid in ["1.5", "3", "9223372036854775808"] {
            draft.values["n"] = .string(invalid)
            XCTAssertFalse(draft.validation(for: integer).canAccept, invalid)
        }
        draft.values["n"] = .string("2")
        XCTAssertEqual(draft.validation(for: integer).content?["n"], .integer(2))
    }

    func testNumericAnswersCannotRoundOrBypassExactIntegerBounds() {
        var draft = MCPConfirmationDraft()
        let number = request([.init(name: "n", type: "number", required: true)])
        draft.values["n"] = .string("9007199254740993.5")
        XCTAssertFalse(draft.validation(for: number).canAccept, "Do not replace the typed decimal with a rounded number")
        let integer = request([.init(name: "n", type: "integer", required: true, maximum: 9007199254740992)])
        draft.values["n"] = .string("9007199254740993")
        XCTAssertFalse(draft.validation(for: integer).canAccept)
        for (text, expected) in [("2.0", Int64(2)), ("2e1", Int64(20)), ("9007199254740993", Int64(9007199254740993))] {
            draft.values["n"] = .string(text)
            let unbounded = request([.init(name: "n", type: "integer", required: true)])
            XCTAssertEqual(draft.validation(for: unbounded).content?["n"], .integer(expected))
        }
    }

    func testChoiceAndMultichoiceRejectUnknownDuplicateAndCountViolations() {
        let r = request([.init(name: "one", type: "string", required: true, options: ["a", "b"]),
                         .init(name: "many", type: "array", required: true, options: ["a", "b", "c"], minItems: 1, maxItems: 2)])
        var draft = MCPConfirmationDraft()
        draft.values["one"] = .string("a")
        for values in [[], ["a", "a"], ["unknown"], ["a", "b", "c"]] {
            draft.values["many"] = .strings(values)
            XCTAssertFalse(draft.validation(for: r).canAccept)
        }
        draft.values["many"] = .strings(["b", "a"])
        XCTAssertEqual(draft.validation(for: r).content?["many"], .strings(["a", "b"]))
        draft.values["one"] = .string("unknown")
        XCTAssertFalse(draft.validation(for: r).canAccept)
    }

    func testCanonicalDefaultsAreValidatedRatherThanSilentlyReplaced() {
        let r = request([.init(name: "flag", type: "boolean", required: true, defaultBool: false),
                         .init(name: "many", type: "array", options: ["a", "b"], defaultText: #"["b"]"#)])
        XCTAssertEqual(MCPConfirmationDraft(request: r).validation(for: r).content,
                       ["flag": .bool(false), "many": .strings(["b"])])
        let invalid = request([.init(name: "many", type: "array", options: ["a"], defaultText: "not an array")])
        XCTAssertFalse(MCPConfirmationDraft(request: invalid).validation(for: invalid).canAccept)
    }

    func testKnownStringFormatsHaveOpposingControls() {
        for (format, valid, invalid) in [("email", "fixture@example.invalid", "not an address"),
                                        ("uri", "https://example.invalid/path", "relative/path"),
                                        ("date", "2024-02-29", "2025-02-29"),
                                        ("date-time", "2026-11-10T10:00:00Z", "not a timestamp")] {
            let r = request([.init(name: "v", type: "string", required: true, format: format)])
            var draft = MCPConfirmationDraft()
            draft.values["v"] = .string(valid); XCTAssertTrue(draft.validation(for: r).canAccept, format)
            draft.values["v"] = .string(invalid); XCTAssertFalse(draft.validation(for: r).canAccept, format)
        }
    }

    func testUnsupportedVerificationOrSchemaCannotAcceptButCanDeclineOrCancel() {
        // A normalized unsupported fixture, not a claim about an observed provider request.
        let unsupported = request(unsupported: "Device verification cannot be completed here.")
        for r in [unsupported, request(mode: "unknown"), request([.init(name: "nested", type: "object")]),
                  request([.init(name: "x", type: "string"), .init(name: "x", type: "boolean")]),
                  request([.init(name: "x", type: "string", minLength: 3, maxLength: 1)]),
                  request([.init(name: "x", type: "string", format: "unimplemented")]),
                  request([.init(name: "x", type: "string", options: ["a", "a"])])] {
            let draft = MCPConfirmationDraft(request: r)
            XCTAssertNil(draft.response(for: r, action: .allow))
            XCTAssertEqual(draft.response(for: r, action: .deny), .init(action: .deny, content: nil))
            XCTAssertEqual(draft.response(for: r, action: .cancel), .init(action: .cancel, content: nil))
        }
    }

    func testDeclineAndCancelDiscardValidEnteredAnswers() {
        let r = request([.init(name: "answer", type: "string", required: true)])
        var draft = MCPConfirmationDraft()
        draft.values["answer"] = .string("synthetic")
        XCTAssertTrue(draft.validation(for: r).canAccept)
        for action in [MCPConfirmationAction.deny, .cancel] {
            XCTAssertEqual(draft.response(for: r, action: action), .init(action: action, content: nil))
        }
        XCTAssertTrue(MCPConfirmationDraft().values.isEmpty)
    }

    func testURLModeOnlyAdmitsHTTPAndHTTPSAndNeverSendsFormContent() {
        var draft = MCPConfirmationDraft()
        draft.values["secret"] = .string("synthetic answer must not leave in URL mode")
        for url in ["https://example.invalid/continue", "http://example.invalid/continue"] {
            let r = request(mode: "url", url: url)
            XCTAssertNotNil(r.browserURL)
            XCTAssertEqual(draft.response(for: r, action: .allow), .init(action: .allow, content: nil))
        }
        for url in ["file:///tmp/example", "javascript:alert(1)", "relative", "https://user:pass@example.invalid/"] {
            let r = request(mode: "url", url: url)
            XCTAssertNil(r.browserURL)
            XCTAssertNil(draft.response(for: r, action: .allow))
            XCTAssertNotNil(draft.response(for: r, action: .deny))
            XCTAssertNotNil(draft.response(for: r, action: .cancel))
        }
    }

    @MainActor
    func testOffscreenCardDoesNotRespondOrOpenURLAutomatically() throws {
        // Render proposal: source-only until admitted through the native queue.
        // Optional captures require a fresh private directory supplied by its owner.
        _ = NSApplication.shared
        var responses: [MCPConfirmationAction] = [], opened: [URL] = []
        let supportedForm = request([
            .init(name: "ready", title: "Ready to continue", type: "boolean", required: true, defaultBool: false),
            .init(name: "view", title: "Response format", type: "string", required: true,
                  options: ["summary", "detail"], optionLabels: ["Summary", "Detail"], defaultText: "summary")
        ])
        XCTAssertTrue(MCPConfirmationDraft(request: supportedForm).validation(for: supportedForm).canAccept)
        for (name, r) in [("form", supportedForm),
                          ("unsupported", request([.init(name: "reason", type: "string")], unsupported: "Verification unavailable.")),
                          ("url", request(mode: "url", url: "https://example.invalid/continue"))] {
            let host = NSHostingView(rootView: MCPConfirmationCard(request: r, onResponse: { action, _ in responses.append(action) })
                .environment(\.openURL, OpenURLAction { url in opened.append(url); return .handled })
                .background(Color(nsColor: .windowBackgroundColor)))
            host.frame = NSRect(x: 0, y: 0, width: 600, height: 520)
            let window = OffscreenWindow(contentRect: .init(x: -10000, y: -10000, width: 600, height: 520),
                                  styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.contentView = host
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            XCTAssertFalse(window.isVisible); XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
            XCTAssertFalse(window.canBecomeKey); XCTAssertFalse(window.canBecomeMain)
            XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
            for (appearanceName, appearance) in [("light", NSAppearance.Name.aqua), ("dark", .darkAqua)] {
                host.appearance = NSAppearance(named: appearance); host.layoutSubtreeIfNeeded()
                let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                host.cacheDisplay(in: host.bounds, to: bitmap)
                XCTAssertGreaterThan(bitmap.pixelsWide, 0); XCTAssertGreaterThan(bitmap.pixelsHigh, 0)
                if let directory = ProcessInfo.processInfo.environment["COMMANDEM_MCP_CONFIRMATION_RENDER_DIR"] {
                    let root = URL(fileURLWithPath: directory); var info = stat()
                    guard directory.hasPrefix("/"), root.standardizedFileURL.path == directory,
                          root.resolvingSymlinksInPath().path == directory, lstat(directory, &info) == 0,
                          info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR), info.st_uid == getuid(),
                          info.st_mode & 0o077 == 0 else { throw CocoaError(.fileWriteNoPermission) }
                    let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                    try png.write(to: root.appendingPathComponent("mcp-confirmation-\(name)-\(appearanceName).png"), options: .withoutOverwriting)
                }
            }
        }
        XCTAssertTrue(responses.isEmpty, "Mounting and rendering never answers a request")
        XCTAssertTrue(opened.isEmpty, "Rendering never opens the server's address")
    }
}
