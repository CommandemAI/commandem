import Foundation

// Shared formatters for PolarisDialogs views. Hoisted to file-level
// to avoid allocating new instances inside view bodies / computed
// properties that re-evaluate on every SwiftUI tick.
//
// Access is internal (module-visible) so every split dialog file can
// reach these without duplicating the instances. They were `private`
// when the whole dialogs surface lived in one file; widening to
// internal is the minimum required by the split.

let dialogsISOFmt: ISO8601DateFormatter = {
    let f = ISO8601DateFormatter()
    f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    return f
}()

let dialogsISOPlain: ISO8601DateFormatter = {
    ISO8601DateFormatter()
}()

let dialogsShortTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.timeStyle = .short; f.dateStyle = .none
    return f
}()

let dialogsMediumDateFmt: DateFormatter = {
    let f = DateFormatter()
    f.dateStyle = .medium; f.timeStyle = .none
    return f
}()

let dialogsResetTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.dateFormat = "EEE h:mm a"
    return f
}()

let dialogsDecimalFmt: NumberFormatter = {
    let f = NumberFormatter(); f.numberStyle = .decimal
    return f
}()

/// Parse an ISO8601 timestamp (with or without fractional seconds)
/// using the module-level formatters.
func dialogsParseISO(_ ts: String) -> Date? {
    dialogsISOFmt.date(from: ts) ?? dialogsISOPlain.date(from: ts)
}

/// Format an integer with grouped decimal separators (e.g. 1,234).
func dialogsGrouped(_ n: Int) -> String {
    dialogsDecimalFmt.string(from: NSNumber(value: n)) ?? "\(n)"
}
