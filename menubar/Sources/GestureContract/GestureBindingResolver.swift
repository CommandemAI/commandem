import Foundation
import GestureSupport

public enum GestureBindingLayer: Equatable, Sendable {
    case defaults, overrides
}

public enum GestureBindingResolverError: Error, Equatable, Sendable {
    case duplicateInput(layer: GestureBindingLayer, input: GestureInput)
}

/// A candidate is a lookup result, not an invocation or authorization.
public enum GestureBindingResolution: Equatable, Sendable {
    case candidate(ActionRef)
    case unbound
    case unavailable(GestureUnavailableReason)
}

/// An immutable snapshot of both layers. Overrides replace only exact input
/// keys; disabled or ineligible overrides never resurrect their defaults.
public struct GestureBindingResolver: Sendable {
    private let table: BindingTable<GestureInput, ActionRef>

    public init(defaults: [GestureBinding], overrides: [GestureBinding]) throws {
        let defaults = try Self.index(defaults, layer: .defaults)
        let overrides = try Self.index(overrides, layer: .overrides)
        table = BindingTable(defaults: defaults.mapValues { GestureBindingValue($0.action, disabled: $0.disabled) },
                             overrides: overrides.mapValues { GestureBindingValue($0.action, disabled: $0.disabled) })
    }

    /// The caller must supply its explicit action eligibility decision. Lookup
    /// does not infer action support from an ID, platform, or surface name.
    public func resolve(
        _ input: GestureInput,
        eligibility: (GestureInput, ActionRef) -> GestureUnavailableReason?
    ) -> GestureBindingResolution {
        switch table.resolve(input, eligibility: { eligibility(input, $0) }) {
        case .candidate(let action): return .candidate(action)
        case .unbound: return .unbound
        case .disabled: return .unavailable(.disabledBinding)
        case .unavailable(let reason): return .unavailable(reason)
        }
    }

    private static func index(
        _ bindings: [GestureBinding], layer: GestureBindingLayer
    ) throws -> [GestureInput: GestureBinding] {
        var result: [GestureInput: GestureBinding] = [:]
        for binding in bindings {
            guard result[binding.input] == nil else {
                throw GestureBindingResolverError.duplicateInput(layer: layer, input: binding.input)
            }
            result[binding.input] = binding
        }
        return result
    }
}
