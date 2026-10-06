import Foundation

public enum GestureConfigurationOverrideMode: Sendable {
    case insert, replace
}

public enum GestureConfigurationEditorError: Error, Equatable, Sendable {
    case futureSchema
    case unknownRootFields
    case inertEntries
    case duplicateMember
    case occupiedInput
    case unboundInput
    case invalidConfiguration(GestureConfigurationCodecError)
    case encodingFailed
}

/// Authors immutable format documents. It never installs bindings or infers
/// action eligibility, and cannot reconstruct opaque imported entries.
public enum GestureConfigurationEditor {
    public static func create(
        defaults: [GestureBinding], overrides: [GestureBinding]
    ) throws -> GestureConfigurationDocument {
        let maximum = GestureConfigurationCodec.maximumEntries
        guard defaults.count <= maximum, overrides.count <= maximum,
              defaults.count + overrides.count <= maximum else {
            throw GestureConfigurationEditorError.invalidConfiguration(.tooManyEntries)
        }
        for binding in defaults + overrides {
            let id = binding.action.id
            guard id.utf8.prefix(GestureConfigurationCodec.maximumActionIDBytes + 1).count
                    <= GestureConfigurationCodec.maximumActionIDBytes,
                  !id.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                  !id.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) else {
                throw GestureConfigurationEditorError.invalidConfiguration(.invalidBinding)
            }
        }

        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        let data: Data
        do {
            data = try encoder.encode(GestureConfigurationWireDocument(defaults: defaults, overrides: overrides))
        } catch {
            throw GestureConfigurationEditorError.encodingFailed
        }
        do {
            return try GestureConfigurationCodec.decode(data)
        } catch let error as GestureConfigurationCodecError {
            throw GestureConfigurationEditorError.invalidConfiguration(error)
        } catch {
            throw GestureConfigurationEditorError.encodingFailed
        }
    }

    public static func setOverride(
        _ binding: GestureBinding, in document: GestureConfigurationDocument,
        mode: GestureConfigurationOverrideMode
    ) throws -> GestureConfigurationDocument {
        var layers = try editableLayers(document)
        let index = layers.overrides.firstIndex { $0.input == binding.input }
        let occupied = index != nil || layers.defaults.contains { $0.input == binding.input }
        switch mode {
        case .insert:
            guard !occupied else { throw GestureConfigurationEditorError.occupiedInput }
        case .replace:
            guard occupied else { throw GestureConfigurationEditorError.unboundInput }
        }
        if let index { layers.overrides[index] = binding }
        else { layers.overrides.append(binding) }
        return try create(defaults: layers.defaults, overrides: layers.overrides)
    }

    public static func disable(
        _ input: GestureInput, in document: GestureConfigurationDocument
    ) throws -> GestureConfigurationDocument {
        var layers = try editableLayers(document)
        let index = layers.overrides.firstIndex { $0.input == input }
        guard let winner = index.map({ layers.overrides[$0] })
                ?? layers.defaults.first(where: { $0.input == input }) else {
            throw GestureConfigurationEditorError.unboundInput
        }
        if let index, layers.overrides[index].disabled { return document }
        let disabled = GestureBinding(input: input, action: winner.action, disabled: true)
        if let index { layers.overrides[index] = disabled }
        else { layers.overrides.append(disabled) }
        return try create(defaults: layers.defaults, overrides: layers.overrides)
    }

    public static func resetOverride(
        for input: GestureInput, in document: GestureConfigurationDocument
    ) throws -> GestureConfigurationDocument {
        var layers = try editableLayers(document)
        guard let index = layers.overrides.firstIndex(where: { $0.input == input }) else { return document }
        layers.overrides.remove(at: index)
        return try create(defaults: layers.defaults, overrides: layers.overrides)
    }

    internal static func validateEditable(_ document: GestureConfigurationDocument) throws {
        _ = try editableLayers(document)
    }

    private static func editableLayers(
        _ document: GestureConfigurationDocument
    ) throws -> (defaults: [GestureBinding], overrides: [GestureBinding]) {
        // The inspection decoder may hide duplicate members. Audit the whole
        // original before status checks or no-ops, never a recognized prefix.
        try GestureConfigurationMemberAudit.check(document.reexport())
        guard document.schemaVersion == GestureConfigurationCodec.currentSchemaVersion else {
            throw GestureConfigurationEditorError.futureSchema
        }
        switch document.status {
        case .futureSchema: throw GestureConfigurationEditorError.futureSchema
        case .unknownFields: throw GestureConfigurationEditorError.unknownRootFields
        case .currentSchema: break
        }
        func bindings(_ entries: [GestureConfigurationEntry]) throws -> [GestureBinding] {
            try entries.map { entry in
                guard case .binding(let binding) = entry else {
                    throw GestureConfigurationEditorError.inertEntries
                }
                return binding
            }
        }
        return (try bindings(document.defaults), try bindings(document.overrides))
    }
}

private struct GestureConfigurationWireDocument: Encodable {
    let schema_version = GestureConfigurationCodec.currentSchemaVersion
    let defaults: [GestureConfigurationWireBinding]
    let overrides: [GestureConfigurationWireBinding]

    init(defaults: [GestureBinding], overrides: [GestureBinding]) {
        self.defaults = defaults.map(GestureConfigurationWireBinding.init)
        self.overrides = overrides.map(GestureConfigurationWireBinding.init)
    }
}

private struct GestureConfigurationWireBinding: Encodable {
    let input: GestureConfigurationWireInput
    let action: GestureConfigurationWireAction
    let disabled: Bool

    init(_ binding: GestureBinding) {
        input = GestureConfigurationWireInput(binding.input)
        action = GestureConfigurationWireAction(family: binding.action.family.rawValue, id: binding.action.id)
        disabled = binding.disabled
    }
}

private struct GestureConfigurationWireInput: Encodable {
    let platform: String
    let surface: String
    let pattern: GestureConfigurationWirePattern

    init(_ input: GestureInput) {
        platform = input.platform.rawValue
        surface = input.surface.rawValue
        pattern = GestureConfigurationWirePattern(value: input.pattern)
    }
}

private struct GestureConfigurationWireAction: Encodable {
    let family: String
    let id: String
}

private struct GestureConfigurationWirePattern: Encodable {
    let value: GesturePattern
    private enum CodingKeys: String, CodingKey { case family, value }

    func encode(to encoder: Encoder) throws {
        var object = encoder.container(keyedBy: CodingKeys.self)
        try object.encode(value.family.rawValue, forKey: .family)
        switch value {
        case .stroke(let stroke): try object.encode(stroke.directions.map(\.rawValue), forKey: .value)
        case .button(let button): try object.encode(button.rawValue, forKey: .value)
        case .tap(let tap): try object.encode(tap.rawValue, forKey: .value)
        case .swipe(let direction): try object.encode(direction.rawValue, forKey: .value)
        }
    }
}

private enum GestureConfigurationMemberAudit {
    // Frames own their sets through references, so mutating the top frame does
    // not copy a growing set out of the stack on every member.
    private final class Frame {
        let isObject: Bool
        var names: Set<String> = []
        init(isObject: Bool) { self.isObject = isObject }
    }

    static func check(_ data: Data) throws {
        guard data.count <= GestureConfigurationCodec.maximumDocumentBytes else {
            throw GestureConfigurationEditorError.invalidConfiguration(.documentTooLarge)
        }
        let bytes = Array(data)
        let decoder = JSONDecoder()
        var stack: [Frame] = []
        var index = 0
        while index < bytes.count {
            switch bytes[index] {
            case 0x7B, 0x5B: // { or [
                guard stack.count < GestureConfigurationCodec.maximumNestingDepth + 1 else {
                    throw GestureConfigurationEditorError.invalidConfiguration(.nestingTooDeep)
                }
                stack.append(Frame(isObject: bytes[index] == 0x7B))
                index += 1
            case 0x7D, 0x5D: // } or ]
                guard let frame = stack.last, frame.isObject == (bytes[index] == 0x7D) else {
                    throw GestureConfigurationEditorError.invalidConfiguration(.invalidDocument)
                }
                stack.removeLast()
                index += 1
            case 0x22: // String; braces and colons inside it are not structure.
                let start = index
                index += 1
                var closed = false
                while index < bytes.count {
                    if bytes[index] == 0x5C {
                        guard index + 1 < bytes.count else {
                            throw GestureConfigurationEditorError.invalidConfiguration(.invalidDocument)
                        }
                        index += 2
                    } else if bytes[index] == 0x22 {
                        index += 1
                        closed = true
                        break
                    } else {
                        index += 1
                    }
                }
                guard closed else {
                    throw GestureConfigurationEditorError.invalidConfiguration(.invalidDocument)
                }
                var following = index
                while following < bytes.count, isWhitespace(bytes[following]) { following += 1 }
                if following < bytes.count, bytes[following] == 0x3A {
                    guard let frame = stack.last, frame.isObject else {
                        throw GestureConfigurationEditorError.invalidConfiguration(.invalidDocument)
                    }
                    let name: String
                    do { name = try decoder.decode(String.self, from: Data(bytes[start..<index])) }
                    catch { throw GestureConfigurationEditorError.invalidConfiguration(.invalidDocument) }
                    guard frame.names.insert(name).inserted else {
                        throw GestureConfigurationEditorError.duplicateMember
                    }
                    index = following + 1
                }
            default:
                // Validity comes from the codec. Do not parse or normalize
                // scalar numeric lexemes while examining discarded branches.
                index += 1
            }
        }
        guard stack.isEmpty else {
            throw GestureConfigurationEditorError.invalidConfiguration(.invalidDocument)
        }
    }

    private static func isWhitespace(_ byte: UInt8) -> Bool {
        byte == 0x20 || byte == 0x09 || byte == 0x0A || byte == 0x0D
    }
}
