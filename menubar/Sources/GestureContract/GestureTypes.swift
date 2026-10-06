import Foundation

public enum GestureContractError: Error, Equatable, Sendable {
    case invalidStroke
    case invalidSegmentThreshold
    case invalidCaptureDuration
}

public enum GesturePlatform: String, Codable, CaseIterable, Sendable {
    case macOS, iOS, iPadOS
}

/// Disjoint participating surfaces. There is no wildcard or scope precedence.
public enum GestureSurface: String, Codable, CaseIterable, Sendable {
    case paneChrome, transcriptPadding, shortcutPad
}

public enum GestureDirection: String, Codable, CaseIterable, Sendable {
    case left, right, up, down
}

/// Only canonical, nonempty strokes can become binding keys. Decode validates
/// the same bounds as construction, so an import cannot bypass them.
public struct GestureStroke: Codable, Equatable, Hashable, Sendable {
    public static let maximumSegments = 4
    public let directions: [GestureDirection]

    public init(directions: [GestureDirection]) throws {
        guard !directions.isEmpty, directions.count <= Self.maximumSegments,
              zip(directions, directions.dropFirst()).allSatisfy({ $0.0 != $0.1 }) else {
            throw GestureContractError.invalidStroke
        }
        self.directions = directions
    }

    public init(from decoder: Decoder) throws {
        var container = try decoder.unkeyedContainer()
        var decodedDirections: [GestureDirection] = []
        decodedDirections.reserveCapacity(Self.maximumSegments)
        while !container.isAtEnd {
            guard decodedDirections.count < Self.maximumSegments else {
                throw GestureContractError.invalidStroke
            }
            decodedDirections.append(try container.decode(GestureDirection.self))
        }
        try self.init(directions: decodedDirections)
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        try container.encode(directions)
    }
}

/// Primary and secondary clicks are deliberately absent from extra buttons.
public enum GestureButton: String, Codable, CaseIterable, Sendable {
    case middle, back, forward
}

public enum GestureTap: String, Codable, CaseIterable, Sendable {
    case single, double, longPress
}

public enum GestureFamily: String, Codable, CaseIterable, Sendable {
    case directionalStroke, extraButton, customTap, discreteSwipe
}

public enum GesturePattern: Codable, Equatable, Hashable, Sendable {
    case stroke(GestureStroke)
    case button(GestureButton)
    case tap(GestureTap)
    case swipe(GestureDirection)

    public var family: GestureFamily {
        switch self {
        case .stroke: return .directionalStroke
        case .button: return .extraButton
        case .tap: return .customTap
        case .swipe: return .discreteSwipe
        }
    }
}

/// A preset spanning surfaces must expand to one input per surface before
/// checking ownership. Capability/eligibility is a platform-adapter decision.
public struct GestureInput: Codable, Equatable, Hashable, Sendable {
    public let platform: GesturePlatform
    public let surface: GestureSurface
    public let pattern: GesturePattern

    public init(platform: GesturePlatform, surface: GestureSurface, pattern: GesturePattern) {
        self.platform = platform
        self.surface = surface
        self.pattern = pattern
    }

    public var family: GestureFamily { pattern.family }
}

/// Registry identity, never a command string or authorization. Adapters must
/// resolve an explicit navigation/presenter allowlist before invocation.
public struct ActionRef: Codable, Equatable, Hashable, Sendable {
    public enum Family: String, Codable, CaseIterable, Sendable {
        case keyboardAction, keyboardCommand, mobileRootDestination
    }

    public let family: Family
    public let id: String

    public init(family: Family, id: String) {
        self.family = family
        self.id = id
    }
}

public struct GestureBinding: Codable, Equatable, Sendable {
    public let input: GestureInput
    public let action: ActionRef
    public let disabled: Bool

    public init(input: GestureInput, action: ActionRef, disabled: Bool = false) {
        self.input = input
        self.action = action
        self.disabled = disabled
    }
}

/// Frozen origin identity for one sequence. This is transient, is deliberately
/// not Codable, and must never enter binding exports or gesture diagnostics.
/// Optional project/session support root actions without selecting a project.
public struct InvocationContext: Equatable, Sendable {
    public let windowID: String?
    public let viewID: String
    public let paneID: String?
    public let projectID: String?
    public let sessionID: String?
    public let contextRevision: UInt64
    public let bindingRevision: UInt64

    public init(windowID: String? = nil, viewID: String, paneID: String? = nil,
                projectID: String? = nil, sessionID: String? = nil,
                contextRevision: UInt64, bindingRevision: UInt64) {
        self.windowID = windowID
        self.viewID = viewID
        self.paneID = paneID
        self.projectID = projectID
        self.sessionID = sessionID
        self.contextRevision = contextRevision
        self.bindingRevision = bindingRevision
    }

    public func cancellationReason(comparedTo current: InvocationContext?) -> GestureCancellationReason? {
        guard let current else { return .originUnavailable }
        if windowID != current.windowID { return .windowChanged }
        if viewID != current.viewID { return .viewChanged }
        if paneID != current.paneID { return .paneChanged }
        if projectID != current.projectID { return .projectChanged }
        if sessionID != current.sessionID { return .sessionChanged }
        if contextRevision != current.contextRevision { return .contextChanged }
        if bindingRevision != current.bindingRevision { return .bindingsChanged }
        return nil
    }
}

/// Fixed, content-free reasons. Do not interpolate origin identity or paths.
public enum GestureCancellationReason: String, Codable, CaseIterable, Sendable {
    case escape, windowDeactivated, appBackgrounded, viewRemoved
    case platformCancelled, timeout, lostRelease, additionalTouch
    case outsideSurface, accessibilityArbitration, tapSlopExceeded
    case originUnavailable, windowChanged, viewChanged, paneChanged
    case projectChanged, sessionChanged, contextChanged, bindingsChanged
}

public enum GestureRejectionReason: String, Codable, CaseIterable, Sendable {
    case invalidCoordinates, invalidTimestamp, outOfOrderTimestamp, segmentLimit
}

public enum GestureUnavailableReason: String, Codable, CaseIterable, Sendable {
    case disabledBinding, unsupportedPlatform, unsupportedSurface
    case unknownAction, actionUnavailable, projectRequired, noNativeMenu
}

public enum GestureFallbackReason: String, Codable, CaseIterable, Sendable {
    case ordinaryClick, emptyStroke, unboundStroke, unavailableAction
}

/// Only the platform's existing action handler can report performed. The pure
/// recognizer returns recognition, not a successful action or menu decision.
public enum GestureOutcome: Equatable, Sendable {
    case performed(ActionRef)
    case unbound
    case unavailable(GestureUnavailableReason)
    case rejected(GestureRejectionReason)
    case cancelled(GestureCancellationReason)
    case nativeFallback(GestureFallbackReason)
}
