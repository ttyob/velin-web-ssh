package app.jeex.terminal.feature.ai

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
}

