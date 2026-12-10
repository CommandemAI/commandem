import SwiftUI

/// A short first-run tour after sign-in (owner 2026-12-10): three pages,
/// skippable in one tap. Static text only: no subprocess, no window changes,
/// so it cannot take focus or block a render.
enum FirstRunTour {
    static let title = "Quick tour"
    static let skipLabel = "Skip tour"
    struct Page: Equatable { let symbol: String; let heading: String; let body: String }
    static let pages: [Page] = [
        Page(symbol: "list.bullet.rectangle", heading: "Plan",
             body: "Missions say what agents should do and how done is known."),
        Page(symbol: "dot.radiowaves.left.and.right", heading: "Bridge",
             body: "Running work, health and what needs you, across every project."),
        Page(symbol: "checkmark.seal", heading: "Review",
             body: "Evidence of what agents did: checks, receipts and diffs."),
    ]
    /// The page after `index`, or nil when the tour is finished.
    static func next(after index: Int) -> Int? { index + 1 < pages.count ? index + 1 : nil }
}

struct FirstRunTourCard: View {
    let onFinish: () -> Void
    @State private var index = 0

    var body: some View {
        let page = FirstRunTour.pages[min(index, FirstRunTour.pages.count - 1)]
        VStack(alignment: .leading, spacing: Space.sm) {
            Label(page.heading, systemImage: page.symbol).font(.subheadline.weight(.semibold))
            Text(page.body).foregroundStyle(.secondary)
            HStack {
                Text("\(index + 1) of \(FirstRunTour.pages.count)").font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button(FirstRunTour.skipLabel, action: onFinish)
                Button(FirstRunTour.next(after: index) == nil ? "Done" : "Next") {
                    if let n = FirstRunTour.next(after: index) { index = n } else { onFinish() }
                }.buttonStyle(.borderedProminent)
            }
        }
    }
}
