import SwiftUI

/// The "Your steps" section of Needs you: title, project, waiting time, the
/// options as chips, and Done for a task step. Tapping a chip answers at once.
/// Write refusals show the server's own message under the step.
struct MobileOwnerStepsSection: View {
    @ObservedObject var model: MobileOwnerStepsModel
    var service: any MobileOwnerStepsServing

    var body: some View {
        if !model.steps.isEmpty || model.loadError != nil {
            Section(model.steps.isEmpty ? "Your steps" : "Your steps (\(model.pendingCount))") {
                if let error = model.loadError {
                    Label(error, systemImage: "exclamationmark.triangle.fill")
                        .font(.caption).foregroundStyle(.red)
                        .accessibilityIdentifier("steps.error")
                }
                ForEach(model.steps) { step in
                    MobileOwnerStepRow(
                        step: step, answeredText: model.answered[step.id],
                        busy: model.inFlight.contains(step.id), notice: model.notices[step.id],
                        onOption: { index in Task { await model.answer(step, optionIndex: index, service: service) } },
                        onDone: { Task { await model.done(step, service: service) } })
                    .mobileThemedRowBackground()
                }
            }
        }
    }
}

struct MobileOwnerStepRow: View {
    let step: OwnerStep
    var answeredText: String?
    var busy = false
    var notice: String?
    var onOption: (Int) -> Void = { _ in }
    var onDone: () -> Void = {}

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline) {
                Text(step.title).font(.subheadline.weight(.semibold))
                Spacer(minLength: 8)
                if let age = step.age, !age.isEmpty {
                    Text(age).font(.caption2).foregroundStyle(.secondary)
                }
            }
            Text([step.project, step.missionTitle].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "))
                .font(.caption).foregroundStyle(.secondary)
            if let note = step.note, !note.isEmpty {
                Text(MobilePreviewText.plain(note)).font(.caption).foregroundStyle(.secondary).lineLimit(4)
            }
            if let answeredText {
                Label(answeredText, systemImage: "checkmark.circle.fill")
                    .font(.caption.weight(.semibold)).foregroundStyle(.green)
                    .accessibilityIdentifier("steps.answered.\(step.id)")
            } else if step.action == .none {
                Label("Answered on your Mac", systemImage: "checkmark.circle")
                    .font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                    .accessibilityIdentifier("steps.answeredOnMac.\(step.id)")
            } else if step.action == .unreadableOptions {
                Text("The options could not be read. Answer this one on your Mac.")
                    .font(.caption).foregroundStyle(.orange)
                    .accessibilityIdentifier("steps.unreadable.\(step.id)")
            } else if step.action == .options {
                ChipFlow {
                    ForEach(Array(step.options.enumerated()), id: \.offset) { index, option in
                        Button(option) { onOption(index + 1) }
                            .buttonStyle(.bordered).controlSize(.small)
                            .disabled(busy)
                            .accessibilityIdentifier("steps.option.\(step.id).\(index + 1)")
                    }
                }
            } else {
                Button("Mark done", action: onDone)
                    .buttonStyle(.borderedProminent).controlSize(.small).disabled(busy)
                    .accessibilityIdentifier("steps.done.\(step.id)")
            }
            if let notice {
                Text(notice).font(.caption).foregroundStyle(.orange)
                    .accessibilityIdentifier("steps.notice.\(step.id)")
            }
        }
        .padding(.vertical, 4)
    }
}

/// Wraps chips onto as many lines as they need.
private struct ChipFlow<Content: View>: View {
    @ViewBuilder var content: Content
    var body: some View {
        FlowLayout(spacing: 6) { content }
    }
}

private struct FlowLayout: Layout {
    var spacing: CGFloat
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        var x: CGFloat = 0, y: CGFloat = 0, rowHeight: CGFloat = 0, maxX: CGFloat = 0
        for view in subviews {
            let size = view.sizeThatFits(.unspecified)
            if x > 0, x + size.width > width { x = 0; y += rowHeight + spacing; rowHeight = 0 }
            x += size.width + spacing; maxX = max(maxX, x - spacing); rowHeight = max(rowHeight, size.height)
        }
        return CGSize(width: maxX, height: y + rowHeight)
    }
    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, rowHeight: CGFloat = 0
        for view in subviews {
            let size = view.sizeThatFits(.unspecified)
            if x > bounds.minX, x + size.width > bounds.maxX { x = bounds.minX; y += rowHeight + spacing; rowHeight = 0 }
            view.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(size))
            x += size.width + spacing; rowHeight = max(rowHeight, size.height)
        }
    }
}
