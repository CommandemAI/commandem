import AppKit
import SwiftUI
import XCTest
import CryptoKit
import Darwin
@testable import CommandemMenuBar

/// Matching-only proposal. No product-private types, global AX, polling,
/// activation, keyboard claim, or additional baseline visual RED credit.
@MainActor
final class NewsBadgeAXLifecycleTests: XCTestCase {
    private struct Refusal: Error, CustomStringConvertible {
        let description: String
    }

    private func require(_ condition: Bool, _ kind: String, _ reason: String) throws {
        guard condition else { throw Refusal(description: "\(kind): \(reason)") }
    }

    private final class Driver: ObservableObject {
        @Published var count = 3
        @Published var project: String
        init(project: String) { self.project = project }
    }

    private struct Fixture: View {
        @ObservedObject var driver: Driver
        let model: CommandemModel
        let defaults: UserDefaults
        var body: some View {
            RoadmapView(project: driver.project, model: model,
                        preview: RoadmapPreview(missions: [], passed: 0, total: 0, failing: []),
                        previewTab: .missions, previewNewsUnreadCount: driver.count)
                .defaultAppStorage(defaults)
                .environment(\.accessibilityEnabled, true)
                .environment(\.colorScheme, .light)
        }
    }

    private final class Mount {
        let window: NSWindow
        let host: NSView
        init(_ host: NSView, width: CGFloat, height: CGFloat) {
            _ = NSApplication.shared
            self.host = host
            host.frame = NSRect(x: 0, y: 0, width: width, height: height)
            window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: height),
                              styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.appearance = NSAppearance(named: .aqua)
            window.contentView = host
            window.setIsVisible(true) // Own offscreen window only; never activate.
        }
        func resize(_ width: CGFloat) {
            window.setContentSize(NSSize(width: width, height: host.bounds.height))
            host.setFrameSize(NSSize(width: width, height: host.bounds.height))
        }
        func paint() throws {
            // Fixed finite delivery, not AX polling or a wait-until-success loop.
            RunLoop.main.run(until: Date().addingTimeInterval(0.15))
            host.layoutSubtreeIfNeeded()
            guard let image = host.bitmapImageRepForCachingDisplay(in: host.bounds),
                  image.pixelsWide > 0, image.pixelsHigh > 0 else {
                throw Refusal(description: "INSTRUMENT_INVALID: owned draw bitmap unavailable")
            }
            host.cacheDisplay(in: host.bounds, to: image)
        }
        func detach() {
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
        }
    }

    private struct Node {
        let object: NSObject
        let ax: any NSAccessibilityProtocol
        var id: ObjectIdentifier { ObjectIdentifier(object) }
        var role: String { ax.accessibilityRole()?.rawValue ?? "" }
        var label: String? { ax.accessibilityLabel() }
        var number: Int? { (ax.accessibilityValue() as? NSNumber)?.intValue }
        var frame: NSRect { ax.accessibilityFrame() }
        var facts: [String: Any] {
            ["identity": String(describing: id), "role": role,
             "label": label as Any? ?? NSNull(),
             "value": ax.accessibilityValue().map { String(describing: $0) } as Any? ?? NSNull(),
             "numericValue": number as Any? ?? NSNull(),
             "frame": NSStringFromRect(frame)]
        }
    }

    private func node(_ value: Any?) -> Node? {
        guard let object = value as? NSObject,
              let ax = object as? any NSAccessibilityProtocol else { return nil }
        return Node(object: object, ax: ax)
    }

    private func census(_ roots: [Any]) throws -> [Node] {
        var queue = roots, visited = Set<ObjectIdentifier>(), result: [Node] = []
        var examined = 0
        while !queue.isEmpty && examined < 100 {
            let value = queue.removeFirst()
            examined += 1
            guard let item = node(value), visited.insert(item.id).inserted else { continue }
            result.append(item)
            queue.append(contentsOf: item.ax.accessibilityChildren() ?? [])
        }
        try require(queue.isEmpty, "INSTRUMENT_INVALID", "local AX census exceeded 100 entries")
        return result
    }

    private struct Inventory {
        let ordinary: [Node]
        let navigation: [Node]
        let navigationMode: String
        var facts: [String: Any] {
            ["ordinary": ordinary.map(\.facts), "navigation": navigation.map(\.facts),
             "navigationMode": navigationMode]
        }
    }

    private func inventory(_ control: NSSegmentedControl) throws -> Inventory {
        let ordinaryRoots = control.accessibilityChildren() ?? []
        let ordinary = try census(ordinaryRoots)
        let navigationRoots = control.accessibilityChildrenInNavigationOrder()
        // Nullable native API: preserve raw nil versus explicit empty. A nil
        // inventory uses ordinary children as the caller fallback, recorded here.
        let mode = navigationRoots == nil ? "NIL_ORDINARY_FALLBACK"
            : (navigationRoots!.isEmpty ? "EXPLICIT_EMPTY_UNQUALIFIED" : "EXPLICIT_NONEMPTY")
        return Inventory(ordinary: ordinary,
                         navigation: try census(navigationRoots.map { $0.map { $0 as Any } } ?? ordinaryRoots),
                         navigationMode: mode)
    }

    private func radios(_ nodes: [Node]) -> [Node] {
        nodes.filter { $0.role == NSAccessibility.Role.radioButton.rawValue }
    }
    private func badges(_ nodes: [Node]) -> [Node] {
        nodes.filter { $0.role == NSAccessibility.Role.staticText.rawValue }
    }
    private func segment(_ label: String, in nodes: [Node], kind: String) throws -> Node {
        let matches = radios(nodes).filter { $0.label == label }
        try require(matches.count == 1, kind, "one normal \(label) radio child required")
        return matches[0]
    }
    private func normalInventory(_ nodes: [Node], selected: Int, kind: String) throws {
        try require(radios(nodes).count == 3, kind, "exactly three normal radio children required")
        for (index, label) in ["Missions", "Campaigns", "News"].enumerated() {
            let value = try segment(label, in: nodes, kind: kind)
            try require(value.number == (index == selected ? 1 : 0), kind,
                        "normal \(label) selected value must remain NSNumber")
        }
    }
    private func productNormalInventory(_ nodes: [Node], selected: Int, kind: String) throws {
        let tabs = RoadmapTab.allCases
        try require(radios(nodes).count == tabs.count, kind,
                    "exactly \(tabs.count) normal product radio children required")
        for (index, tab) in tabs.enumerated() {
            let value = try segment(tab.label, in: nodes, kind: kind)
            try require(value.number == (index == selected ? 1 : 0), kind,
                        "normal \(tab.label) selected value must remain NSNumber")
        }
    }

    private var recordSequence = 0

    private func record(_ stage: String, _ value: [String: Any]) throws {
        var fields = value
        fields["stage"] = stage
        fields["physicalKeyboard"] = "UNVERIFIED"
        let sequence = recordSequence + 1
        fields["sequence"] = sequence
        var bytes = try JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys])
        bytes.append(0x0a)
        guard let directory = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_BADGE_CAPTURE_DIR"] else {
            recordSequence = sequence
            print("NEWS_BADGE_AX_LIFECYCLE_RECORD sequence=\(sequence) stage=\(stage) capture=disabled")
            return
        }
        var parent = stat()
        try require(lstat(directory, &parent) == 0 && (parent.st_mode & S_IFMT) == S_IFDIR
                    && (parent.st_mode & 0o777) == 0o700 && parent.st_uid == getuid(),
                    "INSTRUMENT_INVALID", "configured lifecycle capture root must be owned nonlink directory0700")
        try require(stage.range(of: "^[A-Za-z0-9-]+$", options: .regularExpression) != nil,
                    "INSTRUMENT_INVALID", "unsafe lifecycle record stage")
        let name = "news-ax-lifecycle-" + String(format: "%03d", sequence) + "-" + stage + ".json"
        let path = URL(fileURLWithPath: directory, isDirectory: true).appendingPathComponent(name)
        let descriptor = open(path.path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, mode_t(0o600))
        try require(descriptor >= 0, "INSTRUMENT_INVALID", "exclusive lifecycle record open failed errno=\(errno)")
        let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
        do {
            try handle.write(contentsOf: bytes)
            try handle.synchronize()
            try handle.close()
        } catch {
            try? handle.close()
            throw error // Preserve partial artifact; no overwrite/rewrite/fallback.
        }
        let sha256 = SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
        recordSequence = sequence
        // Complete/fsynced/closed JSON precedes this short pointer. XCTest may
        // interleave stdout, but cannot corrupt the independently closed file.
        print("NEWS_BADGE_AX_LIFECYCLE_RECORD sequence=\(sequence) file=\(name) sha256=\(sha256)")
    }
    private func hitFacts(_ value: Any?) -> [String: Any] {
        node(value)?.facts ?? ["identity": NSNull(), "rawType": value.map { String(reflecting: type(of: $0)) } as Any? ?? NSNull()]
    }
    private func midpoint(_ rect: NSRect) -> NSPoint { NSPoint(x: rect.midX, y: rect.midY) }

    private struct HitObservation {
        let status: String
        let value: Any?
        let point: NSPoint
        let receiverScreenRect: NSRect?
        var facts: [String: Any] {
            ["status": status, "point": NSStringFromPoint(point),
             "receiverScreenRect": receiverScreenRect.map(NSStringFromRect) as Any? ?? NSNull()]
        }
    }

    private func guardedHit(_ control: NSSegmentedControl, at point: NSPoint) -> HitObservation {
        guard let window = control.window, !control.isHiddenOrHasHiddenAncestor else {
            return HitObservation(status: "UNQUALIFIED_NOT_ATTACHED_OR_VISIBLE", value: nil,
                                  point: point, receiverScreenRect: nil)
        }
        let receiver = window.convertToScreen(control.convert(control.bounds, to: nil))
        let coordinates = [receiver.minX, receiver.minY, receiver.width, receiver.height, point.x, point.y]
        guard coordinates.allSatisfy({ $0.isFinite }), !receiver.isEmpty, receiver.contains(point) else {
            return HitObservation(status: "UNQUALIFIED_POINT_OUTSIDE_CURRENT_RECEIVER", value: nil,
                                  point: point, receiverScreenRect: receiver)
        }
        // NSAccessibility.h: the point must already lie within this receiver.
        return HitObservation(status: "PERFORMED_IN_BOUNDS", value: control.accessibilityHitTest(point),
                              point: point, receiverScreenRect: receiver)
    }

    private final class ActionCounter: NSObject {
        var calls = 0
        @objc func changed(_ sender: NSSegmentedControl) { calls += 1 }
    }

    /// Stock controls qualify each native API assumption independently. Raw
    /// results are logged before any refusal; an unqualified native default
    /// cannot be relabeled a product regression.
    private func stockHealth() throws -> (navigation: Bool, hit: Bool) {
        let host = NSView(frame: NSRect(x: 0, y: 0, width: 360, height: 90))
        let control = NSSegmentedControl(frame: NSRect(x: 30, y: 30, width: 280, height: 24))
        control.segmentCount = 3
        for (index, label) in ["Missions", "Campaigns", "News"].enumerated() {
            control.setLabel(label, forSegment: index)
        }
        control.trackingMode = .selectOne
        control.segmentStyle = .automatic
        control.selectedSegment = 0
        let counter = ActionCounter()
        control.target = counter
        control.action = #selector(ActionCounter.changed(_:))
        host.addSubview(control)
        let mount = Mount(host, width: 360, height: 90)
        defer { mount.detach() }
        try mount.paint()
        let before = try inventory(control)
        try normalInventory(before.ordinary, selected: 0, kind: "INSTRUMENT_INVALID")
        let news = try segment("News", in: before.ordinary, kind: "INSTRUMENT_INVALID")
        try require(!news.frame.isEmpty, "INSTRUMENT_INVALID", "stock News screen frame empty")
        let missions = try segment("Missions", in: before.ordinary, kind: "INSTRUMENT_INVALID")
        try require(!missions.frame.isEmpty, "INSTRUMENT_INVALID", "stock Missions screen frame empty")
        let inside = guardedHit(control, at: midpoint(news.frame))
        let opposed = guardedHit(control, at: midpoint(missions.frame))
        let navigationLabels = radios(before.navigation).compactMap(\.label).sorted()
        let navigationQualified = before.navigationMode != "EXPLICIT_EMPTY_UNQUALIFIED"
            && navigationLabels == ["Campaigns", "Missions", "News"]
        let insideNode = node(inside.value), opposedNode = node(opposed.value)
        // AppKit may vend different proxy objects for census and hit calls.
        // Qualify semantics/geometry, never proxy identity across those APIs.
        let hitQualified = inside.status == "PERFORMED_IN_BOUNDS" && opposed.status == "PERFORMED_IN_BOUNDS"
            && insideNode?.role == NSAccessibility.Role.radioButton.rawValue
            && insideNode?.label == "News" && insideNode?.frame.contains(inside.point) == true
            && opposedNode?.role == NSAccessibility.Role.radioButton.rawValue
            && opposedNode?.label == "Missions" && opposedNode?.label != "News"
            && opposedNode?.frame.contains(opposed.point) == true
        control.selectedSegment = 2
        let actionSent = control.sendAction(control.action, to: control.target)
        try mount.paint()
        let after = try inventory(control)
        try record("stock-control", ["before": before.facts, "after": after.facts,
            "insideHit": hitFacts(inside.value), "insideProbe": inside.facts,
            "opposedMissionsHit": hitFacts(opposed.value), "opposedProbe": opposed.facts,
            "hitScope": "stock leaf API only; overlapping badge/radio priority remains unqualified",
            "navigationQualified": navigationQualified, "hitQualified": hitQualified,
            "actionSent": actionSent, "actionCount": counter.calls])
        try require(actionSent && counter.calls == 1 && control.selectedSegment == 2,
                    "INSTRUMENT_INVALID", "stock intentional target/action control failed")
        try normalInventory(after.ordinary, selected: 2, kind: "INSTRUMENT_INVALID")
        return (navigationQualified, hitQualified)
    }

    private func views(_ root: NSView) -> [NSView] { [root] + root.subviews.flatMap(views) }
    // Product tab ordinals follow the enum used by the actual native picker.
    private func index(of tab: RoadmapTab) -> Int {
        RoadmapTab.allCases.firstIndex(of: tab)!
    }

    private func picker(_ mount: Mount) throws -> NSSegmentedControl {
        let tabs = RoadmapTab.allCases
        let matches = views(mount.host).compactMap { $0 as? NSSegmentedControl }.filter { control in
            !control.isHiddenOrHasHiddenAncestor && control.segmentCount == tabs.count
                && tabs.enumerated().allSatisfy { index, tab in
                    control.label(forSegment: index) == tab.label
                }
        }
        try require(matches.count == 1, "INSTRUMENT_INVALID", "one actual Roadmap native control required")
        let control = matches[0]
        let frame = mount.host.convert(control.bounds, from: control)
        try require(control.isEnabled && !frame.isEmpty && mount.host.bounds.contains(frame)
                    && frame.width <= 320.5, "INSTRUMENT_INVALID", "Roadmap control geometry unbound")
        return control
    }

    func testMountedNewsBadgeUpdatesRetiresAndKeepsFreshNativeBinding() throws {
        let health = try stockHealth()
        let suite = "news-badge-ax-lifecycle-" + UUID().uuidString
        guard let defaults = UserDefaults(suiteName: suite) else {
            throw Refusal(description: "INSTRUMENT_INVALID: private defaults unavailable")
        }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        ProjectNewsLastRead.resetForTesting()
        let projectA = "synthetic-news-ax-a-" + UUID().uuidString
        let projectB = "synthetic-news-ax-b-" + UUID().uuidString
        defaults.set("list", forKey: "commandem.roadmapPhaseView")
        defaults.set("missions", forKey: RoadmapTabPrefs.defaultTabKey)
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
        model.commandemPath = nil
        let driver = Driver(project: projectA)
        let mount = Mount(NSHostingView(rootView: Fixture(driver: driver, model: model, defaults: defaults)),
                          width: 560, height: 700)
        defer {
            mount.detach()
            ProjectNewsLastRead.resetForTesting()
            XCTAssertNil(ProjectNewsLastRead.pendingForTesting(projectA))
            XCTAssertNil(ProjectNewsLastRead.pendingForTesting(projectB))
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        try mount.paint()
        var trackedControl = try picker(mount)
        var generation = 0
        var retained: [Node] = []
        var retainedByGeneration: [Int: [Node]] = [:]
        var lastPositivePoint: NSPoint?
        var unqualified = Set<String>()
        var optionalHitUnqualified = Set<String>()
        var positiveBadgeHitFacts: [[String: Any]] = []
        if !health.navigation { unqualified.insert("stock-native-navigation") }
        if !health.hit { optionalHitUnqualified.insert("stock-native-leaf-hit") }

        func refreshAfterIntentionalBoundary(_ stage: String, before: NSSegmentedControl) throws {
            let next = try picker(mount)
            let priorGeneration = generation
            generation += 1
            // Only these explicit navigation/project transitions may change
            // the tracked native instance. Never refresh in count/resize.
            trackedControl = next
            try record("intentional-boundary", ["boundary": stage,
                "beforeGeneration": priorGeneration, "afterGeneration": generation,
                "beforeControl": String(describing: ObjectIdentifier(before)),
                "afterControl": String(describing: ObjectIdentifier(next)),
                "sameControlObserved": before === next,
                "retainedPriorGeneration": (retainedByGeneration[priorGeneration] ?? []).map(\.facts),
                "identityAcrossBoundaryRequired": false])
        }

        func inspect(_ stage: String, count: Int, selected: Int) throws {
            let control = try picker(mount)
            try require(control === trackedControl, "INSTRUMENT_INVALID",
                        "stable project/tab count-resize phase replaced tracked native control")
            let value = try inventory(control)
            let badge = badges(value.ordinary)
            let news = try segment("News", in: value.ordinary, kind: "PRODUCT_ASSERTION")
            let probe = count > 0 && badge.count == 1 ? midpoint(badge[0].frame) : lastPositivePoint
            let hit = probe.map { guardedHit(control, at: $0) }
            if hit?.status != "PERFORMED_IN_BOUNDS" { optionalHitUnqualified.insert("target-hit-" + stage) }
            try record(stage, ["count": count, "width": mount.host.bounds.width,
                "inventory": value.facts, "controlIdentity": String(describing: ObjectIdentifier(control)),
                "generation": generation, "actualSelectedSegment": control.selectedSegment,
                "hit": hitFacts(hit?.value), "hitProbe": hit?.facts as Any? ?? NSNull(),
                "stockNavigationQualified": health.navigation, "stockHitQualified": health.hit,
                "navigationClaimScope": value.navigationMode == "NIL_ORDINARY_FALLBACK"
                    ? "OBSERVER_ORDINARY_FALLBACK_ONLY_NOT_NATIVE_TRAVERSAL" : "EXPLICIT_RETURNED_INVENTORY_ONLY"])
            try require(control.selectedSegment == selected, "PRODUCT_ASSERTION",
                        "actual native selectedSegment does not match expected tab")
            try productNormalInventory(value.ordinary, selected: selected, kind: "PRODUCT_ASSERTION")
            if health.navigation {
                try require(value.navigationMode != "EXPLICIT_EMPTY_UNQUALIFIED", "PRODUCT_ASSERTION",
                            "target explicit navigation unexpectedly empty")
                try productNormalInventory(value.navigation, selected: selected, kind: "PRODUCT_ASSERTION")
            }
            if count > 0 {
                try require(badge.count == 1, "PRODUCT_ASSERTION", "one positive staticText badge required")
                let current = badge[0]
                try require(current.label == nil && current.ax.accessibilityValue() as? String == "News, \(count) new",
                            "PRODUCT_ASSERTION", "badge must expose full count without label collision")
                try require(!current.frame.isEmpty && news.frame.insetBy(dx: -0.5, dy: -0.5).contains(current.frame),
                            "PRODUCT_ASSERTION", "badge frame must fit actual native News frame")
                if !retained.contains(where: { $0.id == current.id }) { retained.append(current) }
                if !(retainedByGeneration[generation] ?? []).contains(where: { $0.id == current.id }) {
                    retainedByGeneration[generation, default: []].append(current)
                }
                lastPositivePoint = midpoint(current.frame)
                if health.navigation {
                    try require(badges(value.navigation).filter { $0.id == current.id }.count == 1,
                                "PRODUCT_ASSERTION", "returned/fallback observer inventory must expose current badge once")
                }
                let hitID = node(hit?.value)?.id
                let hitStatus: String
                if !health.hit || hit?.status != "PERFORMED_IN_BOUNDS" {
                    hitStatus = "UNQUALIFIED_NATIVE_API_OR_RECEIVER"
                } else if hitID == current.id {
                    hitStatus = "OBSERVED_CURRENT_BADGE_IDENTITY"
                } else if node(hit?.value)?.role == NSAccessibility.Role.radioButton.rawValue
                            && node(hit?.value)?.label == "News" {
                    hitStatus = "UNQUALIFIED_BADGE_PRIORITY_NATIVE_NEWS_RADIO_RETURNED"
                } else {
                    hitStatus = "UNQUALIFIED_BADGE_PRIORITY_OTHER_RESULT"
                }
                let hitFact: [String: Any] = ["stage": stage, "status": hitStatus,
                    "hit": hitFacts(hit?.value), "probe": hit?.facts as Any? ?? NSNull(),
                    "productFailureFromBadgeOverlap": false]
                positiveBadgeHitFacts.append(hitFact)
                try record("positive-hit-observation", hitFact)
            } else {
                try require(badge.isEmpty && badges(value.navigation).isEmpty, "PRODUCT_ASSERTION", "zero count publishes a badge")
                for old in retained {
                    try require(old.ax.accessibilityValue() == nil && old.frame.isEmpty,
                                "PRODUCT_ASSERTION", "retained badge publishes stale positive state at zero")
                }
                if health.hit && hit?.status == "PERFORMED_IN_BOUNDS" {
                    try require(!retained.contains { $0.id == node(hit?.value)?.id },
                                "PRODUCT_ASSERTION", "zero-count hit returned retired badge")
                }
            }
        }
        func saved(_ project: String) -> RoadmapTab? {
            RoadmapTabPrefs.parse(defaults.string(forKey: RoadmapTabPrefs.perProjectKey) ?? "")[project]
        }
        func action(_ tab: RoadmapTab, project: String) throws {
            let index = self.index(of: tab)
            let control = try picker(mount)
            control.selectedSegment = index
            try require(control.sendAction(control.action, to: control.target), "INSTRUMENT_INVALID", "native action refused")
            try mount.paint()
            try refreshAfterIntentionalBoundary("native-action-index-\(index)", before: control)
            try require(saved(project) == tab,
                        "PRODUCT_ASSERTION", "intentional action wrote wrong current-project choice")
            try inspect("native-action-index-\(index)-generation-\(generation)", count: driver.count, selected: index)
        }
        try require(ProjectNewsLastRead.get(projectA) == nil, "PRODUCT_ASSERTION", "initial paint marked News viewed")
        try inspect("initial-3", count: 3, selected: index(of: .missions))
        try action(.campaigns, project: projectA)
        try action(.news, project: projectA)
        let seenA = ProjectNewsLastRead.get(projectA)
        try require(seenA != nil, "PRODUCT_ASSERTION", "intentional News action failed to mark viewed")
        let storedA = defaults.string(forKey: RoadmapTabPrefs.perProjectKey)
        driver.count = 120
        mount.resize(320)
        try mount.paint()
        try inspect("updated-120-narrow", count: 120, selected: index(of: .news))
        driver.count = 0
        mount.resize(560)
        try mount.paint()
        try inspect("updated-zero-wide", count: 0, selected: index(of: .news))
        driver.count = 3
        try mount.paint()
        try inspect("updated-3-wide", count: 3, selected: index(of: .news))
        try require(ProjectNewsLastRead.get(projectA) == seenA
                    && defaults.string(forKey: RoadmapTabPrefs.perProjectKey) == storedA,
                    "PRODUCT_ASSERTION", "count or resize changed saved choice/seen marker")
        let beforeProjectTransition = try picker(mount)
        driver.project = projectB
        try mount.paint()
        try refreshAfterIntentionalBoundary("project-a-to-b", before: beforeProjectTransition)
        try inspect("project-b-initial", count: 3, selected: index(of: .missions))
        try require(saved(projectB) == nil && ProjectNewsLastRead.get(projectB) == nil,
                    "PRODUCT_ASSERTION", "project update wrote choice/seen without native action")
        try action(.campaigns, project: projectB)
        try action(.news, project: projectB)
        try inspect("project-b-news-action", count: 3, selected: index(of: .news))
        try require(saved(projectA) == .news && ProjectNewsLastRead.get(projectA) == seenA
                    && ProjectNewsLastRead.get(projectB) != nil,
                    "PRODUCT_ASSERTION", "coordinator used stale project binding")
        // Capture the actual label while this owned native control is mounted.
        let actualMountedControlLabel = trackedControl.accessibilityLabel()
        mount.detach()
        // Detached receiver has no qualified screen geometry. Do not invoke
        // accessibilityHitTest; retained value/frame assertions remain valid.
        try record("detached", ["windowIsNil": trackedControl.window == nil,
            "generation": generation,
            "retained": retained.map(\.facts), "hitStatus": "UNAVAILABLE_DETACHED_UNQUALIFIED",
            "hitInvoked": false])
        try require(trackedControl.window == nil, "INSTRUMENT_INVALID", "owned native control did not detach")
        for old in retained {
            try require(old.ax.accessibilityValue() == nil && old.frame.isEmpty,
                        "PRODUCT_ASSERTION", "retained badge publishes positive state after detach")
        }
        try record("closure", ["unqualifiedNativeInventoryAPIs": unqualified.sorted(),
            "optionalHitUnqualified": optionalHitUnqualified.sorted(),
            "optionalHitScopeBlocksFunctionalLifecycle": false,
            "generations": generation + 1,
            "retainedBadgeObjects": retained.count, "nativeActions": 4,
            "cleanupRunsOnReturn": true, "parentNilRequired": false,
            "positiveBadgeHits": positiveBadgeHitFacts,
            "detachedHitStatus": "UNAVAILABLE_DETACHED_UNQUALIFIED",
            "nativeVoiceOverTraversal": "UNVERIFIED"])
        try require(unqualified.isEmpty, "INSTRUMENT_UNQUALIFIED",
                    "native API reference did not qualify: \(unqualified.sorted())")
        // Literal controls calibrate the predicate without changing production.
        // The actual product assertion comes only after lifecycle qualification.
        let rawSyntheticLabel = "Roadmap tab: Missions, Campaigns, or News"
        let fixedSyntheticLabel = "Roadmap tab: Overview, Missions, Campaigns, or News"
        try record("overview-control-label", [
            "actualMountedControlLabel": actualMountedControlLabel as Any? ?? NSNull(),
            "actualContainsLiteralOverview": actualMountedControlLabel?.contains("Overview") == true,
            "rawSyntheticLabel": rawSyntheticLabel,
            "rawSyntheticContainsLiteralOverview": rawSyntheticLabel.contains("Overview"),
            "fixedSyntheticLabel": fixedSyntheticLabel,
            "fixedSyntheticContainsLiteralOverview": fixedSyntheticLabel.contains("Overview"),
            "syntheticLabelsAreNativeEvidence": false,
            "existingLifecycleQualifiedBeforeAssertion": true])
        try require(!rawSyntheticLabel.contains("Overview") && fixedSyntheticLabel.contains("Overview"),
                    "INSTRUMENT_INVALID", "literal Overview predicate controls did not discriminate")
        XCTAssertTrue(actualMountedControlLabel?.contains("Overview") == true,
                      "Actual native Roadmap control accessibility label must include literal Overview")
    }
}
