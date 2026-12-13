package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiActivity
import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiStream

internal data class AiConversationStreamBatch(
    val stream: AiStream,
    val history: AiConversationHistory,
    val transcript: AiTranscriptMerge?,
    val reset: Boolean,
    val sourceChanged: Boolean,
    val awaitingTranscript: Boolean = false,
)

/** Keep the latest completed answer and the one currently running turn. */
internal fun recentAiActivityWindow(messages: List<AiMessage>, activities: List<AiActivity>): List<AiActivity> {
    if (activities.isEmpty()) return activities
    val latestAnswerId = messages.lastOrNull {
        it.role.equals("assistant", ignoreCase = true) && it.id.isNotBlank() &&
            !it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX)
    }?.id.orEmpty()
    val lastLive = activities.lastOrNull { it.messageIDs.isEmpty() }
    return activities.filter { activity ->
        (lastLive != null && activity.messageIDs.isEmpty() && activity.turnID == lastLive.turnID) ||
            (latestAnswerId.isNotEmpty() && latestAnswerId in activity.messageIDs)
    }
}

/** Cached history can render while connecting, but its last model is not proof
 * of the live CLI selection. Only expose that fallback after a live source has
 * replaced or acknowledged the cached snapshot. */
internal fun verifiedAiModelFallback(messages: List<AiMessage>, sourceVerified: Boolean): String {
    if (!sourceVerified) return ""
    return messages.lastOrNull {
        it.role.equals("assistant", ignoreCase = true) && it.model.isNotBlank()
    }?.model.orEmpty()
}

internal fun aiPreviousUserPrompt(messages: List<AiMessage>, messageId: String): String {
    val index = messages.indexOfFirst { it.id == messageId }
    if (index <= 0) return ""
    return messages.subList(0, index).lastOrNull { it.role.equals("user", ignoreCase = true) }?.content.orEmpty()
}

/** Fold every frame in order. Dropping all but the last delta would lose text,
 * and a usage-only frame must not discard the preceding activities/messages. */
internal fun prepareAiConversationStreamBatch(
    messages: List<AiMessage>,
    history: AiConversationHistory,
    incomingFrames: List<AiStream>,
): AiConversationStreamBatch {
    require(incomingFrames.isNotEmpty())
    // A detected CLI may not have a readable resume record yet. Its pending
    // response is not an authoritative empty transcript or a source change.
    val frames = incomingFrames.filterNot {
        it.pending && it.generation.isBlank() && it.messages.isEmpty()
    }
    if (frames.isEmpty()) return AiConversationStreamBatch(
        stream = incomingFrames.last(), history = history, transcript = null,
        reset = false, sourceChanged = false, awaitingTranscript = true,
    )
    var nextHistory = history
    var transcript: AiTranscriptMerge? = null
    var activity = frames.first().activity
    var usage = frames.first().usage
    var reset = false
    var sourceChanged = false
    for (frame in frames) {
        val replaces = frame.replacesAll(nextHistory.generation)
        if (frame.generation != nextHistory.generation) {
            sourceChanged = true
            activity = null
            usage = null
        }
        if (frame.changed || replaces) {
            transcript = mergeAiTranscript(transcript?.messages ?: messages, frame, nextHistory.generation)
        }
        reset = reset || replaces
        frame.activity?.let { activity = it }
        frame.usage?.let { usage = it }
        nextHistory = nextHistory.afterStream(frame)
    }
    return AiConversationStreamBatch(
        stream = frames.last().copy(activity = activity, usage = usage),
        history = nextHistory, transcript = transcript, reset = reset, sourceChanged = sourceChanged,
    )
}

internal data class AiConversationScrollTarget(val index: Int, val offset: Int = 0)

/** Resolve just before publication, after background work, so a reader's latest
 * position wins. Requesting this target with the data update uses one measure. */
internal fun aiConversationRefreshTarget(
    previous: List<AiMessage>,
    next: List<AiMessage>,
    firstVisibleIndex: Int,
    firstVisibleOffset: Int,
    following: Boolean,
    scrolling: Boolean,
    sourceChanged: Boolean,
    liveRows: Int,
    previousLiveRows: Int = 0,
): AiConversationScrollTarget? {
    if (scrolling || next.size + liveRows == 0) return null
    if (following) return AiConversationScrollTarget(next.size + liveRows - 1, 100_000)
    if (sourceChanged) return AiConversationScrollTarget(0)
    if (previousLiveRows > 0 && liveRows > 0 && firstVisibleIndex == previous.size) {
        return AiConversationScrollTarget(next.size, firstVisibleOffset.coerceAtLeast(0))
    }
    val anchor = previous.getOrNull(firstVisibleIndex)
    val index = anchor?.let { row -> next.indexOfFirst { it.id == row.id } } ?: -1
    if (index >= 0) return AiConversationScrollTarget(index, firstVisibleOffset.coerceAtLeast(0))
    // If an authoritative correction removed the visible row, retain its nearest
    // surviving neighbour instead of jumping to the end of the transcript.
    val indices = next.withIndex().associate { it.value.id to it.index }
    previous.drop(firstVisibleIndex.coerceAtLeast(0)).firstNotNullOfOrNull { indices[it.id] }
        ?.let { return AiConversationScrollTarget(it) }
    previous.take(firstVisibleIndex.coerceAtLeast(0)).asReversed()
        .firstNotNullOfOrNull { indices[it.id] }
        ?.let { return AiConversationScrollTarget(it) }
    return AiConversationScrollTarget(firstVisibleIndex.coerceIn(0, next.size + liveRows - 1))
}

/** A restored answer must not briefly use the previous version's typing cursor. */
internal fun aiMessageShownContent(content: String, visibleChars: Int, animate: Boolean): String =
    if (animate) content.take(visibleChars.coerceIn(0, content.length)) else content
