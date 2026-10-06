import Foundation

/// The current preset state of one gesture family, reported for the Settings
/// Standard / Custom / Disabled toggles. A preset is a derived description of
/// the loaded document, never a stored field, and never enables capture.
public enum GestureFamilyPreset: String, Equatable, Sendable {
    /// No recognized binding for this family on the current platform.
    case empty
    /// Only inherited defaults, nothing overridden or suppressed.
    case standard
    /// At least one active override, nothing suppressed.
    case custom
    /// Every resolved input for this family is explicitly suppressed.
    case disabled
    /// A combination (some active, some suppressed) that no single preset names.
    case mixed
}

/// A read-only, per-family view of a loaded configuration, resolved for ONE
/// current platform. Bindings are classified exactly as the persistence design
/// requires: active (this platform, enabled), suppressed (this platform,
/// explicitly disabled), foreign (a known binding retained but inactive because
/// it targets another platform), and a count of inert entries (unknown or
/// future shapes preserved for round-trip but never activatable). Classifying
/// is inspection only; a candidate still needs the caller's explicit eligibility
/// decision and the resolver before any runtime use.
public struct GestureFamilyReport: Equatable, Sendable {
    public let family: GestureFamily
    public let preset: GestureFamilyPreset
    public let active: [GestureBinding]
    public let suppressed: [GestureBinding]
    public let foreign: [GestureBinding]
    public let inert: Int

    public var isEmpty: Bool {
        active.isEmpty && suppressed.isEmpty && foreign.isEmpty && inert == 0
    }
}

/// A duplicate-ownership conflict surfaced BEFORE a record or import replaces an
/// existing owner. The design requires recording and importing to disclose an
/// occupied input (Save / Replace / Cancel) rather than silently evicting the
/// prior owner. `incumbent` is nil when the input is reserved by an inert
/// (unreadable) entry whose action cannot be named. Because an input key encodes
/// its own gesture family, a single conflict is always within one family; a
/// candidate SET spanning families is reviewed against the whole multi-family
/// document in one pass.
public struct GestureBindingOwnershipConflict: Equatable, Sendable {
    public let input: GestureInput
    public let incumbent: ActionRef?
    public let incumbentDisabled: Bool
    public let candidate: ActionRef

    public init(input: GestureInput, incumbent: ActionRef?, incumbentDisabled: Bool, candidate: ActionRef) {
        self.input = input
        self.incumbent = incumbent
        self.incumbentDisabled = incumbentDisabled
        self.candidate = candidate
    }
}

/// A family-aware aggregate over the single versioned defaults-plus-overrides
/// document. It does NOT re-persist: loading, atomic save, and corruption
/// recovery remain `GestureConfigurationStore`, and every mutation flows back
/// through `GestureConfigurationEditor` so byte fidelity, the whole-document
/// audit, and the inert / future / duplicate refusals are inherited unchanged.
/// What it adds is the per-family + per-platform reasoning the Settings
/// persistence section mandates: family presets, platform-support
/// classification (retained-but-inactive foreign entries, preserved inert
/// entries), whole-family disable/reset, and duplicate-ownership review.
public struct GestureBindingFamilies: Sendable {
    public let platform: GesturePlatform
    public let reports: [GestureFamilyReport]
    /// Inert entries whose input could not be recognized, so they cannot be
    /// attributed to any family. Preserved in the document, never activatable.
    public let unattributedInert: Int

    /// Classify a loaded document for one current platform. Pure inspection; it
    /// reads the document's preserved entries directly and never calls the
    /// editor, so it works even for a document carrying inert or foreign-platform
    /// entries that the editor would refuse to author.
    public init(document: GestureConfigurationDocument, platform: GesturePlatform) {
        self.platform = platform

        // Inputs contaminated by an inert entry in either layer are never safely
        // activatable, even when the other layer holds a readable binding.
        var inertInputs: Set<GestureInput> = []
        var unattributed = 0
        var inertByFamily: [GestureFamily: Int] = [:]
        for entry in document.defaults + document.overrides {
            guard case .inert(_, let recognized) = entry else { continue }
            if let recognized {
                inertInputs.insert(recognized)
                inertByFamily[recognized.family, default: 0] += 1
            } else {
                unattributed += 1
            }
        }

        // Resolve recognized bindings per input (override replaces default).
        var defaultsByInput: [GestureInput: GestureBinding] = [:]
        var overridesByInput: [GestureInput: GestureBinding] = [:]
        var order: [GestureInput] = []
        var seen: Set<GestureInput> = []
        func note(_ input: GestureInput) {
            if seen.insert(input).inserted { order.append(input) }
        }
        for entry in document.defaults {
            guard case .binding(let binding) = entry else { continue }
            defaultsByInput[binding.input] = binding
            note(binding.input)
        }
        for entry in document.overrides {
            guard case .binding(let binding) = entry else { continue }
            overridesByInput[binding.input] = binding
            note(binding.input)
        }

        var active: [GestureFamily: [GestureBinding]] = [:]
        var suppressed: [GestureFamily: [GestureBinding]] = [:]
        var foreign: [GestureFamily: [GestureBinding]] = [:]
        var hasOverride: [GestureFamily: Bool] = [:]

        for input in order {
            // A contaminated input is treated as inert, not activated or suppressed.
            if inertInputs.contains(input) { continue }
            guard let winner = overridesByInput[input] ?? defaultsByInput[input] else { continue }
            let family = input.family
            if input.platform != platform {
                foreign[family, default: []].append(winner)
                continue
            }
            if overridesByInput[input] != nil { hasOverride[family] = true }
            if winner.disabled {
                suppressed[family, default: []].append(winner)
            } else {
                active[family, default: []].append(winner)
            }
        }

        self.reports = GestureFamily.allCases.map { family in
            let activeList = active[family] ?? []
            let suppressedList = suppressed[family] ?? []
            let foreignList = foreign[family] ?? []
            let inertCount = inertByFamily[family] ?? 0
            let overridden = hasOverride[family] ?? false
            return GestureFamilyReport(
                family: family,
                preset: Self.preset(activeCount: activeList.count,
                                    suppressedCount: suppressedList.count,
                                    overridden: overridden),
                active: activeList,
                suppressed: suppressedList,
                foreign: foreignList,
                inert: inertCount)
        }
        self.unattributedInert = unattributed
    }

    private static func preset(activeCount: Int, suppressedCount: Int, overridden: Bool) -> GestureFamilyPreset {
        if activeCount == 0 && suppressedCount == 0 { return .empty }
        if activeCount == 0 { return .disabled }
        if suppressedCount > 0 { return .mixed }
        return overridden ? .custom : .standard
    }

    public func report(for family: GestureFamily) -> GestureFamilyReport {
        reports.first { $0.family == family }
            ?? GestureFamilyReport(family: family, preset: .empty, active: [], suppressed: [], foreign: [], inert: 0)
    }

    /// Every this-platform, enabled binding across all families. This is the set
    /// a resolver may activate; foreign and inert entries are excluded by design.
    public var activeBindings: [GestureBinding] { reports.flatMap(\.active) }

    /// Every known binding retained but inactive because it targets another
    /// platform. The persistence design requires these be kept with a visible
    /// reason and never trigger a remote fallback.
    public var foreignBindings: [GestureBinding] { reports.flatMap(\.foreign) }

    // MARK: - Whole-family operations

    /// Suppress every active input of `family` on `platform` by writing an
    /// explicit disabled override (reusing the editor's per-input `disable`), so
    /// the family toggle turns a whole kind of gesture off at once. Other
    /// families and other platforms' entries are untouched. Refused as a whole
    /// (before any change) when the document is not editable (inert, future, or
    /// ambiguous), so the operation is transactional.
    public static func disable(
        _ family: GestureFamily, on platform: GesturePlatform,
        in document: GestureConfigurationDocument
    ) throws -> GestureConfigurationDocument {
        try GestureConfigurationEditor.validateEditable(document)
        let targets = GestureBindingFamilies(document: document, platform: platform)
            .report(for: family).active.map(\.input)
        var result = document
        for input in targets {
            result = try GestureConfigurationEditor.disable(input, in: result)
        }
        return result
    }

    /// Reset `family` on `platform` to its inherited defaults by removing only
    /// that family's this-platform overrides (reusing the editor's per-input
    /// `resetOverride`). Overrides for other families and for other platforms are
    /// preserved exactly, which is what lets one family return to Standard
    /// without losing the others. Refused as a whole when the document is not
    /// editable, so the operation is transactional.
    public static func reset(
        _ family: GestureFamily, on platform: GesturePlatform,
        in document: GestureConfigurationDocument
    ) throws -> GestureConfigurationDocument {
        try GestureConfigurationEditor.validateEditable(document)
        let targets: [GestureInput] = document.overrides.compactMap { entry in
            guard case .binding(let binding) = entry,
                  binding.input.platform == platform,
                  binding.input.family == family else { return nil }
            return binding.input
        }
        var result = document
        for input in targets {
            result = try GestureConfigurationEditor.resetOverride(for: input, in: result)
        }
        return result
    }

    // MARK: - Duplicate-ownership review

    /// Report which `candidates` would occupy an input already owned in
    /// `document`, so a record or import discloses the conflict (Save / Replace /
    /// Cancel) instead of silently evicting the prior owner. Read-only: it never
    /// mutates and tolerates inert entries. An input reserved by an inert entry
    /// is also a conflict, reported with a nil incumbent since its action cannot
    /// be named.
    public static func ownershipConflicts(
        merging candidates: [GestureBinding], into document: GestureConfigurationDocument
    ) -> [GestureBindingOwnershipConflict] {
        var owners: [GestureInput: GestureBinding] = [:]
        var inertInputs: Set<GestureInput> = []
        for entry in document.defaults + document.overrides {
            switch entry {
            case .binding(let binding):
                // Override replaces default; defaults are visited first above.
                owners[binding.input] = binding
            case .inert(_, let recognized):
                if let recognized { inertInputs.insert(recognized) }
            }
        }
        var result: [GestureBindingOwnershipConflict] = []
        for candidate in candidates {
            if let owner = owners[candidate.input] {
                result.append(GestureBindingOwnershipConflict(
                    input: candidate.input, incumbent: owner.action,
                    incumbentDisabled: owner.disabled, candidate: candidate.action))
            } else if inertInputs.contains(candidate.input) {
                result.append(GestureBindingOwnershipConflict(
                    input: candidate.input, incumbent: nil,
                    incumbentDisabled: false, candidate: candidate.action))
            }
        }
        return result
    }
}
