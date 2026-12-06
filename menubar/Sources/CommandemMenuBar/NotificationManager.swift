import AppKit
import CryptoKit
import Foundation
import UserNotifications

/// Content-free lifecycle evidence for native and in-app notification
/// surfaces. The identifier is one-way hashed before it enters the journal;
/// notification title, body, project, reference, and URL are never recorded.
enum NotificationEvidence {
    private static let attempts = NotificationAttemptCounter(limit: 2_048)

    /// Records the exact product request seam and returns a bounded attempt
    /// ordinal. Private-retention requests never enter or influence the
    /// Standard-mode counter.
    static func beginRequest(identifier: String, kind: NotifKind,
                             project: String?, interruption: String? = nil) -> Int {
        let privacyMode = PrivacyModePrefs.effective(project: project)
        guard !privacyMode.usesEphemeralRetention else { return 1 }
        let attempt = attempts.next(for: token(identifier))
        record(identifier: identifier, kind: kind, stage: "requested",
               surface: "native", outcome: "attempted", project: project,
               attempt: attempt, interruption: interruption)
        return attempt
    }

    static func record(identifier: String, kind: NotifKind, stage: String,
                       surface: String, action: String? = nil,
                       outcome: String? = nil, failureClass: String? = nil,
                       project: String? = nil, attempt: Int = 1,
                       interruption: String? = nil) {
        append(row(identifier: identifier, kind: kind, stage: stage,
                   surface: surface, action: action, outcome: outcome,
                   failureClass: failureClass, project: project, attempt: attempt,
                   interruption: interruption))
    }

    static func row(identifier: String, kind: NotifKind, stage: String,
                    surface: String, action: String? = nil,
                    outcome: String? = nil, failureClass: String? = nil,
                    project: String? = nil, attempt: Int = 1,
                    privacyMode: PrivacyMode? = nil,
                    interruption: String? = nil) -> InteractionEventRecord {
        let privacyMode = privacyMode ?? PrivacyModePrefs.effective(project: project)
        let token = token(identifier)
        return InteractionEventRecord(
            eventID: token, family: "notification", stage: stage, attempt: attempt,
            outcome: outcome, failureClass: failureClass,
            notificationID: token, surface: surface, source: kind.rawValue,
            actionClass: action, privacyMode: privacyMode.rawValue,
            // The level taken ONCE at post time rides the notification
            // (userInfo), so every stage of one notification agrees even if
            // Settings changes in between. Only item-based records, which have
            // no post, fall back to the effective preference now.
            interruption: interruption ?? interruptionLevel(for: kind))
    }

    static func append(_ row: InteractionEventRecord) {
        if NSClassFromString("XCTestCase") != nil { return }
        let env = ProcessInfo.processInfo.environment
        if env["POLARIS_SNAPSHOT"] != nil || env["COMMANDEM_SNAPSHOT"] != nil { return }
        InteractionEventJournal.append(
            row, incognito: PrivacyMode(rawValue: row.privacy_mode ?? "")?
                .usesEphemeralRetention ?? true)
    }

    static func record(item: NotifItem, stage: String, action: String? = nil,
                       outcome: String? = nil, failureClass: String? = nil,
                       surface: String = "notification_center") {
        record(identifier: NotificationCenterStore.observationKey(item), kind: item.kind,
               stage: stage, surface: surface, action: action,
               outcome: outcome, failureClass: failureClass,
               project: item.project.isEmpty ? nil : item.project)
    }

    /// "alert" when the kind banners, "passive" when it is quiet, nil when it
    /// is not delivered natively (Off). Read at record time from the effective
    /// preferences, so metrics can separate interrupting from quiet deliveries.
    static func interruptionLevel(for kind: NotifKind) -> String? {
        guard let presentation = NotificationPreferences.nativePresentation(for: kind) else { return nil }
        return presentation.passive ? "passive" : "alert"
    }

    static func token(_ identifier: String) -> String {
        let normalized = identifier.hasPrefix("commandem-feed:")
            ? String(identifier.dropFirst("commandem-feed:".count)) : identifier
        let digest = SHA256.hash(data: Data(normalized.utf8))
        return "notification-" + digest.prefix(12).map { String(format: "%02x", $0) }.joined()
    }
}

/// App-lifetime duplicate-request evidence. Keys are already one-way hashes;
/// the bound prevents notification identifiers from becoming an unbounded
/// process-lifetime set.
final class NotificationAttemptCounter: @unchecked Sendable {
    private let lock = NSLock()
    private let limit: Int
    private var counts: [String: Int] = [:]
    private var order: [String] = []

    init(limit: Int) { self.limit = max(1, limit) }

    func next(for token: String) -> Int {
        lock.lock(); defer { lock.unlock() }
        if let count = counts[token] {
            counts[token] = count + 1
            return count + 1
        }
        if order.count >= limit, let oldest = order.first {
            order.removeFirst()
            counts.removeValue(forKey: oldest)
        }
        order.append(token)
        counts[token] = 1
        return 1
    }
}

/// Posts macOS notifications ATTRIBUTED TO Commandem.app, so clicking one
/// activates Commandem -- not Script Editor. The previous path shelled
/// `osascript display notification`, which macOS attributes to osascript (whose
/// owning app is Script Editor), so a click launched Script Editor asking to
/// open a file. UNUserNotificationCenter, posted from the app bundle, activates
/// the posting app on click instead.
///
/// Non-regressing by construction: if there's no real app bundle (a plain
/// SwiftPM binary, `swift test`, the snapshot harness) or authorization is
/// denied/undetermined, it FALLS BACK to the old osascript path -- so
/// notifications never silently stop, they just lose the nice click target in
/// that degraded case. `UNUserNotificationCenter.current()` traps in a
/// non-bundled process, so every touch of it is gated behind `usable`.
final class NotificationManager: NSObject, UNUserNotificationCenterDelegate {
    static let shared = NotificationManager()
    static let evidenceCategory = "commandem.observed-notification"

    private let authorization = NotificationAuthorizationState()

    /// Capture is process-scoped and presence-based, including empty values.
    /// No preference, center, delivery or content lookup is needed to refuse.
    private static var captureSuppressionCause: String? {
        let environment = ProcessInfo.processInfo.environment
        return ["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT",
                "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
                "COMMANDEM_SOAK", "POLARIS_SOAK", "COMMANDEM_SEEDED_DEMO"].first { environment[$0] != nil }
    }

    private static var captureAllowsSystemNotifications: Bool {
        guard let cause = captureSuppressionCause else { return true }
        log("suppressed system notification side effects for capture cause=\(cause)")
        return false
    }

    /// True only in a real .app bundle and not under a test/snapshot run --
    /// the exact conditions where `UNUserNotificationCenter.current()` is safe.
    private static var usable: Bool {
        guard captureAllowsSystemNotifications else { return false }
        guard Bundle.main.bundleIdentifier != nil else { return false }
        if NSClassFromString("XCTestCase") != nil { return false }
        let env = ProcessInfo.processInfo.environment
        if env["XCTestConfigurationFilePath"] != nil { return false }
        return true
    }

    /// Called once at launch (from the real app only). Requests authorization
    /// and registers as the delegate so notifications also show while Commandem
    /// is the foreground app.
    func bootstrap() {
#if DEBUG
        guard !OperationLiveFixture.active else { return }
#endif
        guard Self.usable else {
            Self.log("skipped (not a usable app bundle)")
            return
        }
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        center.setNotificationCategories([
            UNNotificationCategory(identifier: Self.evidenceCategory, actions: [],
                                   intentIdentifiers: [], options: [.customDismissAction]),
            // Approvals hide the command while the screen is locked and the owner
            // has previews off; the system shows this line instead of the body.
            UNNotificationCategory(identifier: ApprovalAttention.category,
                                   actions: Self.approvalActions(),
                                   intentIdentifiers: [],
                                   hiddenPreviewsBodyPlaceholder: ApprovalAttention.lockedPlaceholder,
                                   options: [.customDismissAction]),
            UNNotificationCategory(identifier: ApprovalAttention.blockedCategory,
                                   actions: Self.blockedActions(),
                                   intentIdentifiers: [],
                                   hiddenPreviewsBodyPlaceholder: ApprovalAttention.lockedPlaceholder,
                                   options: [.customDismissAction]),
            UNNotificationCategory(identifier: ApprovalAttention.capCategory, actions: [],
                                   intentIdentifiers: [],
                                   hiddenPreviewsBodyPlaceholder: ApprovalAttention.lockedPlaceholder,
                                   options: [.customDismissAction])
        ])
        bootstrapAuthorization(using: AuthorizationAccess(
            readStatus: { completion in
                center.getNotificationSettings { settings in
                    completion(settings.authorizationStatus.rawValue)
                }
            },
            request: { completion in
                center.requestAuthorization(options: [.alert, .sound]) { granted, error in
                    completion(granted, error)
                }
            }))
    }

    /// Allow and Deny run in the background (no window), but only after the
    /// device is unlocked: an approval must not be answerable from a lock screen.
    static func approvalActions() -> [UNNotificationAction] {
        [UNNotificationAction(identifier: ApprovalAttention.allowAction, title: "Allow",
                              options: [.authenticationRequired]),
         UNNotificationAction(identifier: ApprovalAttention.denyAction, title: "Deny",
                              options: [.authenticationRequired, .destructive])]
    }

    /// Blocked-command notifications: one action that adds the allow rule.
    static func blockedActions() -> [UNNotificationAction] {
        [UNNotificationAction(identifier: ApprovalAttention.blockedAllowAction,
                              title: "Allow here", options: [.authenticationRequired])]
    }

    // The injected access carries only status/decision values. Production
    // constructs live access after the usable-bundle guard; tests never create
    // a global notification center or send a notification.
    struct AuthorizationAccess {
        var readStatus: (@escaping (Int) -> Void) -> Void
        var request: (@escaping (Bool, Error?) -> Void) -> Void
    }

    var nativeSubmissionAuthorized: Bool { authorization.nativeEligible }

    func bootstrapAuthorization(using access: AuthorizationAccess) {
        guard Self.captureAllowsSystemNotifications else { return }
        refreshAuthorizationSettings(using: access)
        access.request { [weak self] granted, err in
            guard let self else { return }
            self.authorization.completeRequest(granted: granted)
            Self.log("requestAuthorization granted=\(granted) err=\(err.map { String(describing: $0) } ?? "nil")")
            // A request outcome invalidates the initial read. Ask once for a
            // fresh passive observation; do not request authorization again.
            self.refreshAuthorizationSettings(using: access)
        }
    }

    private func refreshAuthorizationSettings(using access: AuthorizationAccess) {
        let generation = authorization.settingsGeneration
        access.readStatus { [weak self] status in
            self?.authorization.observe(status: status, generation: generation)
            Self.log("current auth status=\(status) (0=notDetermined 1=denied 2=authorized 3=provisional)")
        }
    }

    private static func log(_ s: String) {
        FileHandle.standardError.write(Data("commandem-notify: \(s)\n".utf8))
    }

    /// Test seam: when set, `post` hands the request here and does nothing
    /// else, so stream-level tests can assert what a real event would post.
    struct PostRequest: Equatable {
        let kind: NotifKind, title: String, body: String
        let destination: String?, project: String?
        var category: String? = nil
    }
    nonisolated(unsafe) static var postInterceptor: ((PostRequest) -> Void)?

    /// Post a notification. Uses UNUserNotificationCenter when available +
    /// authorized (click -> Commandem); otherwise falls back to osascript.
    func post(kind: NotifKind = .system,
              title: String, body: String, identifier: String? = nil,
              destination: String? = nil, reference: String? = nil,
              project: String? = nil,
              presentationOverride: NativeNotificationPresentation? = nil,
              category: String? = nil) {
#if DEBUG
        guard !OperationLiveFixture.active else { return }
#endif
        if let tap = Self.postInterceptor {
            tap(PostRequest(kind: kind, title: title, body: body, destination: destination,
                            project: project, category: category))
            return
        }
        // An unusable native center normally selects AppleScript fallback;
        // capture must refuse the whole outbound path before that decision.
        guard Self.captureAllowsSystemNotifications else { return }
        let requestID = identifier ?? UUID().uuidString.lowercased()
        // The delivery level is taken ONCE, here, and carried through userInfo so
        // every stage of this notification (requested, submitted, presented,
        // opened, acted) records the same level even if Settings changes later.
        let presentationNow = presentationOverride ?? NotificationPreferences.nativePresentation(for: kind)
        let level: String? = presentationNow.map { $0.passive ? "passive" : "alert" }
        let attempt = NotificationEvidence.beginRequest(
            identifier: requestID, kind: kind, project: project, interruption: level)
        guard let presentation = presentationNow else {
            Self.log("suppressed kind=\(kind.rawValue) by delivery preferences")
            NotificationEvidence.record(identifier: requestID, kind: kind,
                                        stage: "suppressed", surface: "native",
                                        project: project, attempt: attempt, interruption: level)
            return
        }
        guard Self.usable, nativeSubmissionAuthorized else {
            // osascript cannot be passive: it always shows a banner. A quiet
            // kind therefore never takes the fallback (owner decision
            // 2026-11-04); it is simply not posted natively, and stays in the
            // feed and badges.
            if presentation.passive {
                NotificationEvidence.record(identifier: requestID, kind: kind,
                                            stage: "suppressed", surface: "native",
                                            outcome: "passive_unavailable",
                                            project: project, attempt: attempt, interruption: level)
                return
            }
            Self.osascriptFallback(title: title, body: body,
                                    playsSound: presentation.playsSound)
            NotificationEvidence.record(identifier: requestID, kind: kind,
                                        stage: "submitted", surface: "osascript",
                                        outcome: "attempted", project: project,
                                        attempt: attempt, interruption: level)
            return
        }
        let content = Self.content(title: title, body: body, destination: destination,
                                   reference: reference, project: project,
                                   playsSound: presentation.playsSound, kind: kind,
                                   attempt: attempt, passive: presentation.passive,
                                   interruption: level, category: category)
        let req = UNNotificationRequest(identifier: requestID,
                                        content: content, trigger: nil)
        let center = UNUserNotificationCenter.current()
        center.add(req) { err in
            if err != nil {
                NotificationEvidence.record(identifier: requestID, kind: kind,
                                            stage: "failed", surface: "native",
                                            outcome: "failed", failureClass: "submission",
                                            project: project, attempt: attempt, interruption: level)
                guard !presentation.passive else { return }
                Self.osascriptFallback(title: title, body: body,
                                        playsSound: presentation.playsSound)
                NotificationEvidence.record(identifier: requestID, kind: kind,
                                            stage: "submitted", surface: "osascript",
                                            outcome: "attempted", project: project,
                                            attempt: attempt, interruption: level)
            } else {
                NotificationEvidence.record(identifier: requestID, kind: kind,
                                            stage: "submitted", surface: "native",
                                            outcome: "accepted", project: project,
                                            attempt: attempt, interruption: level)
                Self.observeDelivered(center: center,
                                      identifier: requestID, kind: kind,
                                      project: project, attempt: attempt,
                                      interruption: level)
            }
        }
    }

    // Show the banner even when Commandem is frontmost (default is to suppress
    // an app's own notifications while it's active).
    func userNotificationCenter(_ center: UNUserNotificationCenter,
                                willPresent notification: UNNotification,
                                withCompletionHandler handler:
                                    @escaping (UNNotificationPresentationOptions) -> Void) {
        let info = notification.request.content.userInfo
        let kind = NotifKind(rawValue: info["commandem_kind"] as? String ?? "") ?? .system
        let attempt = Int(info["commandem_attempt"] as? String ?? "") ?? 1
        NotificationEvidence.record(identifier: notification.request.identifier,
                                    kind: kind, stage: "presented", surface: "native",
                                    project: info["project"] as? String, attempt: attempt,
                                    interruption: info["commandem_interruption"] as? String)
        handler(Self.presentationOptions(
            passive: notification.request.content.interruptionLevel == .passive,
            hasSound: notification.request.content.sound != nil))
    }

    /// Foreground presentation. A passive (quiet) notification is added to
    /// Notification Center's list with no banner and no sound even while
    /// Commandem is frontmost; only an interrupting one banners.
    static func presentationOptions(passive: Bool, hasSound: Bool)
        -> UNNotificationPresentationOptions {
        if passive { return [.list] }
        var options: UNNotificationPresentationOptions = [.banner]
        if hasSound { options.insert(.sound) }
        return options
    }

    struct ResponseEffects {
        var privacyMode: (String?) -> PrivacyMode = { PrivacyModePrefs.effective(project: $0) }
        var record: (InteractionEventRecord) -> Void = { NotificationEvidence.append($0) }
        var openApproval: (String, String) -> Void = { reference, project in
            NotificationCenter.default.post(
                name: .commandemOpenApproval, object: nil,
                userInfo: ["reference": reference, "project": project])
        }
        /// Every non-approval destination (see NotificationDestination). The
        /// default applies it through `model.pendingWindowCommand` and then
        /// summons the window, so no new modifier lands on the window body.
        var openRoute: (NotificationDestination.Route) -> Void = { route in
            Task { @MainActor in
                NotificationRouteApplier.apply(route, model: SnapshotDelegate.dockModel)
                WindowFocusEvidence.withRoute(.named("notification-summon")) {
                    NotificationCenter.default.post(name: .commandemSummon, object: nil)
                }
            }
        }
        var activate: () -> Void = { NSApp.requestActivation(because: "notification-response") }
        /// Answers one approval through the in-app card's own path and reports
        /// the outcome. Injected so tests use a fake sink.
        var answerApproval: (ApprovalNotificationAnswer.Decision,
                             @escaping (ApprovalNotificationAnswer.Outcome) -> Void) -> Void = { decision, done in
            Task { @MainActor in
                done(await ApprovalNotificationAnswer.answer(decision))
            }
        }
        /// Drops the answered card from the live list so the badge clears now;
        /// the next stream `approvals` event reconciles the authoritative list.
        var settleApproval: (String) -> Void = { id in
            Task { @MainActor in
                SnapshotDelegate.dockModel?.pendingApprovals.removeAll { $0.id == id }
            }
        }
        /// Adds the allow rule for a blocked command (pattern, project) and
        /// reports whether the CLI accepted it.
        var allowBlocked: (String, String, @escaping (Bool) -> Void) -> Void = { pattern, project, done in
            Task { @MainActor in
                let path = SnapshotDelegate.dockModel?.commandemPath
                let r = await CommandemExec.capture(
                    commandemPath: path, ["policy", "add", "allow", pattern, project])
                done(r.ok)
            }
        }
        /// A short follow-up notification (already handled, or failed).
        var postFollowUp: (_ id: String, _ title: String, _ body: String, _ forceDelivery: Bool) -> Void = {
            id, title, body, forceDelivery in
            NotificationManager.shared.post(
                kind: .system, title: title, body: body,
                identifier: "commandem-approval-followup:\(id)",
                presentationOverride: forceDelivery ? NativeNotificationPresentation(playsSound: false) : nil)
        }
    }

    // The value-input handler is shared with injected controls; tests never
    // need a live notification center or app activation.
    func userNotificationCenter(_ center: UNUserNotificationCenter,
                                didReceive response: UNNotificationResponse,
                                withCompletionHandler handler: @escaping () -> Void) {
        Self.handleResponse(identifier: response.notification.request.identifier,
                            actionIdentifier: response.actionIdentifier,
                            info: response.notification.request.content.userInfo,
                            completion: handler)
    }

    static func handleResponse(identifier: String, actionIdentifier: String,
                               info: [AnyHashable: Any],
                               effects: ResponseEffects = ResponseEffects(),
                               completion: @escaping () -> Void) {
        if let decision = ApprovalNotificationAnswer.decision(
            actionIdentifier: actionIdentifier, info: info) {
            handleApprovalAction(identifier: identifier, decision: decision, info: info,
                                 effects: effects, completion: completion)
            return
        }
        if actionIdentifier == ApprovalAttention.blockedAllowAction,
           let pattern = info["reference"] as? String, !pattern.isEmpty,
           let project = info["project"] as? String, !project.isEmpty {
            effects.record(NotificationEvidence.row(
                identifier: identifier, kind: .blocked, stage: "acted", surface: "native",
                action: "allow", project: project,
                attempt: Int(info["commandem_attempt"] as? String ?? "") ?? 1,
                privacyMode: effects.privacyMode(project),
                interruption: info["commandem_interruption"] as? String))
            effects.allowBlocked(pattern, project) { ok in
                if !ok {
                    effects.postFollowUp(identifier, "Rule not added",
                                         "Open Commandem to allow it from Notifications.", false)
                }
                completion()
            }
            return
        }
        defer { completion() }
        let kind = NotifKind(rawValue: info["commandem_kind"] as? String ?? "") ?? .system
        let attempt = Int(info["commandem_attempt"] as? String ?? "") ?? 1
        let project = info["project"] as? String
        let privacyMode = effects.privacyMode(project)
        if actionIdentifier == UNNotificationDismissActionIdentifier {
            effects.record(NotificationEvidence.row(
                identifier: identifier, kind: kind, stage: "acted", surface: "native",
                action: "dismiss", project: project, attempt: attempt, privacyMode: privacyMode,
                interruption: info["commandem_interruption"] as? String))
            return
        } else {
            effects.record(NotificationEvidence.row(
                identifier: identifier, kind: kind, stage: "opened", surface: "native",
                action: "default", project: project, attempt: attempt, privacyMode: privacyMode,
                interruption: info["commandem_interruption"] as? String))
        }
        let route = NotificationDestination.route(
            destination: info["destination"] as? String,
            reference: info["reference"] as? String,
            project: info["project"] as? String)
        WindowFocusEvidence.withRoute(.notification(route)) {
            switch route {
            case .approval(let reference, let project):
                effects.openApproval(reference, project)
            case .none:
                break
            case let route:
                effects.openRoute(route)
            }
            effects.activate()
        }
    }

    /// Allow/Deny pressed on a notification. Records the action, answers through
    /// the card's path, and finishes the response only once the answer settled.
    /// It never opens a window and never touches the badge unless it was decided.
    private static func handleApprovalAction(
        identifier: String, decision: ApprovalNotificationAnswer.Decision,
        info: [AnyHashable: Any], effects: ResponseEffects, completion: @escaping () -> Void) {
        let attempt = Int(info["commandem_attempt"] as? String ?? "") ?? 1
        let project = info["project"] as? String
        let privacyMode = effects.privacyMode(project)
        let interruption = info["commandem_interruption"] as? String
        effects.answerApproval(decision) { outcome in
            let disposition: String
            let failure: ApprovalNotificationAnswer.FailureCategory?
            switch outcome {
            case .answered:
                disposition = "answered"
                failure = nil
                effects.settleApproval(decision.id)
            case .alreadyHandled:
                disposition = "already_handled"
                failure = nil
                effects.postFollowUp(decision.id, ApprovalNotificationAnswer.handledTitle,
                                     ApprovalNotificationAnswer.handledBody, false)
            case .failed(let reason, let category):
                disposition = "failed"
                failure = category
                effects.postFollowUp(decision.id, "Approval not answered",
                                     "The decision was not delivered. Open Commandem to answer it. \(reason)"
                                        .prefix(160).description, true)
            }
            effects.record(NotificationEvidence.row(
                identifier: identifier, kind: .approval, stage: "acted", surface: "native",
                action: decision.allow ? "allow" : "deny", outcome: disposition, failureClass: failure?.rawValue,
                project: project, attempt: attempt, privacyMode: privacyMode, interruption: interruption))
            completion()
        }
    }

    static func content(title: String, body: String, destination: String? = nil,
                        reference: String? = nil, project: String? = nil,
                        playsSound: Bool = true, kind: NotifKind = .system,
                        attempt: Int = 1, passive: Bool = false,
                        interruption: String? = nil, category: String? = nil)
        -> UNMutableNotificationContent {
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        content.sound = playsSound && !passive ? .default : nil
        // Passive: delivered to Notification Center without lighting the screen,
        // banner or sound. Needs no entitlement (unlike timeSensitive/critical).
        content.interruptionLevel = passive ? .passive : .active
        content.categoryIdentifier = category ?? (kind == .approval ? ApprovalAttention.category
                                                     : (kind == .blocked && reference?.isEmpty == false
                                                        ? ApprovalAttention.blockedCategory : evidenceCategory))
        var info: [String: String] = ["commandem_kind": kind.rawValue,
                                      "commandem_attempt": String(attempt)]
        if let destination { info["destination"] = destination }
        if let reference { info["reference"] = reference }
        if let project { info["project"] = project }
        if let interruption { info["commandem_interruption"] = interruption }
        content.userInfo = info
        return content
    }

    /// Acceptance is not delivery. One bounded follow-up asks the OS for its
    /// delivered set and records presentation only when the exact request is
    /// present in Notification Center.
    private static func observeDelivered(center: UNUserNotificationCenter,
                                         identifier: String, kind: NotifKind,
                                         project: String?, attempt: Int,
                                         interruption: String?) {
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + .milliseconds(400)) {
            center.getDeliveredNotifications { notifications in
                let identifiers = notifications.map { $0.request.identifier }
                guard delivered(identifier: identifier, among: identifiers) else { return }
                NotificationEvidence.record(
                    identifier: identifier, kind: kind, stage: "presented",
                    surface: "notification_center", outcome: "observed",
                    project: project, attempt: attempt, interruption: interruption)
            }
        }
    }

    static func delivered(identifier: String, among deliveredIdentifiers: [String]) -> Bool {
        deliveredIdentifiers.contains(identifier)
    }

    /// The legacy path: `osascript display notification`. Attributed to Script
    /// Editor (a click opens it), but it works with no bundle and no
    /// authorization, so it's the safe fallback.
    static func osascriptFallback(title: String, body: String, playsSound: Bool = true) {
#if DEBUG
        guard !OperationLiveFixture.active else { return }
#endif
        // Direct and delayed native-error callers share the same capture fence.
        guard captureAllowsSystemNotifications else { return }
        func esc(_ s: String) -> String {
            s.replacingOccurrences(of: "\\", with: "\\\\")
                .replacingOccurrences(of: "\"", with: "\\\"")
        }
        let sound = playsSound ? " sound name \"default\"" : ""
        let script = "display notification \"\(esc(body))\" with title \"\(esc(title))\"\(sound)"
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
        p.arguments = ["-e", script]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        p.terminationHandler = { _ in }
        try? p.run()
    }
}

extension Notification.Name {
    static let commandemOpenApproval = Notification.Name("CommandemOpenApproval")
}
