import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// PRIVATE SOURCE-ONLY DRAFT. App-local dispatch to an actual mounted row.
/// No pointer movement, global event posting, direct hover callback, or show().
@MainActor
final class SidebarHoverAppLocalPendingTypedIdentityFixtureTests: XCTestCase {
    private final class Delivery {
        var entered = false
        var disappeared = false
        var history: [[String: Any]] = []
    }
    // Public app queues may rematerialize wrappers and round uptime units.
    // Same finite semantic policy as DesktopMiddleGestureNativeTests, with
    // explicit owned-window identity and the preregistered 10 ns bound.
    private struct EventIdentity {
        static func matches(_ received: NSEvent, _ expected: NSEvent) -> Bool {
            received.type == expected.type && received.window === expected.window
                && received.windowNumber == expected.windowNumber
                && received.buttonNumber == expected.buttonNumber
                && received.eventNumber == expected.eventNumber
                && received.locationInWindow == expected.locationInWindow
                && abs(received.timestamp - expected.timestamp) <= 0.00000001
        }
        static func fields(_ received: NSEvent, expected: NSEvent?) -> [String: Any] {
            var fields: [String: Any] = ["type": received.type.rawValue, "window": received.windowNumber,
             "timestamp": received.timestamp,
             "timestamp_delta": expected.map { received.timestamp - $0.timestamp } ?? 0,
             "same_expected_object": expected.map { received === $0 } ?? false,
             "same_expected_window_object": expected.map { received.window === $0.window } ?? false,
             "same_expected_identity": expected.map { matches(received, $0) } ?? false]
            // AppKitDefined and enter/exit events also reach this window.
            // Mouse-only accessors can raise Objective-C exceptions for them.
            if received.type == .mouseMoved {
                fields["point_in_window"] = NSStringFromPoint(received.locationInWindow)
                fields["event_number"] = received.eventNumber
                fields["button_number"] = received.buttonNumber
            }
            return fields
        }
    }
    private final class FixtureWindow: NSWindow {
        weak var expectedEvent: NSEvent?
        var dispatchedExpected = false
        var received: [[String: Any]] = []
        override func sendEvent(_ event: NSEvent) {
            var fields = EventIdentity.fields(event, expected: expectedEvent)
            fields["uptime"] = ProcessInfo.processInfo.systemUptime
            received.append(fields)
            if fields["same_expected_identity"] as? Bool == true { dispatchedExpected = true }
            super.sendEvent(event)
        }
    }
    private struct Unqualified: Error { let reason: String }

    private func anchor(_ root: NSView) -> SidebarHoverAnchor.AnchorView? {
        if let value = root as? SidebarHoverAnchor.AnchorView { return value }
        for child in root.subviews { if let value = anchor(child) { return value } }
        return nil
    }
    private func model(_ key: String) -> SidebarHoverCardModel {
        SidebarHoverCardModel(projectName: key, avatar: ProjectAvatar(),
            bucketLabel: "Review", bucketColor: .orange, reason: "Synthetic pending request",
            branch: nil, dirty: nil, ahead: 0, behind: 0, group: nil, tags: [],
            pendingApprovals: 0, boardUnread: 0, runningSummary: nil,
            chatLanes: [], lastActivity: "", chatSnapshotAvailable: false)
    }

    func testAppLocalPendingHealthyResume() throws { try run(removeBeforeResume: false) }
    func testAppLocalPendingDismantledBeforeResume() throws { try run(removeBeforeResume: true) }

    private func run(removeBeforeResume: Bool) throws {
        guard ProcessInfo.processInfo.environment["COMMANDEM_RUN_SIDEBAR_LOCAL_PENDING_TYPED_IDENTITY_FIXTURE"] == "1" else {
            throw XCTSkip("Explicit app-local mounted fixture opt-in required")
        }
        _ = NSApplication.shared
        guard let evidence = ProcessInfo.processInfo.environment["COMMANDEM_HOVER_EVIDENCE"],
              evidence.hasPrefix("/") else { throw Unqualified(reason: "Evidence root missing") }
        let key = "Synthetic local pending"
        let nonce = UUID().uuidString
        let controller = SidebarHoverCardController.shared
        var originalPoint = NSEvent.mouseLocation
        let frontBefore = NSWorkspace.shared.frontmostApplication
        let delivery = Delivery()
        var observations: [[String: Any]] = []
        var events: [[String: Any]] = []
        var continuation: CheckedContinuation<Void, Never>?
        var requested = false, returned = false, resumed = false
        var requestCount = 0
        var cancelledAtReturn: Bool?
        var requestGeneration: UInt64?
        var requestOwner: UUID?
        var retainedBox: SidebarHoverAnchorBox?
        var host: NSHostingView<AnyView>?
        var window: FixtureWindow?
        var foreignEvent = false
        var pointerMotionObserved = false
        var admissionLoss: String?
        var mountedAdmissionActive = false
        var plannedTeardown = false
        var admittedOwner: UUID?
        var admittedGeneration: UInt64?
        var admittedWindowNumber: Int?
        var quietObservations: [[String: Any]] = []
        var quietAdmitted = false
        var failure: String?
        var success = false
        var exactMonitorDelivery = false
        var expectedEvent: NSEvent?
        var eventMetadata: [String: Any] = [:]
        var queueTrace: [String: Any] = [:]
        var dispatchStarted = false
        var preDispatchEntry = false
        var pumpCalls = 0, ownEvents = 0, noWindowEvents = 0
        var typeCounts: [String: Int] = [:]

        // All fields are sequential reads with observation span recorded.
        // Retaining the box extends only its lifetime; its view stays weak.
        func observe(_ boundary: String) {
            let start = ProcessInfo.processInfo.systemUptime
            let point = NSEvent.mouseLocation
            if hypot(point.x-originalPoint.x, point.y-originalPoint.y) > 0.01 { pointerMotionObserved = true }
            let mounted = host.flatMap { anchor($0) }
            if let box = mounted?.box { retainedBox = box }
            let box = mounted?.box ?? retainedBox
            let frame = mounted.flatMap { view in view.window.map { $0.convertToScreen(view.convert(view.bounds, to: nil)) } }
            let receipt = box?.receipt()
            if mountedAdmissionActive && !plannedTeardown && admissionLoss == nil {
                if frame.map({ NSMouseInRect(point, $0, false) }) != true {
                    admissionLoss = "sampled point outside actual mounted anchor"
                } else if receipt == nil { admissionLoss = "actual anchor receipt lost" }
                else if window?.isVisible != true || receipt?.window !== window || window?.windowNumber != admittedWindowNumber {
                    admissionLoss = "actual mounted window admission changed"
                } else if box?.ownerID != admittedOwner || box?.generation != admittedGeneration {
                    admissionLoss = "actual mounted owner or generation changed"
                } else if delivery.history.contains(where: { $0["entered"] as? Bool == true }) && !delivery.entered {
                    admissionLoss = "actual hover exit after delivered entry"
                }
            }
            observations.append(["boundary": boundary, "sample_start": start,
                "sample_end": ProcessInfo.processInfo.systemUptime,
                "point": NSStringFromPoint(point), "original_point": NSStringFromPoint(originalPoint),
                "motion_observed_so_far": pointerMotionObserved,
                "planned_teardown": plannedTeardown, "mounted_admission_active": mountedAdmissionActive,
                "admitted_owner": admittedOwner?.uuidString ?? "missing",
                "admitted_generation": admittedGeneration.map { Int($0) } ?? -1,
                "admission_loss": admissionLoss ?? "none",
                "window_present": window != nil, "window_visible": window?.isVisible ?? false,
                "window_number": window?.windowNumber ?? -1,
                "window_frame": window.map { NSStringFromRect($0.frame) } ?? "missing",
                "anchor_mounted": mounted != nil, "anchor_frame": frame.map(NSStringFromRect) ?? "missing",
                "pointer_inside": frame.map { NSMouseInRect(point, $0, false) } ?? false,
                "box_present": box != nil, "owner": box?.ownerID.uuidString ?? "missing",
                "generation": box?.generation ?? 0, "request_generation": requestGeneration.map { Int($0) } ?? -1,
                "request_owner": requestOwner?.uuidString ?? "missing",
                "box_view_present": box?.view != nil, "box_view_window_present": box?.view?.window != nil,
                "receipt_admitted": receipt != nil,
                "receipt_window_matches": receipt.map { $0.window === window } ?? false,
                "entered": delivery.entered, "disappeared": delivery.disappeared,
                "history_count": delivery.history.count, "requested": requested,
                "request_nonce": nonce, "request_count": requestCount,
                "continuation_waiting": continuation != nil, "resumed": resumed, "returned": returned,
                "cancelled_at_return": cancelledAtReturn.map { $0 ? "true" : "false" } ?? "not returned",
                "panel_visible": controller.debugPanel?.isVisible ?? false,
                "panel_key": controller.debugProjectKey ?? "none",
                "panel_owner": controller.debugOwnerID?.uuidString ?? "none",
                "panel_alpha": controller.debugPanel?.alphaValue ?? 0,
                "dispatch_started": dispatchStarted,
                "exact_window_dispatch": window?.dispatchedExpected ?? false,
                "exact_monitor_delivery": exactMonitorDelivery])
        }
        func require(_ valid: Bool, _ reason: String) throws {
            guard valid else { failure = reason; observe("boundary_failure_" + reason); throw Unqualified(reason: reason) }
        }
        func settle(_ seconds: TimeInterval) {
            let end = ProcessInfo.processInfo.systemUptime + seconds
            repeat {
                RunLoop.current.run(until: Date().addingTimeInterval(min(0.01, max(0, end-ProcessInfo.processInfo.systemUptime))))
                for _ in 0..<100 {
                    pumpCalls += 1
                    guard let event = NSApp.nextEvent(matching: .any, until: .distantPast, inMode: .default, dequeue: true) else { break }
                    typeCounts[String(event.type.rawValue), default: 0] += 1
                    if let receiver = event.window {
                        let ownPanel = controller.debugPanel
                        guard receiver === window || receiver === ownPanel else { foreignEvent = true; continue }
                        ownEvents += 1
                    } else {
                        guard event.windowNumber <= 0 else { foreignEvent = true; continue }
                        noWindowEvents += 1
                    }
                    NSApp.sendEvent(event)
                }
            } while ProcessInfo.processInfo.systemUptime < end
        }
        func requireMounted(_ boundary: String, requireEntry: Bool) throws {
            observe(boundary)
            try require(admissionLoss == nil, admissionLoss ?? "none")
            try require(!foreignEvent, "unexpected window event; not dispatched")
            guard let mounted = host.flatMap({ anchor($0) }), let box = mounted.box,
                  let actualWindow = window, let receipt = box.receipt() else {
                try require(false, "actual anchor receipt unavailable"); return
            }
            try require(receipt.window === actualWindow, "anchor receipt wrong window")
            if admittedOwner == nil {
                admittedOwner = box.ownerID; admittedGeneration = box.generation
                admittedWindowNumber = actualWindow.windowNumber
                mountedAdmissionActive = true
            }
            try require(box.ownerID == admittedOwner && box.generation == admittedGeneration
                && actualWindow.windowNumber == admittedWindowNumber,
                "actual mounted owner generation or window changed")
            let entryAlreadyDelivered = delivery.history.contains { $0["entered"] as? Bool == true }
            try require(!entryAlreadyDelivered || delivery.entered, "actual hover exited after prior entry")
            try require(!requireEntry || delivery.entered, "actual onHover admission absent or lost")
        }
        func release() {
            guard let waiting = continuation else { return }
            continuation = nil; resumed = true
            observe("continuation_will_resume")
            waiting.resume()
            observe("continuation_did_resume")
        }
        let monitor = NSEvent.addLocalMonitorForEvents(matching: [.mouseMoved, .mouseEntered, .mouseExited]) { event in
            if event.window === window {
                var fields = EventIdentity.fields(event, expected: expectedEvent)
                fields["uptime"] = ProcessInfo.processInfo.systemUptime
                events.append(fields)
                if fields["same_expected_identity"] as? Bool == true { exactMonitorDelivery = true }
            }
            return event
        }
        defer {
            plannedTeardown = true
            observe("cleanup_before_dismantle")
            host?.rootView = AnyView(Color.clear.frame(width: 58, height: 70))
            window?.orderOut(nil); window?.contentView = nil; window?.close()
            // Always unmount/cancel BEFORE releasing an abandoned producer.
            settle(0.05)
            release()
            if let box = retainedBox { controller.hideNow(for: key, owner: box.ownerID) }
            settle(0.35)
            if let monitor { NSEvent.removeMonitor(monitor) }
            observe("cleanup_after_release_and_hide")
            if NSWorkspace.shared.frontmostApplication?.processIdentifier != frontBefore?.processIdentifier {
                frontBefore?.activate(options: [])
            }
            let frontAfter = NSWorkspace.shared.frontmostApplication?.processIdentifier
            observe("cleanup_after_front_observation")
            let record: [String: Any] = ["actual_pid": ProcessInfo.processInfo.processIdentifier, "nonce": nonce, "remove_before_resume": removeBeforeResume,
                "success": success, "failure": failure ?? "none", "observations": observations,
                "hover_history": delivery.history, "events": events, "constructed_event": eventMetadata,
                "queue_trace": queueTrace,
                "window_dispatch_history": window?.received ?? [],
                "entry_before_dispatch": preDispatchEntry, "event_causality_claimed": false,
                "pump_calls": pumpCalls, "own_events": ownEvents, "no_window_events": noWindowEvents,
                "event_types": typeCounts, "unexpected_event": foreignEvent,
                "pointer_motion_observed": pointerMotionObserved,
                "admission_loss": admissionLoss ?? "none", "quiet_admitted": quietAdmitted,
                "quiet_observations": quietObservations, "window_closed": window?.isVisible == false,
                "content_cleared": window?.contentView == nil,
                "continuation_waiting_after_cleanup": continuation != nil,
                "producer_requested": requested, "producer_returned_after_cleanup": returned,
                "panel_visible_after_cleanup": controller.debugPanel?.isVisible ?? false,
                "front_before": frontBefore?.processIdentifier ?? -1, "front_after": frontAfter ?? -1,
                "front_equal": frontBefore != nil && frontAfter == frontBefore?.processIdentifier,
                "no_pointer_operation": true, "no_direct_hover_or_show": true]
            do {
                let data = try JSONSerialization.data(withJSONObject: record, options: [.prettyPrinted, .sortedKeys])
                try data.write(to: URL(fileURLWithPath: evidence).appendingPathComponent("app-local-pending-admission.json"), options: .atomic)
            } catch { XCTFail("Evidence write failed: \(error)") }
        }
        // Passive quiet admission only. No fixture exists yet, and no pointer
        // operation is performed; this matches the prior reviewed pattern.
        let quietDeadline = ProcessInfo.processInfo.systemUptime + 10
        var lastQuietPoint = NSEvent.mouseLocation
        var steadySince = ProcessInfo.processInfo.systemUptime
        repeat {
            settle(0.04)
            let point = NSEvent.mouseLocation
            let now = ProcessInfo.processInfo.systemUptime
            let delta = hypot(point.x-lastQuietPoint.x, point.y-lastQuietPoint.y)
            if delta > 0.75 { lastQuietPoint = point; steadySince = now }
            quietObservations.append(["uptime": now, "point": NSStringFromPoint(point),
                "reference": NSStringFromPoint(lastQuietPoint), "delta_from_reference_before_reset": delta,
                "steady_seconds": now-steadySince, "any_fixture_window_created": false])
            if now <= quietDeadline && now-steadySince >= 0.8 { quietAdmitted = true; break }
        } while ProcessInfo.processInfo.systemUptime < quietDeadline
        try require(quietAdmitted && !foreignEvent, "bounded passive quiet admission unavailable")
        originalPoint = NSEvent.mouseLocation
        observe("passive_quiet_admitted_before_fixture")

        let row = CompactProjectRow(name: key, detail: "Synthetic pending fixture",
            dotColor: .orange, statusText: "Review", terminalLive: false,
            boardUnread: 0, avatar: ProjectAvatar(), cardModel: {
                requestCount += 1
                guard !requested else { failure = "duplicate actual producer request"; return self.model(key) }
                let actualBox = host.flatMap { self.anchor($0) }?.box
                requestGeneration = actualBox?.generation
                requestOwner = actualBox?.ownerID
                if let actualBox { retainedBox = actualBox }
                await withCheckedContinuation { waiting in
                    continuation = waiting; requested = true
                    observe("actual_producer_waiting")
                }
                // Same caller task, with no nested Task or replaced executor.
                cancelledAtReturn = withUnsafeCurrentTask { $0?.isCancelled }
                returned = true
                observe("actual_producer_resumed_before_model_return")
                return self.model(key)
            }).frame(width: 58, height: 70)
            .onHover { entered in
                delivery.entered = entered
                delivery.history.append(["uptime": ProcessInfo.processInfo.systemUptime, "entered": entered,
                    "dispatch_started": dispatchStarted])
                observe("actual_outer_onHover")
            }
            .onDisappear { delivery.disappeared = true; observe("actual_outer_disappear") }
        host = NSHostingView(rootView: AnyView(row))
        window = FixtureWindow(contentRect: NSRect(x: originalPoint.x-29, y: originalPoint.y-35, width: 58, height: 70),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window?.isReleasedWhenClosed = false
        window?.acceptsMouseMovedEvents = true
        window?.contentView = host
        window?.orderFrontRegardless()
        settle(0.15)
        host?.layoutSubtreeIfNeeded()
        try requireMounted("before_event_creation", requireEntry: false)
        guard let actualWindow = window else { try require(false, "window missing"); return }
        preDispatchEntry = delivery.history.contains { $0["entered"] as? Bool == true }
        let point = NSEvent.mouseLocation
        let location = actualWindow.convertPoint(fromScreen: point)
        expectedEvent = NSEvent.mouseEvent(with: .mouseMoved, location: location, modifierFlags: [],
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: actualWindow.windowNumber,
            context: nil, eventNumber: 2701, clickCount: 0, pressure: 0)
        guard let event = expectedEvent else { try require(false, "mouseMoved creation failed"); return }
        eventMetadata = ["type": event.type.rawValue, "window_number": event.windowNumber,
            "expected_window_number": actualWindow.windowNumber, "window_object_matches": event.window === actualWindow,
            "event_number": event.eventNumber, "button_number": event.buttonNumber, "timestamp": event.timestamp,
            "actual_local_point": NSStringFromPoint(event.locationInWindow),
            "requested_local_point": NSStringFromPoint(location), "sampled_global_point": NSStringFromPoint(point)]
        try require(event.type == .mouseMoved && event.window === actualWindow && event.windowNumber == actualWindow.windowNumber
            && event.eventNumber == 2701 && event.locationInWindow == location,
            "constructed event identity mismatch")
        actualWindow.expectedEvent = event
        dispatchStarted = true
        observe("before_one_NSApp_postEvent")
        queueTrace = ["post_count": 1, "posted_type": event.type.rawValue,
            "posted_window": event.windowNumber, "posted_event_number": event.eventNumber]
        NSApp.postEvent(event, atStart: true)
        let mask = NSEvent.EventTypeMask(rawValue: 1 << event.type.rawValue)
        let next = NSApp.nextEvent(matching: mask, until: Date().addingTimeInterval(0.2),
                                   inMode: .default, dequeue: true)
        queueTrace["next_returned"] = next != nil
        queueTrace["monitor_seen_before_send"] = exactMonitorDelivery
        if let next {
            let same = EventIdentity.matches(next, event) && next.window === actualWindow
            queueTrace["dequeued_wrapper_identity_matches"] = next === event
            queueTrace["dequeued_window_object_matches"] = next.window === actualWindow
            queueTrace["dequeued_button_number"] = next.buttonNumber
            queueTrace["dequeued_timestamp_delta"] = next.timestamp - event.timestamp
            queueTrace["timestamp_tolerance_seconds"] = 0.00000001
            queueTrace["dequeued_identity_matches"] = same
            queueTrace["dequeued_type"] = next.type.rawValue
            queueTrace["dequeued_window"] = next.windowNumber
            queueTrace["dequeued_timestamp"] = next.timestamp
            queueTrace["dequeued_event_number"] = next.eventNumber
            queueTrace["dequeued_location"] = NSStringFromPoint(next.locationInWindow)
            try require(same, "queued local move identity unproven; received event not dispatched")
            NSApp.sendEvent(next)
            queueTrace["send_count"] = 1
        } else {
            queueTrace["send_count"] = 0
            try require(false, "queued move absent or consumed; own window delivery not established")
        }
        observe("after_one_queued_NSApp_sendEvent")
        try require(actualWindow.dispatchedExpected && exactMonitorDelivery,
            "queued exact event did not traverse app monitor and own window")
        let requestDeadline = ProcessInfo.processInfo.systemUptime + 1.4
        while !requested && ProcessInfo.processInfo.systemUptime < requestDeadline {
            settle(0.02)
            try requireMounted("waiting_for_actual_producer", requireEntry: false)
        }
        try requireMounted("producer_wait_qualified", requireEntry: true)
        try require(requested && requestCount == 1 && continuation != nil && !returned && !resumed,
            "real row task did not suspend exact producer")
        try require(requestGeneration != nil && requestOwner != nil && retainedBox != nil
            && host.flatMap({ anchor($0) })?.box === retainedBox
            && retainedBox?.ownerID == requestOwner && retainedBox?.generation == requestGeneration,
            "actual pending request owner and generation unavailable or changed")
        try require(controller.debugPanel?.isVisible != true, "panel visible before producer release")
        if removeBeforeResume {
            plannedTeardown = true
            observe("before_actual_root_dismantle")
            host?.rootView = AnyView(Color.clear.frame(width: 58, height: 70))
            settle(0.05)
            observe("after_actual_root_dismantle")
            try require(delivery.disappeared && host.flatMap({ anchor($0) }) == nil && retainedBox?.view?.window == nil
                && retainedBox?.receipt() == nil && retainedBox?.generation != requestGeneration,
                "actual row dismantle/generation rejection not delivered")
        } else {
            try requireMounted("healthy_before_resume", requireEntry: true)
            try require(retainedBox?.generation == requestGeneration, "healthy anchor generation changed")
        }
        release()
        let returnDeadline = ProcessInfo.processInfo.systemUptime + 1.0
        while !returned && ProcessInfo.processInfo.systemUptime < returnDeadline { settle(0.02); observe("waiting_for_producer_return") }
        try require(returned && admissionLoss == nil && !foreignEvent && failure == nil, "producer return/input unqualified")
        if removeBeforeResume {
            try require(cancelledAtReturn == true, "same caller task cancellation not observed after dismantle")
            let absentDeadline = ProcessInfo.processInfo.systemUptime + 0.35
            var observedPanel = false
            repeat {
                settle(0.01); observe("removed_completion_absence_observation")
                observedPanel = observedPanel || controller.debugPanel?.isVisible == true
            } while ProcessInfo.processInfo.systemUptime < absentDeadline
            observe("after_unchanged_removed_completion_bound")
            try require(admissionLoss == nil && !observedPanel && controller.debugPanel?.isVisible != true,
                "resumed removed row must not present a panel")
        } else {
            let panelDeadline = ProcessInfo.processInfo.systemUptime + 1.0
            while controller.debugPanel?.isVisible != true && ProcessInfo.processInfo.systemUptime < panelDeadline {
                settle(0.02); try requireMounted("healthy_waiting_for_panel", requireEntry: true)
            }
            try requireMounted("healthy_after_model_return", requireEntry: true)
            try require(cancelledAtReturn == false && controller.debugPanel?.isVisible == true
                && controller.debugProjectKey == key && controller.debugOwnerID == retainedBox?.ownerID,
                "healthy same task did not present expected key and owner")
        }
        success = true
        observe("criterion_success")
    }
}
