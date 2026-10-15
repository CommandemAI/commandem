package app.commandem.android.data

/** Presentation of the authenticated server capability probe, never a token. */
data class MutationAccess(
    val canMutate: Boolean = false,
    val reason: String? = "Device permissions have not been checked.",
) {
    companion object {
        val Unknown = MutationAccess()
    }
}
