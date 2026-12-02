import Foundation

/// Display-only interpretation of a provider refusal. Never supplies a reset to
/// QuotaHold, its timer, the resume controller, or an automatic send.
enum ChatUsageLimitPresentation {
    static func title(provider: String, account: String?) -> String {
        guard let account, !account.isEmpty else {
            return "\(provider) · account not reported · usage limit"
        }
        return "\(provider) · \(account) · usage limit"
    }

    /// The reset the provider or the account's usage cache names; nil when the
    /// hold's time is only our own recheck timer.
    static func statedReset(_ hold: CommandemChat.QuotaHold) -> Date? {
        hold.resumeSource == .recheck ? nil : hold.resetsAt
    }

    /// "Checking again at <time>": the recheck fallback, never worded as a reset.
    static func recheckLine(_ at: Date, timeZone: TimeZone = .current) -> String {
        "Checking again at \(resetLabel(at, timeZone: timeZone))"
    }

    static func resetHint(structuredReset: Date?, reason: String, now: Date,
                          resumeSource: CommandemChat.ResumeSource = .provider,
                          timeZone: TimeZone = .current) -> String? {
        if resumeSource == .recheck {
            if let hint = absoluteResetHint(in: reason, timeZone: timeZone) {
                return hint > now ? "Available after \(resetLabel(hint, timeZone: timeZone))"
                                  : "Reported reset: \(resetLabel(hint, timeZone: timeZone))"
            }
            return structuredReset.map { recheckLine($0, timeZone: timeZone) }
        }
        guard let reset = structuredReset ?? absoluteResetHint(in: reason, timeZone: timeZone) else { return nil }
        let label = resetLabel(reset, timeZone: timeZone)
        return reset > now ? "Available after \(label)" : "Reported reset: \(label)"
    }

    /// The reset time as the notice and the switch line both write it.
    static func resetLabel(_ reset: Date, timeZone: TimeZone = .current) -> String {
        var style = Date.FormatStyle.dateTime
            .month(.abbreviated).day().hour(.defaultDigits(amPM: .abbreviated)).minute()
            .locale(Locale(identifier: "en_US_POSIX"))
        style.timeZone = timeZone
        return reset.formatted(style)
    }

    // Recognize the Codex absolute timestamp as a display hint, including its
    // English ordinal. Bounded input, validated components, no shell or URL use.
    private static let absolute = try? NSRegularExpression(
        pattern: #"try\s+again\s+at\s+([a-z]+)\s*(\d{1,2})(?:st|nd|rd|th)?,?\s*(\d{4})\s+(\d{1,2}):(\d{2})\s*([ap]m)\b"#,
        options: .caseInsensitive)
    private static let months = ["jan": 1, "january": 1, "feb": 2, "february": 2,
        "mar": 3, "march": 3, "apr": 4, "april": 4, "may": 5, "jun": 6, "june": 6,
        "jul": 7, "july": 7, "aug": 8, "august": 8, "sep": 9, "sept": 9, "september": 9,
        "oct": 10, "october": 10, "nov": 11, "november": 11, "dec": 12, "december": 12]

    static func absoluteResetHint(in reason: String, timeZone: TimeZone = .current) -> Date? {
        let text = String(reason.prefix(4096)) as NSString
        guard let match = absolute?.firstMatch(in: text as String, range: NSRange(location: 0, length: text.length)),
              match.numberOfRanges == 7 else { return nil }
        func value(_ index: Int) -> String { text.substring(with: match.range(at: index)).lowercased() }
        guard let month = months[value(1)], let day = Int(value(2)),
              let year = Int(value(3)), (1970...9999).contains(year),
              let hour = Int(value(4)), (1...12).contains(hour),
              let minute = Int(value(5)), (0...59).contains(minute) else { return nil }
        let hour24 = hour % 12 + (value(6) == "pm" ? 12 : 0)
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        let wanted = DateComponents(year: year, month: month, day: day, hour: hour24, minute: minute)
        guard let date = calendar.date(from: wanted) else { return nil }
        let actual = calendar.dateComponents([.year, .month, .day, .hour, .minute], from: date)
        guard actual.year == year, actual.month == month, actual.day == day,
              actual.hour == hour24, actual.minute == minute else { return nil }
        return date
    }
}
