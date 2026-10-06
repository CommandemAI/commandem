import CryptoKit
import XCTest
@testable import CommandemMenuBar

private actor DestinationSetupCalls {
    private var calls: [([String], String)] = []
    func append(_ args: [String], _ input: String) { calls.append((args, input)) }
    func read() -> [([String], String)] { calls }
}

private actor DestinationSetupPending {
    private var continuation: CheckedContinuation<CommandemExec.Result, Never>?
    private var arrived = false
    func response() async -> CommandemExec.Result {
        await withCheckedContinuation { continuation = $0; arrived = true }
    }
    func hasArrived() -> Bool { arrived }
    func finish(_ response: CommandemExec.Result) { continuation?.resume(returning: response); continuation = nil }
}

@MainActor
final class CollaborationDestinationSetupTests: XCTestCase {
    func testAuthenticGoPreviewAndHTMLUnicodeDigestDecode() throws {
        // Independently captured from the actual Go preview CLI on 2026-10-05.
        // It inspects /private/tmp but creates no destination or support state.
        var draft = CollaborationDestinationSetupDraft(bindingID: "markdown:setup-fixture", account: "local-folder",
            profile: "Default", projectID: "fixture-project", directory: "/private/tmp", acknowledged: true)
        let plain = try CollaborationDestinationSetupPlan(response: Self.authenticGoPreview,
            submittedRequest: draft.request(privacyMode: "standard"), canonicalDirectory: draft.directory)
        XCTAssertEqual(plain.id, "sha256:f6b5e1ccb98f973d41f00ca26d9cce61291f4d7a566936863cae0bd5c133d441")
        XCTAssertEqual(plain.wire.binding.authority, "local_primary")
        draft.profile = "<&>é😀"
        // A second actual Go preview produced these escapes and independent digest.
        let unicode = Self.authenticGoPreview.replacingOccurrences(of: "Default", with: #"\u003c\u0026\u003eé😀"#)
            .replacingOccurrences(of: "f6b5e1ccb98f973d41f00ca26d9cce61291f4d7a566936863cae0bd5c133d441",
                                  with: "e312a6da099ca56eede1e6a3245141255a4fae6ea4c5aa8066526093b2e706dd")
        let escaped = try CollaborationDestinationSetupPlan(response: unicode,
            submittedRequest: draft.request(privacyMode: "standard"), canonicalDirectory: draft.directory)
        XCTAssertEqual(escaped.wire.request.profile, draft.profile)
        XCTAssertTrue(escaped.rawJSON.contains(#"\u003c\u0026\u003e"#))
        XCTAssertThrowsError(try CollaborationDestinationSetupPlan(response: unicode.replacingOccurrences(of:
            "Current Markdown and tombstones", with: "Changed disclosure and tombstones"),
            submittedRequest: draft.request(privacyMode: "standard"), canonicalDirectory: draft.directory))
    }

    func testPreviewAndApplyForwardExactConfigurationOnlyArtifact() async throws {
        let calls = DestinationSetupCalls()
        let response = try Self.preview()
        let model = CollaborationDestinationSetupModel(commandemPath: "/fixture/commandem", runner: { args, input in
            await calls.append(args, input)
            return Self.success(args.contains("--preview-local-markdown-setup") ? response : try! Self.receipt())
        })
        await model.preview(draft: Self.draft, privacyMode: "standard")
        let plan = try XCTUnwrap(model.plan)
        XCTAssertEqual(plan.wire.binding.direction, "push")
        XCTAssertEqual(plan.wire.binding.authority, "local_primary")
        XCTAssertEqual(plan.wire.retention, "local_filesystem")
        XCTAssertEqual(plan.wire.request.privacyMode, "standard")
        let previewCalls = await calls.read()
        XCTAssertEqual(previewCalls.count, 1)
        XCTAssertEqual(previewCalls[0].0, ["sync", "collaboration", "--preview-local-markdown-setup", "-", "--json"])
        XCTAssertEqual(try JSONDecoder().decode(CollaborationDestinationSetupRequest.self,
                                                from: Data(previewCalls[0].1.utf8)), Self.draft.request(privacyMode: "standard"))
        let raw = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(plan.rawJSON.utf8)) as? [String: Any])
        for key in ["source", "body", "operation", "preview", "review", "writes", "payload"] {
            XCTAssertNil(raw[key], key)
        }
        let applied = await model.apply(draft: Self.draft, privacyMode: "standard")
        XCTAssertTrue(applied)
        let all = await calls.read()
        XCTAssertEqual(all.count, 2)
        XCTAssertEqual(all[1].0, ["sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", plan.id, "--json"])
        XCTAssertEqual(all[1].1, plan.rawJSON)
        XCTAssertTrue(model.result?.created == true)
        XCTAssertNil(model.plan)
        XCTAssertNil(model.error)
        XCTAssertFalse(model.working)
        let replayed = await model.apply(draft: Self.draft, privacyMode: "standard")
        XCTAssertFalse(replayed)
        let after = await calls.read()
        XCTAssertEqual(after.count, 2)
    }

    func testExactReplayReceiptIsConfigurationSuccessWithoutCreation() async throws {
        let preview = try Self.preview()
        let receipt = try Self.receipt(created: false)
        let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { args, _ in
            Self.success(args.contains("--preview-local-markdown-setup") ? preview : receipt)
        })
        await model.preview(draft: Self.draft, privacyMode: "standard")
        let applied = await model.apply(draft: Self.draft, privacyMode: "standard")
        XCTAssertTrue(applied)
        XCTAssertTrue(model.result?.created == false)
        XCTAssertEqual(model.result?.bindingID, Self.draft.bindingID)
    }

    func testReturnedCanonicalDirectoryPreservesOriginalApprovalIdentity() throws {
        var draft = Self.draft
        draft.directory = "/tmp/setup-fixture"
        let response = try Self.preview(directory: "/private/tmp/setup-fixture")
        let reviewed = try CollaborationDestinationSetupPlan(response: response,
            submittedRequest: draft.request(privacyMode: "standard"), canonicalDirectory: "/private/tmp/setup-fixture")
        XCTAssertEqual(reviewed.submittedRequest.directory, "/tmp/setup-fixture")
        XCTAssertEqual(reviewed.wire.request.directory, "/private/tmp/setup-fixture")
        XCTAssertEqual(reviewed.wire.binding.remoteContainer, "/private/tmp/setup-fixture")
        XCTAssertThrowsError(try CollaborationDestinationSetupPlan(response: response,
            submittedRequest: draft.request(privacyMode: "standard"), canonicalDirectory: "/different-folder"))
    }

    func testCapturedDraftAndPrivacyChangesPreventApplyWithoutRunner() async throws {
        let edits: [(String, (inout CollaborationDestinationSetupDraft) -> Void, String)] = [
            ("binding", { $0.bindingID += "-new" }, "standard"),
            ("account", { $0.account += "-new" }, "standard"),
            ("Profile", { $0.profile += "-new" }, "standard"),
            ("project", { $0.projectID += "-new" }, "standard"),
            ("directory", { $0.directory += "-new" }, "standard"),
            ("acknowledgement", { $0.acknowledged = false }, "standard"),
            ("strict", { _ in }, "strict"), ("incognito", { _ in }, "incognito")
        ]
        for (name, edit, privacy) in edits {
            let calls = DestinationSetupCalls()
            let response = try Self.preview()
            let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { args, input in
                await calls.append(args, input)
                return Self.success(response)
            })
            await model.preview(draft: Self.draft, privacyMode: "standard")
            XCTAssertNotNil(model.plan, name)
            var changed = Self.draft; edit(&changed)
            let applied = await model.apply(draft: changed, privacyMode: privacy)
            XCTAssertFalse(applied, name)
            XCTAssertNil(model.plan, name)
            XCTAssertNil(model.result, name)
            XCTAssertNotNil(model.error, name)
            let all = await calls.read()
            XCTAssertEqual(all.count, 1, name)
        }
    }

    func testByteDifferentUnicodeIdentityCannotReuseApproval() async throws {
        var draft = Self.draft
        draft.profile = "caf\u{e9}"
        let preview = try Self.preview(profile: draft.profile)
        let calls = DestinationSetupCalls()
        let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { args, input in
            await calls.append(args, input); return Self.success(preview)
        })
        await model.preview(draft: draft, privacyMode: "standard")
        XCTAssertNotNil(model.plan)
        var changed = draft; changed.profile = "cafe\u{301}"
        XCTAssertEqual(draft.profile, changed.profile) // Swift String equality normalizes these.
        XCTAssertNotEqual(draft, changed)
        let applied = await model.apply(draft: changed, privacyMode: "standard")
        XCTAssertFalse(applied)
        let all = await calls.read()
        XCTAssertEqual(all.count, 1)
    }

    func testBlockedAcknowledgementAndIncognitoPlansCannotPersist() async throws {
        for (acknowledged, privacy) in [(false, "standard"), (true, "incognito")] {
            var draft = Self.draft; draft.acknowledged = acknowledged
            let preview = try Self.preview(privacyMode: privacy, acknowledged: acknowledged, allowed: false,
                denials: [privacy == "incognito" ? "Incognito refuses persistent collaboration destination setup" :
                    "standalone destination configuration requires explicit acknowledgement"])
            let calls = DestinationSetupCalls()
            let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { args, input in
                await calls.append(args, input); return Self.success(preview)
            })
            await model.preview(draft: draft, privacyMode: privacy)
            XCTAssertTrue(model.plan?.wire.allowed == false)
            let applied = await model.apply(draft: draft, privacyMode: privacy)
            XCTAssertFalse(applied)
            XCTAssertNil(model.result)
            let all = await calls.read()
            XCTAssertEqual(all.count, 1)
        }
    }

    func testMalformedChangedOrUnexpectedPlanCannotBeApproved() async throws {
        let response = try Self.preview()
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(response.utf8)) as? [String: Any])
        let edits: [(String, ([String: Any]) -> [String: Any])] = [
            ("envelope version", { var r = $0; r["schema_version"] = 2; return r }),
            ("envelope boolean", { var r = $0; r["schema_version"] = true; return r }),
            ("action", { var r = $0; r["action"] = "apply"; return r }),
            ("plan version", { Self.changing($0, path: ["schema_version"], value: 2) }),
            ("plan boolean", { Self.changing($0, path: ["schema_version"], value: true) }),
            ("request version", { Self.changing($0, path: ["request", "schema_version"], value: 2) }),
            ("binding request", { Self.changing($0, path: ["request", "binding_id"], value: "other") }),
            ("account request", { Self.changing($0, path: ["request", "account"], value: "other") }),
            ("profile request", { Self.changing($0, path: ["request", "profile"], value: "other") }),
            ("project request", { Self.changing($0, path: ["request", "project_id"], value: "other") }),
            ("directory request", { Self.changing($0, path: ["request", "directory"], value: "/other") }),
            ("privacy request", { Self.changing($0, path: ["request", "privacy_mode"], value: "strict") }),
            ("ack request", { Self.changing($0, path: ["request", "acknowledged"], value: false) }),
            ("binding", { Self.changing($0, path: ["binding", "id"], value: "other") }),
            ("provider", { Self.changing($0, path: ["binding", "connection", "provider"], value: "other") }),
            ("account", { Self.changing($0, path: ["binding", "connection", "account"], value: "other") }),
            ("Profile", { Self.changing($0, path: ["binding", "connection", "profile"], value: "other") }),
            ("project", { Self.changing($0, path: ["binding", "local_project_id"], value: "other") }),
            ("folder", { Self.changing($0, path: ["binding", "remote_container"], value: "/other") }),
            ("direction", { Self.changing($0, path: ["binding", "direction"], value: "both") }),
            ("authority", { Self.changing($0, path: ["binding", "authority"], value: "external_primary") }),
            ("mapping", { Self.changing($0, path: ["binding", "mapping", "version"], value: "changed") }),
            ("field mapping", { Self.changing($0, path: ["binding", "mapping", "kinds", "note", "fields", "body"], value: "changed") }),
            ("credential Profile", { Self.changing($0, path: ["credential", "profile"], value: "other") }),
            ("credential reference", { Self.changing($0, path: ["credential", "reference"], value: "secret-reference") }),
            ("capability", { Self.changing($0, path: ["capability_evidence"], value: "changed") }),
            ("file mode", { Self.changing($0, path: ["file_mode"], value: "obsidian_vault") }),
            ("retention", { Self.changing($0, path: ["retention"], value: "provider_managed") }),
            ("disclosure", { Self.changing($0, path: ["disclosures"], value: ["Changed disclosure"]) }),
            ("denials", { Self.changing($0, path: ["denials"], value: ["changed"]) }),
            ("allowed", { Self.changing($0, path: ["allowed"], value: false) }),
            ("digest", { Self.changing($0, path: ["digest"], value: "sha256:" + String(repeating: "0", count: 64)) }),
            ("content", { Self.changing($0, path: ["body"], value: "never export this") })
        ]
        for (name, edit) in edits {
            let changed = try Self.json(edit(root))
            let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { _, _ in Self.success(changed) })
            await model.preview(draft: Self.draft, privacyMode: "standard")
            XCTAssertNil(model.plan, name)
            XCTAssertNotNil(model.error, name)
            let applied = await model.apply(draft: Self.draft, privacyMode: "standard")
            XCTAssertFalse(applied, name)
        }
    }

    func testOriginalObjectBytesAndEscapingAreCapturedWithoutReencoding() throws {
        let response = try Self.preview()
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(response.utf8)) as? [String: Any])
        let original = try JSONSerialization.data(withJSONObject: root["local_markdown_setup_plan"]!, options: [.prettyPrinted, .sortedKeys])
        let payload = String(decoding: original, as: UTF8.self)
        let envelope = "{\"schema_version\":1,\"action\":\"preview\",\"collaboration_sync\":null,\"local_markdown_setup_plan\":\n" + payload + "}"
        let plan = try CollaborationDestinationSetupPlan(response: envelope,
            submittedRequest: Self.draft.request(privacyMode: "standard"), canonicalDirectory: Self.draft.directory)
        XCTAssertEqual(plan.rawJSON, payload)
        XCTAssertTrue(plan.rawJSON.contains("\n"))
        XCTAssertFalse(plan.rawJSON.contains("local_markdown_setup_plan"))
    }

    func testDuplicateUnknownTrailingOrExcessiveEnvelopeRefuses() throws {
        let preview = try Self.preview()
        for response in [
            preview.replacingOccurrences(of: "\"action\":\"preview\"", with: "\"action\":\"preview\",\"action\":\"preview\""),
            preview.replacingOccurrences(of: "\"action\":\"preview\"", with: "\"action\":\"preview\",\"act\\u0069on\":\"preview\""),
            preview.replacingOccurrences(of: "\"account\":\"folder-account\"", with: "\"account\":\"folder-account\",\"account\":\"other\""),
            preview.replacingOccurrences(of: "\"action\":\"preview\"", with: "\"Action\":\"preview\""),
            preview + "{}", "[]", "null", String(repeating: " ", count: 2 * 1024 * 1024 + 1),
            "{\"nested\":" + String(repeating: "[", count: 66) + "0" + String(repeating: "]", count: 66) + "}"
        ] {
            XCTAssertThrowsError(try CollaborationDestinationSetupPlan(response: response,
                submittedRequest: Self.draft.request(privacyMode: "standard"), canonicalDirectory: Self.draft.directory))
        }
    }

    func testMismatchedOrUntypedReceiptDoesNotConfirmSave() async throws {
        let preview = try Self.preview()
        let receipt = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(Self.receipt().utf8)) as? [String: Any])
        for (key, value) in [("schema_version", 2 as Any), ("schema_version", true as Any),
                             ("binding_id", "other" as Any), ("review_digest", "different" as Any), ("created", 1 as Any)] {
            var changed = receipt
            var result = try XCTUnwrap(changed["local_markdown_setup"] as? [String: Any])
            result[key] = value; changed["local_markdown_setup"] = result
            let output = try Self.json(changed)
            let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { args, _ in
                Self.success(args.contains("--preview-local-markdown-setup") ? preview : output)
            })
            await model.preview(draft: Self.draft, privacyMode: "standard")
            let applied = await model.apply(draft: Self.draft, privacyMode: "standard")
            XCTAssertFalse(applied, key)
            XCTAssertNil(model.result, key)
            XCTAssertNotNil(model.plan, key)
            XCTAssertTrue(model.error?.contains("Refresh") == true, key)
        }
    }

    func testLateCanceledPreviewAndOlderDraftCannotPublish() async throws {
        let pending = DestinationSetupPending()
        let response = try Self.preview()
        let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { _, _ in await pending.response() })
        let task = Task { await model.preview(draft: Self.draft, privacyMode: "standard") }
        await Self.waitUntilArrived(pending)
        XCTAssertTrue(model.working)
        model.cancel()
        await pending.finish(Self.success(response))
        await task.value
        XCTAssertNil(model.plan)
        XCTAssertNil(model.result)
        XCTAssertNil(model.error)
        XCTAssertFalse(model.working)
    }

    func testLateCanceledApplyCannotClaimSaveOrStartOverlappingSetup() async throws {
        let pending = DestinationSetupPending()
        let preview = try Self.preview()
        let receipt = try Self.receipt()
        let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { args, _ in
            if args.contains("--apply-local-markdown-setup") { return await pending.response() }
            return Self.success(preview)
        })
        await model.preview(draft: Self.draft, privacyMode: "standard")
        let task = Task { await model.apply(draft: Self.draft, privacyMode: "standard") }
        await Self.waitUntilArrived(pending)
        model.cancel()
        await model.preview(draft: Self.draft, privacyMode: "standard")
        XCTAssertNil(model.plan)
        XCTAssertTrue(model.working)
        await pending.finish(Self.success(receipt))
        let late = await task.value
        XCTAssertFalse(late)
        XCTAssertNil(model.result)
        XCTAssertNil(model.plan)
        XCTAssertNil(model.error)
        XCTAssertFalse(model.working)
        await model.preview(draft: Self.draft, privacyMode: "standard")
        XCTAssertNotNil(model.plan)
    }

    func testInvalidDraftAndDisconnectedCLIStartNoProcess() async {
        let calls = DestinationSetupCalls()
        for (path, draft, privacy) in [("", Self.draft, "standard"), ("/fixture", Self.draft, "unknown")] {
            let model = CollaborationDestinationSetupModel(commandemPath: path, runner: { args, input in
                await calls.append(args, input); return Self.success("{}")
            })
            await model.preview(draft: draft, privacyMode: privacy)
            XCTAssertNil(model.plan)
            XCTAssertNotNil(model.error)
        }
        var padded = Self.draft; padded.account += " "
        let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { args, input in
            await calls.append(args, input); return Self.success("{}")
        })
        await model.preview(draft: padded, privacyMode: "standard")
        let all = await calls.read()
        XCTAssertEqual(all.count, 0)
    }

    func testSaveFailureIsUnconfirmedAndDoesNotEchoImportedDiagnostic() async throws {
        let preview = try Self.preview()
        let model = CollaborationDestinationSetupModel(commandemPath: "/fixture", runner: { args, _ in
            if args.contains("--preview-local-markdown-setup") { return Self.success(preview) }
            return .init(ok: false, output: "", stderr: "untrusted imported identity private-value", exitCode: 1)
        })
        await model.preview(draft: Self.draft, privacyMode: "standard")
        let applied = await model.apply(draft: Self.draft, privacyMode: "standard")
        XCTAssertFalse(applied)
        XCTAssertNil(model.result)
        XCTAssertNotNil(model.plan)
        XCTAssertTrue(model.error?.contains("not confirmed") == true)
        XCTAssertFalse(model.error?.contains("private-value") == true)
        XCTAssertFalse(model.error?.contains("No setup was applied") == true)
    }

    private static func waitUntilArrived(_ pending: DestinationSetupPending) async {
        for _ in 0..<10000 {
            if await pending.hasArrived() { return }
            await Task.yield()
        }
        XCTFail("The actual runner call did not reach the pending response control")
    }
    nonisolated static var draft: CollaborationDestinationSetupDraft {
        .init(bindingID: "setup-binding", account: "folder-account", profile: "focused",
              projectID: "project-fixture", directory: "/fixture/markdown", acknowledged: true)
    }
    nonisolated private static let authenticGoPreview = #"""
    {"schema_version":1,"action":"preview","collaboration_sync":null,"local_markdown_setup_plan":{"schema_version":1,"request":{"schema_version":1,"binding_id":"markdown:setup-fixture","account":"local-folder","profile":"Default","project_id":"fixture-project","directory":"/private/tmp","privacy_mode":"standard","acknowledged":true},"binding":{"id":"markdown:setup-fixture","connection":{"provider":"local_markdown","account":"local-folder","profile":"Default"},"local_project_id":"fixture-project","remote_container":"/private/tmp","direction":"push","authority":"local_primary","mapping":{"version":"local-markdown/v1","kinds":{"comment":{"remote_kind":"markdown_comment","fields":{"attachments":"attachments","body":"body","mentions":"mentions","parent":"parent","reactions":"reactions","resolved":"resolved","visibility":"visibility"}},"note":{"remote_kind":"markdown_note","fields":{"attachments":"attachments","body":"body","mentions":"mentions","title":"title","visibility":"visibility"}}}}},"credential":{"profile":"Default"},"capability_evidence":"local-markdown/v1","file_mode":"directory","retention":"local_filesystem","disclosures":["Configuration only: no Note or Comment is saved, queued or exported by setup.","Push-only and local-primary; setup does not import, watch or change destination defaults.","Future content exports require their own exact operation and privacy approval.","An existing real directory is required; setup does not create destination files.","Filesystem permissions and external replication are not verified; collaborator ACLs are not modeled.","Current Markdown and tombstones, not immutable history, editor certification or Obsidian Sync."],"allowed":true,"denials":[],"digest":"sha256:f6b5e1ccb98f973d41f00ca26d9cce61291f4d7a566936863cae0bd5c133d441"}}
    """#
    nonisolated private static func success(_ output: String) -> CommandemExec.Result {
        .init(ok: true, output: output, stderr: "", exitCode: 0)
    }
    nonisolated static func preview(directory: String = "/fixture/markdown", profile: String = "focused",
                                    privacyMode: String = "standard", acknowledged: Bool = true,
                                    allowed: Bool = true, denials: [String] = []) throws -> String {
        var object: [String: Any] = [
            "schema_version": 1,
            "request": ["schema_version": 1, "binding_id": "setup-binding", "account": "folder-account",
                        "profile": profile, "project_id": "project-fixture", "directory": directory,
                        "privacy_mode": privacyMode, "acknowledged": acknowledged],
            "binding": ["id": "setup-binding", "connection": ["provider": "local_markdown", "account": "folder-account", "profile": profile],
                        "local_project_id": "project-fixture", "remote_container": directory, "direction": "push", "authority": "local_primary",
                        "mapping": ["version": "local-markdown/v1", "kinds": [
                            "note": ["remote_kind": "markdown_note", "fields": ["title": "title", "body": "body", "visibility": "visibility", "mentions": "mentions", "attachments": "attachments"]],
                            "comment": ["remote_kind": "markdown_comment", "fields": ["body": "body", "visibility": "visibility", "parent": "parent", "mentions": "mentions", "attachments": "attachments", "reactions": "reactions", "resolved": "resolved"]]]]],
            "credential": ["profile": profile], "capability_evidence": "local-markdown/v1",
            "file_mode": "directory", "retention": "local_filesystem", "allowed": allowed, "denials": denials,
            "disclosures": [
                "Configuration only: no Note or Comment is saved, queued or exported by setup.",
                "Push-only and local-primary; setup does not import, watch or change destination defaults.",
                "Future content exports require their own exact operation and privacy approval.",
                "An existing real directory is required; setup does not create destination files.",
                "Filesystem permissions and external replication are not verified; collaborator ACLs are not modeled.",
                "Current Markdown and tombstones, not immutable history, editor certification or Obsidian Sync."], "digest": ""
        ]
        let unsigned = try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys, .withoutEscapingSlashes])
        object["digest"] = "sha256:" + SHA256.hash(data: unsigned).map { String(format: "%02x", $0) }.joined()
        return try json(["schema_version": 1, "action": "preview", "collaboration_sync": NSNull(), "local_markdown_setup_plan": object])
    }
    nonisolated static func receipt(created: Bool = true) throws -> String {
        let root = try JSONSerialization.jsonObject(with: Data(preview().utf8)) as! [String: Any]
        let plan = root["local_markdown_setup_plan"] as! [String: Any]
        return try json(["schema_version": 1, "action": "apply", "collaboration_sync": NSNull(), "local_markdown_setup":
            ["schema_version": 1, "binding_id": "setup-binding", "review_digest": plan["digest"]!, "created": created]])
    }
    nonisolated private static func json(_ object: [String: Any]) throws -> String {
        String(decoding: try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys, .withoutEscapingSlashes]), as: UTF8.self)
    }
    nonisolated private static func changing(_ root: [String: Any], path: [String], value: Any) -> [String: Any] {
        func change(_ object: [String: Any], _ keys: ArraySlice<String>) -> [String: Any] {
            var changed = object
            let first = keys.first!
            if keys.count == 1 { changed[first] = value }
            else { changed[first] = change(object[first] as! [String: Any], keys.dropFirst()) }
            return changed
        }
        var changed = root
        changed["local_markdown_setup_plan"] = change(root["local_markdown_setup_plan"] as! [String: Any], path[...])
        return changed
    }
}
