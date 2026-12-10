package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.AiTaskSummary
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AiSessionsTest {
    @Test
    fun discoversProbeAndTaskSessionsWithoutLocalPreferences() {
        val result = discoveredAiSessions(
            sessions = listOf(
                SessionRecord(id = "probe", hostId = "host", name = "Probe session"),
                SessionRecord(id = "task", hostId = "host"),
            ),
            hosts = listOf(Host(id = "host", name = "Development")),
            tasks = listOf(
                AiTaskSummary(
                    sessionID = "task", name = "Task session", cli = "codex",
                    label = "Codex", directory = "/workspace/task",
                ),
            ),
            probes = mapOf(
                "probe" to AiInfo(cli = "codex", label = "Probe CLI", directory = "/workspace/probe"),
            ),
            preferences = emptyList(),
        ).associateBy { it.sessionId }

        assertEquals(setOf("probe", "task"), result.keys)
        assertEquals("Probe session", result.getValue("probe").title)
        assertEquals("Probe CLI", result.getValue("probe").label)
        assertEquals("/workspace/probe", result.getValue("probe").directory)
        assertEquals("Task session", result.getValue("task").title)
        assertEquals("Codex", result.getValue("task").label)
        assertEquals("/workspace/task", result.getValue("task").directory)
        result.values.forEach {
            assertEquals("codex", it.cli)
            assertEquals("host", it.hostId)
            assertEquals("Development", it.hostName)
            assertFalse(it.favorite)
            assertFalse(it.pinned)
            assertEquals(0L, it.lastUsedAt)
        }
    }

    @Test
    fun excludesOrdinaryTerminalsAndStaleDiscoveryForEndedOrMissingSessions() {
        val result = discoveredAiSessions(
            sessions = listOf(
                SessionRecord(id = "shell"),
                SessionRecord(id = "blank-cli"),
                SessionRecord(id = "ended", status = "ended"),
            ),
            hosts = emptyList(),
            tasks = listOf(
                AiTaskSummary(sessionID = "shell", state = "running"),
                AiTaskSummary(sessionID = "blank-cli", cli = "  "),
                AiTaskSummary(sessionID = "ended", cli = "codex"),
                AiTaskSummary(sessionID = "missing", cli = "codex"),
            ),
            probes = mapOf(
                "blank-cli" to AiInfo(available = true, sessionDetected = true, cli = "\t"),
                "ended" to AiInfo(cli = "codex"),
                "missing" to AiInfo(cli = "codex"),
            ),
            preferences = emptyList(),
        )

        assertTrue(result.isEmpty())
    }

    @Test
    fun keepsEndedFavoritesAndPinnedSessionsManageableButDropsUnfavoritedHistory() {
        val favorite = AiBinding(
            sessionId = "favorite", hostId = "old-host", hostName = "Old host",
            title = "Saved conversation", cli = "codex", label = "Codex",
            directory = "/old", boundAt = 10L, lastUsedAt = 20L,
        )
        val pinned = AiBinding(sessionId = "pinned", favorite = false, pinned = true)
        val result = discoveredAiSessions(
            sessions = listOf(SessionRecord(id = "favorite", status = "ended")),
            hosts = emptyList(),
            tasks = emptyList(),
            probes = emptyMap(),
            preferences = listOf(favorite, pinned, AiBinding(sessionId = "removed", favorite = false)),
        )

        assertEquals(listOf("pinned", "favorite"), result.map { it.sessionId })
        assertEquals(favorite, result.single { it.sessionId == "favorite" })
        assertEquals("会话已结束", aiSessionStateLabel("running", active = false))
    }

    @Test
    fun unfavoritingAnActiveConversationDoesNotHideItOrLoseItsPreferences() {
        val saved = AiBinding(sessionId = "active", pinned = true, boundAt = 10L, lastUsedAt = 20L)
        val sessions = listOf(SessionRecord(id = "active"))
        val tasks = listOf(AiTaskSummary(sessionID = "active", cli = "codex"))
        val before = discoveredAiSessions(sessions, emptyList(), tasks, emptyMap(), listOf(saved)).single()
        val after = discoveredAiSessions(
            sessions, emptyList(), tasks, emptyMap(),
            listOf(before.copy(favorite = false, pinned = false)),
        ).single()

        assertEquals("active", after.sessionId)
        assertFalse(after.favorite)
        assertFalse(after.pinned)
        assertEquals(10L, after.boundAt)
        assertEquals(20L, after.lastUsedAt)

        // A saved active conversation remains accessible during a transient probe/task gap.
        assertEquals(
            listOf(after),
            discoveredAiSessions(sessions, emptyList(), emptyList(), emptyMap(), listOf(after)),
        )
    }

    @Test
    fun sortsByPinThenFavoriteThenAttentionAndRunningStateThenRecency() {
        val preferences = listOf(
            AiBinding(sessionId = "ordinary-recent", favorite = false, lastUsedAt = 900L),
            AiBinding(sessionId = "running-old", favorite = false, lastUsedAt = 10L),
            AiBinding(sessionId = "pending-recent", favorite = false, lastUsedAt = 20L),
            AiBinding(sessionId = "awaiting", favorite = false),
            AiBinding(sessionId = "favorite-idle", lastUsedAt = 1L),
            AiBinding(sessionId = "favorite-running", lastUsedAt = 0L),
            AiBinding(sessionId = "pinned", favorite = false, pinned = true),
            AiBinding(sessionId = "pinned-favorite", pinned = true),
        )
        val result = discoveredAiSessions(
            sessions = preferences.reversed().map { SessionRecord(id = it.sessionId) },
            hosts = emptyList(),
            tasks = listOf(
                AiTaskSummary(sessionID = "ordinary-recent", state = "idle"),
                AiTaskSummary(sessionID = "running-old", state = "running"),
                AiTaskSummary(sessionID = "pending-recent", state = "pending"),
                AiTaskSummary(sessionID = "awaiting", state = "awaiting_input"),
                AiTaskSummary(sessionID = "favorite-idle", state = "idle"),
                AiTaskSummary(sessionID = "favorite-running", state = "running"),
            ),
            probes = emptyMap(),
            preferences = preferences,
        )

        assertEquals(
            listOf(
                "pinned-favorite", "pinned", "favorite-running", "favorite-idle",
                "awaiting", "pending-recent", "running-old", "ordinary-recent",
            ),
            result.map { it.sessionId },
        )
    }

    @Test
    fun breaksRecencyTiesBySessionUpdateTimeAndThenId() {
        val result = discoveredAiSessions(
            sessions = listOf(
                SessionRecord(id = "z", updatedAt = "2026-06-01T00:00:00Z"),
                SessionRecord(id = "b", updatedAt = "2026-06-02T00:00:00Z"),
                SessionRecord(id = "a", updatedAt = "2026-06-02T00:00:00Z"),
            ),
            hosts = emptyList(),
            tasks = emptyList(),
            probes = emptyMap(),
            preferences = listOf("z", "b", "a").map { AiBinding(sessionId = it, lastUsedAt = 10L) },
        )

        assertEquals(listOf("a", "b", "z"), result.map { it.sessionId })
    }

    @Test
    fun newDiscoveryDoesNotReplaceOrRewriteTheCurrentConversation() {
        val currentId = "reading"
        val preferences = listOf(AiBinding(sessionId = currentId, favorite = false, lastUsedAt = 5L))
        val sessions = listOf(SessionRecord(id = currentId), SessionRecord(id = "new"))
        val before = discoveredAiSessions(
            sessions.take(1), emptyList(), emptyList(), emptyMap(), preferences, currentId,
        )
        val after = discoveredAiSessions(
            sessions, emptyList(),
            listOf(AiTaskSummary(sessionID = "new", cli = "codex", state = "awaiting_input")),
            emptyMap(), preferences, currentId,
        )

        assertEquals(listOf("new", currentId), after.map { it.sessionId })
        assertEquals(before.single(), after.single { it.sessionId == currentId })
        assertEquals(listOf(AiBinding(sessionId = currentId, favorite = false, lastUsedAt = 5L)), preferences)

        val ended = discoveredAiSessions(
            listOf(SessionRecord(id = currentId, status = "ended")),
            emptyList(), emptyList(), emptyMap(), preferences, currentId,
        )
        assertEquals(before, ended)
    }

    @Test
    fun currentActiveSessionIsAccessibleBeforeAnyProbeOrPreferenceExists() {
        val result = discoveredAiSessions(
            sessions = listOf(SessionRecord(id = "current"), SessionRecord(id = "other-shell")),
            hosts = emptyList(), tasks = emptyList(), probes = emptyMap(), preferences = emptyList(),
            currentId = "current",
        )

        assertEquals(listOf("current"), result.map { it.sessionId })
        assertFalse(result.single().favorite)
        assertEquals("AI 会话", result.single().title)
    }

    @Test
    fun refreshesMetadataFromSessionHostAndProbeWhilePreservingSavedFlagsAndRecency() {
        val saved = AiBinding(
            sessionId = "session", hostId = "old", hostName = "Old host", title = "Old title",
            cli = "old-cli", label = "Old label", directory = "/old",
            favorite = false, pinned = true, boundAt = 10L, lastUsedAt = 20L,
        )
        val result = discoveredAiSessions(
            sessions = listOf(SessionRecord(id = "session", hostId = "host", name = "Live title")),
            hosts = listOf(Host(id = "host", address = "192.0.2.1")),
            tasks = listOf(
                AiTaskSummary(
                    sessionID = "session", hostID = "task-host", hostName = "Task host",
                    name = "Task title", cli = "task-cli", label = "Task label", directory = "/task",
                ),
            ),
            probes = mapOf("session" to AiInfo(cli = "probe-cli", label = " ", directory = "/probe")),
            preferences = listOf(saved),
        ).single()

        assertEquals(
            saved.copy(
                hostId = "host", hostName = "192.0.2.1", title = "Live title",
                cli = "probe-cli", label = "Task label", directory = "/probe",
            ),
            result,
        )
    }

    @Test
    fun legacyJsonRecordsBecomeFavoritesAndExplicitOptOutSurvivesRoundTrip() {
        val json = Json { ignoreUnknownKeys = true }
        val serializer = ListSerializer(AiBinding.serializer())
        val preferences = json.decodeFromString(
            serializer,
            """
            [
              {"sessionId":"legacy","hostId":"host","title":"Old conversation",
               "cli":"codex","boundAt":10,"lastUsedAt":20},
              {"sessionId":"unfavorited","favorite":false,"pinned":false},
              {"sessionId":"pinned","favorite":false,"pinned":true}
            ]
            """.trimIndent(),
        )

        assertTrue(preferences[0].favorite)
        assertFalse(preferences[0].pinned)
        assertFalse(preferences[1].favorite)
        assertEquals(preferences, json.decodeFromString(serializer, json.encodeToString(serializer, preferences)))

        val result = discoveredAiSessions(
            sessions = emptyList(), hosts = emptyList(), tasks = emptyList(), probes = emptyMap(),
            preferences = preferences,
        )
        assertEquals(listOf("pinned", "legacy"), result.map { it.sessionId })
        assertEquals(preferences[0], result.single { it.sessionId == "legacy" })
    }

    @Test
    fun usableSessionsComeBeforeEndedPinnedAndUnavailableFavorites() {
        val sessions = listOf(
            SessionRecord(id = "live", status = "attached"),
            SessionRecord(id = "shell", status = "attached"),
            SessionRecord(id = "ended", status = "ended"),
        )
        val preferences = listOf(
            AiBinding(sessionId = "ended", pinned = true, lastUsedAt = 300),
            AiBinding(sessionId = "shell", pinned = true, lastUsedAt = 200),
            AiBinding(sessionId = "live", favorite = false, lastUsedAt = 100),
        )
        val tasks = listOf(AiTaskSummary(sessionID = "shell", cli = "codex", state = "running"))
        val probes = mapOf("live" to AiInfo(cli = "codex"), "shell" to AiInfo())
        val entries = discoveredAiSessions(sessions, emptyList(), tasks, probes, preferences)
        assertEquals("live", entries.first().sessionId)
        assertEquals(setOf("live"), usableAiSessionIds(sessions, tasks, probes))
    }

    @Test
    fun restoresMostRecentlyOpenedUsableHistoryWithoutOpeningUnvisitedFavorites() {
        val sessions = listOf("old", "recent", "shell", "unvisited").map {
            SessionRecord(id = it, status = "attached")
        } + SessionRecord(id = "ended", status = "ended")
        val preferences = listOf(
            AiBinding(sessionId = "ended", lastUsedAt = 500),
            AiBinding(sessionId = "shell", lastUsedAt = 400),
            AiBinding(sessionId = "recent", lastUsedAt = 200),
            AiBinding(sessionId = "old", pinned = true, lastUsedAt = 100),
            AiBinding(sessionId = "unvisited", pinned = true, lastUsedAt = 0),
        )
        val probes = mapOf("old" to AiInfo(cli = "codex"), "recent" to AiInfo(cli = "claude"), "shell" to AiInfo())
        assertEquals(listOf("shell", "recent", "old"), recentAiSessionCandidates(preferences, sessions))
        assertEquals("recent", restorableAiSessionId(preferences, sessions, emptyList(), probes))
        assertEquals(null, restorableAiSessionId(emptyList(), sessions, emptyList(), probes))
        assertEquals(null, restorableAiSessionId(preferences, sessions, emptyList(), mapOf("recent" to AiInfo())))
    }

    @Test
    fun taskDiscoveryDoesNotTreatDisconnectedOrUnavailableSessionsAsUsable() {
        val sessions = listOf(
            SessionRecord(id = "ready", status = "attached"),
            SessionRecord(id = "disconnected", status = "unreachable"),
            SessionRecord(id = "unavailable", status = "attached"),
            SessionRecord(id = "error", status = "attached"),
        )
        val tasks = listOf(
            AiTaskSummary(sessionID = "ready", cli = "codex", state = "idle"),
            AiTaskSummary(sessionID = "disconnected", cli = "codex", state = "running"),
            AiTaskSummary(sessionID = "unavailable", cli = "codex", state = "unavailable"),
            AiTaskSummary(sessionID = "error", cli = "codex", state = "error"),
        )
        assertEquals(setOf("ready"), usableAiSessionIds(sessions, tasks, emptyMap()))
    }

    @Test
    fun labelsActiveStatesAndAlwaysMarksInactiveSessionsAsEnded() {
        val labels = mapOf(
            "awaiting_input" to "待确认",
            "running" to "执行中",
            "pending" to "执行中",
            "idle" to "空闲",
            "unavailable" to "暂不可用",
            "error" to "暂不可用",
            "" to "可进入",
            "unknown-future-state" to "可进入",
        )

        labels.forEach { (state, expected) ->
            assertEquals("Active state: $state", expected, aiSessionStateLabel(state, active = true))
            assertEquals("Ended state: $state", "会话已结束", aiSessionStateLabel(state, active = false))
        }
    }
}
