package app.commandem.android.data

/**
 * Turns the data of an incoming VIEW intent into a pairing link, or null
 * when the intent is not one. Pure, so intent routing is testable without
 * an Activity. The manifest filters (commandem://pair and https /pair)
 * decide what reaches the app; this decides what the setup form receives.
 */
object PairingIntent {
    const val ACTION_VIEW = "android.intent.action.VIEW"

    fun linkFrom(action: String?, dataString: String?): PairingPayload? {
        if (action != ACTION_VIEW) return null
        return PairingPayload.parse(dataString ?: return null)
    }
}

/**
 * A pairing link that arrived from outside the app. A class (identity
 * equality), so opening the same link twice still refills the form.
 */
class IncomingPairingLink(val payload: PairingPayload)
