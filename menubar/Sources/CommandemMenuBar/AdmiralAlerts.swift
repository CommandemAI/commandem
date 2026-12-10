import SwiftUI

struct AdmiralAlertAction: Equatable {
    enum Destination: String {
        case project = "open-project"
        case checks = "open-checks"
        case accounts = "open-accounts"
        case policy = "open-policy"
    }

    let destination: Destination
    let label: String
    let target: String?
}

struct AdmiralAlertRow: Equatable {
    let id: String
    let title: String
    let detail: String?
    let lane: String?
    let project: String?
    let since: Date?
    let actions: [AdmiralAlertAction]
    /// The Lookout trigger behind this alert; "Mute this trigger" shows only when Go names one.
    var muteTrigger: String? = nil

    var handoffText: String {
        var lines = ["Handle this alert.", "Condition: " + title]
        let subject = [project, lane].compactMap { $0 }.filter { !$0.isEmpty }
        lines.append("Subject: " + (subject.isEmpty ? "All lanes" : subject.joined(separator: " / ")))
        if let detail, !detail.isEmpty { lines.append("Evidence: " + detail) }
        if let since { lines.append("Since: " + since.formatted(.iso8601)) }
        return lines.joined(separator: "\n")
    }

    static func decodeList(_ value: Any?) -> [Self] {
        ((value as? [[String: Any]]) ?? []).compactMap { item in
            guard let id = item["id"] as? String, !id.isEmpty,
                  let title = item["title"] as? String, !title.isEmpty else { return nil }
            let actions: [AdmiralAlertAction] = ((item["actions"] as? [[String: Any]]) ?? []).compactMap { action in
                guard let id = action["id"] as? String, let destination = AdmiralAlertAction.Destination(rawValue: id),
                      let label = action["label"] as? String, !label.isEmpty else { return nil }
                let target = action["target"] as? String
                if destination == .project || destination == .checks {
                    guard target?.isEmpty == false else { return nil }
                }
                return AdmiralAlertAction(destination: destination, label: label, target: target)
            }
            return Self(id: id, title: title, detail: item["detail"] as? String,
                        lane: item["lane"] as? String, project: item["project"] as? String,
                        since: AdmiralDates.parse(item["since"]), actions: actions,
                        muteTrigger: (item["mute_trigger"] as? String).flatMap { $0.isEmpty ? nil : $0 })
        }
    }
}

/// An alert Go is holding back (dismissed for this episode, or snoozed).
struct AdmiralHiddenAlert: Equatable {
    let id: String
    let title: String
    let snoozed: Bool
    let until: Date?

    var note: String {
        guard snoozed else { return "Dismissed" }
        guard let until else { return "Snoozed" }
        return "Snoozed until " + until.formatted(date: .omitted, time: .shortened)
    }

    /// Wire shape of `commandem admiral alerts --hidden --json` (Go owns the
    /// state): {"admiral_alerts":{"alerts":[{id,condition,subject,episode,state,until}]}}.
    struct Wire: Decodable {
        struct Item: Decodable {
            let id: String
            let condition: String?
            let subject: String?
            let state: String
            let until: String?
        }
        struct Body: Decodable {
            let hiddenCount: Int?
            let alerts: [Item]?
            enum CodingKeys: String, CodingKey { case hiddenCount = "hidden_count", alerts }
        }
        let admiral_alerts: Body
    }

    /// Dismissed and snoozed rows only; an unreadable payload yields nothing.
    static func decode(_ r: CommandemExec.Result) -> [Self] {
        guard r.ok, let data = r.output.data(using: .utf8),
              let wire = try? JSONDecoder().decode(Wire.self, from: data) else { return [] }
        return (wire.admiral_alerts.alerts ?? []).compactMap { item in
            guard item.state == "dismissed" || item.state == "snoozed", !item.id.isEmpty else { return nil }
            let name = [item.condition, item.subject].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            return Self(id: item.id, title: name.isEmpty ? item.id : name, snoozed: item.state == "snoozed",
                        until: AdmiralDates.parse(item.until))
        }
    }
}

/// What the row menu asks Go to do. Swift only dispatches; Go owns the state.
/// The verb shapes live here and nowhere else:
///   admiral alerts --dismiss ID | --snooze ID --for 15m|1h|tomorrow | --restore ID | --hidden
///   admiral mute TRIGGER --for 1h   (existing verb)
enum AdmiralAlertHide: Equatable {
    enum Snooze: String, CaseIterable {
        case quarterHour = "15m", hour = "1h", tomorrow = "tomorrow"
        var label: String {
            switch self {
            case .quarterHour: "Snooze 15 min"
            case .hour: "Snooze 1 hour"
            case .tomorrow: "Snooze until tomorrow"
            }
        }
    }

    case dismiss(String)
    case snooze(String, Snooze)
    case restore(String)
    case muteTrigger(String)

    static let listHidden = ["admiral", "alerts", "--hidden", "--json"]

    var arguments: [String] {
        switch self {
        case .dismiss(let id): ["admiral", "alerts", "--dismiss", id]
        case .snooze(let id, let how): ["admiral", "alerts", "--snooze", id, "--for", how.rawValue]
        case .restore(let id): ["admiral", "alerts", "--restore", id]
        case .muteTrigger(let trigger): ["admiral", "mute", trigger, "--for", "1h"]
        }
    }
}

struct AdmiralAlertsSection: View {
    let alerts: [AdmiralAlertRow]
    let hidden: [AdmiralHiddenAlert]
    let onAction: (AdmiralAlertAction) -> Void
    let onHandle: @MainActor (String) async -> AdmiralSendOutcome
    let onHide: (AdmiralAlertHide) -> Void

    @State private var showHidden: Bool
    @State private var expanded: Bool
    @State private var selection: String?
    @State private var sending = false
    @State private var sendFailure: String?

    init(alerts: [AdmiralAlertRow], hidden: [AdmiralHiddenAlert] = [], startExpanded: Bool = false,
         startShowingHidden: Bool = false,
         onAction: @escaping (AdmiralAlertAction) -> Void,
         onHandle: @escaping @MainActor (String) async -> AdmiralSendOutcome = { _ in .failed("The Admiral chat is unavailable.") },
         onHide: @escaping (AdmiralAlertHide) -> Void = { _ in }) {
        self.alerts = alerts
        self.hidden = hidden
        self.onAction = onAction
        self.onHandle = onHandle
        self.onHide = onHide
        _showHidden = State(initialValue: startShowingHidden)
        _expanded = State(initialValue: startExpanded)
    }

    /// The section (or its slim "N hidden" link) draws when anything is unhidden or restorable.
    static func showsSection(alerts: [AdmiralAlertRow], hidden: [AdmiralHiddenAlert]) -> Bool {
        !alerts.isEmpty || !hidden.isEmpty
    }

    /// True when only the slim "N hidden" link shows.
    static func isSlim(alerts: [AdmiralAlertRow], hidden: [AdmiralHiddenAlert]) -> Bool {
        alerts.isEmpty && !hidden.isEmpty
    }

    private var index: Int {
        alerts.firstIndex { $0.id == selection } ?? 0
    }

    var body: some View {
        // Full section only when something is unhidden; with only hidden alerts a one-line
        // "N hidden" link keeps them restorable.
        if Self.showsSection(alerts: alerts, hidden: hidden) {
            if !alerts.isEmpty { Divider() }
            VStack(alignment: .leading, spacing: Space.xs) {
                if alerts.isEmpty {
                    HStack(spacing: Space.xs) {
                        Spacer(minLength: 0)
                        Button("\(hidden.count) hidden") { showHidden.toggle() }
                            .buttonStyle(.link).font(.caption)
                            .accessibilityIdentifier("admiral.alerts.hiddenToggle")
                    }
                } else {
                    header
                }
                if alerts.isEmpty {
                    EmptyView()
                } else if expanded {
                    ScrollView {
                        Text(document(for: alerts, includeHandle: true))
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(height: 192)
                    .accessibilityIdentifier("admiral.alerts.expanded")
                } else {
                    compactRow(alerts[index])
                }
                if showHidden && !hidden.isEmpty {
                    Text(hiddenDocument)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityIdentifier("admiral.alerts.hidden")
                }
            }
            .environment(\.openURL, OpenURLAction { url in
                if let action = Self.resolveAction(url, in: alerts) {
                    onAction(action)
                    return .handled
                }
                if let alert = Self.resolveHandle(url, in: alerts) {
                    handle(alert)
                    return .handled
                }
                if let hide = Self.resolveHide(url, alerts: alerts, hidden: hidden) {
                    onHide(hide)
                    return .handled
                }
                return .discarded
            })
            .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            .accessibilityIdentifier("admiral.alerts")
            .alert("Could not send alert", isPresented: Binding(
                get: { sendFailure != nil }, set: { if !$0 { sendFailure = nil } }
            )) {
                Button("OK") { sendFailure = nil }
            } message: {
                Text(sendFailure ?? "")
            }
        }
    }

    private var header: some View {
        HStack(spacing: Space.xs) {
            Label("Alerts", systemImage: "exclamationmark.circle")
                .font(.caption.bold())
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: 0)
            if !hidden.isEmpty {
                Button("\(hidden.count) hidden") { showHidden.toggle() }
                    .accessibilityIdentifier("admiral.alerts.hiddenToggle")
            }
            if !expanded && alerts.count > 1 {
                Button { move(-1) } label: { Image(systemName: "chevron.left") }
                    .accessibilityLabel("Previous alert")
                Text("\(index + 1) of \(alerts.count)").monospacedDigit()
                    .accessibilityIdentifier("admiral.alerts.position")
                Button { move(1) } label: { Image(systemName: "chevron.right") }
                    .accessibilityLabel("Next alert")
            }
            if !alerts.isEmpty {
                Button { expanded.toggle() } label: {
                    Image(systemName: expanded ? "chevron.up" : "chevron.down")
                }
                .accessibilityLabel(expanded ? "Collapse alerts" : "Expand alerts")
                .accessibilityIdentifier("admiral.alerts.expand")
            }
        }
        .font(.caption)
        .buttonStyle(.borderless)
    }

    private func compactRow(_ alert: AdmiralAlertRow) -> some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Text(document(for: [alert], includeActions: false))
                .lineLimit(3)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            HStack {
                if !alert.actions.isEmpty {
                    Menu("Actions") {
                        ForEach(alert.actions.indices, id: \.self) { index in
                            let action = alert.actions[index]
                            Button(action.label) { onAction(action) }
                        }
                    }
                    .fixedSize()
                }
                Button("Handle with Admiral") { handle(alert) }
                    .disabled(sending)
                    .accessibilityIdentifier("admiral.alerts.handle")
                hideMenu(alert)
            }
            .controlSize(.small)
        }
        .frame(height: 64)
        .accessibilityIdentifier("admiral.alerts.collapsed")
    }

    private func hideMenu(_ alert: AdmiralAlertRow) -> some View {
        Menu("Hide") {
            Button("Dismiss") { onHide(.dismiss(alert.id)) }
            ForEach(AdmiralAlertHide.Snooze.allCases, id: \.self) { how in
                Button(how.label) { onHide(.snooze(alert.id, how)) }
            }
            if let trigger = alert.muteTrigger {
                Divider()
                Button("Mute this trigger for 1 h") { onHide(.muteTrigger(trigger)) }
            }
        }
        .fixedSize()
        .accessibilityIdentifier("admiral.alerts.hide")
    }

    private func move(_ offset: Int) {
        selection = alerts[(index + offset + alerts.count) % alerts.count].id
    }

    private func handle(_ alert: AdmiralAlertRow) {
        guard !sending else { return }
        sending = true
        Task { @MainActor in
            defer { sending = false }
            if case .failed(let reason) = await submit(alert) { sendFailure = reason }
        }
    }

    @MainActor
    func submit(_ alert: AdmiralAlertRow) async -> AdmiralSendOutcome {
        await onHandle(alert.handoffText)
    }

    static func handleLink(alertID: String) -> URL? {
        var components = URLComponents()
        components.scheme = "commandem-admiral-alert"
        components.host = "handle"
        components.queryItems = [URLQueryItem(name: "alert", value: alertID)]
        return components.url
    }

    static func resolveHandle(_ url: URL, in alerts: [AdmiralAlertRow]) -> AdmiralAlertRow? {
        guard url.scheme == "commandem-admiral-alert", url.host == "handle",
              let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems,
              let id = items.first(where: { $0.name == "alert" })?.value else { return nil }
        return alerts.first { $0.id == id }
    }

    static func actionLink(alertID: String, action: AdmiralAlertAction) -> URL? {
        var components = URLComponents()
        components.scheme = "commandem-admiral-alert"
        components.host = "open"
        components.queryItems = [
            URLQueryItem(name: "alert", value: alertID),
            URLQueryItem(name: "action", value: action.destination.rawValue),
            URLQueryItem(name: "target", value: action.target)
        ]
        return components.url
    }

    static func resolveAction(_ url: URL, in alerts: [AdmiralAlertRow]) -> AdmiralAlertAction? {
        guard url.scheme == "commandem-admiral-alert", url.host == "open",
              let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems,
              let id = items.first(where: { $0.name == "alert" })?.value,
              let destination = items.first(where: { $0.name == "action" })?.value else { return nil }
        let target = items.first(where: { $0.name == "target" })?.value
        return alerts.first(where: { $0.id == id })?.actions.first {
            $0.destination.rawValue == destination && $0.target == target
        }
    }

    static func hideLink(op: String, id: String) -> URL? {
        var components = URLComponents()
        components.scheme = "commandem-admiral-alert"
        components.host = "hide"
        components.queryItems = [URLQueryItem(name: "op", value: op), URLQueryItem(name: "alert", value: id)]
        return components.url
    }

    /// Only ids the panel is showing resolve, so a stale link does nothing.
    static func resolveHide(_ url: URL, alerts: [AdmiralAlertRow], hidden: [AdmiralHiddenAlert]) -> AdmiralAlertHide? {
        guard url.scheme == "commandem-admiral-alert", url.host == "hide",
              let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems,
              let op = items.first(where: { $0.name == "op" })?.value,
              let id = items.first(where: { $0.name == "alert" })?.value else { return nil }
        switch op {
        case "dismiss": return alerts.contains { $0.id == id } ? .dismiss(id) : nil
        case "restore": return hidden.contains { $0.id == id } ? .restore(id) : nil
        default: return nil
        }
    }

    var hiddenDocument: AttributedString {
        var result = AttributedString()
        for (row, item) in hidden.enumerated() {
            if row > 0 { result += AttributedString("\n") }
            var title = AttributedString(item.title)
            title.font = .caption
            result += title
            var note = AttributedString(" · " + item.note + "  ")
            note.font = .caption
            note.foregroundColor = .secondary
            result += note
            var restore = AttributedString("Restore")
            restore.font = .caption.bold()
            restore.link = Self.hideLink(op: "restore", id: item.id)
            result += restore
        }
        return result
    }

    var document: AttributedString { document(for: alerts) }

    private func document(for alerts: [AdmiralAlertRow], includeActions: Bool = true,
                          includeHandle: Bool = false) -> AttributedString {
        var result = AttributedString()
        for (row, alert) in alerts.enumerated() {
            if row > 0 { result += AttributedString("\n\n") }
            var title = AttributedString(alert.title)
            title.font = .caption.bold()
            result += title

            let metadata = [alert.lane, alert.project, alert.since.map { $0.formatted(date: .abbreviated, time: .shortened) }]
                .compactMap { $0 }.filter { !$0.isEmpty }
            if !metadata.isEmpty {
                var line = AttributedString("\n" + metadata.joined(separator: " · "))
                line.font = .caption
                line.foregroundColor = .secondary
                result += line
            }
            if let detail = alert.detail, !detail.isEmpty {
                var line = AttributedString("\n" + detail)
                line.font = .caption
                result += line
            }
            if includeActions && !alert.actions.isEmpty { result += AttributedString("\n") }
            for (index, action) in (includeActions ? alert.actions : []).enumerated() {
                if index > 0 { result += AttributedString("  ") }
                var link = AttributedString(action.label)
                link.font = .caption.bold()
                link.link = Self.actionLink(alertID: alert.id, action: action)
                result += link
            }
            if includeHandle {
                var link = AttributedString(alert.actions.isEmpty ? "\nHandle with Admiral" : "  Handle with Admiral")
                link.font = .caption.bold()
                link.link = Self.handleLink(alertID: alert.id)
                result += link
                var dismiss = AttributedString("  Dismiss")
                dismiss.font = .caption.bold()
                dismiss.link = Self.hideLink(op: "dismiss", id: alert.id)
                result += dismiss
            }
        }
        return result
    }
}
