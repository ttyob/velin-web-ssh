package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.AiTaskSummary
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord

/** Discovery never selects a different conversation on behalf of the reader. */
internal fun discoveredAiSessions(
    sessions: List<SessionRecord>,
    hosts: List<Host>,
    tasks: List<AiTaskSummary>,
    probes: Map<String, AiInfo>,
    preferences: List<AiBinding>,
    currentId: String = "",
): List<AiBinding> {
    val saved = preferences.associateBy { it.sessionId }
    val taskById = tasks.associateBy { it.sessionID }
    val hostById = hosts.associateBy { it.id }
    val active = sessions.filter { it.isActive }.associateBy { it.id }
    val usableIds = usableAiSessionIds(sessions, tasks, probes)
    val ids = active.keys.filter { id ->
        probes[id]?.cli?.isNotBlank() == true || taskById[id]?.cli?.isNotBlank() == true || id in saved || id == currentId
    }.toSet() + preferences.filter { it.favorite || it.pinned || it.sessionId == currentId }.map { it.sessionId }
    return ids.map { id ->
        val previous = saved[id] ?: AiBinding(sessionId = id, favorite = false)
        val session = active[id]
        val task = taskById[id]
        val info = probes[id]
        val hostId = session?.hostId ?: task?.hostID ?: previous.hostId
        previous.copy(
            hostId = hostId,
            hostName = hostById[hostId]?.let { it.name.ifBlank { it.address } }
                ?.takeIf { it.isNotBlank() } ?: task?.hostName?.takeIf { it.isNotBlank() } ?: previous.hostName,
            title = session?.name?.takeIf { it.isNotBlank() }
                ?: task?.name?.takeIf { it.isNotBlank() } ?: previous.title.ifBlank { "AI 会话" },
            cli = info?.cli?.takeIf { it.isNotBlank() } ?: task?.cli?.takeIf { it.isNotBlank() } ?: previous.cli,
            label = info?.label?.takeIf { it.isNotBlank() } ?: task?.label?.takeIf { it.isNotBlank() } ?: previous.label,
            directory = info?.directory?.takeIf { it.isNotBlank() }
                ?: task?.directory?.takeIf { it.isNotBlank() } ?: previous.directory,
        )
    }.sortedWith(compareByDescending<AiBinding> { it.sessionId in usableIds }
        .thenByDescending { it.pinned }
        .thenByDescending { it.favorite }
        .thenBy { when (taskById[it.sessionId]?.state) { "awaiting_input" -> 0; "running", "pending" -> 1; else -> 2 } }
        .thenByDescending { it.lastUsedAt }
        .thenByDescending { active[it.sessionId]?.updatedAt.orEmpty() }
        .thenBy { it.sessionId })
}

/** A fresh process probe takes precedence over a task center's older state. */
internal fun usableAiSessionIds(
    sessions: List<SessionRecord>,
    tasks: List<AiTaskSummary>,
    probes: Map<String, AiInfo>,
): Set<String> {
    val taskById = tasks.associateBy { it.sessionID }
    return sessions.filter { session ->
        if (session.status != "attached") return@filter false
        val info = probes[session.id]
        if (info != null) info.cli.isNotBlank()
        else taskById[session.id]?.let {
            it.cli.isNotBlank() && it.state in setOf("running", "pending", "awaiting_input", "idle")
        } == true
    }.mapTo(HashSet()) { it.id }
}

internal fun recentAiSessionCandidates(preferences: List<AiBinding>, sessions: List<SessionRecord>): List<String> {
    val attached = sessions.filter { it.status == "attached" }.mapTo(HashSet()) { it.id }
    return preferences.filter { it.lastUsedAt > 0 && it.sessionId in attached }
        .sortedByDescending { it.lastUsedAt }.map { it.sessionId }.distinct()
}

internal fun restorableAiSessionId(
    preferences: List<AiBinding>,
    sessions: List<SessionRecord>,
    tasks: List<AiTaskSummary>,
    probes: Map<String, AiInfo>,
): String? {
    val usable = usableAiSessionIds(sessions, tasks, probes)
    return recentAiSessionCandidates(preferences, sessions).firstOrNull { it in usable }
}

internal fun aiSessionStateLabel(state: String, active: Boolean): String = when {
    !active -> "会话已结束"
    state == "awaiting_input" -> "待确认"
    state == "running" || state == "pending" -> "执行中"
    state == "idle" -> "空闲"
    state == "unavailable" || state == "error" -> "暂不可用"
    else -> "可进入"
}
