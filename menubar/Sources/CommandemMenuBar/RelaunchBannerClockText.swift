import SwiftUI

/// The ticking leaf for the relaunch banner's countdown ("Continuing ... in N s")
/// and its "Reconnecting... Ns" line. Only this view's own @State changes once a
/// second; ChatRelaunchResumeBanner and the chat pane never re-render on the
/// clock (render-performance doctrine: countdown state lives in a leaf view).
/// An explicit .task loop, not TimelineView(.periodic): per-second native
/// painting was measured to stall in this host (see ChatElapsedClock).
struct RelaunchBannerClockText: View {
    @Environment(\.renderContext) private var renderContext
    /// The fixed instant the line counts from or to; a new anchor restarts the clock.
    let anchor: Date
    let line: (Date) -> String
    @State private var shown: String?

    var body: some View {
        let _ = RenderWatch.tick("RelaunchBannerClockText", context: renderContext)
        // First paint is correct before the keyed task runs.
        Text(shown ?? line(Date()))
            .task(id: anchor) {
                shown = line(Date())
                while !Task.isCancelled {
                    do {
                        try await Task.sleep(nanoseconds: 1_000_000_000)
                    } catch {
                        return
                    }
                    guard !Task.isCancelled else { return }
                    let next = line(Date())
                    if shown != next { shown = next }
                }
            }
    }
}
