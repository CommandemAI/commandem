import Foundation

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
    private let defaults: [GestureInput: GestureBinding]
    private let overrides: [GestureInput: GestureBinding]

    public init(defaults: [GestureBinding], overrides: [GestureBinding]) throws {
        self.defaults = try Self.index(defaults, layer: .defaults)
        self.overrides = try Self.index(overrides, layer: .overrides)
    }

    /// The caller must supply its explicit action eligibility decision. Lookup
    /// does not infer action support from an ID, platform, or surface name.
    public func resolve(
        _ input: GestureInput,
        eligibility: (GestureInput, ActionRef) -> GestureUnavailableReason?
    ) -> GestureBindingResolution {
        guard let binding = overrides[input] ?? defaults[input] else {
            return .unbound
        }
        guard !binding.disabled else {
            return .unavailable(.disabledBinding)
        }
        if let reason = eligibility(input, binding.action) {
            return .unavailable(reason)
        }
        return .candidate(binding.action)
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
