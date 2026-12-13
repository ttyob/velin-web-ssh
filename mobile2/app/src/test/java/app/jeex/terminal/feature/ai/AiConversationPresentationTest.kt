package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiStream
import app.jeex.terminal.core.model.AiActivity
import app.jeex.terminal.core.model.AiSessionUsage
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class AiConversationPresentationTest {
    private fun rows(vararg ids: String) = ids.map { AiMessage(id = it, role = "assistant", content = it) }

    @Test
    fun refreshedWindowKeepsReadingAnchorWhenOlderRowsAppear() {
        assertEquals(AiConversationScrollTarget(3, 47), aiConversationRefreshTarget(
            rows("c", "d", "e"), rows("a", "b", "c", "d", "e", "f"),
            1, 47, following = false, scrolling = false, sourceChanged = false, liveRows = 0,
        ))
    }

    @Test
    fun followingPinsNewBottomIncludingItsLiveCard() {
        assertEquals(AiConversationScrollTarget(3, 100_000), aiConversationRefreshTarget(
            rows("a", "b"), rows("a", "b", "c"),
            1, 47, following = true, scrolling = false, sourceChanged = false, liveRows = 1,
        ))
    }

    @Test
    fun publicationDoesNotCancelDraggingOrFlinging() {
        for (following in listOf(false, true)) {
            assertNull(aiConversationRefreshTarget(rows("a"), rows("a", "b"),
                0, 20, following, scrolling = true, sourceChanged = false, liveRows = 0))
        }
    }

    @Test
    fun removedAnchorUsesNextSurvivingRow() {
        assertEquals(AiConversationScrollTarget(1), aiConversationRefreshTarget(
            rows("a", "b", "c"), rows("a", "c", "d"),
            1, 90, following = false, scrolling = false, sourceChanged = false, liveRows = 0,
        ))
    }

    @Test
    fun changedSourceCannotReuseAnUnrelatedReadingAnchor() {
        assertEquals(AiConversationScrollTarget(0), aiConversationRefreshTarget(
            rows("a", "b"), rows("b", "c"),
            1, 90, following = false, scrolling = false, sourceChanged = true, liveRows = 0,
        ))
        assertNull(aiConversationRefreshTarget(rows("a"), emptyList(),
            0, 0, following = true, scrolling = false, sourceChanged = true, liveRows = 0))
    }

    @Test
    fun liveCardAnchorAndDeletedTailStayInRange() {
        assertEquals(AiConversationScrollTarget(1), aiConversationRefreshTarget(
            rows("a", "b"), rows("a", "b"),
            2, 50, following = false, scrolling = false, sourceChanged = false, liveRows = 0,
        ))
        assertEquals(AiConversationScrollTarget(0), aiConversationRefreshTarget(
            rows("a", "b"), rows("a"),
            1, 50, following = false, scrolling = false, sourceChanged = false, liveRows = 0,
        ))
    }

    @Test
    fun readingInsideLiveCardKeepsItsOffsetWhenMessagesAndActivitiesRefresh() {
        assertEquals(AiConversationScrollTarget(2, 740), aiConversationRefreshTarget(
            rows("a"), rows("a", "b"),
            1, 740, following = false, scrolling = false, sourceChanged = false,
            liveRows = 1, previousLiveRows = 1,
        ))
        assertEquals(AiConversationScrollTarget(0, 200), aiConversationRefreshTarget(
            emptyList(), emptyList(),
            0, 200, following = false, scrolling = false, sourceChanged = false,
            liveRows = 1, previousLiveRows = 1,
        ))
    }

    @Test
    fun activityWindowKeepsLatestAnswerAndOnlyTheRunningTurn() {
        val messages = listOf(
            AiMessage(id = "old-answer", role = "assistant"),
            AiMessage(id = "latest-answer", role = "assistant"),
        )
        val activities = listOf(
            AiActivity(id = "old", turnID = "turn-old", messageIDs = listOf("old-answer")),
            AiActivity(id = "latest", turnID = "turn-latest", messageIDs = listOf("latest-answer")),
            AiActivity(id = "live", turnID = "turn-live"),
        )
        assertEquals(listOf("latest", "live"), recentAiActivityWindow(messages, activities).map { it.id })
        assertEquals(listOf("latest"), recentAiActivityWindow(messages, activities.dropLast(1)).map { it.id })
    }

    @Test
    fun cachedMessageModelNeverBecomesTheCurrentModelBeforeLiveVerification() {
        val messages = listOf(
            AiMessage(id = "old", role = "assistant", content = "cached", model = "gpt-old"),
            AiMessage(id = "live", role = "assistant", content = "live", model = "gpt-live"),
        )
        assertEquals("", verifiedAiModelFallback(messages, sourceVerified = false))
        assertEquals("gpt-live", verifiedAiModelFallback(messages, sourceVerified = true))
    }

    @Test
    fun retryUsesThePromptBeforeTheSelectedAnswerRatherThanTheLatestTask() {
        val messages = listOf(
            AiMessage(id = "u1", role = "user", content = "first task"),
            AiMessage(id = "a1", role = "assistant", content = "first answer"),
            AiMessage(id = "u2", role = "user", content = "second task"),
            AiMessage(id = "a2", role = "assistant", content = "second answer"),
        )
        assertEquals("first task", aiPreviousUserPrompt(messages, "a1"))
        assertEquals("second task", aiPreviousUserPrompt(messages, "a2"))
        assertEquals("", aiPreviousUserPrompt(messages, "missing"))
        assertEquals("", aiPreviousUserPrompt(messages, "u1"))
    }

    private fun frame(vararg ids: String, generation: String = "source", catchingUp: Boolean = false) = AiStream(
        changed = true, generation = generation, messages = rows(*ids), catchingUp = catchingUp,
        record = "record", signature = ids.joinToString(),
    )

    @Test
    fun pendingRecordDoesNotClearCachedTranscriptOrInitializeHistory() {
        val history = AiConversationHistory(generation = "source")
        val pending = frame(generation = "").copy(pending = true, replace = true, replaceScope = "all")
        val batch = prepareAiConversationStreamBatch(rows("cached"), history, listOf(pending))
        assertTrue(batch.awaitingTranscript)
        assertEquals(history, batch.history)
        assertNull(batch.transcript)
        assertFalse(batch.reset)
        assertFalse(batch.sourceChanged)
        assertFalse(batch.history.initialized)
    }

    @Test
    fun pendingFramesAroundSnapshotDoNotWipeContentOrChangeSource() {
        val history = AiConversationHistory(generation = "source")
        val pending = frame(generation = "").copy(pending = true, replace = true)
        val snapshot = frame("cached", "new").copy(replace = true, historyCursor = "older")
        val batch = prepareAiConversationStreamBatch(rows("cached"), history,
            listOf(pending, snapshot, pending))
        assertEquals(listOf("cached", "new"), batch.transcript!!.messages.map { it.id })
        assertEquals("source", batch.history.generation)
        assertEquals("older", batch.history.cursor)
        assertFalse(batch.sourceChanged)
        assertFalse(batch.awaitingTranscript)
        assertEquals(snapshot, batch.stream)
    }

    @Test
    fun authoritativeEmptyTranscriptStillRemovesCachedContent() {
        val batch = prepareAiConversationStreamBatch(rows("cached"),
            AiConversationHistory(generation = "source"),
            listOf(frame().copy(replace = true, replaceScope = "all")))
        assertEquals(emptyList<AiMessage>(), batch.transcript!!.messages)
        assertTrue(batch.reset)
        assertFalse(batch.awaitingTranscript)
    }

    @Test
    fun batchedDeltasKeepEveryMessageAndLatestCursor() {
        val history = AiConversationHistory(generation = "source", initialized = true)
        val first = frame("b", catchingUp = true).copy(historyCursor = "older", hasMoreHistory = true)
        val last = frame("c").copy(historyCursor = "ignored-on-ordinary-delta")
        val batch = prepareAiConversationStreamBatch(rows("a"), history, listOf(first, last))
        assertEquals(listOf("a", "b", "c"), batch.transcript!!.messages.map { it.id })
        assertEquals("c", batch.transcript.lastTranscriptId)
        assertEquals(last.signature, batch.stream.signature)
        assertFalse(batch.stream.catchingUp)
        assertFalse(batch.reset)
        assertFalse(batch.sourceChanged)
        // Ordinary deltas must never move an existing pagination cursor forward.
        assertEquals(history.cursor, batch.history.cursor)
    }

    @Test
    fun trailingUsageFrameDoesNotDiscardTextOrActivities() {
        val activity = listOf(AiActivity(id = "tool", messageIDs = listOf("b")))
        val usage = AiSessionUsage(totalTokens = 321)
        val batch = prepareAiConversationStreamBatch(rows("a"),
            AiConversationHistory(generation = "source", initialized = true),
            listOf(frame("b").copy(activity = activity),
                frame().copy(changed = false, usage = usage)))
        assertEquals(listOf("a", "b"), batch.transcript!!.messages.map { it.id })
        assertEquals(activity, batch.stream.activity)
        assertEquals(usage, batch.stream.usage)
    }

    @Test
    fun sourceReplacementInABatchDiscardsOldMessagesAndPresentation() {
        val batch = prepareAiConversationStreamBatch(rows("old"),
            AiConversationHistory(generation = "source", initialized = true),
            listOf(frame("a").copy(activity = listOf(AiActivity(id = "old-tool")),
                usage = AiSessionUsage(totalTokens = 999)),
                frame("b", generation = "new").copy(historyCursor = "new-older"),
                frame("c", generation = "new")))
        assertEquals(listOf("b", "c"), batch.transcript!!.messages.map { it.id })
        assertNull(batch.stream.activity)
        assertNull(batch.stream.usage)
        assertTrue(batch.reset)
        assertTrue(batch.sourceChanged)
        assertEquals("new-older", batch.history.cursor)
    }

    @Test
    fun intermediateAuthoritativeDeletionCannotBeRevivedByLaterDelta() {
        val replacement = frame("a").copy(replace = true, replaceScope = "all")
        val batch = prepareAiConversationStreamBatch(rows("a", "deleted"),
            AiConversationHistory(generation = "source", initialized = true),
            listOf(replacement, frame("c")))
        assertEquals(listOf("a", "c"), batch.transcript!!.messages.map { it.id })
        assertTrue(batch.reset)
        assertFalse(batch.sourceChanged)
    }

    @Test
    fun explicitEmptyActivitiesAndMetadataOnlyUpdatesRemainAuthoritative() {
        val batch = prepareAiConversationStreamBatch(rows("a"),
            AiConversationHistory(generation = "source", initialized = true),
            listOf(frame().copy(changed = false, activity = listOf(AiActivity(id = "tool"))),
                frame().copy(changed = false, activity = emptyList())))
        assertNull(batch.transcript)
        assertEquals(emptyList<AiActivity>(), batch.stream.activity)
        assertFalse(batch.reset)
    }

    @Test
    fun restoredAnswerImmediatelyShowsAllOfItsNewContent() {
        assertEquals("old and new answer", aiMessageShownContent("old and new answer", 3, animate = false))
        assertEquals("short", aiMessageShownContent("short", 100, animate = false))
        assertEquals("old", aiMessageShownContent("old and new answer", 3, animate = true))
        assertEquals("", aiMessageShownContent("answer", -1, animate = true))
    }
}
