package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiHistoryPage
import app.jeex.terminal.core.model.AiStream
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AiConversationHistoryTest {
    private fun live(cursor: String = "window", generation: String = "source") = AiStream(
        changed = true, replace = true, replaceScope = "window", generation = generation,
        record = "record", windowStart = 100, historyCursor = cursor, hasMoreHistory = true,
    )
    private fun page(cursor: String, more: Boolean = true) = AiHistoryPage(
        generation = "source", record = "record", windowStart = 0,
        historyCursor = cursor, hasMoreHistory = more,
    )

    @Test
    fun emptyBodyPagesCanAdvanceAndReachTheEarliestRecord() {
        val initial = AiConversationHistory().afterStream(live())
        val older = initial.afterPage(initial, page("older"))!!
        assertEquals("older", older.cursor)
        assertTrue(older.hasMore)
        val earliest = older.afterPage(older, page("", more = false))!!
        assertEquals("", earliest.cursor)
        assertFalse(earliest.hasMore)
    }

    @Test
    fun laterWindowsNeverMoveTheHistoryCursorForward() {
        val initial = AiConversationHistory().afterStream(live())
        val older = initial.afterPage(initial, page("older"))!!
        val next = older.afterStream(live("newer window").copy(windowStart = 200))
        assertEquals("older", next.cursor)
        assertTrue(next.hasMore)
        assertEquals(200L, next.liveWindowStart)
        assertEquals(older.revision, next.revision)
        assertEquals("older", next.afterStream(live("newer").copy(changed = false, replace = false)).cursor)
    }

    @Test
    fun fullResetAndSourceChangeInvalidateInFlightPages() {
        val initial = AiConversationHistory().afterStream(live())
        val reset = initial.afterStream(live("reset").copy(replaceScope = "all"))
        assertEquals("reset", reset.cursor)
        assertNull(reset.afterPage(initial, page("older")))
        val changed = initial.afterStream(live("other cursor", "other"))
        assertEquals("other", changed.generation)
        assertNull(changed.afterPage(initial, page("older")))
        assertNull(initial.afterPage(initial, page("older").copy(generation = "other")))
        assertNull(initial.afterPage(initial, page("older").copy(record = "other record")))
        assertNull(initial.afterStream(live().copy(record = "other record")).afterPage(initial, page("older")))
    }

    @Test
    fun completingOnePageInvalidatesDuplicateOlderRequests() {
        val initial = AiConversationHistory().afterStream(live())
        val older = initial.afterPage(initial, page("older"))!!
        assertNull(older.afterPage(initial, page("stale")))
        // Live append during the request does not invalidate its source or cursor.
        val appended = initial.afterStream(live("ignored").copy(replace = false))
        assertNotNull(appended.afterPage(initial, page("older")))
    }

    @Test
    fun expiredCursorAcceptsFreshMetadataWithoutRequiringATextReset() {
        val initial = AiConversationHistory().afterStream(live())
        val older = initial.afterPage(initial, page("older"))!!
        val expired = older.invalidate(older)
        assertTrue(expired.cursorInvalidated)
        assertNull(expired.afterPage(older, page("too late")))
        val fresh = expired.afterStream(live("fresh token").copy(changed = false, replace = false))
        assertFalse(fresh.cursorInvalidated)
        assertEquals("fresh token", fresh.cursor)
        assertTrue(fresh.hasMore)
        assertTrue(fresh.revision > older.revision)
        assertNull(fresh.afterPage(older, page("too late")))
        assertNotNull(fresh.afterPage(fresh, page("fresh older")))
        assertTrue(aiHistoryNeedsResync(404, "ai_history_reset"))
        assertTrue(aiHistoryNeedsResync(409, "ai_history_reset"))
        assertFalse(aiHistoryNeedsResync(404, "transcript_not_found"))
        assertFalse(aiHistoryNeedsResync(500, "ai_history_reset"))
    }

    @Test
    fun oldStreamsDecodeWithCompatibleDefaultsAndZeroOffsetRemainsValid() {
        val stream = Json.decodeFromString<AiStream>("""{"changed":true,"replace":true,"messages":[{"id":"old","sourceOffset":0}]}""")
        assertEquals("", stream.generation)
        assertEquals("", stream.replaceScope)
        assertNull(stream.windowStart)
        assertEquals(0L, stream.messages.single().sourceOffset)
        assertFalse(stream.hasMoreHistory)
        assertFalse(stream.catchingUp)
        assertTrue(stream.replacesAll(""))
    }
}
