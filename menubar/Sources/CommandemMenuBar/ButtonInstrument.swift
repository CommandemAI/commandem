import Foundation

/// Per-instance identity for a window view, held in an `@State` box so a
/// remount (a new SwiftUI identity) gets a new box and therefore a new id.
/// Mission m-9b9e1fca ("Title-bar buttons stop invoking after a remount"):
/// when a button action runs but no visible state changes, comparing the id
/// logged by the action with the id logged by `.onChange` tells whether the
/// action wrote to an instance that is no longer on screen.
final class ButtonInstrumentToken {
    private static let counter = LockedCounter()
    /// Monotonic, never reused (an ObjectIdentifier can be recycled after dealloc).
    let serial: Int
    init() { serial = Self.counter.next() }
    var id: String {
        "\(String(UInt(bitPattern: ObjectIdentifier(self).hashValue), radix: 16))#\(serial)"
    }
}

private final class LockedCounter: @unchecked Sendable {
    private let lock = NSLock()
    private var value = 0
    func next() -> Int { lock.lock(); defer { lock.unlock() }; value += 1; return value }
}

/// Rate-capped diagnostic lines for the dead-button hunt. Call only from
/// actions and `.onChange` handlers, never from a view body.
final class ButtonInstrument: @unchecked Sendable {
    static let shared = ButtonInstrument()

    private let lock = NSLock()
    private let maxLines: Int
    private let window: TimeInterval
    private let now: () -> Date
    private var stamps: [Date] = []
    private var dropped = 0
    var sink: (String) -> Void

    init(maxLines: Int = 40, window: TimeInterval = 10,
         now: @escaping () -> Date = Date.init,
         sink: @escaping (String) -> Void = { NSLog("%@", $0) }) {
        self.maxLines = maxLines; self.window = window; self.now = now; self.sink = sink
    }

    /// kind is STAGE-BUTTON, INBOX-BUTTON, SELECTION-SET, SELECTION-CHANGE or COMMAND-CHANGE.
    func log(_ kind: String, id: ButtonInstrumentToken, _ detail: String) {
        let t = now()
        lock.lock()
        stamps.removeAll { t.timeIntervalSince($0) > window }
        if stamps.count >= maxLines { dropped += 1; lock.unlock(); return }
        stamps.append(t)
        let skipped = dropped
        dropped = 0
        lock.unlock()
        if skipped > 0 { sink("BUTTON-INSTRUMENT rate-capped, dropped \(skipped) line(s)") }
        sink("\(kind) instance=\(id.id) \(detail)")
    }
}
