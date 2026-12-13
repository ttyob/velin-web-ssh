package app.jeex.terminal.feature.ai

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import app.jeex.terminal.core.model.AiTaskSummary

/**
 * One AI session as the server task center reports it. Kept separate from the
 * notification service so the wire format can be unit tested without Android.
 */
internal data class MonitorTask(
    val id: String,
    val name: String = "",
    val hostName: String = "",
    val cli: String = "",
    val label: String = "",
    val directory: String = "",
    val state: String = "",
    val pendingTitle: String = "",
    val lastMessage: String = "",
    val lastSeconds: Long = 0L,
    val detail: String = "",
    val turnSignature: String = "",
)

internal sealed interface AiTaskFrame {
    /** First frame after connecting: the full list of watched sessions. */
    data class Snapshot(val tasks: List<MonitorTask>) : AiTaskFrame

    /** One transition, with the state the server considered previous. */
    data class Update(val task: MonitorTask, val previous: String) : AiTaskFrame
}

internal fun parseAiTaskFrame(json: Json, text: String): AiTaskFrame? {
    val obj = runCatching { json.parseToJsonElement(text).jsonObject }.getOrNull() ?: return null
    return when (obj["type"]?.jsonPrimitive?.contentOrNull) {
        "tasks" -> AiTaskFrame.Snapshot(
            tasks = obj["tasks"]?.jsonArray?.mapNotNull { element ->
                runCatching { monitorTaskFrom(element.jsonObject) }.getOrNull()
            }.orEmpty(),
        )
        "task" -> {
            val task = obj["task"]?.jsonObject?.let { runCatching { monitorTaskFrom(it) }.getOrNull() }
                ?: return null
            AiTaskFrame.Update(
                task = task,
                previous = obj["previous"]?.jsonPrimitive?.contentOrNull.orEmpty(),
            )
        }
        else -> null
    }
}

internal data class AiTaskSnapshotAlert(val task: MonitorTask, val previous: String)

/** Reconstruct transitions hidden by a reconnect snapshot. The first snapshot
 * only reports sessions already waiting; later snapshots compare against the
 * pre-disconnect states so a completion or disconnect is not silently lost. */
internal fun aiTaskSnapshotAlerts(
    previous: Map<String, MonitorTask>,
    next: List<MonitorTask>,
    firstSnapshot: Boolean,
): List<AiTaskSnapshotAlert> = next.mapNotNull { task ->
    val before = previous[task.id]?.state.orEmpty()
    val beforeSignature = previous[task.id]?.turnSignature.orEmpty()
    when {
        task.state == "awaiting_input" -> AiTaskSnapshotAlert(task, before)
        !firstSnapshot && before == "idle" && task.state == "idle" &&
            task.turnSignature.isNotBlank() && task.turnSignature != beforeSignature ->
            AiTaskSnapshotAlert(task, "running")
        !firstSnapshot && before.isNotEmpty() && before != task.state &&
            aiTaskAlert(task.state) != null -> AiTaskSnapshotAlert(task, before)
        else -> null
    }
}

internal fun monitorTaskFrom(obj: JsonObject): MonitorTask? {
    val id = obj["sessionID"]?.jsonPrimitive?.contentOrNull?.takeIf { it.isNotBlank() } ?: return null
    return MonitorTask(
        id = id,
        name = obj["name"]?.jsonPrimitive?.contentOrNull.orEmpty(),
        hostName = obj["hostName"]?.jsonPrimitive?.contentOrNull.orEmpty(),
        cli = obj["cli"]?.jsonPrimitive?.contentOrNull.orEmpty(),
        label = obj["label"]?.jsonPrimitive?.contentOrNull.orEmpty(),
        directory = obj["directory"]?.jsonPrimitive?.contentOrNull.orEmpty(),
        state = obj["state"]?.jsonPrimitive?.contentOrNull.orEmpty(),
        pendingTitle = obj["pendingTitle"]?.jsonPrimitive?.contentOrNull.orEmpty(),
        lastMessage = obj["lastMessage"]?.jsonPrimitive?.contentOrNull.orEmpty(),
        lastSeconds = obj["lastTurnSeconds"]?.jsonPrimitive?.contentOrNull?.toLongOrNull() ?: 0L,
        detail = obj["detail"]?.jsonPrimitive?.contentOrNull.orEmpty(),
        turnSignature = obj["turnSignature"]?.jsonPrimitive?.contentOrNull.orEmpty(),
    )
}

internal fun AiTaskSummary.toMonitorTask(): MonitorTask = MonitorTask(
    id = sessionID,
    name = name,
    hostName = hostName,
    cli = cli,
    label = label,
    directory = directory,
    state = state,
    pendingTitle = pendingTitle,
    lastMessage = lastMessage,
    lastSeconds = lastTurnSeconds,
    detail = detail,
    turnSignature = turnSignature,
)

/** Tracks notification episodes independently of repeated updates and reconnect snapshots. */
internal class AiTaskNotificationState {
    private data class Content(val state: String, val title: String, val body: String)

    private val states = mutableMapOf<String, String>()
    private val muted = mutableMapOf<String, String>()
    private val posted = mutableMapOf<String, Content>()

    fun observe(task: MonitorTask) {
        if (states[task.id] != task.state) {
            muted.remove(task.id)
            posted.remove(task.id)
        }
        states[task.id] = task.state
    }

    fun retainTasks(ids: Set<String>) {
        states.keys.retainAll(ids)
        muted.keys.retainAll(ids)
        posted.keys.retainAll(ids)
    }

    fun mute(id: String, state: String): Boolean {
        // An action from an obsolete notification must not mute a newer state.
        if (states[id] != state) return false
        muted[id] = state
        return true
    }

    fun shouldPost(
        task: MonitorTask,
        appForeground: Boolean,
        visibleSessionId: String?,
        preferences: AiTaskAlertPreferences = AiTaskAlertPreferences(),
    ): Boolean =
        shouldNotifyAiTask(appForeground, visibleSessionId, muted[task.id], task, preferences) &&
            posted[task.id] != content(task)

    fun markPosted(task: MonitorTask) {
        posted[task.id] = content(task)
    }

    private fun content(task: MonitorTask) = Content(task.state, aiTaskAlertTitle(task), aiTaskAlertBody(task))
}

internal enum class AiTaskAlert { AWAITING, FINISHED, EXITED }

internal data class AiTaskAlertPreferences(
    val awaiting: Boolean = true,
    val finished: Boolean = true,
    val interrupted: Boolean = true,
) {
    fun allows(alert: AiTaskAlert): Boolean = when (alert) {
        AiTaskAlert.AWAITING -> awaiting
        AiTaskAlert.FINISHED -> finished
        AiTaskAlert.EXITED -> interrupted
    }
}

internal fun aiTaskAlert(state: String): AiTaskAlert? = when (state) {
    "awaiting_input" -> AiTaskAlert.AWAITING
    "idle" -> AiTaskAlert.FINISHED
    "unavailable" -> AiTaskAlert.EXITED
    else -> null
}

/**
 * Alerts are suppressed while the user is looking at exactly this
 * conversation, and for a state the user muted from the notification. A
 * background task finishing while another tab or app is in front still alerts.
 */
internal fun shouldNotifyAiTask(
    appForeground: Boolean,
    visibleSessionId: String?,
    mutedState: String?,
    task: MonitorTask,
    preferences: AiTaskAlertPreferences = AiTaskAlertPreferences(),
): Boolean {
    val alert = aiTaskAlert(task.state) ?: return false
    if (!preferences.allows(alert)) return false
    if (mutedState == task.state) return false
    return !(appForeground && visibleSessionId == task.id)
}

internal fun aiTaskAlertTitle(task: MonitorTask): String {
    val label = task.label.ifBlank { task.cli.uppercase().ifBlank { "AI" } }
    return when (task.state) {
        "awaiting_input" -> "$label · 等待确认"
        "idle" -> "$label · 任务完成"
        "unavailable" -> "$label · 会话结束"
        else -> label
    }
}

internal fun aiTaskAlertBody(task: MonitorTask): String {
    val where = listOf(task.name, task.hostName).filter { it.isNotBlank() }.joinToString(" · ")
    val detail = when (task.state) {
        "awaiting_input" -> task.pendingTitle.ifBlank { "终端正在等待确认" }
        "idle" -> listOf(
            if (task.lastSeconds > 0) "本次执行 " + formatAiTurnDuration(task.lastSeconds) else "",
            task.lastMessage,
        ).filter { it.isNotBlank() }.joinToString("\n")
        "unavailable" -> task.detail.ifBlank { "CLI 已退出或终端断开，任务可能被中断" }
        else -> ""
    }
    return listOf(where, detail).filter { it.isNotBlank() }.joinToString("\n\n")
}

internal fun formatAiTurnDuration(seconds: Long): String {
    if (seconds <= 0) return "0 秒"
    if (seconds < 60) return "${seconds} 秒"
    if (seconds < 3600) return "${seconds / 60} 分 ${seconds % 60} 秒"
    return "${seconds / 3600} 小时 ${(seconds % 3600) / 60} 分"
}

