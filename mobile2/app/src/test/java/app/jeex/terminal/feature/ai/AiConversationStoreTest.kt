package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiActivity
import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiSessionUsage
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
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
    fun displayFieldsSurviveRecreationWithoutPersistingInputAuthority() {
        val root = temporary.newFolder()
        val saved = snapshot().copy(
            activities = listOf(
                AiActivity(id = "tool", turnID = "turn", text = "Read source", kind = "tool",
                    timestamp = "2026-01-01", messageIDs = listOf("answer")),
                AiActivity(id = "live", turnID = "turn", text = "Working", kind = "thinking"),
            ),
            turnState = "awaiting_input",
            usage = AiSessionUsage(inputTokens = 100, cachedTokens = 20, cacheWriteTokens = 5,
                outputTokens = 40, reasoningTokens = 10, totalTokens = 140, cost = 0.25,
                currency = "USD", costKnown = true, estimated = true),
        )
        AiConversationStore(root, json, "scope").save(saved)
        assertEquals(saved, AiConversationStore(root, json, "scope").load("session"))
        val encoded = root.walkTopDown().single { it.extension == "json" }.readText()
        val keys = json.parseToJsonElement(encoded).jsonObject.keys
        assertTrue(keys.containsAll(listOf("activities", "turnState", "usage")))
        assertTrue(keys.intersect(setOf("inputEnabled", "awaitingInput", "pending", "confirmation",
            "terminalInteraction", "requestID", "fingerprint", "signature", "activitySignature",
            "after", "historyCursor", "windowStart", "catchingUp")).isEmpty())
    }

    @Test
    fun legacyVersionOneSnapshotsDefaultDisplayFieldsAndIgnoreRealtimeFields() {
        val root = temporary.newFolder()
        val store = AiConversationStore(root, json, "scope")
        store.save(snapshot())
        val file = root.walkTopDown().single { it.extension == "json" }
        file.writeText("""{"version":1,"sessionId":"session","messages":[{"id":"old"}],
            "inputEnabled":true,"signature":"must-not-persist","after":42,"historyCursor":"cursor"}""")
        val loaded = store.load("session")!!
        assertEquals(1, loaded.version)
        assertEquals(emptyList<AiActivity>(), loaded.activities)
        assertEquals("", loaded.turnState)
        assertNull(loaded.usage)
        store.save(loaded)
        val keys = json.parseToJsonElement(file.readText()).jsonObject.keys
        assertFalse(keys.contains("inputEnabled"))
        assertFalse(keys.contains("signature"))
        assertFalse(keys.contains("after"))
        assertFalse(keys.contains("historyCursor"))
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
    fun activitiesOnlyReferenceRetainedMessagesAndEvictedReferencesDoNotBecomeLive() {
        val bounded = boundedAiConversationSnapshot(snapshot().copy(
            messages = (0..99).map { AiMessage(id = "m$it", role = if (it == 99) "assistant" else "user") } +
                AiMessage(id = "local:pending", role = "user"),
            activities = listOf(
                AiActivity(id = "expired", messageIDs = listOf("m0", "missing", "local:pending")),
                AiActivity(id = "mixed", messageIDs = listOf("m0", "m20", "m99", "m99", "local:pending")),
                AiActivity(id = "live", text = "Working"),
            ),
        ))
        assertEquals(listOf("mixed", "live"), bounded.activities.map { it.id })
        assertEquals(listOf("m20", "m99"), bounded.activities.first().messageIDs)
        assertTrue(bounded.activities.last().messageIDs.isEmpty())
        assertEquals(bounded, boundedAiConversationSnapshot(bounded))
    }

    @Test
    fun activitiesForTheLatestAnswerAndLiveTurnSurviveWithoutACountBound() {
        val bounded = boundedAiConversationSnapshot(snapshot().copy(
            activities = (0..199).map {
                AiActivity(id = "bound$it", turnID = "answer-turn", messageIDs = listOf("answer"))
            } + (0..39).map { AiActivity(id = "live$it") },
        ))
        assertEquals(240, bounded.activities.size)
        assertEquals((0..199).map { "bound$it" } + (0..39).map { "live$it" }, bounded.activities.map { it.id })
        assertEquals(40, bounded.activities.count { it.messageIDs.isEmpty() })
    }

    @Test
    fun activityTextSharesTranscriptBudgetAndOversizedLiveTextIsTruncated() {
        val bounded = boundedAiConversationSnapshot(snapshot().copy(
            messages = listOf(AiMessage(id = "answer", content = "x".repeat(159_000))),
            activities = listOf(AiActivity(id = "live", text = "y".repeat(1_000_000))),
        ))
        assertEquals(159_000, bounded.messages.single().content.length)
        assertEquals("y".repeat(996), bounded.activities.single().text)
        assertEquals(160_000, snapshotCharacters(bounded))
        assertEquals(bounded, boundedAiConversationSnapshot(bounded))
        val full = boundedAiConversationSnapshot(bounded.copy(
            messages = listOf(AiMessage(id = "answer", content = "x".repeat(160_000))),
        ))
        assertTrue(full.activities.isEmpty())
    }

    @Test
    fun largeActivityFieldsAreBoundedOnSaveAndLoad() {
        val root = temporary.newFolder()
        val store = AiConversationStore(root, json, "scope")
        val large = snapshot().copy(
            activities = listOf(
                AiActivity(id = "x".repeat(10_000), text = "oversized identity"),
                AiActivity(id = "live", turnID = "turn", kind = "tool", timestamp = "now",
                    text = "z".repeat(100_000)),
            ),
            turnState = "s".repeat(1_000), usage = AiSessionUsage(currency = "c".repeat(1_000)),
        )
        store.save(large)
        val loaded = store.load("session")!!
        assertEquals(listOf("live"), loaded.activities.map { it.id })
        assertEquals(4_096, snapshotCharacters(loaded) - loaded.messages.sumOf { it.content.length })
        assertEquals(64, loaded.turnState.length)
        assertEquals(16, loaded.usage!!.currency.length)
        val file = root.walkTopDown().single { it.extension == "json" }
        file.writeText(json.encodeToString(AiConversationSnapshot.serializer(), large))
        assertEquals(loaded, store.load("session"))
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
    fun escapedActivitiesRespectCharacterAndDiskBoundsWithoutEvictingMessages() {
        val root = temporary.newFolder()
        val store = AiConversationStore(root, json, "scope")
        val saved = snapshot().copy(activities = (0..159).map {
            AiActivity(id = "tool$it", turnID = "turn", kind = "tool", timestamp = "now",
                text = "\u0001".repeat(10_000), messageIDs = listOf("answer"))
        })
        val bounded = boundedAiConversationSnapshot(saved)
        assertTrue(snapshotCharacters(bounded) <= 160_000)
        assertTrue(bounded.activities.all { activity ->
            snapshotCharacters(snapshot().copy(messages = emptyList(), activities = listOf(activity))) <= 4_096
        })
        store.save(saved)
        val loaded = store.load("session")!!
        assertEquals(saved.messages, loaded.messages)
        assertTrue(loaded.activities.isNotEmpty())
        assertTrue(loaded.activities.size < bounded.activities.size)
        assertEquals(bounded.activities.takeLast(loaded.activities.size), loaded.activities)
        assertTrue(snapshotCharacters(loaded) <= 160_000)
        assertTrue(loaded.activities.all { it.messageIDs == listOf("answer") })
        assertTrue(root.walkTopDown().single { it.extension == "json" }.length() <= 512 * 1024)
        assertFalse(root.walkTopDown().any { it.extension == "tmp" })
    }

    @Test
    fun oversizedNonTranscriptMetadataNeverWritesAnUnreadableSnapshot() {
        val root = temporary.newFolder()
        val store = AiConversationStore(root, json, "scope")
        store.save(snapshot().copy(label = "x".repeat(512 * 1024 + 1), messages = emptyList(),
            activities = listOf(AiActivity(id = "live", text = "working"))))
        assertNull(store.load("session"))
        assertFalse(root.walkTopDown().any { it.extension == "json" || it.extension == "tmp" })
    }

    private fun snapshotCharacters(snapshot: AiConversationSnapshot): Int =
        snapshot.messages.sumOf { it.content.length } + snapshot.activities.sumOf { activity ->
            activity.id.length + activity.turnID.length + activity.kind.length + activity.timestamp.length +
                activity.text.length + activity.messageIDs.sumOf { it.length }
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
