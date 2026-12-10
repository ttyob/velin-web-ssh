package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiHistoryPage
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

internal fun AiStream.replacesAll(currentGeneration: String): Boolean =
    generation != currentGeneration ||
        (replace && (replaceScope != "window" || windowStart == null))

/** A window is authoritative only from its byte offset onward. Missing window
 * metadata retains the old full-replacement behavior; changing source always resets. */
internal fun mergeAiTranscript(
    current: List<AiMessage>,
    stream: AiStream,
    currentGeneration: String = "",
): AiTranscriptMerge {
    val reset = stream.replacesAll(currentGeneration)
    val lastKnown = current.lastOrNull { !it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }?.id.orEmpty()
    if (!stream.changed && !reset) return AiTranscriptMerge(current, lastKnown)

    val pending = current.filter { it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }.toMutableList()
    val previous = current.filterNot { it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }.associateBy { it.id }
    val knownIds = if (stream.generation == currentGeneration) previous.keys else emptySet()
    val incoming = stream.messages.filter { it.id.isNotEmpty() }
    val incomingIds = incoming.mapTo(HashSet()) { it.id }
    val transcript = when {
        reset -> mutableListOf()
        stream.replace -> current.filter {
            !it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) && it.sourceOffset != null &&
                it.sourceOffset < stream.windowStart!! && it.id !in incomingIds
        }.toMutableList()
        else -> previous.values.toMutableList()
    }
    val indexById = HashMap<String, Int>(transcript.size)
    transcript.forEachIndexed { index, message -> indexById[message.id] = index }
    for (item in incoming) {
        val index = indexById[item.id]
        val existing = if (stream.generation == currentGeneration) previous[item.id] else null
        val updated = if (existing == null) item else mergeAiMessage(existing, item)
        if (index == null) {
            indexById[item.id] = transcript.size
            transcript += updated
        } else {
            transcript[index] = updated
        }
    }

    // Fold the bubble drawn while the send was in flight into the row the CLI
    // wrote, so the same message never appears twice.
    for (item in incoming) {
        if (item.id in knownIds || !item.role.equals("user", ignoreCase = true)) continue
        val text = normalizeAiText(item.content)
        val index = pending.indexOfFirst { normalizeAiText(it.content) == text }
        if (index >= 0) pending.removeAt(index)
    }

    return AiTranscriptMerge(
        messages = if (pending.isEmpty()) transcript.toList() else transcript + pending,
        lastTranscriptId = transcript.lastOrNull()?.id.orEmpty(),
    )
}

/** Merge against the rows present at completion, never the request-time snapshot.
 * Existing rows win overlaps because live corrections can arrive while HTTP is in flight.
 * The latest authoritative window also prevents a page from reviving deleted live rows. */
internal fun mergeAiHistoryPage(
    current: List<AiMessage>,
    page: AiHistoryPage,
    liveWindowStart: Long? = null,
): List<AiMessage> {
    val currentIds = current.mapTo(HashSet()) { it.id }
    val older = page.messages.filter {
        it.id.isNotEmpty() && !it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) && it.id !in currentIds &&
            (liveWindowStart == null || (it.sourceOffset != null && it.sourceOffset < liveWindowStart))
    }.distinctBy { it.id }
    if (older.isEmpty()) return current
    val confirmed = current.filterNot { it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }
    val pending = current.filter { it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }
    // A refreshed cursor can start in an already loaded region. Missing rows
    // then belong between existing rows, rather than before the earliest one.
    return (older + confirmed).sortedBy { it.sourceOffset ?: Long.MAX_VALUE } + pending
}

internal fun normalizeAiText(value: String): String = value.replace("\r\n", "\n").trim()

internal fun mergeAiMessage(existing: AiMessage, incoming: AiMessage): AiMessage =
    if (existing == incoming) existing else incoming
