import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ContextMenuActionTests: XCTestCase {
    private enum ID: String, ContextMenuActionID {
        case copy, reply, blocked
        var menuIdentifier: String { "synthetic.menu." + rawValue }
    }

    private func invoke(_ item: NSMenuItem) throws {
        let target = try XCTUnwrap(item.target as? NSObject)
        let selector = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: selector))
        _ = target.perform(selector, with: item)
    }

    func testSameLabelDistinctIdentitiesAndCanonicalClosureAcrossNativeAndDeferred() throws {
        var calls: [ID] = []
        let entries: [ContextMenuEntry<ID>] = [
            .action(.init(id: .copy, title: "Same label", checked: true) { calls.append(.copy) }),
            .action(.init(id: .reply, title: "Same label", checked: false) { calls.append(.reply) })
        ]
        let native = ContextMenuPresentation.nativeMenu(entries)
        XCTAssertEqual(native.items.map { $0.identifier?.rawValue },
                       [ID.copy.menuIdentifier, ID.reply.menuIdentifier])
        XCTAssertEqual(native.items.map(\.state), [.on, .off])
        XCTAssertEqual(calls, [], "descriptor and adapter construction cannot perform actions")
        try invoke(native.items[0]); try invoke(native.items[1])
        XCTAssertEqual(calls, [.copy, .reply], "same labels must not merge distinct semantic operations")
        // Native targets are weak; production keeps the coordinator alive.
        let deferredCoordinator = DeferredMenu.Coordinator(items: {
            ContextMenuPresentation.deferredItems(entries)
        }, contextItems: nil)
        let deferred = deferredCoordinator.makePrimaryMenu()
        try invoke(deferred.items[1]); try invoke(deferred.items[0])
        XCTAssertEqual(calls, [.copy, .reply, .reply, .copy],
                       "both real menu targets must dispatch the exact supplied canonical closure")
        // DeferredMenu.Item has no semantic ID field. This test proves dispatch
        // parity, not retained native identifier or keyboard/VoiceOver behavior.
    }

    func testDisabledDescriptorCannotDispatchAndNativeExplainsReason() {
        var calls = 0
        let descriptor = ContextMenuAction(id: ID.blocked, title: "Edit", checked: false,
                                          disabledReason: "A turn is running") { calls += 1 }
        descriptor.perform()
        let entries: [ContextMenuEntry<ID>] = [.action(descriptor)]
        let item = ContextMenuPresentation.nativeMenu(entries).items[0]
        XCTAssertFalse(item.isEnabled)
        XCTAssertEqual(item.toolTip, "A turn is running")
        XCTAssertEqual(item.accessibilityHelp(), "A turn is running")
        XCTAssertNil(item.action)
        let deferred = ContextMenuPresentation.deferredItems(entries)[0]
        XCTAssertTrue(deferred.disabled)
        XCTAssertEqual(deferred.toolTip, "A turn is running")
        deferred.action?() // adversarial direct closure bypass still cannot act
        XCTAssertEqual(calls, 0)
        let enabled = ContextMenuAction(id: ID.copy, title: "Edit") { calls += 1 }
        enabled.perform()
        XCTAssertEqual(calls, 1, "opposite enabled action must demonstrate the counter discriminates")
    }

    func testAdapterAppendPreservesNativeResponderRowsAndTheirSubmenuIdentity() throws {
        let native = NSMenu()
        native.autoenablesItems = true
        let copy = NSMenuItem(title: "Copy sentinel", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        let services = NSMenuItem(title: "Services sentinel", action: nil, keyEquivalent: "")
        let servicesMenu = NSMenu()
        services.submenu = servicesMenu
        native.addItem(copy); native.addItem(services)
        let entries: [ContextMenuEntry<ID>] = [.separator, .action(.init(id: .reply, title: "Reply") {})]
        ContextMenuPresentation.append(entries, to: native)
        XCTAssertTrue(native.autoenablesItems, "native responder validation remains enabled")
        XCTAssertTrue(native.items[0] === copy)
        XCTAssertTrue(native.items[1] === services)
        XCTAssertTrue(services.submenu === servicesMenu)
        XCTAssertEqual(copy.action, #selector(NSText.copy(_:)))
        XCTAssertNil(copy.target, "responder-chain target must remain nil")
        XCTAssertEqual(copy.keyEquivalent, "c")
        XCTAssertEqual(native.items.count, 4)
        XCTAssertTrue(native.items[2].isSeparatorItem)
        XCTAssertEqual(native.items[3].identifier?.rawValue, ID.reply.menuIdentifier)
    }

    func testClosedDeferredMenuDoesNotBuildAndConstructionDoesNotRunLeafEffect() throws {
        var builds = 0, effects = 0
        let descriptor = ContextMenuAction(id: ID.copy, title: "Copy") { effects += 1 }
        let coordinator = DeferredMenu.Coordinator(items: { [] }, contextItems: {
            builds += 1
            return ContextMenuPresentation.deferredItems([.action(descriptor)])
        })
        XCTAssertEqual(builds, 0)
        XCTAssertEqual(effects, 0)
        let menu = try XCTUnwrap(coordinator.makeContextMenu())
        XCTAssertEqual(builds, 1)
        XCTAssertEqual(effects, 0)
        try invoke(menu.items[0])
        XCTAssertEqual(effects, 1)
        // This counter witnesses deferred leaf effect delivery. It does not
        // assert that arbitrary uninstrumented dependencies never perform IO.
    }
}
