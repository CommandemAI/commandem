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

    var body: some View {
        if !alerts.isEmpty {
            Divider()
            VStack(alignment: .leading, spacing: Space.xs) {
                Label("Alerts", systemImage: "exclamationmark.circle")
                    .font(.caption.bold())
                    .accessibilityAddTraits(.isHeader)
                ScrollView {
                    Text(document)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 132)
                .environment(\.openURL, OpenURLAction { url in
                    guard let action = Self.resolveAction(url, in: alerts) else { return .discarded }
                    onAction(action)
                    return .handled
                })
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            .accessibilityIdentifier("admiral.alerts")
        }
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

    var document: AttributedString {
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
            if !alert.actions.isEmpty { result += AttributedString("\n") }
            for (index, action) in alert.actions.enumerated() {
                if index > 0 { result += AttributedString("  ") }
                var link = AttributedString(action.label)
                link.font = .caption.bold()
                link.link = Self.actionLink(alertID: alert.id, action: action)
                result += link
            }
        }
        return result
    }
}
