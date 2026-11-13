import SwiftUI

// Agent Builder gallery (Mission m-ad137ec2 task t-761b418c, U2 slice):
// replaces U1's cramped 4-row `templateList` with a real gallery -- cards
// grouped by category, a search box, and a short description + engine badge
// per card. There are 20 built-in templates now (`agents --templates
// --json`), too many for a plain scrolling list to browse by eye.
//
// RENDER DOCTRINE: this is the project's own named, deliberate EXCEPTION to
// "a scrolled region renders as a document, never a stack of composed rows"
// (CLAUDE.md's render-performance doctrine) -- the design doc's own
// affordance ledger calls it out explicitly: "Template gallery | Starting
// point | short static grid (14 [now 20]), the short-list exception | kept
// per card." Twenty short, shallow cards is exactly the documented floor
// ("five flat rows are fine... convert where a probe shows a real delta");
// there is no probe-shown wedge here to justify paying a document's lost
// per-card selection affordance for. So this stays a LazyVGrid of Equatable
// child-struct cards, same shape as AgentTemplateRow before it.
//
// Category is a DISPLAY-ONLY grouping computed from fields the Go core
// already discloses (has_schedule, engine) -- never a new judgment call.
// Swift owns no business logic here any more than U1's row did.

extension AgentTemplateInfo {
    /// Priority: a Recurring (scheduled) template groups there first -- the
    /// single most load-bearing fact about it, since it runs on its own
    /// clock rather than only when invoked. Next, a template pinned to one
    /// engine groups under that engine's name. Everything else (routed by
    /// `role`, not a fixed engine) is "General purpose". This never
    /// re-derives anything the CLI didn't already compute; it only buckets
    /// the booleans/string it already sent.
    var category: String {
        // A declared team role (persona.role) groups first: it is the fact
        // the owner picks a persona by, ahead of schedule or engine.
        if !personaRole.isEmpty { return "Crew personas" }
        if hasSchedule { return "Recurring" }
        if !engine.isEmpty { return AgentBuilderSheet.engineLabels[engine] ?? engine.capitalized }
        return "General purpose"
    }
}

/// One template card. Equatable + closures excluded from `==` (the
/// AgentTemplateRow/AgentRunRow boundary): only the template's own value
/// data and selection state should force a re-render.
struct AgentTemplateCard: View, Equatable {
    let template: AgentTemplateInfo
    let selected: Bool
    var onSelect: () -> Void = {}

    // Test-only body-eval probe (PaneRowBoundaryTests pattern).
    static var bodyEvalProbe: ((AgentTemplateInfo) -> Void)?

    static func == (l: AgentTemplateCard, r: AgentTemplateCard) -> Bool {
        l.template == r.template && l.selected == r.selected
    }

    static let width: CGFloat = 196
    static let height: CGFloat = 122

    var body: some View {
        let _ = Self.bodyEvalProbe?(template)
        Button(action: onSelect) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .top, spacing: 6) {
                    Text(template.name)
                        .font(.callout.weight(.semibold))
                        .lineLimit(1)
                        .truncationMode(.tail)
                    Spacer(minLength: 0)
                    Image(systemName: selected ? "checkmark.circle.fill" : "circle")
                        .font(.caption)
                        .foregroundStyle(selected ? Color.accentColor : Color.secondary.opacity(0.35))
                }
                if !template.description.isEmpty {
                    Text(template.description)
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .lineLimit(3)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
                badgeRow
            }
            .padding(10)
            .frame(width: Self.width, height: Self.height, alignment: .topLeading)
            .background(
                RoundedRectangle(cornerRadius: 8)
                    .fill(selected ? Color.accentColor.opacity(0.12) : Color.secondary.opacity(0.06))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 8)
                    .strokeBorder(selected ? Color.accentColor : Color.secondary.opacity(0.25))
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(template.description.isEmpty ? template.name : template.description)
    }

    @ViewBuilder private var badgeRow: some View {
        let badges = badgeLabels
        if !badges.isEmpty {
            HStack(spacing: 5) {
                ForEach(Array(badges.enumerated()), id: \.offset) { _, label in
                    Text(label)
                        .font(.system(size: 9, weight: .medium))
                        .padding(.horizontal, 5).padding(.vertical, 2)
                        .background(RoundedRectangle(cornerRadius: 4).fill(Color.secondary.opacity(0.12)))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
        }
    }

    private var badgeLabels: [String] {
        var out: [String] = []
        if !template.personaRole.isEmpty { out.append(template.personaRole.capitalized) }
        if !template.engine.isEmpty {
            out.append(AgentBuilderSheet.engineLabels[template.engine] ?? template.engine.capitalized)
        }
        if template.hasSchedule { out.append("Recurring") }
        if template.hasOutcome { out.append("Outcome check") }
        if template.hasArtifact { out.append("Artifact") }
        return out
    }
}

/// The gallery itself: a search box filtering name/description/engine, then
/// the filtered set grouped into category sections, each a LazyVGrid of
/// cards. Pure display state (`query`) lives in `@State` here, never
/// `@AppStorage` -- the render doctrine's "draft state lives in @State per
/// sheet" rule, scoped down to this subview.
struct AgentTemplateGallery: View {
    let templates: [AgentTemplateInfo]
    let selected: AgentTemplateInfo?
    var onSelect: (AgentTemplateInfo) -> Void = { _ in }
    /// Snapshot/preview seeding only: a real user always starts from "".
    var initialQuery: String = ""

    @State private var query: String

    init(templates: [AgentTemplateInfo], selected: AgentTemplateInfo?,
        initialQuery: String = "", onSelect: @escaping (AgentTemplateInfo) -> Void = { _ in }) {
        self.templates = templates
        self.selected = selected
        self.initialQuery = initialQuery
        self.onSelect = onSelect
        _query = State(initialValue: initialQuery)
    }

    /// Pure, so it's unit-testable without mounting a view: case-insensitive
    /// substring match over name/description/engine. An empty (or
    /// all-whitespace) query is "show everything", not "match nothing".
    static func filter(_ templates: [AgentTemplateInfo], query: String) -> [AgentTemplateInfo] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return templates }
        return templates.filter {
            $0.name.lowercased().contains(q)
                || $0.description.lowercased().contains(q)
                || $0.engine.lowercased().contains(q)
                || $0.personaRole.lowercased().contains(q)
        }
    }

    private var filtered: [AgentTemplateInfo] { Self.filter(templates, query: query) }

    /// Category-grouped sections, in first-seen order (stable; never an
    /// alphabetical re-sort that would separate a template from the
    /// neighbors `--templates --json` already ordered it next to).
    struct Section: Identifiable, Equatable {
        let category: String
        let items: [AgentTemplateInfo]
        var id: String { category }
    }

    /// Pure, so grouping is unit-testable without mounting a view.
    static func sections(_ templates: [AgentTemplateInfo]) -> [Section] {
        var order: [String] = []
        var buckets: [String: [AgentTemplateInfo]] = [:]
        for t in templates {
            let c = t.category
            if buckets[c] == nil { order.append(c) }
            buckets[c, default: []].append(t)
        }
        return order.map { Section(category: $0, items: buckets[$0] ?? []) }
    }

    private var sections: [Section] { Self.sections(filtered) }

    private let columns = [GridItem(.adaptive(minimum: AgentTemplateCard.width,
                                               maximum: AgentTemplateCard.width + 24), spacing: 8)]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                TextField("Search templates", text: $query)
                    .textFieldStyle(.plain)
                    .font(.callout)
                if !query.isEmpty {
                    Button {
                        query = ""
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 8).padding(.vertical, 5)
            .background(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))

            if filtered.isEmpty {
                Text(templates.isEmpty ? "No built-in templates available."
                    : "No templates match \u{201c}\(query)\u{201d}.")
                    .font(.caption).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, minHeight: 100, alignment: .center)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        ForEach(sections) { section in
                            VStack(alignment: .leading, spacing: 6) {
                                HStack(spacing: 4) {
                                    Text(section.category)
                                        .font(.caption.weight(.semibold))
                                        .foregroundStyle(.secondary)
                                    Text("(\(section.items.count))")
                                        .font(.caption2)
                                        .foregroundStyle(.secondary.opacity(0.7))
                                }
                                LazyVGrid(columns: columns, alignment: .leading, spacing: 8) {
                                    ForEach(section.items) { t in
                                        AgentTemplateCard(template: t, selected: selected?.slug == t.slug) {
                                            onSelect(t)
                                        }
                                        .equatable()
                                    }
                                }
                            }
                        }
                    }
                    .padding(.vertical, 2)
                }
            }
        }
    }
}
