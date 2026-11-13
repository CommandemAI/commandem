import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Own offscreen windows, private theme/defaults, injected reads/clipboard only.
/// No dwell, provider, CLI, real pasteboard, App activation or global input.
@MainActor
final class ChatTabNameUITests: XCTestCase {
    private typealias Lookup = (Int) async -> ChatTabNameLookup?
    private typealias Identity = (Int) -> [Data]?
    private func snapshot(_ names: ChatTabNameLookup?) -> ChatTabHoverSnapshot {
        ChatTabHoverSnapshot(project: "Name fixture", agentLabel: "Fixture engine",
            modelLabel: "Fixture model", effortLabel: "High", stateLabel: "Idle",
            contextDetail: "Context unavailable", permanentNames: names)
    }
    private func identity(_ scope: String = "fixture-scope") -> Identity {
        { _ in [Data(scope.utf8)] }
    }
    private func apply(_ bar: ChatTabBarView, scope: String = "fixture-scope", file: Bool = false,
                       lookup: Lookup?, identity: Identity?, feedback: ((String) -> Void)? = nil,
                       onSelect: @escaping (Int) -> Void = { _ in }) {
        bar.apply(items: [0, 17].map {
            .init(id: $0, title: "Same fixture label", agent: "local", busy: false,
                  filePath: file ? "fixture.txt" : nil)
        }, selected: 0, paneKey: "name-ui-fixture", accent: .systemPurple,
            style: .glass, dark: true, canStartDrag: false, onSelect: onSelect,
            onClose: { _ in }, closable: { _ in false }, onMove: nil,
            onMoveToOtherPane: nil, moveAction: { _, _ in nil }, hoverScope: scope,
            tabNameLookup: lookup, tabNameIdentity: identity, nameCopyFeedback: feedback)
    }
    private func mount(lookup: Lookup?, identity: Identity?, file: Bool = false,
                       write: @escaping (String) -> Void, feedback: ((String) -> Void)? = nil,
                       onSelect: @escaping (Int) -> Void = { _ in }) -> (NSWindow, ChatTabBarView) {
        _ = NSApplication.shared
        let bar = ChatTabBarView()
        bar.copyNameText = write // Install before constructing any menu capability.
        apply(bar, file: file, lookup: lookup, identity: identity, feedback: feedback, onSelect: onSelect)
        bar.frame = NSRect(x: 0, y: 0, width: 640, height: 40)
        let window = NSWindow(contentRect: NSRect(x: -9000, y: -9000, width: 640, height: 40),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = bar
        bar.layoutSubtreeIfNeeded()
        XCTAssertFalse(window.isVisible)
        XCTAssertFalse(window.isKeyWindow)
        return (window, bar)
    }
    private func close(_ window: NSWindow) {
        window.contentView = nil
        window.close()
    }
    private func event() throws -> NSEvent {
        try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
            eventNumber: 0, clickCount: 1, pressure: 1))
    }
    private func copyItem(_ chip: ChatTabChipView) throws -> (NSMenu, NSMenuItem) {
        // Baseline omits this row. Throw immediately before any async waits.
        let menu = try XCTUnwrap(chip.menu(for: event()), "Copy @name menu is missing")
        let item = try XCTUnwrap(menu.items.first { $0.title == "Copy @name" }, "Copy @name row is missing")
        XCTAssertEqual(item.identifier?.rawValue, "chat.tab.context.copyName")
        XCTAssertTrue(menu.autoenablesItems)
        XCTAssertTrue(menu.delegate === chip)
        return (menu, item)
    }
    private func invoke(_ item: NSMenuItem) throws {
        let selector = try XCTUnwrap(item.action)
        let target = try XCTUnwrap(item.target as? NSObject)
        XCTAssertTrue(target.responds(to: selector))
        _ = target.perform(selector, with: item)
    }
    private func pending(_ chip: ChatTabChipView) throws -> Task<Void, Never> {
        try XCTUnwrap(chip.pendingNameCopyForTesting, "exact async copy task was not installed")
    }
    private func accessibleText(_ host: NSView) throws -> String {
        var pending: [NSObject] = [host], visited = Set<ObjectIdentifier>(), text: [String] = []
        while !pending.isEmpty, visited.count < 4096 {
            let node = pending.removeFirst()
            guard visited.insert(ObjectIdentifier(node)).inserted else { continue }
            for name in ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"] {
                let selector = NSSelectorFromString(name)
                if node.responds(to: selector), let value = node.perform(selector)?.takeUnretainedValue() as? String {
                    text.append(value)
                }
            }
            for name in ["accessibilityChildren", "accessibilityContents"] {
                let selector = NSSelectorFromString(name)
                if node.responds(to: selector), let children = node.perform(selector)?.takeUnretainedValue() as? NSArray {
                    for index in 0..<min(children.count, 4096) {
                        if let child = children.object(at: index) as? NSObject { pending.append(child) }
                    }
                }
            }
            for key in [NSAccessibility.Attribute.value, .title, .description] {
                if let value = node.accessibilityAttributeValue(key) as? String { text.append(value) }
            }
            for key in [NSAccessibility.Attribute.children, .contents] {
                if let children = node.accessibilityAttributeValue(key) as? NSArray {
                    for index in 0..<min(children.count, 4096) {
                        if let child = children.object(at: index) as? NSObject { pending.append(child) }
                    }
                }
            }
            if let view = node as? NSView { pending += view.subviews }
        }
        XCTAssertTrue(pending.isEmpty, "owned AX traversal exceeded its bound")
        return text.joined(separator: "\n")
    }

    func testHoverPresenterShowsExactPermanentNamesAndDistinctMissingStates() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        XCTAssertNil(ChatTabHoverCard.nameDetail(for: snapshot(nil)))
        XCTAssertEqual(ChatTabHoverCard.nameDetail(for: snapshot(.available(["zeta", "alpha"]))),
            "Names: @alpha, @zeta")
        XCTAssertEqual(ChatTabHoverCard.nameDetail(for: snapshot(.available([]))), "No permanent @name assigned")
        XCTAssertEqual(ChatTabHoverCard.nameDetail(for: snapshot(.unavailable)), "Permanent @name unavailable")
        let many = ChatTabNameLookup.available(["f", "e", "d", "c", "b", "a"])
        XCTAssertEqual(ChatTabHoverCard.nameDetail(for: snapshot(many)),
            "Names: @a, @b, @c, @d and 2 more; Copy @name copies all")
    }

    func testFactoryCopyConstructionIsInertAndDispatchesOnlyEnabledCapability() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        var calls = 0
        XCTAssertTrue(ChatTabContextMenu.actions(moveLeft: nil, moveRight: nil, moveToOtherPane: nil).isEmpty)
        let actions = ChatTabContextMenu.actions(moveLeft: nil, moveRight: nil,
            moveToOtherPane: nil, copyName: { calls += 1 })
        XCTAssertEqual(calls, 0)
        let action = try XCTUnwrap(actions.first { $0.title == "Copy @name" })
        XCTAssertEqual(action.id.menuIdentifier, "chat.tab.context.copyName")
        let id = try XCTUnwrap(ChatTabContextMenu.Action(rawValue: "copyName"))
        let disabled = try XCTUnwrap(ChatTabContextMenu.actions(moveLeft: nil, moveRight: nil,
            moveToOtherPane: nil, copyName: { calls += 1 },
            disabledReasons: [id: "Fixture owner refused copy"]).first)
        disabled.perform()
        XCTAssertEqual(calls, 0)
        action.perform()
        XCTAssertEqual(calls, 1)
    }

    func testMountedNativeMenuAndAXCopyExactClickedTabWithoutSelectingOrEagerRead() async throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        var ids: [Int] = [], clipboard: [String] = [], selected: [Int] = [], feedback: [String] = []
        let (window, bar) = mount(lookup: { id in ids.append(id); return .available(["zeta", "alpha"]) },
            identity: identity(), write: { clipboard.append($0) }, feedback: { feedback.append($0) },
            onSelect: { selected.append($0) })
        defer { close(window) }
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        let (menu, item) = try copyItem(chip)
        defer { chip.menuDidClose(menu) }
        let ax = try XCTUnwrap(chip.accessibilityCustomActions()?.first { $0.name == "Copy @name" })
        XCTAssertTrue(ids.isEmpty, "mount/menu/AX construction must remain demand-only")
        XCTAssertTrue(clipboard.isEmpty)
        try invoke(item)
        let nativeTask = try pending(chip)
        await nativeTask.value
        XCTAssertEqual(ids, [17])
        XCTAssertEqual(clipboard, ["@alpha\n@zeta"])
        XCTAssertEqual(ax.handler?(), true)
        let axTask = try pending(chip)
        await axTask.value
        XCTAssertEqual(ids, [17, 17])
        XCTAssertEqual(clipboard, ["@alpha\n@zeta", "@alpha\n@zeta"])
        XCTAssertEqual(feedback, ["Copied tab @names", "Copied tab @names"])
        XCTAssertTrue(selected.isEmpty)
        XCTAssertEqual(bar.selectedID, 0)
    }

    func testPendingCopyCannotWriteAfterByteDifferentScopeRemount() async throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let started = expectation(description: "owned copy lookup entered")
        var completion: CheckedContinuation<ChatTabNameLookup?, Never>?
        var clipboard: [String] = [], feedback: [String] = []
        let lookup: Lookup = { _ in await withCheckedContinuation { completion = $0; started.fulfill() } }
        let (window, bar) = mount(lookup: lookup, identity: identity(),
            write: { clipboard.append($0) }, feedback: { feedback.append($0) })
        defer { completion?.resume(returning: nil); close(window) }
        // First install the composed scope; only its UTF8 bytes will change.
        apply(bar, scope: "Caf\u{e9}", lookup: lookup, identity: identity(), feedback: { feedback.append($0) })
        let old = try XCTUnwrap(bar.chipView(for: 17))
        let (menu, item) = try copyItem(old)
        defer { old.menuDidClose(menu) }
        try invoke(item)
        let task = try pending(old)
        await fulfillment(of: [started], timeout: 2)
        let reply = try XCTUnwrap(completion)
        completion = nil
        let previousMount = bar.mountGeneration
        apply(bar, scope: "Cafe\u{301}", lookup: { _ in .available(["current"]) }, identity: identity(),
              feedback: { feedback.append($0) })
        XCTAssertNotEqual(bar.mountGeneration, previousMount)
        XCTAssertFalse(bar.chipView(for: 17) === old)
        reply.resume(returning: .available(["retired"]))
        await task.value
        XCTAssertTrue(clipboard.isEmpty)
        XCTAssertTrue(feedback.isEmpty)
        // Fresh exact owner is a positive control for the same clipboard trap.
        let fresh = try XCTUnwrap(bar.chipView(for: 17))
        let (freshMenu, freshItem) = try copyItem(fresh)
        defer { fresh.menuDidClose(freshMenu) }
        try invoke(freshItem)
        let freshTask = try pending(fresh)
        await freshTask.value
        XCTAssertEqual(clipboard, ["@current"])
    }

    func testPendingCopyCannotWriteAfterWindowDetach() async throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let started = expectation(description: "owned copy lookup entered before detach")
        var completion: CheckedContinuation<ChatTabNameLookup?, Never>?
        var clipboard: [String] = [], feedback: [String] = []
        let (window, bar) = mount(lookup: { _ in await withCheckedContinuation { completion = $0; started.fulfill() } },
            identity: identity(), write: { clipboard.append($0) }, feedback: { feedback.append($0) })
        defer { completion?.resume(returning: nil); close(window) }
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        let (menu, item) = try copyItem(chip)
        defer { chip.menuDidClose(menu) }
        try invoke(item)
        let task = try pending(chip)
        await fulfillment(of: [started], timeout: 2)
        let reply = try XCTUnwrap(completion)
        completion = nil
        window.contentView = nil
        reply.resume(returning: .available(["retired"]))
        await task.value
        XCTAssertTrue(clipboard.isEmpty)
        XCTAssertTrue(feedback.isEmpty)
    }

    func testUnavailableAndUnboundResultsReportWithoutChangingClipboard() async throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for result in [ChatTabNameLookup.unavailable, .available([])] {
            var clipboard: [String] = [], feedback: [String] = []
            let (window, bar) = mount(lookup: { _ in result }, identity: identity(),
                write: { clipboard.append($0) }, feedback: { feedback.append($0) })
            defer { close(window) }
            let chip = try XCTUnwrap(bar.chipView(for: 17))
            let (menu, item) = try copyItem(chip)
            defer { chip.menuDidClose(menu) }
            try invoke(item)
            let task = try pending(chip)
            await task.value
            XCTAssertTrue(clipboard.isEmpty)
            XCTAssertEqual(feedback, [result.detailText])
        }
    }

    func testFileTabCannotAcquireNameMenuOrAXFromConversationCallbacks() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        var reads = 0, writes = 0
        let (window, bar) = mount(lookup: { _ in reads += 1; return .available(["wrong"]) },
            identity: identity(), file: true, write: { _ in writes += 1 })
        defer { close(window) }
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        XCTAssertNil(chip.menu(for: try event()))
        XCTAssertNil(chip.accessibilityCustomActions())
        XCTAssertEqual(reads, 0)
        XCTAssertEqual(writes, 0)
    }

    func testMissingSourceIdentityCannotAcquireCopyCapability() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        var reads = 0, writes = 0
        let (window, bar) = mount(lookup: { _ in reads += 1; return .available(["wrong"]) },
            identity: nil, write: { _ in writes += 1 })
        defer { close(window) }
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        // A custom tab caption (Rename Tab) is display-only and never needs a
        // source identity, so its row may exist. The @name capabilities may not.
        let titles = (chip.menu(for: try event())?.items ?? []).map(\.title)
        XCTAssertFalse(titles.contains("Copy @name"))
        XCTAssertFalse(titles.contains("Rename @name\u{2026}"))
        let actionNames = (chip.accessibilityCustomActions() ?? []).map(\.name)
        XCTAssertFalse(actionNames.contains { $0.contains("@name") })
        XCTAssertEqual(reads, 0)
        XCTAssertEqual(writes, 0)
    }

    func testRetainedMenuRejectsChangedNamespaceOrCLIIdentityBeforeLookup() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for changedIndex in [0, 1] {
            var scope = [Data("P\u{1}tab:a".utf8), Data("/fixture/cli-a".utf8)]
            var reads = 0, writes = 0
            let (window, bar) = mount(lookup: { _ in reads += 1; return .available(["retired"]) },
                identity: { _ in scope }, write: { _ in writes += 1 })
            defer { close(window) }
            let chip = try XCTUnwrap(bar.chipView(for: 17))
            let (menu, item) = try copyItem(chip)
            defer { chip.menuDidClose(menu) }
            let mount = bar.mountGeneration
            scope[changedIndex].append(0x62)
            try invoke(item)
            XCTAssertEqual(bar.mountGeneration, mount, "the source fence must work without remount")
            XCTAssertNil(chip.pendingNameCopyForTesting, "refused context must not start lookup")
            XCTAssertEqual(reads, 0)
            XCTAssertEqual(writes, 0)
        }
    }

    func testPendingCopyRejectsChangedNamespaceOrCLIIdentityWithoutRemount() async throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for changedIndex in [0, 1] {
            let started = expectation(description: "lookup entered for source-fence arm \(changedIndex)")
            var completion: CheckedContinuation<ChatTabNameLookup?, Never>?
            var scope = [Data("P\u{1}tab:a".utf8), Data("/fixture/cli-a".utf8)]
            var writes: [String] = [], feedback: [String] = []
            let (window, bar) = mount(lookup: { _ in await withCheckedContinuation { completion = $0; started.fulfill() } },
                identity: { _ in scope }, write: { writes.append($0) }, feedback: { feedback.append($0) })
            defer { completion?.resume(returning: nil); close(window) }
            let chip = try XCTUnwrap(bar.chipView(for: 17))
            let (menu, item) = try copyItem(chip)
            defer { chip.menuDidClose(menu) }
            try invoke(item)
            let task = try pending(chip)
            await fulfillment(of: [started], timeout: 2)
            let reply = try XCTUnwrap(completion)
            completion = nil
            let mount = bar.mountGeneration
            scope[changedIndex].append(0x62)
            reply.resume(returning: .available(["retired"]))
            await task.value
            XCTAssertEqual(bar.mountGeneration, mount)
            XCTAssertTrue(writes.isEmpty)
            XCTAssertTrue(feedback.isEmpty)
        }
    }

    func testHoverRequestIdentityPreservesProjectNamespaceAndCLIUTF8Bytes() {
        func request(_ project: String, _ namespace: String, _ cli: String) -> ChatTabHoverSnapshotProvider.RequestIdentity {
            .init(project: project, namespace: namespace, agent: "local", configuredModel: "fixture",
                  effort: "high", account: "fixture", sessionID: nil, chatIdentity: nil, commandemPath: cli)
        }
        let composed = "Caf\u{e9}", decomposed = "Cafe\u{301}"
        let baseline = request(composed, "P\u{1}tab:\u{e9}", "/fixture/Caf\u{e9}")
        XCTAssertEqual(baseline, request(composed, "P\u{1}tab:\u{e9}", "/fixture/Caf\u{e9}"))
        XCTAssertNotEqual(baseline, request(decomposed, "P\u{1}tab:\u{e9}", "/fixture/Caf\u{e9}"))
        XCTAssertNotEqual(baseline, request(composed, "P\u{1}tab:e\u{301}", "/fixture/Caf\u{e9}"))
        XCTAssertNotEqual(baseline, request(composed, "P\u{1}tab:\u{e9}", "/fixture/Cafe\u{301}"))
    }

    private struct NameRenderCapture {
        let png: Data
        let raster: Data
        let text: String
        let stableAndAdmitted: Bool
        let layoutPasses: Int
    }

    /// Uses the existing PostTalkRedesignRenderTests visible-offscreen host;
    /// adapts Snapshot.settleUntilStable's bounded pixel comparison instead of
    /// sleeping an arbitrary fixed interval. Required mounted AX copy must be
    /// present before stability is accepted. A flat-background arm has no copy.
    private func captureNameRender(_ view: AnyView, dark: Bool, expected: String?) throws -> NameRenderCapture {
        let width: CGFloat = 380, height: CGFloat = 430
        let root = view.frame(width: width, height: height)
            .background(Color(nsColor: .windowBackgroundColor))
            .environment(\.colorScheme, dark ? .dark : .light)
            .environment(\.accessibilityEnabled, true)
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(x: 0, y: 0, width: width, height: height)
        let window = NSWindow(contentRect: NSRect(x: -12000, y: -12000, width: width, height: height),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.initialFirstResponder = nil
        window.contentView = host
        window.setIsVisible(true) // Own offscreen window, never make key/activate.
        window.makeFirstResponder(nil)
        defer { window.orderOut(nil); close(window) }
        XCTAssertTrue(window.isVisible)
        XCTAssertFalse(window.isKeyWindow)
        let deadline = Date().addingTimeInterval(0.8) // Existing Snapshot cap.
        var previous: Data?
        var last: NameRenderCapture?
        var passes = 0
        repeat {
            host.layoutSubtreeIfNeeded()
            let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: bitmap)
            let plane = try XCTUnwrap(bitmap.bitmapData)
            let raster = Data(bytes: plane, count: bitmap.bytesPerRow * bitmap.pixelsHigh)
            let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            let text = try accessibleText(host)
            passes += 1
            let admitted = expected.map { text.contains("Name fixture") && text.contains($0) } ?? true
            let settled = admitted && previous == raster
            let captured = NameRenderCapture(png: png, raster: raster, text: text,
                stableAndAdmitted: settled, layoutPasses: passes)
            if settled { return captured }
            last = captured
            previous = raster
            // Bounded event-loop progress, not a background sleep/poll chain.
            _ = RunLoop.current.run(mode: .default, before: min(deadline, Date().addingTimeInterval(0.04)))
        } while Date() < deadline
        return try XCTUnwrap(last) // Keep the last frame; caller marks unsettled INVALID.
    }

    private func writeNameRender(_ capture: NameRenderCapture, directory: URL, name: String) throws {
        for (suffix, bytes) in [(".png", capture.png), ("-ax.txt", Data(capture.text.utf8))] {
            let output = directory.appendingPathComponent(name + suffix)
            try bytes.write(to: output)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: output.path)
        }
    }

    func testOwnedOffscreenHoverRenderIncludesNameDetail() throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_TAB_NAME_RENDER_DIR"] else {
            throw XCTSkip("optional owned offscreen render output only")
        }
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let directory = URL(fileURLWithPath: path).resolvingSymlinksInPath()
        let temporary = URL(fileURLWithPath: NSTemporaryDirectory()).resolvingSymlinksInPath().path
        let attributes = try FileManager.default.attributesOfItem(atPath: directory.path)
        let isDirectory = attributes[.type] as? FileAttributeType == .typeDirectory
        let ownerMatches = (attributes[.ownerAccountID] as? NSNumber)?.uint32Value == getuid()
        let mode = (attributes[.posixPermissions] as? NSNumber)?.intValue ?? 0
        // Resolve both sides with Foundation: macOS may spell the same
        // physical /private/tmp directory as /tmp and ignores this test's
        // TMPDIR in NSTemporaryDirectory. Keep the physical scratch boundary.
        let scratchRoot = URL(fileURLWithPath: "/tmp", isDirectory: true).resolvingSymlinksInPath().path
        let underPhysicalTmp = directory.path.hasPrefix(scratchRoot + "/")
        let underTemporary = directory.path.hasPrefix(temporary + "/")
        guard isDirectory, ownerMatches, mode & 0o077 == 0,
              underPhysicalTmp || underTemporary else {
            XCTFail("render destination must be an existing private owned scratch directory; "
                + "directory=\(isDirectory) owner=\(ownerMatches) mode=\(String(mode, radix: 8)) "
                + "physicalTmp=\(underPhysicalTmp) temporary=\(underTemporary) "
                + "output=\(directory.path) temporaryRoot=\(temporary)")
            return
        }
        _ = NSApplication.shared
        let states: [(String, ChatTabNameLookup, String)] = [
            ("named", .available(["zeta", "alpha"]), "Names: @alpha, @zeta"),
            ("unbound", .available([]), "No permanent @name assigned"),
            ("unavailable", .unavailable, "Permanent @name unavailable")
        ]
        var evidence: [[String: Any]] = []
        for dark in [false, true] {
            let appearance = dark ? "dark" : "light"
            let flat = try captureNameRender(AnyView(Color(nsColor: .windowBackgroundColor)), dark: dark, expected: nil)
            try writeNameRender(flat, directory: directory, name: "chat-tab-name-flat-" + appearance)
            XCTAssertTrue(flat.stableAndAdmitted, "flat-background positive rendering control must settle")
            for (name, value, expected) in states {
                let captured = try captureNameRender(AnyView(ChatTabHoverCard(snapshot: snapshot(value))),
                    dark: dark, expected: expected)
                try writeNameRender(captured, directory: directory, name: "chat-tab-name-" + name + "-" + appearance)
                XCTAssertTrue(captured.stableAndAdmitted, "mounted AX/pixels did not settle before bounded cap: " + name)
                XCTAssertGreaterThan(captured.png.count, 1000)
                XCTAssertTrue(captured.text.contains("Name fixture"), "actual title is the AX positive control")
                XCTAssertTrue(captured.text.contains(expected), "actual mounted card must contain this state's name detail")
                XCTAssertNotEqual(captured.raster, flat.raster, "AX text alone cannot acquit a blank screenshot")
                XCTAssertEqual(ChatTabHoverCard.nameDetail(for: snapshot(value)), expected)
                evidence.append(["state": name, "appearance": appearance, "expected": expected,
                    "layout_passes": captured.layoutPasses, "stable_and_admitted": captured.stableAndAdmitted,
                    "differs_from_flat": captured.raster != flat.raster,
                    "scope": "real static hover card, owned visible-offscreen nonkey window; no dwell/App/provider"])
            }
        }
        let summary = directory.appendingPathComponent("chat-tab-name-render-evidence.json")
        try JSONSerialization.data(withJSONObject: evidence, options: [.prettyPrinted, .sortedKeys]).write(to: summary)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: summary.path)

        // Preserve actual native construction evidence without beginning menu
        // tracking or pretending a SwiftUI menu drawing is a native screenshot.
        var reads = 0, writes = 0
        let (window, bar) = mount(lookup: { _ in reads += 1; return .available(["alpha"]) },
            identity: identity(), write: { _ in writes += 1 })
        defer { close(window) }
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        let (menu, item) = try copyItem(chip)
        defer { chip.menuDidClose(menu) }
        let ax = try XCTUnwrap(chip.accessibilityCustomActions())
        XCTAssertTrue(ax.contains { $0.name == "Copy @name" })
        XCTAssertEqual(reads, 0)
        XCTAssertEqual(writes, 0)
        let menuEvidence: [String: Any] = [
            "items": menu.items.map { ["title": $0.title, "identifier": $0.identifier?.rawValue ?? "",
                "selector": $0.action.map(NSStringFromSelector) ?? "", "enabled": $0.isEnabled] as [String: Any] },
            "copy_identifier": item.identifier?.rawValue ?? "", "ax_names": ax.map(\.name),
            "lookup_calls": reads, "clipboard_calls": writes,
            "scope": "actual native menu/AX construction only; no popup/tracking, input or native-menu pixels"
        ]
        let menuOutput = directory.appendingPathComponent("chat-tab-name-native-menu.json")
        try JSONSerialization.data(withJSONObject: menuEvidence, options: [.prettyPrinted, .sortedKeys]).write(to: menuOutput)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: menuOutput.path)
    }

}
