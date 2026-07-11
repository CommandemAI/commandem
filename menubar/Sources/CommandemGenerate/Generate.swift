import Foundation
#if canImport(FoundationModels)
import FoundationModels
#endif

// polaris-generate: read a prompt from stdin, print the on-device model's
// completion to stdout. This is polaris's ON-DEVICE text-generation provider,
// wrapping Apple's Foundation Models (macOS 26 Apple Intelligence) -- free,
// local, no API key, no network. The Go core (internal/llm) shells out to it as
// the `apple` provider, so `suggest --generate`, eval, review, etc. can
// generate without spending cloud quota.
//
// It is the GENERATION analog of polaris-embed (on-device EMBEDDINGS via the
// Natural Language framework). Both are tiny shelled Swift helpers that
// legitimately feed Go-owned state -- deliberately DISTINCT from the menubar's
// display-only Foundation Models usage (which must never feed Go state). This
// helper is a provider seam, exactly like polaris-embed.
//
// Protocol:
//   stdin   = the full prompt; stdout = the completion; exit 0 on success.
//   --check = probe only: exit 0 (+ "available") if the on-device model is
//             ready, else exit 1 with a reason on stderr -- so the Go side's
//             Available() is honest and routing can fall back cleanly.
//   Any non-zero exit + stderr means "unavailable/failed"; Go tries the next
//   provider.
//
// Built product is "CommandemGenerate"; build.sh installs it as
// ~/go/bin/polaris-generate, next to the polaris binary where the Go resolver
// looks. @main + async main so `respond(to:)` is awaited without the
// semaphore-on-main deadlock a MainActor-isolated model call could hit.
@main
struct CommandemGenerate {
    static func fail(_ msg: String) -> Never {
        FileHandle.standardError.write(Data((msg + "\n").utf8))
        exit(1)
    }

    static func main() async {
        #if canImport(FoundationModels)
        if #available(macOS 26, *) {
            switch SystemLanguageModel.default.availability {
            case .available:
                break
            case .unavailable(let reason):
                fail("on-device model unavailable: \(reason)")
            @unknown default:
                fail("on-device model unavailable (unrecognized reason)")
            }
            if CommandLine.arguments.contains("--check") {
                print("available")
                return
            }
            let data = FileHandle.standardInput.readDataToEndOfFile()
            let prompt = (String(data: data, encoding: .utf8) ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
            if prompt.isEmpty { fail("empty prompt on stdin") }
            do {
                let session = LanguageModelSession()
                let response = try await session.respond(to: prompt)
                let out = response.content.trimmingCharacters(in: .whitespacesAndNewlines)
                if out.isEmpty { fail("empty completion") }
                print(out)
            } catch {
                // Model busy, guardrail refusal, context overflow -> let Go fall back.
                fail("generation failed: \(error)")
            }
        } else {
            fail("requires macOS 26 (Apple Intelligence)")
        }
        #else
        fail("built without the FoundationModels SDK")
        #endif
    }
}
