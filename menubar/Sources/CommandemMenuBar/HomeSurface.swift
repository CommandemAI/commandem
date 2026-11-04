import SwiftUI

// The shared visual language of the all-projects Home (Mission m-3e8cf49c,
// phase 1 of the home redesign; committee synthesis 2026-11-04).
//
// Trigger: the lower half of Home had no container language (bare mono text,
// four row grammars, blue doing four jobs). Evidence: the aesthetics judge
// graded the top fold B and the lower half D+. Change: ONE section card, ONE
// row grammar, ONE meter, and a tone vocabulary where each colour has a single
// meaning. Short lists compose rows directly (the render-doctrine exception);
// anything that can grow is capped by its caller.

/// Colour with one meaning each. Amber is reserved for "this waits on a
/// person", red for "a thing or a source failed", green for "verified healthy".
/// Everything else is neutral; the system accent is only for the one
/// interactive primary action. Blue no longer means active, link, border and
/// info at once.
enum HomeTone: Equatable {
    case needsYou, failed, good, neutral

    var color: Color {
        switch self {
        case .needsYou: return StatusPalette.warn
        case .failed: return StatusPalette.bad
        case .good: return StatusPalette.good
        case .neutral: return .secondary
        }
    }
}

/// Type roles. Proportional everywhere; monospaced digits only for numbers.
/// Secondary text is 12 pt and one step lighter than `.secondary`'s default
/// weight on the dark surfaces the judges flagged (10-11 pt grey was
/// borderline contrast).
enum HomeType {
    static let secondary = Font.system(size: 12)
    static let secondaryColor = Color.primary.opacity(0.62)
    static let number = Font.system(size: 12, weight: .medium).monospacedDigit()
    static let value = Font.system(size: 13, weight: .semibold).monospacedDigit()
    static let label = Font.system(size: 12)
}

struct HomeCountBadge: View, Equatable {
    let count: Int
    var tone: HomeTone = .neutral

    var body: some View {
        Text("\(count)")
            .font(.system(size: 11, weight: .semibold).monospacedDigit())
            .foregroundStyle(tone == .neutral ? HomeType.secondaryColor : tone.color)
            .padding(.horizontal, 6).padding(.vertical, 1)
            .background(tone.color.opacity(0.16), in: Capsule())
            .accessibilityLabel("\(count)")
    }
}

extension View {
    /// The one card surface: same fill, radius, padding and hairline for every
    /// Home module.
    func homeCardSurface(tint: Color? = nil) -> some View {
        self
            .padding(Space.md)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.07),
                           in: RoundedRectangle(cornerRadius: Radius.md))
            .overlay(RoundedRectangle(cornerRadius: Radius.md)
                .strokeBorder((tint ?? Color.secondary).opacity(tint == nil ? 0.14 : 0.30), lineWidth: 1))
    }
}

/// The shared section card: header (icon, title, count, trailing accessory)
/// over content. Every Home module that has content uses it.
struct HomeCard<Accessory: View, Content: View>: View {
    let title: String
    var systemImage: String?
    var count: Int?
    var tone: HomeTone
    let accessory: Accessory
    let content: Content

    init(_ title: String, systemImage: String? = nil, count: Int? = nil,
         tone: HomeTone = .neutral,
         @ViewBuilder accessory: () -> Accessory,
         @ViewBuilder content: () -> Content) {
        self.title = title
        self.systemImage = systemImage
        self.count = count
        self.tone = tone
        self.accessory = accessory()
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                if let systemImage {
                    Image(systemName: systemImage)
                        .font(.system(size: 12))
                        .foregroundStyle(tone == .neutral ? HomeType.secondaryColor : tone.color)
                        .accessibilityHidden(true)
                }
                Text(title).font(.subheadline.weight(.semibold))
                if let count { HomeCountBadge(count: count, tone: tone) }
                Spacer(minLength: Space.sm)
                accessory
            }
            content
        }
        .homeCardSurface(tint: tone == .needsYou ? tone.color : nil)
        .accessibilityElement(children: .contain)
    }
}

extension HomeCard where Accessory == EmptyView {
    init(_ title: String, systemImage: String? = nil, count: Int? = nil,
         tone: HomeTone = .neutral, @ViewBuilder content: () -> Content) {
        self.init(title, systemImage: systemImage, count: count, tone: tone,
                  accessory: { EmptyView() }, content: content)
    }
}

/// An empty module collapses to ONE line: icon, title, what "nothing" means.
struct HomeEmptyLine: View, Equatable {
    let title: String
    let detail: String
    var systemImage: String = "checkmark.circle"
    var tone: HomeTone = .good

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: systemImage)
                .font(.system(size: 13))
                .foregroundStyle(tone.color)
                .accessibilityHidden(true)
            Text(title).font(.callout.weight(.semibold))
            Text(detail).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                .lineLimit(2)
            Spacer(minLength: 0)
        }
        .homeCardSurface()
        .accessibilityElement(children: .combine)
    }
}

/// A source that failed to load. It must never look like "nothing": red, says
/// what could not be read, and offers a retry. `since` names how old the rows
/// still shown above it are, when there are any.
struct HomeFailureLine: View {
    let source: String
    var detail: String? = nil
    var staleNote: String? = nil
    var onRetry: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 12))
                .foregroundStyle(HomeTone.failed.color)
                .accessibilityHidden(true)
            Text("Couldn't read \(source)")
                .font(.callout.weight(.semibold))
            Text([detail, staleNote].compactMap { $0 }
                .map { $0.hasSuffix(".") ? $0 : $0 + "." }.joined(separator: " "))
                .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                .lineLimit(2)
            Spacer(minLength: 0)
            if let onRetry {
                Button("Retry", action: onRetry).controlSize(.small)
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Couldn't read \(source)")
    }
}

/// The one row grammar: leading mark, title with small badges, one secondary
/// line, trailing meta, trailing action. Used by Needs you, Working now and
/// anything else that lists things.
struct HomeRow<Leading: View, Trailing: View>: View {
    let title: String
    var badges: [HomeBadge] = []
    var detail: String? = nil
    var meta: String? = nil
    let leading: Leading
    let trailing: Trailing

    init(title: String, badges: [HomeBadge] = [], detail: String? = nil, meta: String? = nil,
         @ViewBuilder leading: () -> Leading, @ViewBuilder trailing: () -> Trailing) {
        self.title = title
        self.badges = badges
        self.detail = detail
        self.meta = meta
        self.leading = leading()
        self.trailing = trailing()
    }

    var body: some View {
        HStack(alignment: .center, spacing: Space.sm) {
            leading
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(title).font(Typography.projectName).lineLimit(1).truncationMode(.tail)
                    ForEach(badges) { HomeBadgeView(badge: $0) }
                }
                if let detail, !detail.isEmpty {
                    Text(detail).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                        .lineLimit(2).fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer(minLength: Space.sm)
            if let meta, !meta.isEmpty {
                Text(meta).font(HomeType.number).foregroundStyle(HomeType.secondaryColor)
            }
            trailing
        }
        .padding(.vertical, 2)
    }
}

struct HomeBadge: Identifiable, Equatable {
    let text: String
    var tone: HomeTone = .neutral
    var id: String { text + "|" + String(describing: tone) }
}

struct HomeBadgeView: View {
    let badge: HomeBadge
    var body: some View {
        Text(badge.text)
            .font(.system(size: 11, weight: .medium))
            .foregroundStyle(badge.tone == .neutral ? HomeType.secondaryColor : badge.tone.color)
            .padding(.horizontal, 6).padding(.vertical, 1)
            .background(badge.tone.color.opacity(badge.tone == .neutral ? 0.12 : 0.16), in: Capsule())
            .lineLimit(1)
    }
}

/// A real meter: a 4 pt capsule. Unknown is shown as an empty track plus a
/// caller-supplied label, never as 0%. Amber only when the value asks for
/// attention; otherwise a neutral fill (colour keeps one meaning).
struct HomeMeter: View, Equatable {
    let fraction: Double?
    var width: CGFloat = 56

    private var clamped: Double? { fraction.map { min(1, max(0, $0)) } }
    private var fill: Color {
        guard let f = fraction else { return .clear }
        if f >= 1 { return HomeTone.failed.color }
        if f >= 0.85 { return HomeTone.needsYou.color }
        return Color.primary.opacity(0.55)
    }

    var body: some View {
        ZStack(alignment: .leading) {
            Capsule().fill(Color.secondary.opacity(0.22))
            if let f = clamped {
                Capsule().fill(fill).frame(width: width * CGFloat(f))
            }
        }
        .frame(width: width, height: 4)
        .accessibilityHidden(true)
    }
}

/// A collapsed-by-default section: one line header that expands in place.
/// Content is not built while collapsed, so a collapsed module starts no fetch
/// and costs no layout. Expansion lives in the caller's storage.
struct HomeCollapsible<Content: View>: View {
    let title: String
    var summary: String? = nil
    var systemImage: String
    @Binding var expanded: Bool
    let content: Content

    init(_ title: String, summary: String? = nil, systemImage: String,
         expanded: Binding<Bool>, @ViewBuilder content: () -> Content) {
        self.title = title
        self.summary = summary
        self.systemImage = systemImage
        self._expanded = expanded
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Button {
                expanded.toggle()
            } label: {
                HStack(spacing: Space.sm) {
                    Image(systemName: expanded ? "chevron.down" : "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(HomeType.secondaryColor)
                        .frame(width: 12)
                    Image(systemName: systemImage)
                        .font(.system(size: 12)).foregroundStyle(HomeType.secondaryColor)
                    Text(title).font(.subheadline.weight(.semibold))
                    if let summary, !expanded {
                        Text(summary).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                            .lineLimit(1)
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("\(title), \(expanded ? "expanded" : "collapsed")")
            .accessibilityHint(expanded ? "Collapse" : "Expand")
            if expanded { content }
        }
        .homeCardSurface()
    }
}
