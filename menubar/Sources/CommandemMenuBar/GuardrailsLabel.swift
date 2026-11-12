import Foundation

/// The security persona is named "Guardrails" everywhere a human reads it
/// (Mission m-c34c201d; the `persona` verb stays as an alias). One formatter so
/// "Guardrails: Balanced" never drifts between Settings, Loadouts and the chip.
/// Not to be confused with a chat tab's agent Persona above.
enum GuardrailsLabel {
    static func display(_ title: String) -> String {
        title.isEmpty ? "Guardrails" : "Guardrails: " + title
    }
}
