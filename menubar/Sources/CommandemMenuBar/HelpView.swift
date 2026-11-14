import SwiftUI

// HelpView is the in-app guide: short, honest explanations of the CONCEPTS the
// rest of the UI assumes you already know (attention buckets, what a "check" /
// "test" actually is, the roadmap model, the agent guardrails, the panes). It
// replaces the old "help" that was only a keyboard cheatsheet. Pure static
// content -- no CLI, no logic -- with a filter so a long list stays scannable.
struct HelpView: View {
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Guide", systemImage: "questionmark.circle")
                    .font(.headline)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
            .padding()

            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Search the guide…", text: $query)
                    .textFieldStyle(.plain)
                if !query.isEmpty {
                    Button { query = "" } label: { Image(systemName: "xmark.circle.fill") }
                        .buttonStyle(.borderless).foregroundStyle(.secondary)
                }
            }
            .padding(.horizontal).padding(.bottom, Space.sm)
            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    Text("Commandem is the layer ABOVE your coding agents — one place to see what needs you across every repo, agent, and machine, and to dispatch work back to them. The CLI is the product; this window is a view of it (every command below has a `--json` form).")
                        .font(.callout).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)

                    ForEach(HelpView.topics.filter(matches)) { topic in
                        HelpTopicCard(topic: topic)
                    }
                    if HelpView.topics.filter(matches).isEmpty {
                        Text("Nothing in the guide matches “\(query)”.")
                            .font(.callout).foregroundStyle(.secondary)
                    }
                }
                .padding()
            }
        }
        .frame(width: 520, height: 560)
    }

    private func matches(_ t: HelpTopic) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return true }
        return t.title.lowercased().contains(q)
            || t.body.lowercased().contains(q)
            || t.commands.joined(separator: " ").lowercased().contains(q)
    }
}

struct HelpTopic: Identifiable {
    let id = UUID()
    let icon: String
    let title: String
    let body: String              // markdown (rendered via MarkdownText)
    var commands: [String] = []   // optional CLI examples, shown monospaced
}

private struct HelpTopicCard: View {
    let topic: HelpTopic
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label(topic.title, systemImage: topic.icon)
                .font(.headline)
            MarkdownText(text: topic.body)
                .linkOpenRouted()
                .font(.callout)
                .frame(maxWidth: .infinity, alignment: .leading)
                .fixedSize(horizontal: false, vertical: true)
            if !topic.commands.isEmpty {
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(topic.commands, id: \.self) { c in
                        Text(c)
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 8).padding(.vertical, 4)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                                           in: RoundedRectangle(cornerRadius: Radius.sm))
                    }
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }
}

extension HelpView {
    // The guide's content. Honest and specific to how Commandem actually
    // behaves -- terms map to real CLI verbs / commandem.toml fields.
    static var topics: [HelpTopic] { [
        HelpTopic(
            icon: "bell.badge",
            title: "Attention: what needs you",
            body: """
            Every project sorts into one of three buckets, shown by the colored dot in the sidebar:
            **Needs attention** (orange) — a failing check, a finished agent run awaiting review, a PR to review, or a chat waiting on your answer. **Active** (blue) — a job running, or you're working in it right now. **Idle** (dim) — nothing to do.

            **Dismiss** (mute until the state changes) or **Snooze** (defer 24h) anything that isn't worth your attention right now — right-click a row, or ⌘D / ⌘E.
            """,
            commands: ["commandem status", "commandem ack <project>", "commandem snooze <project>"]
        ),
        HelpTopic(
            icon: "checkmark.seal",
            title: "Checks & tests",
            body: """
            A **check** is the command Commandem runs to know if a project is healthy — usually its test or build command. You set it once as `check_command` in the project's **commandem.toml** (for example `go test ./...` or `npm test`). When a check FAILS, the project enters **Needs attention**; when it passes again, it clears.

            This is different from **Engineering health** (the letter grade on the Roadmap tab): that's a one-off audit of hygiene — are there tests at all, linting, pre-commit hooks, a trunk-based workflow — not the pass/fail of your test suite.

            The **Deploy** gate runs your check command (your tests) and the health audit before it ships, so a red suite blocks the release.
            """,
            commands: [
                "commandem check <project>      # run the check_command now",
                "commandem health <project>     # the hygiene audit + grade",
                "commandem deploy <project> --check   # gate only, don't ship",
            ]
        ),
        HelpTopic(
            icon: "map",
            title: "Roadmap: campaigns & missions",
            body: """
            A roadmap is organized around **Campaigns** (the goals you're working toward) and **Missions** (the work). Each Mission can declare which Campaign it **supports**, so you can see whether the work actually moves a goal — a Mission tied to no Campaign is flagged *unaligned*.

            The **Next** banner names the single highest-leverage next step (deterministic, no AI). **Work on it** and the per-Campaign / per-Mission chat buttons tee that item up in the project's chat composer for you to review and send. **Next steps** (the ✦ button) is the AI version.
            """,
            commands: [
                "commandem roadmap <project>",
                "commandem roadmap <project> --add-campaign \"Ship publicly\"",
                "commandem roadmap <project> --add \"Docs pass\" --supports \"Ship publicly\"",
            ]
        ),
        HelpTopic(
            icon: "brain",
            title: "Chat & agents",
            body: """
            **Chat** is a live proxy to a coding agent (\(ChatAgentPrefs.label(ChatAgentPrefs.globalAgent)) by default; other agents selectable) running on your machine, in the real repo. It's a convenience so you don't leave the window — the differentiator is everything AROUND it.

            The **agent runtime** runs work unattended: `enqueue` stages a task, the `runner` drains the queue, `autopilot` runs a goal to completion, `conduct`/`orchestrate` fan a goal across many repos. Nothing runs until **you** start it, every unattended run is confined by a non-overridable **egress denylist** (no push / publish / network by default), and **Kill** is the hard brake.
            """,
            commands: [
                "commandem enqueue <project> \"<task>\"   # stage, don't run",
                "commandem runner                       # drain the queue (you start it)",
                "commandem kill --all                   # stop everything",
            ]
        ),
        HelpTopic(
            icon: "rectangle.split.2x1",
            title: "Panes, tabs & the \(ProductWorkspace.commandCenter.title)",
            body: """
            The **sidebar** lists projects grouped by attention. Selecting one opens its **detail** — the toolbar buttons switch with \(ToolbarShortcuts.helpSummary) (the digits follow the buttons the bar shows, in its order; Plan, Monitor and Review open the last pane used there, Code its first tab); the remaining digits are unassigned. ⌘⌥[ and ⌘⌥] step through the visible tabs in toolbar order. Every binding is editable in the ⌘/ shortcut list. The window can show **two panes** at once (⌘\\); the free pane defaults to the project's Overview.

            **Home** (the house button, ⌘⇧H) opens the **Command Center** over your panes: broadcast a goal or a command across projects, message any project, and watch the live Fleet. **Matrix** connects conversations and handoffs across projects and agents while preserving the source session behind every node. Opening a project closes the Command Center.
            """,
            commands: ["commandem ui   # the same, in a terminal"]
        ),
        HelpTopic(
            icon: "list.bullet.rectangle",
            title: "The feed & activity",
            body: """
            The home **Feed** is a cross-project timeline — commits, finished agent runs, deploys, and check failures/recoveries. It's curated to what's worth a glance by default; routine check polling is folded away behind **Show N routine updates**. You can attach a local note to any event.
            """,
            commands: ["commandem activity", "commandem digest   # the weekly summary"]
        ),
        HelpTopic(
            icon: "keyboard",
            title: "Keyboard & the command palette",
            body: """
            Press **⌘K** (or ⌘P) for the **command palette** — jump to any project or run any action by name. Press **⌘/** for the full, editable **keyboard-shortcut** list. Most things you can click, you can also type.
            """,
            commands: []
        ),
        HelpTopic(
            icon: "terminal",
            title: "It's a CLI first",
            body: """
            This window is one view of the `commandem` command-line tool. Anything here maps to a verb, and every verb has a **`--json`** form for scripting. When in doubt, the terminal is the source of truth.
            """,
            commands: ["commandem --help", "commandem <verb> -h"]
        ),
    ] }
}
