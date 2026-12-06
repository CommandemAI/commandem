import SwiftUI

enum AdmiralStepPageSize: Int, CaseIterable, Identifiable {
    static let key = "commandem.admiral.steps.pageSize"
    case three = 3, five = 5, ten = 10, all = 0
    var id: Int { rawValue }
    var label: String { self == .all ? "All" : String(rawValue) }

    static func storage(in defaults: UserDefaults?) -> AppStorage<Self> {
        AppStorage(wrappedValue: .five, key, store: defaults)
    }

    static func read(from defaults: UserDefaults = TestPrefsOverride.defaults) -> Self {
        guard let raw = defaults.object(forKey: key) as? Int,
              let size = Self(rawValue: raw) else { return .five }
        return size
    }

    static func set(_ size: Self, in defaults: UserDefaults = TestPrefsOverride.defaults) {
        guard read(from: defaults) != size else { return }
        defaults.set(size.rawValue, forKey: key)
    }

    func visibleCount(for count: Int, showAll: Bool) -> Int {
        self == .all || showAll ? count : min(rawValue, count)
    }
}

/// Settings control for the Admiral "Your steps" row cap (3 / 5 / 10 / All),
/// bound to the same preference key as the Steps header "Rows" menu and
/// writing only when the selection changes.
struct AdmiralStepsPageSizeSettingsRow: View {
    @AppStorage private var pageSize: AdmiralStepPageSize
    private let explicitDefaults: UserDefaults?

    init(defaults: UserDefaults? = TestPrefsOverride.active) {
        self.explicitDefaults = defaults
        _pageSize = AdmiralStepPageSize.storage(in: defaults)
    }

    private var activeSize: AdmiralStepPageSize {
        let _ = pageSize
        if let explicitDefaults {
            return AdmiralStepPageSize.read(from: explicitDefaults)
        }
        return pageSize
    }

    private func choose(_ next: AdmiralStepPageSize) {
        if let explicitDefaults {
            AdmiralStepPageSize.set(next, in: explicitDefaults)
        }
        guard next != pageSize else { return }
        pageSize = next
    }

    var body: some View {
        let selected = activeSize
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.sm) {
                Text("Admiral steps shown")
                Spacer(minLength: Space.sm)
                HStack(spacing: 2) {
                    ForEach(AdmiralStepPageSize.allCases) { size in
                        let isSelected = size == selected
                        Button {
                            choose(size)
                        } label: {
                            Text(size.label)
                                .font(.caption.weight(isSelected ? .semibold : .regular))
                                .foregroundStyle(isSelected ? Color.white : Color.primary)
                                .padding(.horizontal, 10)
                                .padding(.vertical, 3)
                                .background(
                                    RoundedRectangle(cornerRadius: 5, style: .continuous)
                                        .fill(isSelected ? Color.accentColor : Color.clear)
                                )
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Show \(size.label) steps")
                        .accessibilityAddTraits(isSelected ? .isSelected : [])
                    }
                }
                .padding(2)
                .background(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(Color.secondary.opacity(0.14))
                )
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("settings.admiral.stepsPageSize")
            Text("How many waiting steps show in the Admiral panel before Show all. Changing Rows in the steps header updates this setting too.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

/// The compact list ranks the presentation only. The CLI remains in charge of
/// which owner step the Admiral actually asks and when.
enum AdmiralCompactSteps {
    static let detailScheme = "commandem-admiral-step-detail"

    static func ordered(_ rows: [AdmiralStepRow]) -> [AdmiralStepRow] {
        // The wire exposes its coarse waiting age and already orders exact
        // ages. Preserve the incoming order for ties and unknown ages.
        rows.enumerated().sorted { left, right in
            let lhsDecision = left.element.kind == "decision"
            let rhsDecision = right.element.kind == "decision"
            if lhsDecision != rhsDecision { return lhsDecision }
            let lhsAge = hours(left.element.age) ?? -1
            let rhsAge = hours(right.element.age) ?? -1
            return lhsAge == rhsAge ? left.offset < right.offset : lhsAge > rhsAge
        }.map(\.element)
    }

    private static func hours(_ age: String) -> Int? {
        if age == "<1h" { return 0 }
        guard let unit = age.last, let count = Int(age.dropLast()), count >= 0,
              count <= Int.max / 24 else { return nil }
        switch unit {
        case "h": return count
        case "d": return count * 24
        default: return nil
        }
    }

    /// The display note follows the known Go message envelope; never render
    /// the transport marker or the instruction to the Admiral as owner copy.
    static func note(_ row: AdmiralStepRow) -> String {
        let message = row.message
        guard message.hasPrefix("[commandem owner step "),
              let metadata = message.range(of: "\n\nProject: "),
              let body = message[metadata.upperBound...].range(of: "\n\n") else { return "" }
        return String(message[body.upperBound...].prefix(1400)).trimmingCharacters(in: .whitespacesAndNewlines)
    }

    static func detailID(from url: URL) -> String? {
        guard url.scheme == detailScheme, url.host == "note" else { return nil }
        return URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?
            .first(where: { $0.name == "id" })?.value
    }

    private static func actionURL(_ scheme: String, host: String, id: String) -> URL? {
        var parts = URLComponents()
        parts.scheme = scheme
        parts.host = host
        parts.queryItems = [URLQueryItem(name: "id", value: id)]
        return parts.url
    }

    private static func compact(_ text: String, limit: Int) -> String {
        let value = text.split(whereSeparator: \.isWhitespace).joined(separator: " ")
        return value.count > limit ? String(value.prefix(limit - 1)) + "…" : value
    }

    static func document(_ rows: ArraySlice<AdmiralStepRow>, detailID: String?) -> AttributedString {
        var result = AttributedString()
        for row in rows {
            let hasConfirm = row.status == "answered" && row.kind != "decision"
            let isOpen = detailID == row.id
            var title = AttributedString(compact(row.title, limit: hasConfirm ? 23 : 33))
            title.font = .caption.weight(.semibold)
            result += title
            if !row.project.isEmpty {
                var chip = AttributedString("  [\(compact(row.project, limit: 14))]")
                chip.font = .caption2.weight(.medium)
                chip.foregroundColor = .secondary
                result += chip
            }
            if !row.age.isEmpty {
                var age = AttributedString("  " + compact(row.age, limit: 9))
                age.font = .caption2
                age.foregroundColor = .secondary
                result += age
            }
            var detail = AttributedString(isOpen ? "  Hide note" : "  Note")
            detail.font = .caption2.weight(.semibold)
            detail.link = actionURL(detailScheme, host: "note", id: row.id)
            result += detail
            if hasConfirm {
                var confirm = AttributedString("  Confirm done")
                confirm.font = .caption2.weight(.semibold)
                confirm.link = actionURL(AdmiralStepsSection.confirmScheme, host: "confirm", id: row.id)
                result += confirm
            }
            result += AttributedString("\n")
            if isOpen {
                let status = AdmiralStepsText.statusLine(row)
                let body = note(row)
                var annotation = AttributedString(body.isEmpty ? status : status + "\n" + body)
                annotation.font = .caption
                annotation.foregroundColor = .secondary
                result += annotation
                result += AttributedString("\n")
            }
        }
        return result
    }
}
