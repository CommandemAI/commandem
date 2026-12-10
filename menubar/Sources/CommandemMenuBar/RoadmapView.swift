import AppKit
import ProjectNewsContract
import SwiftUI

/// Rejects roadmap reads that no longer belong to the selected project.
///
/// The companion deliberately keeps one SwiftUI identity across project
/// switches (remounting it made switching measurably slower), so cancellation
/// is the boundary between two projects. A subprocess may still finish after
/// its task is cancelled, though. The generation makes that late result
/// harmless, and also makes two overlapping reloads of one project last-write
/// wins.
struct RoadmapLoadFence: Equatable {
    struct Request: Equatable {
        let project: String
        let generation: UInt64
    }

    private(set) var activeProject: String?
    private var generation: UInt64 = 0

    mutating func activate(_ project: String) -> Request {
        activeProject = project
        generation &+= 1
        return Request(project: project, generation: generation)
    }

    mutating func request(for project: String) -> Request? {
        guard activeProject == project else { return nil }
        generation &+= 1
        return Request(project: project, generation: generation)
    }

    func accepts(_ request: Request, cancelled: Bool = false) -> Bool {
        !cancelled && activeProject == request.project && generation == request.generation
    }
}

/// Existing Comments action presentation. Targets are already admitted by the
/// canonical target builders; no ordinal lookup or thread read happens here.
enum RoadmapCommentsContextMenu {
    enum Action: String, ContextMenuActionID {
        case comments
        var menuIdentifier: String { "roadmap.context." + rawValue }
    }

    struct Scope: Hashable {
        let project: String
        let kind: LocalCommentTarget.Kind
    }

    static func entries(target: LocalCommentTarget?, open: @escaping (LocalCommentTarget) -> Void)
        -> [ContextMenuEntry<Action>] {
        guard let target else { return [] }
        return [.action(ContextMenuAction(id: .comments, title: ConversationLanguage.comments) {
            open(target)
        })]
    }

    /// Adapt the shared descriptor to the existing native document provider.
    /// Its carrier owns native lifetime checks; the supplied callback is canonical.
    static func items(target: LocalCommentTarget?, open: @escaping (LocalCommentTarget) -> Void)
        -> [(title: String, action: () -> Void)] {
        entries(target: target, open: open).compactMap { entry in
            guard case .action(let action) = entry else { return nil }
            return (action.title, action.perform)
        }
    }
}

// RoadmapView is the per-project roadmap: an ordered, editable list of missions
// (the managed [[mission]] block in the project's commandem.toml), an engineering-
// health strip (the opinionated best-practices surface: tests / lint / pre-commit
// / trunk-based), and an on-demand AI "next steps" panel. It is a pure renderer:
// every mutation shells `commandem roadmap <proj> --add/--set/--move/--rm` and every
// read shells `commandem roadmap <proj> --json` / `commandem health <proj> --json`, so
// no roadmap logic lives Swift-side -- the Go core owns the manifest write
// (managed block; the rest of polaris.toml is preserved byte-for-byte).
//
// It is featured two ways: as a primary detail Tab, and as the default companion
// in the second pane when that pane is otherwise free (see CommandemWindow's
// roadmapCompanion wiring).

/// An "Add ..." affordance that mounts its TextField ONLY while in use.
///
/// WHY (2026-08-19, the third wedge sample in a row): a plain SwiftUI
/// TextField is a PlatformTextFieldAdaptor whose updateNSView re-applies the
/// font, and NSTextFieldCell's _invalidateEffectiveFont invalidates intrinsic
/// size MID-LAYOUT-PASS -- re-entering layout (measured: 127 samples at
/// 04:11Z, 24 at 10:11Z). This view -- the roadmap COMPANION -- is mounted
/// beside EVERY chat, so its two resting add-fields put that machinery in the
/// window's hottest composition 100% of the time, to serve an action used a
/// few times a week. At rest this renders a borderless button (no text
/// machinery at all); clicking mounts the real field, focused; submit or
/// blur-with-empty collapses it back. One extra click to start adding,
/// stated as the cost.
struct ClickToAddField: View {
    let placeholder: String
    @Binding var text: String
    let disabled: Bool
    let submit: () -> Void

    @State private var editing = false
    @FocusState private var focused: Bool

    var body: some View {
        if editing {
            HStack(spacing: 6) {
                TextField(placeholder, text: $text)
                    .textFieldStyle(.roundedBorder)
                    .focused($focused)
                    .onSubmit {
                        submit()
                        editing = false
                    }
                    .onChange(of: focused) { f in
                        // Blur with nothing typed = never mind. Text typed
                        // stays (the draft survives a stray click; the field
                        // just collapses to the button until re-opened).
                        if !f && text.trimmingCharacters(in: .whitespaces).isEmpty {
                            editing = false
                        }
                    }
                Button("Add") { submit(); editing = false }
                    .disabled(disabled || text.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .onAppear { focused = true }
        } else {
            Button {
                editing = true
            } label: {
                Label(placeholder, systemImage: "plus")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            .buttonStyle(.borderless)
        }
    }
}


extension RoadmapView {
    /// The GLANCE document: campaigns with real progress bars, missions with
    /// status pills, tasks as glyph lines -- one NSTextView, everything drawn
    /// as an attribute (DecoratedDoc), so the pane that caused the launch
    /// freeze can look good without ever going back to composed rows.
    static func glanceDoc(missions: [RoadmapMission], campaigns: [RoadmapCampaign],
                          order: [Int], hiddenOpen: Int, doneCount: Int) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let body = NSFont.systemFont(ofSize: 12)
        let small = NSFont.systemFont(ofSize: 10)

        func line(_ s: String, _ f: NSFont, _ c: NSColor,
                  before: CGFloat = 0, after: CGFloat = 0) -> NSAttributedString {
            let ps = NSMutableParagraphStyle()
            ps.paragraphSpacingBefore = before
            ps.paragraphSpacing = after
            ps.headIndent = 14
            return NSAttributedString(string: s, attributes: [
                .font: f, .foregroundColor: c, .paragraphStyle: ps,
            ])
        }

        // THE PULSE LINE, first (owner: the companion "looks like the ugly
        // version"). The full pane leads with in-flight / queued / at-risk /
        // shipped because that is what a PM reads before any mission title, and
        // the companion is the surface actually mounted beside chat all day --
        // so it needed the same answer, not a stripped one.
        //
        // Costs nothing to add here: this is a DOCUMENT, pills are drawn
        // attributes, and the whole line is one paragraph. The glance was made
        // minimal because mounting the full RoadmapView beside chat caused the
        // launch wedge -- the fix was removing hundreds of VIEWS, not removing
        // design. Decoration was never the expensive part; that is the cost
        // inversion this renderer is built on.
        let pulse = RoadmapPulse.compute(missions: missions, campaigns: campaigns)
        do {
            func stat(_ n: Int, _ label: String, _ c: NSColor) {
                out.append(line("\(n) ", .systemFont(ofSize: 13, weight: .semibold), c))
                out.append(line(label + "   ", small, .tertiaryLabelColor))
            }
            stat(pulse.inFlight, "in flight",
                 pulse.wipOver ? .systemOrange : .labelColor)
            stat(pulse.queued, "queued", .labelColor)
            stat(pulse.atRisk, "at risk", pulse.atRisk > 0 ? .systemRed : .labelColor)
            stat(pulse.shipped, "shipped", .labelColor)
            out.append(NSAttributedString(string: "\n"))
            if pulse.shipped + pulse.openTotal > 0 {
                out.append(DocDecor.bar(CGFloat(pulse.shippedFraction), tint: .systemGreen))
                out.append(NSAttributedString(string: "\n"))
            }
            // The one sentence, only when there is something to say -- same
            // rule as the strip: a banner that sometimes says nothing gets
            // ignored when it finally does.
            if let h = pulse.headline {
                out.append(line(h, small,
                                pulse.overdue.isEmpty && !pulse.wipOver
                                    ? .secondaryLabelColor : .systemOrange,
                                after: 10))
                out.append(NSAttributedString(string: "\n"))
            } else {
                out.append(line("", small, .secondaryLabelColor, after: 8))
                out.append(NSAttributedString(string: "\n"))
            }
        }

        // MILESTONES -- the goals missions roll up to, each with its progress.
        // ALL of them: a silent prefix(3) here made six of nine campaigns
        // "disappear" (owner, 2026-09-17, more than once) with no data lost.
        // Nine short cards is the short-and-shallow case the document rule
        // allows; a cap must always show a "+N more", never hide.
        for m in campaigns {
            let msStart = out.length
            let done = m.missions_done ?? 0, total = max(1, m.missions_total ?? 0)
            let tint = statusNSColor(m.status ?? "")
            out.append(DocDecor.pill((m.status ?? "now").uppercased(), fill: tint,
                                     textColor: .white))
            out.append(line("  " + String(m.title.prefix(60)), .systemFont(ofSize: 12, weight: .semibold),
                            .labelColor))
            out.append(NSAttributedString(string: "\n"))
            out.append(DocDecor.bar(CGFloat(done) / CGFloat(total), tint: tint))
            out.append(line("  \(done)/\(m.missions_total ?? 0)", small, .tertiaryLabelColor, after: 10))
            out.append(NSAttributedString(string: "\n"))
            DocDecor.applyCard(out,
                               CardDecoration(
                                  fill: NSColor.adaptive(.textBackgroundColor, alpha: 0.35),
                                  stroke: NSColor.adaptive(.separatorColor, alpha: 0.45)),
                               range: NSRange(location: msStart, length: out.length - msStart))
            out.append(NSAttributedString(string: "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 7),
            ]))
        }

        if !campaigns.isEmpty && !order.isEmpty {
            out.append(line("PHASES", .systemFont(ofSize: 9, weight: .semibold),
                            .tertiaryLabelColor, before: 6, after: 5))
            out.append(NSAttributedString(string: "\n"))
        }

        // PHASES. Every glyph here is a CONTROL: the pill cycles the status,
        // the number opens the editor, a task glyph cycles that task. The
        // glance stopped being read-only without mounting a single view --
        // link runs are attributes, so functionality is as free as decoration.
        for idx in order {
            guard idx < missions.count else { continue }
            let mission = missions[idx]
            let st = mission.status ?? "later"
            // Where this mission's line starts, so the paragraph style can be
            // applied across the WHOLE line below.
            let lineStart = out.length
            let pillRun = NSMutableAttributedString(
                attributedString: DocDecor.pill(st.uppercased(), fill: statusNSColor(st),
                                                textColor: st == "later" ? .labelColor : .white))
            pillRun.addAttribute(.link, value: glanceLink("status", idx),
                                 range: NSRange(location: 0, length: pillRun.length))
            out.append(pillRun)
            let num = NSMutableAttributedString(string: "  #\(idx + 1)", attributes: [
                .font: NSFont.systemFont(ofSize: 11, weight: .medium),
                .foregroundColor: NSColor.controlAccentColor,
                .link: URL(string: "commandem://mission/\(idx)")!,
            ])
            out.append(num)
            // ONE LINE, with a HANGING INDENT for the rare title that still
            // wraps. Before this a long title wrapped back to column zero,
            // under the status pill, so a three-line title looked like three
            // unrelated rows and the list read as a wall (the owner's
            // screenshot: "#142 Field wedge 13 ... not the transcript -- The
            // owner" spilling across the pill column). The glance is a
            // GLANCE: 96 chars is what a scannable row affords, and the full
            // title is one tap away in the editor.
            out.append(NSAttributedString(
                string: "  " + String(mission.title.prefix(96))
                    + (mission.title.count > 96 ? "\u{2026}" : ""),
                attributes: [.font: body, .foregroundColor: NSColor.labelColor]))
            // The step and its evidence as words (see missionStatusRunNS).
            out.append(Self.missionStatusRunNS(mission.step, size: 10))
            out.append(NSAttributedString(string: "\n"))
            // The paragraph style must cover the WHOLE line, not just the
            // title run: TextKit takes a paragraph's style from its FIRST
            // character, which here is the status pill. Setting headIndent on
            // the title alone did nothing, and a long title kept wrapping back
            // to column zero under the pill -- which is exactly what the
            // owner's screenshot showed and what a short-title fixture could
            // never reproduce.
            let titlePara = NSMutableParagraphStyle()
            titlePara.headIndent = 62          // clears pill + number
            titlePara.paragraphSpacing = 5
            titlePara.firstLineHeadIndent = 4
            out.addAttribute(.paragraphStyle, value: titlePara,
                             range: NSRange(location: lineStart, length: out.length - lineStart))
            for (ti, t) in (mission.tasks ?? []).prefix(4).enumerated() {
                let g = taskStateGlyph(t.effectiveState)
                let color = g.color == .secondary ? NSColor.secondaryLabelColor : NSColor(g.color)
                // The GLYPH is the tap target, not the title: a checkbox-sized
                // target is right for something that writes commandem.toml, and
                // it mirrors the real checkbox in the editor.
                let taskStart = out.length
                let box = NSMutableAttributedString(
                    attributedString: line("      " + docTaskGlyph(t.effectiveState), small, color))
                box.addAttribute(.link, value: glanceLink("task", idx, ti),
                                 range: NSRange(location: 0, length: box.length))
                out.append(box)
                // The task's address, right after the checkbox. Tertiary and
                // tabular so a column of them lines up and none of them
                // compete with the task text.
                out.append(NSAttributedString(
                    string: " " + Self.taskNumber(mission: idx, task: ti),
                    attributes: [.font: NSFont.monospacedDigitSystemFont(
                                    ofSize: small.pointSize - 1, weight: .regular),
                                 .foregroundColor: NSColor.tertiaryLabelColor]))
                // The TITLE stays neutral; only the GLYPH carries status
                // colour. Colouring every task sentence turned the list into
                // bands of green and orange text with no hierarchy -- the
                // status is a one-glyph fact, not a reason to repaint a
                // sentence. Done titles dim and strike; the rest read as body.
                let taskPara = NSMutableParagraphStyle()
                taskPara.headIndent = 74
                taskPara.paragraphSpacing = 2
                taskPara.lineBreakMode = .byTruncatingTail
                var attrs: [NSAttributedString.Key: Any] = [
                    .font: small, .paragraphStyle: taskPara,
                    .foregroundColor: t.effectiveState == "done"
                        ? NSColor.tertiaryLabelColor : NSColor.secondaryLabelColor,
                ]
                if t.effectiveState == "done" {
                    attrs[.strikethroughStyle] = NSUnderlineStyle.single.rawValue
                }
                out.append(NSAttributedString(
                    string: " " + String(t.title.prefix(72))
                        + (t.title.count > 72 ? "\u{2026}" : ""),
                    attributes: attrs))
                out.append(NSAttributedString(string: "\n"))
                out.addAttribute(.paragraphStyle, value: taskPara,
                                 range: NSRange(location: taskStart,
                                                length: out.length - taskStart))
            }
            // CARD the whole mission -- title plus its tasks -- with a status
            // stripe down the leading edge. This is the difference the owner
            // named between "modern" and "amateurish": cards and hierarchy,
            // not more views. It is drawn in drawBackground over the damaged
            // range, so it costs nothing to lay out; the chat transcript's
            // message bubbles are the same mechanism.
            DocDecor.applyCard(out,
                               CardDecoration(
                                  fill: NSColor.adaptive(.textBackgroundColor, alpha: 0.45),
                                  stroke: NSColor.adaptive(.separatorColor, alpha: 0.5),
                                  edge: statusNSColor(st)),
                               range: NSRange(location: lineStart, length: out.length - lineStart))
            // A blank line OUTSIDE the card range, so consecutive cards are
            // separated instead of fusing into one ruled column. Paragraph
            // spacing cannot do this: the trailing space lands inside the last
            // line fragment, so it grows the card rather than the gap.
            out.append(NSAttributedString(string: "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 7),
            ]))
        }

        if hiddenOpen > 0 || doneCount > 0 {
            var parts: [String] = []
            if hiddenOpen > 0 { parts.append("+\(hiddenOpen) more open") }
            if doneCount > 0 { parts.append("\u{2713} \(doneCount) done") }
            out.append(line(parts.joined(separator: "   \u{00B7}   "), small,
                            .tertiaryLabelColor, before: 8))
            out.append(NSAttributedString(string: "\n"))
        }
        return out
    }

    /// The EDITOR document: every open mission with a status pill, its note, its
    /// tasks, and a per-item action vocabulary -- one NSTextView for a list
    /// that runs to 190 entries.
    ///
    /// This is the surface whose MOUNT was the confirmed cause of the launch
    /// freeze, so it can never go back to composed rows. Pills and actions are
    /// attributes, so the editor gets richer WITHOUT getting heavier: the
    /// inversion the chat renderer proved and the glance inherited.
    static func editorDoc(missions: [RoadmapMission], order: [Int], selected: Int?,
                          style: EditorDocStyle = .init(),
                          localCommentCounts: [String: Int] = [:]) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let body = NSFont.systemFont(ofSize: style.bodySize)
        let small = NSFont.systemFont(ofSize: style.bodySize - 2)

        func run(_ s: String, _ f: NSFont, _ c: NSColor, indent: CGFloat = 0,
                 before: CGFloat = 0, after: CGFloat = 0, link: URL? = nil) -> NSAttributedString {
            let ps = NSMutableParagraphStyle()
            ps.paragraphSpacingBefore = before
            ps.paragraphSpacing = after
            ps.headIndent = indent
            ps.firstLineHeadIndent = indent
            var attrs: [NSAttributedString.Key: Any] = [
                .font: f, .foregroundColor: c, .paragraphStyle: ps,
            ]
            if let link { attrs[.link] = link }
            if s.contains(ConversationLanguage.workInChat) { attrs[.toolTip] = MissionChatDraft.note }
            return NSAttributedString(string: s, attributes: attrs)
        }

        for idx in order {
            guard idx < missions.count else { continue }
            let mission = missions[idx]
            let st = mission.status ?? "later"
            let isSel = idx == selected
            let cardStart = out.length
            let pinnedFlag = mission.pinned ?? false

            // Pin indicator (docs/design-roadmap-pin-sort.md; revised TWICE
            // per coordinator review, 2026-10-22). Round 1: a colored emoji
            // on EVERY row read as loud and ran into the status pill with no
            // gap -- tried an NSTextAttachment-embedded SF Symbol instead.
            // Round 2: that attachment CONVICTED of a real AppKit layout bug
            // (see DecoratedDoc.swift's removed `symbolRun`, where the full
            // evidence lives) -- it caused this document's measured height
            // to intermittently collapse to ~0 when another attachment-
            // bearing document (the Campaign card's own pin mark) laid out
            // nearby, and the per-width height cache then PERSISTED that
            // wrong answer, so the following "Done" section was drawn on
            // top of these Missions. Fixed by returning to this file's own
            // established, measured-safe pattern (TrustGlyph.character: a
            // plain Unicode stand-in, never an attachment, for a document-
            // rendered glyph) -- a star reads as "pinned/kept at the top"
            // exactly as reliably as a pushpin would, without the risk.
            // Shown ONLY when pinned, own leading slot with a trailing space
            // before the pill so it never touches it, clickable for a quick
            // unpin. `order` already has pinned missions floated to the top
            // (RoadmapSortMenu, applied before this function ever sees the
            // list); this glyph only shows/toggles state, never reorders.
            // An UNPINNED mission still gets Pin via the card's right-click
            // menu (below).
            if pinnedFlag {
                // TWO trailing spaces, not one: DocDecor's pill decoration
                // draws 5pt to the LEFT of its own text range ("HUG THE
                // TEXT", DecoratedLayoutManager's own comment), so a single
                // space left the star's point and the pill's rounded edge
                // almost touching at normal zoom (coordinator review,
                // 2026-10-22 round 2) -- a real, if narrow, gap is not the
                // same as a wide one once that -5pt bleed is accounted for.
                out.append(run("\u{2605}  ", small, .controlAccentColor, link: glanceLink("pin", idx)))
            }

            // Status pill -- tap cycles it.
            let pill = NSMutableAttributedString(
                attributedString: DocDecor.pill(st.uppercased(), fill: statusNSColor(st),
                                                textColor: st == "later" ? .labelColor : .white))
            pill.addAttribute(.link, value: glanceLink("status", idx),
                              range: NSRange(location: 0, length: pill.length))
            out.append(pill)

            out.append(run("   #\(idx + 1)", .systemFont(ofSize: style.bodySize - 1, weight: .medium),
                           .controlAccentColor, link: glanceLink("mission", idx)))
            // The TITLE opens the PHASE DETAIL (owner: "being able to double
            // click on a roadmap item to view a more detailed mission"). The
            // NUMBER keeps toggling the inline live row, so the existing
            // affordance is untouched and the two are distinguishable.
            // Single click, matching the campaign precedent: a link run in a
            // document is discoverable where a double-click on text is not.
            out.append(run("  " + String(mission.title.prefix(280))
                           + (mission.title.count > 280 ? "\u{2026}" : ""),
                           isSel ? .systemFont(ofSize: style.bodySize, weight: .semibold) : body,
                           .labelColor, after: 3, link: glanceLink("pdetail", idx)))
            // The DUE CHIP is information, not an action, so it reads with the
            // title. Then the Mission's state as words (step, then evidence):
            // title, tasks, status (owner, 2026-11-19: "so messy").
            if let due = mission.due, let chip = dueChip(due) {
                out.append(run("  " + chip.text, small, chip.color))
            }
            if let sync = missionSyncLabel(mission) {
                out.append(run("   " + sync, small, .tertiaryLabelColor))
            }
            out.append(Self.missionStatusRunNS(mission.step, size: style.bodySize - 2))
            // Row actions are quiet: one "\u{2026}" on every row, the full strip
            // only on the selected row (the same toggle the #N link uses). A
            // comment count shows on any row that has comments, never "0".
            if let id = mission.stableID {
                let count = localCommentCounts["mission:\(id)"] ?? 0
                if count > 0 || isSel {
                    out.append(run("  " + (count > 0 ? "Comments \(count)" : "Comment"), small,
                                   count > 0 ? .controlAccentColor : .tertiaryLabelColor,
                                   link: glanceLink("localcommentmission", idx)))
                }
            }
            if isSel {
                out.append(run("   \u{2191}", small, .tertiaryLabelColor, link: glanceLink("up", idx)))
                out.append(run("  \u{2193}", small, .tertiaryLabelColor, link: glanceLink("down", idx)))
                out.append(run("   \(ConversationLanguage.workInChat)", small, .tertiaryLabelColor,
                               link: glanceLink("chat", idx)))
                out.append(run("  Launch\u{2026}", small, .tertiaryLabelColor,
                               link: glanceLink("launch", idx)))
                out.append(run("  \(ConversationLanguage.tracker)\u{2197}", small, .tertiaryLabelColor,
                               link: glanceLink("promote", idx)))
                out.append(run("  Delete", small, .tertiaryLabelColor,
                               link: glanceLink("rmmission", idx)))
            }
            out.append(run("   \u{2026}", small, isSel ? .controlAccentColor : .tertiaryLabelColor,
                           link: glanceLink("mission", idx)))
            // ONE paragraph style over the whole title line (TextKit takes it
            // from the first character, which is the pill). The extra 5pt first-line
            // indent clears the card's rounded corner and left stripe: the capsule
            // reaches 5pt left of its text, so with the card's own 8pt indent it
            // sat 1pt inside the border and read as clipped (owner screenshot).
            let titleLine = NSMutableParagraphStyle()
            titleLine.paragraphSpacing = 3
            titleLine.firstLineHeadIndent = 5
            out.addAttribute(.paragraphStyle, value: titleLine,
                             range: NSRange(location: cardStart, length: out.length - cardStart))
            out.append(NSAttributedString(string: "\n"))

            if let note = mission.note, !note.isEmpty {
                out.append(run(String(note.prefix(style.noteCap))
                               + (note.count > style.noteCap ? "\u{2026}" : ""),
                               small, .secondaryLabelColor, indent: 20, after: 4))
                out.append(NSAttributedString(string: "\n"))
            }

            for (ti, t) in (mission.tasks ?? []).enumerated() {
                let g = taskStateGlyph(t.effectiveState)
                let color = g.color == .secondary ? NSColor.secondaryLabelColor : NSColor(g.color)
                out.append(run(docTaskGlyph(t.effectiveState), small, color,
                               indent: 20, link: glanceLink("task", idx, ti)))
                out.append(run(" " + Self.taskNumber(mission: idx, task: ti),
                               NSFont.monospacedDigitSystemFont(ofSize: small.pointSize - 1,
                                                                weight: .regular),
                               .tertiaryLabelColor, indent: 20))
                out.append(run(" " + String(t.title.prefix(160)), small, color, indent: 20, after: 2))
                if isSel {
                    out.append(run("  \u{00D7}", small, .tertiaryLabelColor, indent: 20, after: 2,
                                   link: glanceLink("rmtask", idx, ti)))
                }
                out.append(NSAttributedString(string: "\n"))
            }
            // CARD the mission, same decoration the glance uses, so the two
            // roadmap surfaces stop being two visual languages over the same
            // data -- which was the owner's original complaint about this pane
            // and became sharper once the glance got cards first. A SELECTED
            // mission reads as raised rather than as a different kind of object.
            DocDecor.applyCard(out,
                               CardDecoration(
                                  fill: NSColor.adaptive(.textBackgroundColor, alpha: isSel ? 0.75 : 0.45),
                                  stroke: isSel
                                      ? NSColor.controlAccentColor.withAlphaComponent(0.55)
                                      : NSColor.adaptive(.separatorColor, alpha: 0.5),
                                  edge: statusNSColor(st)),
                               range: NSRange(location: cardStart, length: out.length - cardStart))
            // Right-click Pin/Unpin (docs/design-roadmap-pin-sort.md):
            // tags the WHOLE card so the menu is reachable anywhere in the
            // row, not just over the pin glyph itself -- the discovery path
            // for an unpinned mission, which shows no glyph at all.
            out.addAttribute(DocDecor.itemIndexAttr, value: idx,
                             range: NSRange(location: cardStart, length: out.length - cardStart))
            // The gap lives OUTSIDE the card range: paragraph spacing lands
            // inside the last line fragment and would grow the card instead.
            out.append(NSAttributedString(string: "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 7),
            ]))
        }
        return out
    }

    struct EditorDocStyle {
        var bodySize: CGFloat = 13
        var noteCap: Int = 400
    }

    /// The glance's link vocabulary. Distinct hosts, so a future action cannot
    /// be silently swallowed by an existing branch (the DiffDoc/TranscriptDoc
    /// precedent: per-item actions ride link runs, which cost no layout).
    static func glanceLink(_ action: String, _ a: Int, _ b: Int = -1) -> URL {
        URL(string: b < 0 ? "commandem://\(action)/\(a)" : "commandem://\(action)/\(a)/\(b)")!
    }

    /// A mission's due date as a short chip plus its urgency colour.
    ///
    /// The CLI has always accepted `roadmap --set N --due`; the app never
    /// showed it, so a dated mission looked identical to an undated one and the
    /// at-risk count could read zero while work was overdue. Colour follows
    /// the same three bands the board uses: overdue, due soon, and neither.
    static func dueChip(_ due: String, today: Date = Date()) -> (text: String, color: NSColor)? {
        guard !due.isEmpty, let d = RoadmapPulse.isoDay(due) else { return nil }
        let cal = Calendar.current
        let days = cal.dateComponents([.day], from: cal.startOfDay(for: today),
                                      to: cal.startOfDay(for: d)).day ?? 0
        let parts = due.split(separator: "-")
        let names = ["Jan", "Feb", "Mar", "Apr", "May", "Jun",
                     "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]
        var label = due
        if parts.count == 3, let m = Int(parts[1]), let dd = Int(parts[2]),
           (1...12).contains(m) {
            label = "\(names[m - 1]) \(dd)"
        }
        if days < 0 { return ("\u{26A0} " + label, .systemRed) }
        if days <= 3 { return (label, .systemOrange) }
        return (label, .tertiaryLabelColor)
    }

    /// Every mission aligned to a campaign, grouped by status. Pure so the
    /// association + grouping contract is testable without a view
    /// (CampaignDetailTests). Missions link to a campaign by TITLE
    /// (RoadmapMission.campaign), which is the registry's own model.
    static func campaignMissions(_ m: RoadmapCampaign, _ missions: [RoadmapMission])
        -> (now: [Int], next: [Int], other: [Int], done: [Int]) {
        var now: [Int] = [], nxt: [Int] = [], other: [Int] = [], done: [Int] = []
        for (i, p) in missions.enumerated() where (p.campaign ?? "") == m.title {
            switch p.status {
            case "now":  now.append(i)
            case "next": nxt.append(i)
            case "done": done.append(i)
            default:     other.append(i)
            }
        }
        return (now, nxt, other, done)
    }

    /// The evidence line under a done task: grade label, then the ref in monospace.
    static func taskEvidenceLine(_ ev: TaskDoneEvidence) -> NSAttributedString {
        let ps = NSMutableParagraphStyle()
        ps.headIndent = 30
        ps.firstLineHeadIndent = 30
        let tone: NSColor = ev.grade == .unrecorded ? .tertiaryLabelColor : .secondaryLabelColor
        let out = NSMutableAttributedString(string: ev.grade.label, attributes: [
            .font: NSFont.systemFont(ofSize: 10, weight: .medium),
            .foregroundColor: tone, .paragraphStyle: ps])
        if let ref = ev.ref {
            out.append(NSAttributedString(string: "  " + ref, attributes: [
                .font: NSFont.monospacedSystemFont(ofSize: 10, weight: .regular),
                .foregroundColor: NSColor.tertiaryLabelColor, .paragraphStyle: ps]))
        }
        return out
    }

    /// The PHASE DETAIL document (owner: "being able to double click on a
    /// roadmap item to view a more detailed mission"). The list view truncates
    /// hard -- a 280-char title slice, a clipped note, a task COUNT, a comment
    /// COUNT -- because it has to stay scannable at 190 missions. This is where
    /// the untruncated content lives: the full title and note, every task with
    /// its real state, and the whole comment thread.
    ///
    /// A document, not composed rows, for the same reason as everything else on
    /// this surface: a mission can carry dozens of tasks and comments.
    static func missionDetailDoc(_ p: RoadmapMission, index: Int,
                               campaigns: [RoadmapCampaign],
                               highlightTask: Int? = nil) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let small = NSFont.systemFont(ofSize: 10)
        let body = NSFont.systemFont(ofSize: 12)

        func line(_ s: String, _ f: NSFont, _ c: NSColor,
                  before: CGFloat = 0, after: CGFloat = 0, indent: CGFloat = 0,
                  link: URL? = nil) -> NSAttributedString {
            let ps = NSMutableParagraphStyle()
            ps.paragraphSpacingBefore = before
            ps.paragraphSpacing = after
            ps.headIndent = indent
            ps.firstLineHeadIndent = indent
            var attrs: [NSAttributedString.Key: Any] = [
                .font: f, .foregroundColor: c, .paragraphStyle: ps,
            ]
            if let link { attrs[.link] = link }
            return NSAttributedString(string: s, attributes: attrs)
        }

        let st = p.status ?? "later"
        out.append(DocDecor.pill(st.uppercased(), fill: statusNSColor(st),
                                 textColor: st == "later" ? .labelColor : .white))
        // The pill's rounded background is drawn wider than its text, over
        // the following spaces, so a plain two-space gap read as "NOW#1"
        // (VM snapshot 21h2, 2026-12-10). An em space clears the padding.
        out.append(line("\u{2003} #\(index + 1)", .systemFont(ofSize: 11, weight: .bold), .controlAccentColor))
        out.append(NSAttributedString(string: "\n"))
        // FULL title -- the list slices at 280 chars, which is exactly what a
        // detail view exists to undo.
        out.append(line(p.title, .systemFont(ofSize: 14, weight: .semibold), .labelColor,
                        before: 6, after: 6))
        out.append(NSAttributedString(string: "\n"))

        var meta: [String] = []
        if let d = p.due, !d.isEmpty { meta.append("due \(d)") }
        if let m = p.campaign, !m.isEmpty {
            let n = campaigns.firstIndex(where: { $0.title == m }).map { "C\($0 + 1) " } ?? ""
            meta.append("supports \(n)\(m)")
        }
        if !meta.isEmpty {
            out.append(line(meta.joined(separator: "   \u{00B7}   "), small, .tertiaryLabelColor, after: 8))
            out.append(NSAttributedString(string: "\n"))
        }

        if let note = p.note, !note.isEmpty {
            out.append(line("NOTE", .systemFont(ofSize: 9, weight: .semibold),
                            .tertiaryLabelColor, before: 8, after: 4))
            out.append(NSAttributedString(string: "\n"))
            out.append(line(note, body, .labelColor, after: 6, indent: 8))
            out.append(NSAttributedString(string: "\n"))
        }

        let tasks = p.tasks ?? []
        if !tasks.isEmpty {
            let done = tasks.filter { $0.effectiveState == "done" }.count
            out.append(line("TASKS  (\(done)/\(tasks.count))",
                            .systemFont(ofSize: 9, weight: .semibold),
                            .tertiaryLabelColor, before: 12, after: 4))
            out.append(NSAttributedString(string: "\n"))
            for (ti, t) in tasks.enumerated() {
                let stt = t.effectiveState
                let glyph = docTaskGlyph(stt)
                let color: NSColor = stt == "done" ? .systemGreen
                    : stt == "ask" ? .systemOrange
                    : stt == "skip" ? .tertiaryLabelColor : .secondaryLabelColor
                // Clickable (owner, 2026-10-06: "why can't I toggle a task after
                // opening a Mission" -- this document had no link attribute on
                // its task rows at all, unlike the glance/editor docs' tasks,
                // which already use this exact glanceLink("task", idx, ti)
                // scheme; MissionDetailSheet's onLink parses it).
                let taskLine = NSMutableAttributedString(attributedString: line("\(glyph)  " + t.title, body, color, indent: 8,
                                link: RoadmapView.glanceLink("task", index, ti)))
                if ti == highlightTask {
                    // The task a chat link named: tinted, and the document scrolls to it.
                    let all = NSRange(location: 0, length: taskLine.length)
                    taskLine.addAttribute(.backgroundColor, value: NSColor.systemYellow.withAlphaComponent(0.22), range: all)
                    taskLine.addAttribute(DocDecor.revealAttr, value: true, range: all)
                }
                out.append(taskLine)
                out.append(NSAttributedString(string: "\n"))
                // How "done" is known: grade label plus a receipt or commit, in
                // the same document (no extra rows, no reads).
                if let ev = TaskDoneEvidence.evidence(for: t) {
                    out.append(taskEvidenceLine(ev))
                    out.append(NSAttributedString(string: "\n"))
                }
            }
        }

        let comments = p.comments ?? []
        if !comments.isEmpty {
            out.append(line("ROADMAP HISTORY  (\(comments.count))",
                            .systemFont(ofSize: 9, weight: .semibold),
                            .tertiaryLabelColor, before: 12, after: 4))
            out.append(NSAttributedString(string: "\n"))
            for c in comments {
                if let at = c.at, !at.isEmpty {
                    out.append(line(at, small, .tertiaryLabelColor, before: 6, indent: 8))
                    out.append(NSAttributedString(string: "\n"))
                }
                out.append(line(c.text, body, .labelColor, indent: 8))
                out.append(NSAttributedString(string: "\n"))
            }
        }

        if let path = p.design_resolved, !path.isEmpty {
            out.append(line("Design\n", .systemFont(ofSize: 12, weight: .semibold), .labelColor, before: 12))
            out.append(DocDecor.pill(RoadmapDesignDocument.statusLabel(p),
                                      fill: p.design_status == "approved" ? .systemGreen : .systemOrange,
                                      textColor: .white))
            out.append(NSAttributedString(string: "\n"))
            // The design is markdown; render it the way the transcript
            // document renders an assistant body (headings, code, lists,
            // tables), not as raw # and backticks. Same document, same caps.
            TranscriptDoc.appendMarkdown(RoadmapDesignDocument.body(p), into: out,
                                         style: TranscriptDoc.Style(bodySize: 12, designName: "default"))
            if RoadmapDesignDocument.isTruncated(p) {
                out.append(line("Preview limited to 48 KB. Open in editor for the full design.\n", small, .secondaryLabelColor))
            }
        }

        if (p.note ?? "").isEmpty && tasks.isEmpty && comments.isEmpty {
            out.append(line("No note, tasks or comments on this mission yet.",
                            body, .tertiaryLabelColor, before: 10))
            out.append(NSAttributedString(string: "\n"))
        }
        return out
    }

    /// The MILESTONE DETAIL document (owner: "if i double click on a campaign
    /// ... view all of the missions associated with it, completed missions
    /// associated with it, and a lot more detail"). A document, not composed
    /// rows -- a campaign can carry dozens of missions, which is exactly the
    /// scrolled-region case the doctrine binds.
    static func campaignDetailDoc(_ m: RoadmapCampaign, index: Int,
                                   missions: [RoadmapMission]) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let small = NSFont.systemFont(ofSize: 10)
        let body = NSFont.systemFont(ofSize: 12)

        func line(_ s: String, _ f: NSFont, _ c: NSColor,
                  before: CGFloat = 0, after: CGFloat = 0, indent: CGFloat = 0) -> NSAttributedString {
            let ps = NSMutableParagraphStyle()
            ps.paragraphSpacingBefore = before
            ps.paragraphSpacing = after
            ps.headIndent = indent
            ps.firstLineHeadIndent = indent
            return NSAttributedString(string: s, attributes: [
                .font: f, .foregroundColor: c, .paragraphStyle: ps,
            ])
        }

        let tint = statusNSColor(m.status ?? "")
        let g = campaignMissions(m, missions)
        let total = g.now.count + g.next.count + g.other.count + g.done.count

        // Header: status pill + title.
        out.append(DocDecor.pill((m.status ?? "next").uppercased(), fill: tint, textColor: .white))
        out.append(line("  C\(index + 1)  " + m.title,
                        .systemFont(ofSize: 14, weight: .semibold), .labelColor))
        out.append(NSAttributedString(string: "\n"))

        if let why = m.why, !why.isEmpty {
            // Most Campaign "why" text follows CLAUDE.md's causal-design shape
            // (Trigger/Evidence/Mechanism/Change/Effect/Confidence) and reads as
            // one giant unscannable paragraph when rendered flat. Splitting on
            // those labels turns it into a mini list; plain short text (no
            // labels found) renders exactly as before.
            for (label, part) in Self.causalSections(why) {
                if let label {
                    out.append(line(label, .systemFont(ofSize: 10, weight: .semibold),
                                    .secondaryLabelColor, before: 6))
                    out.append(NSAttributedString(string: "\n"))
                    out.append(line(part, body, .secondaryLabelColor, indent: 8))
                } else {
                    out.append(line(part, body, .secondaryLabelColor, before: 4, after: 4))
                }
                out.append(NSAttributedString(string: "\n"))
            }
        }
        if let due = m.due, !due.isEmpty {
            out.append(line("Due \(due)", small, .tertiaryLabelColor))
            out.append(NSAttributedString(string: "\n"))
        }

        // Progress from the ACTUAL aligned missions, not the stored counters --
        // the stored missions_done/total can drift; the mission list cannot.
        let doneN = g.done.count
        out.append(DocDecor.bar(total > 0 ? CGFloat(doneN) / CGFloat(total) : 0, tint: tint))
        out.append(line("  \(doneN)/\(total) missions complete", small, .secondaryLabelColor, before: 6))
        out.append(NSAttributedString(string: "\n"))

        // The campaign's own comment thread, above its missions: it is commentary
        // on the GOAL, not on any one mission under it.
        if let cs = m.comments, !cs.isEmpty {
            out.append(line("ROADMAP HISTORY  (\(cs.count))",
                            .systemFont(ofSize: 9, weight: .semibold),
                            .tertiaryLabelColor, before: 12, after: 4))
            out.append(NSAttributedString(string: "\n"))
            for c in cs {
                if let at = c.at, !at.isEmpty {
                    out.append(line(at, small, .tertiaryLabelColor, before: 6, indent: 8))
                    out.append(NSAttributedString(string: "\n"))
                }
                // Roadmap comments are often causal-design writeups (Trigger/
                // Evidence/Mechanism/Change/Effect/Confidence, per CLAUDE.md) --
                // one giant paragraph is hard to scan. Render each labeled
                // section as its own line; plain comments (no labels) render
                // exactly as before.
                for (label, part) in Self.causalSections(c.text) {
                    if let label {
                        out.append(line(label, .systemFont(ofSize: 10, weight: .semibold),
                                        .secondaryLabelColor, before: 4, indent: 8))
                        out.append(NSAttributedString(string: "\n"))
                        out.append(line(part, body, .labelColor, indent: 16))
                    } else {
                        out.append(line(part, body, .labelColor, indent: 8))
                    }
                    out.append(NSAttributedString(string: "\n"))
                }
            }
        }
        // NB the thread is emitted ABOVE this early return on purpose: a
        // campaign can have comments and no missions yet (a goal recorded before
        // any work is aligned to it), and returning first dropped the thread
        // entirely -- caught by testCampaignCommentThreadRendersInFull.
        if total == 0 {
            out.append(line("No missions are aligned to this campaign yet. Use a mission's campaign chip to align one.",
                            body, .tertiaryLabelColor, before: 10))
            out.append(NSAttributedString(string: "\n"))
            return out
        }

        func section(_ label: String, _ idxs: [Int], _ color: NSColor) {
            guard !idxs.isEmpty else { return }
            out.append(line("\(label)  (\(idxs.count))",
                            .systemFont(ofSize: 9, weight: .semibold),
                            .tertiaryLabelColor, before: 12, after: 4))
            out.append(NSAttributedString(string: "\n"))
            for i in idxs {
                let p = missions[i]
                let start = out.length
                out.append(line("#\(i + 1)  " + String(p.title.prefix(70)),
                                body, .labelColor, indent: 8))
                // Task + comment detail, the "a lot more detail" the owner asked for.
                var bits: [String] = []
                if let ts = p.tasks, !ts.isEmpty {
                    let dn = ts.filter { $0.state == "done" }.count
                    bits.append("\(dn)/\(ts.count) tasks")
                }
                if let cs = p.comments, !cs.isEmpty { bits.append("\(cs.count) comment\(cs.count == 1 ? "" : "s")") }
                if let d = p.due, !d.isEmpty { bits.append("due \(d)") }
                if !bits.isEmpty {
                    out.append(NSAttributedString(string: "\n"))
                    out.append(line(bits.joined(separator: "  \u{00B7}  "), small,
                                    .tertiaryLabelColor, indent: 8))
                }
                out.append(NSAttributedString(string: "\n"))
                // Whole entry is a link to that mission, so the detail navigates.
                out.addAttribute(.link, value: URL(string: "commandem://mission/\(i)")!,
                                 range: NSRange(location: start, length: out.length - start))
                DocDecor.applyCard(out,
                                   CardDecoration(
                                      fill: NSColor.adaptive(.textBackgroundColor, alpha: 0.35),
                                      stroke: NSColor.adaptive(.separatorColor, alpha: 0.4),
                                      edge: color),
                                   range: NSRange(location: start, length: out.length - start))
                out.append(NSAttributedString(string: "\n", attributes: [
                    .font: NSFont.systemFont(ofSize: 7),
                ]))
            }
        }
        section("IN PROGRESS", g.now, statusNSColor("now"))
        section("NEXT", g.next, statusNSColor("next"))
        section("LATER", g.other, statusNSColor(""))
        section("COMPLETED", g.done, statusNSColor("done"))
        return out
    }

    /// Splits a causal-design write-up ("Trigger: ... Evidence: ...
    /// Mechanism: ... Change: ... Effect: ... Confidence: ...", the shape
    /// CLAUDE.md's causal-design directive asks every roadmap comment/why to
    /// follow) into (label, body) pairs, so a document can render each
    /// section as its own paragraph instead of one giant undifferentiated
    /// block of prose. Text with no recognized labels comes back as a single
    /// unlabeled part -- a short plain comment renders exactly as before.
    static func causalSections(_ text: String) -> [(label: String?, body: String)] {
        let labels = "Trigger|Evidence|Mechanism|Change|Fix|Effect|Confidence|Why"
        guard let re = try? NSRegularExpression(
            pattern: "(?<=^|\\s)(\(labels))(?: \\([^)]*\\))?:\\s"
        ) else { return [(nil, text)] }
        let ns = text as NSString
        let matches = re.matches(in: text, range: NSRange(location: 0, length: ns.length))
        guard !matches.isEmpty else { return [(nil, text)] }
        var result: [(String?, String)] = []
        if matches[0].range.location > 0 {
            let lead = ns.substring(to: matches[0].range.location)
                .trimmingCharacters(in: .whitespacesAndNewlines)
            if !lead.isEmpty { result.append((nil, lead)) }
        }
        for (idx, m) in matches.enumerated() {
            let label = ns.substring(with: m.range(at: 1))
            let bodyStart = m.range.location + m.range.length
            let bodyEnd = idx + 1 < matches.count ? matches[idx + 1].range.location : ns.length
            let part = ns.substring(with: NSRange(location: bodyStart, length: bodyEnd - bodyStart))
                .trimmingCharacters(in: .whitespacesAndNewlines)
            result.append((label, part))
        }
        return result
    }

    // Mission m-fed79cd3: routes through the ONE shared MissionStatusPalette
    // (AppTheme.swift) instead of its own now/next/done mapping -- this was
    // one of the five ad hoc, mutually inconsistent per-view mappings the
    // design doc's audit found. The "later"/unrecognized fallback keeps its
    // own faded alpha (a document-rendering nuance MissionStatusPalette's
    // plain Color doesn't carry) rather than delegating that one case.
    static func statusNSColor(_ s: String) -> NSColor {
        switch s {
        case "done", "now", "next": return NSColor(MissionStatusPalette.color(s))
        default: return NSColor.adaptive(.secondaryLabelColor, alpha: 0.35)
        }
    }
}

/// The roadmap COMPANION as a GLANCE, not the full editor.
///
/// WHY THIS EXISTS -- causal, not correlative (2026-08-19, 10:55Z): deferring
/// the companion mount by 4s moved the launch wedge by exactly that much
/// (`lastReassign=second[companion] 7.7s ago (mid-wedge)` on a launch whose
/// mount landed at +4.7s) -- the pre-registered falsifiable prediction from
/// build 1220 confirmed. MOUNTING the full RoadmapView beside every chat --
/// building + laying out its LazyVStack scaffold, campaign rows, and
/// interactive machinery -- is what wedges main for 5.5s, probabilistically
/// with load (a 3.8h-clean run mounted the same view without wedging once).
/// Scroll conversions, selection removal, and click-to-add each removed a
/// real mechanism and the MOUNT still wedged, because the mount pays for the
/// whole tree regardless.
///
/// So the companion stops mounting that tree. A glance beside the chat needs
/// glance content: the next action and the open missions, as DOCUMENTS -- a
/// header row, one capped Text, one document Text, a done-count line. No
/// LazyVStack, no ForEach, no campaigns section, no TextFields, no
/// interactive rows. Everything deeper is one click away: any mission link (or
/// the expand button) opens the FULL RoadmapView in the primary pane's
/// Roadmap tab -- which also auto-hides this companion (the existing
/// tab != .roadmap guard), so glance -> editor is a single motion, and the
/// heavy tree mounts only on an explicit user action, never at launch.
struct RoadmapGlanceView: View {
    @Environment(\.renderContext) private var renderContext
    let project: String
    let model: CommandemModel
    let onClose: () -> Void
    /// Opens the full roadmap editor (the primary pane's Roadmap tab).
    let onOpenFull: () -> Void
    /// Hermetic snapshot seam, mirroring RoadmapView's.
    var preview: RoadmapPreview? = nil
    var newsConfiguration: ProjectNewsViewConfiguration? = nil
    // Explicit attached-window fixture policy; production keeps orderedWindow.
    var dashboardVisibilityPolicy: ProjectNewsVisibilityPolicy = .orderedWindow
    /// Hermetic layout persistence injection; live callers use the shared store.
    var sectionsStore: ResizableSectionsStore? = nil
    /// A fixed, non-resizable height for the glance's compact news strip
    /// (Mission: m-6719091c, Phase B) -- about the old split's small-pane
    /// `defaultFraction: 0.5` result for a typical companion width, well
    /// above `ProjectNewsAllocation.expandedFloor` so `ProjectNewsCard`
    /// renders the real scrollable document, not the one-line summary.
    static let compactNewsHeight: CGFloat = 160

    @State private var missions: [RoadmapMission] = []
    @State private var campaigns: [RoadmapCampaign] = []
    @State private var nextAction = ""
    @State private var loading = true
    @State private var loadError: String?
    @State private var loadedProject: String?
    @State private var loadFence = RoadmapLoadFence()
    /// Same maintained index as the full pane: bumped where data is ASSIGNED,
    /// so the document memo is keyed in O(1) rather than by re-hashing every
    /// mission on every render.
    @State private var dataGen = 0
    /// mtime of the manifest we last reloaded for (the live-update watch).
    @State private var manifestStamp: Date?

    @State private var newMission = ""
    @State private var adding = false

    /// Add a mission from the glance. Lands as `next` -- a thought captured
    /// beside the chat is queued work, not current work, and promoting it is
    /// one tap on its pill.
    private func addMission() async {
        let t = newMission.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { return }
        adding = true
        _ = await CommandemExec.capture(commandemPath: model.commandemPath,
                                        ["roadmap", project, "--add", t, "--status", "next"])
        newMission = ""
        adding = false
        await refresh()
    }

    /// Cycle one task's state. The SAME CLI verb the editor uses, so the two
    /// surfaces cannot drift on what a click means.
    private func cycleTask(_ idx: Int, _ t: Int) async {
        _ = await CommandemExec.capture(
            commandemPath: model.commandemPath,
            ["roadmap", project, "--set", "\(idx + 1)", "--cycle-task", "\(t + 1)"])
        await refresh()
    }

    /// Cycle a mission now -> next -> later -> done -> now. The editor offers a
    /// picker; a glance wants one tap, and this order is how work moves.
    @State private var checkingDone = false

    private func cycleStatus(_ idx: Int) async {
        guard idx < missions.count, !checkingDone else { return }
        checkingDone = true
        defer { checkingDone = false }
        let order = ["now", "next", "later", "done"]
        let cur = missions[idx].status ?? "later"
        let nextStatus = order[((order.firstIndex(of: cur) ?? 2) + 1) % order.count]
        let missionID = missions[idx].stableID
        if nextStatus == "done", !(await MissionDoneEvidence.allow(commandemPath: model.commandemPath,
            project: project, missionID: missionID)) { return }
        _ = await CommandemExec.capture(
            commandemPath: model.commandemPath,
            MissionDoneEvidence.guarded(["roadmap", project, "--set", "\(idx + 1)", "--status", nextStatus], missionID: missionID))
        await refresh()
    }

    /// Re-read after a mutation, invalidating the shared cache so the full
    /// editor sees the change if it is opened next.
    private func refresh() async {
        guard let request = loadFence.request(for: project) else { return }
        RoadmapView.roadmapCache.invalidate(request.project)
        await load(request)
    }

    private func load(_ request: RoadmapLoadFence.Request, useCache: Bool = false) async {
        if useCache, let hit = RoadmapView.roadmapCache.cached(request.project) {
            guard loadFence.accepts(request, cancelled: Task.isCancelled) else { return }
            apply(hit.value, project: request.project)
            loading = false
            if hit.fresh { return }
        }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["roadmap", request.project, "--json"])
        guard loadFence.accepts(request, cancelled: Task.isCancelled) else { return }
        guard r.ok else {
            loadError = RoadmapPayload.readFailure(r.combined)
            loadedProject = request.project
            loading = false
            return
        }
        let decoded: RoadmapPayload
        do {
            decoded = try RoadmapPayload.decodeCLIOutput(r.output)
        } catch {
            loadError = RoadmapPayload.decodeFailure(error)
            loadedProject = request.project
            loading = false
            return
        }
        loadError = nil
        RoadmapView.roadmapCache.set(request.project, decoded)
        apply(decoded, project: request.project)
        loading = false
    }

    private func apply(_ decoded: RoadmapPayload, project: String) {
        loadedProject = project
        if missions != decoded.missions { missions = decoded.missions; dataGen &+= 1 }
        let ms = decoded.campaigns ?? []
        if campaigns != ms { campaigns = ms; dataGen &+= 1 }
        let next = (decoded.next ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if nextAction != next { nextAction = next; dataGen &+= 1 }
    }

    private func beginProject(_ project: String) -> RoadmapLoadFence.Request {
        let request = loadFence.activate(project)
        loadedProject = nil
        missions = []
        campaigns = []
        nextAction = ""
        loadError = nil
        loading = true
        newMission = ""
        adding = false
        dataGen &+= 1
        return request
    }

    @ViewBuilder private var glanceContent: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            if !nextAction.isEmpty {
                Text("Next: " + String(DisplaySlice.head(nextAction, cap: 300).shown)
                     + (nextAction.count > 300 ? "…" : ""))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(3)
            }
            if let loadError, !missions.isEmpty {
                Label(loadError, systemImage: "exclamationmark.triangle")
                    .font(.caption2).foregroundStyle(.orange)
                    .lineLimit(3)
            }
            if loadedProject != project || (loading && missions.isEmpty) {
                ProgressView().controlSize(.small)
                    .frame(maxWidth: .infinity, alignment: .center)
                    .padding(.top, Space.md)
            } else if let loadError, missions.isEmpty {
                Label(loadError, systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: .infinity)
                    .padding(.top, Space.md)
            } else if missions.isEmpty {
                Text("No roadmap missions yet. Open the full roadmap to add one.")
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                let split = RoadmapView.workflowSplit(missions)
                // A GLANCE shows the working set, not the roadmap: the first
                // dozen open missions in workflow order. The cap is what makes
                // the glance cheap (an uncapped eager document once cost MORE
                // to mount than the LazyVStack it replaced).
                let shown = Array(split.interactive.prefix(12))
                DecoratedDocView(
                    // Memoized on the maintained generation, like the full
                    // pane: the glance is mounted beside every chat, so a
                    // rebuild here is paid on every publish in the app.
                    text: DocMemo.doc(RoadmapView.memoSite(project: project,
                                                          document: "glance"),
                                      key: RoadmapView.genKey(dataGen, 4, shown.count)) {
                        RoadmapView.glanceDoc(missions: missions, campaigns: campaigns,
                                              order: shown,
                                              hiddenOpen: split.interactive.count - shown.count,
                                              doneCount: split.done.count)
                    },
                    onLink: { url in
                        guard url.scheme == "commandem" else { return false }
                        let parts = url.pathComponents.filter { $0 != "/" }
                        switch url.host {
                        case "task":
                            guard parts.count == 2, let pi = Int(parts[0]),
                                  let ti = Int(parts[1]) else { return true }
                            Task { await cycleTask(pi, ti) }
                        case "status":
                            guard let pi = Int(parts.first ?? "") else { return true }
                            Task { await cycleStatus(pi) }
                        default:
                            // Anything else (a mission number, a campaign) is a
                            // request for the full editor.
                            onOpenFull()
                        }
                        return true
                    })
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            // ADD FROM THE GLANCE. ClickToAddField renders a button at rest,
            // so the glance keeps zero resting text machinery (the mount cost
            // that made the companion the launch wedge) and still lets you
            // capture a mission the moment you think of it -- which is the whole
            // point of a roadmap panel sitting beside the chat.
            ClickToAddField(placeholder: "Add a mission…", text: $newMission,
                            disabled: adding) {
                Task { await addMission() }
            }
            .padding(.top, 2)
            Spacer(minLength: 0)
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("RoadmapGlance", context: renderContext)
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Image(systemName: "map")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                Text("Roadmap").font(.headline)
                Spacer()
                Button { onOpenFull() } label: {
                    Image(systemName: "arrow.up.left.and.arrow.down.right")
                }
                .buttonStyle(.borderless)
                .help("Open the full roadmap (edit missions, campaigns, tasks)")
                Button { onClose() } label: { Image(systemName: "xmark") }
                    .buttonStyle(.borderless)
                    .help("Hide the roadmap panel")
            }
            // The news/roadmap ResizableSections DRAG-RESIZE split that
            // used to live here is gone (Mission: m-6719091c, Phase B) --
            // the drag handle and its native NSSplitView host are the thing
            // the directive asked to remove, not Project News itself. The
            // glance still shows a compact, FIXED-height news strip (no
            // GeometryReader, no AppKit-hosted split -- a plain frame, so
            // the "zero resting text machinery" cost this view's doc
            // comment protects stays paid only when news is actually
            // configured): the real document view with the badge/marker
            // machinery lives exclusively in the full Roadmap tab's News
            // tab (RoadmapView.newsPage), which has the room for it.
            if preview == nil || newsConfiguration != nil {
                ProjectNewsRegion(project: project, executable: model.commandemPath,
                    height: Self.compactNewsHeight, configuration: newsConfiguration, fillsViewport: false)
                    .frame(height: Self.compactNewsHeight)
            }
            glanceContent
        }
        .padding(Space.md)
        // The manifest watcher (see RoadmapManifestWatch). Keyed on project so
        // it restarts on switch and cancels with the view.
        .task(id: project) {
            guard preview == nil else { return }   // fixtures never change
            manifestStamp = RoadmapManifestWatch.modified(project: project, model: model)
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: RoadmapManifestWatch.interval)
                if Task.isCancelled { break }
                let now = RoadmapManifestWatch.modified(project: project, model: model)
                guard let now, now != manifestStamp else { continue }
                manifestStamp = now
                // Someone else wrote the roadmap -- an agent finishing a
                // mission, a CLI edit, a sync. Drop the cache (keyed by project,
                // not content) and reload.
                RoadmapView.roadmapCache.invalidate(project)
                await refresh()
            }
        }
        .task(id: project) {
            let request = beginProject(project)
            if let preview {
                missions = preview.missions
                campaigns = preview.campaigns
                dataGen &+= 1
                nextAction = preview.next
                loadedProject = project
                loading = false
                return
            }
            await load(request, useCache: true)
        }
    }
}

struct RoadmapView: View {
    @Environment(\.renderContext) private var renderContext
    let project: String
    let model: CommandemModel
    var newsBadgeClock = ProjectNewsBadgeClock()
    #if DEBUG
    /// A receiving receipt from the actual initial-load task, not a mount proxy.
    var newsBadgeInitialLoadForTesting: (@MainActor () -> Void)? = nil
    #endif
    // Optional close handler -- the second-pane companion passes one (its header
    // shows an ×); the full Tab does not.
    var onClose: (() -> Void)? = nil
    // Hermetic preview/snapshot seam: when set, the view renders this fixture
    // instead of shelling the CLI, so the UI-audit harness is deterministic.
    var preview: RoadmapPreview? = nil
    // Preview-only: pre-select an open mission (stored index) so a snapshot can
    // exercise the selected-mission live-row / document splice -- the repro for
    // the note-overlap bug the owner screenshotted.
    var previewSelect: Int? = nil
    // Preview-only: force the initial Missions/Campaigns tab, bypassing the
    // live per-project/global-default resolution (RoadmapTabPrefs.resolve) so
    // a snapshot is deterministic regardless of ambient UserDefaults. nil
    // (the live default) falls through to .missions, matching a project with
    // no remembered choice and the stock global default.
    var previewTab: RoadmapTab? = nil
#if DEBUG
    // Only the existing hermetic preview route may use these private inputs.
    var localCommentThreadFixture: LocalCommentThreadFixtureDependencies? = nil
    // Finite hermetic project-pane inputs; never consulted by live callers.
    var previewProjectRoadmapErrors: [String: String]? = nil
    var previewProjectPlanErrors: [String: String]? = nil
    var previewProjectDetailsClosed = false
    var previewMissionsFrames: (([String: MissionsPaneFrameObservation]) -> Void)? = nil
    var previewProjectGateEntries: [String: CommandemGate.Entry]? = nil
#endif
    // Preview-only: a fixed News-tab badge count, bypassing the live CLI
    // refresh (refreshNewsBadge) so a snapshot is deterministic. nil (the
    // live default) shows no badge until the first real refresh completes.
    var previewNewsUnreadCount: Int? = nil
    // The pane storage key this Roadmap answers Cmd+F for (owner request,
    // 2026-10-10: "make sure the roadmap is searchable too"). Cmd+F follows
    // the pane you last clicked (FindShortcutController), so a primary
    // Roadmap tab, a second-pane Roadmap tab and the companion each get
    // their own key. nil (fixtures) never responds.
    var findPaneKey: String? = nil
    var newsConfiguration: ProjectNewsViewConfiguration? = nil
    // Which top-level project tab this instance is. `.overview` renders only
    // the project dashboard (no Roadmap header or sub-tab switch) and its
    // Missions/News links switch the PROJECT tab to Roadmap via `openProjectTab`
    // after remembering the sub-tab. Default `.roadmap` is the unchanged pane.
    var surface: Surface = .roadmap
    enum Surface { case roadmap, overview }
    // Switches the hosting project's top-level tab (ProjectDetailView.state.tab).
    // nil in fixtures, where an Overview link is then a no-op.
    var openProjectTab: ((ProjectDetailView.Tab) -> Void)? = nil
    // Explicit attached-window fixture policy; production keeps orderedWindow.
    var dashboardVisibilityPolicy: ProjectNewsVisibilityPolicy = .orderedWindow
    /// Hermetic layout persistence injection; live callers use the shared store.
    var sectionsStore: ResizableSectionsStore? = nil
    @State private var missionQuery = ""
    @State private var missionSearchPage = 0
    @FocusState private var missionQueryFocused: Bool
    // Hidden until asked for (owner, 2026-10-10: the always-visible field
    // read as clutter). Opened by Cmd+F or the header magnifier; closing
    // clears the query so a hidden filter can never silently hide missions.
    @State private var showMissionSearch = false

    @State private var showAllMissions = false
    @State private var showingPlanningSync = false

    // One observable unread count shared with the project toolbar. Activity
    // reads are event-driven; the separate visible News reader is unchanged.
    private var newsUnreadCount: Int { ProjectNewsUnreadStore.count(for: project) }
    @State private var missions: [RoadmapMission] = []
    /// Runtime switch for the equatable-sections A/B.
    ///
    /// Absolute timings are not comparable across runs on a machine that is
    /// never idle -- which is the machine this app actually runs on. So the
    /// only honest way to judge an optimization is to measure BOTH arms in the
    /// same process, interleaved, and read the paired difference. This exists
    /// so the equatable wrapper can be switched off at runtime for that.
    /// Ships on: production never flips it.
    nonisolated(unsafe) static var equatableSectionsForTesting = true

    @ViewBuilder
    static func maybeEquatable<V: View & Equatable>(_ v: V) -> some View {
        if equatableSectionsForTesting { v.equatable() } else { v }
    }

    /// A/B seam for the OUTER body stack (CompanionSlotProbeTests).
    /// Ships false (plain VStack); the probe flips it to measure the old arm.
    nonisolated(unsafe) static var lazyBodyStackForTesting = false

    /// The pane body's stack.
    ///
    /// Plain, for the same reason the mission stack is (see missionStack): this
    /// holds SEVEN section children -- pulse, banner, health, suggestion,
    /// campaigns, missions, doc companion -- not a long list, so laziness buys
    /// nothing and costs the ScrollView a lazy child it cannot size cheaply.
    /// The 2026-08-25 20:28Z wedge still showed 255 samples in
    /// placeSubviews(... nearestVisibleRect:) AFTER the inner stack was
    /// flattened, which is what pointed here.
    @ViewBuilder
    static func bodyStack<C: View>(@ViewBuilder _ content: () -> C) -> some View {
        if lazyBodyStackForTesting {
            LazyVStack(alignment: .leading, spacing: Space.md, content: content)
        } else {
            VStack(alignment: .leading, spacing: Space.md, content: content)
        }
    }

    /// A/B seam for the nested-lazy-stack fix (CompanionSlotProbeTests).
    /// Ships false (plain VStack); the probe flips it to measure the old arm.
    nonisolated(unsafe) static var lazyMissionStackForTesting = false

    /// The mission section's stack.
    ///
    /// PLAIN, not lazy -- and the reason it WAS lazy is now obsolete. The
    /// original: 61 missions x a nested HStack>VStack>HStack row each carrying a
    /// Menu turned sizeThatFits into an exponential blowup, so it was made
    /// lazy to materialise only visible rows. Since then the missions became
    /// DOCUMENTS (openDocText / doneDocText / editorDocSegment), so this stack
    /// holds a handful of children rather than sixty rows: the laziness
    /// stopped paying for itself while still costing the nesting.
    ///
    /// A LazyVStack INSIDE another LazyVStack inside a ScrollView is the
    /// expensive shape -- the outer cannot estimate a lazy child cheaply, so
    /// it measures it in full and the two defeat each other. The 2026-08-22
    /// 21:54Z wedge (load 5.68/16c, i.e. the app's own fault and not the
    /// machine's) is exactly that recursion: measureEstimates -> apply ->
    /// LazyLayoutComputer.sizeThatFits -> measureEstimates again, under
    /// ScrollViewLayoutComputer, with 1440 of 4032 main samples inside one
    /// flushTransactions.
    @ViewBuilder
    static func missionStack<C: View>(@ViewBuilder _ content: () -> C) -> some View {
        if lazyMissionStackForTesting {
            LazyVStack(alignment: .leading, spacing: Space.sm, content: content)
        } else {
            VStack(alignment: .leading, spacing: Space.sm, content: content)
        }
    }

    /// A/B seam for the expanding-frame fix (CompanionSlotProbeTests).
    /// Ships true; the probe flips it to measure the un-fixed arm.
    nonisolated(unsafe) static var expandScrollForTesting = true

    /// Per-section bisect switch for CompanionSlotProbeTests.
    ///
    /// The full pane was defaulted on twice off a probe that could not see the
    /// slot it runs in, and both times the follow-up was a guess about WHICH
    /// part was expensive. This makes that attribution measurable instead:
    /// the probe disables one section at a time and reads the delta. Ships
    /// inert -- nil mask means every section renders, which is the only
    /// behavior any non-test caller ever sees.
    nonisolated(unsafe) static var sectionMaskForTesting: Set<String>?
    static func section(_ name: String) -> Bool {
        guard let m = sectionMaskForTesting else { return true }
        return m.contains(name)
    }

    /// mtime of the manifest we last reloaded for (the live-update watch).
    @State private var manifestStamp: Date?

    /// The roadmap's own scroll proxy, for the pulse strip's jumps.
    @State private var scrollProxy: ScrollViewProxy?

    /// Anchor id for a mission row/segment, so a jump can target one mission.
    static func anchorID(_ idx: Int) -> String { "mission-\(idx)" }

    /// Jump to what a pulse stat counts.
    ///
    /// Keys are the former pulse tiles: now / next / risk / done. Three are
    /// plain status matches. "risk" is NOT a status -- RoadmapPulse.compute
    /// derives it from DUE DATES across BOTH missions and campaigns, so the
    /// jump resolves through the same predicate rather than a status match.
    /// Getting that wrong would land the reader somewhere unrelated to the
    /// number they clicked, which is worse than not being clickable.
    private func jump(to key: String) {
        switch key {
        case "risk":
            // Prefer an overdue/at-risk PHASE (there is a row to land on);
            // campaign-only risk switches to the Campaigns tab instead. Both
            // targets live under a tab now, so each branch switches to the
            // tab that actually mounts its anchor before scrolling to it.
            if let idx = Self.firstAtRiskMission(missions) {
                select(idx)
            } else {
                selectTab(.campaigns)
                DispatchQueue.main.async {
                    withAnimation(Motion.animation(.easeOut(duration: 0.22))) {
                        scrollProxy?.scrollTo(Self.campaignsAnchor, anchor: .top)
                    }
                }
            }
        case "done":
            // List view: the first Done Mission opens in the details panel (the list
            // reveals Done for a selection that is hidden). Board view keeps the
            // scroll to the Done heading.
            if missionView == .list, let idx = missions.firstIndex(where: { $0.status == "done" }) {
                select(idx)
                return
            }
            // The done tail is a document, not rows -- scroll to its heading.
            // It lives inside the Missions tab.
            selectTab(.missions)
            DispatchQueue.main.async {
                withAnimation(Motion.animation(.easeOut(duration: 0.22))) {
                    scrollProxy?.scrollTo(Self.doneAnchor, anchor: .top)
                }
            }
        default:
            if let idx = missions.firstIndex(where: { $0.status == key }) { select(idx) }
        }
    }

    /// Focus a roadmap reference tapped in chat ("mission 4", "#4.2", "M2").
    ///
    /// References are 1-BASED, matching both the pane's own "#4" labels and
    /// the CLI's addressing (`--set 4 --toggle-task 2`), so they convert with
    /// a -1. An out-of-range reference is IGNORED rather than clamped: an
    /// agent citing "#99" of a 20-mission roadmap is mistaken, and silently
    /// selecting the last mission would look like agreement.
    ///
    /// A TASK reference resolves to its PHASE, because selecting the mission is
    /// how its checklist becomes visible -- "4.2" opens mission 4, where task 2
    /// is. Pinpointing one checkbox would mean splitting the document back
    /// into rows, which is the thing that wedged.
    func focus(_ ref: TranscriptDoc.RoadmapRef) {
        if let m = ref.campaign {
            guard m >= 1, m <= campaigns.count else { return }
            selectTab(.campaigns)
            DispatchQueue.main.async {
                withAnimation(Motion.animation(.easeOut(duration: 0.22))) {
                    scrollProxy?.scrollTo(Self.campaignsAnchor, anchor: .top)
                }
            }
            detailCampaign = CampaignRef(index: m - 1)
            return
        }
        if let missionID = ref.missionID,
           let index = missions.firstIndex(where: { $0.stableID == missionID }) {
            select(index)
            return
        }
        guard let p = ref.mission, p >= 1, p <= missions.count else { return }
        select(p - 1)
    }

    private func select(_ idx: Int) {
        selectedOpen = idx
        // Selecting a mission implies showing it, so switch to the Missions
        // tab first if the Campaigns tab is active -- its anchor otherwise
        // never mounts (same reasoning as the completed-mission case below).
        selectTab(.missions)
        // A completed Mission's focus row is mounted because of selectedOpen.
        // Wait one main-loop turn before scrolling so that anchor exists; the
        // old synchronous scroll targeted a row that the compact done document
        // never mounted and silently did nothing.
        DispatchQueue.main.async {
            withAnimation(Motion.animation(.easeOut(duration: 0.22))) {
                scrollProxy?.scrollTo(Self.anchorID(idx), anchor: .center)
            }
        }
    }

    /// The first mission RoadmapPulse would count as at-risk: same rule
    /// (not done, has a due date, due today-or-past or inside dueSoonDays),
    /// so the stat and the jump can never disagree. Pure + unit-pinned.
    static func firstAtRiskMission(_ missions: [RoadmapMission],
                                 today: Date = Date()) -> Int? {
        missions.firstIndex { mission in
            guard mission.status != "done", let due = mission.due, !due.isEmpty,
                  let d = RoadmapPulse.isoDayForJump(due) else { return false }
            let days = Calendar.current.dateComponents(
                [.day], from: Calendar.current.startOfDay(for: today),
                to: Calendar.current.startOfDay(for: d)).day ?? 0
            return days <= RoadmapPulse.dueSoonDays
        }
    }

    static let campaignsAnchor = "roadmap-campaigns"
    static let doneAnchor = "roadmap-done"

    /// Which mission title is currently an editable TextField (nil = none).
    /// See MissionTitleField: idle rows must stay plain Text so the pane does
    /// not host one AppKit representable per mission.
    @State private var editingTitleIdx: Int?
    @State private var campaigns: [RoadmapCampaign] = []
    @State private var nextAction = ""
    @State private var newCampaign = ""
    @State private var loading = true
    @State private var noManifest = false
    @State private var loadError: String?
    @State private var loadedProject: String?
    @State private var loadFence = RoadmapLoadFence()
    @State private var newTitle = ""
    @State private var busy = false
    @State private var taskDrafts: [Int: String] = [:]   // per-mission "add task" drafts
    @State private var commentDrafts: [Int: String] = [:] // per-mission "add comment" drafts
    @State private var dueDrafts: [Int: String] = [:]
    @State private var expandedNotes: Set<Int> = []      // missions whose full note is shown
    // The done tail shows the 10 most-recent (newest first) by default; this
    // reveals the rest for the session (owner: "show like the 10 more recent
    // ... with the option to expand"). The persistent pref below overrides it.
    @State private var showAllDone = false
    // Owner pref: always show the FULL done section (skip the 10-cap).
    @AppStorage("commandem.roadmapAlwaysExpandDone") private var alwaysExpandDone = false
    // Missions | Campaigns top-level tab (owner, 2026-10-29). ONE @AppStorage
    // entry for every project's remembered choice (RoadmapTabPrefs, mirroring
    // HiddenProjects' one-key-not-one-per-project shape) plus the global
    // default a project with no remembered choice falls back to. Both are
    // read here (the view already carries one @AppStorage, alwaysExpandDone
    // above, so this does not add a new class of render-storm exposure) and
    // written ONLY through selectTab -- never on render.
    @AppStorage(RoadmapTabPrefs.perProjectKey) private var roadmapTabByProjectRaw = ""
    @AppStorage(RoadmapTabPrefs.defaultTabKey) private var roadmapDefaultTabRaw = RoadmapTab.missions.rawValue
    // Backed by an optional so the first frame already knows the surface: the
    // Overview surface starts on .overview, never on a Missions frame.
    @State private var selectedTabStorage: RoadmapTab? = nil
    private var selectedTab: RoadmapTab {
        get { selectedTabStorage ?? (surface == .overview ? .overview : .missions) }
        nonmutating set { selectedTabStorage = newValue }
    }
    // One owner survives Overview/Missions/News and project switches. A hidden
    // request must close at the receiving boundary before a replacement starts.
    @StateObject private var dashboardController = ProjectDashboardLoading.Controller(
        loader: ProjectDashboardLoading.loader())
    @State private var dashboardMountID = UUID()
    @State private var dashboardWindowVisible = false
    // Sort menu (docs/design-roadmap-pin-sort.md): persisted per-project via
    // RoadmapSortPrefs (a dynamic key, so not @AppStorage directly -- see
    // that enum's doc comment), loaded/reset in beginProject alongside the
    // rest of this view's per-project state.
    @State private var sortMode: RoadmapSortMode = .workflow
    // The default number of recent done missions shown before "Show all".
    private static let doneRecentCap = 10
    // The one mission whose campaign-link popover is open (design (b): a single
    // shared presentation instead of a per-row eager Menu adaptor).
    @State private var supportsPickerFor: Int?
    @State private var duePickerFor: Int?
    @State private var syncStatus = ""
    /// The campaign whose DETAIL sheet is open (owner: "double click on a
    /// campaign ... view all of the missions associated with it"). Identifiable
    /// wrapper so `.sheet(item:)` drives it -- nil means closed.
    @State private var detailCampaign: CampaignRef?
    /// The mission whose DETAIL sheet is open. Same Identifiable-wrapper pattern
    /// as detailCampaign -- nil means closed.
    @State private var detailMission: MissionRef?
    /// The Mission whose launch card is open (work-loop unit 10).
    @State private var launchMission: MissionRef?
    @State private var localCommentTarget: LocalCommentTarget?
    @State private var localCommentCounts = LocalCommentCountIndex()

    @State private var health: HealthSummary?
    @State private var suggestion: String?
    @State private var suggesting = false
    // Control density (Settings > Appearance): sizes the status badges, the
    // campaign chip, and the per-row action buttons. Observed so a change
    // re-renders live; dim() routes through effective() so the snapshot
    // harness's override wins over the stored pref.
    @AppStorage(ControlDensityPrefs.key) private var densityRaw = ControlDensityPrefs.defaultName
    // The project's ROADMAP.md, surfaced read-only below the missions (the "bridge
    // both": a markdown roadmap edit shows here without touching the missions).
    @State private var doc: RoadmapDoc?
    @State private var docExpanded = false

    // Instant re-open: the roadmap payload paints from cache on remount, and the
    // HEAVY `health --json` audit is served from a longer-TTL cache so switching
    // to this tab doesn't re-run the full engineering audit every time. Mutations
    // (add/set/move/remove) still fetch live via reload() and refresh the cache.
    fileprivate static let roadmapCache = CommandemCache<RoadmapPayload>()
    private static let healthCache = CommandemCache<HealthSummary>(freshWindow: 120)

    private let statuses = ["now", "next", "later", "done"]

    // dim maps a REGULAR-density base dimension through the density pref.
    // Bases are chosen so Compact reproduces the pre-pref sizes within a
    // point (glyphs were ~13pt at the default body size, badge text ~10pt).
    private func dim(_ base: CGFloat) -> CGFloat {
        ControlDensityPrefs.scaled(base, for: ControlDensityPrefs.effective(densityRaw))
    }

    // rowActionButton is one per-row icon action (work-in-chat, move, remove)
    // with a real padded hit frame -- the bare borderless Images it replaces
    // had glyph-bounds targets ("buttons are too small", 2026-08).
    private func rowActionButton(_ label: String, _ icon: String,
                                 tint: Color = .secondary,
                                 disabled: Bool = false,
                                 _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: dim(15)))
                .foregroundStyle(tint)
                .frame(width: dim(24), height: dim(24))
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(disabled)
        .help(label)
        .accessibilityLabel(label)
    }

    var body: some View {
        let _ = RenderWatch.tick("RoadmapView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            // The section strip replaces the old Missions | Campaigns | News
            // segmented picker: Plan strip on Missions/Campaigns, Review strip
            // on News. Switching a sub-tab goes through selectTab (persisted).
            if surface == .roadmap, let entry = ProjectNavStrip.entry(for: .roadmap, roadmapSub: selectedTab) {
                // Without a project toolbar to switch (the companion pane) only
                // the three Roadmap sub-tabs are offered, so they stay switchable.
                ProjectNavStrip(selected: entry, newsBadge: badgeCount(for: .news),
                                roadmapOnly: openProjectTab == nil, select: { picked in
                    if let sub = picked.roadmapSub { selectTab(sub) } else {
                        ProjectSectionMemory.remember(picked, project: project)
                        openProjectTab?(picked.projectTab)
                    }
                }).equatable()
                Divider()
            }
            if surface == .roadmap {
                header
                Divider()
            }
            // The news/roadmap ResizableSections split that used to live
            // here is GONE (Mission: m-6719091c, Phase B): News is now the
            // third top-level tab (see `content`'s switch over
            // `selectedTab`), so the roadmap gets the FULL pane regardless
            // of which tab is active, rather than being squeezed into half
            // the height by a draggable news divider. The divider's own
            // continuity tests (ResizableSectionsAdoptionTests.swift,
            // ResizableSectionsDragReleaseTests.swift) were retired for the
            // same reason -- there is no longer a "roadmap.full"/
            // "roadmap.glance" native split to drag.
            content
        }
        .background(ProjectNewsVisibilityProbe(policy: dashboardVisibilityPolicy,
            onVisibility: { visible in
                dashboardWindowVisible = visible
                synchronizeDashboardContext()
            }, onDismantle: {
                dashboardWindowVisible = false
                dashboardController.deactivate()
            }).frame(width: 0, height: 0))
        .modifier(ProjectNewsBadgeTriggers(project: project, model: model,
            visible: dashboardWindowVisible, enabled: preview == nil, clock: newsBadgeClock,
            owner: dashboardMountID))
        .onChange(of: selectedTab) { _, next in
            guard preview == nil else { return }
            ProjectNewsUnreadStore.newsTabChanged(project: project, isNews: next == .news,
                commandemPath: model.commandemPath)
        }
        .onAppear {
            // The Overview surface never shows a Roadmap sub-tab; start on it
            // so the first frame is the dashboard, not a Missions spinner.
            if surface == .overview, selectedTab != .overview { selectedTab = .overview }
            synchronizeDashboardContext()
        }
        .onChange(of: Data(project.utf8)) { _, _ in synchronizeDashboardContext() }
        .onChange(of: selectedTab) { _, _ in synchronizeDashboardContext() }
        // The toolbar's Plan and Review buttons write the remembered sub-tab and select
        // the Roadmap tab, which is already selected when this pane is on
        // screen, so nothing remounts. Observe the remembered value narrowly
        // and switch the pane to match.
        .onChange(of: RoadmapTabPrefs.resolve(project: project, mapRaw: roadmapTabByProjectRaw,
                                              defaultRaw: roadmapDefaultTabRaw)) { _, remembered in
            guard surface == .roadmap, preview == nil,
                  let next = RoadmapTabPrefs.subTabToApply(selected: selectedTab, remembered: remembered) else { return }
            selectedTab = next
            if next == .news {
                ProjectNewsLastRead.markViewed(project)
                ProjectNewsUnreadStore.set(0, for: project)
            }
        }
        .onChange(of: model.commandemPath.map { Data($0.utf8) }) { _, _ in synchronizeDashboardContext() }
        .onChange(of: model.lastUpdated) { _, observedUpdate in
            #if DEBUG
            // Finite, opt-in receipt from this actual callback; no project or payload text.
            if ProjectNewsLifecycleTrace.isEnabled {
                let epoch = observedUpdate.map { String($0.timeIntervalSince1970.bitPattern, radix: 16) } ?? "none"
                ProjectNewsLifecycleTrace.record("dashboard.invalidate.observe", owner: dashboardController,
                    detail: "model=\(ObjectIdentifier(model).hashValue) epoch=\(epoch) visible=\(dashboardWindowVisible) overview=\(selectedTab == .overview) preview=\(preview != nil)")
            }
            #endif
            guard preview == nil, selectedTab == .overview, dashboardWindowVisible else { return }
            dashboardController.invalidate()
        }
        .onDisappear {
            dashboardWindowVisible = false
            dashboardController.deactivate()
        }
        // The manifest watcher (see RoadmapManifestWatch), and the chat
        // reference mailbox.
        //
        // BOTH copies of this loop had landed in the GLANCE, so the live
        // update shipped in mission 241 never ran in the pane that is actually
        // the default companion -- the reports it was meant to fix would have
        // persisted here regardless of the memo-generation bug fixed beside
        // it. Found by checking which struct each site was in rather than
        // trusting the edit.
        .task(id: project) {
            guard preview == nil else { return }   // fixtures never change
            manifestStamp = RoadmapManifestWatch.modified(project: project, model: model)
            while !Task.isCancelled {
                try? await newsBadgeClock.sleep(RoadmapManifestWatch.interval)
                if Task.isCancelled { break }
                // A reference tapped in chat ("mission 4", "#4.2", "M2") lands
                // in the shared view state. Picked up HERE rather than through
                // @ObservedObject: this loop already ticks, and observing
                // ProjectViewState from this view would mean threading it in
                // just to receive one occasional message.
                let vs = ChatRegistry.shared.viewState(for: project)
                // Only consume once the missions are loaded: a focus set BEFORE the
                // roadmap finished loading (e.g. a commandem://roadmap deep link to
                // a not-yet-open project) would otherwise be consumed while
                // missions is empty and silently dropped by focus()'s range guard.
                if let ref = vs.roadmapFocus, !missions.isEmpty || !campaigns.isEmpty {
                    vs.roadmapFocus = nil       // consume: fire once, not per tick
                    focus(ref)
                }
                let now = RoadmapManifestWatch.modified(project: project, model: model)
                guard let now, now != manifestStamp else { continue }
                manifestStamp = now
                ProjectNewsUnreadStore.manifestChanged(project: project, stamp: now,
                    commandemPath: model.commandemPath)
                RoadmapView.roadmapCache.invalidate(project)
                await reload()
            }
        }
        .sheet(isPresented: $showingPlanningSync) {
            PlanningSyncPanel(commandemPath: model.commandemPath ?? "",
                projectNames: model.lastUpdated == nil ? nil : model.projects
                    .filter { !SidebarTree.isWorkbench($0) }.map(\.name))
        }
        .sheet(item: $localCommentTarget) { target in
#if DEBUG
            if preview != nil, let localCommentThreadFixture {
                LocalCommentThreadSheet(target: target, commandemPath: model.commandemPath,
                    fixture: localCommentThreadFixture) { count in
                    localCommentCounts.counts[target.countKey] = count
                    dataGen &+= 1
                }
            } else {
                LocalCommentThreadSheet(target: target, commandemPath: model.commandemPath) { count in
                    localCommentCounts.counts[target.countKey] = count
                    dataGen &+= 1
                }
            }
#else
            LocalCommentThreadSheet(target: target, commandemPath: model.commandemPath) { count in
                localCommentCounts.counts[target.countKey] = count
                dataGen &+= 1
            }
#endif
        }
        // Fixture-only reactivity (Mission: m-6719091c, Phase B): a real
        // call site never mutates `previewTab` after construction (it's a
        // one-shot snapshot seam), so this never fires outside tests. A
        // mounted-lifecycle test fixture simulating a tab switch has no
        // other seam to reach `selectedTab` -- SwiftUI gives external
        // callers no Binding into a view's own @State.
        .onChange(of: previewTab) { _, newValue in
            guard preview != nil else { return }
            selectTab(newValue ?? (surface == .overview ? .overview : .missions))
        }
        .task(id: project) {
            let request = beginProject(project)
            if let preview {
                missions = preview.missions
                campaigns = preview.campaigns
                nextAction = preview.next
                health = HealthSummary(passed: preview.passed, total: preview.total,
                                       failing: preview.failing)
                if let dc = preview.docContent { doc = RoadmapDoc(path: "ROADMAP.md", content: dc) }
                selectedOpen = previewSelect
                selectedTab = previewTab ?? (surface == .overview ? .overview : .missions)
                loadedProject = project
                loading = false
                return
            }
            // The companion no longer carries .id(project) (that forced a full
            // teardown/rebuild on every project switch -- a profiled switch-lag
            // cost). This view persists instead; .task(id: project) reloads the
            // data. Reset the transient per-project drafts here so they don't
            // carry over from the previous project (what .id gave for free).
            await reload(useCache: true, request: request)
            await reloadLocalCommentCounts()
            ProjectNewsUnreadStore.pageOpened(project: project, owner: dashboardMountID,
                commandemPath: model.commandemPath)
            #if DEBUG
            newsBadgeInitialLoadForTesting?()
            #endif
        }
    }

    /// Lifecycle only: no preferences lookup, source join or target authority.
    /// configure precedes visibility, and hide keeps a cancelled request's slot
    /// occupied until the receiver reports physical cleanup.
    private func synchronizeDashboardContext() {
        guard preview == nil else {
            dashboardController.setVisible(false)
            dashboardController.configure(nil)
            return
        }
        guard selectedTab == .overview else {
            dashboardController.setVisible(false)
            return
        }
        guard let executable = model.commandemPath, !executable.isEmpty else {
            dashboardController.setVisible(false)
            dashboardController.configure(nil)
            return
        }
        dashboardController.configure(.init(project: project, executable: executable,
                                             mountID: dashboardMountID))
        dashboardController.setVisible(dashboardWindowVisible)
    }

    private var dashboardPage: some View {
        ProjectOverviewTab(project: project, controller: dashboardController, model: model,
                           findPaneKey: findPaneKey, missionCounts: overviewMissionCounts,
                           newsUnread: loading ? nil : newsUnreadCount,
                           campaigns: overviewCampaigns,
                           open: openOverviewDestination)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    /// Campaigns from this view's own Roadmap load. The last loaded value stays
    /// painted while a reload runs; only a first load reads as "still loading".
    private var overviewCampaigns: OverviewSource<[OverviewCampaignRow]> {
        if loading && campaigns.isEmpty { return .unavailable("The roadmap is still loading") }
        return .ok(campaigns.map(OverviewCampaignRow.init))
    }

    /// Counts from this view's own Roadmap load: no second roadmap read.
    private var overviewMissionCounts: OverviewSource<OverviewMissionCounts> {
        if loading { return .unavailable("The roadmap is still loading") }
        func n(_ s: String) -> Int { missions.filter { $0.status == s }.count }
        return .ok(OverviewMissionCounts(done: n("done"), now: n("now"), next: n("next"), later: n("later")))
    }

    /// Every Overview click goes through an existing route: the Roadmap sub-tabs,
    /// the project tab switch, or the window's one-shot command route.
    private func openOverviewDestination(_ d: OverviewDestination) {
        switch d {
        case .missions: openRoadmapTab(.missions)
        case .campaigns: openRoadmapTab(.campaigns)
        case .news: openRoadmapTab(.news)
        case .diff: openProjectTab?(.diff)
        case .chat: openProjectTab?(.chat)
        case .usage:
            model.openUsage(for: project)
        case .monitor, .agents, .approvals:
            model.pendingWindowCommand = d.windowCommand
        case .receipts(let filter):
            model.pendingReceiptsFilter = filter
            model.pendingWindowCommand = d.windowCommand
        case .inboxReview(let id):
            model.openPrivacyRecovery(id)
        case .receiptRun(let id):
            model.pendingReceiptsRunID = id
            model.pendingWindowCommand = d.windowCommand
        }
    }

    // MARK: header

    private var header: some View {
        HStack(spacing: Space.sm) {
            // The list/board toggle takes the title's place on the Missions list
            // (13 section 2: the "Roadmap" title row and the "Missions" heading
            // row are one row now). Other tabs, and the board, keep the title.
            if selectedTab == .missions && missionView == .list {
                Self.maybeEquatable(RoadmapViewToggle(missionView: missionView,
                                                      onSelect: { missionView = $0 }))
            } else {
                Label("Roadmap", systemImage: "map").font(.headline)
            }
            Spacer()
            Button { Task { await suggest() } } label: {
                Label("Next steps", systemImage: "sparkles")
            }
            .buttonStyle(.borderless)
            .help("AI: prioritized next steps from the missions + engineering health")
            .disabled(suggesting || loading || noManifest)
            LocalCommentButton(count: localCommentCounts[projectCommentTarget],
                               targetLabel: project) {
                localCommentTarget = projectCommentTarget
            }
            rowActionButton("Planning Sync", "arrow.triangle.2.circlepath") {
                showingPlanningSync = true
            }
            rowActionButton("Reload", "arrow.clockwise") {
                Self.roadmapCache.invalidate(project); Self.healthCache.invalidate(project)
                Task { await reload(); await reloadLocalCommentCounts() }
            }
            if let onClose {
                rowActionButton("Hide the roadmap pane", "xmark.circle.fill") { onClose() }
            }
            PaneMaximizeButton()
        }
        .padding(.horizontal, Space.md).padding(.vertical, 5)
    }

    @ViewBuilder private var content: some View {
        // Overview source facts are independent of a roadmap manifest and of
        // the legacy detailed-roadmap loader. Missing is not an empty dashboard.
        if selectedTab == .overview {
            dashboardPage
        } else if loadedProject != project || loading {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if noManifest {
            noManifestView
        } else if let loadError, missions.isEmpty && campaigns.isEmpty {
            VStack(spacing: 6) {
                Image(systemName: "exclamationmark.triangle").font(.title2).foregroundStyle(.secondary)
                Text(loadError).font(.caption).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity).padding()
        } else {
            // MEASURED ALTERNATIVE, REFUTED -- do not re-try this one.
            //
            // Hosting this region in an AppKit NSScrollView (documentView = an
            // NSHostingView of the same content) was the last standing
            // structural hypothesis after the content-level fixes stopped
            // paying: the Picker went 1582us -> 59us, workflowSplit was
            // memoized, and making the sections equatable then bought only 3%
            // (66us of ~2100us) even with == demonstrably called 426 times --
            // bodies skipped, cost unchanged, therefore layout.
            //
            // Paired A/B in one process, alternating rep by rep:
            //
            //     appkit 13484us   swiftui 2650us    5.1x WORSE
            //
            // The reason is structural, not a detail of that attempt: to
            // scroll SwiftUI content, AppKit must know its height, so
            // updateNSView has to force a full synchronous layout
            // (fittingSize) every pass. SwiftUI's own ScrollView does that
            // lazily and incrementally. Eager loses, and no tuning of the
            // wrapper changes who has to compute the height.
            //
            // NOTE the scope precisely: this refutes hosting SWIFTUI content
            // in an AppKit scroller. It says nothing about DiffAppKitPane's
            // spike, whose documentView is a bare NSTextView with no SwiftUI
            // inside and therefore no layout to force -- that one is still
            // unmeasured.
            // THE EXPANDING FRAME IS THE FIX FOR THE MOUNT WEDGE -- do not
            // remove it as "redundant". The 2026-08-21 08:19:50Z mid-wedge
            // sample (1,299 samples, one flushTransactions transaction) walks
            //
            //   StackLayout.prioritize -> lengthThatFits
            //     -> ScrollViewLayoutComputer.Engine.sizeThatFits
            //     -> ScrollViewUtilities.sizeThatFits(contentComputer:)
            //     -> _PaddingLayout -> LazyVStackLayout -> measureEstimates
            //
            // i.e. the outer VStack (header / Divider / content) asking THIS
            // ScrollView for its ideal length, which a ScrollView can only
            // answer by measuring its ENTIRE lazy content -- both nested
            // LazyVStacks, every section, every document -- on every layout
            // pass of every transaction. Laziness defeated at mount; wedges
            // 6-11s after every companion mount at 0.25/core machine load.
            //
            // An expanding frame answers lengthThatFits with the proposal
            // itself, no child measurement ("a fixed answer never needs the
            // child measured", the DiffPreview idiom). The loading and error
            // branches of this same `content` already carried it; the one
            // branch with something expensive to measure was the one branch
            // missing it.
            if selectedTab == .news {
                newsPage
            } else if selectedTab == .missions && missionView == .list {
                missionsPage
            } else if Self.expandScrollForTesting {
                ScrollViewReader { proxy in
                ScrollView { body_ }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .onAppear { scrollProxy = proxy }
            }
            } else {
                ScrollView { body_ }
            }
        }
    }

    /// The shared header every tab renders: a load-error banner, the one-line
    /// Next suggestion, the health strip and the suggestion panel. Extracted
    /// out of `body_` (Mission: m-6719091c) so `newsPage` below can share it
    /// byte-for-byte without duplicating -- and without pulling News through
    /// `body_`'s ScrollView, which is the one thing that must NOT happen
    /// (see `newsPage`'s own doc comment).
    @ViewBuilder private var summaryAndTabBar: some View {
        if let loadError, !(selectedTab == .missions && missionView == .list) {
            Label(loadError, systemImage: "exclamationmark.triangle")
                .font(.caption)
                .foregroundStyle(.orange)
                .padding(.horizontal, Space.sm)
                .padding(.vertical, 6)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.orange.opacity(0.09), in: RoundedRectangle(cornerRadius: 7))
        }
        // The four pulse tiles are gone (design-review 13 section 2, slice P2):
        // their counts live in the ONE counts row inside the Missions document,
        // in the list's own vocabulary (Now, Next, Later, Done).
        if Self.section("banner") { nextActionBanner }
        if Self.section("health"), let health, !health.failing.isEmpty { healthStrip(health) }
        if Self.section("suggest") { suggestionPanel }
    }

    /// The Missions tab's LIST page (Mission m-8ec6871c): the Plan Missions document
    /// and details panel scoped to this project, instead of a second list
    /// implementation. Like `newsPage` it is a plain, non-scrolling VStack with one
    /// flexible last child: the document is a real AppKit scroller, and a
    /// SwiftUI ScrollView around it would be an ill-posed height question. The
    /// Board view (RoadmapLanes) keeps the old scrolling `body_` path.
    @ViewBuilder private var missionsPage: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: Space.sm) {
                summaryAndTabBar
                if missions.contains(where: { ($0.issue ?? 0) > 0 }) {
                    HStack(spacing: Space.sm) {
                        Button { Task { await syncIssues() } } label: {
                            Label("Sync tracker issues", systemImage: "arrow.triangle.2.circlepath")
                        }
                        .buttonStyle(.borderless).font(.caption).disabled(busy)
                        Text(syncStatus.isEmpty ? Self.syncSummary(missions) : syncStatus)
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
            }
            .padding(.horizontal, 14).padding(.top, 6).padding(.bottom, Space.xs)
            if missions.isEmpty {
                Text("No missions yet. Add the first one below.")
                    .font(.caption).foregroundStyle(.secondary).padding(.horizontal, 14)
            }
            projectBoard
                .padding(.horizontal, 14).padding(.bottom, 14)
            addMissionRow
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var projectBoard: some View {
        var board = RoadmapBoardView(
                    model: model, previewCards: preview == nil ? nil : Self.boardCards(project: project, missions: missions, campaigns: campaigns),
                    previewTasks: preview == nil ? nil : Self.boardTasks(project: project, missions: missions),
                    projectScope: project,
                    projectReadError: loadError,
                    projectExtras: { card in projectExtras(card) },
                    reloadToken: dataGen,
                    externalSelectID: selectedOpen.flatMap { Self.boardID(project: project, missions: missions, index: $0) },
                    onProjectChanged: { Task { await reload() } },
                    onProjectSelect: { id in
                        selectedOpen = id.flatMap { Self.missionIndex(boardID: $0, project: project, missions: missions) }
                    })
#if DEBUG
        if preview != nil {
            board.localCommentThreadFixture = localCommentThreadFixture
            board.previewRoadmapSourceErrors = previewProjectRoadmapErrors
            board.previewSourceErrors = previewProjectPlanErrors
            board.previewNoSelection = previewProjectDetailsClosed
            board.previewGateEntries = previewProjectGateEntries
            board.previewMissionsFrames = previewMissionsFrames
        }
#endif
        return board
    }

    /// Plan cards for the fixture path (preview only; live data comes from the CLI).
    static func boardCards(project: String, missions: [RoadmapMission],
                           campaigns: [RoadmapCampaign] = []) -> [CommandemRoadmapBoard.Mission] {
        var campaignDue: [String: String] = [:]
        for campaign in campaigns { campaignDue[campaign.title] = campaign.due }
        return missions.enumerated().map { i, m in
            var c = CommandemRoadmapBoard.Mission(
                project: project, workingDir: "", missionID: m.stableID, index: i + 1, title: m.title,
                status: m.status, note: m.note, issue: m.issue,
                tasksDone: (m.tasks?.isEmpty ?? true) ? nil : m.tasks!.filter { $0.effectiveState == "done" }.count,
                tasksTotal: (m.tasks?.isEmpty ?? true) ? nil : m.tasks!.count, due: m.due, priority: m.priority,
                campaign: m.campaign, campaignDue: m.campaign.flatMap { campaignDue[$0] })
            c.pinned = m.pinned
            c.step = m.step
            return c
        }
    }
    static func boardTasks(project: String, missions: [RoadmapMission]) -> [String: [RoadmapTask]] {
        var out: [String: [RoadmapTask]] = [:]
        for c in boardCards(project: project, missions: missions) {
            if let t = missions[c.index - 1].tasks, !t.isEmpty { out[c.id] = t }
        }
        return out
    }
    /// The Plan card id (`project<TAB>durableID-or-ordinal`) for a stored index.
    static func boardID(project: String, missions: [RoadmapMission], index: Int) -> String? {
        guard missions.indices.contains(index) else { return nil }
        return "\(project)\t\(missions[index].stableID ?? String(index + 1))"
    }
    static func missionIndex(boardID: String, project: String, missions: [RoadmapMission]) -> Int? {
        guard let parsed = CommandemRoadmapBoard.parseID(boardID), parsed.project == project || true else { return nil }
        let key = boardID.split(separator: "\t", maxSplits: 1).last.map(String.init) ?? ""
        if let i = missions.firstIndex(where: { $0.stableID == key }) { return i }
        if let n = Int(key), missions.indices.contains(n - 1) { return n - 1 }
        return nil
    }

    /// The project-only sections of the details panel, for the selected Mission:
    /// the same checklist, history, campaign, trust and design code the old row used.
    private func projectExtras(_ card: CommandemRoadmapBoard.Mission) -> AnyView {
        guard let idx = Self.missionIndex(boardID: card.id, project: project, missions: missions) else {
            return AnyView(EmptyView())
        }
        return AnyView(VStack(alignment: .leading, spacing: Space.sm) {
            Text("TASKS").font(.caption2).fontWeight(.semibold).foregroundStyle(.tertiary)
            taskList(idx, panel: true)
            Divider()
            commentList(idx, panel: true)
            if !campaigns.isEmpty {
                HStack(spacing: Space.sm) {
                    Text("Supports campaign").font(.caption).foregroundStyle(.secondary)
                    supportsChip(idx)
                }
            }
            if let step = missions[idx].step {
                // The panel is for ONE Mission, so the word and how it is
                // known are shown, not left to a hover. Both strings are
                // Go's (trust_label, known_by); the cap bounds the layout.
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: Space.sm) {
                        Text("Trust").font(.caption).foregroundStyle(.secondary)
                        trustChip(idx)
                        Text(TrustGlyph.label(for: step.trust, goLabel: step.trust_label)).font(.caption)
                    }
                    if let known = step.known_by, !known.isEmpty {
                        Text("How it is known: " + String(known.prefix(TrustGlyph.knownByDisplayCap)))
                            .font(.caption2).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                    }
                }
            }
            if let sync = Self.missionSyncLabel(missions[idx]) {
                Text(sync).font(.caption2).foregroundStyle(.tertiary)
                    .help(Self.missionSyncHelp(missions[idx]))
            }
            designSection(idx)
        })
    }

    /// The News tab's page (Mission: m-6719091c, Phase B). Deliberately NOT
    /// routed through `body_`/its ScrollView: ProjectNewsRegion's document
    /// is backed by a REAL AppKit NSScrollView with its own internal
    /// scroller (ProjectNewsDocumentView), and it wants a FLEXIBLE last-
    /// child height (`fillsViewport: true`) to fill whatever the tab gets.
    /// A SwiftUI ScrollView's content must report an INTRINSIC height to be
    /// scrollable at all -- `.frame(maxHeight: .infinity)` inside one is an
    /// ill-posed layout question, exactly the class of ambiguous-height
    /// recursion this file's render-doctrine comments already catalog at
    /// length for the Missions/Campaigns path. A plain, non-scrolling
    /// VStack with one flexible last child is the correct shape instead;
    /// News owns the whole remaining pane height, with its own independent
    /// AppKit scroller underneath (the "a scrolled region renders as a
    /// document, never a stack of composed rows" doctrine, applied to the
    /// CONTAINER this time, not just the content).
    @ViewBuilder private var newsPage: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: Space.sm) { summaryAndTabBar }
                .padding(14)
            if Self.section("news") {
                ProjectNewsRegion(project: project, executable: model.commandemPath,
                    // A generous fixed hint, not a live measurement: this
                    // comfortably exceeds ProjectNewsCard.chromeHeight (66)
                    // + ProjectNewsSessions.newsRowLimit (20) *
                    // ProjectNewsCard.rowHeight (32) = 706, so `maxRows`
                    // always saturates to the real cap regardless of the
                    // tab's actual on-screen height -- `fillsViewport: true`
                    // below is what actually sizes the FRAME; this value
                    // only sizes the row BUDGET requested from the reader.
                    height: 900, configuration: newsConfiguration, fillsViewport: true)
                    .padding(.horizontal, 14)
                    .padding(.bottom, 14)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var noManifestView: some View {
        VStack(spacing: Space.sm) {
            Image(systemName: "map").font(.largeTitle).foregroundStyle(.secondary)
            Text("No commandem.toml yet").font(.headline)
            Text("A roadmap lives in the project's commandem.toml. Run `commandem init` in the project to start one.")
                .font(.caption).foregroundStyle(.secondary).multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity).padding(Space.xl)
    }

    private var body_: some View {
        // LAZY, and this level is the one that matters. missionList below is
        // already a LazyVStack with a row cap -- and the app still froze here
        // (99% CPU, pane=detail:Roadmap, live sample naming this ScrollView
        // chain). The reason: laziness is defeated by ANY non-lazy ancestor,
        // and a plain VStack sat right here, between the ScrollView and that
        // LazyVStack. A plain VStack reports intrinsic height, so it demanded
        // the full size of every child -- forcing the "lazy" list underneath
        // to materialize all of its rows anyway. The cap bounded the row
        // COUNT while this ancestor kept re-laying out everything each pass.
        //
        // The rule, now learned twice (see missionList's own note): a lazy
        // container is not a bound unless the whole chain above it is lazy
        // too. Check the ancestors, not just the list.
        Self.bodyStack {
            summaryAndTabBar
            // Missions | Campaigns tab-scoped content. A plain if/else, not a
            // switch over CaseIterable: News (Mission: m-6719091c) bypasses
            // body_ entirely -- see `newsPage` and `content`'s own dispatch
            // -- because its document wants a flexible-height last child,
            // which is structurally wrong inside THIS function's ScrollView
            // (a ScrollView's content must report an intrinsic height; see
            // newsPage's doc comment). body_ therefore only ever renders
            // for .missions/.campaigns, so two branches remain correct here.
            if selectedTab == .campaigns {
                if Self.section("campaigns") { campaignsSection.id(Self.campaignsAnchor) }
            } else {
                if Self.section("missions") { missionList }
                if Self.section("doc") { docCompanion }
            }
        }
        .padding(14)
        // In-content layout-pass beacon (the 08:10Z coverage gap): the
        // roadmap pane is the split default since mission 167, and without a
        // beacon site its wedge lines read layout=+0/s even when roadmap
        // layout is iterating -- indistinguishable from pure starvation.
        // Inside the scroll content by construction (see LayoutBeaconProbe).
        .background(LayoutBeaconProbe())
        // Both sheets are reachable from EITHER tab (a campaign row's "in
        // flight" mission link opens MissionDetailSheet; a mission row's own
        // "supports campaign" chip opens CampaignDetailSheet), so they are
        // attached here -- always mounted -- rather than inside campaignsSection
        // the way they were before the tab split (where a mission-triggered
        // detailMission sheet would have silently stopped working while the
        // Missions tab, not campaignsSection, was on screen).
        .sheet(item: $detailMission) { ref in
            MissionDetailSheet(
                mission: missions[min(ref.index, max(0, missions.count - 1))],
                index: ref.index,
                campaigns: campaigns,
                project: project,
                commandemPath: model.commandemPath,
                localCommentCount: missionCommentTarget(ref.index).map { localCommentCounts[$0] } ?? 0,
                onOpenLocalComments: {
                    let target = missionCommentTarget(ref.index)
                    detailMission = nil
                    DispatchQueue.main.async { localCommentTarget = target }
                },
                onWorkOnIt: { detailMission = nil; sendToChat(missionPrompt(ref.index)) },
                onLaunch: {
                    detailMission = nil
                    DispatchQueue.main.async { openLaunchCard(ref.index) }
                },
                onClose: { detailMission = nil },
                onTasksChanged: { Task { await reload() } })
        }
        .sheet(item: $launchMission) { ref in
            // Resolve by the Mission's stable id, never by list position: if the
            // list reordered, the header and the launched Mission must still agree.
            if let i = missions.firstIndex(where: { $0.stableID != nil && $0.stableID == ref.stableID }) {
                MissionLaunchHost(
                    project: project, missionID: ref.stableID, commandemPath: model.commandemPath,
                    missionTitle: missions[i].title,
                    onClose: { launchMission = nil })
            } else {
                VStack(spacing: Space.md) {
                    Text("This Mission is no longer in the roadmap.")
                    Button("Close") { launchMission = nil }
                }
                .padding(Space.xl)
            }
        }
        .sheet(item: $detailCampaign) { ref in
            CampaignDetailSheet(
                campaign: campaigns[min(ref.index, max(0, campaigns.count - 1))],
                index: ref.index,
                missions: missions,
                localCommentCount: campaignCommentTarget(ref.index).map { localCommentCounts[$0] } ?? 0,
                onOpenLocalComments: {
                    let target = campaignCommentTarget(ref.index)
                    detailCampaign = nil
                    DispatchQueue.main.async { localCommentTarget = target }
                },
                onSaveWhy: { why in Task { await setCampaignWhy(ref.index, why) } },
                onSaveDue: { due in Task { await setCampaignDue(ref.index, due) } },
                onOpenMission: { i in
                    detailCampaign = nil
                    // A campaign's mission link used to only set selectedOpen
                    // (the inline in-list expand toggle), which does nothing
                    // useful once the campaign sheet that triggered it is
                    // already gone -- it read as "clicking a mission does
                    // nothing". Open the actual MissionDetailSheet, same as
                    // the main roadmap document's "pdetail" links do.
                    guard i >= 0, i < missions.count else { return }
                    selectedOpen = i
                    selectTab(.missions)
                    detailMission = MissionRef(index: i, stableID: missions[i].stableID)
                },
                onClose: { detailCampaign = nil })
        }
    }

    /// The badge count for one tab's label -- only News ever carries one
    /// today (Mission: m-6719091c). previewNewsUnreadCount overrides the
    /// live-refreshed newsUnreadCount when set, so a snapshot is
    /// deterministic regardless of ambient CLI/UserDefaults state.
    private func badgeCount(for tab: RoadmapTab) -> Int {
        guard tab == .news else { return 0 }
        return previewNewsUnreadCount ?? newsUnreadCount
    }

    // MARK: proactive next action (with one-tap dispatch to chat)

    @ViewBuilder private var nextActionBanner: some View {
        let selectedTitle = selectedOpen.flatMap { missions.indices.contains($0) ? missions[$0].title : nil }
        if !PlanNextLine.hidden(nextAction: nextAction, selectedTitle: selectedTitle) {
            Self.maybeEquatable(RoadmapNextActionRow(nextAction: nextAction, project: project,
                                                     onWork: { sendToChat($0) }))
        }
    }

    // MARK: campaigns (the roadmap's backbone -- the goals missions roll up to)
    //
    // AFFORDANCE LEDGER (coordinator fix, written before the code below, per
    // CLAUDE.md's render doctrine: "write the affordance ledger before the
    // code -- what stays per row, what moves to link runs -- and what is
    // lost"). This reverts the regression from the Missions|Campaigns tabs
    // landing (2cb56b57a), which swapped the memoized campaigns DOCUMENT
    // (DocMemo site "campaigns": DecoratedDocInlineView + campaignsDoc +
    // campaignsKey + onLink) for per-row CampaignTabRowView SwiftUI rows --
    // the exact "composed rows over a scrolled region" shape CLAUDE.md's
    // doctrine forbids, and the shape that froze THIS pane before (the
    // reason it became a document in the first place). DocMemoCallSiteGuardTests
    // caught the dropped call site (expected 4, found 3).
    //
    //   | affordance              | document (restored)         | rows (regression) | after this fix |
    //   |-------------------------|------------------------------|--------------------|-----------------|
    //   | cycle status (click)    | link "mstatus"               | Button             | RESTORED (link) |
    //   | status set (right-click)| contextMenuItems (Pin only)  | contextMenu (full) | RESTORED (doc's original Pin-only menu; the row-era's direct-status-pick menu is dropped -- it was never in the document and isn't part of the instructed restoration) |
    //   | open detail (title)     | link "mdetail"                | Button             | RESTORED (link) |
    //   | comments thread         | link "localcommentcampaign"  | DROPPED entirely   | RESTORED (link) -- the rows never had a comment affordance at all |
    //   | work in chat            | link "mchat"                  | Button             | RESTORED (link) |
    //   | pin glyph + discovery   | link "mpin" + contextMenuItems| Button (always on) | RESTORED (link + context menu) |
    //   | remove (x)              | link "mrm"                    | Button             | RESTORED (link) |
    //   | in-flight "now" link    | link commandem://mission/N    | Button->sheet      | RESTORED (link), PLUS now calls selectTab(.missions) via select(_:) -- tabs did not exist when this link was first written, so clicking it while on the Campaigns tab silently did nothing until this fix |
    //   | theater (NEW)           | n/a (field didn't exist)      | plain Text row     | NEW: a plain (non-link) text run under "why", DiffDoc-precedent style -- informational, shown only when present |
    //   | View in Missions (NEW)  | n/a                            | Button             | NEW: a link run ("mviewmissions") -> jumpToMissionsFiltered, DiffDoc precedent for turning a per-row button into a document link run |
    //   | add a campaign          | ClickToAddField (view)        | ClickToAddField    | UNCHANGED (stays a view -- you type into it) |
    //   | delete confirm banner   | HStack (view)                 | HStack             | UNCHANGED (stays a view -- it has its own Buttons) |
    //
    // CampaignTabRow/CampaignTabRowView (the regression's row model + view)
    // are deleted outright, not left as dead code beside the restored
    // document -- see RoadmapTabs.swift. RoadmapTab/RoadmapTabPrefs (the
    // actual tabs + per-project memory feature) are UNCHANGED; only the
    // Campaigns tab's CONTENT reverts to the document.
    @ViewBuilder private var campaignsSection: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Campaigns").font(.headline)
            if campaigns.isEmpty {
                Text("No campaigns yet. Add one to group missions around a shared outcome.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            // ONE document instead of N cards (see campaignsDoc). The
            // add-field below stays a view because you type into it.
            DecoratedDocInlineView(
                text: DocMemo.doc(Self.memoSite(project: project,
                                               document: "campaigns"),
                                  key: Self.campaignsKey(generation: dataGen,
                                                         campaigns: campaigns,
                                                         display: campaignDisplay)) {
                    Self.campaignsDoc(campaigns: campaigns,
                                       display: campaignDisplay,
                                       missions: missions,
                                       localCommentCounts: localCommentCounts.counts)
                },
                onLink: { url in
                    guard url.scheme == "commandem" else { return false }
                    let parts = url.pathComponents.filter { $0 != "/" }
                    guard let a = Int(parts.first ?? "") else { return true }
                    switch url.host {
                    case "mstatus":
                        if a < campaigns.count {
                            Task { await setCampaignStatus(a, nextStatus(after: campaigns[a].status ?? "next")) }
                        }
                    case "mchat":
                        if a < campaigns.count { sendToChat(campaignPrompt(campaigns[a])) }
                    case "mdetail":
                        if a < campaigns.count { detailCampaign = CampaignRef(index: a) }
                    case "localcommentcampaign":
                        openLocalComments(kind: .campaign, index: a)
                    case "mrm":
                        pendingDeleteCampaign = a
                    case "mpin":
                        if a < campaigns.count { Task { await togglePinCampaign(a) } }
                    case "mviewmissions":
                        // NEW link run (the spec's "jump to Missions filtered to
                        // this campaign"), reusing the same clean seam the
                        // row-era's onViewInMissions used.
                        if a < campaigns.count { jumpToMissionsFiltered(byCampaignTitle: campaigns[a].title) }
                    case "mission", "phase": // legacy deep-link host
                        // Tabs did not exist when this link was written, so it
                        // only ever set selectedOpen (visible because missions
                        // rendered in the SAME scroll region). Now that
                        // Missions is a separate tab, route through select(_:)
                        // so it also switches tabs and scrolls into view --
                        // otherwise clicking an in-flight mission while on the
                        // Campaigns tab would silently do nothing.
                        select(a)
                    default:
                        return false
                    }
                    return true
                },
                contextMenuAttr: DocDecor.itemIndexAttr,
                contextMenuScope: RoadmapCommentsContextMenu.Scope(project: project, kind: .campaign),
                contextMenuItems: { value in
                    // docs/design-roadmap-pin-sort.md (coordinator review):
                    // the discovery path for Pin on an unpinned campaign.
                    guard let mi = value as? Int, campaigns.indices.contains(mi) else { return [] }
                    let pinned = campaigns[mi].pinned ?? false
                    let comments = RoadmapCommentsContextMenu.items(target: campaignCommentTarget(mi)) { target in
                        guard loadedProject == target.project, loadFence.activeProject == target.project else { return }
                        openLocalComments(target)
                    }
                    return comments + [(pinned ? "Unpin" : "Pin", { Task { await togglePinCampaign(mi) } })]
                })
            if let del = pendingDeleteCampaign, del < campaigns.count {
                HStack(spacing: Space.sm) {
                    Text("Remove Campaign C\(del + 1)? Its missions become unaligned, not deleted.")
                        .font(.caption)
                    Button("Remove", role: .destructive) {
                        let i = del
                        pendingDeleteCampaign = nil
                        Task { await removeCampaign(i) }
                    }
                    .buttonStyle(.borderless).font(.caption)
                    Button("Cancel") { pendingDeleteCampaign = nil }
                        .buttonStyle(.borderless).font(.caption)
                }
                .padding(6)
                .background(RoundedRectangle(cornerRadius: Radius.sm)
                    .fill(StatusPalette.bad.opacity(0.12)))
            }
            ClickToAddField(placeholder: "Add a campaign…", text: $newCampaign,
                            disabled: busy) { Task { await addCampaign() } }
                .padding(.top, 2)
        }
    }

    /// Memoized RoadmapPulse. Same reasoning as the documents: derived from
    /// the whole roadmap, changes only when the roadmap does.
    static func memoPulse(missions: [RoadmapMission],
                          campaigns: [RoadmapCampaign]) -> RoadmapPulse {
        let key = docKey(missions: missions, campaigns: campaigns, order: [], selected: nil)
        lockPulse.lock(); defer { lockPulse.unlock() }
        if cachedPulseKey == key, let p = cachedPulse { return p }
        let p = RoadmapPulse.compute(missions: missions, campaigns: campaigns)
        cachedPulseKey = key; cachedPulse = p
        return p
    }
    private static let lockPulse = NSLock()
    private static var cachedPulseKey: Int?
    private static var cachedPulse: RoadmapPulse?

    /// Which piece of the open-mission editor a document belongs to.
    ///
    /// The editor renders as up to three pieces -- a document for the missions
    /// ABOVE the selected one, the live editable row, a document for the ones
    /// BELOW -- and both documents used to go through DocMemo under the SAME
    /// site with a key that did not distinguish them. DocMemo holds one entry
    /// per site by design, so head cached and tail then "hit" and got HEAD'S
    /// document back: the missions above the selection rendered twice and the
    /// ones below vanished. Invisible to DocMemoTests, which correctly proves
    /// the memo does what it says -- the defect was in the KEY.
    enum EditorSlot: Int { case head = 0, tail = 1 }

    static func editorSite(slot: EditorSlot) -> String {
        slot == .head ? "roadmap.editor.head" : "roadmap.editor.tail"
    }

    static func editorKey(generation: Int, selected: Int?, slot: EditorSlot,
                          count: Int, identity: Int = 0) -> Int {
        // The slot rides in the variant as well as the site, so a future
        // refactor that unifies the sites cannot silently re-introduce the
        // collision. `count` is the segment's mission count: "Show N more open
        // missions" grows the slice WITHOUT touching generation or selection,
        // and without the count in the key the memo returned the shorter
        // cached document -- the click did nothing (owner report 2026-09-13;
        // the done path's cap-in-key comment states the rule this missed).
        // `identity` is the segment's index order. Mission search (2026-10-10)
        // filters the order without touching generation, selection or --
        // for two equal-size result sets -- count, so without it the memo
        // returned the PREVIOUS search's document (found by codex@89402be6's
        // read-only review).
        genKey(generation, 2 + slot.rawValue,
               (((selected ?? -1) &* 2 &+ slot.rawValue) &* 1023 &+ count) &* 31 &+ identity)
    }

    /// The done document's memo key. The order rides in the key for the same
    /// reason as editorKey's identity: a search changes which missions the
    /// document shows without changing generation, cap or focus.
    static func doneDocKey(generation: Int, cap: Int, focusedDone: Int?, order: [Int]) -> Int {
        genKey(generation, 3, genKey(cap, 4, genKey(focusedDone ?? -1, 5, order.hashValue)))
    }

    /// Memoized workflowSplit.
    ///
    /// It walks EVERY mission to bucket interactive-vs-done, and it was being
    /// called from the body on every published change -- 180 missions of work
    /// for a partition that only moves when the roadmap does. Measured in the
    /// companion slot, the `missions` section cost ~896us with its header and
    /// open segment masked off, and this was the walk inside it. Same
    /// reasoning as memoPulse and the document memos: derived from the whole
    /// roadmap, so it is maintained on write rather than recomputed on read.
    static func memoSplit(_ missions: [RoadmapMission]) -> (interactive: [Int], done: [Int]) {
        let key = docKey(missions: missions, campaigns: [], order: [], selected: nil)
        lockSplit.lock(); defer { lockSplit.unlock() }
        if cachedSplitKey == key, let v = cachedSplit { return v }
        let v = workflowSplit(missions)
        cachedSplitKey = key; cachedSplit = v
        return v
    }
    private static let lockSplit = NSLock()

    /// A Mission's RoadmapSortMenu.SortKey (docs/design-roadmap-pin-sort.md):
    /// pinned-first, then by the chosen sort mode. Not memoized separately --
    /// it runs over the already-memoized memoSplit output, so the cost is
    /// one more O(n log n) pass over a handful of ints, not a second walk of
    /// every mission's fields.
    static func missionSortKey(_ missions: [RoadmapMission]) -> (Int) -> RoadmapSortMenu.SortKey {
        { i in
            guard missions.indices.contains(i) else { return RoadmapSortMenu.SortKey() }
            let m = missions[i]
            return RoadmapSortMenu.SortKey(pinned: m.pinned ?? false, priority: m.priority,
                                            due: m.due, stepIndex: m.step?.step_index,
                                            updatedAt: m.comments?.last?.at)
        }
    }

    /// `memoSplit`, reordered by `mode` -- pinned Missions float to the top
    /// of EACH of the two existing sections (interactive/done) rather than
    /// introducing a third cross-cutting section, keeping the open/done
    /// architecture (and its render-doctrine-mandated document rendering)
    /// unchanged. `.workflow` reproduces `memoSplit`'s own order exactly.
    static func sortedSplit(_ missions: [RoadmapMission], mode: RoadmapSortMode) -> (interactive: [Int], done: [Int]) {
        let base = memoSplit(missions)
        guard mode != .workflow else { return base }
        let keys = missionSortKey(missions)
        return (RoadmapSortMenu.orderedIndices(base.interactive, keys: keys, mode: mode),
                RoadmapSortMenu.orderedIndices(base.done, keys: keys, mode: mode))
    }
    private static var cachedSplitKey: Int?
    private static var cachedSplit: (interactive: [Int], done: [Int])?

    /// The O(1) memo key: data generation + a site tag + one variant input.
    ///
    /// Cheaper than hashing content, and correct for the same reason a
    /// database index is: the writer maintains it. `variant` carries anything
    /// that changes the OUTPUT without changing the DATA (the selected mission,
    /// which splices a live row into the document).
    static func genKey(_ generation: Int, _ site: Int, _ variant: Int) -> Int {
        var h = Hasher()
        h.combine(generation); h.combine(site); h.combine(variant)
        return h.finalize()
    }

    /// `campaignsDoc`'s memo key (found while verifying docs/design-roadmap-
    /// pin-sort.md's pin glyph, 2026-10-22): the call site used to pass a
    /// bare `genKey(dataGen, 1, 0)` -- generation only, no identity term at
    /// all. `memoSite` is keyed by PROJECT NAME, and `DocMemo.cache` is a
    /// process-global dictionary, so two separately-mounted RoadmapViews for
    /// the same project name (a real case in the snapshot harness, which
    /// renders many fixtures under "Commandem" in one process; also possible
    /// for a project a user has open in more than one window/workbench) both
    /// resolve to generation 0 on first mount and therefore the SAME key --
    /// whichever one builds first wins the cache, and the second's campaigns
    /// (silently) render the FIRST one's content. This is the exact collision
    /// class `editorKey`'s own doc comment already names for missions
    /// (`count`/`identity`), just never closed for campaigns. Hashing the
    /// actual campaigns + display order closes it the same way: content-
    /// sensitive, not merely generation-sensitive.
    static func campaignsKey(generation: Int, campaigns: [RoadmapCampaign], display: [Int]) -> Int {
        var h = Hasher()
        h.combine(generation); h.combine(campaigns); h.combine(display)
        return h.finalize()
    }

    /// A process-global DocMemo entry must also carry the project identity.
    ///
    /// Each RoadmapView owns a local `dataGen` that starts at zero. Without a
    /// project namespace, a newly mounted Sampleform view can reach generation 2
    /// and hit the document cached by an earlier Pathem view at generation 2.
    /// The arrays are then correct while the rendered campaigns belong to the
    /// other project. Length-prefix the name so arbitrary project/document
    /// strings cannot produce the same site by separator ambiguity.
    static func memoSite(project: String, document: String) -> String {
        "roadmap.\(project.utf8.count):\(project).\(document)"
    }

    /// A content key for the document memos.
    ///
    /// Covers everything the builders READ, because a missed input shows up as
    /// a stale document rather than a crash: each mission's identity fields, its
    /// tasks' states, the ordering, the selection, and the campaign fields.
    static func docKey(missions: [RoadmapMission], campaigns: [RoadmapCampaign],
                       order: [Int], selected: Int?, extra: Int = 0) -> Int {
        var h = Hasher()
        h.combine(extra)
        h.combine(selected ?? -1)
        h.combine(order)
        for p in missions {
            h.combine(p.title); h.combine(p.status)
            h.combine(p.note ?? ""); h.combine(p.campaign ?? "")
            h.combine(p.due ?? ""); h.combine(p.issue ?? 0)
            h.combine(p.sync_hash ?? ""); h.combine(p.synced_at ?? "")
            h.combine(p.comments?.count ?? 0) // so the comment-count badge refreshes
            for t in p.tasks ?? [] { h.combine(t.title); h.combine(t.effectiveState) }
        }
        for m in campaigns {
            h.combine(m.title); h.combine(m.status ?? ""); h.combine(m.why ?? "")
            h.combine(m.due ?? ""); h.combine(m.missions_done ?? -1); h.combine(m.missions_total ?? -1)
        }
        return h.finalize()
    }

    /// The campaigns, as ONE decorated document instead of N SwiftUI cards.
    ///
    /// The mission LIST became a document long ago (40.5x); this is the biggest
    /// remaining piece of chrome around it, and it was already card-shaped --
    /// a status pill, a title, a progress bar, a note, and two per-row
    /// buttons. Every one of those has a document equivalent that costs
    /// nothing to lay out: pills, bars and cards are painted in
    /// drawBackground, and buttons become link runs, exactly as the mission
    /// actions did.
    ///
    /// What stays a VIEW is what genuinely needs to be one: the "Add a
    /// campaign" field, because you type into it.
    static func campaignsDoc(campaigns: [RoadmapCampaign], display: [Int],
                              missions: [RoadmapMission],
                              localCommentCounts: [String: Int] = [:]) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let small = NSFont.systemFont(ofSize: 10)

        func run(_ s: String, _ f: NSFont, _ c: NSColor, link: URL? = nil) -> NSAttributedString {
            var a: [NSAttributedString.Key: Any] = [.font: f, .foregroundColor: c]
            if let link { a[.link] = link }
            if s.contains(ConversationLanguage.workInChat) { a[.toolTip] = MissionChatDraft.note }
            return NSAttributedString(string: s, attributes: a)
        }

        for mi in display {
            guard mi >= 0, mi < campaigns.count else { continue }
            let m = campaigns[mi]
            let st = m.status ?? "next"
            let tint = statusNSColor(st)
            let done = m.missions_done ?? 0, total = m.missions_total ?? 0
            let cardStart = out.length

            let pill = NSMutableAttributedString(
                attributedString: DocDecor.pill(st.uppercased(), fill: tint,
                                                textColor: st == "later" ? .labelColor : .white))
            pill.addAttribute(.link, value: glanceLink("mstatus", mi),
                              range: NSRange(location: 0, length: pill.length))
            out.append(pill)
            out.append(run("  C\(mi + 1)", .systemFont(ofSize: 10, weight: .bold),
                           .controlAccentColor))
            // The TITLE opens the campaign DETAIL (owner: "if i double click on
            // a campaign ... view all of the missions associated with it,
            // completed missions associated with it, and a lot more detail").
            // A link run, so it costs one attribute and no layout -- and it is a
            // SINGLE click, because a document link is already a discoverable
            // affordance where a double-click on text is not.
            out.append(run("  " + String(m.title.prefix(90))
                           + (m.title.count > 90 ? "\u{2026}" : ""),
                           .systemFont(ofSize: 12, weight: .semibold), .labelColor,
                           link: glanceLink("mdetail", mi)))
            if total > 0 {
                out.append(run("   \(done)/\(total)", small, .tertiaryLabelColor))
            }
            // Embedded manifest comments are immutable roadmap history. Give
            // them history language so they cannot be mistaken for the native,
            // editable Comments thread beside them.
            if let cs = m.comments, !cs.isEmpty {
                out.append(run("  History \(cs.count)", small, .tertiaryLabelColor,
                               link: glanceLink("mdetail", mi)))
            }
            if let id = m.stableID {
                let count = localCommentCounts["campaign:\(id)"] ?? 0
                out.append(run("  Comments \(count)", small, .controlAccentColor,
                               link: glanceLink("localcommentcampaign", mi)))
            }
            out.append(run("  \(ConversationLanguage.workInChat)", small, .tertiaryLabelColor,
                           link: glanceLink("mchat", mi)))
            // Pin (docs/design-roadmap-pin-sort.md; revised TWICE per
            // coordinator review, 2026-10-22) -- see editorDoc's matching
            // comment for the full conviction: an SF-Symbol attachment here
            // was the OTHER half of the measured-height collapse that let
            // "Done" overlap the open Missions, so this now uses the same
            // plain-Unicode-star pattern, shown ONLY when pinned. An
            // unpinned campaign still gets Pin via the card's right-click
            // menu (itemIndexAttr, tagged below).
            let pinned = m.pinned ?? false
            if pinned {
                out.append(run("  \u{2605}", small, .controlAccentColor, link: glanceLink("mpin", mi)))
            }
            out.append(run("  \u{00D7}", small, .tertiaryLabelColor,
                           link: glanceLink("mrm", mi)))
            out.append(NSAttributedString(string: "\n"))

            if total > 0 {
                out.append(DocDecor.bar(CGFloat(done) / CGFloat(max(1, total)), tint: tint, width: 30))
                out.append(NSAttributedString(string: "\n"))
            }
            if let why = m.why, !why.isEmpty {
                out.append(run(String(why.prefix(160)) + (why.count > 160 ? "\u{2026}" : ""),
                               small, .secondaryLabelColor))
                out.append(NSAttributedString(string: "\n"))
            }
            // Theater (registry.Campaign.Theater), when present -- informational,
            // not a link run: there is nowhere useful to jump to from a theater
            // name on this card (the theater rollup lives on the Plan board, not
            // here), so this is plain text like `why`, not a clickable affordance.
            if let theater = m.theater, !theater.isEmpty {
                out.append(run("Theater: " + theater, small, .tertiaryLabelColor))
                out.append(NSAttributedString(string: "\n"))
            }
            let mine = missions.enumerated().filter {
                ($0.element.campaign ?? "") == m.title && $0.element.status != "done"
            }
            let now = mine.filter { $0.element.status == "now" }
            for item in now.prefix(3) {
                out.append(run("   \u{25CF} " + String(item.element.title.prefix(70))
                               + (item.element.title.count > 70 ? "\u{2026}" : ""),
                               small, .secondaryLabelColor,
                               link: URL(string: "commandem://mission/\(item.offset)")!))
                out.append(NSAttributedString(string: "\n"))
            }
            if mine.count > now.count {
                out.append(run("   \(mine.count - now.count) queued", small, .tertiaryLabelColor))
                out.append(NSAttributedString(string: "\n"))
            }
            // "View in Missions" (NEW, DiffDoc precedent: a per-row button
            // becomes a link run): switches to the Missions tab filtered to
            // this campaign's own missions, via jumpToMissionsFiltered's
            // existing search-based seam (RoadmapView.missionMatches already
            // matches a query against `m.campaign`). Always offered, even
            // with nothing in flight -- an empty filtered list is itself a
            // real answer ("nothing is aligned to this campaign yet").
            out.append(run("   View in Missions", small, .controlAccentColor,
                           link: glanceLink("mviewmissions", mi)))
            out.append(NSAttributedString(string: "\n"))

            // Indent the card's CONTENT clear of its leading stripe, applied
            // across the whole card range because a paragraph takes its style
            // from its first character (the pill) -- the same TextKit fact the
            // glance's wrapped titles taught, applied before it could bite
            // twice.
            let cardPara = NSMutableParagraphStyle()
            cardPara.firstLineHeadIndent = 8
            cardPara.headIndent = 8
            cardPara.paragraphSpacing = 2
            out.addAttribute(.paragraphStyle, value: cardPara,
                             range: NSRange(location: cardStart, length: out.length - cardStart))
            out.addAttribute(DocDecor.cardAttr,
                             value: CardDecoration(
                                fill: NSColor.adaptive(.textBackgroundColor, alpha: 0.45),
                                stroke: NSColor.adaptive(.separatorColor, alpha: 0.5),
                                edge: tint),
                             range: NSRange(location: cardStart, length: out.length - cardStart))
            // Right-click Pin/Unpin (docs/design-roadmap-pin-sort.md): see
            // editorDoc's matching comment -- the discovery path for an
            // unpinned campaign, which shows no always-visible glyph.
            out.addAttribute(DocDecor.itemIndexAttr, value: mi,
                             range: NSRange(location: cardStart, length: out.length - cardStart))
            out.append(NSAttributedString(string: "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 7),
            ]))
        }
        return out
    }

    // campaignDisplay orders campaign indices by workflow status (now -> next
    // -> later -> done), keeping the stored index so `--set-campaign N` addresses
    // the right one.
    private var campaignDisplay: [Int] {
        campaigns.indices.sorted {
            let ra = statuses.firstIndex(of: campaigns[$0].status ?? "") ?? statuses.count
            let rb = statuses.firstIndex(of: campaigns[$1].status ?? "") ?? statuses.count
            return ra != rb ? ra < rb : $0 < $1
        }
    }

    // docCompanion renders the project's ROADMAP.md read-only, collapsed by
    // default so it never crowds the editable missions. This is the "bridge both":
    // editing the markdown roadmap (in the repo or by an agent) shows up here.
    @ViewBuilder private var docCompanion: some View {
        if let doc {
            DisclosureGroup(isExpanded: $docExpanded) {
                // Build the heavy MarkdownText (100+ nodes for a 10-18KB doc)
                // ONLY when expanded. A DisclosureGroup evaluates its content
                // builder even while collapsed, so this view is otherwise
                // reconstructed on every parent re-render -- and RoadmapView is
                // the DEFAULT second pane that re-renders on each stream tick.
                if docExpanded {
                    MarkdownText(text: doc.content)
                        .linkOpenRouted(flash: { model.flash($0) })
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.top, 6)
                }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "doc.text")
                    Text(doc.path).font(.caption.bold())
                    Text("read-only").font(.caption2).foregroundStyle(.tertiary)
                    Spacer()
                }
            }
            .padding(10)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                           in: RoundedRectangle(cornerRadius: Radius.md))
        }
    }

    // MARK: engineering-health strip

    // Internal for the synthetic composer/card paint comparison; production
    // and verification use this exact view rather than duplicating its style.
    /// ONE line (13 section 2: "Health: one line only when failing"). The call
    /// site mounts it only when a check is failing; the passing paint stays for
    /// the surface tests.
    func healthStrip(_ h: HealthSummary) -> some View {
        HStack(spacing: Space.sm) {
            Text(h.grade).font(.callout.bold().monospaced())
                .foregroundStyle(h.gradeColor)
                .frame(width: 28, height: 22)
                .background(h.gradeColor.opacity(0.14), in: RoundedRectangle(cornerRadius: Radius.sm))
            Text("Engineering health \u{00B7} \(h.passed)/\(h.total) checks passing")
                .font(.caption).foregroundStyle(.secondary).lineLimit(1).fixedSize()
            if !h.failing.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(h.failing, id: \.name) { c in
                            Text(c.label)
                                .font(.caption2)
                                .padding(.horizontal, 6).padding(.vertical, 2)
                                .background(c.warn ? Color.orange.opacity(0.16) : Color.red.opacity(0.16),
                                            in: Capsule())
                                .foregroundStyle(c.warn ? .orange : .red)
                                .help(c.message)
                        }
                    }
                }
            } else {
                Spacer(minLength: 0)
            }
        }
        .padding(.horizontal, 10).padding(.vertical, 4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.md))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("roadmap.health.surface")
    }

    // MARK: AI suggestion

    @ViewBuilder private var suggestionPanel: some View {
        if suggesting {
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text("Thinking about next steps… (LLM)").font(.caption).foregroundStyle(.secondary)
            }
        } else if let suggestion {
            VStack(alignment: .leading, spacing: Space.xs) {
                HStack {
                    Label("Suggested next steps", systemImage: "sparkles")
                        .font(.caption.bold()).foregroundStyle(.secondary)
                    Spacer()
                    Button { self.suggestion = nil } label: { Image(systemName: "xmark") }
                        .buttonStyle(.borderless).controlSize(.small).help("Dismiss")
                }
                MarkdownText(text: suggestion).linkOpenRouted(flash: { model.flash($0) }).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(10)
            .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.md))
        }
    }

    // MARK: missions

    // Open missions (now/next) always render; the long tail of done ones is
    // what the cap trims -- so the pane stays useful, not merely small.
    static let missionRowCap = 30
    /// Done missions the document paints before noting the rest.
    static let doneDocCap = 300

    /// Per-row freeform-text budgets for the ONE live composed row
    /// (`missionRow`, spliced into the document path at the selection).
    /// `commentList`'s "Cap the painted count... a read cap, like the note
    /// cap" comment capped the comment COUNT (12) but never the per-comment
    /// TEXT -- the exact "a read cap is NOT a render cap" gap already fixed
    /// for the title and note fields (mission 147) and for the open-doc
    /// task line (.prefix(120), openDocText). Confirmed against the live
    /// roadmap (2026-10-14): 851 missions, 1657 comments, longest 8293
    /// chars, several >3000 -- an unbounded Text that size sits inside the
    /// StackLayout/explicitAlignment recursion "THE RULE" describes, and
    /// the composed row (unlike doneDocText/openDocText) pays that cost on
    /// every alignment-guide pass, not once. Mirrors the note cap (400) and
    /// the doc-task cap (120) so all four per-row text fields share one
    /// discipline.
    static let commentRowTextCap = 400
    static let taskTitleRowCap = 120

    /// Pure, so the cap is testable without mounting a view (the
    /// `openDocText`/`doneDocText` precedent) -- `shown` is what the row's
    /// `Text` lays out, `truncated` says whether the full text is longer.
    static func commentRowDisplayText(_ text: String) -> (shown: String, truncated: Bool) {
        (String(DisplaySlice.head(text, cap: commentRowTextCap).shown),
         text.count > commentRowTextCap)
    }
    static func taskTitleRowDisplayText(_ title: String) -> (shown: String, truncated: Bool) {
        (String(DisplaySlice.head(title, cap: taskTitleRowCap).shown),
         title.count > taskTitleRowCap)
    }

    /// The settled-vs-live split, applied to the roadmap (2026-08-13 10:34Z
    /// field wedge; the transcript's own invention ported home): DONE missions
    /// -- the overwhelming majority of a mature roadmap, ~135 of this repo's
    /// 148 -- are SETTLED display, not interaction, so they render as ONE
    /// Text over an AttributedString (status glyph + stored number + the
    /// 280-capped title per line) instead of one stacked row each. The
    /// interactive handful (now/next/later: title edit, status cycle, task
    /// checklists, move/remove) keeps SwiftUI rows. Affordances on done
    /// missions (rename, reopen, move, remove, note expand) live behind the
    /// "Edit done missions" toggle, which restores the full row path.
    /// Case-insensitive match over what a person would search a Mission
    /// by: title, note, linked Campaign rationale, comments, stable id and tasks.
    /// filter is testable without mounting the pane.
    static func missionMatches(_ m: RoadmapMission, query: String,
                               campaigns: [RoadmapCampaign] = []) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return true }
        if m.title.localizedCaseInsensitiveContains(q) { return true }
        if m.note?.localizedCaseInsensitiveContains(q) == true { return true }
        if m.campaign?.localizedCaseInsensitiveContains(q) == true { return true }
        if m.stableID?.localizedCaseInsensitiveContains(q) == true { return true }
        if let title = m.campaign,
           campaigns.contains(where: { $0.title == title
               && $0.why?.localizedCaseInsensitiveContains(q) == true }) { return true }
        if m.comments?.contains(where: { $0.text.localizedCaseInsensitiveContains(q) }) == true { return true }
        return m.tasks?.contains { $0.title.localizedCaseInsensitiveContains(q) } == true
    }

    /// Filters both halves of the split by index, so every renderer
    /// (rows, openDocText, doneDocText) keeps indexing the full `missions`
    /// array unchanged. An empty query returns the split untouched (no
    /// per-eval scan when nobody is searching).
    static func searchFiltered(_ split: (interactive: [Int], done: [Int]),
                               missions: [RoadmapMission], query: String,
                               campaigns: [RoadmapCampaign] = [])
        -> (interactive: [Int], done: [Int]) {
        guard !query.trimmingCharacters(in: .whitespaces).isEmpty else { return split }
        let keep = { (i: Int) in missions.indices.contains(i)
            && missionMatches(missions[i], query: query, campaigns: campaigns) }
        return (split.interactive.filter(keep), split.done.filter(keep))
    }

    struct SearchResultPage {
        let interactive: [Int]
        let done: [Int]
        let page: Int
        let pages: Int
        let total: Int
        let searching: Bool
    }

    /// At most 300 combined matches per document page. All indices survive
    /// across explicit pages; ordinary browsing keeps its existing limits.
    static func searchResultPage(_ split: (interactive: [Int], done: [Int]),
                                 query: String, page: Int) -> SearchResultPage {
        let total = split.interactive.count + split.done.count
        guard !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            return SearchResultPage(interactive: split.interactive, done: split.done,
                                    page: 0, pages: 1, total: total, searching: false)
        }
        let pages = max(1, (total + doneDocCap - 1) / doneDocCap)
        let clamped = min(max(0, page), pages - 1)
        let start = clamped * doneDocCap
        let end = min(total, start + doneDocCap)
        let openCount = max(0, min(end, split.interactive.count) - start)
        let doneStart = max(0, start - split.interactive.count)
        let doneCount = max(0, end - max(start, split.interactive.count))
        return SearchResultPage(
            interactive: Array(split.interactive.dropFirst(start).prefix(openCount)),
            done: Array(split.done.reversed().dropFirst(doneStart).prefix(doneCount).reversed()),
            page: clamped, pages: pages, total: total, searching: true)
    }

    static func searchInteractiveSlice(_ order: [Int], query: String, showAll: Bool)
        -> (shown: [Int], hidden: Int) {
        interactiveSlice(order, showAll: showAll
            || !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
    }

    static func doneDisplayCap(query: String, expanded: Bool) -> Int {
        !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || expanded
            ? doneDocCap : doneRecentCap
    }

    static func workflowSplit(_ missions: [RoadmapMission]) -> (interactive: [Int], done: [Int]) {
        let order = ["now", "next", "later", "done"]
        let idx = missions.indices.sorted {
            let ra = order.firstIndex(of: missions[$0].status) ?? order.count
            let rb = order.firstIndex(of: missions[$1].status) ?? order.count
            return ra != rb ? ra < rb : $0 < $1
        }
        return (idx.filter { missions[$0].status != "done" },
                idx.filter { missions[$0].status == "done" })
    }

    /// A deep-linked completed Mission gets one live, anchored row while the
    /// rest remain a document. This is the bounded counterpart to entering the
    /// old "View details" mode, which can mount the entire archive.
    static func focusedDoneIndex(_ missions: [RoadmapMission], selected: Int?) -> Int? {
        guard let selected, missions.indices.contains(selected),
              missions[selected].status == "done" else { return nil }
        return selected
    }

    static func doneDocumentOrder(_ order: [Int], focused: Int?) -> [Int] {
        guard let focused else { return order }
        return order.filter { $0 != focused }
    }

    @ViewBuilder private var missionSearchField: some View {
        let matches = missionQuery.trimmingCharacters(in: .whitespaces).isEmpty ? nil
            : missions.filter { Self.missionMatches($0, query: missionQuery, campaigns: campaigns) }.count
        HStack(spacing: Space.sm) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
            TextField("Find mission", text: $missionQuery)
                .textFieldStyle(.plain)
                .focused($missionQueryFocused)
                .accessibilityIdentifier("roadmap.find.query")
                .onChange(of: missionQuery) { missionSearchPage = 0 }
                .onExitCommand { closeMissionSearch() }
            if let matches {
                Text(matches == 0 ? "no matches" : "\(matches) match\(matches == 1 ? "" : "es")")
                    .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
            }
            Button { closeMissionSearch() } label: { Image(systemName: "xmark") }
                .buttonStyle(.borderless)
                .foregroundStyle(.secondary)
                .help("Close search")
        }
        .font(.callout)
        .padding(.vertical, Space.xs)
        // Cmd+F arrives through FindShortcutController (a local key
        // monitor), not a view shortcut: a hidden Button here never fired.
        // Only the primary pane's Roadmap acts; the companion ignores it.
    }

    /// Show the field, then focus it on the NEXT runloop turn: the TextField
    /// does not exist until this state change renders, and focusing a field
    /// that is not mounted yet is silently dropped.
    private func openMissionSearch() {
        // Board lanes index the FULL missions array and take no filter, so a
        // search always shows the filtered List rather than an unfiltered
        // board under an active query.
        // Guarded: an @AppStorage write invalidates every defaults reader.
        if missionView != .list { missionView = .list }
        showMissionSearch = true
        DispatchQueue.main.async { missionQueryFocused = true }
    }

    private func closeMissionSearch() {
        missionQuery = ""
        missionSearchPage = 0
        showMissionSearch = false
        missionQueryFocused = false
    }

    /// The step track's characters: filled "●" through the derived step
    /// index, a small hollow bullet "◦" beyond it. Coordinator review
    /// (Mission m-fed79cd3): the original "·" (a thin middle dot, U+00B7)
    /// for an unreached step read as barely-there at a glance; "◦" (white
    /// bullet, U+25E6) stays exactly as quiet in intent (no fill = nothing
    /// earned yet) while staying a real, legible shape -- and deliberately
    /// NOT the full-size open circle "○" `TrustGlyph` uses for `unverified`,
    /// so an unreached track step never reads as the SAME mark as the
    /// unverified trust glyph sitting right next to it.
    static func missionStepTrackString(_ stepIndex: Int) -> String {
        var track = ""
        for i in 0..<MissionStepVocab.allCases.count {
            track += i <= stepIndex ? "\u{25CF}" : "\u{25E6}"
        }
        return track
    }

    /// The compact step-track + trust glyph for a document-rendered Mission
    /// row (Mission m-fed79cd3 Slice 5): a small 5-dot track (filled up to
    /// the derived step index, open beyond it) followed by ONE colored
    /// trust character -- the SAME progressive-disclosure contract as
    /// RunTimelineDoc's existing check/xmark glyphs, an AttributedString
    /// run inside the document, never a per-row SwiftUI view. Pure, so the
    /// exact characters are unit-testable without mounting a view (the
    /// `doneDocText`/`openDocText` precedent). `nil` step (an older CLI, or
    /// an un-derivable Mission with no durable id) draws nothing at all --
    /// absence of evidence is not itself a problem to flag. A `legacy`
    /// trust (a done Mission predating this project's own evidence
    /// convention) DOES draw a glyph -- the owner's 2026-10-21 decision,
    /// reversing this design's earlier "no glyph at all" -- but at
    /// `TrustGlyph`'s dimmest, lowest-weight tone of every trust state, so
    /// it reads as informational rather than a mismatch to flag.
    ///
    /// USED BY `doneDocText` (the live Done-tail document) and by
    /// `openDocText`/`openDocSegment` (kept in lockstep and unit-tested,
    /// but confirmed DEAD at runtime -- see `missionStatusRunNS`'s doc
    /// comment below for how that was found and what the actual live
    /// open-missions surface is). This run inherits the HOST Text's own
    /// `.font()` (both live call sites use `.callout`), so it is already
    /// legible at body size without an explicit per-run font.
    static func missionProgressRun(_ step: MissionStepJSON?) -> AttributedString {
        guard let step else { return AttributedString() }
        var out = AttributedString(Self.missionStepTrackString(step.step_index) + " ")
        out.foregroundColor = .secondary

        let (shape, color) = TrustGlyph.forState(step.trust_state, trust: step.trust, approved: step.check_approved ?? false)
        var glyphRun = AttributedString(TrustGlyph.character(for: shape) + " ")
        glyphRun.foregroundColor = color
        out += glyphRun
        return out
    }

    /// The Mission's state as WORDS for a document-rendered row, replacing the
    /// old five-dot track plus a bare trust glyph (owner, 2026-11-19: a "●···· ?"
    /// cluster with no explanation). Two facts, in this order: the step the work
    /// has reached (Shape, Build, Verify, Land, Done) and, when Go has graded it,
    /// the evidence word ("Verified", "Unverified", "Failed"...). An unknown
    /// grade shows the step alone, never a "?". Colors come from the shared
    /// TrustGlyph/StatusPalette mapping; Go's `trust_label` and `known_by` ride
    /// the hover tooltip. A `nil` step (an older CLI) draws nothing.
    /// Pure, so the words are unit-testable.
    static func missionStatusWords(_ step: MissionStepJSON?) -> (step: String, grade: String?)? {
        guard let step else { return nil }
        let steps = MissionStepVocab.allCases
        let known = steps.indices.contains(step.step_index) ? steps[step.step_index].rawValue : step.step
        let stepWord = known.prefix(1).uppercased() + known.dropFirst()
        let grade = step.trust == MissionTrustVocab.unknown.rawValue || step.trust.isEmpty
            ? nil : TrustGlyph.label(for: step.trust)
        return (stepWord, grade)
    }

    static func missionStatusRunNS(_ step: MissionStepJSON?, size: CGFloat) -> NSAttributedString {
        guard let step, let words = missionStatusWords(step) else { return NSAttributedString() }
        let (_, color) = TrustGlyph.forState(step.trust_state, trust: step.trust,
                                             approved: step.check_approved ?? false)
        let evidence = TrustGlyph.hoverText(label: step.trust_label, knownBy: step.known_by,
                                            fallback: step.why, reasons: step.reasons)
        let tip = "Step \(step.step_index + 1) of \(MissionStepVocab.allCases.count): \(words.step)"
            + (words.grade.map { "\nEvidence: " + $0 } ?? "\nEvidence: not graded yet")
            + (evidence.isEmpty ? "" : "\n" + evidence)
        let font = NSFont.systemFont(ofSize: size)
        let out = NSMutableAttributedString(string: "   " + words.step, attributes: [
            .font: font, .foregroundColor: NSColor.tertiaryLabelColor, .toolTip: tip])
        if let grade = words.grade {
            out.append(NSAttributedString(string: " \u{00B7} ", attributes: [
                .font: font, .foregroundColor: NSColor.tertiaryLabelColor, .toolTip: tip]))
            out.append(NSAttributedString(string: grade, attributes: [
                .font: NSFont.systemFont(ofSize: size, weight: .medium),
                .foregroundColor: NSColor(color), .toolTip: tip]))
        }
        return out
    }

    /// The done document: pure + unit-pinned (RoadmapDoneDocTests). One line
    /// per mission; the stored 1-based number stays visible so the CLI address
    /// ("roadmap --set N") survives the compression.
    static func doneDocText(_ missions: [RoadmapMission], order: [Int],
                            cap: Int = doneDocCap) -> (text: AttributedString, hidden: Int) {
        var out = AttributedString()
        var first = true
        for idx in order.prefix(cap) {
            guard idx < missions.count else { continue }
            if !first { out += AttributedString("\n") }
            first = false
            // NO leading done-status checkmark here (coordinator review,
            // Mission m-fed79cd3): the "Done (N)" section header already
            // states every row's status, and a row used to lead with a
            // GREEN CHECK for "done" and then, right after it, the trust
            // glyph -- which is ALSO a filled check for `verified`. Two
            // check-like marks with opposite meanings on one row
            // ("done" the stored status vs "verified" the real evidence)
            // was exactly the done==verified confusion this Mission exists
            // to remove. The trust glyph (missionProgressRun) is now the
            // ONLY check-shaped mark on a done row.
            //
            // Pin indicator (docs/design-roadmap-pin-sort.md) leads even
            // that: it is owner view state, not a status/evidence mark, so
            // it is never confusable with the trust glyph beside it.
            if missions[idx].pinned ?? false {
                var pin = AttributedString("\u{1F4CC} ")
                pin.foregroundColor = .accentColor
                out += pin
            }
            out += Self.missionProgressRun(missions[idx].step)
            var num = AttributedString("#\(idx + 1)  ")
            num.foregroundColor = .secondary
            out += num
            let title = missions[idx].title
            var t = AttributedString(String(title.prefix(280))
                                     + (title.count > 280 ? "\u{2026}" : ""))
            t.foregroundColor = .secondary
            out += t
            // Comment-count badge: a finished mission's retrospective notes were
            // invisible in the done list until you opened View details (owner:
            // "handle comments and done items"). Now the count shows inline, so
            // you can see which shipped work has discussion attached.
            if let cs = missions[idx].comments, !cs.isEmpty {
                var badge = AttributedString("   \u{1F4AC} \(cs.count)")
                badge.foregroundColor = .secondary
                out += badge
            }
        }
        return (out, max(0, order.count - min(order.count, cap)))
    }

    /// The open (now/next/later) rows the DEFAULT view paints, and how many
    /// that leaves hidden.
    ///
    /// Extracted and unit-pinned because the cap without an escape hatch was a
    /// silent data-visibility bug: `missionRowCap` bounds BOTH paths, but the
    /// "show all" affordance used to render only inside the `editDone` branch.
    /// A roadmap with more than 30 open missions therefore painted 30 and gave
    /// the user no way to reach the rest without entering an edit mode -- 20 of
    /// this repo's own 50 open missions were unreachable in the normal view.
    ///
    /// The cap REMAINS the default paint bound on purpose. Revealing 50 open
    /// rows (each a title field, status control, note and task checklist) is
    /// precisely the load class the AX-wedge investigation is measuring, so the
    /// reveal is opt-in PER VIEW: `showAllMissions` is @State, so it resets on
    /// every remount rather than becoming a new persistent default.
    static func interactiveSlice(_ interactive: [Int], showAll: Bool,
                                 cap: Int = missionRowCap) -> (shown: [Int], hidden: Int) {
        if showAll || interactive.count <= cap { return (interactive, 0) }
        return (Array(interactive.prefix(cap)), interactive.count - cap)
    }

    @State private var editDone = false

    /// Mission 1 of the standing "scrolled regions get documents" rule, applied
    /// to the roadmap (COMMANDEM_ROADMAP_DOC, default OFF until its probe
    /// passes).
    ///
    /// WHY THIS PANE. Measured at matched scroll distance
    /// (RoadmapDocProbeTests, scroll match 1.00): 50 interactive SwiftUI rows
    /// cost 66401us per pass against 1518us for the same missions rendered as
    /// ONE document -- 43.7x, no distributional overlap. Confirmed in the
    /// field by a pane-to-pane comparison on the SAME build (2026-08-17): the
    /// roadmap froze while scrolling, the chat pane -- already a TextKit
    /// document -- did not.
    ///
    /// The precedent is already in this file: `doneDocText` renders the done
    /// tail through one Text. This extends it to the OPEN missions, keeping a
    /// live SwiftUI row for the SELECTED mission only, which is the same
    /// interaction shape `editDone` established here.
    ///
    /// AFFORDANCE COST, owner-approved with this stated: toggling a task
    /// checkbox on a NON-SELECTED mission becomes two interactions (select, then
    /// toggle) instead of one. Everything editable today stays editable on the
    /// selected mission.
    /// DEFAULT ON as of the probe passing (40.5x at matched scroll, 703 tests
    /// green, snapshots read). Set COMMANDEM_ROADMAP_DOC=0 to fall back to
    /// live rows -- an escape hatch, not the shipped path. A flag the owner
    /// would have to discover is not relief for a pane that freezes on scroll.
    static var docModeEnabled: Bool {
        ProcessInfo.processInfo.commandemEnv("ROADMAP_DOC") != "0"
    }

    /// The mission whose live row is mounted. nil = none selected, so the whole
    /// open list is document text.
    @State private var selectedOpen: Int?
    /// Mission awaiting delete confirmation from a document link.
    @State private var pendingDeleteMission: Int?
    @State private var pendingPromoteMission: Int?
    @State private var pendingDeleteCampaign: Int?
    /// DATA GENERATION -- bumped wherever missions/campaigns are ASSIGNED, and
    /// used as the document memo's key.
    ///
    /// The first memo hashed content on every render to decide whether to
    /// rebuild. That is far cheaper than rebuilding, but it still walks every
    /// mission, every note and every task on every render -- O(n) work to answer
    /// a question the app already knows the answer to. The owner put it
    /// plainly: keep an index and update it when something changes.
    ///
    /// So the cache is TOLD instead of asked. Every assignment site bumps this
    /// counter (there are only four, all in this file), and the key becomes
    /// O(1). The safety property to preserve when adding a fifth: assign and
    /// bump together, or the pane shows a stale document.
    @State private var dataGen = 0
    enum MissionView: String { case list, board }
    // Preserve the historical preference key so upgrades retain the selection.
    @AppStorage("commandem.roadmapPhaseView") private var missionViewRaw = MissionView.list.rawValue
    private var missionView: MissionView {
        get { MissionView(rawValue: missionViewRaw) ?? .list }
        nonmutating set { missionViewRaw = newValue.rawValue }
    }

    /// Open (now/next/later) missions as ONE document, excluding whichever mission
    /// is currently mounted as a live row.
    ///
    /// Preserves, deliberately, everything the row shows READ-ONLY: the mission
    /// NUMBER (so `commandem roadmap --set N` addressing stays visible), the
    /// status glyph and colour, the title (280-char slice, the cap mission 147
    /// added after 3.4KB titles wedged this pane), the note preview, and each
    /// task's state glyph, due date, and last successful GitHub issue sync.
    ///
    /// Each Mission's number is a LINK RUN (commandem://mission/N) so a click
    /// selects it and mounts the live row -- the DiffDoc Stage/Discard
    /// precedent, which is how a document keeps per-item actions.
    static func openDocText(_ missions: [RoadmapMission], order: [Int],
                            selected: Int? = nil) -> AttributedString {
        var out = AttributedString()
        var first = true
        for idx in order {
            guard idx < missions.count, idx != selected else { continue }
            if !first { out += AttributedString("\n") }
            first = false
            let mission = missions[idx]

            // Pinned indicator (docs/design-roadmap-pin-sort.md): a quiet
            // glyph, not a reordering of the document build itself -- the
            // caller (sortedSplit) already floated pinned items to the top
            // of `order` when a sort mode wants that; this document just
            // shows WHICH ones are pinned.
            if mission.pinned ?? false {
                var pin = AttributedString("\u{1F4CC} ")
                pin.foregroundColor = .accentColor
                out += pin
            }

            // Same "no two check-marks" rule as doneDocText (coordinator
            // review, Mission m-fed79cd3): `statusGlyph("done")` is itself
            // a checkmark, so a done-status row here would duplicate the
            // trust glyph's own filled-check for `verified`. now/next/later
            // are circle-shaped glyphs with no such ambiguity and keep
            // their status mark unchanged.
            if mission.status != "done" {
                var glyph = AttributedString(statusGlyph(mission.status) + " ")
                glyph.foregroundColor = statusDocColor(mission.status)
                out += glyph
            }
            out += Self.missionProgressRun(mission.step)

            // THE WHOLE TITLE LINE IS THE TAP TARGET, not just the number.
            // A link run is the only per-item targeting a SwiftUI Text has
            // (there is no character hit-testing), so the size of the run IS
            // the size of the target -- and "#12" is three characters. The
            // number keeps its accent (it is the `--set N` addressing, and it
            // reads as the affordance); the title keeps PRIMARY colour with an
            // explicit foregroundColor, so widening the target does not turn
            // thirty mission titles blue.
            let target = URL(string: "commandem://mission/\(idx)")
            var num = AttributedString("#\(idx + 1)")
            num.foregroundColor = .accentColor
            num.link = target
            out += num
            var gap = AttributedString("  ")
            gap.link = target
            out += gap

            let title = mission.title
            var titleRun = AttributedString(String(title.prefix(280))
                                            + (title.count > 280 ? "\u{2026}" : ""))
            titleRun.foregroundColor = .primary
            titleRun.link = target
            out += titleRun
            if let due = mission.due, let chip = dueChip(due) {
                var dueRun = AttributedString("   " + chip.text)
                dueRun.foregroundColor = Color(chip.color)
                out += dueRun
            }
            if let sync = missionSyncLabel(mission) {
                var syncRun = AttributedString("   " + sync)
                syncRun.foregroundColor = .secondary
                out += syncRun
            }
            // Comment-count badge (see doneDocText): surfaces which missions have
            // discussion without expanding them.
            if let cs = mission.comments, !cs.isEmpty {
                var badge = AttributedString("   \u{1F4AC} \(cs.count)")
                badge.foregroundColor = .secondary
                out += badge
            }

            if let note = mission.note, !note.isEmpty {
                var n = AttributedString("\n    " + String(note.prefix(200))
                                         + (note.count > 200 ? "\u{2026}" : ""))
                n.foregroundColor = .secondary
                out += n
            }
            for (ti, t) in (mission.tasks ?? []).enumerated() {
                let g = taskStateGlyph(t.effectiveState)
                // THE CHECKBOX IS ITS OWN TARGET. This is the affordance the
                // document conversion first cost (toggle a task on a mission you
                // have not selected) handed back WITHOUT a second interaction:
                // the glyph carries its own link run, so one click cycles the
                // task exactly like the live row's button does. The TITLE is
                // deliberately not linked -- a checkbox-sized target is right
                // for something that mutates polaris.toml, and it mirrors the
                // real checkbox it replaces.
                var box = AttributedString("\n    " + docTaskGlyph(t.effectiveState))
                box.foregroundColor = g.color == .secondary ? .secondary : g.color
                box.link = URL(string: "commandem://task/\(idx)/\(ti)")
                out += box
                var num = AttributedString(" " + Self.taskNumber(mission: idx, task: ti))
                num.foregroundColor = Color.secondary.opacity(0.75)
                out += num
                var label = AttributedString(" " + String(t.title.prefix(120)))
                label.foregroundColor = g.color == .secondary ? .secondary : g.color
                out += label
            }
        }
        return out
    }

    /// A task's address, exactly as the CLI and an agent name it: `4.2` is
    /// mission 4, task 2.
    ///
    /// OWNER (2026-08-21): "if claude is referring to missions by numbers like
    /// 4.1 4.2 etc should we have the number indicated right after the
    /// checkboxes?" -- yes, and the reason it is worth doing is that the
    /// numbers are not decorative. `commandem roadmap <p> --set 4
    /// --toggle-task 2` is BOTH 1-based (roadmap.go: `tIdx > 0`, then
    /// `Tasks[tIdx-1]`), so a label built the same way is the literal command
    /// argument. An agent that writes "4.2" and a person reading the pane are
    /// then talking about the same row, and the row says how to address it.
    ///
    /// Both indices arrive 0-based from `enumerated()`, hence the +1s; getting
    /// that wrong would produce a label that looks authoritative and points at
    /// the neighbouring task.
    static func taskNumber(mission idx: Int, task ti: Int) -> String {
        "\(idx + 1).\(ti + 1)"
    }

    /// Splits the open order around the selected mission so the live row can be
    /// spliced IN POSITION. Pure, so the ordering contract is testable without
    /// mounting a view -- a selection must never reorder the roadmap.
    ///
    /// A `selected` that is not in `order` (it scrolled out from under the
    /// cap, or "show all" collapsed) degrades to the all-document case rather
    /// than dropping a mission.
    static func openDocSplit(_ order: [Int], selected: Int?)
        -> (head: [Int], selected: Int?, tail: [Int]) {
        guard let sel = selected, let cut = order.firstIndex(of: sel) else {
            return (order, nil, [])
        }
        return (Array(order[..<cut]), sel, Array(order[(cut + 1)...]))
    }

    /// Text glyphs for the document path. The row path uses SF Symbols, which
    /// an AttributedString line cannot carry, so these are the character
    /// equivalents -- chosen to read the same at a glance.
    // Both route through the ONE shared MissionStatusPalette (AppTheme.swift,
    // Mission m-fed79cd3) -- this file used to carry its own now=accent/
    // next=orange mapping, one of five mutually inconsistent per-view
    // mappings the design doc's audit found. Unchanged appearance: the
    // glyph characters below match MissionStatusPalette.glyph exactly, and
    // `.accentColor`/`.orange` are now `StatusPalette.info`/`.warn` (the
    // mapping the OTHER four views converge onto, not this one).
    static func statusGlyph(_ status: String) -> String {
        MissionStatusPalette.glyph(status)
    }
    static func statusDocColor(_ status: String) -> Color {
        MissionStatusPalette.color(status)
    }
    static func docTaskGlyph(_ state: String) -> String {
        switch state {
        case "done": return "\u{2611}"      // ballot box with check
        case "ask": return "\u{2370}"       // questioned equal / prompt
        case "skip": return "\u{229F}"      // squared minus
        default: return "\u{2610}"          // empty ballot box
        }
    }

    private var cappedOrder: [Int] {
        if !missionQuery.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            let matches = Self.searchFiltered(Self.sortedSplit(missions, mode: sortMode), missions: missions,
                                               query: missionQuery, campaigns: campaigns)
            let page = Self.searchResultPage(matches, query: missionQuery, page: missionSearchPage)
            return page.interactive + Array(page.done.reversed())
        }
        return
        showAllMissions || displayOrder.count <= Self.missionRowCap
            ? displayOrder : Array(displayOrder.prefix(Self.missionRowCap))
    }

    private var missionList: some View {
        // LAZY, not a plain VStack. This pane FROZE the app (main pegged at 100%,
        // caught by the HANG watchdog as pane=detail:Roadmap): a plain VStack
        // builds AND measures every row up front, and under a ScrollView's
        // unbounded height proposal, 61 missions x a nested HStack>VStack>HStack
        // row (each carrying a Menu) turned sizeThatFits into an exponential
        // blowup -- the captured stack was ~684 sizeThatFits / 621 StackLayout
        // frames deep. LazyVStack materializes only the visible rows, so the
        // cost scales with the viewport instead of with roadmap size (which
        // grows without bound as missions are recorded).
        Self.missionStack {
            if Self.section("missions.header") {
                // Equatable LEAF (== on missionView): the header was rebuilt
                // inline on EVERY model publish -- ~230us/tick in the companion
                // slot (CompanionSlotProbeTests) even after the Picker->buttons
                // cut, because a body-inline HStack re-lays each tick. Wrapped
                // like pulse/banner, it re-renders only when the selected view
                // changes, not on a token/data tick.
                Self.maybeEquatable(
                    RoadmapMissionHeader(missionView: missionView,
                                       onSelect: { missionView = $0 },
                                       onSearch: { openMissionSearch() }))
                // Sort menu (docs/design-roadmap-pin-sort.md): list view only --
                // the board/lane sub-view (RoadmapLanes) has its own kanban
                // grouping by status, which a linear sort mode doesn't apply to.
                if missionView == .list {
                    HStack {
                        Spacer()
                        RoadmapSortMenuView(mode: Binding(get: { sortMode }, set: setSortMode),
                                            showsManual: false, activityUnavailable: true)
                    }
                }
                if missions.contains(where: { ($0.issue ?? 0) > 0 }) {
                    HStack(spacing: Space.sm) {
                        Button {
                            Task { await syncIssues() }
                        } label: {
                            Label("Sync tracker issues", systemImage: "arrow.triangle.2.circlepath")
                        }
                        .buttonStyle(.borderless).font(.caption).disabled(busy)
                        Text(syncStatus.isEmpty ? Self.syncSummary(missions) : syncStatus)
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
            }
            if missionView == .board {
                RoadmapLanes(missions: missions,
                             onCycle: { i in Task { await cycleStatusInEditor(i) } },
                             onOpen: { i in
                                 missionView = .list
                                 selectedOpen = i
                             },
                             onSetStatus: { i, status in
                                 Task { await setStatus(i, status) }
                             })
            } else if missions.isEmpty {
                Text("No missions yet. Add the first one below.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            // The settled-vs-live split (see workflowSplit's doc): rows for
            // the interactive handful, ONE document for the done tail. The
            // row cap still bounds the row path (relevant mostly under the
            // "Edit done missions" toggle, which restores rows for everything).
            if !missions.isEmpty && showMissionSearch {
                missionSearchField
            }
            // Cmd+F arrives through FindShortcutController as a notification
            // naming the target pane. A plain notification, not registry
            // state: the companion may mount before any view state exists
            // for its key, and a body must never create registry state.
            // Attached to an always-mounted zero-size view because the field
            // itself is conditional.
            Color.clear.frame(width: 0, height: 0)
                .onReceive(NotificationCenter.default.publisher(for: .commandemRoadmapFind)) { note in
                    guard let key = findPaneKey,
                          note.userInfo?["pane"] as? String == key else { return }
                    openMissionSearch()
                }
            let matches = Self.searchFiltered(Self.sortedSplit(missions, mode: sortMode),
                missions: missions, query: missionQuery, campaigns: campaigns)
            let page = Self.searchResultPage(matches, query: missionQuery, page: missionSearchPage)
            let split = (interactive: page.interactive, done: page.done)
            if page.searching && page.pages > 1 {
                HStack {
                    Button("Previous results") { missionSearchPage = page.page - 1 }
                        .disabled(page.page == 0)
                    Text("Results \(page.page * Self.doneDocCap + 1)-\(min(page.total, (page.page + 1) * Self.doneDocCap)) of \(page.total)")
                        .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                    Button("Next results") { missionSearchPage = page.page + 1 }
                        .disabled(page.page + 1 == page.pages)
                }
                .buttonStyle(.borderless)
            }
            if editDone {
                if !page.searching && displayOrder.count > Self.missionRowCap && !showAllMissions {
                    Button {
                        showAllMissions = true
                    } label: {
                        Label("Showing \(Self.missionRowCap) of \(displayOrder.count) missions. Show all.",
                              systemImage: "chevron.down")
                            .font(.caption)
                    }
                    .buttonStyle(.borderless)
                }
                HStack {
                    Spacer()
                    Button("Done editing") { editDone = false }
                        .buttonStyle(.borderless).font(.caption)
                }
                ForEach(cappedOrder.map { MissionListRef(index: $0, stableID: missions[$0].stableID) }) { item in
                    missionRow(item.index)
                }
            } else {
                let slice = Self.searchInteractiveSlice(split.interactive, query: missionQuery,
                                                         showAll: showAllMissions)
                if let del = pendingDeleteMission, del < missions.count {
                    HStack(spacing: Space.sm) {
                        Text("Delete Mission #\(del + 1)?").font(.caption)
                        Button("Delete", role: .destructive) {
                            let i = del
                            pendingDeleteMission = nil
                            Task { await remove(i) }
                        }
                        .buttonStyle(.borderless).font(.caption)
                        Button("Cancel") { pendingDeleteMission = nil }
                            .buttonStyle(.borderless).font(.caption)
                    }
                    .padding(6)
                    .background(RoundedRectangle(cornerRadius: Radius.sm)
                        .fill(StatusPalette.bad.opacity(0.12)))
                }
                if let pro = pendingPromoteMission, pro < missions.count {
                    HStack(spacing: Space.sm) {
                        Text("Create a tracker issue for #\(pro + 1)?").font(.caption)
                        Button("Create tracker issue") {
                            let i = pro
                            pendingPromoteMission = nil
                            Task { await promote(i) }
                        }
                        .buttonStyle(.borderless).font(.caption)
                        Button("Cancel") { pendingPromoteMission = nil }
                            .buttonStyle(.borderless).font(.caption)
                    }
                    .padding(6)
                    .background(RoundedRectangle(cornerRadius: Radius.sm)
                        .fill(StatusPalette.info.opacity(0.12)))
                }
                if Self.docModeEnabled || page.searching {
                    // DECORATED DOCUMENT PATH. The open missions render as ONE
                    // NSTextView with status pills and a per-item action
                    // vocabulary; only the SELECTED mission keeps a live SwiftUI
                    // row, spliced IN POSITION because this list is
                    // workflow-sorted (now -> next -> later) and selecting must
                    // not silently reorder the roadmap under the reader.
                    //
                    // This pane's MOUNT was the confirmed cause of the launch
                    // freeze, so it can never return to composed rows -- and it
                    // does not have to: pills and per-item links are attributes,
                    // so the editor gets richer without getting heavier.
                    let seg = Self.openDocSplit(slice.shown, selected: selectedOpen)
                    if Self.section("missions.open") {
                        if Self.section("missions.open.docs") {
                            if !seg.head.isEmpty {
                                // The segment is ONE document, so it carries
                                // the anchor of every mission inside it via its
                                // first index -- a jump to any of them lands
                                // on the segment, which is as precise as a
                                // document can be without splitting it back
                                // into rows (the thing that wedged).
                                editorDocSegment(seg.head, slot: .head)
                                    .id(seg.head.first.map(Self.anchorID) ?? "seg-head")
                            }
                        }
                        if Self.section("missions.open.row"), let sel = seg.selected {
                            missionRow(sel).id(Self.anchorID(sel))
                        }
                        if Self.section("missions.open.docs") {
                            if !seg.tail.isEmpty { editorDocSegment(seg.tail, slot: .tail) }
                        }
                    }
                } else {
                    ForEach(slice.shown.map { MissionListRef(index: $0, stableID: missions[$0].stableID) }) { item in
                        missionRow(item.index)
                    }
                }
                // The escape hatch the capped normal path was missing. Same
                // shape as the transcript's "Show N earlier messages" expander
                // (ChatTranscriptView), which is this app's established pattern
                // for "bounded by default, one click to the rest".
                if slice.hidden > 0 {
                    Button {
                        showAllMissions = true
                    } label: {
                        Label("Show \(slice.hidden) more open mission\(slice.hidden == 1 ? "" : "s")",
                              systemImage: "chevron.down")
                            .font(.caption)
                    }
                    .buttonStyle(.borderless)
                    .help("Painting \(Self.missionRowCap) of \(split.interactive.count) open missions. Showing all is per-view and resets when the pane reloads.")
                }
                if !split.done.isEmpty {
                    // NEWEST FIRST (owner: "show done in descending order by
                    // default"): the done tail is stored oldest->newest, so the
                    // display order is reversed. Capped to the 10 most recent
                    // unless the session expand (showAllDone) or the persistent
                    // "always expanded" pref is on.
                    let doneOrder = Array(split.done.reversed())
                    let focusedDone = Self.focusedDoneIndex(missions, selected: selectedOpen)
                        .flatMap { split.done.contains($0) ? $0 : nil }
                    let documentOrder = Self.doneDocumentOrder(doneOrder, focused: focusedDone)
                    let fullyExpanded = alwaysExpandDone || showAllDone
                    let cap = Self.doneDisplayCap(query: missionQuery, expanded: fullyExpanded)
                    // Memoized; the cap is part of the key so expanding rebuilds.
                    let docPair = DocMemo.pair(
                        Self.memoSite(project: project, document: "done"),
                        key: Self.doneDocKey(generation: dataGen, cap: cap,
                                             focusedDone: focusedDone, order: documentOrder)) {
                        Self.doneDocText(missions, order: documentOrder, cap: cap)
                    }
                    HStack(spacing: Space.sm) {
                        Text("Done (\(split.done.count))").font(.headline)
                            .id(Self.doneAnchor)
                        Spacer()
                        // The persistent "always expanded" preference (owner:
                        // "make that a preference as well").
                        Menu {
                            Toggle("Always show all done missions", isOn: $alwaysExpandDone)
                        } label: {
                            Image(systemName: "ellipsis.circle").font(.caption)
                        }
                        .menuStyle(.borderlessButton).fixedSize()
                        .help("Done-section options")
                        // Show all / show recent -- only when there is more than
                        // the recent cap and the always-expanded pref is off.
                        if !page.searching, !alwaysExpandDone, split.done.count > Self.doneRecentCap {
                            Button(showAllDone ? "Show recent" : "Show all (\(split.done.count))") {
                                showAllDone.toggle()
                            }
                            .buttonStyle(.borderless).font(.caption)
                        }
                        Button("View details") { editDone = true }
                            .buttonStyle(.borderless).font(.caption)
                            .help("Show each finished mission's notes and tasks (and rename, reopen, move or remove them)")
                    }
                    .padding(.top, Space.xs)
                    if let focusedDone {
                        missionRow(focusedDone)
                            .id(Self.anchorID(focusedDone))
                    }
                    Text(docPair.text)
                        .font(.callout)
                        // No .textSelection -- same SelectionOverlay mechanism
                        // as openDocSegment above (the 04:11Z sample).
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if docPair.hidden > 0 {
                        Text("+\(docPair.hidden) completed missions. Show all to see them.")
                            .font(.caption2).foregroundStyle(.tertiary)
                    }
                }
            }
            addMissionRow
        }
    }

    private var addMissionRow: some View {
        ClickToAddField(placeholder: "Add a mission…", text: $newTitle,
                        disabled: busy) { Task { await addMission() } }
            .padding(.top, 2)
    }

    // displayOrder lists the mission indices in WORKFLOW order -- now, then next,
    // then later, then done -- so active work reads first and finished work last.
    // It returns the ORIGINAL stored indices (with the index as a stable
    // tiebreaker, since Swift's sort isn't guaranteed stable), so missionRow still
    // edits the right mission: only the display order changes, never the mapping
    // the `--set N` / move / remove commands rely on.
    private var displayOrder: [Int] {
        let workflow = missions.indices.sorted {
            let ra = statuses.firstIndex(of: missions[$0].status) ?? statuses.count
            let rb = statuses.firstIndex(of: missions[$1].status) ?? statuses.count
            return ra != rb ? ra < rb : $0 < $1
        }
        guard sortMode != .workflow else { return workflow }
        return RoadmapSortMenu.orderedIndices(workflow, keys: Self.missionSortKey(missions), mode: sortMode)
    }

    /// One document segment of the open-mission list, carrying the link handler
    /// that makes a mission number tappable. Link runs are how a document keeps
    /// per-item actions (the DiffDoc Stage/Discard precedent): clicking a
    /// mission number mounts its live row, clicking it again collapses back.
    /// One segment of the editor's mission list, with every per-item action
    /// routed. Same CLI verbs the row controls used, so the two paths cannot
    /// drift on what a click does.
    private func editorDocSegment(_ order: [Int], slot: Self.EditorSlot) -> some View {
        DecoratedDocInlineView(
            text: DocMemo.doc(
                Self.memoSite(project: project, document: Self.editorSite(slot: slot)),
                key: Self.editorKey(generation: dataGen,
                                    selected: selectedOpen, slot: slot,
                                    count: order.count, identity: order.hashValue)) {
                Self.editorDoc(missions: missions, order: order, selected: selectedOpen,
                               localCommentCounts: localCommentCounts.counts)
            },
            onLink: { url in
                guard url.scheme == "commandem" else { return false }
                let parts = url.pathComponents.filter { $0 != "/" }
                guard let a = Int(parts.first ?? "") else { return true }
                let b = parts.count > 1 ? Int(parts[1]) : nil
                switch url.host {
                case "mission", "phase": // legacy deep-link host
                    selectedOpen = (selectedOpen == a) ? nil : a
                case "pdetail":
                    if a < missions.count {
                        detailMission = MissionRef(index: a, stableID: missions[a].stableID)
                    }
                case "status":
                    Task { await cycleStatusInEditor(a) }
                case "pin":
                    // docs/design-roadmap-pin-sort.md: the document's own pin
                    // glyph, the same CLI round-trip the live row's pin
                    // button and the campaign glance link both already use.
                    Task { await togglePinMission(a) }
                case "task":
                    if let b { Task { await cycleTask(a, b) } }
                case "rmtask":
                    if let b { Task { await removeTask(a, b) } }
                case "up":
                    Task { await move(a, max(0, a - 1)) }
                case "down":
                    Task { await move(a, min(missions.count - 1, a + 1)) }
                case "chat":
                    // The row control had this and the document did not, which
                    // is most of what "the features we had before" meant: the
                    // per-mission actions moved BEHIND selection when the list
                    // became a document, so at a glance every mission looked
                    // like it had lost them. Link runs are attributes, so
                    // putting them back costs no layout at all.
                    sendToChat(missionPrompt(a))
                case "launch":
                    openLaunchCard(a)
                case "localcommentmission":
                    openLocalComments(kind: .mission, index: a)
                case "promote":
                    // `roadmap --promote N` exists in the CLI and had no UI at
                    // all -- an adversarial-audit gap, not a regression.
                    // Outward-facing (it creates a GitHub issue), so it
                    // confirms rather than firing on a stray click.
                    pendingPromoteMission = a
                case "rmmission":
                    // Deletion CONFIRMS. The row control did, and a link run
                    // must not become a quieter path to the same destruction.
                    pendingDeleteMission = a
                default:
                    return false
                }
                return true
            },
            contextMenuAttr: DocDecor.itemIndexAttr,
            contextMenuScope: RoadmapCommentsContextMenu.Scope(project: project, kind: .mission),
            contextMenuItems: { value in
                // docs/design-roadmap-pin-sort.md (coordinator review): the
                // discovery path for Pin on an UNPINNED mission, which shows
                // no always-visible glyph by design -- right-click anywhere
                // in the card.
                guard let idx = value as? Int, missions.indices.contains(idx) else { return [] }
                let pinned = missions[idx].pinned ?? false
                let comments = RoadmapCommentsContextMenu.items(target: missionCommentTarget(idx)) { target in
                    guard loadedProject == target.project, loadFence.activeProject == target.project else { return }
                    openLocalComments(target)
                }
                return comments + [("Launch\u{2026}", { openLaunchCard(idx) }),
                                   (pinned ? "Unpin" : "Pin", { Task { await togglePinMission(idx) } })]
            })
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// `roadmap --promote N`: create a GitHub issue from the mission and link it,
    /// with its checklist rendered as a task list. Outward-facing, so the
    /// caller confirms first and --yes is passed only after that confirmation.
    private func promote(_ idx: Int) async {
        guard idx < missions.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--promote", "\(idx + 1)", "--yes"])
        busy = false
        await reload()
    }

    /// now -> next -> later -> done, the same one-tap cycle the glance uses.
    private func cycleStatusInEditor(_ idx: Int) async {
        guard idx < missions.count else { return }
        let order = ["now", "next", "later", "done"]
        let cur = missions[idx].status ?? "later"
        await setStatus(idx, order[((order.firstIndex(of: cur) ?? 2) + 1) % order.count])
    }

    private func openDocSegment(_ order: [Int]) -> some View {
        Text(Self.openDocText(missions, order: order))
            .font(.callout)
            // NO .textSelection here, and it is load-bearing (2026-08-19).
            // The 04:11Z wedge sample -- the first with a mechanism our code
            // controls -- shows SelectionOverlay.updateNSView (74 samples) ->
            // FallbackAlignmentProvider -> NSControl.setFont ->
            // invalidateIntrinsicContentSize INSIDE the layout pass: every
            // selectable Text mounts a platform selection overlay whose update
            // re-enters layout via a font-driven intrinsic-size invalidation.
            // This view is the roadmap COMPANION mounted beside every chat, so
            // its overlays were billed to pane=detail:Chat for weeks. The
            // affordance loss (drag-select across the mission list) is real and
            // accepted; tap a mission number for its live row when text must be
            // copied.
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
            .environment(\.openURL, OpenURLAction { url in
                guard url.scheme == "commandem" else { return LinkOpen.openURLResult(url) }
                if (url.host == "mission" || url.host == "phase"),
                   let i = Int(url.lastPathComponent) {
                    selectedOpen = (selectedOpen == i) ? nil : i
                    return .handled
                }
                if url.host == "task" {
                    // commandem://task/<mission>/<task> -- the same cycleTask the
                    // live row's checkbox calls, so the two paths cannot drift
                    // on what a click does or on the busy guard.
                    let parts = url.pathComponents.filter { $0 != "/" }
                    guard parts.count == 2, let pi = Int(parts[0]), let ti = Int(parts[1]),
                          !busy else { return .handled }
                    Task { await cycleTask(pi, ti) }
                    return .handled
                }
                return LinkOpen.openURLResult(url)
            })
    }

    private func missionRow(_ idx: Int) -> some View {
        // Census site: the knob validation for COMMANDEM_ROADMAP_DOC reads
        // this. Under the document path only the SELECTED mission mounts a row,
        // so MissionRow should collapse from ~50 evals to 0-or-1. A flag that
        // did not actually remove the rows would show up here as an unchanged
        // count -- the check two earlier sweeps in this campaign died for want
        // of.
        let _ = RenderWatch.tick("MissionRow", context: renderContext)
        // Each row is keyed to its status color (bar + tint + border) so missions
        // are distinguishable at a glance -- the workflow-sorted list reads as
        // colored bands (now/next/later/done) instead of one undifferentiated
        // gray stack.
        let sc = statusColor(missions[idx].status)
        // FLATTENED. The status bar was an HStack sibling, which added a stack
        // level to every row; as an overlay it costs no layout depth and looks
        // identical. Depth is what hurts here: a freeze capture on the Roadmap
        // pane showed 627 StackLayout frames, main recursing
        // placeChildren -> explicitAlignment across the child tree. The cost
        // is depth x rows, not row count, so removing one level removes it
        // from all 30 rendered rows at once.
        return VStack(alignment: .leading, spacing: 6) {
            missionHeader(idx)
            taskList(idx)
            commentList(idx)
            if selectedOpen == idx {
                designSection(idx)
            }
        }
        .padding(Space.sm)
        .padding(.leading, 3)
        // ONE decoration container, not three. This row used to stack
        // .overlay + .background + .overlay: each is a layout container that
        // re-measures the PRIMARY subtree to size its secondary, so the full
        // row was measured ~4x per pass -- x30 rows, the depth the 2026-08-09
        // detail:Roadmap capture's 379-sample StackLayout branch recursed
        // through. A single ZStack background draws the band + fill + border
        // in one secondary measure. (The earlier comment claiming an overlay
        // "costs no layout depth" was wrong; three of them certainly do.)
        // Whole-CARD hover highlight (owner 2026-09-10: "no mouseover effect
        // for the entire thing, only over the numbers and the >"). The row had
        // no onHover at all, so only its sub-controls (the #N tooltip, the
        // status button, the action glyphs) reacted. The hover state lives in
        // MissionCardBackground -- a per-ROW local @State, never a shared
        // hoveredMission on the pane -- because the render doctrine forbids
        // cross-row hover state (a shared var read by every card re-renders all
        // 30 on each mouse move). This keeps the single-secondary-measure
        // background the comment above depends on: still ONE ZStack, one
        // .background, no new layout container.
        .background { MissionCardBackground(color: sc) }
    }

    @ViewBuilder private func designSection(_ idx: Int) -> some View {
        let mission = missions[idx]
        if let path = mission.design_resolved, !path.isEmpty {
            RoadmapDesignSection(mission: mission, approve: {
                Task {
                    let result = await run(["roadmap", project, "--set", "\(idx + 1)", "--approve-design"])
                    if result.ok { await reload() }
                    else { model.flash(result.combined) }
                }
            }, open: {
                if path.hasPrefix("https://") || path.hasPrefix("http://") {
                    if let url = URL(string: path) { LinkOpen.open(url) }
                } else {
                    // The design file still opens in VS Code (explicit choice),
                    // through the file opener: it names a missing file and
                    // honours the LinkOpen system seam.
                    FileLinkOpen.open(absPath: path, project: project, model: model,
                                      choice: .destination(.vscode))
                }
            }, details: {
                detailMission = MissionRef(index: idx, stableID: missions[idx].stableID)
            })
        }
    }

    private func missionHeader(_ idx: Int) -> some View {
        HStack(spacing: Space.sm) {
            // NOT a Menu. The per-row status Menu was ~30 eagerly-built AppKit
            // pop-up adaptors (one per rendered mission), each re-syncing its
            // item list WITH per-item accessibility-text resolution on every
            // pane evaluation — the 2026-08-09 freeze capture
            // (stall-detail:Roadmap) put 244 samples in
            // PlatformItemList.Item.update and 227 in
            // accessibilityEffectiveText under exactly this row. A Button
            // hosts no item list; click CYCLES the status
            // (now→next→later→done→now, the same idiom as the task-checkbox
            // cycle below), and the .contextMenu offers direct selection.
            // Right-click builds its VIEW VALUES eagerly too (measured — see
            // MenuLazinessProbeTests), but materializes NO AppKit adaptor
            // while closed, so the per-item AX cost class cannot run.
            Button { Task { await setStatus(idx, nextStatus(after: missions[idx].status)) } }
                label: { statusBadge(missions[idx].status) }
                .buttonStyle(.plain)
                .help("Click to cycle now → next → later → done; right-click to pick directly")
                .contextMenu {
                    ForEach(statuses, id: \.self) { s in
                        Button { Task { await setStatus(idx, s) } } label: {
                            menuCheck(s.capitalized, selected: missions[idx].status == s)
                        }
                    }
                }

            // The stored 1-based mission number -- the stable address the CLI
            // (`roadmap --set N`) and conversation ("mission 38") use. Reads
            // out-of-sequence in the workflow-sorted list by design.
            Text("#\(idx + 1)").font(.caption2.monospacedDigit())
                .foregroundStyle(.tertiary)
                .help("Mission \(idx + 1): edit via `commandem roadmap --set \(idx + 1)`")
            VStack(alignment: .leading, spacing: 1) {
                MissionTitleField(title: idx < missions.count ? missions[idx].title : "",
                                isEditing: editingTitleIdx == idx,
                                onBeginEdit: { editingTitleIdx = idx }) { t in
                    editingTitleIdx = nil
                    Task { await commitTitle(idx, t) }
                }
                if let note = missions[idx].note, !note.isEmpty {
                    // Clamp the description: a mission note is often a paragraph
                    // of decision history (some run 1000+ chars), which turned
                    // the roadmap into a wall of text and buried the title +
                    // checklist. Show one line by default; tap to expand, full
                    // text on hover. The note DATA is preserved untouched --
                    // this is display-only. (User feedback: title + checklist
                    // good, the lengthy description was the noise.)
                    // Notes are paragraph-length (this repo's roadmap notes
                    // run hundreds of words); an unclamped Text per row is
                    // the per-row half of the same freeze. Row budget.
                    Text(String(DisplaySlice.head(note, cap: 400).shown)
                         + (note.count > 400 ? "…" : ""))
                        .font(.caption2).foregroundStyle(.secondary)
                        .lineLimit(4)
                        .lineLimit(expandedNotes.contains(idx) ? nil : 1)
                        .truncationMode(.tail)
                        .fixedSize(horizontal: false, vertical: expandedNotes.contains(idx))
                        // Capped like the title tooltip (mission 147): a
                        // paragraph-length note re-registered in full per
                        // row update is the same unbounded-attach class.
                        .help(String(note.prefix(MissionTitleField.titleTooltipCap))
                              + (note.count > MissionTitleField.titleTooltipCap ? " …" : ""))
                        .contentShape(Rectangle())
                        .onTapGesture {
                            if expandedNotes.contains(idx) { expandedNotes.remove(idx) }
                            else { expandedNotes.insert(idx) }
                        }
                }
            }
            Spacer(minLength: 4)

            // Legacy roadmap-history badge. This is deliberately not presented
            // as the native local-comment count beside it: these entries are
            // embedded in commandem.toml and remain a distinct migration source.
            if let cs = idx < missions.count ? missions[idx].comments : nil, !cs.isEmpty {
                HStack(spacing: 2) {
                    Image(systemName: ConversationLanguage.roadmapHistoryIcon)
                    Text("\(cs.count)").monospacedDigit()
                }
                .font(.caption2.weight(.medium))
                .foregroundStyle(.tint)
                .padding(.horizontal, 4).padding(.vertical, 1)
                .background(Color.accentColor.opacity(0.14), in: Capsule())
                .help("\(cs.count) roadmap-history entr\(cs.count == 1 ? "y" : "ies"). Open the mission to read or add entries.")
            }
            if let target = missionCommentTarget(idx) {
                LocalCommentButton(count: localCommentCounts[target], targetLabel: target.title) {
                    openLocalComments(target)
                }
            }
            supportsChip(idx)
            trustChip(idx)
            dueChipControl(idx)
            if let sync = Self.missionSyncLabel(missions[idx]) {
                Text(sync).font(.caption2).foregroundStyle(.tertiary)
                    .help(Self.missionSyncHelp(missions[idx]))
            }
            rowActionButton("Work on this mission in \(project)'s chat. " + MissionChatDraft.note,
                            ConversationLanguage.workInChatIcon) {
                sendToChat(missionPrompt(idx))
            }
            rowActionButton("Launch this mission: review what it would be bound by first",
                            "paperplane") {
                openLaunchCard(idx)
            }
            rowActionButton(
                (missions[idx].pinned ?? false) ? "Unpin this mission" : "Pin this mission",
                (missions[idx].pinned ?? false) ? "pin.fill" : "pin",
                tint: (missions[idx].pinned ?? false) ? .accentColor : .secondary,
                disabled: busy) {
                Task { await togglePinMission(idx) }
            }
            rowActionButton("Move up", "chevron.up", disabled: busy || idx == 0) {
                Task { await move(idx, idx - 1) }
            }
            rowActionButton("Move down", "chevron.down",
                            disabled: busy || idx == missions.count - 1) {
                Task { await move(idx, idx + 1) }
            }
            rowActionButton("Remove this mission", "trash", tint: .red, disabled: busy) {
                Task { await remove(idx) }
            }
        }
    }

    @ViewBuilder private func dueChipControl(_ idx: Int) -> some View {
        let current = missions[idx].due ?? ""
        Button {
            dueDrafts[idx] = current
            duePickerFor = (duePickerFor == idx) ? nil : idx
        } label: {
            Label(current.isEmpty ? "Due" : current, systemImage: "calendar")
                .font(.caption2)
        }
        .buttonStyle(.borderless)
        .help(current.isEmpty ? "Set a mission due date" : "Due \(current). Click to edit.")
        .popover(isPresented: Binding(
            get: { duePickerFor == idx },
            set: { if !$0 { duePickerFor = nil } })) {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Mission due date").font(.headline)
                    TextField("YYYY-MM-DD", text: Binding(
                        get: { dueDrafts[idx] ?? current },
                        set: { dueDrafts[idx] = $0 }))
                        .textFieldStyle(.roundedBorder)
                    let draft = (dueDrafts[idx] ?? current)
                        .trimmingCharacters(in: .whitespacesAndNewlines)
                    if !Self.validDue(draft) {
                        Text("Use a real date in YYYY-MM-DD format.")
                            .font(.caption2).foregroundStyle(.red)
                    }
                    HStack {
                        if !current.isEmpty {
                            Button("Clear") {
                                duePickerFor = nil
                                Task { await setDue(idx, "") }
                            }
                        }
                        Spacer()
                        Button("Save") {
                            let due = (dueDrafts[idx] ?? current)
                                .trimmingCharacters(in: .whitespacesAndNewlines)
                            duePickerFor = nil
                            Task { await setDue(idx, due) }
                        }
                        .keyboardShortcut(.defaultAction)
                        .disabled(!Self.validDue(draft))
                    }
                }
                .padding(12).frame(width: 230)
            }
    }

    // supportsChip shows (and edits) which campaign a mission serves -- the link
    // that makes the roadmap read like an essay. Tapping opens a one-at-a-time
    // popover picker; hidden when there are no campaigns to link to.
    //
    // NOT a Menu (the third per-row eager pop-up adaptor in the 2026-08-09
    // freeze capture), and NOT a cycle Button either: campaigns are a
    // data-driven list, so cycling would shell one manifest WRITE per click
    // just to walk past entries. A Button + .popover keeps direct selection
    // with zero closed-state AppKit machinery; the shared `supportsPickerFor`
    // @State means at most ONE picker exists at a time (the task's design (b)).
    @ViewBuilder private func supportsChip(_ idx: Int) -> some View {
        if !campaigns.isEmpty {
            let current = missions[idx].campaign ?? ""
            Button {
                supportsPickerFor = (supportsPickerFor == idx) ? nil : idx
            } label: {
                // COMPACT: show the campaign NUMBER ("M2"), not the full title
                // -- the full title in a per-mission capsule was what broke the row
                // formatting. The name is in the tooltip + the campaigns section.
                let num = campaigns.firstIndex { $0.title == current }.map { $0 + 1 }
                Text(current.isEmpty ? "-" : (num.map { "C\($0)" } ?? "C?"))
                    .font(.system(size: dim(12), weight: .semibold).monospacedDigit()).lineLimit(1)
                    .padding(.horizontal, dim(7)).padding(.vertical, dim(3))
                    .background(current.isEmpty ? Color.orange.opacity(0.14) : Color.accentColor.opacity(0.14),
                                in: Capsule())
                    .foregroundStyle(current.isEmpty ? .orange : Color.accentColor)
                    .contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .help(current.isEmpty ? "Not aligned to a campaign (click to link one)"
                                  : "Supports campaign: \(current) (click to change)")
            .popover(isPresented: Binding(
                get: { supportsPickerFor == idx },
                set: { if !$0 { supportsPickerFor = nil } })) {
                VStack(alignment: .leading, spacing: 2) {
                    Button { supportsPickerFor = nil; Task { await setSupports(idx, "") } } label: {
                        menuCheck("Unaligned", selected: current.isEmpty)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .buttonStyle(.borderless)
                    Divider()
                    ForEach(campaigns, id: \.title) { m in
                        Button { supportsPickerFor = nil; Task { await setSupports(idx, m.title) } } label: {
                            menuCheck(m.title, selected: current == m.title)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .buttonStyle(.borderless)
                    }
                }
                .padding(8)
                .frame(minWidth: 180, alignment: .leading)
            }
        }
    }

    // trustChip (Mission m-fed79cd3 Slice 5): the SELECTED mission's live
    // row is where the design doc's progressive-disclosure table puts the
    // "why" + full evidence for a document-rendered pane with no tooltip
    // mechanism of its own -- the document glyph (missionProgressRun,
    // openDocText/doneDocText) carries only the always-visible shape+color,
    // and this chip is the one hover/context-menu step away. A plain,
    // static TrustGlyphView leaf (no new per-row @State/.onHover), per the
    // render-performance doctrine.
    @ViewBuilder private func trustChip(_ idx: Int) -> some View {
        if idx < missions.count, let step = missions[idx].step {
            TrustGlyphView(trust: step.trust, font: .caption2, state: step.trust_state,
                           label: step.trust_label, approved: step.check_approved ?? false)
                .help(trustHoverText(step))
                .contextMenu {
                    if let sha = step.landed_sha, !sha.isEmpty {
                        Button("Copy landed commit (\(sha.prefix(10)))") {
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(sha, forType: .string)
                            model.flash("Copied commit \(sha.prefix(10))")
                        }
                    }
                    if let ref = (step.run_ref?.isEmpty == false ? step.run_ref : step.receipt_ref),
                       !ref.isEmpty {
                        Button(ProductWorkspace.replay.title) {
                            model.pendingReplayRunID = ref
                            model.pendingWindowCommand = "replay"
                        }
                    }
                }
        }
    }

    /// Full hover text for the trust chip: the one-line `why` plus any
    /// supporting reasons, joined -- the "one hover away" evidence the
    /// design doc's progressive-disclosure table promises, never rendered
    /// always-visible.
    private func trustHoverText(_ step: MissionStepJSON) -> String {
        TrustGlyph.hoverText(label: step.trust_label, knownBy: step.known_by,
                             fallback: step.why, reasons: step.reasons)
    }

    // taskList renders the mission's checklist: toggleable checkboxes + an add
    // field. Each edit shells `roadmap --set N --toggle-task/-add-task` and
    // reloads, so the polaris.toml stays the source of truth.
    @ViewBuilder private func taskList(_ idx: Int, panel: Bool = false) -> some View {
        let tasks = missions[idx].tasks ?? []
        // Only ACTIVE or explicitly-expanded missions lay out their tasks. Each
        // task is a nested HStack inside a VStack inside a ForEach -- three
        // more levels per row, on rows nobody reads at a glance. A roadmap of
        // 110 missions spends that depth on `later`/`done` work by default.
        // Collapsed rows show the count, so nothing becomes invisible.
        let status = missions[idx].status ?? ""
        let active = status == "now" || status == "next"
        // The details panel is for ONE Mission, so its checklist is always open.
        let expanded = panel || expandedNotes.contains(idx)
        if !tasks.isEmpty, !active, !expanded {
            Button { expandedNotes.insert(idx) } label: {
                Text("\(tasks.count) task\(tasks.count == 1 ? "" : "s")")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            .buttonStyle(.plain)
        } else {
        VStack(alignment: .leading, spacing: 3) {
            ForEach(tasks.indices, id: \.self) { t in
                let st = tasks[t].effectiveState
                let g = taskStateGlyph(st)
                HStack(spacing: 6) {
                    // Click cycles pending -> done -> ask -> skip. The glyph shows
                    // the state: ? (orange) = an agent working this mission stops
                    // and prompts here; - (dim) = agents skip it.
                    Button { Task { await cycleTask(idx, t) } } label: {
                        Image(systemName: g.symbol).foregroundStyle(g.color)
                    }
                    .buttonStyle(.borderless).disabled(busy)
                    .help("Click to cycle; right-click to set to-do, done, ask-me or skip directly")
                    .contextMenu {
                        ForEach(["pending", "done", "ask", "skip"], id: \.self) { state in
                            Button {
                                Task { await setTaskState(idx, t, state) }
                            } label: {
                                menuCheck(Self.taskStateLabel(state), selected: st == state)
                            }
                        }
                    }
                    // CAPPED, matching openDocText's task-title cap (.prefix(120))
                    // -- the row path had no equivalent (a 1502-char task title
                    // is live in this roadmap today).
                    let titleDisplay = Self.taskTitleRowDisplayText(tasks[t].title)
                    Text(titleDisplay.shown + (titleDisplay.truncated ? "…" : ""))
                        .font(.caption)
                        .strikethrough(g.strike)
                        .foregroundStyle(st == "pending" || st == "ask" ? .primary : .secondary)
                        .help(String(tasks[t].title.prefix(MissionTitleField.titleTooltipCap))
                              + (tasks[t].title.count > MissionTitleField.titleTooltipCap ? " …" : ""))
                    if st == "ask" {
                        Text("ask").font(.caption2.weight(.semibold)).foregroundStyle(.orange)
                    } else if st == "skip" {
                        Text("skip").font(.caption2).foregroundStyle(.tertiary)
                    }
                    Spacer(minLength: 4)
                    Button { Task { await removeTask(idx, t) } } label: {
                        Image(systemName: "xmark").font(.caption2).foregroundStyle(.tertiary)
                    }
                    .buttonStyle(.borderless).disabled(busy)
                }
            }
            ClickToAddField(placeholder: "Add task…", text: taskDraftBinding(idx),
                            disabled: busy) { Task { await addTask(idx) } }
        }
        .padding(.leading, panel ? 0 : Space.xl)
        }
    }

    private func taskDraftBinding(_ idx: Int) -> Binding<String> {
        Binding(get: { taskDrafts[idx] ?? "" }, set: { taskDrafts[idx] = $0 })
    }

    // The legacy per-mission roadmap history stored in commandem.toml. Native
    // local comments use LocalCommentThreadSheet and are intentionally separate.
    // Only the SELECTED mission mounts a row, so this lays out for
    // at most one mission at a time -- the bounded case the row-cost doctrine
    // allows. Each edit shells `roadmap --set N --add-comment/--rm-comment`.
    @ViewBuilder private func commentList(_ idx: Int, panel: Bool = false) -> some View {
        let comments = missions[idx].comments ?? []
        VStack(alignment: .leading, spacing: 3) {
            if !comments.isEmpty {
                Text(ConversationLanguage.roadmapHistory)
                    .font(.caption2.weight(.semibold)).foregroundStyle(.secondary)
                // Cap the painted count; a mission with a long thread shows the
                // most recent, oldest elided (a read cap, like the note cap).
                let cap = 12
                let shown = comments.count > cap ? Array(comments.suffix(cap)) : comments
                let base = comments.count - shown.count
                if base > 0 {
                    Text("+\(base) earlier").font(.caption2).foregroundStyle(.tertiary)
                }
                ForEach(shown.indices, id: \.self) { i in
                    let c = shown[i]
                    HStack(alignment: .top, spacing: 6) {
                        Image(systemName: ConversationLanguage.roadmapHistoryIcon)
                            .font(.caption2).foregroundStyle(.tertiary)
                        VStack(alignment: .leading, spacing: 0) {
                            // CAPPED (2026-10-14 pane=detail:Roadmap HANG/
                            // STALL: 5.4-7.5s, ~100% CPU for the duration --
                            // genuine computation, not scheduler starvation).
                            // Same shape as the title/note fix: slice bounds
                            // what the Text lays out, the tooltip stays
                            // capped too (mission 147's "a 3.4KB tooltip was
                            // never readable anyway"), and the full text is
                            // still reachable via `roadmap --set N` / the
                            // manifest.
                            let commentDisplay = Self.commentRowDisplayText(c.text)
                            Text(commentDisplay.shown + (commentDisplay.truncated ? "…" : ""))
                                .font(.caption)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .help(String(c.text.prefix(MissionTitleField.titleTooltipCap))
                                      + (c.text.count > MissionTitleField.titleTooltipCap ? " …" : ""))
                            if let at = c.at, !at.isEmpty {
                                Text(relativeStamp(at)).font(.caption2).foregroundStyle(.tertiary)
                            }
                        }
                        Button { Task { await removeComment(idx, base + i) } } label: {
                            Image(systemName: "xmark").font(.caption2).foregroundStyle(.tertiary)
                        }
                        .buttonStyle(.borderless).disabled(busy)
                    }
                }
            }
            ClickToAddField(placeholder: "Add roadmap history…", text: commentDraftBinding(idx),
                            disabled: busy) { Task { await addComment(idx) } }
        }
        .padding(.leading, panel ? 0 : Space.xl)
    }

    private func commentDraftBinding(_ idx: Int) -> Binding<String> {
        Binding(get: { commentDrafts[idx] ?? "" }, set: { commentDrafts[idx] = $0 })
    }

    private func addComment(_ idx: Int) async {
        let c = (commentDrafts[idx] ?? "").trimmingCharacters(in: .whitespaces)
        guard !c.isEmpty else { return }
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--add-comment", c])
        commentDrafts[idx] = ""
        busy = false
        await reload()
    }

    private func removeComment(_ idx: Int, _ c: Int) async {
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--rm-comment", "\(c + 1)"])
        busy = false
        await reload()
    }

    // relativeStamp renders an RFC3339 comment time as a short "3h ago"/"2d
    // ago" (falls back to the date on a parse miss).
    private func relativeStamp(_ iso: String) -> String {
        if !iso.isEmpty, !GoTime.hasRealYear(iso) { return "never" }
        guard let d = ISODateCache.parse(iso) else { return iso }
        let rel = RelativeDateTimeFormatter()
        rel.unitsStyle = .abbreviated
        return rel.localizedString(for: d, relativeTo: Date())
    }

    private func cycleTask(_ idx: Int, _ t: Int) async {
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--cycle-task", "\(t + 1)"])
        busy = false
        await reload()
    }

    private func setTaskState(_ idx: Int, _ t: Int, _ state: String) async {
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)",
                       "--task-state", "\(t + 1)=\(state)"])
        busy = false
        await reload()
    }

    static func taskStateLabel(_ state: String) -> String {
        switch state {
        case "done": return "Done"
        case "ask": return "Ask me"
        case "skip": return "Skip"
        default: return "To do"
        }
    }

    static func validDue(_ raw: String) -> Bool {
        let value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if value.isEmpty { return true }
        let parts = value.split(separator: "-", omittingEmptySubsequences: false)
        guard value.count == 10, parts.count == 3,
              parts[0].count == 4, parts[1].count == 2, parts[2].count == 2,
              let year = Int(parts[0]), let month = Int(parts[1]), let day = Int(parts[2])
        else { return false }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(secondsFromGMT: 0)!
        let wanted = DateComponents(year: year, month: month, day: day)
        guard let date = calendar.date(from: wanted) else { return false }
        let actual = calendar.dateComponents([.year, .month, .day], from: date)
        return actual.year == year && actual.month == month && actual.day == day
    }

    private func addTask(_ idx: Int) async {
        let t = (taskDrafts[idx] ?? "").trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { return }
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--add-task", t])
        taskDrafts[idx] = ""
        busy = false
        await reload()
    }

    private func removeTask(_ idx: Int, _ t: Int) async {
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--rm-task", "\(t + 1)"])
        busy = false
        await reload()
    }

    // nextStatus drives the badge's click-to-cycle (now → next → later → done →
    // now), mirroring the task checkbox's cycle idiom. An unknown status
    // normalizes to "now".
    private func nextStatus(after status: String) -> String {
        guard let i = statuses.firstIndex(of: status) else { return statuses[0] }
        return statuses[(i + 1) % statuses.count]
    }

    // statusColor is the single source of truth for a mission/campaign status
    // color, shared by the badge and the mission-row banding -- it now
    // delegates to MissionStatusPalette (AppTheme.swift, Mission m-fed79cd3),
    // the ONE cross-view source that replaced this file's own now=accent/
    // next=orange mapping (one of five mutually inconsistent per-view
    // mappings the design doc's audit found). "next" stays visibly distinct
    // from "later" (both were gray before, which is what made adjacent
    // missions indistinguishable) -- it is now StatusPalette.warn rather
    // than .orange, the mapping the other four views already used.
    private func statusColor(_ status: String) -> Color {
        MissionStatusPalette.color(status)
    }

    private func statusBadge(_ status: String) -> some View {
        let color = statusColor(status)
        let text = (status == "later" ? "LATER" : status.uppercased())
        // Density-scaled: the badge is a BUTTON (click cycles the status), so
        // it follows the control-density pref like the row actions.
        return Text(text)
            .font(.system(size: dim(12), weight: .bold))
            .padding(.horizontal, dim(8)).padding(.vertical, dim(4))
            .background(color.opacity(0.16), in: Capsule())
            .foregroundStyle(color)
            .contentShape(Capsule())
    }

    // (titleBinding is gone: it wrote missions[idx].title on EVERY keystroke,
    // and `missions` is read by displayOrder + all ~30 rows -- so typing one
    // character in a title re-measured the whole pane per keystroke, a
    // driver of the 2026-08-09 detail:Roadmap wedge. MissionTitleField below
    // keeps the draft in its own @State and commits on submit.)

    // MARK: CLI

    private var projectCommentTarget: LocalCommentTarget {
        LocalCommentTarget(kind: .project, project: project, objectID: project, title: project)
    }

    private func campaignCommentTarget(_ index: Int) -> LocalCommentTarget? {
        guard campaigns.indices.contains(index), let id = campaigns[index].stableID else { return nil }
        return LocalCommentTarget(kind: .campaign, project: project, objectID: id,
                                  title: campaigns[index].title)
    }

    private func missionCommentTarget(_ index: Int) -> LocalCommentTarget? {
        guard missions.indices.contains(index), let id = missions[index].stableID else { return nil }
        return LocalCommentTarget(kind: .mission, project: project, objectID: id,
                                  title: missions[index].title)
    }

    private func openLocalComments(_ target: LocalCommentTarget?) {
        localCommentTarget = target
    }

    private func openLocalComments(kind: LocalCommentTarget.Kind, index: Int) {
        switch kind {
        case .project: openLocalComments(projectCommentTarget)
        case .campaign: openLocalComments(campaignCommentTarget(index))
        case .mission: openLocalComments(missionCommentTarget(index))
        }
    }

    private func reloadLocalCommentCounts() async {
        guard preview == nil,
              let next = await LocalCommentCountIndex.load(commandemPath: model.commandemPath,
                                                            project: project)
        else { return }
        if next != localCommentCounts {
            localCommentCounts = next
            dataGen &+= 1
        }
    }

    private func run(_ args: [String]) async -> CommandemExec.Result {
        await CommandemExec.capture(commandemPath: model.commandemPath, args)
    }

    private func reload(useCache: Bool = false,
                        request initialRequest: RoadmapLoadFence.Request? = nil) async {
        let request: RoadmapLoadFence.Request
        if let initialRequest {
            guard loadFence.accepts(initialRequest, cancelled: Task.isCancelled) else { return }
            request = initialRequest
        } else {
            guard let next = loadFence.request(for: project) else { return }
            request = next
        }
        loadError = nil
        // Instant paint on remount: serve the cached roadmap (+ cached health)
        // and, if still fresh, skip the refetch entirely. Mutations pass
        // useCache: false so they always reflect the just-written change.
        if useCache, let hit = Self.roadmapCache.cached(request.project) {
            guard loadFence.accepts(request, cancelled: Task.isCancelled) else { return }
            applyPayload(hit.value, project: request.project)
            noManifest = false
            loading = false
            if let h = Self.healthCache.cached(request.project) { health = h.value }
            if hit.fresh { return }
        }
        let r = await run(["roadmap", request.project, "--json"])
        guard loadFence.accepts(request, cancelled: Task.isCancelled) else { return }
        if !r.ok {
            // The verb errors when there's no manifest -- treat that as the
            // friendly empty state, not a hard error. Match only the CLI's
            // explicit missing/retired diagnostics: a parse error also names
            // commandem.toml and must remain visible rather than masquerading
            // as an empty project.
            if r.combined.localizedCaseInsensitiveContains("no commandem.toml")
                || r.combined.localizedCaseInsensitiveContains("is retired, rename it") {
                noManifest = true
            } else {
                loadError = RoadmapPayload.readFailure(r.combined)
            }
            loadedProject = request.project
            loading = false
            return
        }
        noManifest = false
        do {
            let decoded = try RoadmapPayload.decodeCLIOutput(r.output)
            applyPayload(decoded, project: request.project)
            Self.roadmapCache.set(request.project, decoded)
            loadError = nil
        } catch {
            // Never translate a transport/schema failure into an empty
            // roadmap. Keep any cached/visible data and name the failed read;
            // commandem.toml was not changed by this path.
            loadError = RoadmapPayload.decodeFailure(error)
            loadedProject = request.project
        }
        loading = false
        await loadHealth(request)
    }

    // applyPayload copies a decoded roadmap into the view state -- but ONLY
    // the fields that actually changed (2026-08-13 10:34Z field wedge): the
    // reload cycle (remount cache-refresh, the 60s-debounced autosync read,
    // every mutation) reassigned `missions` even when byte-identical, and a
    // missions reassign re-evaluates + re-lays-out EVERY row -- ~148 of them
    // with paragraph notes, serviced synchronously inside whatever outer
    // transaction is running (the wedge's was a composer keystroke;
    // MissionTitleField x23 in the census was this reload's re-render). An
    // unchanged roadmap must cost nothing.
    private func applyPayload(_ p: RoadmapPayload, project: String) {
        loadedProject = project
        // BUMP THE GENERATION, or nothing you fetched reaches the screen.
        //
        // `dataGen` is the document memo's key (genKey/editorKey). This
        // function updated the DATA and left the generation alone, so every
        // memoized document -- campaigns, the open-mission editor, the done
        // tail -- kept serving its previous build. The visible result is that
        // a refetch appears to do nothing, which is exactly the two reports
        // that led here: "the reload button doesn't seem to be working", and
        // missions completed by an agent never moving to done. The glance's
        // loader has always bumped it (see refresh()); this one never did.
        var changed = false
        if missions != p.missions { missions = p.missions; changed = true }
        let ms = p.campaigns ?? []
        if campaigns != ms { campaigns = ms; changed = true }
        let next = (p.next ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if nextAction != next { nextAction = next; changed = true }
        if doc != p.doc { doc = p.doc; changed = true }
        if changed { dataGen &+= 1 }
    }

    private func loadHealth(_ request: RoadmapLoadFence.Request) async {
        // Health is the expensive audit; serve it from a longer-TTL cache so a
        // mission edit (or a tab re-open) doesn't re-run it every time. It
        // self-corrects within the fresh window; the header Reload forces it.
        if let hit = Self.healthCache.cached(request.project) {
            guard loadFence.accepts(request, cancelled: Task.isCancelled) else { return }
            health = hit.value
            if hit.fresh { return }
        }
        let r = await run(["health", request.project, "--json"])
        guard loadFence.accepts(request, cancelled: Task.isCancelled) else { return }
        guard r.ok, let data = r.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(HealthPayload.self, from: data),
              let p = decoded.projects.first else { return }
        let summary = HealthSummary(p)
        health = summary
        Self.healthCache.set(request.project, summary)
    }

    private func beginProject(_ project: String) -> RoadmapLoadFence.Request {
        let request = loadFence.activate(project)
        loadedProject = nil
        missions = []
        campaigns = []
        nextAction = ""
        health = nil
        doc = nil
        loadError = nil
        noManifest = false
        loading = true
        busy = false
        selectedOpen = nil
        editingTitleIdx = nil
        supportsPickerFor = nil
        duePickerFor = nil
        detailMission = nil
        detailCampaign = nil
        localCommentTarget = nil
        localCommentCounts = LocalCommentCountIndex()
        pendingDeleteMission = nil
        pendingPromoteMission = nil
        pendingDeleteCampaign = nil
        suggestion = nil
        suggesting = false
        syncStatus = ""
        newTitle = ""
        newCampaign = ""
        taskDrafts = [:]
        commentDrafts = [:]
        dueDrafts = [:]
        expandedNotes = []
        showAllMissions = false
        showAllDone = false
        editDone = false
        docExpanded = false
        sortMode = RoadmapSortPrefs.get(project)
        selectedTab = surface == .overview ? .overview
            : RoadmapTabPrefs.resolve(project: project, mapRaw: roadmapTabByProjectRaw,
                                      defaultRaw: roadmapDefaultTabRaw)
        // Landing directly on News (a remembered per-project/global choice)
        // counts as viewing it, same as an explicit tap -- see selectTab's
        // own doc comment for why THIS assignment is the one exception to
        // "only selectTab writes the marker."
        if selectedTab == .news {
            ProjectNewsLastRead.markViewed(project)
            ProjectNewsUnreadStore.set(0, for: project)
        }
        dataGen &+= 1
        return request
    }

    /// Switches the top-level tab and persists it as `project`'s remembered
    /// choice -- but ONLY on an actual change, so re-selecting the already-
    /// active tab (or the resolve() call in beginProject setting the SAME
    /// value beginProject just loaded) never writes. This is the one write
    /// path for roadmapTabByProjectRaw; beginProject's own assignment above
    /// goes straight to `selectedTab`, never through here.
    ///
    /// Switching TO News also marks it viewed (Mission: m-6719091c) --
    /// written only on this explicit action or beginProject's own initial
    /// resolution, never on render (CLAUDE.md: a per-message/per-render
    /// preference write is the exact chatLastRead incident this pattern
    /// exists to avoid). The optimistic `newsUnreadCount = 0` keeps the tab
    /// label's badge from flashing a stale count for one frame while the
    /// next background refresh catches up.
    /// Overview link target: remember `tab` as this project's Roadmap sub-tab,
    /// then switch the project to the Roadmap tab, whose own view resolves it
    /// in beginProject (which also marks News viewed). The remembered value is
    /// written only on this explicit action, like selectTab.
    private func openRoadmapTab(_ tab: RoadmapTab) {
        roadmapTabByProjectRaw = RoadmapTabPrefs.updating(roadmapTabByProjectRaw, project: project, tab: tab)
        ProjectSectionMemory.remember(.roadmap(tab), project: project)
        openProjectTab?(.roadmap)
    }

    private func selectTab(_ tab: RoadmapTab) {
        // On the Overview surface a Mission/News link leaves Overview: remember
        // the sub-tab and switch the PROJECT tab, never the in-pane mode.
        if surface == .overview, tab != .overview {
            openRoadmapTab(tab)
            return
        }
        guard tab != selectedTab else { return }
        selectedTab = tab
        roadmapTabByProjectRaw = RoadmapTabPrefs.updating(roadmapTabByProjectRaw, project: project, tab: tab)
        // The Plan / Review buttons reopen the last pane per section.
        ProjectSectionMemory.remember(.roadmap(tab), project: project)
        if tab == .news {
            ProjectNewsLastRead.markViewed(project)
            ProjectNewsUnreadStore.set(0, for: project)
        }
    }

    /// Jumps to the Missions tab (switching if needed) and filters its list
    /// to the missions aligned to one campaign, via the mission search
    /// field's existing campaign-aware match (missionMatches already checks
    /// `m.campaign` against the query substring, and a campaign's title is
    /// exactly what a mission's own `campaign` field stores when linked) --
    /// the clean seam the spec asked for, reusing search rather than adding a
    /// second filter axis to missionList's already-memoized document cache.
    private func jumpToMissionsFiltered(byCampaignTitle title: String) {
        selectTab(.missions)
        showMissionSearch = true
        missionQuery = title
        missionSearchPage = 0
    }

    /// Sets the Sort menu's mode and persists it per-project. The write
    /// itself is cheap and infrequent (a menu selection, not a per-render
    /// path), so no coalescing is needed the way ChatLastRead's per-message
    /// writes required.
    private func setSortMode(_ mode: RoadmapSortMode) {
        sortMode = mode
        RoadmapSortPrefs.set(project, mode)
    }

    private func addMission() async {
        let t = newTitle.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { return }
        busy = true
        _ = await run(["roadmap", project, "--add", t, "--status", "next"])
        newTitle = ""
        busy = false
        await reload()
    }

    private func setStatus(_ idx: Int, _ s: String) async {
        guard idx < missions.count, !busy else { return }
        busy = true
        defer { busy = false }
        let missionID = missions[idx].stableID
        if s == "done", !(await MissionDoneEvidence.allow(commandemPath: model.commandemPath,
            project: project, missionID: missionID)) { return }
        let result = await run(MissionDoneEvidence.guarded(["roadmap", project, "--set", "\(idx + 1)", "--status", s], missionID: missionID))
        busy = false
        if !result.ok { model.flash(result.combined); return }
        await reload()
    }

    private func commitTitle(_ idx: Int, _ newTitle: String) async {
        guard idx < missions.count else { return }
        let t = newTitle.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty, t != missions[idx].title else { return }
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--title", t])
        busy = false
        await reload()
    }

    private func move(_ idx: Int, _ to: Int) async {
        guard idx < missions.count, to >= 0, to < missions.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--move", "\(idx + 1)", "--to", "\(to + 1)"])
        busy = false
        await reload()
    }

    private func remove(_ idx: Int) async {
        guard idx < missions.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--rm", "\(idx + 1)"])
        busy = false
        await reload()
    }

    /// Pin/unpin a Mission (docs/design-roadmap-pin-sort.md): owner view
    /// state, not a manifest edit, so `--pin`/`--unpin` never touch
    /// commandem.toml -- but the pane still re-fetches to pick up the
    /// server's `pinned` annotation rather than optimistically flipping a
    /// local flag out of step with what a concurrent CLI call might do.
    private func togglePinMission(_ idx: Int) async {
        guard idx < missions.count else { return }
        busy = true
        let flag = (missions[idx].pinned ?? false) ? "--unpin" : "--pin"
        _ = await run(["roadmap", project, flag, "\(idx + 1)"])
        busy = false
        await reload()
    }

    private func suggest() async {
        suggesting = true
        let r = await run(["roadmap", project, "--suggest"])
        suggestion = (r.ok && !r.output.isEmpty)
            ? r.output.trimmingCharacters(in: .whitespacesAndNewlines)
            : "Couldn't generate suggestions.\n\n" + (r.output.isEmpty ? "(no output)" : r.output)
        suggesting = false
    }

    // MARK: pass a roadmap action to chat

    // sendToChat loads an action into this project's chat composer as a draft
    // for the user to review and send -- it does NOT auto-fire an agent turn.
    // Switches the detail to the chat tab so the draft is visible.
    private func sendToChat(_ text: String) {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return }
        ChatRegistry.shared.viewState(for: project).tab = .chat
        MissionChatDraft.stage(t, project: project, commandemPath: model.commandemPath)
        model.flash("Drafted in \(project) chat. Review and send.")
    }

    /// Opens the launch card for a Mission. Needs the durable id: a Mission
    /// without one cannot be named to `launch --mission`, and says so.
    private func openLaunchCard(_ idx: Int) {
        guard missions.indices.contains(idx) else { return }
        guard missions[idx].stableID != nil else {
            model.flash("This Mission has no durable id yet, so it cannot be launched")
            return
        }
        launchMission = MissionRef(index: idx, stableID: missions[idx].stableID)
    }

    private func missionPrompt(_ idx: Int) -> String {
        guard idx < missions.count else { return "" }
        return Self.missionPrompt(project: project, mission: missions[idx], index: idx)
    }

    static func missionPrompt(project: String, mission p: RoadmapMission, index idx: Int) -> String {
        // Embed the canonical ref (durable "Project@m-xxxxxxxx" when the
        // manifest has stamped one, else the legacy ordinal fallback) in the
        // SAME "roadmap mission <ref>:" shape CommandemWeek.workDraft already
        // uses, so CommandemWeek.workRef(in:) recognizes it at Send time and
        // the turn is anchored to this Mission (sessiongraph.RecordAnchor via
        // userTurn.RoadmapRef) instead of landing unattributed.
        let ref = CommandemWeek.ref(project: project, stableID: p.stableID, ordinal: idx + 1)
        var s = "Let's work on roadmap mission \(ref): \(p.title)."
        if let n = p.note, !n.isEmpty { s += " (\(n))" }
        if let m = p.campaign, !m.isEmpty { s += " It supports the campaign \"\(m)\"." }
        let all = p.tasks ?? []
        // Remaining = open tasks that aren't skipped or ask-me.
        let open = all.filter { $0.effectiveState == "pending" }.map { $0.title }
        if !open.isEmpty { s += " Remaining: " + open.joined(separator: "; ") + "." }
        // ask-me tasks: the agent must STOP and check in before doing these.
        let ask = all.filter { $0.effectiveState == "ask" }.map { $0.title }
        if !ask.isEmpty {
            s += " STOP and ask me before doing: " + ask.joined(separator: "; ") + "."
        }
        // skip tasks: explicitly out of scope.
        let skip = all.filter { $0.effectiveState == "skip" }.map { $0.title }
        if !skip.isEmpty {
            s += " Do NOT do (skip): " + skip.joined(separator: "; ") + "."
        }
        return s
    }

    private func campaignPrompt(_ m: RoadmapCampaign) -> String {
        var s = "Let's make progress on the campaign \"\(m.title)\"."
        if let w = m.why, !w.isEmpty { s += " Goal: \(w)." }
        return s
    }

    // MARK: campaign edits (shell the roadmap verb)

    private func addCampaign() async {
        let t = newCampaign.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { return }
        busy = true
        _ = await run(["roadmap", project, "--add-campaign", t, "--status", "next"])
        newCampaign = ""
        busy = false
        await reload()
    }

    private func setCampaignStatus(_ mi: Int, _ s: String) async {
        guard mi < campaigns.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--set-campaign", "\(mi + 1)", "--status", s])
        busy = false
        await reload()
    }

    private func setCampaignWhy(_ mi: Int, _ why: String) async {
        guard mi < campaigns.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--set-campaign", "\(mi + 1)", "--why", why])
        busy = false
        await reload()
    }

    private func setCampaignDue(_ mi: Int, _ due: String) async {
        guard mi < campaigns.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--set-campaign", "\(mi + 1)", "--due", due])
        busy = false
        await reload()
    }

    private func removeCampaign(_ mi: Int) async {
        guard mi < campaigns.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--rm-campaign", "\(mi + 1)"])
        busy = false
        await reload()
    }

    /// Pin/unpin a Campaign; see togglePinMission's doc comment -- same
    /// owner-view-state contract, --pin-campaign/--unpin-campaign naming.
    private func togglePinCampaign(_ mi: Int) async {
        guard mi < campaigns.count else { return }
        busy = true
        let flag = (campaigns[mi].pinned ?? false) ? "--unpin-campaign" : "--pin-campaign"
        _ = await run(["roadmap", project, flag, "\(mi + 1)"])
        busy = false
        await reload()
    }

    // setSupports links (or, with "", clears) mission idx's campaign.
    private func setSupports(_ idx: Int, _ campaign: String) async {
        guard idx < missions.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--supports", campaign])
        busy = false
        await reload()
    }

    private func setDue(_ idx: Int, _ due: String) async {
        guard idx < missions.count else { return }
        busy = true
        _ = await run(["roadmap", project, "--set", "\(idx + 1)", "--due", due])
        busy = false
        await reload()
    }

    private func syncIssues() async {
        busy = true
        let result = await run(["roadmap", project, "--sync"])
        syncStatus = result.ok ? "Sync completed" : Self.syncFailure(result.combined)
        busy = false
        await reload()
    }

    static func syncFailure(_ diagnostic: String) -> String {
        let text = diagnostic.trimmingCharacters(in: .whitespacesAndNewlines)
        return text.isEmpty ? "Sync failed" : String(text.prefix(240))
    }

    static func syncSummary(_ missions: [RoadmapMission]) -> String {
        let linked = missions.filter { ($0.issue ?? 0) > 0 }
        let stamps = linked.compactMap(\.synced_at).filter { !$0.isEmpty }.sorted()
        guard !stamps.isEmpty else { return "Linked missions have not synced yet" }
        let missing = linked.count - stamps.count
        let suffix = missing > 0 ? " · \(missing) never synced" : ""
        return "Last successful sync \(shortSyncStamp(stamps.last!))\(suffix)"
    }

    static func missionSyncLabel(_ mission: RoadmapMission) -> String? {
        guard let issue = mission.issue, issue > 0 else { return nil }
        guard let stamp = mission.synced_at, !stamp.isEmpty else {
            return "#\(issue) · never synced"
        }
        return "#\(issue) · synced \(shortSyncStamp(stamp))"
    }

    static func missionSyncHelp(_ mission: RoadmapMission) -> String {
        guard let issue = mission.issue, issue > 0 else { return "" }
        guard let stamp = mission.synced_at, !stamp.isEmpty else {
            return "Tracker issue #\(issue) has not completed a sync yet"
        }
        return "Tracker issue #\(issue) last completed a sync at \(stamp)"
    }

    private static func shortSyncStamp(_ stamp: String) -> String {
        stamp.count >= 10 ? String(stamp.prefix(10)) : stamp
    }
}

// MARK: - decode shapes

// RoadmapMission mirrors the Go registry.Mission JSON (title/status/note/campaign).
// title is var so the row TextField can edit it locally before the commit
// shells out. campaign is the title of the goal this mission supports ("" = not
// aligned to one).
struct RoadmapMission: Codable, Hashable {
    /// Durable identity from the manifest. The array offset is display order.
    var stableID: String? = nil
    var design: String?
    var design_resolved: String?
    var design_status: String?
    var design_body: String?
    var design_truncated: Bool?

    var title: String
    var status: String
    var note: String?
    var campaign: String?
    var tasks: [RoadmapTask]?
    /// Optional target date (YYYY-MM-DD). Additive decode: the CLI has always
    /// emitted registry.Mission's `due` (omitempty) and this model never read it,
    /// so `roadmap --set N --due` was writable from the CLI and invisible in
    /// the app -- the gap the 2026-08-20 audit found and mis-reported as fixed.
    var due: String?
    var issue: Int?
    var sync_hash: String?
    var synced_at: String?
    /// Per-mission comment THREAD (additive decode: the CLI emits registry.Mission's
    /// `comments` omitempty). Distinct from `note`; survives a mission reaching
    /// done, which is the point -- comment on finished work.
    var comments: [RoadmapComment]?
    /// Mission m-fed79cd3 Slice 4: the additive, derived `step` object
    /// (internal/missionstep.Result) -- how far the REAL work has gotten,
    /// independent of `status`'s scheduling intent. nil on an older CLI
    /// (the key is omitted entirely, `omitempty`) or an un-derivable
    /// Mission (no durable id) -- both read as "no evidence computed",
    /// never a fabricated step/trust. Also the Sort menu's Step mode source
    /// (`step?.step_index`, docs/design-roadmap-pin-sort.md) -- no separate
    /// sort-only field needed, MissionStepJSON already carries step_index.
    var step: MissionStepJSON? = nil
    /// Owner view state from the support-dir pin store (docs/design-roadmap-
    /// pin-sort.md); additive decode of the CLI's `pinned` (omitempty).
    /// Never written back -- pinning goes through `roadmap --pin`, not a
    /// JSON patch of this struct.
    var pinned: Bool?
    /// Shared integer priority (additive decode of registry.Mission's
    /// `priority`), surfaced only for the Sort menu's Priority mode.
    var priority: Int?
}

extension RoadmapMission {
    private enum CodingKeys: String, CodingKey {
        case stableID = "id"
        case design, design_resolved, design_status, design_body, design_truncated
        case title, status, note, campaign, legacyCampaign = "milestone", tasks, due, issue
        case sync_hash, synced_at, comments, step, pinned, priority
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        stableID = try c.decodeIfPresent(String.self, forKey: .stableID)
        design = try c.decodeIfPresent(String.self, forKey: .design)
        design_resolved = try c.decodeIfPresent(String.self, forKey: .design_resolved)
        design_status = try c.decodeIfPresent(String.self, forKey: .design_status)
        design_body = try c.decodeIfPresent(String.self, forKey: .design_body)
        design_truncated = try c.decodeIfPresent(Bool.self, forKey: .design_truncated)
        title = try c.decode(String.self, forKey: .title)
        status = try c.decode(String.self, forKey: .status)
        note = try c.decodeIfPresent(String.self, forKey: .note)
        campaign = try c.decodeIfPresent(String.self, forKey: .campaign)
            ?? c.decodeIfPresent(String.self, forKey: .legacyCampaign)
        tasks = try c.decodeIfPresent([RoadmapTask].self, forKey: .tasks)
        due = try c.decodeIfPresent(String.self, forKey: .due)
        issue = try c.decodeIfPresent(Int.self, forKey: .issue)
        sync_hash = try c.decodeIfPresent(String.self, forKey: .sync_hash)
        synced_at = try c.decodeIfPresent(String.self, forKey: .synced_at)
        comments = try c.decodeIfPresent([RoadmapComment].self, forKey: .comments)
        step = try c.decodeIfPresent(MissionStepJSON.self, forKey: .step)
        pinned = try c.decodeIfPresent(Bool.self, forKey: .pinned)
        priority = try c.decodeIfPresent(Int.self, forKey: .priority)
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encodeIfPresent(stableID, forKey: .stableID)
        try c.encodeIfPresent(design, forKey: .design)
        try c.encodeIfPresent(design_resolved, forKey: .design_resolved)
        try c.encodeIfPresent(design_status, forKey: .design_status)
        try c.encodeIfPresent(design_body, forKey: .design_body)
        try c.encodeIfPresent(design_truncated, forKey: .design_truncated)
        try c.encode(title, forKey: .title)
        try c.encode(status, forKey: .status)
        try c.encodeIfPresent(note, forKey: .note)
        try c.encodeIfPresent(campaign, forKey: .campaign)
        try c.encodeIfPresent(tasks, forKey: .tasks)
        try c.encodeIfPresent(due, forKey: .due)
        try c.encodeIfPresent(issue, forKey: .issue)
        try c.encodeIfPresent(sync_hash, forKey: .sync_hash)
        try c.encodeIfPresent(synced_at, forKey: .synced_at)
        try c.encodeIfPresent(comments, forKey: .comments)
        try c.encodeIfPresent(step, forKey: .step)
    }
}

struct RoadmapComment: Codable, Hashable {
    var text: String
    var at: String?
}

struct RoadmapTask: Codable, Hashable {
    var title: String
    var done: Bool?
    // Extended state (additive): "ask" (an agent stops + prompts here) or "skip"
    // (agents pass over it). "done" stays on the `done` bool; nil/"" = pending.
    var state: String?
    /// Durable task id (t-xxxxxxxx); nil on an older CLI.
    var id: String? = nil
    /// Free-text evidence on the task (Go `note`); read only for a receipt or commit.
    var note: String? = nil
    /// Go `closed_by`: "answer" when the owner's reply closed an owner step.
    var closed_by: String? = nil
    /// Reserved, decoded only if a future CLI emits it: "check", "owner" or "judge".
    var grade: String? = nil

    // effectiveState collapses done + state, mirroring the Go registry.TaskState.
    var effectiveState: String {
        if done == true { return "done" }
        switch state {
        case "ask": return "ask"
        case "skip": return "skip"
        default: return "pending"
        }
    }
}

// Presentation for a task state: SF symbol + tint + whether the title is struck.
func taskStateGlyph(_ s: String) -> (symbol: String, color: Color, strike: Bool) {
    switch s {
    case "done": return ("checkmark.square.fill", StatusPalette.good, true)
    case "ask": return ("questionmark.square.fill", .orange, false)
    case "skip": return ("minus.square", .secondary, true)
    default: return ("square", .secondary, false) // pending
    }
}

// RoadmapCampaign mirrors the Go campaign view JSON: a goal + its computed
// supporting-mission progress.
/// Identifies which mission's detail sheet is open.
struct MissionRef: Identifiable, Hashable {
    let index: Int
    var stableID: String? = nil
    var id: String { stableID ?? "legacy-\(index)" }
}

/// Keeps SwiftUI row identity attached to the Mission while its index changes.
private struct MissionListRef: Identifiable {
    let index: Int
    let stableID: String?
    var id: String { stableID ?? "legacy-\(index)" }
}

/// Identifies which campaign's detail sheet is open. A wrapper because
/// `.sheet(item:)` needs Identifiable and a bare Int is not.
struct CampaignRef: Identifiable, Hashable {
    let index: Int
    var id: Int { index }
}

struct RoadmapCampaign: Codable, Hashable {
    /// Durable identity from the manifest. Titles and array positions are not
    /// local-comment thread keys.
    var stableID: String? = nil
    var design: String?
    var design_resolved: String?
    var design_status: String?
    var design_body: String?
    var design_truncated: Bool?

    var title: String
    var why: String?
    var status: String?
    var due: String?
    /// The cross-project THEATER this campaign belongs to (registry.Campaign.
    /// Theater; additive, empty/absent = not grouped into any theater -- see
    /// CLAUDE.md's "How commandem recall scope works" and the theater
    /// synergy #6 notes). Shown on the Campaigns tab row when present.
    var theater: String?
    var missions_done: Int?
    var missions_total: Int?
    /// Per-Campaign comment thread ([[campaign.comment]]), added 2026-09-07
    /// (owner: "where are comments for campaigns"). Additive decode, mirroring
    /// RoadmapMission.comments -- a manifest without one decodes to nil.
    /// Distinct from `why`: why states what done MEANS, comments record how the
    /// goal evolved.
    var comments: [RoadmapComment]?
    /// Owner view state from the support-dir pin store (docs/design-roadmap-
    /// pin-sort.md); additive decode of the CLI's `pinned` (omitempty).
    var pinned: Bool?
}

extension RoadmapCampaign {
    private enum CodingKeys: String, CodingKey {
        case stableID = "id"
        case design, design_resolved, design_status, design_body, design_truncated
        case title, why, status, due, theater, missions_done, missions_total
        case legacyMissionsDone = "phases_done", legacyMissionsTotal = "phases_total", comments, pinned
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        stableID = try c.decodeIfPresent(String.self, forKey: .stableID)
        design = try c.decodeIfPresent(String.self, forKey: .design)
        design_resolved = try c.decodeIfPresent(String.self, forKey: .design_resolved)
        design_status = try c.decodeIfPresent(String.self, forKey: .design_status)
        design_body = try c.decodeIfPresent(String.self, forKey: .design_body)
        design_truncated = try c.decodeIfPresent(Bool.self, forKey: .design_truncated)
        title = try c.decode(String.self, forKey: .title)
        why = try c.decodeIfPresent(String.self, forKey: .why)
        status = try c.decodeIfPresent(String.self, forKey: .status)
        due = try c.decodeIfPresent(String.self, forKey: .due)
        theater = try c.decodeIfPresent(String.self, forKey: .theater)
        missions_done = try c.decodeIfPresent(Int.self, forKey: .missions_done)
            ?? c.decodeIfPresent(Int.self, forKey: .legacyMissionsDone)
        missions_total = try c.decodeIfPresent(Int.self, forKey: .missions_total)
            ?? c.decodeIfPresent(Int.self, forKey: .legacyMissionsTotal)
        comments = try c.decodeIfPresent([RoadmapComment].self, forKey: .comments)
        pinned = try c.decodeIfPresent(Bool.self, forKey: .pinned)
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encodeIfPresent(stableID, forKey: .stableID)
        try c.encodeIfPresent(design, forKey: .design)
        try c.encodeIfPresent(design_resolved, forKey: .design_resolved)
        try c.encodeIfPresent(design_status, forKey: .design_status)
        try c.encodeIfPresent(design_body, forKey: .design_body)
        try c.encodeIfPresent(design_truncated, forKey: .design_truncated)
        try c.encode(title, forKey: .title)
        try c.encodeIfPresent(why, forKey: .why)
        try c.encodeIfPresent(status, forKey: .status)
        try c.encodeIfPresent(due, forKey: .due)
        try c.encodeIfPresent(theater, forKey: .theater)
        try c.encodeIfPresent(missions_done, forKey: .missions_done)
        try c.encodeIfPresent(missions_total, forKey: .missions_total)
        try c.encodeIfPresent(comments, forKey: .comments)
        try c.encodeIfPresent(pinned, forKey: .pinned)
    }
}

struct RoadmapPayload: Decodable {
    let project: String
    let campaigns: [RoadmapCampaign]?
    let next: String?
    let missions: [RoadmapMission]
    let doc: RoadmapDoc?

    private enum CodingKeys: String, CodingKey {
        case project, campaigns, missions, next, doc
        case legacyCampaigns = "milestones", legacyMissions = "phases"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decode(String.self, forKey: .project)
        campaigns = try c.decodeIfPresent([RoadmapCampaign].self, forKey: .campaigns)
            ?? c.decodeIfPresent([RoadmapCampaign].self, forKey: .legacyCampaigns)
        next = try c.decodeIfPresent(String.self, forKey: .next)
        missions = try c.decodeIfPresent([RoadmapMission].self, forKey: .missions)
            ?? c.decodeIfPresent([RoadmapMission].self, forKey: .legacyMissions) ?? []
        doc = try c.decodeIfPresent(RoadmapDoc.self, forKey: .doc)
    }

    static func decodeCLIOutput(_ output: String) throws -> RoadmapPayload {
        try JSONDecoder().decode(RoadmapPayload.self, from: Data(output.utf8))
    }

    static func readFailure(_ detail: String) -> String {
        let message = detail.trimmingCharacters(in: .whitespacesAndNewlines)
        let suffix = message.isEmpty ? "" : " " + String(message.prefix(180))
        return "Roadmap couldn't refresh; stored data was not changed.\(suffix)"
    }

    static func decodeFailure(_ error: Error) -> String {
        "Roadmap response couldn't be decoded; stored data was not changed. "
            + String(error.localizedDescription.prefix(180))
    }
}

// RoadmapDoc mirrors the Go roadmapDocInfo: the project's ROADMAP.md content.
struct RoadmapDoc: Codable, Hashable {
    let path: String
    let content: String
}

// RoadmapPreview is the hermetic fixture for the UI-audit harness: a set of
// missions plus a pre-computed health summary, so a snapshot renders deterministic
// content without a CLI subprocess.
struct RoadmapPreview {
    let missions: [RoadmapMission]
    let passed: Int
    let total: Int
    let failing: [HealthSummary.Failing]
    var docContent: String? = nil
    var campaigns: [RoadmapCampaign] = []
    var next: String = ""
}

// The `commandem health <proj> --json` shape: {projects:[{name,passed,total,checks}]}.
struct HealthPayload: Codable {
    let projects: [HealthProject]
}

struct HealthProject: Codable {
    let name: String
    let passed: Int
    let total: Int
    let checks: [HealthCheck]
}

struct HealthCheck: Codable {
    let name: String
    let status: String   // pass | warn | fail
    let message: String
}

// HealthSummary is the view model for the strip: a letter grade + the failing/
// warning checks rendered as chips.
struct HealthSummary {
    let passed: Int
    let total: Int
    let failing: [Failing]

    struct Failing: Hashable {
        let name: String
        let label: String
        let message: String
        let warn: Bool
    }

    // Direct init for the preview/snapshot fixture.
    init(passed: Int, total: Int, failing: [Failing]) {
        self.passed = passed
        self.total = total
        self.failing = failing
    }

    init(_ p: HealthProject) {
        passed = p.passed
        total = p.total
        failing = p.checks
            .filter { $0.status == "fail" || $0.status == "warn" }
            .map { Failing(name: $0.name,
                           label: $0.name.replacingOccurrences(of: "_", with: " "),
                           message: $0.message,
                           warn: $0.status == "warn") }
    }

    // Letter grade from the pass ratio -- opinionated, mirrors the CLI's spirit.
    var grade: String {
        guard total > 0 else { return "-" }
        let r = Double(passed) / Double(total)
        switch r {
        case 1.0: return "A"
        case 0.9...: return "A-"
        case 0.8...: return "B"
        case 0.65...: return "C"
        case 0.5...: return "D"
        default: return "F"
        }
    }

    var gradeColor: Color {
        guard total > 0 else { return .secondary }
        let r = Double(passed) / Double(total)
        if r >= 0.9 { return .green }
        if r >= 0.65 { return .orange }
        return .red
    }
}

// Local-draft mission title field: typing edits @State HERE, so a keystroke
// invalidates one field instead of `missions` (which displayOrder + every row
// reads -- a full 30-row re-measure per keystroke, a driver of the
// 2026-08-09 detail:Roadmap wedge). Commits on submit; an external reload
// (title changed by the CLI underneath) reseeds the draft.
/// A mission title that is only a REAL TextField while it is being edited.
///
/// Every SwiftUI TextField is an AppKit NSTextField behind a
/// PlatformViewRepresentableAdaptor, and a representable runs updateNSView on
/// every update of the view that hosts it. This pane renders one row per
/// mission, and commandem's own roadmap is 142 missions -- so the roadmap
/// companion, which sits open beside the chat by DEFAULT, kept 142 live AppKit
/// text fields updating in lockstep. That adaptor chain dominated every freeze
/// sample of the 2026-08-11 campaign (608 samples in one), and the attribution
/// finally named the view outright: "views=MissionTitleField x13".
///
/// Idle rows are now plain Text, which lays out with no representable at all.
/// Clicking a title swaps that ONE row to a TextField and focuses it, so
/// editing behaves as before -- the cost is paid for the row you are editing
/// instead of for all 142 you are not.
private struct MissionTitleField: View {
    @Environment(\.renderContext) private var renderContext
    /// Max chars the idle title TYPESETS. Layout cost, not storage: the full
    /// title stays in the manifest and the edit field.
    static let titleDisplayCap = 280
    /// Max chars the hover tooltip carries. A tooltip is a render surface
    /// too (one NSToolTip window typesets it all at once), and the attach
    /// string is re-registered per row update -- so it gets a budget like
    /// every other display slice.
    static let titleTooltipCap = 1000

    let title: String
    let isEditing: Bool
    let onBeginEdit: () -> Void
    let onCommit: (String) -> Void
    @State private var draft = ""
    @FocusState private var focused: Bool
    var body: some View {
        let _ = RenderWatch.tick("MissionTitleField", context: renderContext)
        Group {
            if isEditing {
                TextField("Mission title", text: $draft)
                    .textFieldStyle(.plain)
                    .font(.callout)
                    .focused($focused)
                    .onSubmit { onCommit(draft) }
                    .onAppear { draft = title; focused = true }
            } else {
                // SLICED + LINE-LIMITED, and this is load-bearing, not
                // cosmetic. The TextField -> Text conversion (mission 143)
                // traded a single-line CLIPPING control for WRAPPING text --
                // and this repo's own roadmap carries mission titles up to
                // 3,445 chars (twenty over 1KB), so 146 rows typeset
                // multi-kilobyte strings on every layout re-proposal: the
                // 2026-08-12 09:24 instant freeze (open app -> open roadmap
                // -> HANG 5.5s pane=detail:Roadmap, 39s after launch). The
                // recorded lesson applies verbatim: a read/IO cap is NOT a
                // render cap -- the budget is what a single Text LAYS OUT.
                // Slice bounds the typeset length; lineLimit bounds the
                // height; hover + edit still reach the full title.
                Text(title.isEmpty ? "Mission title"
                     : String(title.prefix(Self.titleDisplayCap))
                       + (title.count > Self.titleDisplayCap ? "…" : ""))
                    .font(.callout)
                    .lineLimit(2)
                    .truncationMode(.tail)
                    .foregroundStyle(title.isEmpty ? .tertiary : .primary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentShape(Rectangle())
                    .onTapGesture { onBeginEdit() }
                    // The tooltip is CAPPED too (mission 147). .help(title) was
                    // the last per-row consumer of the FULL multi-KB string:
                    // every row update re-registers its NSToolTip with the
                    // whole title, and a hover would typeset it into one
                    // giant tooltip window. A 3.4KB tooltip was never
                    // readable anyway; the full title stays in the edit
                    // field (click) and the manifest.
                    .help(title.isEmpty ? "Click to rename this mission"
                          : String(title.prefix(Self.titleTooltipCap))
                            + (title.count > Self.titleTooltipCap ? " …" : ""))
            }
        }
    }
}


/// The "Next" banner, as an EQUATABLE CHILD STRUCT rather than a computed var
/// on the pane.
///
/// This pane's own doctrine, applied where it had not been: a section built as
/// a method on the view inherits the view's EVERY invalidation, so the banner
/// re-laid out on each published change even though its only inputs are two
/// strings that change when the roadmap does. Same reasoning that made
/// ChatMessageRow and MissionStageRow structs.
///
/// `==` deliberately ignores the closure -- a fresh capturing closure on every
/// parent body evaluation would make equality always false and the conformance
/// decorative, which is precisely how this optimization fails silently
/// elsewhere in this project. The closure is a dispatch channel, not state.
// RoadmapMissionHeader: the "Missions" title + list/board switcher as an Equatable
// LEAF (== on missionView) so a model publish that doesn't change the selected
// view skips it -- the header was ~230us/tick when rebuilt inline in the body
// (missions.header in CompanionSlotProbeTests), even after the Picker->buttons
// cut, because a body-inline HStack re-lays every tick. Two buttons, NOT a
// segmented Picker: a Picker is an AppKitPopUpAdaptor doing uncached CFBundle
// label lookups on each pass, the cost this pane has bottomed out in before.
struct RoadmapMissionHeader: View, Equatable {
    let missionView: RoadmapView.MissionView
    var onSelect: (RoadmapView.MissionView) -> Void
    /// Opens the mission search (excluded from ==, like onSelect).
    var onSearch: (() -> Void)? = nil

    static func == (a: Self, b: Self) -> Bool { a.missionView == b.missionView }

    var body: some View {
        HStack(spacing: Space.sm) {
            Text("Missions").font(.headline)
            Spacer(minLength: Space.sm)
            if let onSearch {
                Button(action: onSearch) {
                    Image(systemName: "magnifyingglass").frame(width: 22, height: 18)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Find mission")
                .help("Find mission (⌘F)")
            }
            RoadmapViewToggle(missionView: missionView, onSelect: onSelect)
        }
    }
}

/// The List | Board toggle, shared by the Missions heading (board mode) and the
/// project header row (list mode).
struct RoadmapViewToggle: View, Equatable {
    let missionView: RoadmapView.MissionView
    var onSelect: (RoadmapView.MissionView) -> Void

    static func == (a: Self, b: Self) -> Bool { a.missionView == b.missionView }

    var body: some View {
        HStack(spacing: 2) {
            ForEach([RoadmapView.MissionView.list, .board], id: \.self) { v in
                Button { onSelect(v) } label: {
                    Image(systemName: v == .list
                          ? "list.bullet"
                          : "square.grid.3x1.below.line.grid.1x2")
                        .frame(width: 34, height: 18)
                        .background(RoundedRectangle(cornerRadius: Radius.sm)
                            .fill(missionView == v
                                  ? Color.secondary.opacity(0.22)
                                  : Color.clear))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(v == .list ? "List view" : "Board view")
                .accessibilityAddTraits(missionView == v ? [.isSelected] : [])
            }
        }
        .help("List edits missions; Board shows them as status lanes")
    }
}

struct RoadmapNextActionRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let nextAction: String
    let project: String
    let onWork: (String) -> Void

    #if DEBUG
    /// Knob check: this project has OBSERVED EquatableView's == not being
    /// called, so an Equatable conformance can be pure decoration. An arm that
    /// credits a win to equatability has to show this moved.
    nonisolated(unsafe) static var eqCallsForTesting = 0
    #endif

    static func == (a: Self, b: Self) -> Bool {
        #if DEBUG
        eqCallsForTesting += 1
        #endif
        return a.nextAction == b.nextAction && a.project == b.project
    }

    var body: some View {
        let _ = RenderWatch.tick("RoadmapNextActionRow", context: renderContext)
        // ONE line (13 section 2): "Next: <title>" and a text link. The text is
        // flattened and capped by PlanNextLine (mission 147's lesson: `next`
        // embeds a mission title verbatim); the button still sends the full text.
        HStack(spacing: Space.sm) {
            Text("Next").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
            Text(PlanNextLine.text(nextAction))
                .font(.callout).lineLimit(1).truncationMode(.tail)
            Spacer(minLength: Space.sm)
            Button { onWork(nextAction) } label: { Text(ConversationLanguage.workInChat) }
                .buttonStyle(.link).font(.caption)
                .help("Tee this up in \(project)'s chat composer to review and send")
        }
        .frame(height: 22)
    }
}


/// Watching the manifest, so a mission completed by someone else appears.
///
/// OWNER REPORT (2026-08-21): "when a project completes missions in real-time,
/// why aren't they updated in the roadmap and moved to completed?" Because
/// nothing was watching. The pane loaded on mount and on YOUR edits; an AGENT
/// writing the manifest from a chat turn -- which is how missions actually get
/// completed here, given the standing directive to keep the roadmap current --
/// left a stale page until a manual Reload or a project switch. The reported
/// symptom is the exact one: a mission flips to done in the file and stays in
/// the open list on screen.
///
/// This poll runs in a view task. Inline layouts watch the manifest; split
/// layouts also watch the directories changed by atomic record replacement.
@MainActor
enum RoadmapManifestWatch {
    static let interval: UInt64 = 2_000_000_000

    /// Both manifest names, because the rename is mid-flight in the wild: a
    /// repo may carry either, and watching only one silently never fires.
    static func url(project: String, model: CommandemModel) -> URL? {
        guard let dir = model.projects.first(where: { $0.name == project })?.workingDir,
              !dir.isEmpty else { return nil }
        let base = URL(fileURLWithPath: (dir as NSString).expandingTildeInPath)
        for name in ["commandem.toml", "polaris.toml"] {
            let u = base.appendingPathComponent(name)
            if FileManager.default.fileExists(atPath: u.path) { return u }
        }
        return nil
    }

    static func modified(project: String, model: CommandemModel) -> Date? {
        guard let manifest = url(project: project, model: model) else { return nil }
        let files = FileManager.default
        func stamp(_ url: URL) -> Date? {
            (try? files.attributesOfItem(atPath: url.path))?[.modificationDate] as? Date
        }
        let inline = stamp(manifest)
        let root = manifest.deletingLastPathComponent().appendingPathComponent(".commandem/roadmap")
        guard let marker = stamp(root.appendingPathComponent("roadmap.toml")) else { return inline }
        return [inline, marker, stamp(root), stamp(root.appendingPathComponent("missions")),
                stamp(root.appendingPathComponent("campaigns"))].compactMap { $0 }.max()
    }
}

/// The mission card's background band + fill + border, with a PER-ROW hover
/// highlight. Owns its own `hovered` @State so a mouse move over one card
/// re-renders only THAT card -- never a shared `hoveredMission` on the pane,
/// which the render doctrine forbids (a shared hover var read by every row
/// re-renders all 30 cards on each transition). Still ONE ZStack / one
/// `.background` / no new layout container, so the single-secondary-measure
/// property the missionRow comment depends on is preserved.
private struct MissionCardBackground: View {
    let color: Color
    @State private var hovered = false
    var body: some View {
        ZStack(alignment: .leading) {
            RoundedRectangle(cornerRadius: Radius.sm).fill(color.opacity(hovered ? 0.14 : 0.07))
            RoundedRectangle(cornerRadius: Radius.sm)
                .strokeBorder(color.opacity(hovered ? 0.38 : 0.20), lineWidth: 1)
            RoundedRectangle(cornerRadius: 1.5).fill(color).frame(width: 3)
                .padding(.vertical, 1)
        }
        // Track the WHOLE card: the background view fills the row frame, and a
        // tracking area on it fires for a hover anywhere over the card,
        // including over the on-top buttons (their own tracking areas are
        // additive, not blocking). contentShape makes the hit area the full
        // rect rather than just the drawn (translucent) pixels.
        .contentShape(Rectangle())
        .onHover { hovered = $0 }
    }
}
