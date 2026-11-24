package app.commandem.android.data

/** Scripted authenticator: answers each prompt with [next] and counts prompts. */
class FakeOwnerAuthenticator(var next: OwnerAuthResult = OwnerAuthResult.Success) : OwnerAuthenticator {
    var prompts = 0
        private set

    override suspend fun authenticate(reason: String): OwnerAuthResult {
        prompts++
        return next
    }
}

class FakeClock(var nowMs: Long = 1_000L) {
    fun advanceMinutes(minutes: Long) { nowMs += minutes * 60_000L }
}
