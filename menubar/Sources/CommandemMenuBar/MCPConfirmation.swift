import Foundation
import SwiftUI

/// One server request, never a standing permission or a persisted answer.
struct MCPRequest: Codable, Equatable {
    var serverName: String
    var mode: String
    var message: String
    var url: String? = nil
    var elicitationID: String? = nil
    var fields: [MCPField] = []
    var unsupportedReason: String? = nil

    enum CodingKeys: String, CodingKey {
        case serverName = "server_name", mode, message, url
        case elicitationID = "elicitation_id", fields, unsupportedReason = "unsupported_reason"
    }

    var browserURL: URL? {
        guard let url, let parts = URLComponents(string: url),
              let scheme = parts.scheme?.lowercased(), ["http", "https"].contains(scheme),
              let host = parts.host, !host.isEmpty, parts.user == nil, parts.password == nil else { return nil }
        return parts.url
    }

    var unavailableReason: String? {
        if let reason = unsupportedReason, !reason.isEmpty { return reason }
        guard mode == "form" || mode == "openai/form" || mode == "url" else { return "This request mode is not supported." }
        if mode == "url" { return browserURL == nil ? "A valid HTTP or HTTPS address is required." : nil }
        guard Set(fields.map(\.name)).count == fields.count else { return "This form repeats a field name." }
        return fields.compactMap(\.schemaProblem).first
    }
}

extension MCPRequest {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        serverName = try c.decode(String.self, forKey: .serverName)
        mode = try c.decode(String.self, forKey: .mode)
        message = try c.decode(String.self, forKey: .message)
        url = try c.decodeIfPresent(String.self, forKey: .url)
        elicitationID = try c.decodeIfPresent(String.self, forKey: .elicitationID)
        fields = try c.decodeIfPresent([MCPField].self, forKey: .fields) ?? []
        unsupportedReason = try c.decodeIfPresent(String.self, forKey: .unsupportedReason)
    }
}

struct MCPField: Codable, Equatable {
    var name: String
    var title: String? = nil
    var description: String? = nil
    var type: String
    var required: Bool = false
    var options: [String] = []
    var optionLabels: [String] = []
    var defaultText: String? = nil
    var defaultBool: Bool? = nil
    var minLength: Int? = nil
    var maxLength: Int? = nil
    var minItems: Int? = nil
    var maxItems: Int? = nil
    var minimum: Double? = nil
    var maximum: Double? = nil
    var format: String? = nil

    enum CodingKeys: String, CodingKey {
        case name, title, description, type, required, options, format, minimum, maximum
        case optionLabels = "option_labels", defaultText = "default_text", defaultBool = "default_bool"
        case minLength = "min_length", maxLength = "max_length", minItems = "min_items", maxItems = "max_items"
    }

    enum Kind: Equatable { case string, boolean, number, integer, choice, choices, unsupported }
    var kind: Kind {
        switch type {
        case "string": return options.isEmpty ? .string : .choice
        case "boolean": return .boolean
        case "number": return .number
        case "integer": return .integer
        case "enum": return .choice
        case "array", "multienum": return options.isEmpty ? .unsupported : .choices
        default: return .unsupported
        }
    }
    var label: String { title.flatMap { $0.isEmpty ? nil : $0 } ?? name }
    var schemaProblem: String? {
        guard !name.isEmpty, kind != .unsupported else { return "This form contains an unsupported field." }
        guard optionLabels.isEmpty || optionLabels.count == options.count,
              Set(options).count == options.count,
              kind != .choice || !options.isEmpty else { return "This form contains invalid choices." }
        for (low, high) in [(minLength, maxLength), (minItems, maxItems)] {
            if let low, low < 0 { return "This form contains invalid limits." }
            if let high, high < 0 { return "This form contains invalid limits." }
            if let low, let high, low > high { return "This form contains invalid limits." }
        }
        if let minimum, !minimum.isFinite { return "This form contains invalid limits." }
        if let maximum, !maximum.isFinite { return "This form contains invalid limits." }
        if let minimum, let maximum, minimum > maximum { return "This form contains invalid limits." }
        if let format, !format.isEmpty,
           (kind != .string && kind != .choice) || !["email", "uri", "date", "date-time"].contains(format) {
            return "This form uses an unsupported format."
        }
        return nil
    }
    func optionLabel(at index: Int) -> String {
        optionLabels.count == options.count ? optionLabels[index] : options[index]
    }
}

extension MCPField {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decode(String.self, forKey: .name)
        title = try c.decodeIfPresent(String.self, forKey: .title)
        description = try c.decodeIfPresent(String.self, forKey: .description)
        type = try c.decode(String.self, forKey: .type)
        required = try c.decodeIfPresent(Bool.self, forKey: .required) ?? false
        options = try c.decodeIfPresent([String].self, forKey: .options) ?? []
        optionLabels = try c.decodeIfPresent([String].self, forKey: .optionLabels) ?? []
        defaultText = try c.decodeIfPresent(String.self, forKey: .defaultText)
        defaultBool = try c.decodeIfPresent(Bool.self, forKey: .defaultBool)
        minLength = try c.decodeIfPresent(Int.self, forKey: .minLength)
        maxLength = try c.decodeIfPresent(Int.self, forKey: .maxLength)
        minItems = try c.decodeIfPresent(Int.self, forKey: .minItems)
        maxItems = try c.decodeIfPresent(Int.self, forKey: .maxItems)
        minimum = try c.decodeIfPresent(Double.self, forKey: .minimum)
        maximum = try c.decodeIfPresent(Double.self, forKey: .maximum)
        format = try c.decodeIfPresent(String.self, forKey: .format)
    }
}

enum MCPConfirmationValue: Codable, Equatable {
    case string(String), bool(Bool), number(Double), integer(Int64), strings([String])
    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if let v = try? c.decode(Bool.self) { self = .bool(v) }
        else if let v = try? c.decode(String.self) { self = .string(v) }
        else if let v = try? c.decode(Int64.self) { self = .integer(v) }
        else if let v = try? c.decode(Double.self), v.isFinite { self = .number(v) }
        else if let v = try? c.decode([String].self) { self = .strings(v) }
        else { throw DecodingError.dataCorruptedError(in: c, debugDescription: "Expected a primitive MCP answer.") }
    }
    func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .string(let v): try c.encode(v)
        case .bool(let v): try c.encode(v)
        case .number(let v): try c.encode(v)
        case .integer(let v): try c.encode(v)
        case .strings(let v): try c.encode(v)
        }
    }
}

enum MCPConfirmationAction: String, Codable, Equatable { case allow, deny, cancel }
struct MCPConfirmationResponse: Equatable {
    var action: MCPConfirmationAction
    var content: [String: MCPConfirmationValue]?
}
struct MCPConfirmationValidation {
    var problem: String? = nil
    var errors: [String: String] = [:]
    var content: [String: MCPConfirmationValue]? = nil
    var canAccept: Bool { problem == nil && errors.isEmpty }
}

/// View-local draft. Missing and false are distinct; only request fields leave this model.
struct MCPConfirmationDraft {
    var values: [String: MCPConfirmationValue] = [:]
    init(request: MCPRequest? = nil) {
        for field in request?.fields ?? [] {
            if field.kind == .boolean, let value = field.defaultBool { values[field.name] = .bool(value) }
            else if field.kind == .choices, let text = field.defaultText {
                if let choices = try? JSONDecoder().decode([String].self, from: Data(text.utf8)) {
                    values[field.name] = .strings(choices)
                } else { values[field.name] = .string(text) } // Invalid defaults must not disappear silently.
            } else if let text = field.defaultText { values[field.name] = .string(text) }
        }
    }
    func text(_ name: String) -> String { if case .string(let value)? = values[name] { return value }; return "" }
    func boolean(_ name: String) -> Bool? { if case .bool(let value)? = values[name] { return value }; return nil }
    func choices(_ name: String) -> [String] { if case .strings(let value)? = values[name] { return value }; return [] }

    func validation(for request: MCPRequest) -> MCPConfirmationValidation {
        if let reason = request.unavailableReason { return .init(problem: reason) }
        if request.mode == "url" { return .init() }
        var result = MCPConfirmationValidation(content: [:])
        for field in request.fields {
            guard let raw = values[field.name] else {
                if field.required { result.errors[field.name] = "Provide a value for this required field." }
                continue
            }
            var value = raw
            var error: String?
            switch (field.kind, raw) {
            case (.string, .string(let text)), (.choice, .string(let text)):
                if field.kind == .choice, !field.options.contains(text) { error = "Choose one of the listed options." }
                let count = text.unicodeScalars.count
                if let minimum = field.minLength, count < minimum { error = "Use at least \(minimum) characters." }
                if let maximum = field.maxLength, count > maximum { error = "Use no more than \(maximum) characters." }
                if error == nil, !Self.matchesFormat(text, field.format) { error = "Enter a valid \(field.format ?? "value")." }
            case (.boolean, .bool(_)): break
            case (.choices, .strings(let selected)):
                if Set(selected).count != selected.count || !selected.allSatisfy(field.options.contains) {
                    error = "Choose only listed options, without duplicates."
                } else if let minimum = field.minItems, selected.count < minimum { error = "Choose at least \(minimum) options." }
                else if let maximum = field.maxItems, selected.count > maximum { error = "Choose no more than \(maximum) options." }
                value = .strings(field.options.filter(selected.contains))
            case (.number, .string(let text)):
                let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
                if let literal = MCPNumericLiteral(text), let number = Double(text), number.isFinite,
                   let encoded = try? JSONEncoder().encode(number),
                   let roundTrip = MCPNumericLiteral(String(decoding: encoded, as: UTF8.self)), literal == roundTrip {
                    value = .number(number)
                    error = Self.rangeError(literal, field)
                } else { error = "Enter a finite number that can be sent without rounding." }
            case (.integer, .string(let text)):
                if let literal = MCPNumericLiteral(text.trimmingCharacters(in: .whitespacesAndNewlines)),
                   let number = literal.integer {
                    value = .integer(number)
                    error = Self.rangeError(literal, field)
                } else { error = "Enter a whole number within the supported integer range." }
            default: error = "Provide a value of the requested type."
            }
            if let error { result.errors[field.name] = error }
            else { result.content?[field.name] = value }
        }
        return result
    }
    func response(for request: MCPRequest, action: MCPConfirmationAction) -> MCPConfirmationResponse? {
        guard action == .allow else { return .init(action: action, content: nil) }
        let checked = validation(for: request)
        guard checked.canAccept else { return nil }
        return .init(action: action, content: request.mode == "url" ? nil : checked.content)
    }
    private static func rangeError(_ number: MCPNumericLiteral, _ field: MCPField) -> String? {
        for (bound, isMinimum) in [(field.minimum, true), (field.maximum, false)] {
            guard let bound, let data = try? JSONEncoder().encode(bound),
                  let limit = MCPNumericLiteral(String(decoding: data, as: UTF8.self)) else { continue }
            let order = number.compared(to: limit)
            if isMinimum && order < 0 { return "Use a value of at least \(bound)." }
            if !isMinimum && order > 0 { return "Use a value no greater than \(bound)." }
        }
        return nil
    }
    private static func matchesFormat(_ text: String, _ format: String?) -> Bool {
        guard let format, !format.isEmpty else { return true }
        switch format {
        case "email":
            let atom = "[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+"
            let label = "[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?"
            return text.range(of: "\\A" + atom + "(?:\\." + atom + ")*@" + label + "(?:\\." + label + ")*\\z",
                              options: .regularExpression) != nil
        case "uri":
            return !text.unicodeScalars.contains(where: CharacterSet.whitespacesAndNewlines.contains)
                && URLComponents(string: text)?.scheme?.isEmpty == false && URLComponents(string: text)?.url != nil
        case "date":
            let f = DateFormatter(); f.locale = Locale(identifier: "en_US_POSIX")
            f.calendar = Calendar(identifier: .gregorian); f.timeZone = TimeZone(secondsFromGMT: 0)
            f.dateFormat = "yyyy-MM-dd"; f.isLenient = false
            return f.date(from: text).map { f.string(from: $0) == text } ?? false
        case "date-time":
            let f = ISO8601DateFormatter()
            if f.date(from: text) != nil { return true }
            f.formatOptions.insert(.withFractionalSeconds)
            return f.date(from: text) != nil
        default: return false
        }
    }
}

// Compare the decimal value the user typed with the JSON number actually sent.
// This rejects silent Double rounding, and keeps Int64 bounds exact above 2^53.
private struct MCPNumericLiteral: Equatable {
    let negative: Bool
    let digits: String
    let exponent: Int
    init?(_ text: String) {
        guard text.utf8.count <= 128,
              text.range(of: #"\A-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?\z"#,
                         options: .regularExpression) != nil else { return nil }
        let parts = text.lowercased().split(separator: "e", omittingEmptySubsequences: false)
        let parsedPower: Int? = parts.count == 2 ? Int(parts[1]) : 0
        guard let power = parsedPower, (-1024...1024).contains(power) else { return nil }
        let mantissa = String(parts[0]).replacingOccurrences(of: "-", with: "")
        let fraction = mantissa.split(separator: ".", omittingEmptySubsequences: false)
        var significant = String(mantissa.filter { $0 != "." }.drop(while: { $0 == "0" }))
        var scale = power - (fraction.count == 2 ? fraction[1].count : 0)
        if significant.isEmpty { negative = false; digits = "0"; exponent = 0; return }
        while significant.last == "0" { significant.removeLast(); scale += 1 }
        negative = text.hasPrefix("-"); digits = significant; exponent = scale
    }
    var integer: Int64? {
        guard exponent >= 0, digits.count + exponent <= 19 else { return nil }
        return Int64((negative ? "-" : "") + digits + String(repeating: "0", count: exponent))
    }
    func compared(to other: Self) -> Int {
        if self == other { return 0 }
        if negative != other.negative { return negative ? -1 : 1 }
        let order: Int
        if digits == "0" { order = -1 }
        else if other.digits == "0" { order = 1 }
        else if digits.count + exponent != other.digits.count + other.exponent {
            order = digits.count + exponent < other.digits.count + other.exponent ? -1 : 1
        } else {
            let count = max(digits.count, other.digits.count)
            let left = digits + String(repeating: "0", count: count - digits.count)
            let right = other.digits + String(repeating: "0", count: count - other.digits.count)
            order = left < right ? -1 : 1
        }
        return negative ? -order : order
    }
}

struct MCPConfirmationCard: View {
    let request: MCPRequest
    let isSubmitting: Bool?
    let approvalSource: String?
    let approvalReason: String?
    let onResponse: (MCPConfirmationAction, [String: MCPConfirmationValue]?) -> Void
    @State private var draft: MCPConfirmationDraft
    @State private var draftRequest: MCPRequest
    @State private var submitted = false

    init(request: MCPRequest, isSubmitting: Bool? = nil,
         approvalSource: String? = nil, approvalReason: String? = nil,
         onResponse: @escaping (MCPConfirmationAction, [String: MCPConfirmationValue]?) -> Void) {
        self.request = request; self.isSubmitting = isSubmitting; self.onResponse = onResponse
        self.approvalSource = approvalSource
        self.approvalReason = approvalReason
        _draft = State(initialValue: MCPConfirmationDraft(request: request))
        _draftRequest = State(initialValue: request)
    }
    private var effectiveSubmitting: Bool { isSubmitting ?? submitted }
    var body: some View {
        let checked = draft.validation(for: request)
        VStack(alignment: .leading, spacing: 12) {
            Label("Request from \(request.serverName)", systemImage: "questionmark.bubble")
                .font(.headline)
            ApprovalWhyDisclosure(source: approvalSource, reason: approvalReason)
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    Text(verbatim: request.message).textSelection(.enabled)
                    if request.mode == "url" {
                        Text("Review the address before opening it. Opening the page does not accept this request.")
                            .font(.caption).foregroundStyle(.secondary)
                        if let url = request.browserURL {
                            Text(verbatim: url.absoluteString).font(.caption).textSelection(.enabled)
                            // The address comes from the MCP server: untrusted. It
                            // goes through LinkOpen's decision (refusals, the
                            // custom-scheme and credentials prompts), not straight
                            // to the system as SwiftUI Link would send it.
                            LinkOpenWebLink(url: url) { Text("Open in browser") }
                                .buttonStyle(.link)
                        }
                    } else {
                        ForEach(Array(request.fields.enumerated()), id: \.offset) { _, field in
                            VStack(alignment: .leading, spacing: 5) {
                                Text(verbatim: field.label + (field.required ? " (required)" : "")).font(.subheadline)
                                if let description = field.description { Text(verbatim: description).font(.caption).foregroundStyle(.secondary) }
                                control(field)
                                if let error = checked.errors[field.name] { Text(verbatim: error).font(.caption).foregroundStyle(.red) }
                            }
                        }
                    }
                    if let reason = checked.problem { Text(verbatim: reason).font(.caption).foregroundStyle(.red) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(maxHeight: 320)
            .disabled(effectiveSubmitting)
            Text("Your choice applies only to this request.").font(.caption).foregroundStyle(.secondary)
            if effectiveSubmitting {
                Text("Sending your response…").font(.caption).foregroundStyle(.secondary)
            }
            HStack {
                Button("Cancel") { respond(.cancel) }
                Button("Decline") { respond(.deny) }
                Spacer()
                Button("Accept") { respond(.allow) }.buttonStyle(.borderedProminent)
                    .disabled(!checked.canAccept || effectiveSubmitting || draftRequest != request)
            }
            .disabled(effectiveSubmitting)
        }
        .padding(16)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12))
        .onChange(of: request) { _, next in
            draft = MCPConfirmationDraft(request: next); draftRequest = next; submitted = false
        }
        .onDisappear { draft.values.removeAll() }
    }
    @ViewBuilder private func control(_ field: MCPField) -> some View {
        switch field.kind {
        case .string, .number, .integer:
            TextField(field.kind == .string ? "Enter a value" : "Enter a number", text: Binding(
                get: { draft.text(field.name) }, set: { draft.values[field.name] = .string($0) }))
                .textFieldStyle(.roundedBorder).accessibilityLabel(field.label)
        case .boolean:
            Picker(field.label, selection: Binding<Bool?>(get: { draft.boolean(field.name) }, set: {
                draft.values[field.name] = $0.map(MCPConfirmationValue.bool)
            })) {
                Text(field.required ? "Choose…" : "Not provided").tag(Bool?.none)
                Text("Yes").tag(Optional(true)); Text("No").tag(Optional(false))
            }.labelsHidden().accessibilityLabel(field.label)
        case .choice:
            Picker(field.label, selection: Binding<String?>(get: {
                if case .string(let value)? = draft.values[field.name] { return value }; return nil
            }, set: { draft.values[field.name] = $0.map(MCPConfirmationValue.string) })) {
                Text(field.required ? "Choose…" : "Not provided").tag(String?.none)
                ForEach(Array(field.options.enumerated()), id: \.offset) { index, option in
                    Text(verbatim: field.optionLabel(at: index)).tag(Optional(option))
                }
            }.labelsHidden().accessibilityLabel(field.label)
        case .choices:
            ForEach(Array(field.options.enumerated()), id: \.offset) { index, option in
                Toggle(field.optionLabel(at: index), isOn: Binding(get: { draft.choices(field.name).contains(option) }, set: { enabled in
                    var choices = Set(draft.choices(field.name))
                    if enabled { choices.insert(option) } else { choices.remove(option) }
                    draft.values[field.name] = .strings(field.options.filter(choices.contains))
                })).toggleStyle(.checkbox)
            }
        case .unsupported: Text("This field cannot be answered here.").font(.caption)
        }
    }
    private func respond(_ action: MCPConfirmationAction) {
        guard !effectiveSubmitting, draftRequest == request,
              let response = draft.response(for: request, action: action) else { return }
        if isSubmitting == nil {
            submitted = true
            draft.values.removeAll()
        }
        onResponse(response.action, response.content)
    }
}
