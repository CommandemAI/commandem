import AppKit
import SwiftUI

/// Ordinary callers retain UserDefaults. A deliberately isolated process can
/// supply memory without creating a shared or persistent preferences domain.
protocol NotificationPreferenceStore: AnyObject {
    func object(forKey key: String) -> Any?
    func string(forKey key: String) -> String?
    func bool(forKey key: String) -> Bool
    func set(_ value: Any?, forKey key: String)
}

extension UserDefaults: NotificationPreferenceStore {}

/// User-facing delivery policy shared by the unified feed, count badges, and
/// native macOS notifications. "Critical" is Commandem's highest priority and
/// uses an ordinary authorized macOS banner with sound; it does not request
/// Apple's separately-entitled Critical Alerts capability.
enum NotificationDelivery: String, CaseIterable, Identifiable {
    case critical
    case alert
    case silent
    case off

    var id: String { rawValue }

    var title: String {
        switch self {
        case .critical: "Critical"
        case .alert: "Alert"
        case .silent: "Silent"
        case .off: "Off"
        }
    }

    var rank: Int {
        switch self {
        case .critical: 3
        case .alert: 2
        case .silent: 1
        case .off: 0
        }
    }

    var requestsBanner: Bool { self == .critical || self == .alert }
    var requestsSound: Bool { self == .critical }
}

struct NativeNotificationPresentation: Equatable {
    let playsSound: Bool
    /// Quiet: delivered to Notification Center as a passive notification (no
    /// banner, no sound). Never routed through the osascript fallback.
    var passive: Bool = false
}

enum NotificationPreferences {
    static let feedKey = "commandem.notifications.feed"
    static let badgeKey = "commandem.notifications.badges"
    static let bannerKey = "commandem.notifications.banners"
    static let soundKey = "commandem.notifications.sounds"
    static let deliveryPrefix = "commandem.notifications.delivery."

    static let resettableKeys = [feedKey, badgeKey, bannerKey, soundKey]
        + NotifKind.allCases.map(deliveryKey)

    static func deliveryKey(_ kind: NotifKind) -> String {
        deliveryPrefix + kind.rawValue
    }

    /// WHAT (owner request) MEANS HERE (owner decision 2026-11-04: only pending
    /// approvals can interrupt). Defined from what the code can actually do:
    /// an interruption is a native macOS notification that banners (UN request
    /// at the default `.active` level, shown even while Commandem is frontmost,
    /// or the osascript fallback), plus a sound when delivery is Critical.
    /// Commandem holds neither the Critical Alerts nor the Time Sensitive
    /// entitlement and cannot break through Focus, so banner (+ sound) is the
    /// whole of it. QUIET is a UN request at `interruptionLevel = .passive`
    /// with no sound: it goes to Notification Center without a banner, stays
    /// clickable (see NotificationDestination), and also feeds the in-app list
    /// and Dock/menu counts. The osascript fallback is closed to quiet kinds
    /// because it cannot be passive.
    ///
    /// Defaults (setting `interrupts`, settings.toml, default "approvals"):
    ///   approval -> critical (banner + sound)
    ///   deployFailed -> alert (banner): owner addition 2026-11-04. Counts only a
    ///               nonzero deploy_command exit (forced included); see
    ///               internal/deployalert for what is NOT counted.
    ///   plan     -> alert    (banner): a plan awaiting approval is labelled
    ///               "Approve run", i.e. an approval
    ///   blocked  -> quiet: it is a policy DENIAL of a command (Allow
    ///               here/everywhere), not a pending tool approval, which is
    ///               the `.approval` kind
    ///   every other kind -> quiet
    /// With `interrupts = all` the earlier tiers return. An explicit per-kind
    /// choice in Settings always wins: that is the owner opting in.
    static func defaultDelivery(for kind: NotifKind) -> NotificationDelivery {
        if PrefsSync.interruptsMode == "all" { return legacyDefaultDelivery(for: kind) }
        switch kind {
        case .approval: return .critical
        case .plan, .deployFailed: return .alert
        case .killed, .system: return .off
        case .fleet, .attention, .review, .blocked, .directiveSync, .reminder,
             .conflict, .update, .run, .message, .ownerStep: return .silent
        }
    }

    /// The tiers before 2026-11-04, kept for `interrupts = all`.
    static func legacyDefaultDelivery(for kind: NotifKind) -> NotificationDelivery {
        switch kind {
        case .approval: return .critical
        case .plan, .fleet, .attention, .review, .blocked, .directiveSync, .reminder, .conflict, .deployFailed: return .alert
        case .update, .run, .message, .ownerStep: return .silent
        case .killed, .system: return .off
        }
    }

    /// True when this kind, under the effective preferences, produces a native
    /// banner (the definition of interrupting above).
    static func interrupts(_ kind: NotifKind,
                           defaults: any NotificationPreferenceStore = UserDefaults.standard) -> Bool {
        guard let presentation = nativePresentation(for: kind, defaults: defaults) else { return false }
        return !presentation.passive
    }

    static func delivery(for kind: NotifKind,
                         defaults: any NotificationPreferenceStore = UserDefaults.standard) -> NotificationDelivery {
        guard let raw = defaults.string(forKey: deliveryKey(kind)),
              let value = NotificationDelivery(rawValue: raw) else {
            return defaultDelivery(for: kind)
        }
        return value
    }

    static func setDelivery(_ delivery: NotificationDelivery, for kind: NotifKind,
                            defaults: any NotificationPreferenceStore = UserDefaults.standard) {
        defaults.set(delivery.rawValue, forKey: deliveryKey(kind))
    }

    static func bool(_ key: String, default fallback: Bool,
                     defaults: any NotificationPreferenceStore = UserDefaults.standard) -> Bool {
        defaults.object(forKey: key) == nil ? fallback : defaults.bool(forKey: key)
    }

    static func feedEnabled(_ defaults: any NotificationPreferenceStore = UserDefaults.standard) -> Bool {
        bool(feedKey, default: true, defaults: defaults)
    }

    static func badgesEnabled(_ defaults: any NotificationPreferenceStore = UserDefaults.standard) -> Bool {
        bool(badgeKey, default: true, defaults: defaults)
    }

    static func bannersEnabled(_ defaults: any NotificationPreferenceStore = UserDefaults.standard) -> Bool {
        bool(bannerKey, default: true, defaults: defaults)
    }

    static func soundsEnabled(_ defaults: any NotificationPreferenceStore = UserDefaults.standard) -> Bool {
        bool(soundKey, default: true, defaults: defaults)
    }

    static func includes(_ kind: NotifKind,
                         defaults: any NotificationPreferenceStore = UserDefaults.standard) -> Bool {
        delivery(for: kind, defaults: defaults) != .off
    }

    static func nativePresentation(for kind: NotifKind,
                                   defaults: any NotificationPreferenceStore = UserDefaults.standard)
        -> NativeNotificationPresentation? {
        let delivery = delivery(for: kind, defaults: defaults)
        // Quiet kinds still reach Notification Center (passive, no banner, no
        // sound), so the banner master switch does not apply to them.
        if delivery == .silent { return NativeNotificationPresentation(playsSound: false, passive: true) }
        guard bannersEnabled(defaults), delivery.requestsBanner else { return nil }
        return NativeNotificationPresentation(
            playsSound: soundsEnabled(defaults) && delivery.requestsSound)
    }

    /// Feed ORDER is not delivery. Before 2026-11-04 the default delivery tier
    /// doubled as the sort key (approval > alert kinds > silent kinds); making
    /// non-approvals quiet must not reshuffle the feed, so an unset kind keeps
    /// its former tier here and only an explicit Settings choice moves it.
    static func orderRank(for kind: NotifKind,
                          defaults: any NotificationPreferenceStore = UserDefaults.standard) -> Int {
        if let raw = defaults.string(forKey: deliveryKey(kind)),
           let explicit = NotificationDelivery(rawValue: raw) {
            return explicit.rank
        }
        switch kind {
        case .approval: return NotificationDelivery.critical.rank
        case .plan, .fleet, .attention, .review, .blocked, .directiveSync,
             .reminder, .conflict, .deployFailed: return NotificationDelivery.alert.rank
        case .update, .run, .message, .ownerStep: return NotificationDelivery.silent.rank
        case .killed, .system: return NotificationDelivery.off.rank
        }
    }

    static func sort(_ items: [NotifItem], defaults: any NotificationPreferenceStore = UserDefaults.standard) -> [NotifItem] {
        items.sorted { left, right in
            let leftRank = orderRank(for: left.kind, defaults: defaults)
            let rightRank = orderRank(for: right.kind, defaults: defaults)
            if leftRank != rightRank { return leftRank > rightRank }
            if left.urgency != right.urgency { return left.urgency > right.urgency }
            if left.project != right.project { return left.project < right.project }
            return left.id < right.id
        }
    }

    static func signature(_ defaults: any NotificationPreferenceStore = UserDefaults.standard) -> String {
        let masters = [feedKey, badgeKey, bannerKey, soundKey].map {
            bool($0, default: true, defaults: defaults) ? "1" : "0"
        }
        let deliveries = NotifKind.allCases.map {
            delivery(for: $0, defaults: defaults).rawValue
        }
        return (masters + deliveries).joined(separator: "|")
    }
}

extension NotifKind {
    var settingsTitle: String {
        switch self {
        case .update: "Updates"
        case .approval: "Approvals"
        case .plan: "Plans"
        case .fleet: "Outpost runs"
        case .attention: "Project attention"
        case .killed: "Failed or killed runs"
        case .review: "Reviews"
        case .run: "Completed runs"
        case .message: "Board messages"
        case .blocked: "Blocked actions"
        case .system: "App diagnostics"
        case .directiveSync: "Directive sync"
        case .reminder: "Reminders"
        case .conflict: "Sync conflicts"
        case .deployFailed: "Failed deploys"
        case .ownerStep: "Your steps"
        }
    }

    var settingsDetail: String {
        switch self {
        case .update: "A newer Commandem build is installed."
        case .approval: "An agent is waiting for an Allow or Deny decision."
        case .plan: "An unattended plan is ready for approval."
        case .fleet: "A local or remote orchestrated run needs intervention."
        case .attention: "Checks, links, or project health need attention."
        case .killed: "A run stopped without completing successfully."
        case .review: "A pull request or change is ready for review."
        case .run: "A run completed and its evidence is available."
        case .message: "A project sent an unread workspace board message."
        case .blocked: "A command was denied by policy."
        case .system: "Render stalls and other Commandem health warnings."
        case .directiveSync: "Your standing directives changed and projects are out of date."
        case .reminder: "A due reminder an agent set for you is ready."
        case .conflict: "A roadmap entry and its linked GitHub issue disagree and need a decision."
        case .deployFailed: "A deploy command exited with an error."
        case .ownerStep: "A new step only you can do appeared in Needs you."
        }
    }

    var settingsIcon: String {
        switch self {
        case .update: "arrow.up.circle"
        case .approval: "hand.raised"
        case .plan: "checklist"
        case .fleet: "server.rack"
        case .attention: "exclamationmark.triangle"
        case .killed: "xmark.octagon"
        case .review: "arrow.triangle.pull"
        case .run: "checkmark.circle"
        case .message: "envelope"
        case .blocked: "nosign"
        case .system: "stethoscope"
        case .directiveSync: "arrow.triangle.2.circlepath"
        case .reminder: "bell"
        case .conflict: "arrow.triangle.branch"
        case .deployFailed: "shippingbox"
        case .ownerStep: "person.fill.checkmark"
        }
    }
}

/// The Settings surface owns no second copy of notification state. Every
/// control writes the same keys consumed by the feed, Dock/menu badge, and
/// native notification manager, then invalidates their shared projection.
struct NotificationSettingsSections: View {
    let preferencesChanged: () -> Void

    var body: some View {
        Section("Surfaces") {
            NotificationMasterToggle("Show the in-app notification feed",
                                     key: NotificationPreferences.feedKey,
                                     preferencesChanged: preferencesChanged)
            NotificationMasterToggle("Show counts on the Dock and menu bar",
                                     key: NotificationPreferences.badgeKey,
                                     preferencesChanged: preferencesChanged)
            NotificationMasterToggle("Show macOS banners",
                                     key: NotificationPreferences.bannerKey,
                                     preferencesChanged: preferencesChanged)
            NotificationMasterToggle("Play notification sounds",
                                     key: NotificationPreferences.soundKey,
                                     preferencesChanged: preferencesChanged)
            Text("Turning off the feed does not erase activity. Clear All remains available and clears the same shared unread state used by every badge.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }

        Section("Alert types") {
            ForEach(NotifKind.allCases, id: \.rawValue) { kind in
                NotificationDeliveryRow(kind: kind,
                                        preferencesChanged: preferencesChanged)
            }
            Text(NotificationSettingsCopy.alertTypes)
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if let note = NotificationSettingsCopy.authorizationNote(
                authorized: NotificationManager.shared.nativeSubmissionAuthorized) {
                Text(note)
                    .font(.caption).foregroundStyle(StatusPalette.warn)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }

        Section {
            Button("Open macOS Notification Settings…") {
                guard let url = URL(string:
                    "x-apple.systempreferences:com.apple.Notifications-Settings.extension")
                else { return }
                NSWorkspace.shared.open(url)
            }
            Text("macOS can still suppress banners or sounds at the system level, including through Focus modes.")
                .font(.caption).foregroundStyle(.secondary)
        }
    }

}

private struct NotificationMasterToggle: View {
    let title: String
    let preferencesChanged: () -> Void
    @AppStorage private var value: Bool

    init(_ title: String, key: String, preferencesChanged: @escaping () -> Void) {
        self.title = title
        self.preferencesChanged = preferencesChanged
        _value = AppStorage(wrappedValue: true, key)
    }

    var body: some View {
        Toggle(title, isOn: Binding(
            get: { value },
            set: { next in
                value = next
                preferencesChanged()
            }))
    }
}

private struct NotificationDeliveryRow: View {
    let kind: NotifKind
    let preferencesChanged: () -> Void
    @AppStorage private var rawDelivery: String

    init(kind: NotifKind, preferencesChanged: @escaping () -> Void) {
        self.kind = kind
        self.preferencesChanged = preferencesChanged
        _rawDelivery = AppStorage(
            wrappedValue: NotificationPreferences.defaultDelivery(for: kind).rawValue,
            NotificationPreferences.deliveryKey(kind))
    }

    private var delivery: Binding<NotificationDelivery> {
        Binding(
            get: {
                NotificationDelivery(rawValue: rawDelivery)
                    ?? NotificationPreferences.defaultDelivery(for: kind)
            },
            set: { delivery in
                rawDelivery = delivery.rawValue
                preferencesChanged()
            })
    }

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: kind.settingsIcon)
                .frame(width: 18)
                .foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: 2) {
                Text(kind.settingsTitle)
                Text(kind.settingsDetail)
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 12)
            Picker(kind.settingsTitle, selection: delivery) {
                ForEach(NotificationDelivery.allCases) { delivery in
                    Text(delivery.title).tag(delivery)
                }
            }
            .labelsHidden()
            .frame(width: 112)
        }
        .padding(.vertical, 2)
    }
}

/// Settings copy for the alert types, pure so it is tested. The setting lives in
/// settings.toml (`interrupts`) and is re-read on save, so a change applies to
/// the next notification without a relaunch.
enum NotificationSettingsCopy {
    static let alertTypes = "Only approvals, plans awaiting approval and failed deploys interrupt by default. Everything else arrives quietly in Notification Center (no banner, no sound) and in the badges. A failed deploy means the deploy command exited with an error; it does not cover a successful deploy whose post-deploy checks then failed. `commandem prefs interrupts all` restores a banner for every type. A change made in Settings applies to the next notification; a change made with the command line applies in this app at the next launch (the command-line notifiers pick it up immediately). Critical plays a sound and shows a banner. Alert shows a banner. Silent delivers quietly. Off hides that type. A type you set here always wins. These use normal macOS notification permission, not Apple's Critical Alerts entitlement."

    /// One line when macOS notifications are not authorized for Commandem.
    static func authorizationNote(authorized: Bool) -> String? {
        authorized ? nil : "macOS notifications are not authorized for Commandem, so quiet items appear only here and in the badges, not in Notification Center. Allow them in macOS Notification Settings."
    }
}
