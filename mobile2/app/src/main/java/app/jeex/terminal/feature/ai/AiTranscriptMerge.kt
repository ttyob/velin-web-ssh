package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.AiStream

internal const val LOCAL_AI_MESSAGE_PREFIX = "local:"

// The first prompt creates the transcript, so reading it is not a prerequisite
// for sending input to a detected CLI.
internal fun aiConversationInputEnabled(info: AiInfo?, waiting: Boolean): Boolean =
    info?.inputAvailable == true && info.cli in setOf("codex", "claude", "agy") && !waiting

internal fun effectiveAiTurnState(turnState: String, pendingSend: Boolean, waiting: Boolean, hasMessages: Boolean): String = when {
    waiting || turnState == "awaiting_input" -> "awaiting_input"
    turnState == "running" || pendingSend -> "running"
    hasMessages -> "idle"
    else -> ""
}

internal data class AiTranscriptMerge(
    val messages: List<AiMessage> = emptyList(),
    val lastTranscriptId: String = "",
)

/// Merges the stream into the rows already on screen. An append response starts
/// at the acknowledged cursor, so history before it must be kept; a replacement
/// response is authoritative because the CLI can reclassify earlier rows.
internal fun mergeAiTranscript(current: List<AiMessage>, stream: AiStream): AiTranscriptMerge {
    val lastKnown = current.lastOrNull { !it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }?.id.orEmpty()
    if (!stream.changed) return AiTranscriptMerge(current, lastKnown)

    val pending = current
        .filter { it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }
        .toMutableList()
    val transcript = current
        .filterNot { it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }
        .toMutableList()
    val knownIds = transcript.mapTo(HashSet()) { it.id }
    val indexById = HashMap<String, Int>(transcript.size)
    transcript.forEachIndexed { index, message -> indexById[message.id] = index }

    val incoming = stream.messages.filter { it.id.isNotEmpty() }
    if (stream.replace) {
        val previous = transcript.associateBy { it.id }
        transcript.clear()
        indexById.clear()
        for (item in incoming) {
            if (indexById.containsKey(item.id)) continue
            val existing = previous[item.id]
            indexById[item.id] = transcript.size
            transcript += if (existing == null) item else mergeAiMessage(existing, item)
        }
    } else {
        for (item in incoming) {
            val index = indexById[item.id]
            if (index == null) {
                indexById[item.id] = transcript.size
                transcript += item
            } else {
                transcript[index] = mergeAiMessage(transcript[index], item)
            }
        }
    }

    // Fold the bubble drawn while the send was in flight into the row the CLI
    // wrote, so the same message never appears twice.
    for (item in incoming) {
        if (knownIds.contains(item.id)) continue
        if (!item.role.equals("user", ignoreCase = true)) continue
        val text = normalizeAiText(item.content)
        val index = pending.indexOfFirst { normalizeAiText(it.content) == text }
        if (index >= 0) pending.removeAt(index)
    }

    return AiTranscriptMerge(
        messages = if (pending.isEmpty()) transcript.toList() else transcript + pending,
        lastTranscriptId = transcript.lastOrNull()?.id.orEmpty(),
    )
}

internal fun normalizeAiText(value: String): String = value.replace("\r\n", "\n").trim()

internal fun mergeAiMessage(existing: AiMessage, incoming: AiMessage): AiMessage =
    if (existing.content == incoming.content &&
        existing.timestamp == incoming.timestamp &&
        existing.model == incoming.model &&
        existing.tokens == incoming.tokens
    ) {
        existing
    } else {
        incoming
    }
