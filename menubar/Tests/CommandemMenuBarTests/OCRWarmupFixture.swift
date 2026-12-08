import AppKit
import Vision
import XCTest

/// Test instrument only. Vision's first recognition can take ~27 seconds on
/// this OS. Warm it once per process before an unchanged timed paint check.
@MainActor
enum OCRWarmupFixture {
    private static var outcomes: [VNRequestTextRecognitionLevel: Result<Void, WarmupError>] = [:]

    // Tahoe Tart's accurate model fails even when pinned to CPU. Only a
    // fixture that passed its own rendered-text controls may opt into .fast.
    nonisolated static func makeRequest(fastInGuest: Bool) -> VNRecognizeTextRequest {
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = fastInGuest && ProcessInfo.processInfo.environment["COMMANDEM_IN_VM"] == "1"
            ? .fast : .accurate
        return request
    }
    enum WarmupError: Error, CustomStringConvertible {
        case timedOut, recognitionFailed
        var description: String {
            switch self {
            case .timedOut: return "OCR warm-up timed out after 60 seconds"
            case .recognitionFailed: return "OCR warm-up could not recognize its owned fixture"
            }
        }
    }
    private final class Completion: @unchecked Sendable {
        private let lock = NSLock()
        private var continuation: CheckedContinuation<Void, Error>?
        init(_ continuation: CheckedContinuation<Void, Error>) { self.continuation = continuation }
        func finish(_ result: Result<Void, Error>) {
            lock.lock(); let pending = continuation; continuation = nil; lock.unlock()
            pending?.resume(with: result)
        }
    }
    private static func reportFailure(_ error: WarmupError) throws {
        if case .recognitionFailed = error,
           ProcessInfo.processInfo.environment["COMMANDEM_IN_VM"] == "1" {
            throw XCTSkip("VM OCR unsupported: Vision could not recognize the owned warm-up fixture.")
        }
        throw error
    }

    static func prepare(fastInGuest: Bool = false) async throws {
        let request = makeRequest(fastInGuest: fastInGuest)
        let level = request.recognitionLevel
        if let outcome = outcomes[level] {
            if case let .failure(error) = outcome { try reportFailure(error) }
            return
        }
        let bitmap = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 360, pixelsHigh: 100,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 1440, bitsPerPixel: 32))
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: bitmap)
        NSColor.white.setFill(); NSRect(x: 0, y: 0, width: 360, height: 100).fill()
        NSAttributedString(string: "Warmup 123", attributes: [.font: NSFont.systemFont(ofSize: 30),
            .foregroundColor: NSColor.black]).draw(at: NSPoint(x: 18, y: 32))
        NSGraphicsContext.restoreGraphicsState()
        let image = try XCTUnwrap(bitmap.cgImage)
        let started = ProcessInfo.processInfo.systemUptime
        do {
            try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
                let completion = Completion(continuation)
                DispatchQueue.global(qos: .userInitiated).async {
                    do {
                        try VNImageRequestHandler(cgImage: image).perform([request])
                        let text = (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: " ")
                        guard text.lowercased().contains("warmup") else {
                            completion.finish(.failure(WarmupError.recognitionFailed)); return
                        }
                        completion.finish(.success(()))
                    } catch {
                        let failure = error as NSError
                        print("OCR warm-up Vision error domain=\(failure.domain) code=\(failure.code)")
                        completion.finish(.failure(WarmupError.recognitionFailed))
                    }
                }
                DispatchQueue.global().asyncAfter(deadline: .now() + 60) {
                    request.cancel()
                    completion.finish(.failure(WarmupError.timedOut))
                }
            }
            outcomes[level] = .success(())
            print("OCR warm-up passed elapsed=\(ProcessInfo.processInfo.systemUptime - started)")
        } catch {
            let named = error as? WarmupError ?? .recognitionFailed
            outcomes[level] = .failure(named)
            print("\(named) elapsed=\(ProcessInfo.processInfo.systemUptime - started)")
            try reportFailure(named)
        }
    }
}
