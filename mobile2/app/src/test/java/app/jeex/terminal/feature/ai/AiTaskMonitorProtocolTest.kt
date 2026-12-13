package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiTaskListResponse
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AiTaskMonitorProtocolTest {
    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
    }

    @Test
    fun snapshotFrameKeepsValidTasksAndDropsMalformedOnes() {
        val frame = parseAiTaskFrame(
            json,
            """
            {"type":"tasks","tasks":[
              {"sessionID":"s1","name":"后端","hostName":"开发机","cli":"codex","label":"Codex",
               "state":"awaiting_input","pendingTitle":"允许执行 go test 吗","lastTurnSeconds":42,
               "turnSignature":"turn-1"},
              {"name":"缺少 id"},
              {"sessionID":"s2","state":"idle","lastMessage":"完成"}
            ]}
            """.trimIndent(),
        )
        assertTrue(frame is AiTaskFrame.Snapshot)
        val tasks = (frame as AiTaskFrame.Snapshot).tasks
        assertEquals(listOf("s1", "s2"), tasks.map { it.id })
        assertEquals("awaiting_input", tasks[0].state)
        assertEquals("允许执行 go test 吗", tasks[0].pendingTitle)
        assertEquals(42L, tasks[0].lastSeconds)
        assertEquals("Codex", tasks[0].label)
        assertEquals("turn-1", tasks[0].turnSignature)
    }

    @Test
    fun updateFrameCarriesThePreviousState() {
        val frame = parseAiTaskFrame(
            json,
            """{"type":"task","previous":"running","task":{"sessionID":"s1","state":"idle","lastTurnSeconds":7}}""",
        )
        assertTrue(frame is AiTaskFrame.Update)
        frame as AiTaskFrame.Update
        assertEquals("running", frame.previous)
        assertEquals("idle", frame.task.state)
        assertEquals(7L, frame.task.lastSeconds)
    }

    @Test
    fun unknownOrBrokenFramesAreIgnored() {
        assertNull(parseAiTaskFrame(json, "not json"))
        assertNull(parseAiTaskFrame(json, """{"type":"pong"}"""))
        assertNull(parseAiTaskFrame(json, """{"type":"task"}"""))
        assertNull(parseAiTaskFrame(json, """{"type":"task","task":{"state":"idle"}}"""))
    }

    @Test
    fun restSnapshotDecodesAndKeepsCompletionSignature() {
        val response = json.decodeFromString<AiTaskListResponse>(
            """{"tasks":[{"sessionID":"s1","state":"idle","turnSignature":"turn-2","lastTurnSeconds":9}]}""",
        )
        val task = response.tasks.single().toMonitorTask()
        assertEquals("s1", task.id)
        assertEquals("turn-2", task.turnSignature)
        assertEquals(9L, task.lastSeconds)
    }

    @Test
    fun alertsOnlyForAttentionStates() {
        assertEquals(AiTaskAlert.AWAITING, aiTaskAlert("awaiting_input"))
        assertEquals(AiTaskAlert.FINISHED, aiTaskAlert("idle"))
        assertEquals(AiTaskAlert.EXITED, aiTaskAlert("unavailable"))
        assertNull(aiTaskAlert("running"))
        assertNull(aiTaskAlert("pending"))
        assertNull(aiTaskAlert("error"))
    }

    @Test
    fun notificationsSkipOnlyTheConversationOnScreen() {
        val task = MonitorTask(id = "s1", state = "idle")
        // Looking at this conversation: the state is already visible.
        assertFalse(shouldNotifyAiTask(true, "s1", null, task))
        // Same session but the app is in the background.
        assertTrue(shouldNotifyAiTask(false, "s1", null, task))
        // Foreground on another tab or another conversation.
        assertTrue(shouldNotifyAiTask(true, null, null, task))
        assertTrue(shouldNotifyAiTask(true, "s2", null, task))
    }

    @Test
    fun mutedAndRunningStatesNeverAlert() {
        val awaiting = MonitorTask(id = "s1", state = "awaiting_input")
        assertFalse(shouldNotifyAiTask(false, null, "awaiting_input", awaiting))
        // A different muted state does not silence this one.
        assertTrue(shouldNotifyAiTask(false, null, "idle", awaiting))
        val running = MonitorTask(id = "s1", state = "running")
        assertFalse(shouldNotifyAiTask(false, null, null, running))
    }

    @Test
    fun eachAlertCategoryCanBeDisabledIndependently() {
        val awaiting = MonitorTask(id = "s1", state = "awaiting_input")
        val finished = MonitorTask(id = "s1", state = "idle")
        val interrupted = MonitorTask(id = "s1", state = "unavailable")
        val preferences = AiTaskAlertPreferences(awaiting = false, finished = true, interrupted = false)
        assertFalse(shouldNotifyAiTask(false, null, null, awaiting, preferences))
        assertTrue(shouldNotifyAiTask(false, null, null, finished, preferences))
        assertFalse(shouldNotifyAiTask(false, null, null, interrupted, preferences))
    }

    @Test
    fun reconnectSnapshotRecoversCompletionAndInterruptionLostWhileOffline() {
        val previous = mapOf(
            "done" to MonitorTask("done", state = "running"),
            "gone" to MonitorTask("gone", state = "running"),
            "waiting" to MonitorTask("waiting", state = "running"),
        )
        val next = listOf(
            MonitorTask("done", state = "idle", lastMessage = "完成"),
            MonitorTask("gone", state = "unavailable"),
            MonitorTask("waiting", state = "awaiting_input", pendingTitle = "允许部署？"),
        )
        assertEquals(
            listOf("done" to "running", "gone" to "running", "waiting" to "running"),
            aiTaskSnapshotAlerts(previous, next, firstSnapshot = false)
                .map { it.task.id to it.previous },
        )
        // The first snapshot must not replay old completions from before the monitor started.
        assertEquals(
            listOf("waiting"),
            aiTaskSnapshotAlerts(emptyMap(), next, firstSnapshot = true).map { it.task.id },
        )
    }

    @Test
    fun reconnectSnapshotDetectsANewCompletedTurnEvenWhenBothStatesAreIdle() {
        val previous = MonitorTask("s1", state = "idle", turnSignature = "turn-old")
        val completed = previous.copy(
            state = "idle",
            turnSignature = "turn-new",
            lastSeconds = 42,
            lastMessage = "全部完成",
        )
        assertEquals(
            listOf(AiTaskSnapshotAlert(completed, "running")),
            aiTaskSnapshotAlerts(mapOf(previous.id to previous), listOf(completed), firstSnapshot = false),
        )
        assertTrue(
            aiTaskSnapshotAlerts(mapOf(previous.id to previous), listOf(completed), firstSnapshot = true).isEmpty(),
        )
    }

    @Test
    fun alertKindsUseDistinctChannelsAndNotificationTags() {
        assertEquals(AI_TASK_CONFIRM_CHANNEL, aiTaskAlertChannel(AiTaskAlert.AWAITING))
        assertEquals(AI_TASK_COMPLETE_CHANNEL, aiTaskAlertChannel(AiTaskAlert.FINISHED))
        assertEquals(AI_TASK_INTERRUPTED_CHANNEL, aiTaskAlertChannel(AiTaskAlert.EXITED))
        assertEquals(3, AiTaskAlert.entries.map { aiTaskNotificationTag("same-session", it) }.toSet().size)
    }

    @Test
    fun alertTitleFallsBackToTheCliName() {
        assertEquals(
            "Codex · 等待确认",
            aiTaskAlertTitle(MonitorTask("s1", label = "Codex", state = "awaiting_input")),
        )
        assertEquals(
            "CLAUDE · 任务完成",
            aiTaskAlertTitle(MonitorTask("s1", cli = "claude", state = "idle")),
        )
        assertEquals("AI · 会话结束", aiTaskAlertTitle(MonitorTask("s1", state = "unavailable")))
    }

    @Test
    fun alertBodyCarriesContextAndOutcome() {
        val finished = MonitorTask(
            id = "s1",
            name = "后端开发",
            hostName = "开发机",
            state = "idle",
            lastSeconds = 95,
            lastMessage = "全部测试通过",
        )
        val body = aiTaskAlertBody(finished)
        assertEquals("后端开发 · 开发机", body.lineSequence().first())
        assertTrue(body.contains("本次执行 1 分 35 秒"))
        assertTrue(body.contains("全部测试通过"))

        val awaiting = MonitorTask(id = "s1", state = "awaiting_input", pendingTitle = "允许执行 go test 吗")
        assertEquals("允许执行 go test 吗", aiTaskAlertBody(awaiting))
        assertEquals("终端正在等待确认", aiTaskAlertBody(MonitorTask("s1", state = "awaiting_input")))
        assertEquals(
            "CLI 已退出或终端断开，任务可能被中断",
            aiTaskAlertBody(MonitorTask("s1", state = "unavailable")),
        )
    }

    @Test
    fun identicalUpdatesAndReconnectSnapshotsDoNotRepostAnAlert() {
        val state = AiTaskNotificationState()
        val task = MonitorTask("s1", state = "awaiting_input", pendingTitle = "运行测试？")
        state.observe(task)
        assertTrue(state.shouldPost(task, false, null))
        state.markPosted(task)
        repeat(3) {
            state.retainTasks(setOf(task.id))
            state.observe(task)
            assertFalse(state.shouldPost(task, false, null))
        }
        // Changes unrelated to notification content do not trigger an IPC update.
        assertFalse(state.shouldPost(task.copy(directory = "/new/path"), false, null))
        val changed = task.copy(pendingTitle = "允许部署？")
        assertTrue(state.shouldPost(changed, false, null))
        state.markPosted(changed)
        assertFalse(state.shouldPost(changed, false, null))
    }

    @Test
    fun muteAppliesOnlyUntilTheTaskLeavesItsCurrentState() {
        val state = AiTaskNotificationState()
        val waiting = MonitorTask("s1", state = "awaiting_input")
        state.observe(waiting)
        assertTrue(state.mute(waiting.id, waiting.state))
        state.observe(waiting.copy(pendingTitle = "新提示"))
        assertFalse(state.shouldPost(waiting, false, null))
        state.observe(waiting.copy(state = "running"))
        assertFalse(state.mute(waiting.id, waiting.state))
        state.observe(waiting)
        assertTrue(state.shouldPost(waiting, false, null))
    }

    @Test
    fun aNewTurnCanNotifyCompletionAgainWithIdenticalContent() {
        val state = AiTaskNotificationState()
        val done = MonitorTask("s1", state = "idle", lastMessage = "完成")
        state.observe(done)
        state.markPosted(done)
        assertFalse(state.shouldPost(done, false, null))
        state.observe(done.copy(state = "running"))
        assertFalse(state.shouldPost(done.copy(state = "running"), false, null))
        state.observe(done)
        assertTrue(state.shouldPost(done, false, null))
    }

    @Test
    fun taskRemovalClearsMuteAndDeliveryHistoryWithoutAffectingOtherTasks() {
        val state = AiTaskNotificationState()
        val first = MonitorTask("Aa", state = "awaiting_input")
        val second = first.copy(id = "BB")
        assertEquals(first.id.hashCode(), second.id.hashCode())
        state.observe(first)
        state.observe(second)
        state.markPosted(first)
        assertTrue(state.shouldPost(second, false, null))
        state.markPosted(second)
        state.mute(first.id, first.state)
        state.retainTasks(setOf(second.id))
        state.observe(first)
        assertTrue(state.shouldPost(first, false, null))
        assertFalse(state.shouldPost(second, false, null))
    }

    @Test
    fun foregroundSuppressionDoesNotConsumeAnUndeliveredAlert() {
        val state = AiTaskNotificationState()
        val waiting = MonitorTask("s1", state = "awaiting_input")
        state.observe(waiting)
        assertFalse(state.shouldPost(waiting, true, waiting.id))
        assertTrue(state.shouldPost(waiting, false, waiting.id))
        assertTrue(state.shouldPost(waiting, true, "s2"))
    }

    @Test
    fun turnDurationFormatting() {
        assertEquals("0 秒", formatAiTurnDuration(0))
        assertEquals("0 秒", formatAiTurnDuration(-5))
        assertEquals("42 秒", formatAiTurnDuration(42))
        assertEquals("1 分 0 秒", formatAiTurnDuration(60))
        assertEquals("2 分 5 秒", formatAiTurnDuration(125))
        assertEquals("3 小时 20 分", formatAiTurnDuration(3 * 3600 + 20 * 60))
    }
}
