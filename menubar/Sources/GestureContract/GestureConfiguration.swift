import Foundation

public enum GestureConfigurationStatus: Equatable, Sendable {
    case currentSchema, futureSchema, unknownFields
}

public enum GestureConfigurationInertReason: Equatable, Sendable {
    case unknownFields, unknownInput, unknownActionFamily
}

/// Inspection metadata only. A binding still needs the caller's explicit
/// registry and platform eligibility decision before any runtime use.
public enum GestureConfigurationEntry: Equatable, Sendable {
    case binding(GestureBinding)
    case inert(reason: GestureConfigurationInertReason, recognizedInput: GestureInput?)
}

public enum GestureConfigurationCodecError: Error, Equatable, Sendable {
    case invalidDocument
    case invalidSchemaVersion
    case documentTooLarge
    case nestingTooDeep
    case tooManyEntries
    case invalidBinding
    case duplicateInput(layer: GestureBindingLayer)
}

/// An immutable inspection of caller-supplied bytes, never an installed or
/// active configuration. Future schemas and unknown root fields withhold all
/// entries. The original document, including inert values, remains intact.
public struct GestureConfigurationDocument: Sendable {
    public let schemaVersion: Int
    public let status: GestureConfigurationStatus
    public let defaults: [GestureConfigurationEntry]
    public let overrides: [GestureConfigurationEntry]
    private let sourceData: Data

    fileprivate init(
        schemaVersion: Int, status: GestureConfigurationStatus,
        defaults: [GestureConfigurationEntry], overrides: [GestureConfigurationEntry],
        sourceData: Data
    ) {
        self.schemaVersion = schemaVersion
        self.status = status
        self.defaults = defaults
        self.overrides = overrides
        self.sourceData = sourceData.withUnsafeBytes { Data($0) }
    }

    /// Returns the exact input bytes; it does not construct, edit, downgrade,
    /// persist, or activate a configuration.
    public func reexport() -> Data { sourceData }
}

public enum GestureConfigurationCodec {
    public static let currentSchemaVersion = 1
    public static let maximumDocumentBytes = 1_048_576
    public static let maximumEntries = 256
    public static let maximumActionIDBytes = 256
    public static let maximumNestingDepth = 32

    public static func decode(_ data: Data) throws -> GestureConfigurationDocument {
        guard data.count <= maximumDocumentBytes else {
            throw GestureConfigurationCodecError.documentTooLarge
        }
        let decoder = JSONDecoder()
        let structure: GestureConfigurationBoundedJSON
        do {
            structure = try decoder.decode(GestureConfigurationBoundedJSON.self, from: data)
        } catch let error as GestureConfigurationCodecError {
            throw error
        } catch {
            throw GestureConfigurationCodecError.invalidDocument
        }
        guard structure.isObject else { throw GestureConfigurationCodecError.invalidDocument }

        let header: GestureConfigurationHeader
        do {
            header = try decoder.decode(GestureConfigurationHeader.self, from: data)
        } catch {
            throw GestureConfigurationCodecError.invalidSchemaVersion
        }
        guard header.version > 0 else { throw GestureConfigurationCodecError.invalidSchemaVersion }
        if header.version > currentSchemaVersion {
            return GestureConfigurationDocument(
                schemaVersion: header.version, status: .futureSchema,
                defaults: [], overrides: [], sourceData: data)
        }

        let payload: GestureConfigurationPayload
        do {
            payload = try decoder.decode(GestureConfigurationPayload.self, from: data)
        } catch let error as GestureConfigurationCodecError {
            throw error
        } catch {
            throw GestureConfigurationCodecError.invalidBinding
        }
        return GestureConfigurationDocument(
            schemaVersion: header.version,
            status: payload.hasUnknownFields ? .unknownFields : .currentSchema,
            defaults: payload.hasUnknownFields ? [] : payload.defaults,
            overrides: payload.hasUnknownFields ? [] : payload.overrides,
            sourceData: data)
    }
}

private struct GestureConfigurationKey: CodingKey {
    let stringValue: String
    let intValue: Int?

    init(_ string: String) { stringValue = string; intValue = nil }
    init?(stringValue: String) { self.init(stringValue) }
    init?(intValue: Int) { stringValue = String(intValue); self.intValue = intValue }
}

private extension KeyedDecodingContainer where Key == GestureConfigurationKey {
    func hasUnknownFields(_ known: Set<String>) -> Bool {
        allKeys.contains { !known.contains($0.stringValue) }
    }
}

/// Walk every value before interpreting the header, including future-schema
/// and unknown values. Scalar numbers are never converted or re-encoded.
/// Ordinary JSONDecoder object-member semantics apply; this is not a lexical
/// audit for duplicate member names.
private struct GestureConfigurationBoundedJSON: Decodable {
    let isObject: Bool

    init(from decoder: Decoder) throws {
        guard decoder.codingPath.count <= GestureConfigurationCodec.maximumNestingDepth else {
            throw GestureConfigurationCodecError.nestingTooDeep
        }
        if let object = try? decoder.container(keyedBy: GestureConfigurationKey.self) {
            for key in object.allKeys {
                _ = try object.decode(Self.self, forKey: key)
            }
            isObject = true
        } else if var array = try? decoder.unkeyedContainer() {
            while !array.isAtEnd { _ = try array.decode(Self.self) }
            isObject = false
        } else {
            _ = try decoder.singleValueContainer()
            isObject = false
        }
    }
}

private struct GestureConfigurationHeader: Decodable {
    let version: Int

    init(from decoder: Decoder) throws {
        let object = try decoder.container(keyedBy: GestureConfigurationKey.self)
        version = try object.decode(Int.self, forKey: GestureConfigurationKey("schema_version"))
    }
}

private struct GestureConfigurationPayload: Decodable {
    let defaults: [GestureConfigurationEntry]
    let overrides: [GestureConfigurationEntry]
    let hasUnknownFields: Bool

    init(from decoder: Decoder) throws {
        let object = try decoder.container(keyedBy: GestureConfigurationKey.self)
        var defaultValues = try object.nestedUnkeyedContainer(forKey: GestureConfigurationKey("defaults"))
        var overrideValues = try object.nestedUnkeyedContainer(forKey: GestureConfigurationKey("overrides"))
        if let defaultCount = defaultValues.count, let overrideCount = overrideValues.count,
           defaultCount > GestureConfigurationCodec.maximumEntries
            || overrideCount > GestureConfigurationCodec.maximumEntries
            || defaultCount + overrideCount > GestureConfigurationCodec.maximumEntries {
            throw GestureConfigurationCodecError.tooManyEntries
        }
        var remaining = GestureConfigurationCodec.maximumEntries
        defaults = try Self.entries(&defaultValues, layer: .defaults, remaining: &remaining)
        overrides = try Self.entries(&overrideValues, layer: .overrides, remaining: &remaining)
        hasUnknownFields = object.hasUnknownFields(["schema_version", "defaults", "overrides"])
    }

    private static func entries(
        _ values: inout UnkeyedDecodingContainer, layer: GestureBindingLayer, remaining: inout Int
    ) throws -> [GestureConfigurationEntry] {
        var result: [GestureConfigurationEntry] = []
        var occupied: Set<GestureInput> = []
        while !values.isAtEnd {
            guard remaining > 0 else { throw GestureConfigurationCodecError.tooManyEntries }
            remaining -= 1
            let entry = try values.decode(GestureConfigurationBindingInspection.self).entry
            let input: GestureInput?
            switch entry {
            case .binding(let binding): input = binding.input
            case .inert(_, let recognizedInput): input = recognizedInput
            }
            if let input, !occupied.insert(input).inserted {
                throw GestureConfigurationCodecError.duplicateInput(layer: layer)
            }
            result.append(entry)
        }
        return result
    }
}

private struct GestureConfigurationBindingInspection: Decodable {
    let entry: GestureConfigurationEntry

    init(from decoder: Decoder) throws {
        let object = try decoder.container(keyedBy: GestureConfigurationKey.self)
        let input = try object.decode(GestureConfigurationInputInspection.self, forKey: GestureConfigurationKey("input"))
        let action = try object.decode(GestureConfigurationActionInspection.self, forKey: GestureConfigurationKey("action"))
        let disabled = try object.decode(Bool.self, forKey: GestureConfigurationKey("disabled"))
        if object.hasUnknownFields(["input", "action", "disabled"])
            || input.hasUnknownFields || action.hasUnknownFields {
            entry = .inert(reason: .unknownFields, recognizedInput: input.value)
        } else if input.value == nil {
            entry = .inert(reason: .unknownInput, recognizedInput: nil)
        } else if action.family == nil {
            entry = .inert(reason: .unknownActionFamily, recognizedInput: input.value)
        } else if let input = input.value, let family = action.family {
            entry = .binding(GestureBinding(input: input, action: ActionRef(family: family, id: action.id), disabled: disabled))
        } else {
            throw GestureConfigurationCodecError.invalidBinding
        }
    }
}

private struct GestureConfigurationInputInspection: Decodable {
    let value: GestureInput?
    let hasUnknownFields: Bool

    init(from decoder: Decoder) throws {
        let object = try decoder.container(keyedBy: GestureConfigurationKey.self)
        let platform = try object.decode(String.self, forKey: GestureConfigurationKey("platform"))
        let surface = try object.decode(String.self, forKey: GestureConfigurationKey("surface"))
        let pattern = try object.decode(GestureConfigurationPatternInspection.self, forKey: GestureConfigurationKey("pattern"))
        hasUnknownFields = object.hasUnknownFields(["platform", "surface", "pattern"]) || pattern.hasUnknownFields
        if let platform = GesturePlatform(rawValue: platform), let surface = GestureSurface(rawValue: surface),
           let pattern = pattern.value {
            value = GestureInput(platform: platform, surface: surface, pattern: pattern)
        } else {
            value = nil
        }
    }
}

private struct GestureConfigurationPatternInspection: Decodable {
    let value: GesturePattern?
    let hasUnknownFields: Bool

    init(from decoder: Decoder) throws {
        let object = try decoder.container(keyedBy: GestureConfigurationKey.self)
        let family = try object.decode(String.self, forKey: GestureConfigurationKey("family"))
        let valueKey = GestureConfigurationKey("value")
        guard object.contains(valueKey) else { throw GestureConfigurationCodecError.invalidBinding }
        hasUnknownFields = object.hasUnknownFields(["family", "value"])
        switch GestureFamily(rawValue: family) {
        case .directionalStroke:
            let tokens = try object.decode([String].self, forKey: valueKey)
            guard !tokens.isEmpty, tokens.count <= GestureStroke.maximumSegments,
                  zip(tokens, tokens.dropFirst()).allSatisfy({ $0.0 != $0.1 }) else {
                throw GestureConfigurationCodecError.invalidBinding
            }
            let directions = tokens.compactMap(GestureDirection.init(rawValue:))
            if directions.count == tokens.count {
                value = .stroke(try GestureStroke(directions: directions))
            } else {
                value = nil
            }
        case .extraButton:
            let token = try object.decode(String.self, forKey: valueKey)
            value = GestureButton(rawValue: token).map(GesturePattern.button)
        case .customTap:
            let token = try object.decode(String.self, forKey: valueKey)
            value = GestureTap(rawValue: token).map(GesturePattern.tap)
        case .discreteSwipe:
            let token = try object.decode(String.self, forKey: valueKey)
            value = GestureDirection(rawValue: token).map(GesturePattern.swipe)
        case nil:
            // The structural preflight already bounded the opaque value.
            value = nil
        }
    }
}

private struct GestureConfigurationActionInspection: Decodable {
    let family: ActionRef.Family?
    let id: String
    let hasUnknownFields: Bool

    init(from decoder: Decoder) throws {
        let object = try decoder.container(keyedBy: GestureConfigurationKey.self)
        let token = try object.decode(String.self, forKey: GestureConfigurationKey("family"))
        id = try object.decode(String.self, forKey: GestureConfigurationKey("id"))
        guard !id.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              id.utf8.count <= GestureConfigurationCodec.maximumActionIDBytes,
              !id.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) else {
            throw GestureConfigurationCodecError.invalidBinding
        }
        family = ActionRef.Family(rawValue: token)
        hasUnknownFields = object.hasUnknownFields(["family", "id"])
    }
}
