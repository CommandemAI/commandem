import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CodexApprovalIntegrationTests: XCTestCase {
    func testNativeApprovalCardsAllowDenyAndStop() async throws {
        guard let cli = ProcessInfo.processInfo.environment["COMMANDEM_TEST_CHAT_CLI"] else {
            throw XCTSkip("Set COMMANDEM_TEST_CHAT_CLI to the built Go CLI")
        }
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let project = "approval-fixture-" + UUID().uuidString
        let registry = root.appendingPathComponent("state/projects")
        try FileManager.default.createDirectory(at: registry, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let pathJSON = String(data: try JSONSerialization.data(withJSONObject: root.path, options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
        try "name = \"\(project)\"\nworking_dir = \(pathJSON)\n".write(to: registry.appendingPathComponent("fixture.toml"), atomically: true, encoding: .utf8)
        let vendor = root.appendingPathComponent("codex-fixture")
        let shim = root.appendingPathComponent("commandem-fixture")
        let q: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        try """
        #!/usr/bin/python3
        import sys,json
        elicitation_count=0
        def send(x):
            print(json.dumps(x),flush=True)
        for line in sys.stdin:
            m=json.loads(line)
            method=m.get('method')
            if method=='initialize':send({'id':m['id'],'result':{}})
            elif method=='initialized':pass
            elif method in ['thread/start','thread/resume']:
                assert m['params']['sandbox']=='workspace-write'
                assert m['params']['approvalPolicy']=='on-request'
                send({'id':m['id'],'result':{'thread':{'id':'owned-codex'}}})
            elif method=='thread/increment_elicitation':
                assert m['params']['threadId']=='owned-codex'
                elicitation_count+=1
                send({'id':m['id'],'result':{'count':elicitation_count,'paused':True}})
            elif method=='thread/decrement_elicitation':
                assert m['params']['threadId']=='owned-codex' and elicitation_count>0
                elicitation_count-=1
                send({'id':m['id'],'result':{'count':elicitation_count,'paused':elicitation_count>0}})
            elif method=='turn/start':
                assert m['params']['threadId']=='owned-codex'
                send({'id':m['id'],'result':{'turn':{'id':'turn'}}})
                send({'id':17,'method':'item/commandExecution/requestApproval','params':{'threadId':'owned-codex','turnId':'turn','itemId':'tool','command':'git push origin main','cwd':'/fixture','reason':'Publish changes'}})
            elif 'result' in m:
                assert m['id']==17
                decision=m['result']['decision']
                send({'method':'item/completed','params':{'threadId':'owned-codex','turnId':'turn','item':{'type':'agentMessage','id':'answer','text':'decision='+decision}}})
                send({'method':'thread/tokenUsage/updated','params':{'threadId':'owned-codex','turnId':'turn','tokenUsage':{'last':{'inputTokens':1234,'outputTokens':56}}}})
                send({'method':'turn/completed','params':{'threadId':'owned-codex','turn':{'id':'turn','status':'completed'}}})
        """.write(to: vendor, atomically: true, encoding: .utf8)
        try """
        #!/bin/sh
        export HOME=\(q(root.path))
        export CODEX_HOME=\(q(root.appendingPathComponent("codex").path))
        export COMMANDEM_HOME=\(q(root.appendingPathComponent("state").path))
        export COMMANDEM_SUPPORT_DIR=\(q(root.appendingPathComponent("state").path))
        export COMMANDEM_CODEX_BIN=\(q(vendor.path))
        unset COMMANDEM_AGENT_RUN
        exec \(q(cli)) "$@"
        """.write(to: shim, atomically: true, encoding: .utf8)
        for executable in [shim, vendor] { try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path) }
        let chat = CommandemChat()
        defer { chat.stop() }
        chat.start(commandemPath: shim.path, project: project, mode: "default", resume: nil, model: "default", agent: "codex")
        try await wait { chat.connected && !chat.loading }
        chat.send("request approval")
        try await wait { chat.pendingConfirm != nil }
        let first = try XCTUnwrap(chat.pendingConfirm)
        XCTAssertTrue(first.preview.contains("git push origin main"))
        XCTAssertTrue(chat.busy)
        chat.decide(first.id, allow: true)
        try await wait { !chat.busy && chat.messages.contains { $0.text == "decision=accept" } }
        XCTAssertTrue(chat.tokenUsageReported)
        XCTAssertEqual(chat.promptTokens, 1234)
        XCTAssertEqual(chat.outputTokens, 56)
        XCTAssertNil(chat.pendingConfirm)
        XCTAssertEqual(chat.sessionID, "owned-codex")
        chat.send("deny approval")
        try await wait { chat.pendingConfirm != nil }
        let second = try XCTUnwrap(chat.pendingConfirm)
        XCTAssertNotEqual(second.id, first.id, "Vendor request IDs repeat across processes; UI IDs must not")
        chat.decide(second.id, allow: false)
        try await wait { !chat.busy && chat.messages.contains { $0.text == "decision=decline" } }
        chat.send("cancel approval")
        try await wait { chat.pendingConfirm != nil }
        chat.interrupt()
        try await wait { !chat.busy && chat.pendingConfirm == nil }
        XCTAssertEqual(chat.sessionID, "owned-codex")
    }
    private func wait(_ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(10)
        while !condition() && Date() < deadline { try await Task.sleep(nanoseconds: 20_000_000) }
        XCTAssertTrue(condition(), "Codex approval transport timed out")
        if !condition() { throw NSError(domain: "CodexApprovalIntegrationTests", code: 1) }
    }
}
