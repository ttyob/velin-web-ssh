package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiHistoryPage
import app.jeex.terminal.core.model.AiStream

/** History owns a separate cursor. Initial sync, authoritative resets and an
 * explicitly expired cursor may seed it from live metadata. Ordinary windows
 * must never move a reader's pagination cursor forward. */
internal data class AiConversationHistory(
    val generation: String = "",
    val record: String = "",
    val cursor: String = "",
    val hasMore: Boolean = false,
    val initialized: Boolean = false,
    val revision: Long = 0,
    val liveWindowStart: Long? = null,
    val cursorInvalidated: Boolean = false,
) {
    fun afterStream(stream: AiStream): AiConversationHistory {
        val reset = !initialized || stream.replacesAll(generation)
        if (reset) return AiConversationHistory(
            generation = stream.generation,
            record = stream.record,
            cursor = stream.historyCursor,
            hasMore = stream.hasMoreHistory,
            initialized = true,
            revision = revision + 1,
            liveWindowStart = stream.windowStart,
        )
        if (cursorInvalidated) return copy(
            record = stream.record, cursor = stream.historyCursor, hasMore = stream.hasMoreHistory,
            cursorInvalidated = false, revision = revision + 1,
            liveWindowStart = if (stream.changed && stream.replace) stream.windowStart else liveWindowStart,
        )
        return copy(record = stream.record, liveWindowStart =
            if (stream.changed && stream.replace) stream.windowStart else liveWindowStart)
    }

    fun invalidate(request: AiConversationHistory): AiConversationHistory =
        if (accepts(request)) copy(cursorInvalidated = true, revision = revision + 1) else this

    fun accepts(request: AiConversationHistory): Boolean =
        initialized && !cursorInvalidated && revision == request.revision && generation == request.generation &&
            record == request.record && cursor == request.cursor

    fun afterPage(request: AiConversationHistory, page: AiHistoryPage): AiConversationHistory? {
        if (!accepts(request) || page.generation != generation || page.record != record) return null
        return copy(cursor = page.historyCursor, hasMore = page.hasMoreHistory)
    }
}

internal fun aiHistoryNeedsResync(status: Int, code: String): Boolean =
    status in setOf(404, 409) && code == "ai_history_reset"
