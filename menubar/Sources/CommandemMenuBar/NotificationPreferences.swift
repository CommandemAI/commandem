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

    static func defaultDelivery(for kind: NotifKind) -> NotificationDelivery {
        switch kind {
        case .approval: .critical
        // reminder joins the .alert tier with plan/blocked/etc: a due,
        // owner-authored reminder is actionable the moment it appears, like
        // a plan awaiting approval -- not a passive completion (.silent).
        // conflict joins the same tier: a pending roadmap<->GitHub sync
        // conflict needs a decision, like a plan or a blocked command, not
        // a passive completion.
        case .plan, .fleet, .attention, .review, .blocked, .directiveSync, .reminder, .conflict: .alert
        case .update, .run, .message: .silent
        // killed/system default OFF (the 2026-10-13 notification-center
        // redesign, docs/design-notification-center.md): every code path
        // that sets a run's phase to Killed is the owner's OWN deliberate
        // `commandem kill`, never a surprise (a crash reconciles to Failed
        // instead), and `system` is a developer render/hang diagnostic, not
        // an owner decision. Both previously defaulted .critical despite
        // being structurally non-actionable -- the single highest-noise bug
        // the investigation traced (40 of 43 live inbox items were killed
        // runs on the owner's machine). Mirrors notifications.DefaultOn's
        // false entries for KindKilled/KindSystem.
        case .killed, .system: .off
        }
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
        guard bannersEnabled(defaults), delivery.requestsBanner else { return nil }
        return NativeNotificationPresentation(
            playsSound: soundsEnabled(defaults) && delivery.requestsSound)
    }

    static func sort(_ items: [NotifItem], defaults: any NotificationPreferenceStore = UserDefaults.standard) -> [NotifItem] {
        items.sorted { left, right in
            let leftRank = delivery(for: left.kind, defaults: defaults).rank
            let rightRank = delivery(for: right.kind, defaults: defaults).rank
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
        case .fleet: "Fleet runs"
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
            Text("Critical plays a sound and shows a banner. Alert shows a banner. Silent stays in Commandem and contributes to badges. Off hides that type. These use normal macOS notification permission, not Apple's Critical Alerts entitlement.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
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
