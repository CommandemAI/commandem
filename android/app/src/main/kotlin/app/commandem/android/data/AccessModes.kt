package app.commandem.android.data

/**
 * The chat's Access modes: which ones each agent offers, what they are
 * called, and what each agent warns about. This is the phone's copy of the
 * Mac's ChatModePrefs and ProviderPermissionDisclosure (menubar/Sources/
 * CommandemMenuBar/ChatPrefs.swift, ProviderPermissionDisclosure.swift), so
 * the same words mean the same thing on both. The ids are the wire values
 * in contract/vocab.json's chat_modes; AccessModesTest checks them against
 * that file.
 *
 * Pure Kotlin, no Android types, so it runs in JVM tests.
 */
object AccessModes {
    const val PLAN = "plan"
    const val ASK = "default"
    const val ACCEPT_EDITS = "acceptEdits"
    const val AUTO = "auto"
    const val FULL = "bypassPermissions"

    private val all = listOf(PLAN, ASK, ACCEPT_EDITS, AUTO, FULL)

    /** The modes an agent's menu lists, in the Mac's order. */
    fun modes(agent: String): List<String> = when (agent) {
        "antigravity" -> listOf(ASK, ACCEPT_EDITS, PLAN, FULL)
        "gemini", "local" -> listOf(PLAN, ASK, ACCEPT_EDITS, FULL)
        "grok", "muse" -> listOf(ASK, FULL)
        else -> all
    }

    private fun isCopilot(agent: String): Boolean = agent == "copilot" || agent == "acp:copilot"

    /** Why a listed mode cannot be chosen for this agent, or null when it can. */
    fun unavailableReason(mode: String, agent: String): String? {
        if (mode != PLAN) return null
        return when {
            agent == "gemini" ->
                "Plan is unavailable for Gemini because its CLI did not reliably prevent writes and commands. Choose an agent that supports Plan."
            isCopilot(agent) ->
                "Plan is unavailable for Copilot because Commandem cannot confirm its CLI stays read-only. Choose an agent that supports Plan."
            // The server refuses Plan for every custom ACP agent, not only Copilot.
            agent.startsWith("acp:") ->
                "Plan is unavailable for this agent because Commandem cannot confirm its CLI stays read-only. Choose an agent that supports Plan."
            else -> null
        }
    }

    /** True when [mode] is listed for [agent] and has no unavailable reason. */
    fun selectable(mode: String, agent: String): Boolean =
        mode in modes(agent) && unavailableReason(mode, agent) == null

    /** A stored mode, or Ask when it is missing or this agent cannot run it. */
    fun effective(mode: String?, agent: String): String =
        if (mode != null && selectable(mode, agent)) mode else ASK

    fun label(mode: String, agent: String): String = when (mode) {
        PLAN -> "Plan"
        ACCEPT_EDITS -> "Accept edits"
        AUTO -> "Auto"
        FULL -> "Full access"
        else -> if (agent == "antigravity") "Default" else "Ask"
    }

    /** Canonical agent order: Antigravity before Gemini (a separate agent). */
    val orderedAgents = listOf("claude", "codex", "antigravity", "gemini", "local")

    /** The agent's display name, as the Mac's ChatAgentPrefs.label falls back to it. */
    fun agentLabel(agent: String): String =
        AGENT_LABELS[agent] ?: agent.removePrefix("acp:").replaceFirstChar { it.uppercase() }

    /**
     * Mirrors contract/agent_display.json (the Go catalog's words). AccessModesTest
     * fails when any id here drifts from the contract, so edit the contract
     * first, then this table.
     */
    val AGENT_LABELS: Map<String, String> = mapOf(
        "claude" to "Claude",
        "codex" to "Codex",
        "gemini" to "Gemini",
        "antigravity" to "Antigravity",
        "goose" to "Goose",
        "local" to "Local",
        "grok" to "Grok Build (experimental)",
        "muse" to "Meta Muse (experimental)",
    )

    /** The one-line description shown under a mode's name in the menu. */
    fun description(mode: String, agent: String): String {
        unavailableReason(mode, agent)?.let { return it }
        return when (agent) {
            "local" -> when (mode) {
                PLAN -> "chat only; no tool schemas are sent"
                ASK -> "project reads are confined; edits and commands ask"
                ACCEPT_EDITS -> "confined edits apply; shell commands ask"
                FULL -> "confined edits auto-apply; shell follows the autonomy tier"
                else -> ""
            }
            "gemini" -> when (mode) {
                ASK -> "Gemini decides which edits and commands to ask about"
                ACCEPT_EDITS -> "Gemini can apply edits and run trusted commands without asking"
                FULL -> "Gemini can act without checking your Ask and Deny rules"
                else -> ""
            }
            "antigravity" -> when (mode) {
                PLAN -> "planning instruction; native tool permissions still apply"
                ACCEPT_EDITS -> "edits auto-apply; shell commands show a Commandem approval card"
                FULL -> "every tool auto-approved via Commandem's hook; terminal sandbox disabled (the hard guardrail floor still denies)"
                else -> "Commandem approval card for each shell or file-write call; shared project grants apply"
            }
            else -> when (mode) {
                PLAN -> "read-only; plans, never edits or runs"
                ASK -> "prompts before every tool"
                ACCEPT_EDITS -> "applies edits; asks before running"
                AUTO -> "${agentLabel(agent)} approves safe actions itself"
                FULL -> "reversible auto-approves; outward actions prompt"
                else -> ""
            }
        }
    }

    /** The per-agent caution shown under the composer for the current mode. */
    fun warning(agent: String, mode: String): String? = when (agent) {
        "gemini" -> when (mode) {
            ASK -> "Gemini can skip your Ask and Deny rules for commands or edits it trusts or runs through helper agents."
            ACCEPT_EDITS -> "Gemini can skip your Ask and Deny rules for commands it trusts, edits it accepts, or actions run by helper agents."
            FULL -> "In Full, Gemini can run commands and change files without checking your Ask and Deny rules."
            else -> null
        }
        "antigravity" -> when (mode) {
            PLAN -> "Plan is read-only, enforced by Commandem's gate"
            ACCEPT_EDITS -> "With approvals armed: inside-workspace edits apply automatically; approval cards for other guarded calls"
            FULL -> "Full access auto-approves ordinary calls; approval cards for guarded exceptions when armed"
            else -> "Commandem approval cards and eligible shared project grants when approvals are armed"
        }
        else -> null
    }
}
