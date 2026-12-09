package app.jeex.terminal.feature.ai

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
               "state":"awaiting_input","pendingTitle":"允许执行 go test 吗","lastTurnSeconds":42},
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
    fun turnDurationFormatting() {
        assertEquals("0 秒", formatAiTurnDuration(0))
        assertEquals("0 秒", formatAiTurnDuration(-5))
        assertEquals("42 秒", formatAiTurnDuration(42))
        assertEquals("1 分 0 秒", formatAiTurnDuration(60))
        assertEquals("2 分 5 秒", formatAiTurnDuration(125))
        assertEquals("3 小时 20 分", formatAiTurnDuration(3 * 3600 + 20 * 60))
    }
}
