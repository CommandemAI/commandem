import Foundation

/// Content-free native evidence. A model count never establishes visible text.
/// Native glyph drawing is a delivery receipt, not compositor/pixel certification.
enum TranscriptPaintDiagnostics {
    enum Evidence: String, Codable, Sendable {
        case visibleNativeGlyphDraw
        case observedNativeGeometryEmpty
        case unknown
        case inactive
    }
    struct Context: Codable, Equatable, Sendable {
        var modelMessages = 0
        var renderedMessages = 0
        var reading = false
        var streaming = false
        var thinking = false
        var busy = false
        var pendingResend = false
        var routingPending = false
        var heldCount = 0
        // These two counts cover the newest six source values, not all queues.
        var queuedTailCount = 0
        var steeringTailCount = 0
        var look = "unknown"
        var userFill = "unknown"
        var agentFill = "unknown"
        var column = "unknown"
        var measurePoints: Double = 0
        var colour = "unknown"
        var scheme = "unknown"
    }
    struct Geometry: Codable, Sendable {
        var paneWidth: Double = 0
        var paneHeight: Double = 0
        var documentWidth: Double = 0
        var documentHeight: Double = 0
        var clipX: Double = 0
        var clipY: Double = 0
        var clipWidth: Double = 0
        var clipHeight: Double = 0
        var bodyWidth: Double = 0
        var bodyHeight: Double = 0
        var tailWidth: Double = 0
        var tailHeight: Double = 0
        var containerWidth: Double = 0
        var containerHeight: Double = 0
        var instantiatedBodies = 0
        var instantiatedTails = 0
        var observedSourceValues = 0
        var visibleNativeViews = 0
        var visitedViews = 0
        var censusOverflow = false
        var layoutAgeSeconds: Double? = nil
        var layoutAgeKind = "last_native_sizeThatFits_attempt"
        var drawAgeSeconds: Double? = nil
        var latestNativeDrawAt: Double? = nil
    }
    struct Sample: Codable, Sendable {
        var evidence: Evidence
        var reason: String
        var context: Context
        var geometry: Geometry
    }
    struct Transition: Codable, Sendable {
        var at: Double
        var evidence: Evidence
        var reason: String
        var context: Context
        var geometry: Geometry
    }
    struct Event: Codable, Sendable {
        var schema = 1
        var kind = "transcript_paint_episode"
        var episode: String
        var phase: String
        var at: Double
        var durationSeconds: Double
        var durationBasis = "first_missing_observation_to_current_observation"
        var sample: Sample
        var lastTransitions: [Transition]
        // Deliberately never reports that a screenshot or compositor was blank.
        var claimScope = "observed_owned_native_views_not_compositor_pixels"
    }
    struct Tracker {
        private var candidateAt: Double?
        private var episode: String?
        private var previous: Sample?
        private var previousGeometry: [Double] = []
        private var transitions: [Transition] = []
        private var lastAt: Double = 0
        let minimumSeconds: Double
        init(minimumSeconds: Double = 0.5) { self.minimumSeconds = max(0.5, minimumSeconds) }

        mutating func observe(_ input: Sample, at time: Double) -> [Event] {
            guard time.isFinite, time >= lastAt else { return [] }
            lastAt = time
            var sample = input
            if sample.evidence == .visibleNativeGlyphDraw, let start = candidateAt,
               (sample.geometry.latestNativeDrawAt ?? -.infinity) < start {
                sample.evidence = .unknown
                sample.reason = "matching_native_draw_receipt_predates_episode"
            }
            let g = sample.geometry
            let geometry = [g.paneWidth, g.paneHeight, g.documentWidth, g.documentHeight,
                g.clipX, g.clipY, g.clipWidth, g.clipHeight, g.bodyHeight, g.tailHeight,
                Double(g.instantiatedBodies), Double(g.instantiatedTails), Double(g.visibleNativeViews)]
            if previous?.evidence != sample.evidence || previous?.reason != sample.reason
                || previous?.context != sample.context || previousGeometry != geometry {
                transitions.append(.init(at: time, evidence: sample.evidence, reason: sample.reason,
                    context: sample.context, geometry: sample.geometry))
                if transitions.count > 3 { transitions.removeFirst(transitions.count - 3) }
                previous = sample; previousGeometry = geometry
            }
            let active = (sample.context.renderedMessages > 0 || sample.context.modelMessages > 0) && sample.evidence != .inactive
            let recovered = sample.evidence == .visibleNativeGlyphDraw
            if !active || recovered {
                defer { candidateAt = nil; episode = nil }
                guard let id = episode, let start = candidateAt else { return [] }
                let visibilityLost = sample.reason.hasPrefix("pane_admission_") || sample.reason == "probe_unmounted"
                let phase = recovered ? "returned" : (visibilityLost ? "visibility_lost" : "withdrawn")
                return [.init(episode: id, phase: phase,
                    at: time, durationSeconds: time - start, sample: sample, lastTransitions: transitions)]
            }
            if candidateAt == nil { candidateAt = time }
            guard episode == nil, let start = candidateAt, time - start >= minimumSeconds else { return [] }
            let id = UUID().uuidString.lowercased()
            episode = id
            return [.init(episode: id, phase: "began", at: time,
                durationSeconds: time - start, sample: sample, lastTransitions: transitions)]
        }
    }
}
