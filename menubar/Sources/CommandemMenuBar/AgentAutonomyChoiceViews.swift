import SwiftUI

/// The three choices as radio-style rows. A choice the agent cannot apply is disabled and says,
/// in one plain line, what the agent does instead. Presentational: it owns no preference writes.
struct AgentAutonomyChoiceList: View {
    let agent: String
    @Binding var selection: AgentAutonomyChoice?

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            ForEach(AgentAutonomyChoice.allCases) { choice in
                let note = choice.unavailableNote(for: agent)
                VStack(alignment: .leading, spacing: 2) {
                    Button { if note == nil { selection = choice } } label: {
                        HStack(alignment: .top, spacing: Space.sm) {
                            Image(systemName: selection == choice ? "largecircle.fill.circle" : "circle")
                                .foregroundStyle(note == nil ? Color.accentColor : Color.secondary)
                                .accessibilityHidden(true)
                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 6) {
                                    Text(choice.title).fontWeight(.medium)
                                    if choice.isRecommended {
                                        Text("Recommended").font(.caption).foregroundStyle(.secondary)
                                    }
                                }
                                Text(choice.detail).font(.caption).foregroundStyle(.secondary)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                            Spacer(minLength: 0)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(note != nil)
                    .accessibilityIdentifier("agent.setup.autonomy.\(choice.rawValue)")
                    // Outside the disabled button, so the note is never dimmed with the choice it explains.
                    if let note {
                        Text(note).font(.caption).foregroundStyle(.orange)
                            .fixedSize(horizontal: false, vertical: true)
                            .padding(.leading, 18 + Space.sm)
                            .accessibilityIdentifier("agent.setup.autonomy.note.\(choice.rawValue)")
                    }
                }
            }
        }
    }
}

/// The setup step: pick, confirm once, or skip (nothing is written until "Use this choice").
struct AgentAutonomyStepContent: View {
    let agent: String
    var defaults: UserDefaults = TestPrefsOverride.defaults
    @State private var selection: AgentAutonomyChoice?
    @State private var saved = false

    init(agent: String, defaults: UserDefaults = TestPrefsOverride.defaults, initial: AgentAutonomyChoice? = nil,
         saved: Bool = false) {
        self.agent = agent
        self.defaults = defaults
        _selection = State(initialValue: initial ?? AgentAutonomyChoice.current(agent: agent, defaults: defaults))
        _saved = State(initialValue: saved)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) { content }
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private var content: some View {
        Text("How much may \(ChatAgentPrefs.label(agent)) do on its own? This applies to \(ChatAgentPrefs.label(agent)) only; other agents keep their own settings. You can change it later in Settings.")
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
        AgentAutonomyChoiceList(agent: agent, selection: $selection)
        HStack {
            Button("Use this choice") {
                if let selection, selection.apply(agent: agent, to: defaults) { saved = true }
            }
            .disabled(selection == nil || saved || selection?.mapping(for: agent) == nil)
            .accessibilityIdentifier("agent.setup.autonomy.use")
            Text(saved ? "Saved. New chats use this choice." : "Skip this step to keep the current default.")
                .font(.caption).foregroundStyle(.secondary)
                .accessibilityIdentifier("agent.setup.autonomy.state")
        }
    }
}
