import Foundation

/// Rewrites the capture names in an upstream highlight query to the names the
/// editor colors.
///
/// The editor (CaptureName in the vendored source) colors only an exact list of
/// capture names: keyword, keyword.function, keyword.return, conditional, repeat,
/// include, constructor, boolean, tag, comment, variable, variable.builtin,
/// property, function, method, parameter, number, float, string, type and
/// type_alternate. Upstream grammar queries use finer names (function.call,
/// keyword.import, type.builtin, string.regexp ...) that would otherwise stay
/// uncolored. Each is mapped to the editor name it belongs with; a name not in
/// the table is left as it is (so it stays uncolored, as punctuation, operators,
/// labels and constants do). Injection and locals captures are never touched.
enum CaptureAliases {
    static let table: [String: String] = [
        "function.call": "function", "function.builtin": "function", "function.macro": "function",
        "function.special": "function", "function.method": "method", "method.call": "method",
        "keyword.repeat": "repeat", "keyword.conditional": "conditional",
        "keyword.conditional.ternary": "conditional", "keyword.import": "include",
        "keyword.directive": "keyword", "keyword.modifier": "keyword", "keyword.type": "keyword",
        "keyword.exception": "keyword", "keyword.coroutine": "keyword", "keyword.storage": "keyword",
        "constant.builtin": "boolean",
        "variable.parameter": "parameter", "variable.member": "property",
        "type.builtin": "type", "type.definition": "type", "type.qualifier": "type",
        "string.regexp": "string", "string.special": "string", "string.special.symbol": "string",
        "string.special.key": "string", "string.documentation": "string",
        "character": "string", "character.special": "string",
        "comment.documentation": "comment",
        "number.float": "float",
        "attribute": "type_alternate", "attribute.builtin": "type_alternate",
        "tag.builtin": "tag",
    ]

    /// `text` with every capture outside a string literal or comment renamed.
    static func normalize(_ text: String) -> String {
        var out = ""
        out.reserveCapacity(text.count)
        let chars = Array(text)
        var i = 0
        var inString = false
        var inComment = false
        while i < chars.count {
            let c = chars[i]
            if inComment {
                out.append(c)
                if c == "\n" { inComment = false }
                i += 1
            } else if inString {
                out.append(c)
                if c == "\\", i + 1 < chars.count {
                    out.append(chars[i + 1])
                    i += 2
                    continue
                }
                if c == "\"" { inString = false }
                i += 1
            } else if c == "\"" {
                inString = true
                out.append(c)
                i += 1
            } else if c == ";" {
                inComment = true
                out.append(c)
                i += 1
            } else if c == "@", i + 1 < chars.count, chars[i + 1].isLetter || chars[i + 1] == "_" {
                var j = i + 1
                while j < chars.count, chars[j].isLetter || chars[j].isNumber || chars[j] == "_" || chars[j] == "." {
                    j += 1
                }
                let name = String(chars[(i + 1)..<j])
                out.append("@")
                out.append(table[name] ?? name)
                i = j
            } else {
                out.append(c)
                i += 1
            }
        }
        return out
    }
}
