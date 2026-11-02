import AppKit
import XCTest
@testable import CommandemMenuBar

// Additional canonical-header contracts. No native selected-text/body-menu claim.
@MainActor
extension CodeHeaderOwnerContractTests {
    private func lifecycleViews(_ root: NSView) -> (items: [NSView], truncated: Bool) {
        var queue: [(NSView, Int)] = [(root, 0)]
        var index = 0; var result: [NSView] = []; var truncated = false
        while index < queue.count {
            let (view, depth) = queue[index]; index += 1; result.append(view)
            let children = view.subviews
            if depth >= 12 { truncated = truncated || !children.isEmpty; continue }
            if children.count > 64 { truncated = true }
            for child in children.prefix(64) {
                if queue.count >= 128 { truncated = true; break }
                queue.append((child, depth + 1))
            }
        }
        return (result, truncated)
    }

    private func lifecycleMatches(_ owner: Owner, code: String,
                                  probe: CodeContextMenu.Probe,
                                  differentFrom: ObjectIdentifier? = nil) -> Bool {
        owner.root.layoutSubtreeIfNeeded()
        let census = lifecycleViews(owner.root)
        let texts = census.items.filter { publicCode($0) == code }
        let mounts = census.items.compactMap { $0 as? CodeContextMenu.Host }
        guard !census.truncated, texts.count == 1, mounts.count == 1,
              let text = texts.first, let snapshot = probe.latest,
              let registration = snapshot.registration, let lifetime = snapshot.lifetime else { return false }
        return owner.window.contentView === owner.root && owner.root.window === owner.window
            && text.window === owner.window && mounts.first === snapshot.host
            && snapshot.host.window === owner.window && snapshot.host.lifetime === lifetime
            && !snapshot.host.retired && (differentFrom == nil || registration != differentFrom)
            && !owner.window.isKeyWindow && !owner.window.isMainWindow
            && owner.root.bounds.width > 0 && owner.root.bounds.height > 0
            && owner.root.bounds.width.isFinite && owner.root.bounds.height.isFinite
    }

    private func lifecycleCurrent(_ owner: Owner, code: String,
                                  probe: CodeContextMenu.Probe,
                                  differentFrom: ObjectIdentifier? = nil) throws -> CodeContextMenu.Snapshot {
        try wait { self.lifecycleMatches(owner, code: code, probe: probe, differentFrom: differentFrom) }
        try need(lifecycleMatches(owner, code: code, probe: probe, differentFrom: differentFrom),
                 "unique exact public synthetic code/current actual mount must be delivered")
        return try XCTUnwrap(probe.latest)
    }

    // Header readiness only: exact public AX VALUE is not an action-target
    // oracle after the measured dynamic B delivery. Keep the owned surface,
    // actual recorded input and every current token/host/window join instead.
    private func abaHeaderMatches(_ owner: Owner, code: String,
                                  probe: CodeContextMenu.Probe,
                                  differentFrom: ObjectIdentifier? = nil) -> Bool {
        owner.root.layoutSubtreeIfNeeded() // Same existing predicate layout call.
        let census = lifecycleViews(owner.root)
        let texts = census.items.filter { publicCode($0) != nil }
        let mounts = census.items.compactMap { $0 as? CodeContextMenu.Host }
        guard probe.collectBodyInputDiagnostics, !probe.lifecycleOverflow,
              !census.truncated, texts.count == 1, mounts.count == 1,
              let text = texts.first, let snapshot = probe.latest,
              let registration = snapshot.registration, let lifetime = snapshot.lifetime,
              let input = snapshot.bodyInput,
              let expected = CodeContextMenu.BodyInputFingerprint.boundedSynthetic(code)
        else { return false }
        return input.fingerprint == expected
            && input.inputRegistration == registration && input.currentRegistration == registration
            && input.hostIdentity == ObjectIdentifier(snapshot.host)
            && input.windowIdentity == ObjectIdentifier(owner.window)
            && input.inputTokenIsInstalled && input.inputTokenIsLifetimeCurrent
            && input.lifetimeHostMatches && input.tokenBoundToHost && input.tokenBoundToWindow
            && !input.hostRetired
            && owner.window.contentView === owner.root && owner.root.window === owner.window
            && text.window === owner.window && mounts.first === snapshot.host
            && snapshot.host.window === owner.window && snapshot.host.lifetime === lifetime
            && !snapshot.host.retired && lifetime.entries.count == 2
            && (differentFrom == nil || registration != differentFrom)
            // Initial A remains an exact independent public observation.
            && (differentFrom != nil || publicCode(text) == code)
            && !owner.window.isKeyWindow && !owner.window.isMainWindow
            && owner.root.bounds.width > 0 && owner.root.bounds.height > 0
            && owner.root.bounds.width.isFinite && owner.root.bounds.height.isFinite
    }

    private func abaHeaderCurrent(_ owner: Owner, code: String,
                                  probe: CodeContextMenu.Probe,
                                  differentFrom: ObjectIdentifier? = nil) throws -> CodeContextMenu.Snapshot {
        try wait { self.abaHeaderMatches(owner, code: code, probe: probe, differentFrom: differentFrom) }
        try need(abaHeaderMatches(owner, code: code, probe: probe, differentFrom: differentFrom),
                 "recorded header input/current token and unique owned public surface must be delivered")
        return try XCTUnwrap(probe.latest)
    }

    // Same post-construction observation points, bounded owned publicCode
    // role+String values only. No layout/pump, body-value admission or payload log.
    private func abaPublicCounts(_ root: NSView, expected: String) -> (expected: Int, initialA: Int) {
        let census = lifecycleViews(root)
        guard !census.truncated else { return (-1, -1) }
        let values = census.items.compactMap { publicCode($0) }
        return (values.filter { $0 == expected }.count, values.filter { $0 == Self.code }.count)
    }

    func testDeliveredPublicCodeRebindAndABARefuseRetainedAdapter() throws {
        let board = NSPasteboard.withUniqueName(); defer { board.releaseGlobally() }
        let probe = CodeContextMenu.Probe(); let model = Model(code: Self.code)
        probe.collectLifecycleDiagnostics = true
        probe.collectBodyInputDiagnostics = true
        try withOwner(model, context: .init(pasteboard: board, probe: probe)) { owner in
            let initial = try abaHeaderCurrent(owner, code: Self.code, probe: probe)
            let retained = try adapter(try XCTUnwrap(initial.lifetime).entries)
            model.code = "let alternate = 8"
            let changed = try abaHeaderCurrent(owner, code: model.code, probe: probe,
                differentFrom: initial.registration)
            let freshB = try adapter(try XCTUnwrap(changed.lifetime).entries)
            board.clearContents(); try need(board.setString("stale-guard", forType: .string), "private B sentinel")
            try need(abaHeaderMatches(owner, code: model.code, probe: probe, differentFrom: initial.registration)
                     && probe.latest?.registration == changed.registration,
                     "B remains current after inert adapter construction")
            let bFacts = abaPublicCounts(owner.root, expected: model.code)
            try emit(["phase": "deliveredBHealthy", "readiness": "recordedHeaderInputAndOwnedSurface",
                      "inputUTF16": probe.latest?.bodyInput?.fingerprint.utf16Count ?? -1,
                      "inputSHA256": probe.latest?.bodyInput?.fingerprint.utf8SHA256 ?? "missing",
                      "publicExactExpectedCount": bFacts.expected,
                      "publicExactInitialACount": bFacts.initialA,
                      "newCurrentRegistration": probe.latest?.registration != initial.registration,
                      "privateSentinel": board.string(forType: .string) == "stale-guard"])
            try sendCopy(retained)
            let refusedB = board.string(forType: .string) == "stale-guard"
            XCTAssertTrue(refusedB, "CODE_HEADER_STALE_B_MUST_REFUSE")
            guard refusedB else { return } // First causal control failure; no later callback feedback.
            try sendCopy(freshB)
            XCTAssertEqual(board.string(forType: .string)?.data(using: .utf8), model.code.data(using: .utf8))
            try need(board.string(forType: .string) == model.code, "fresh B canonical destination")
            try emit(["phase": "deliveredBFreshCopy", "privateWholeCopy": true])
            model.code = Self.code
            let returned = try abaHeaderCurrent(owner, code: Self.code, probe: probe,
                differentFrom: changed.registration)
            let freshA = try adapter(try XCTUnwrap(returned.lifetime).entries)
            board.clearContents(); try need(board.setString("aba-guard", forType: .string), "private ABA sentinel")
            try need(abaHeaderMatches(owner, code: Self.code, probe: probe, differentFrom: changed.registration)
                     && probe.latest?.registration == returned.registration,
                     "returned A remains current after inert adapter construction")
            let aFacts = abaPublicCounts(owner.root, expected: Self.code)
            try emit(["phase": "deliveredAHealthy", "readiness": "recordedHeaderInputAndOwnedSurface",
                      "inputUTF16": probe.latest?.bodyInput?.fingerprint.utf16Count ?? -1,
                      "inputSHA256": probe.latest?.bodyInput?.fingerprint.utf8SHA256 ?? "missing",
                      "publicExactExpectedCount": aFacts.expected,
                      "publicExactInitialACount": aFacts.initialA,
                      "newCurrentRegistration": probe.latest?.registration != changed.registration])
            try sendCopy(retained)
            XCTAssertEqual(board.string(forType: .string), "aba-guard", "CODE_HEADER_ABA_MUST_REFUSE")
            try sendCopy(freshA)
            XCTAssertEqual(board.string(forType: .string)?.data(using: .utf8), Self.code.data(using: .utf8))
            try need(board.string(forType: .string) == Self.code, "fresh returned A canonical destination")
            try emit(["phase": "ABARefusalAndFreshCopy", "privateWholeCopy": true])
        }
    }

    func testActualPublicOwnerDismantlePermanentlyRefusesReattachedHostAndFreshRemountCopies() throws {
        let board = NSPasteboard.withUniqueName(); defer { board.releaseGlobally() }
        let probe = CodeContextMenu.Probe()
        let model = Model(code: Self.code)
        probe.collectLifecycleDiagnostics = true
        probe.collectBodyInputDiagnostics = true
        var retainedMenu: NSMenu?; var retainedSnapshot: CodeContextMenu.Snapshot?
        try withOwner(model, context: .init(pasteboard: board, probe: probe)) { owner in
            let snapshot = try lifecycleCurrent(owner, code: Self.code, probe: probe)
            retainedSnapshot = snapshot
            retainedMenu = try adapter(try XCTUnwrap(snapshot.lifetime).entries)
            model.codePresent = false
            try wait { probe.dismantles > 0 }
            let removed = lifecycleViews(owner.root)
            try need(!removed.truncated && owner.window.contentView === owner.root
                     && owner.root.window === owner.window && !owner.window.isKeyWindow && !owner.window.isMainWindow
                     && removed.items.compactMap({ $0 as? CodeContextMenu.Host }).isEmpty
                     && !removed.items.contains(where: { self.publicCode($0) == Self.code }),
                     "actual CodeBlock child graph removed while same owned root/window stays attached")
            try emit(["phase": "actualCodeGraphRemoval", "sameRootWindowAttached": true,
                      "actualDismantles": probe.dismantles, "codeMountCount": 0, "exactPublicCodeCount": 0])
            let old = try XCTUnwrap(retainedSnapshot)
            try need(old.host.retired && probe.dismantles > 0,
                     "real SwiftUI dismantle must retire retained actual host; detach alone is insufficient")
            let window = Window(contentRect: NSRect(x: 0, y: 0, width: 1, height: 1),
                                styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = old.host; window.setIsVisible(true)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            try need(old.host.window === window && old.host.retired
                     && !window.isKeyWindow && !window.isMainWindow,
                     "retired original actual host physically reattached to own nonkey/nonmain window")
            board.clearContents(); try need(board.setString("retired", forType: .string), "private retired sentinel")
            try sendCopy(try XCTUnwrap(retainedMenu))
            XCTAssertEqual(board.string(forType: .string), "retired")
            XCTAssertEqual(ContextMenuPresentation.nativeMenu(try XCTUnwrap(old.lifetime).entries).items.count, 0)
            try need(board.string(forType: .string) == "retired", "retired action remains refused after reparent")
            try emit(["phase": "actualDismantleAndReparentRefusal", "dismantles": probe.dismantles,
                      "retired": true, "physicallyReattached": true])
            let freshProbe = CodeContextMenu.Probe()
            try withOwner(Model(code: Self.code), context: .init(pasteboard: board, probe: freshProbe)) { owner in
                let fresh = try lifecycleCurrent(owner, code: Self.code, probe: freshProbe)
                try need(fresh.host !== old.host && fresh.lifetime !== old.lifetime, "independent real remount")
                try sendCopy(try adapter(try XCTUnwrap(fresh.lifetime).entries))
                XCTAssertEqual(board.string(forType: .string)?.data(using: .utf8), Self.code.data(using: .utf8))
                try need(board.string(forType: .string) == Self.code, "fresh remounted owner copies")
                try emit(["phase": "freshRemountCopy", "privateWholeCopy": true])
            }
        }
    }

    func testEqualPublicCodeOwnersDispatchOnlyCapturedPrivateDestination() throws {
        let a = NSPasteboard.withUniqueName(); let b = NSPasteboard.withUniqueName()
        defer { a.releaseGlobally(); b.releaseGlobally() }
        a.clearContents(); b.clearContents()
        try need(a.setString("A", forType: .string) && b.setString("B", forType: .string), "two private sentinels")
        let p = CodeContextMenu.Probe(); let q = CodeContextMenu.Probe()
        try withOwner(Model(code: Self.code), context: .init(pasteboard: a, probe: p)) { firstOwner in
            let first = try lifecycleCurrent(firstOwner, code: Self.code, probe: p)
            let captured = try adapter(try XCTUnwrap(first.lifetime).entries)
            try withOwner(Model(code: Self.code), context: .init(pasteboard: b, probe: q)) { secondOwner in
                let second = try lifecycleCurrent(secondOwner, code: Self.code, probe: q)
                _ = try adapter(try XCTUnwrap(second.lifetime).entries)
                try need(first.host !== second.host && first.lifetime !== second.lifetime
                         && firstOwner.window !== secondOwner.window
                         && lifecycleMatches(firstOwner, code: Self.code, probe: p)
                         && p.latest?.registration == first.registration,
                         "two attached equal-code owners retain distinct current canonical targets")
                try need(a.string(forType: .string) == "A" && b.string(forType: .string) == "B"
                         && p.latest?.observation.copied == false && q.latest?.observation.copied == false,
                         "both constructions inert")
                try sendCopy(captured)
                XCTAssertEqual(a.string(forType: .string)?.data(using: .utf8), Self.code.data(using: .utf8))
                XCTAssertEqual(b.string(forType: .string), "B")
                try wait { p.latest?.observation.copied == true }
                XCTAssertEqual(q.latest?.observation.copied, false)
                XCTAssertEqual(q.latest?.observation.expanded, false)
                try emit(["phase": "equalCodePrivateDestinationIsolation", "aWholeCopy": true,
                          "bSentinelPreserved": b.string(forType: .string) == "B",
                          "bCopied": q.latest?.observation.copied ?? true])
            }
        }
    }

    func testActualPublicOwnerExpandRequestsRealSheetState() throws {
        let board = NSPasteboard.withUniqueName(); defer { board.releaseGlobally() }
        board.clearContents(); try need(board.setString("expand-sentinel", forType: .string), "private Expand sentinel")
        let probe = CodeContextMenu.Probe()
        try withOwner(Model(code: Self.code), context: .init(pasteboard: board, probe: probe)) { owner in
            let snapshot = try lifecycleCurrent(owner, code: Self.code, probe: probe)
            let native = try adapter(try XCTUnwrap(snapshot.lifetime).entries)
            try need(snapshot.observation == .init(copied: false, copyFailed: false, expanded: false),
                     "actual pre-Expand state")
            let positions = native.items.indices.filter { native.items[$0].identifier?.rawValue == Self.actionIDs[1] }
            try need(positions.count == 1, "unique real enabled canonical Expand item")
            let index = try XCTUnwrap(positions.first)
            try need(native.items[index].isEnabled && native.items[index].target != nil
                     && native.items[index].action != nil, "native adapter target and selector")
            native.performActionForItem(at: index)
            try wait { probe.latest?.observation.expanded == true }
            XCTAssertEqual(probe.latest?.observation.copied, false)
            XCTAssertEqual(probe.latest?.observation.copyFailed, false)
            XCTAssertEqual(board.string(forType: .string), "expand-sentinel")
            XCTAssertFalse(owner.window.isKeyWindow)
            XCTAssertFalse(owner.window.isMainWindow)
            try emit(["phase": "canonicalExpandRequest", "expandedState": true,
                      "copied": probe.latest?.observation.copied ?? true,
                      "privateSentinelPreserved": board.string(forType: .string) == "expand-sentinel",
                      "ownParentKey": owner.window.isKeyWindow, "ownParentMain": owner.window.isMainWindow,
                      "ownAttachedSheetObserved": owner.window.attachedSheet != nil])
            // Existing real .sheet is unsuppressed. No claim of sheet rendering,
            // global focus, public controls, popup opening, owner UX or capture.
        }
    }
}
