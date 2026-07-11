import Foundation

// Decoding helpers for resilience against schema drift across the
// Go<->Swift wire boundary (the two ship as separately-built binaries).

// decodeJSON decodes T, returning nil on failure like `try?` did, but
// LOGS the decode error to stderr first (visible in Console.app / the
// app's log). The silent-empty panes (health/monitor/stats/usage/...)
// otherwise leave schema drift indistinguishable from "no data": an
// empty pane with no clue. `context` names the surface for the log line.
func decodeJSON<T: Decodable>(_ type: T.Type, from data: Data, context: String) -> T? {
    do {
        return try JSONDecoder().decode(T.self, from: data)
    } catch {
        FileHandle.standardError.write(
            Data("commandem-menubar: \(context) decode failed (schema drift?): \(error)\n".utf8))
        return nil
    }
}

// FailableDecodable decodes T but never throws: a decode failure yields
// nil and -- crucially -- still consumes one element from an unkeyed
// container, so it can drive a lossy array decode without an infinite
// loop (a bare `try? container.decode(T)` does not reliably advance the
// cursor on failure).
struct FailableDecodable<T: Decodable>: Decodable {
    let value: T?
    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        value = try? c.decode(T.self)
    }
}

// DefaultZero decodes an Int that defaults to 0 when the key is missing,
// null, or the wrong type -- so a single renamed/dropped count field
// degrades to a 0 in one cell instead of failing the whole struct decode
// (which blanks an entire pane). Pair with the KeyedDecodingContainer
// extension below so a MISSING key also defaults rather than throwing.
@propertyWrapper
struct DefaultZero: Decodable {
    var wrappedValue: Int
    init(wrappedValue: Int) { self.wrappedValue = wrappedValue }
    init(from decoder: Decoder) throws {
        wrappedValue = (try? decoder.singleValueContainer().decode(Int.self)) ?? 0
    }
}

extension KeyedDecodingContainer {
    // Makes @DefaultZero tolerate a missing key (not just a null/wrong
    // value): without this the synthesized init throws keyNotFound.
    func decode(_ type: DefaultZero.Type, forKey key: Key) throws -> DefaultZero {
        try decodeIfPresent(type, forKey: key) ?? DefaultZero(wrappedValue: 0)
    }
}

// decodeLossyArray decodes a JSON array element-by-element, dropping any
// element that fails to decode and returning how many were dropped. One
// malformed project then costs one sidebar row instead of freezing the
// entire list on stale data.
func decodeLossyArray<T: Decodable>(_ type: T.Type, from container: inout UnkeyedDecodingContainer) throws -> (items: [T], dropped: Int) {
    var items: [T] = []
    var dropped = 0
    while !container.isAtEnd {
        let item = try container.decode(FailableDecodable<T>.self)
        if let v = item.value {
            items.append(v)
        } else {
            dropped += 1
        }
    }
    return (items, dropped)
}
