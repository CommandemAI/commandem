import Foundation
import NaturalLanguage

// polaris-embed: read text from stdin, print a JSON array of floats (the
// embedding) to stdout. This is polaris's ON-DEVICE embedding provider, using
// Apple's Natural Language framework -- free, local, no API key, and (after a
// one-time model download) no network. The Go core (internal/memory) shells out
// to this as the `apple` embedding backend, so the session graph and code RAG
// get semantic similarity with ZERO server setup (no ollama / POLARIS_EMBED_URL).
//
// It defaults to NLEmbedding.sentenceEmbedding (macOS 10.15+, bundled, no
// download): empirically it SEPARATES related/unrelated text far better than
// mean-pooled NLContextualEmbedding, whose anisotropy clusters every cosine near
// ~0.9 (so a similarity threshold can't distinguish topics). Contextual is
// available via POLARIS_EMBED_NL=contextual for experimentation, and used as a
// fallback only if sentence embedding is unavailable.
//
// Protocol: entire stdin = one text; stdout = one JSON array of floats. A
// non-zero exit + stderr message means "no embedding" (the Go side then degrades
// to term-overlap). Note: Foundation Models (the macOS 26 on-device LLM) has no
// embedding API -- this deliberately uses the Natural Language framework, which
// does.

func readStdin() -> String {
    let data = FileHandle.standardInput.readDataToEndOfFile()
    return String(data: data, encoding: .utf8) ?? ""
}

func emit(_ vec: [Float]) {
    let parts = vec.map { String(format: "%.6f", $0) }
    print("[" + parts.joined(separator: ",") + "]")
}

func fail(_ msg: String) -> Never {
    FileHandle.standardError.write(Data((msg + "\n").utf8))
    exit(1)
}

// sentenceEmbedding is the bundled, no-download fallback (macOS 10.15+).
func sentenceEmbedding(_ text: String) -> [Float]? {
    guard let emb = NLEmbedding.sentenceEmbedding(for: .english),
          let v = emb.vector(for: text) else { return nil }
    return v.map { Float($0) }
}

// contextualEmbedding is the preferred path (macOS 14+): a transformer model
// whose per-token vectors are mean-pooled into one sentence vector. The model
// assets download once on first use, then stay local.
@available(macOS 14.0, *)
func contextualEmbedding(_ text: String) -> [Float]? {
    guard let embedding = NLContextualEmbedding(language: .english) else { return nil }
    if !embedding.hasAvailableAssets {
        let sem = DispatchSemaphore(value: 0)
        var available = false
        embedding.requestAssets { result, _ in
            available = (result == .available)
            sem.signal()
        }
        _ = sem.wait(timeout: .now() + 120) // bounded one-time download
        if !available { return nil }
    }
    do { try embedding.load() } catch { return nil }
    defer { embedding.unload() }
    guard let result = try? embedding.embeddingResult(for: text, language: .english) else {
        return nil
    }
    let dim = embedding.dimension
    var sum = [Double](repeating: 0, count: dim)
    var count = 0
    result.enumerateTokenVectors(in: text.startIndex ..< text.endIndex) { vector, _ in
        if vector.count == dim {
            for i in 0 ..< dim { sum[i] += vector[i] }
            count += 1
        }
        return true
    }
    guard count > 0 else { return nil }
    return sum.map { Float($0 / Double(count)) }
}

let text = readStdin().trimmingCharacters(in: .whitespacesAndNewlines)
if text.isEmpty { fail("polaris-embed: empty input") }

// POLARIS_EMBED_NL overrides the backend: "contextual" to opt into the
// transformer model, "sentence" to pin the default explicitly.
let forced = ProcessInfo.processInfo.environment["POLARIS_EMBED_NL"]

// Default: sentence embedding (best topic separation; see the header note).
if forced != "contextual", let vec = sentenceEmbedding(text), !vec.isEmpty {
    emit(vec)
    exit(0)
}
if #available(macOS 14.0, *), let vec = contextualEmbedding(text), !vec.isEmpty {
    emit(vec)
    exit(0)
}
// Last resort: contextual was requested but unavailable -> sentence anyway.
if let vec = sentenceEmbedding(text), !vec.isEmpty {
    emit(vec)
    exit(0)
}
fail("polaris-embed: no on-device embedding model available")
