import SwiftUI

// Keep the activity clock's one-Hz invalidations in this tiny leaf. Native
// Text(Date, style: .timer) can stop painting in our fill-only, constraint-quiet
// host; explicit display state was verified there without weakening that guard.
struct ChatElapsedClock: View {
    @Environment(\.renderContext) private var renderContext
    let startedAt: Date
    @State private var sample: ChatElapsedClockSample?

    var body: some View {
        let _ = RenderWatch.tick("ChatElapsedClock", context: renderContext)
        // A newly mounted or re-used leaf must show this turn's actual elapsed
        // time immediately, before its keyed task gets a chance to run.
        Text(ChatElapsedClockTime.text(startedAt: startedAt, sample: sample, now: Date()))
            .task(id: startedAt) {
                sample = ChatElapsedClockSample(startedAt: startedAt, now: Date())
                while !Task.isCancelled {
                    do {
                        try await Task.sleep(nanoseconds: 1_000_000_000)
                    } catch {
                        return
                    }
                    guard !Task.isCancelled else { return }
                    // Recompute from the stable turn start. Delayed scheduling
                    // never accumulates drift or fabricates a shorter wait.
                    let next = ChatElapsedClockSample(startedAt: startedAt, now: Date())
                    if sample != next { sample = next }
                }
            }
    }
}

struct ChatElapsedClockSample: Equatable {
    let startedAt: Date
    let seconds: Int

    init(startedAt: Date, now: Date) {
        self.startedAt = startedAt
        seconds = ChatElapsedClockTime.seconds(startedAt: startedAt, now: now)
    }
}

enum ChatElapsedClockTime {
    static func seconds(startedAt: Date, now: Date) -> Int {
        let elapsed = now.timeIntervalSince(startedAt)
        guard elapsed.isFinite, elapsed > 0 else { return 0 }
        // Double(Int.max) rounds upward on 64-bit systems, so converting it
        // directly can trap. Clamp before conversion, even for malformed dates.
        guard elapsed < Double(Int.max) else { return Int.max }
        return Int(elapsed)
    }

    static func format(seconds: Int) -> String {
        let seconds = max(0, seconds)
        let second = String(format: "%02d", seconds % 60)
        if seconds < 3_600 { return "\(seconds / 60):\(second)" }
        let minute = String(format: "%02d", (seconds / 60) % 60)
        return "\(seconds / 3_600):\(minute):\(second)"
    }

    static func text(startedAt: Date, sample: ChatElapsedClockSample?, now: Date) -> String {
        if let sample, sample.startedAt == startedAt { return format(seconds: sample.seconds) }
        return format(seconds: seconds(startedAt: startedAt, now: now))
    }
}
