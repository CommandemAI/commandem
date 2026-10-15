package app.commandem.android.data

/**
 * Extracts a fenced ` ```options ` / ` ```options-multi ` block from an
 * assistant message's text -- the root CLAUDE.md's "Ask with options,
 * never prose questions" directive: whenever the agent offers a real
 * choice, it emits one of these fenced blocks (one option per line)
 * alongside its prose, so a client can render tappable chips instead of
 * making the user type an answer. [multi] distinguishes a single-choice
 * `options` block (tap one, send) from `options-multi` (checkboxes + a
 * "Use N selected" action).
 */
data class OptionsBlock(val multi: Boolean, val options: List<String>)

private val optionsBlockRegex = Regex(
    "```options(-multi)?[ \\t]*\\r?\\n(.*?)```",
    setOf(RegexOption.DOT_MATCHES_ALL),
)

/**
 * Parses the FIRST fenced options block in [text], or null when there is
 * none (the overwhelming majority of messages). A block with no non-blank
 * lines is treated as absent -- an empty chip row would be a rendering bug,
 * not a real choice.
 */
fun parseOptionsBlock(text: String): OptionsBlock? {
    val match = optionsBlockRegex.find(text) ?: return null
    val multi = match.groupValues[1] == "-multi"
    val options = match.groupValues[2]
        .lineSequence()
        .map { it.trim() }
        .filter { it.isNotEmpty() }
        .toList()
    if (options.isEmpty()) return null
    return OptionsBlock(multi = multi, options = options)
}

/**
 * [text] with its fenced options block (if any) removed, for display above
 * the chip row -- the directive's "the prose version can stay above it for
 * readability" allowance, applied by stripping the machine-readable block
 * rather than showing it twice.
 */
fun stripOptionsBlock(text: String): String = optionsBlockRegex.replace(text, "").trimEnd()
