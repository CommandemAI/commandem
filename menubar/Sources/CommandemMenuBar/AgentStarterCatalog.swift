import Foundation

/// Mission 660's first-run "what's most of your work?" picker. Each work
/// type maps to two or three starter personas the user previews and then
/// explicitly adds; nothing is written without that click, because adding
/// a starter creates files in the project's repository. Pure data so the
/// sets are unit-tested and the picker stays a view over them.
enum AgentWorkType: String, CaseIterable, Identifiable, Sendable {
    case backend, frontend, infra, data, mobile, other

    var id: String { rawValue }

    var title: String {
        switch self {
        case .backend: return "Backend"
        case .frontend: return "Frontend"
        case .infra: return "Infra / DevOps"
        case .data: return "Data / ML"
        case .mobile: return "Mobile"
        case .other: return "Something else"
        }
    }

    var icon: String {
        switch self {
        case .backend: return "server.rack"
        case .frontend: return "macwindow"
        case .infra: return "gearshape.2"
        case .data: return "chart.xyaxis.line"
        case .mobile: return "iphone"
        case .other: return "ellipsis.circle"
        }
    }
}

enum AgentStarterCatalog {
    /// Read-only tools for personas that should report rather than change
    /// code. A persona's tool list narrows what it may use; it never lifts
    /// the fleet guardrail floor.
    static let readOnlyTools = ["Read", "Grep", "Glob"]
    static let editTools = ["Read", "Grep", "Glob", "Edit", "Write", "Bash"]

    /// The starter drafts for a work type. `detail` is the free-text answer
    /// for `.other`; when present it is added to each persona's instructions
    /// as context, since there is no tailored set for an unnamed work type.
    static func starters(for type: AgentWorkType, detail: String = "") -> [AgentPersonaDraft] {
        let drafts: [AgentPersonaDraft]
        switch type {
        case .backend:
            drafts = [reviewer(focus: "API contracts, error handling, concurrency, and data integrity"),
                      testWriter(focus: "unit and integration tests around handlers, services, and storage"),
                      debugger()]
        case .frontend:
            drafts = [draft("ui-reviewer",
                            "Reviews UI changes for accessibility, rendering performance, and state bugs.",
                            readOnlyTools,
                            """
                            Review the current UI change. Check keyboard and screen-reader access, \
                            color contrast, unnecessary re-renders, layout shifts, and state that can \
                            fall out of sync. Report each finding with the file, line, and a concrete fix. \
                            Do not edit files.
                            """),
                      testWriter(focus: "component and interaction tests"),
                      debugger()]
        case .infra:
            drafts = [draft("ci-doctor",
                            "Diagnoses failing CI runs and build pipelines.",
                            editTools,
                            """
                            Find why the build or CI run fails. Reproduce it locally first, name the \
                            failing step and its root cause, and propose the smallest fix. Never \
                            weaken or skip a check to make it pass.
                            """),
                      draft("config-reviewer",
                            "Reviews infrastructure and deployment configuration for risk.",
                            readOnlyTools,
                            """
                            Review infrastructure, container, and deployment configuration. Flag \
                            exposed secrets, overly broad permissions, missing resource limits, and \
                            changes that are hard to roll back. Do not edit files.
                            """)]
        case .data:
            drafts = [draft("experiment-reviewer",
                            "Checks experiments for leakage, missing seeds, and invalid evaluation.",
                            readOnlyTools,
                            """
                            Review this experiment or analysis. Check for train/test leakage, \
                            unpinned seeds and dependencies, metrics computed on the wrong split, and \
                            claims the results do not support. Report each issue with its evidence. \
                            Do not edit files.
                            """),
                      draft("pipeline-debugger",
                            "Debugs data pipelines and training jobs.",
                            editTools,
                            """
                            Find why the pipeline or training job misbehaves. Inspect inputs, shapes, \
                            and intermediate outputs on a small sample before changing anything, and \
                            explain the root cause before proposing a fix.
                            """),
                      testWriter(focus: "data validation and transformation tests")]
        case .mobile:
            drafts = [draft("platform-reviewer",
                            "Reviews mobile changes against platform guidelines and lifecycle pitfalls.",
                            readOnlyTools,
                            """
                            Review this mobile change. Check app lifecycle handling, main-thread work, \
                            memory use, permissions prompts, accessibility, and platform guideline \
                            conflicts. Report findings with a concrete fix. Do not edit files.
                            """),
                      testWriter(focus: "unit and UI tests"),
                      debugger()]
        case .other:
            drafts = [reviewer(focus: "correctness, clarity, and missing tests"),
                      testWriter(focus: "the code paths that changed"),
                      debugger()]
        }
        let context = detail.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !context.isEmpty else { return drafts }
        return drafts.map { d in
            var d = d
            d.instructions += "\n\nContext about this work: \(context)\n"
            return d
        }
    }

    private static func draft(_ name: String, _ description: String, _ tools: [String],
                              _ instructions: String) -> AgentPersonaDraft {
        AgentPersonaDraft(name: name, description: description, model: "", tools: tools,
                          instructions: instructions + "\n")
    }

    private static func reviewer(focus: String) -> AgentPersonaDraft {
        draft("code-reviewer", "Reviews changes for bugs and risk before they land.", readOnlyTools,
              "Review the current change for \(focus). Report each finding with the file, line, "
              + "severity, and a concrete fix. Do not edit files.")
    }

    private static func testWriter(focus: String) -> AgentPersonaDraft {
        draft("test-writer", "Writes focused tests for recent changes.", editTools,
              "Write \(focus) for the recent change. Make each test fail without the change and "
              + "pass with it, run the suite, and report what is still untested.")
    }

    private static func debugger() -> AgentPersonaDraft {
        draft("debugger", "Finds the root cause of a bug before fixing it.", editTools,
              "Reproduce the reported bug first. Name the root cause with evidence before changing "
              + "code, make the smallest fix, and add a test that would have caught it.")
    }
}
