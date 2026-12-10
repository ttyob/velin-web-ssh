package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiHistoryPage
import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.AiStream
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Assert.assertFalse
import org.junit.Test

class AiTranscriptMergeTest {
    @Test
    fun firstPromptDoesNotRequireReadableTranscript() {
        for (cli in listOf("codex", "claude", "agy")) {
            val info = AiInfo(cli = cli, available = false, inputAvailable = true)
            assertTrue(aiConversationInputEnabled(info, waiting = false))
            assertFalse(aiConversationInputEnabled(info, waiting = true))
            assertFalse(aiConversationInputEnabled(info.copy(inputAvailable = false), waiting = false))
        }
        assertFalse(aiConversationInputEnabled(null, waiting = false))
        assertFalse(aiConversationInputEnabled(AiInfo(cli = "bash", inputAvailable = true), waiting = false))
    }

    @Test
    fun terminalConfirmationTakesPriorityOverRunningAndPendingSend() {
        assertEquals("awaiting_input", effectiveAiTurnState("running", true, true, true))
        assertEquals("awaiting_input", effectiveAiTurnState("awaiting_input", true, false, true))
        assertEquals("running", effectiveAiTurnState("running", false, false, true))
        assertEquals("idle", effectiveAiTurnState("idle", false, false, true))
    }
    private fun message(id: String, role: String, content: String) =
        AiMessage(id = id, role = role, content = content)

    private fun stream(
        messages: List<AiMessage>,
        changed: Boolean = true,
        replace: Boolean = false,
        signature: String = "sig",
    ) = AiStream(changed = changed, signature = signature, replace = replace, messages = messages)

    @Test
    fun unchangedPollKeepsRowsAndCursor() {
        val current = listOf(
            message("u1", "user", "question"),
            message("a1", "assistant", "answer"),
        )
        val merged = mergeAiTranscript(current, stream(emptyList(), changed = false))
        assertSame(current, merged.messages)
        assertEquals("a1", merged.lastTranscriptId)
    }

    @Test
    fun appendDeltaKeepsHistoryAndUpdatesCursorRow() {
        val current = listOf(
            message("u1", "user", "question"),
            message("a1", "assistant", "partial"),
        )
        val merged = mergeAiTranscript(
            current,
            stream(
                listOf(
                    message("a1", "assistant", "final answer"),
                    message("u2", "user", "next question"),
                ),
            ),
        )
        assertEquals(listOf("u1", "a1", "u2"), merged.messages.map { it.id })
        assertEquals("final answer", merged.messages.first { it.id == "a1" }.content)
        assertEquals("u2", merged.lastTranscriptId)
    }

    @Test
    fun optimisticBubbleFoldsIntoTranscriptRow() {
        val pending = AiMessage(id = LOCAL_AI_MESSAGE_PREFIX + "1", role = "user", content = "hello")
        val current = listOf(message("u1", "user", "earlier"), pending)
        val merged = mergeAiTranscript(
            current,
            stream(listOf(message("u2", "user", "hello"))),
        )
        assertEquals(listOf("u1", "u2"), merged.messages.map { it.id })
        assertEquals("u2", merged.lastTranscriptId)
    }

    @Test
    fun optimisticBubbleSurvivesUntilTheCliWritesIt() {
        val pending = AiMessage(id = LOCAL_AI_MESSAGE_PREFIX + "1", role = "user", content = "hello")
        val merged = mergeAiTranscript(
            listOf(pending),
            stream(listOf(message("a1", "assistant", "still working"))),
        )
        assertEquals(listOf("a1", LOCAL_AI_MESSAGE_PREFIX + "1"), merged.messages.map { it.id })
        assertEquals("a1", merged.lastTranscriptId)
    }

    @Test
    fun replacementSnapshotDropsReclassifiedRows() {
        val current = listOf(
            message("u1", "user", "question"),
            message("progress", "assistant", "working"),
        )
        val merged = mergeAiTranscript(
            current,
            stream(
                listOf(
                    message("u1", "user", "question"),
                    message("final", "assistant", "done"),
                ),
                replace = true,
            ),
        )
        assertEquals(listOf("u1", "final"), merged.messages.map { it.id })
        assertEquals("final", merged.lastTranscriptId)
    }

    @Test
    fun repeatedDeltaRowsUpdateInPlace() {
        val current = listOf(message("a1", "assistant", "one"))
        val merged = mergeAiTranscript(
            current,
            stream(listOf(message("a1", "assistant", "two"), message("a1", "assistant", "three"))),
        )
        assertEquals(listOf("a1"), merged.messages.map { it.id })
        assertEquals("three", merged.messages.single().content)
    }

    @Test
    fun roleCorrectionReplacesTheOldBubbleInDeltasAndSnapshots() {
        val old = message("same-id", "user", "same text")
        val corrected = old.copy(role = "assistant")
        for (replace in listOf(false, true)) {
            val result = mergeAiTranscript(listOf(old), stream(listOf(corrected), replace = replace))
            assertEquals("assistant", result.messages.single().role)
            assertEquals("same-id", result.messages.single().id)
        }
    }

    @Test
    fun repeatedPromptsWithDistinctRecordIdsStayInTheirOriginalTurns() {
        val first = message("codex:user:turn-1", "user", "继续")
        val reply = message("codex:turn-1", "assistant", "first answer")
        val second = message("codex:user:turn-2", "user", "继续")
        val result = mergeAiTranscript(listOf(first, reply), stream(listOf(second)))
        assertEquals(listOf(first, reply, second), result.messages)
    }

    @Test
    fun replacementDoesNotDuplicatePendingRowAlreadyWritten() {
        val current = listOf(
            message("u1", "user", "question"),
            AiMessage(id = LOCAL_AI_MESSAGE_PREFIX + "2", role = "user", content = "second"),
        )
        val merged = mergeAiTranscript(
            current,
            stream(
                listOf(
                    message("u1", "user", "question"),
                    message("u2", "user", "second"),
                ),
                replace = true,
            ),
        )
        assertEquals(listOf("u1", "u2"), merged.messages.map { it.id })
    }

    private fun sourced(id: String, offset: Long, content: String = id, role: String = "assistant") =
        message(id, role, content).copy(sourceOffset = offset)

    private fun window(start: Long, rows: List<AiMessage>, generation: String = "source") =
        AiStream(changed = true, replace = true, replaceScope = "window", windowStart = start,
            generation = generation, messages = rows)

    @Test
    fun rollingWindowsRetainLoadedHistoryIncludingByteZero() {
        val old = sourced("old", 0)
        val middle = sourced("middle", 100)
        val first = mergeAiTranscript(listOf(old, middle), window(100, listOf(middle, sourced("new", 200))), "source")
        val second = mergeAiTranscript(first.messages, window(200, listOf(sourced("new", 200), sourced("tail", 300))), "source")
        assertEquals(listOf("old", "middle", "new", "tail"), second.messages.map { it.id })
        assertSame(old, second.messages.first())
        assertEquals("tail", second.lastTranscriptId)
    }

    @Test
    fun authoritativeWindowDeletesMissingRowsAndCorrectsRoleAndContent() {
        val old = sourced("old", 0)
        val untrusted = message("legacy", "user", "unknown byte position")
        val current = listOf(old, untrusted, sourced("correct", 100, "partial", "user"), sourced("deleted", 200))
        val correction = sourced("correct", 100, "final", "assistant")
        val result = mergeAiTranscript(current, window(100, listOf(correction)), "source")
        assertEquals(listOf(old, correction), result.messages)
        assertEquals("correct", result.lastTranscriptId)
    }

    @Test
    fun byteZeroWindowIsAuthoritativeAndAllCanClearToEmpty() {
        val old = sourced("old", 0)
        assertTrue(mergeAiTranscript(listOf(old), window(0, emptyList()), "source").messages.isEmpty())
        val reset = window(100, emptyList()).copy(replaceScope = "all")
        assertTrue(mergeAiTranscript(listOf(old), reset, "source").messages.isEmpty())
        assertEquals("", mergeAiTranscript(listOf(old), reset, "source").lastTranscriptId)
    }

    @Test
    fun generationChangeForcesFullResetEvenWithoutChangedOrReplace() {
        val local = message("local:pending", "user", "next")
        val next = sourced("same", 300, "new source")
        val response = AiStream(changed = false, replace = false, generation = "next", messages = listOf(next))
        val result = mergeAiTranscript(listOf(sourced("old", 0), sourced("same", 100), local), response, "previous")
        assertEquals(listOf(next, local), result.messages)
        assertEquals("same", result.lastTranscriptId)
        assertTrue(mergeAiTranscript(listOf(sourced("old", 0)), response.copy(messages = emptyList()), "previous").messages.isEmpty())
    }

    @Test
    fun sameIdWithNewSourceOffsetUpdatesAllFields() {
        val old = sourced("same", 0)
        val moved = old.copy(sourceOffset = 200)
        assertEquals(moved, mergeAiMessage(old, moved))
        assertSame(old, mergeAiMessage(old, old.copy()))
        for (response in listOf(window(100, listOf(moved)), window(100, listOf(moved)).copy(replace = false))) {
            assertEquals(listOf(moved), mergeAiTranscript(listOf(old), response, "source").messages)
        }
    }

    @Test
    fun legacyReplaceAndIncompleteWindowMetadataRemainFullReplacements() {
        val old = sourced("old", 0)
        val next = sourced("new", 100)
        val legacy = stream(listOf(next), replace = true)
        assertEquals(listOf(next), mergeAiTranscript(listOf(old), legacy).messages)
        assertEquals(listOf(next), mergeAiTranscript(listOf(old), window(100, listOf(next)).copy(windowStart = null), "source").messages)
    }

    @Test
    fun pageCompletingAfterLiveDeltaKeepsLiveCorrectionsAndNewestRows() {
        val requestTime = listOf(sourced("overlap", 100, "partial"))
        val live = mergeAiTranscript(requestTime, AiStream(changed = true, generation = "source",
            messages = listOf(sourced("overlap", 100, "live final", "user"), sourced("new", 200))), "source")
        val page = AiHistoryPage(generation = "source", messages = listOf(
            sourced("old", 0), sourced("overlap", 100, "stale page"), sourced("old", 0)))
        val merged = mergeAiHistoryPage(live.messages, page)
        assertEquals(listOf("old", "overlap", "new"), merged.map { it.id })
        assertEquals("live final", merged[1].content)
        assertEquals("user", merged[1].role)
        assertSame(live.messages[1], merged.last())
        assertEquals("new", live.lastTranscriptId)
    }

    @Test
    fun refreshedCursorRefillsGapsInSourceOrderWithoutMovingPendingEchoes() {
        val first = sourced("first", 0)
        val live = sourced("live", 300)
        val pending = message("local:1", "user", "pending")
        val result = mergeAiHistoryPage(listOf(first, live, pending),
            AiHistoryPage(messages = listOf(sourced("middle", 100), sourced("next", 200))), 300)
        assertEquals(listOf("first", "middle", "next", "live", "local:1"), result.map { it.id })
        assertSame(first, result.first())
        assertSame(live, result[3])
        assertSame(pending, result.last())
    }

    @Test
    fun pageCannotReviveRowsDeletedByTheLatestLiveWindow() {
        val current = listOf(sourced("live", 200), message("local:1", "user", "pending"))
        val page = AiHistoryPage(messages = listOf(sourced("old", 0), sourced("deleted", 150), sourced("live", 200, "stale")))
        assertEquals(listOf("old", "live", "local:1"), mergeAiHistoryPage(current, page, liveWindowStart = 100).map { it.id })
        assertSame(current, mergeAiHistoryPage(current, page.copy(messages = emptyList()), 100))
    }
}

