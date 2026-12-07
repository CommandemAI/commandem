import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatMessageMenuTests: XCTestCase {
    private final class Calls {
        var texts: [String] = []
        var edited: [CommandemChat.ChatMessage] = []
        var contexts: [Int] = []
        var retries = 0
        var unrelated = 0
        var attention: [(AttentionFeedbackLabel, UUID)] = []
        var total: Int { texts.count + edited.count + contexts.count + retries + unrelated + attention.count }
    }

    private func actions(_ calls: Calls, speech: Bool = true, context: Bool = true) -> ChatRowActions {
        var actions = ChatRowActions(
            copy: { calls.texts.append("copy:" + $0) },
            reply: { calls.texts.append("reply:" + $0) },
            editRewind: { calls.edited.append($0) },
            copyToComposer: { calls.texts.append("composer:" + $0) },
            resend: { calls.texts.append("resend:" + $0) },
            retry: { calls.retries += 1 },
            toggleTool: { _ in calls.unrelated += 1 },
            openFile: { _ in calls.unrelated += 1 })
        if speech { actions.readAloud = { calls.texts.append("speech:" + $0) } }
        if context { actions.openContext = { calls.contexts.append($0) } }
        return actions
    }

    private func entries(role: String, entryPoint: ChatMessageMenu.EntryPoint = .contextMenu,
                         busy: Bool = false, userIndex: Int? = 3, contextTurn: Int? = 7,
                         speech: Bool = true, context: Bool = true,
                         dispatch: @escaping (ChatMessageMenu.Action) -> Void = { _ in })
        -> [ContextMenuEntry<ChatMessageMenu.Action>] {
        let callbacks = actions(Calls(), speech: speech, context: context)
        let snapshot = ChatMessageMenu.Snapshot(role: role, busy: busy, userIndex: userIndex,
                                                contextTurn: contextTurn, actions: callbacks)
        return ChatMessageMenu.entries(snapshot: snapshot, entryPoint: entryPoint, dispatch: dispatch)
    }

    private func leaves(_ entries: [ContextMenuEntry<ChatMessageMenu.Action>])
        -> [ContextMenuAction<ChatMessageMenu.Action>] {
        entries.compactMap { entry in
            if case .action(let action) = entry { return action }
            return nil
        }
    }

    private func ids(role: String, entryPoint: ChatMessageMenu.EntryPoint = .contextMenu,
                     busy: Bool = false, userIndex: Int? = 3, contextTurn: Int? = 7,
                     speech: Bool = true, context: Bool = true) -> [ChatMessageMenu.Action] {
        leaves(entries(role: role, entryPoint: entryPoint, busy: busy, userIndex: userIndex,
                       contextTurn: contextTurn, speech: speech, context: context)).map(\.id)
    }

    private func invoke(_ item: NSMenuItem) throws {
        let target = try XCTUnwrap(item.target as? NSObject)
        let selector = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: selector))
        _ = target.perform(selector, with: item)
    }

    func testKnownRolesPreserveLegacyActionOrderAndLiteralLabelsAcrossBothMenus() {
        let cases: [(String, [ChatMessageMenu.Action], [String])] = [
            ("system", [.copy], ["Copy"]),
            ("user", [.copy, .reply, .inspectContext, .editRewind, .copyToComposer, .resend],
             ["Copy", "Reply", "What did the model get?", "Edit & rewind to here", "Copy to composer", "Resend"]),
            ("assistant", [.copy, .reply, .readAloud, .retry], ["Copy", "Reply", "Read Aloud", "Retry"])
        ]
        for point in [ChatMessageMenu.EntryPoint.contextMenu, .moreActions] {
            for (role, expectedIDs, labels) in cases {
                let actual = leaves(entries(role: role, entryPoint: point))
                XCTAssertEqual(actual.map(\.id), expectedIDs)
                XCTAssertEqual(actual.map(\.title), labels)
                XCTAssertTrue(actual.allSatisfy(\.isEnabled), "legacy omitted inadmissible actions instead of disabling them")
                XCTAssertEqual(Set(actual.map { $0.id.menuIdentifier }).count, actual.count)
            }
        }
        XCTAssertEqual(ChatMessageMenu.Action.allCases.map(\.rawValue),
                       ["copy", "reply", "readAloud", "inspectContext", "editRewind", "copyToComposer", "resend", "retry", "notForMe", "shouldHaveFlagged"],
                       "Regenerate and other new fork shortcuts stay absent")
    }

    func testEditRequiresIndexedIdleUserWithoutChangingExistingBusyResendOrRetryPolicy() {
        for point in [ChatMessageMenu.EntryPoint.contextMenu, .moreActions] {
            XCTAssertTrue(ids(role: "user", entryPoint: point).contains(.editRewind))
            XCTAssertFalse(ids(role: "user", entryPoint: point, busy: true).contains(.editRewind))
            XCTAssertFalse(ids(role: "user", entryPoint: point, userIndex: nil).contains(.editRewind))
            XCTAssertFalse(ids(role: "assistant", entryPoint: point).contains(.editRewind))
            XCTAssertTrue(ids(role: "user", entryPoint: point, busy: true).contains(.resend),
                          "U1 must not silently add a busy guard absent from either existing menu")
            XCTAssertTrue(ids(role: "assistant", entryPoint: point, busy: true).contains(.retry))
        }
    }

    func testContextRequiresBothExactTurnAndExistingCallbackAndSpeechRequiresCallback() {
        for point in [ChatMessageMenu.EntryPoint.contextMenu, .moreActions] {
            XCTAssertTrue(ids(role: "user", entryPoint: point).contains(.inspectContext))
            XCTAssertFalse(ids(role: "user", entryPoint: point, contextTurn: nil).contains(.inspectContext))
            XCTAssertFalse(ids(role: "user", entryPoint: point, context: false).contains(.inspectContext))
            XCTAssertFalse(ids(role: "assistant", entryPoint: point).contains(.inspectContext))
            XCTAssertTrue(ids(role: "assistant", entryPoint: point).contains(.readAloud))
            XCTAssertFalse(ids(role: "assistant", entryPoint: point, speech: false).contains(.readAloud))
            XCTAssertFalse(ids(role: "user", entryPoint: point).contains(.readAloud))
            XCTAssertFalse(ids(role: "system", entryPoint: point).contains(.readAloud))
        }
    }

    func testUnknownRoleRetainsDocumentedEntryPointSpeechDifferenceWithoutPolicyGuess() {
        XCTAssertEqual(ids(role: "synthetic-unknown-role", entryPoint: .contextMenu),
                       [.copy, .reply, .readAloud, .retry])
        XCTAssertEqual(ids(role: "synthetic-unknown-role", entryPoint: .moreActions), [.copy, .reply, .retry])
        XCTAssertEqual(ids(role: "synthetic-unknown-role", entryPoint: .contextMenu, speech: false),
                       [.copy, .reply, .retry])
    }

    func testFactoryAndAdaptersHaveZeroCanonicalEffectsUntilAnAdmittedSelection() throws {
        let calls = Calls()
        let callbacks = actions(calls)
        let message = CommandemChat.ChatMessage(role: "assistant", text: "synthetic answer")
        let snapshot = ChatMessageMenu.Snapshot(role: message.role, busy: false, userIndex: nil,
                                                contextTurn: nil, actions: callbacks)
        let entries = ChatMessageMenu.entries(snapshot: snapshot, entryPoint: .moreActions) { action in
            ChatMessageMenu.perform(action, message: message, contextTurn: nil, actions: callbacks)
        }
        _ = ContextMenuItems(entries: entries)
        let native = ContextMenuPresentation.nativeMenu(entries)
        _ = ContextMenuPresentation.deferredItems(entries)
        XCTAssertEqual(calls.total, 0)
        try invoke(native.items[2])
        XCTAssertEqual(calls.texts, ["speech:synthetic answer"], "opposite actual selection proves effect counter delivery")
        XCTAssertEqual(calls.total, 1)
    }

    func testCentralDispatcherForwardsExactMessageTextMessageAndContextValuesOnce() {
        let calls = Calls()
        var callbacks = actions(calls)
        let message = CommandemChat.ChatMessage(role: "user", text: "synthetic exact body")
        callbacks.attentionFeedback = { label, seen in calls.attention.append((label, seen.id)) }
        for action in ChatMessageMenu.Action.allCases {
            ChatMessageMenu.perform(action, message: message, contextTurn: 17, actions: callbacks)
        }
        XCTAssertEqual(calls.texts, ["copy:synthetic exact body", "reply:synthetic exact body",
                                    "speech:synthetic exact body", "composer:synthetic exact body",
                                    "resend:synthetic exact body"])
        XCTAssertEqual(calls.edited, [message])
        XCTAssertEqual(calls.contexts, [17])
        XCTAssertEqual(calls.retries, 1)
        XCTAssertEqual(calls.unrelated, 0, "menu operations cannot accidentally toggle tools or open paths")
        XCTAssertEqual(calls.attention.map(\.0), [.falseFlag, .missedAsk])
        XCTAssertEqual(calls.attention.map(\.1), [message.id, message.id])
        XCTAssertEqual(calls.total, ChatMessageMenu.Action.allCases.count)
    }

    func testNativeAndDeferredSelectionReachSameDispatcherAndRetainDistinctMessageIdentity() throws {
        let calls = Calls()
        let callbacks = actions(calls)
        let first = CommandemChat.ChatMessage(role: "user", text: "same synthetic text")
        let second = CommandemChat.ChatMessage(role: "user", text: "same synthetic text")
        XCTAssertNotEqual(first.id, second.id)
        func bound(_ message: CommandemChat.ChatMessage) -> [ContextMenuEntry<ChatMessageMenu.Action>] {
            ChatMessageMenu.entries(snapshot: .init(role: message.role, busy: false, userIndex: 2,
                                                    contextTurn: 9, actions: callbacks), entryPoint: .moreActions) { action in
                ChatMessageMenu.perform(action, message: message, contextTurn: 9, actions: callbacks)
            }
        }
        let native = ContextMenuPresentation.nativeMenu(bound(first))
        let coordinator = DeferredMenu.Coordinator(items: {
            ContextMenuPresentation.deferredItems(bound(second))
        }, contextItems: nil)
        let deferred = coordinator.makePrimaryMenu()
        let firstEdit = try XCTUnwrap(native.items.first { $0.identifier?.rawValue == ChatMessageMenu.Action.editRewind.menuIdentifier })
        let secondEdit = try XCTUnwrap(deferred.items.first { $0.title == "Edit & rewind to here" })
        XCTAssertEqual(calls.total, 0)
        try invoke(secondEdit); try invoke(firstEdit)
        XCTAssertEqual(calls.edited.map(\.id), [second.id, first.id])
        XCTAssertEqual(calls.total, 2)
    }

    func testOptionalDispatchWithMissingSpeechOrContextIsNoOpWithoutFallbackWork() {
        let calls = Calls()
        let callbacks = actions(calls, speech: false, context: false)
        let message = CommandemChat.ChatMessage(role: "assistant", text: "synthetic body")
        ChatMessageMenu.perform(.readAloud, message: message, contextTurn: 7, actions: callbacks)
        ChatMessageMenu.perform(.inspectContext, message: message, contextTurn: 7, actions: callbacks)
        let contextCallbacks = actions(calls, context: true)
        ChatMessageMenu.perform(.inspectContext, message: message, contextTurn: nil, actions: contextCallbacks)
        XCTAssertEqual(calls.total, 0)
        ChatMessageMenu.perform(.copy, message: message, contextTurn: nil, actions: callbacks)
        XCTAssertEqual(calls.texts, ["copy:synthetic body"])
    }

    func testAttentionActionIsAssistantOnlyAndFollowsTheFlag() {
        XCTAssertFalse(ids(role: "assistant").contains(.notForMe))
        XCTAssertFalse(ids(role: "assistant").contains(.shouldHaveFlagged))
        XCTAssertNil(ChatMessageMenu.attentionBarItem(role: "assistant", flagged: true, wired: false))
        XCTAssertNil(ChatMessageMenu.attentionBarItem(role: "user", flagged: true, wired: true))
        XCTAssertNil(ChatMessageMenu.attentionBarItem(role: "system", flagged: false, wired: true))

        func wired(role: String, flagged: Bool, point: ChatMessageMenu.EntryPoint) -> [(ChatMessageMenu.Action, String)] {
            let calls = Calls()
            var callbacks = actions(calls)
            callbacks.attentionFeedback = { _, _ in }
            let snapshot = ChatMessageMenu.Snapshot(role: role, busy: false, userIndex: nil,
                                                    contextTurn: nil, actions: callbacks, attentionFlagged: flagged)
            return leaves(ChatMessageMenu.entries(snapshot: snapshot, entryPoint: point, dispatch: { _ in }))
                .map { ($0.id, $0.title) }
        }
        for point in [ChatMessageMenu.EntryPoint.contextMenu, .moreActions] {
            let plain = wired(role: "assistant", flagged: false, point: point)
            XCTAssertEqual(plain.last?.0, .shouldHaveFlagged)
            XCTAssertEqual(plain.last?.1, "Should have flagged me")
            XCTAssertFalse(plain.map(\.0).contains(.notForMe))
            let flagged = wired(role: "assistant", flagged: true, point: point)
            XCTAssertEqual(flagged.last?.0, .notForMe)
            XCTAssertEqual(flagged.last?.1, "Not for me")
            XCTAssertFalse(flagged.map(\.0).contains(.shouldHaveFlagged))
            XCTAssertFalse(wired(role: "user", flagged: true, point: point).map(\.0).contains(.notForMe))
            XCTAssertFalse(wired(role: "system", flagged: true, point: point).map(\.0).contains(.notForMe))
        }
        let flaggedItem = ChatMessageMenu.attentionBarItem(role: "assistant", flagged: true, wired: true)
        XCTAssertEqual(flaggedItem?.title, "Not for me")
        XCTAssertEqual(flaggedItem?.symbol, "bell.slash")
        XCTAssertEqual(flaggedItem?.action, ChatMessageMenu.notForMeActionID)
        let otherItem = ChatMessageMenu.attentionBarItem(role: "assistant", flagged: false, wired: true)
        XCTAssertEqual(otherItem?.title, "Should have flagged me")
        XCTAssertEqual(otherItem?.symbol, "exclamationmark.bubble")
        XCTAssertEqual(otherItem?.action, ChatMessageMenu.missedAskActionID)
    }
}
