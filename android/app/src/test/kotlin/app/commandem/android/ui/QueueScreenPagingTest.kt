package app.commandem.android.ui

import app.commandem.android.data.QueueDefaults
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * [nextQueueLimit] is the pure step function behind QueueScreen's "Load
 * more" button (ScreenHosts.kt's `QueueScreenHost`): given the CURRENT
 * `?limit=N` just fetched, what should the NEXT request ask for. Tested
 * directly, no Compose runtime involved.
 */
class QueueScreenPagingTest {
    @Test
    fun stepsByOnePageFromTheDefault() {
        assertEquals(
            QueueDefaults.DEFAULT_LIMIT * 2,
            nextQueueLimit(QueueDefaults.DEFAULT_LIMIT),
        )
    }

    @Test
    fun neverExceedsTheServersMaxLimit() {
        assertEquals(QueueDefaults.MAX_LIMIT, nextQueueLimit(QueueDefaults.MAX_LIMIT))
        assertEquals(
            QueueDefaults.MAX_LIMIT,
            nextQueueLimit(QueueDefaults.MAX_LIMIT - QueueDefaults.DEFAULT_LIMIT / 2),
        )
    }

    @Test
    fun repeatedPagingEventuallyReachesTheCeilingAndStaysThere() {
        var limit = QueueDefaults.DEFAULT_LIMIT
        repeat(50) { limit = nextQueueLimit(limit) }
        assertEquals(QueueDefaults.MAX_LIMIT, limit)
    }
}
