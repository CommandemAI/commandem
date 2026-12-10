package app.commandem.android.ui

/**
 * The owner-approved product vocabulary (Mission m-004f079c Stage 6). Every
 * screen takes concept words from here; ConceptLabelsTest asserts each pair
 * equals contract/vocab.json concept_labels, so a drifted literal fails a test.
 */
internal object ConceptLabels {
    val ACCOUNT = Concept("Account", "Accounts")
    val PROFILE = Concept("Profile", "Profiles")
    val PERSONA = Concept("Persona", "Personas")
    val GUARDRAILS = Concept("Guardrails", "Guardrails")
    val MEMBER = Concept("Member", "Members")
    val SQUADRON_TEMPLATE = Concept("Squadron template", "Squadron templates")
    val TIER = Concept("Tier", "Tiers")
    val LOADOUT = Concept("Loadout", "Loadouts")
    val STANDING_SQUADRON = Concept("Admiral's Guard", "Admiral's Guards")

    /** vocab.json key to the client's pair, for the pinning test. */
    val ALL: Map<String, Concept> = mapOf(
        "account" to ACCOUNT, "profile" to PROFILE, "persona" to PERSONA, "guardrails" to GUARDRAILS,
        "member" to MEMBER, "squadron_template" to SQUADRON_TEMPLATE, "tier" to TIER, "loadout" to LOADOUT,
        "standing_squadron" to STANDING_SQUADRON,
    )
}

internal data class Concept(val singular: String, val plural: String)
