package app.commandem.android.data

import kotlinx.coroutines.CancellationException

/**
 * The Admiral note box. The draft is cleared only once the server has staged
 * the note; on a failure it stays so the owner can send it again, and the
 * error is plain words ([failureWords] maps the exception).
 */
class AdmiralComposer(private val api: CommandemApi, private val failureWords: (Exception) -> String) {
    var draft: String = ""
    var error: String? = null
        private set
    val sent: MutableList<String> = mutableListOf()

    /** Sends the current draft; returns true when the note was staged. */
    suspend fun send(): Boolean {
        val text = draft.trim()
        if (text.isEmpty()) return false
        error = null
        return try {
            api.admiralSay(text)
            sent.add(text)
            draft = ""
            true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = failureWords(e)
            false
        }
    }
}
