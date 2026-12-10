package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiMessage
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class AiConversationStoreTest {
    @get:Rule val temporary = TemporaryFolder()
    private val json = Json { ignoreUnknownKeys = true }
    private fun snapshot(id: String = "session") = AiConversationSnapshot(
        sessionId = id, cli = "claude", directory = "/project",
        messages = listOf(AiMessage(id = "user", role = "user", content = "question"),
            AiMessage(id = "answer", role = "assistant", content = "answer")),
        anchorId = "user", anchorOffset = 42, atBottom = false,
    )

    @Test
    fun snapshotSurvivesRecreationAndKeepsReadingAnchor() {
        val root = temporary.newFolder()
        AiConversationStore(root, json, "server/account").save(snapshot())
        assertEquals(snapshot(), AiConversationStore(root, json, "server/account").load("session"))
    }

    @Test
    fun generationSurvivesRecreationWithoutPersistingRealtimeCursors() {
        val root = temporary.newFolder()
        val saved = snapshot().copy(generation = "source-identity",
            messages = listOf(AiMessage(id = "zero", sourceOffset = 0)))
        AiConversationStore(root, json, "scope").save(saved)
        val loaded = AiConversationStore(root, json, "scope").load("session")!!
        assertEquals("source-identity", loaded.generation)
        assertEquals(0L, loaded.messages.single().sourceOffset)
        val encoded = root.walkTopDown().single { it.extension == "json" }.readText()
        assertFalse(encoded.contains("signature"))
        assertFalse(encoded.contains("\"after\""))
        val legacy = json.decodeFromString<AiConversationSnapshot>("""{"sessionId":"session","messages":[{"id":"old"}]}""")
        assertEquals("", legacy.generation)
        assertNull(legacy.messages.single().sourceOffset)
    }

    @Test
    fun accountsServersAndSessionsDoNotShareHistory() {
        val root = temporary.newFolder()
        AiConversationStore(root, json, "server/account").save(snapshot())
        assertNull(AiConversationStore(root, json, "server/another-account").load("session"))
        assertNull(AiConversationStore(root, json, "another-server/account").load("session"))
        assertNull(AiConversationStore(root, json, "server/account").load("another-session"))
    }

    @Test
    fun pendingSendsAreExcludedAndHistoryIsAContiguousBoundedTail() {
        val messages = (0..99).map { AiMessage(id = "m$it", role = "user", content = "$it") } +
            AiMessage(id = "local:1", role = "user", content = "not acknowledged")
        val bounded = boundedAiConversationSnapshot(snapshot().copy(messages = messages, anchorId = "m5"))
        assertEquals((20..99).map { "m$it" }, bounded.messages.map { it.id })
        assertTrue(bounded.atBottom)
        assertEquals("", bounded.anchorId)
        assertEquals(0, bounded.anchorOffset)
        val byCharacters = boundedAiConversationSnapshot(snapshot().copy(messages = (0..4).map {
            AiMessage(id = "m$it", role = "assistant", content = "x".repeat(70_000))
        }))
        assertEquals(listOf("m3", "m4"), byCharacters.messages.map { it.id })
    }

    @Test
    fun corruptOversizedAndUnsupportedSnapshotsFallBackToLiveLoading() {
        val root = temporary.newFolder()
        val store = AiConversationStore(root, json, "scope")
        store.save(snapshot())
        val file = root.walkTopDown().single { it.extension == "json" }
        file.writeText("{partial")
        assertNull(store.load("session"))
        file.writeText("x".repeat(512 * 1024 + 1))
        assertNull(store.load("session"))
        file.writeText(json.encodeToString(AiConversationSnapshot.serializer(), snapshot().copy(version = 99)))
        assertNull(store.load("session"))
        file.writeText(json.encodeToString(AiConversationSnapshot.serializer(), snapshot("wrong-session")))
        assertNull(store.load("session"))
    }

    @Test
    fun diskLimitHandlesEscapedUnicodeWithoutTruncatingMessages() {
        val root = temporary.newFolder()
        val store = AiConversationStore(root, json, "scope")
        val text = "\u0001".repeat(40_000)
        store.save(snapshot().copy(messages = (0..3).map { AiMessage(id = "m$it", role = "assistant", content = text) }))
        val loaded = store.load("session")!!
        assertTrue(loaded.messages.isNotEmpty())
        assertTrue(loaded.messages.all { it.content == text })
        assertTrue(root.walkTopDown().single { it.extension == "json" }.length() <= 512 * 1024)
        assertFalse(root.walkTopDown().any { it.extension == "tmp" })
    }

    @Test
    fun pruningAndForgettingBoundDiskUsage() {
        val root = temporary.newFolder()
        val store = AiConversationStore(root, json, "scope")
        repeat(12) { store.save(snapshot("session$it")) }
        assertEquals(8, root.walkTopDown().count { it.extension == "json" })
        assertEquals(snapshot("session11"), store.load("session11"))
        store.remove("session11")
        assertNull(store.load("session11"))
    }
}
