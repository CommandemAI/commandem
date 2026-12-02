import Foundation

// Swift mirrors of the privacy vocabularies in contract/vocab.json, asserted by
// WireVocabTests. Compare through these enums, never string literals.

/// Who composed the text of one chat turn (chat_privacy_authorship). The app
/// declares it on every turn line; the Go gate resolves it and treats a
/// missing or unrecognised value as `unknown`. It is a declaration that
/// selects which opt-in rule applies, not authentication.
enum ChatPrivacyAuthorship: String, CaseIterable, Codable, Hashable {
    /// Text the owner typed in the composer and sent themselves.
    case ownerComposed = "owner_composed"
    /// Text something else placed (a teed draft, a restored draft, a quoted
    /// reply, a row's Resend) that the owner then sent with their own click.
    case ownerRelayed = "owner_relayed"
    /// A turn the app generated with no owner action (continuations, retries,
    /// restored or deferred sends, a mounted note's automatic send).
    case automatic
    /// Another lane's note written through to this chat.
    case relayed
    /// Unattended launch text. The app never sends this; Go assigns it.
    case agent
    /// No claim. The default for any send that does not state its authorship.
    case unknown

    var isOwner: Bool { self == .ownerComposed || self == .ownerRelayed }

    /// The app, another lane or an agent supplied it: never the owner's text.
    var isAutomaticOrigin: Bool { self == .automatic || self == .relayed || self == .agent }

    /// The claim when the app, not the owner's typing, supplies the text or
    /// the moment of sending: never `owner_composed`.
    var resent: ChatPrivacyAuthorship { self == .ownerComposed ? .ownerRelayed : self }

    /// The value written on the wire for one turn. A caller's declaration can
    /// only be kept or weakened here, never strengthened:
    ///  - an automatic turn (`auto`, or any automatic reason other than an
    ///    operator note) is `automatic` whatever the caller declared;
    ///  - an operator note is another lane's text: `relayed`, or `automatic`
    ///    when the caller says the app sent it unprompted;
    ///  - the app never claims `agent`; that is Go's to assign.
    static func forTurn(declared: ChatPrivacyAuthorship, auto: Bool,
                        automaticReason: ChatAutomaticReason?) -> ChatPrivacyAuthorship {
        if auto { return .automatic }
        switch automaticReason {
        case nil:
            return declared == .agent ? .unknown : declared
        case .operatorNote:
            return declared == .automatic ? .automatic : .relayed
        default:
            return .automatic
        }
    }
}

/// Why the gate ran (privacy_trigger_kinds). Receipts carry it; the app only
/// needs to recognise the values.
enum PrivacyTriggerKindVocab: String, CaseIterable {
    case providerLaunch = "provider_launch"
    case incognitoEnd = "incognito_end"
    case chatTurn = "chat_turn"
    case chatStartup = "chat_startup"
    case chatSteer = "chat_steer"
    case chatContinuation = "chat_continuation"
    case runLaunch = "run_launch"
    case llmQuery = "llm_query"
}

/// What the gate does with personal data (privacy_owner_messages_rules). The
/// same three values serve both settings: the owner's own messages, and
/// messages from agents and unattended runs.
enum PrivacyMessagesRule: String, CaseIterable, Codable, Hashable {
    case label, ask, block

    /// The choice as the Settings control words it.
    var title: String {
        switch self {
        case .label: return "Label and send"
        case .ask: return "Ask first"
        case .block: return "Block"
        }
    }
}

/// Where an effective rule came from (privacy_rule_sources).
enum PrivacyRuleSource: String, CaseIterable, Codable, Hashable {
    case `default`
    case globalSetting = "global_setting"
    case projectSetting = "project_setting"
    /// A confidential or restricted project: the provider posture decided and
    /// neither message setting applies.
    case projectClassification = "project_classification"

    var explanation: String {
        switch self {
        case .default: return "the built-in default"
        case .globalSetting: return "your setting for all projects"
        case .projectSetting: return "your setting for this project"
        case .projectClassification: return "this project's classification, which these settings do not change"
        }
    }
}

/// The decision row that produced a label or a refusal (privacy_rule_ids).
enum PrivacyRuleID: String, CaseIterable, Codable, Hashable {
    case ownerLabel = "owner_label"
    case ownerAsk = "owner_ask"
    case ownerBlock = "owner_block"
    case coveredValue = "covered_value"
    case logOnlyDefault = "log_only_default"
    case otherAsk = "other_ask"
    case otherBlock = "other_block"
    case postureSatisfiedLabel = "posture_satisfied_label"

    /// One plain sentence saying why, for a hover or a refusal card.
    var explanation: String {
        switch self {
        case .ownerLabel: return "Personal data in your own messages is labelled and sent."
        case .ownerAsk: return "You chose to be asked before personal data in your own messages is sent."
        case .ownerBlock: return "You chose to block personal data in your own messages."
        case .coveredValue: return "You already allowed this value in this chat."
        case .logOnlyDefault: return "Personal data in messages you did not write is labelled and sent."
        case .otherAsk: return "You chose to be asked before personal data in messages from agents is sent."
        case .otherBlock: return "You chose to block personal data in messages from agents and unattended runs."
        case .postureSatisfiedLabel: return "This project is confidential or restricted and the provider meets its requirement, so personal data is labelled and sent."
        }
    }
}

/// Display names for finding kinds. Kinds are content-free category names from
/// the gate (never values); an unrecognised kind reads as a generic phrase so
/// a newer detector cannot leak a raw token into the transcript.
enum PrivacyFindingKind {
    static func displayName(_ kind: String) -> String {
        switch kind {
        case "email_address": return "email"
        case "us_ssn": return "Social Security number"
        case "payment_card": return "card number"
        case "configured_pattern": return "your sensitive pattern"
        default: return "personal data"
        }
    }

    /// "email, card number", in a stable order with no repeats.
    static func list(_ kinds: [String]) -> String {
        var seen = Set<String>()
        let names = kinds.map(displayName).filter { seen.insert($0).inserted }
        return names.isEmpty ? "personal data" : names.joined(separator: ", ")
    }
}

/// Whether the composer's current draft is exactly what the owner typed.
///
/// The composer text view is the only writer that goes through the draft
/// binding's setter; every app-side write (a teed draft, a restored draft, a
/// snippet, a quoted reply, voice transcription, history recall) assigns the
/// draft directly. So a draft is owner-typed only when it equals the last
/// text the text view pushed and nothing else wrote a non-empty draft since
/// the composer was last empty. Anything else is `owner_relayed`. A call site
/// that this type has never heard of therefore reads as relayed by default.
///
/// In memory only: no preference is written, and a relaunch forgets it, so a
/// draft restored after a relaunch is `owner_relayed`.
@MainActor
enum ComposerDraftProvenance {
    private static var lastTyped: [String: String] = [:]
    private static var tainted: Set<String> = []

    /// The text view pushed `text` through the binding. `previous` is the
    /// draft that was in place just before the push.
    static func typed(key: String, text: String, previous: String) {
        let known = lastTyped[key] ?? ""
        if previous.isEmpty {
            tainted.remove(key)
        } else if !previous.utf8.elementsEqual(known.utf8) {
            // Something other than typing wrote the draft the owner edited.
            tainted.insert(key)
        }
        if text.isEmpty { tainted.remove(key) }
        lastTyped[key] = text
    }

    /// The authorship of sending `draft` from the composer right now.
    static func authorship(key: String, draft: String) -> ChatPrivacyAuthorship {
        guard let known = lastTyped[key], !tainted.contains(key),
              known.utf8.elementsEqual(draft.utf8) else { return .ownerRelayed }
        return .ownerComposed
    }

    /// The composer was cleared by a send.
    static func cleared(key: String) {
        lastTyped[key] = ""
        tainted.remove(key)
    }

    static func resetForTesting() {
        lastTyped = [:]
        tainted = []
    }
}
