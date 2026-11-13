import SwiftUI

// One resolved description of how a chat turn LOOKS, read by BOTH renderers
// (design review 11 sections 1b, 3 and 6).
//
// TRIGGER: the settled TextKit document and the newest six SwiftUI rows drew
// the same message differently: the tail gave an agent a grey 0.22 fill and a
// fixed 560pt width and an 11pt label; the document gave it no fill, a
// pane-relative width and a 12pt label. A message changed shape when it aged
// from row 6 into the document, and nothing in the repo compared the two.
// MECHANISM: each renderer carried its own literals. CHANGE: the values live
// here, as pure functions of (look prefs, bubble colour, body size, radius,
// pane width), and both renderers read them; ChatLookParityTests asserts the
// two paths resolve the same values.

/// Where a turn's text may sit in the pane. One rule for both renderers.
enum TranscriptLane {
    struct Column: Equatable {
        var x: CGFloat
        var width: CGFloat
    }

    /// The lane-relevant slice of the look.
    struct Look: Equatable {
        /// Text-lane width in points; 0 = the automatic rule (78% of the pane,
        /// at most 840, at least 220).
        var measure: CGFloat = 0
        var centered = false
        /// True when the user turn is a bubble (solid or tint). False for the
        /// stripe/flat document looks, whose column is the measure itself.
        var bubbled = true

        /// The default look draws exactly what it always did.
        var isDefault: Bool { measure == 0 && !centered }
    }

    static let gutter: CGFloat = 22
    /// Extra width a bubbled column gets beyond the text lane, so a user
    /// bubble (trailing) and an agent bubble (leading) can sit on opposite
    /// sides of a centred column.
    static let bubbledColumnExtra: CGFloat = 240
    static let bubblePadding: CGFloat = 24

    static func maximumTextWidth(pane: CGFloat, measure: CGFloat) -> CGFloat {
        TranscriptLookPrefs.maximumTextWidth(pane: pane, measure: measure)
    }

    /// The column all text is confined to. `x` and `width` are in the text
    /// container's own coordinates (the container is already inset).
    static func column(pane: CGFloat, look: Look) -> Column {
        guard pane.isFinite, pane > 0 else { return .init(x: 0, width: max(0, pane)) }
        if look.isDefault { return .init(x: 0, width: pane) }
        var cap = pane
        if look.measure > 0 { cap = look.bubbled ? look.measure + bubbledColumnExtra : look.measure }
        let width = min(pane, max(1, cap))
        if look.centered { return .init(x: max(0, (pane - width) / 2), width: width) }
        // Leading-anchored with a gutter when a measure applies; a pane
        // narrower than the measure simply fills.
        let x = look.measure > 0 ? min(gutter, max(0, pane - width)) : 0
        return .init(x: x, width: min(width, pane - x))
    }

    /// A bubble's own lane inside the column: hugs its text (`intrinsic`),
    /// capped by the measure rule; a user bubble sits at the column's
    /// trailing end, an agent's at its leading end.
    static func bubbleLane(pane: CGFloat, look: Look, isUser: Bool, intrinsic: CGFloat) -> Column {
        let col = column(pane: pane, look: look)
        let textWidth = min(maximumTextWidth(pane: col.width, measure: look.measure), max(1, intrinsic))
        let width = min(col.width, textWidth + bubblePadding)
        return .init(x: isUser ? col.x + col.width - width : col.x, width: width)
    }
}

/// The values a renderer draws a turn with. Equal across renderers by
/// construction; `resolve` is the only place they are computed.
struct TranscriptRowLook: Equatable {
    /// How the USER turn is painted.
    enum User: Equatable {
        /// Saturated bubble with inverse text (today's default).
        case solid
        /// Soft tinted bubble, label-colour text.
        case tint
        /// Tinted block with an accent left stripe (the document look).
        case stripe
        /// A left stripe only, no fill (the console look).
        case rule
        /// No bubble and no stripe: flat text (the None colour).
        case plain
    }

    var user: User
    var agentSoft: Bool
    var userFillAlpha: CGFloat
    var agentFillAlpha: CGFloat
    /// Sender label point size (the document's 12pt at 100% zoom).
    var labelSize: CGFloat
    var radius: CGFloat
    var lane: TranscriptLane.Look

    /// A bubble that hugs its text (solid or tint), as opposed to a column of
    /// document text. Agents are lane-limited under the same rule.
    var userBubbled: Bool { user == .solid || user == .tint }
    /// User text is white only on the saturated fill.
    var userTextInverse: Bool { user == .solid }
    /// The agent's text is lane-limited whenever the look is a bubble look.
    var agentLaneLimited: Bool { lane.bubbled }

    /// Space before a headed turn: 20 for the document look, 12 for the log,
    /// 16 otherwise (today's value).
    var turnGap: CGFloat { user == .stripe ? 20 : (user == .rule ? 12 : 16) }

    static let softAgentAlpha: CGFloat = 0.14
    static let tintAlpha: CGFloat = 0.18
    static let stripeAlpha: CGFloat = 0.08

    static func resolve(look: TranscriptLookPrefs.Values, bubbleName: String,
                        bodySize: CGFloat, radius: CGFloat) -> TranscriptRowLook {
        let flat = bubbleName == "None"
        let user: User
        switch look.userFill {
        case .solid: user = flat ? .plain : .solid
        case .tint: user = .tint
        case .stripe: user = flat ? .rule : .stripe
        }
        let alpha: CGFloat
        switch user {
        case .solid: alpha = 1
        case .tint: alpha = tintAlpha
        case .stripe: alpha = stripeAlpha
        case .rule, .plain: alpha = 0
        }
        // `bubbled` governs the width rule. Flat solid is not constrained (it
        // never was); stripe/rule are document columns.
        let bubbled = user == .solid || user == .tint
        return .init(user: user, agentSoft: look.agentFill == .soft, userFillAlpha: alpha,
                     agentFillAlpha: look.agentFill == .soft ? softAgentAlpha : 0,
                     labelSize: max(bodySize - 2, 10), radius: radius,
                     lane: .init(measure: look.measure, centered: look.column == .centered, bubbled: bubbled))
    }
}

extension TranscriptDoc.Style {
    /// The document renderer's resolved look.
    var rowLook: TranscriptRowLook {
        var v = TranscriptLookPrefs.Values()
        v.userFill = userFill; v.agentFill = agentFill; v.measure = measure; v.column = column
        return .resolve(look: v, bubbleName: bubbleName, bodySize: bodySize, radius: bubbleRadius)
    }

    /// True for the flat and document looks: no bubble that hugs its text,
    /// the whole column is document text (was `style.flat`).
    var documentLook: Bool { !rowLook.lane.bubbled }
}

/// The live rows' width rule: a single-child layout that confines its child
/// to the SAME column the document's text container uses and aligns it to the
/// user's trailing or the agent's leading end. It replaces the old
/// `HStack { Spacer; bubble.frame(maxWidth: 560); Spacer }`, whose fixed 560
/// ignored the pane. One child, no alignment-guide queries: it adds no
/// negotiation depth.
struct TranscriptLaneLayout: Layout {
    /// Test instrument: child measurements since reset.
    nonisolated(unsafe) static var childMeasureCount = 0
    private func measure(_ child: LayoutSubview, _ p: ProposedViewSize) -> CGSize {
        Self.childMeasureCount += 1
        return child.sizeThatFits(p)
    }
    var look: TranscriptRowLook
    var isUser: Bool
    /// False for flat / document text: the child gets the whole column.
    var constrained: Bool

    private func lane(pane: CGFloat, childIdeal: CGFloat) -> TranscriptLane.Column {
        if constrained {
            return TranscriptLane.bubbleLane(pane: pane, look: look.lane, isUser: isUser, intrinsic: childIdeal)
        }
        return TranscriptLane.column(pane: pane, look: look.lane)
    }

    /// Per-pass memo: the child's ideal width, and its size at one proposal.
    /// SwiftUI reuses the cache between sizeThatFits and placeSubviews until
    /// the subviews change, so a row is measured once per question, not four times.
    struct Cache {
        var ideal: CGFloat?
        var sized: (width: CGFloat, height: CGFloat?, size: CGSize)?
    }
    func makeCache(subviews: Subviews) -> Cache { Cache() }
    func updateCache(_ cache: inout Cache, subviews: Subviews) { cache = Cache() }

    /// The ideal width is needed only to hug a bubble; document columns skip it.
    private func ideal(_ child: LayoutSubview, _ cache: inout Cache) -> CGFloat {
        if let i = cache.ideal { return i }
        let i = measure(child, .init(width: nil, height: nil)).width
        cache.ideal = i
        return i
    }

    private func size(_ child: LayoutSubview, width: CGFloat, height: CGFloat?, _ cache: inout Cache) -> CGSize {
        // Keyed by width alone: placement re-asks with the final height, but the
        // child's width at this lane does not depend on it.
        if let s = cache.sized, s.width == width { return s.size }
        let size = measure(child, .init(width: width, height: height))
        cache.sized = (width, height, size)
        return size
    }

    private func laneFor(pane: CGFloat, _ child: LayoutSubview, _ cache: inout Cache) -> TranscriptLane.Column {
        lane(pane: pane, childIdeal: constrained ? ideal(child, &cache) : 0)
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout Cache) -> CGSize {
        guard let child = subviews.first else { return .zero }
        guard let pane = proposal.width, pane.isFinite else { return measure(child, proposal) }
        let l = laneFor(pane: pane, child, &cache)
        let s = size(child, width: l.width, height: proposal.height, &cache)
        return CGSize(width: pane, height: s.height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout Cache) {
        guard let child = subviews.first else { return }
        let l = laneFor(pane: bounds.width, child, &cache)
        let col = TranscriptLane.column(pane: bounds.width, look: look.lane)
        var x = col.x
        var width = l.width
        if constrained {
            let w = min(size(child, width: l.width, height: bounds.height, &cache).width, l.width)
            x = isUser ? col.x + col.width - w : col.x
            width = w
        }
        child.place(at: CGPoint(x: bounds.minX + x, y: bounds.minY), anchor: .topLeading,
                    proposal: .init(width: width, height: bounds.height))
    }
}
