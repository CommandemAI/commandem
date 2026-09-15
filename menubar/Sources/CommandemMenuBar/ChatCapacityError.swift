import Foundation

enum ChatCapacityError {
    enum Kind: Equatable { case limit, credits }

    private static let creditPatterns = ["insufficient_quota", "insufficient credits", "credit balance is too low", "no credits remaining", "out of credits"]
    private static let limitPatterns = ["you've hit your", "usage_limit_reached", "rate_limit_exceeded", "usage limit reached", "quota exceeded", "quota reached", "exhausted your daily quota", "session limit"]

    // Classify only explicit provider diagnostics, never ordinary tool errors
    // or conversational mentions of a budget.
    static func kind(_ raw: String) -> Kind? {
        let lower = raw.lowercased()
        if creditPatterns.contains(where: lower.contains) { return .credits }
        if limitPatterns.contains(where: lower.contains) { return .limit }
        return nil
    }

    // Keep the original reset detail.
    static func message(_ raw: String) -> String {
        switch kind(raw) {
        case .credits:
            return raw + "\nThis turn stopped because the provider has no available quota or credits. Check the provider account or switch agents, then resend your message."
        case .limit:
            return raw + "\nThis turn stopped at the provider's usage limit. Wait for the limit to reset or switch agents, then resend your message. Paid continuation requires available provider credits."
        case nil:
            return raw
        }
    }

    // The provider's own reset hint, when the message carries one. Two shapes
    // observed live: claude's "resets 1am (America/New_York)" / "resets 1:30pm",
    // and antigravity's "Resets in 3h23m36s". Absolute clock times resolve to
    // the NEXT occurrence in the named zone (else the local one); relative
    // durations add to `now`. Nil when nothing parseable is present -- the
    // rate_limit_event's resetsAt is the preferred source anyway.
    static func resetDate(in raw: String, now: Date = Date(), calendar: Calendar = .current) -> Date? {
        let lower = raw.lowercased()
        // Relative: "resets in 3h23m36s", "resets in 2h 13m", "resets in 45m"
        if let r = lower.range(of: #"resets? in\s+((?:\d+\s*[dhms]\s*)+)"#, options: .regularExpression) {
            let spec = String(lower[r])
            var secs = 0.0
            let units: [(String, Double)] = [("d", 86_400), ("h", 3_600), ("m", 60), ("s", 1)]
            for (u, mult) in units {
                if let m = spec.range(of: #"(\d+)\s*"# + u, options: .regularExpression) {
                    let digits = spec[m].filter(\.isNumber)
                    secs += (Double(digits) ?? 0) * mult
                }
            }
            return secs > 0 ? now.addingTimeInterval(secs) : nil
        }
        // Absolute: "resets 1am", "resets 1:30pm (America/New_York)"
        guard let r = lower.range(of: #"resets?\s+(\d{1,2})(?::(\d{2}))?\s*(am|pm)"#, options: .regularExpression) else {
            return nil
        }
        let m = String(lower[r])
        let nums = m.split(whereSeparator: { !$0.isNumber }).compactMap { Int($0) }
        guard let hour12 = nums.first, (1...12).contains(hour12) else { return nil }
        let minute = nums.count > 1 ? nums[1] : 0
        let pm = m.hasSuffix("pm")
        var hour = hour12 % 12
        if pm { hour += 12 }
        var cal = calendar
        if let z = lower.range(of: #"\(([a-z_]+/[a-z_]+)\)"#, options: .regularExpression) {
            let name = String(lower[z]).trimmingCharacters(in: CharacterSet(charactersIn: "()"))
            if let tz = TimeZone(identifier: name.split(separator: "/").map { $0.prefix(1).uppercased() + $0.dropFirst() }.joined(separator: "/")) {
                cal.timeZone = tz
            }
        }
        var comps = cal.dateComponents([.year, .month, .day], from: now)
        comps.hour = hour; comps.minute = minute; comps.second = 0
        guard var date = cal.date(from: comps) else { return nil }
        if date <= now { date = cal.date(byAdding: .day, value: 1, to: date) ?? date }
        return date
    }
}
