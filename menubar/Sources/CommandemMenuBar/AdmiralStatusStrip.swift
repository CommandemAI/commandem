import SwiftUI

// The Admiral panel's one compact status strip (Mission m-dba62cfd, skin).
// It replaces three separate lines in the panel header (the Lookout state, the
// steps waiting and the wake delivery switch) with one row, and folds every
// recording or delivery problem into one amber badge instead of orange text
// lines that pushed the chat down. Wording is pure so tests can pin it; the
// view only renders it. State comes from the same stores as before.

struct AdmiralStrip: Equatable {
    enum Tone: Equatable { case good, quiet, warn }
    /// Lookout state, short: "Watching", "Paused", "Offline".
    var state: String
    var tone: Tone
    /// "2 steps waiting", nil when none wait.
    var steps: String?
    /// "Wakes auto" or "Wakes held".
    var delivery: String
    /// Everything that went wrong with recording or delivery, one line each.
    var problems: [String]
    /// The Admiral's Guard duty count, "3 active, 1 standby, 1 parked"; nil
    /// when there is no standing squadron.
    var guardDuty: String? = nil

    static func make(phase: AdmiralStatusStore.Phase, stepCount: Int, stepFailure: String?,
                     deliverOn: Bool, undelivered: String?, controlError: String?,
                     guardDuty: String? = nil) -> AdmiralStrip {
        var problems: [String] = []
        let state: String
        var tone = Tone.quiet
        switch phase {
        case .idle: state = "Not checked"
        case .loading: state = "Checking"
        case .unavailable(let why):
            state = "Unavailable"
            problems.append("\(AdmiralBranding.name) status unavailable: \(why)")
        case .loaded(let s):
            switch s.state {
            case .watching: state = "Watching"; tone = .good
            case .paused: state = "Paused"
            case .offline: state = "Offline"; tone = .warn
            case .noQuota: state = "Out of quota"; tone = .warn
            case .unknown: state = "State unknown"
            }
        }
        if let stepFailure, !stepFailure.isEmpty { problems.append(stepFailure) }
        if let undelivered, !undelivered.isEmpty { problems.append(undelivered) }
        if let controlError, !controlError.isEmpty { problems.append(controlError) }
        let steps = stepCount <= 0 ? nil : (stepCount == 1 ? "1 step waiting" : "\(stepCount) steps waiting")
        return AdmiralStrip(state: state, tone: tone, steps: steps,
                            delivery: deliverOn ? "Wakes auto" : "Wakes held", problems: problems,
                            guardDuty: guardDuty.flatMap { $0.isEmpty ? nil : BridgeStaff.guardLabel + ": " + $0 })
    }

    var accessibilitySummary: String {
        ([state, steps, delivery].compactMap { $0 }
            + (problems.isEmpty ? [] : ["\(problems.count) problem\(problems.count == 1 ? "" : "s")"]))
            .joined(separator: ", ")
    }
}

struct AdmiralStatusStrip: View {
    @ObservedObject var store: AdmiralStatusStore
    @ObservedObject var deliverer: AdmiralWakeDeliverer
    @ObservedObject var steps: AdmiralStepsStore
    let commandemPath: String?
    let deliver: @MainActor (String) -> Void
    /// Snapshot seam: render the problem detail already open.
    var startShowingProblems = false
    /// BridgeStaff.dutyLine over the squadrons the caller already holds.
    var guardDuty: String? = nil
    /// The standing squadrons and the app model for the inline Guard chips (nil model: inert).
    var guardSquadrons: [SquadronJSON]? = nil
    var model: CommandemModel? = nil
    @State private var showProblems = false

    private var strip: AdmiralStrip {
        AdmiralStrip.make(
            phase: store.phase, stepCount: steps.queue.count, stepFailure: steps.failure,
            deliverOn: deliverer.deliverOn,
            undelivered: deliverer.undelivered.map { "Wake #\($0.seq) undelivered: \($0.reason)" },
            controlError: deliverer.controlError, guardDuty: guardDuty)
    }

    var body: some View {
        let s = strip
        VStack(alignment: .leading, spacing: Space.xs) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: Space.sm) { facts(s); Spacer(minLength: 0); controls(s) }
                VStack(alignment: .leading, spacing: Space.xs) {
                    facts(s)
                    HStack(spacing: Space.sm) { controls(s); Spacer(minLength: 0) }
                }
            }
            if let note = store.note, !note.isEmpty {
                Text(note).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                    .accessibilityIdentifier("admiral.strip.note")
            }
            if showProblems, !s.problems.isEmpty {
                Text(s.problems.joined(separator: "\n"))
                    .font(.caption).foregroundStyle(Color.orange)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("admiral.strip.problems")
            }
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
        .frame(maxWidth: .infinity, alignment: .leading)
        .onAppear { if startShowingProblems { showProblems = true } }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(s.accessibilitySummary)
        .accessibilityIdentifier("admiral.strip")
    }

    private func facts(_ s: AdmiralStrip) -> some View {
        HStack(spacing: Space.xs) {
            Circle().fill(dot(s.tone)).frame(width: 7, height: 7)
            Text(s.state).font(.caption.weight(.semibold)).lineLimit(1)
            if let steps = s.steps {
                Text("\u{00B7}").foregroundStyle(.secondary)
                Text(steps).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            if let duty = s.guardDuty {
                Text("\u{00B7}").foregroundStyle(.secondary)
                // The counts ("Admiral's Guard: 2 active, ...") ride in the hover.
                Text(BridgeStaff.guardLabel).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                    .help(duty)
                    .accessibilityLabel(duty)
                    .accessibilityIdentifier("admiral.strip.steps")
                AdmiralGuardRowHost(squadrons: guardSquadrons, model: model)
            }
        }
    }

    private func controls(_ s: AdmiralStrip) -> some View {
        HStack(spacing: Space.sm) {
            Toggle(isOn: Binding(
                get: { deliverer.deliverOn },
                set: { on in Task { await deliverer.setDeliver(on) } })) {
                Text(s.delivery).font(.caption).lineLimit(1).fixedSize()
            }
            .toggleStyle(.switch).controlSize(.mini)
            .accessibilityIdentifier("admiral.deliverToggle")
            .help("When on, each Lookout wake is sent to \(AdmiralBranding.name) once. Off keeps wakes waiting.")
            if !s.problems.isEmpty { problemBadge(s) }
            Button {
                Task { await store.checkNow(commandemPath: commandemPath, delivery: AdmiralDraftDelivery(put: deliver)) }
            } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).controlSize(.small)
                .accessibilityLabel("Check now")
                .accessibilityIdentifier("admiral.checkNow")
                .help("Check now: reads the fleet status and drafts any open escalations in the chat for you to send")
        }
    }

    private func problemBadge(_ s: AdmiralStrip) -> some View {
        Button { showProblems.toggle() } label: {
            HStack(spacing: 2) {
                Image(systemName: "exclamationmark.triangle.fill").font(.system(size: 9, weight: .bold))
                Text("\(s.problems.count)").font(.system(size: 9, weight: .bold))
            }
            .foregroundStyle(.black.opacity(0.85))
            .padding(.horizontal, 5).padding(.vertical, 2)
            .background(Capsule().fill(Color.orange))
        }
        .buttonStyle(.plain)
        .accessibilityLabel("\(s.problems.count) recording or delivery problem\(s.problems.count == 1 ? "" : "s")")
        .accessibilityIdentifier("admiral.strip.badge")
        .help(s.problems.joined(separator: "\n"))
    }

    private func dot(_ tone: AdmiralStrip.Tone) -> Color {
        switch tone {
        case .good: return .green
        case .quiet: return .secondary
        case .warn: return .orange
        }
    }
}
