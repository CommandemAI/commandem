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
                        since: AdmiralDates.parse(item["since"]), actions: actions)
        }
    }
}

struct AdmiralAlertsSection: View {
    let alerts: [AdmiralAlertRow]
    let onAction: (AdmiralAlertAction) -> Void
    let onHandle: @MainActor (String) async -> AdmiralSendOutcome

    @State private var expanded: Bool
    @State private var selection: String?
    @State private var sending = false
    @State private var sendFailure: String?

    init(alerts: [AdmiralAlertRow], startExpanded: Bool = false,
         onAction: @escaping (AdmiralAlertAction) -> Void,
         onHandle: @escaping @MainActor (String) async -> AdmiralSendOutcome = { _ in .failed("The Admiral chat is unavailable.") }) {
        self.alerts = alerts
        self.onAction = onAction
        self.onHandle = onHandle
        _expanded = State(initialValue: startExpanded)
    }

    private var index: Int {
        alerts.firstIndex { $0.id == selection } ?? 0
    }

    var body: some View {
        if !alerts.isEmpty {
            Divider()
            VStack(alignment: .leading, spacing: Space.xs) {
                header
                if expanded {
                    ScrollView {
                        Text(document(for: alerts, includeHandle: true))
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(height: 192)
                    .accessibilityIdentifier("admiral.alerts.expanded")
                } else {
                    compactRow(alerts[index])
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
            if !expanded && alerts.count > 1 {
                Button { move(-1) } label: { Image(systemName: "chevron.left") }
                    .accessibilityLabel("Previous alert")
                Text("\(index + 1) of \(alerts.count)").monospacedDigit()
                    .accessibilityIdentifier("admiral.alerts.position")
                Button { move(1) } label: { Image(systemName: "chevron.right") }
                    .accessibilityLabel("Next alert")
            }
            Button { expanded.toggle() } label: {
                Image(systemName: expanded ? "chevron.up" : "chevron.down")
            }
            .accessibilityLabel(expanded ? "Collapse alerts" : "Expand alerts")
            .accessibilityIdentifier("admiral.alerts.expand")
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
            }
            .controlSize(.small)
        }
        .frame(height: 64)
        .accessibilityIdentifier("admiral.alerts.collapsed")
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
            }
        }
        return result
    }
}
