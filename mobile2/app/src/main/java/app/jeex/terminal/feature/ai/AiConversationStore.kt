package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiActivity
import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiSessionUsage
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import java.io.File
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.security.MessageDigest

/** A display-only snapshot. Generation identifies the source, but never persist
 * input permission, signature or after: a bounded tail cannot acknowledge the full transcript. */
@Serializable
internal data class AiConversationSnapshot(
    val version: Int = 1,
    val sessionId: String,
    val cli: String = "",
    val label: String = "",
    val directory: String = "",
    val generation: String = "",
    val messages: List<AiMessage> = emptyList(),
    val anchorId: String = "",
    val anchorOffset: Int = 0,
    val atBottom: Boolean = true,
    val activities: List<AiActivity> = emptyList(),
    val turnState: String = "",
    val usage: AiSessionUsage? = null,
)

private const val MAX_SNAPSHOT_CHARACTERS = 160_000
private const val MAX_SNAPSHOT_ACTIVITIES = 160
private const val MAX_LIVE_ACTIVITIES = 20
private const val MAX_ACTIVITY_CHARACTERS = 4_096

internal fun boundedAiConversationSnapshot(snapshot: AiConversationSnapshot): AiConversationSnapshot {
    val confirmed = snapshot.messages.filter { it.id.isNotBlank() && !it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }
    var characters = 0
    val tail = confirmed.asReversed().take(80).takeWhile { message ->
        if (message.content.length > MAX_SNAPSHOT_CHARACTERS - characters) false else {
            characters += message.content.length
            true
        }
    }.asReversed()
    val messageIds = tail.mapTo(hashSetOf()) { it.id }
    var liveCount = 0
    val activities = ArrayList<AiActivity>()
    for (activity in snapshot.activities.asReversed()) {
        if (activities.size >= MAX_SNAPSHOT_ACTIVITIES) break
        val live = activity.messageIDs.isEmpty()
        val references = activity.messageIDs.filter { it in messageIds }.distinct()
        // An activity whose messages were evicted must not become a live activity.
        if ((!live && references.isEmpty()) || (live && liveCount >= MAX_LIVE_ACTIVITIES)) continue
        val metadataCharacters = activity.id.length.toLong() + activity.turnID.length +
            activity.kind.length + activity.timestamp.length + references.sumOf { it.length.toLong() }
        val budget = minOf(MAX_ACTIVITY_CHARACTERS, MAX_SNAPSHOT_CHARACTERS - characters)
        if (metadataCharacters > budget) continue
        val text = activity.text.take(budget - metadataCharacters.toInt())
        if (text.isEmpty() && activity.text.isNotEmpty()) continue
        activities.add(activity.copy(text = text, messageIDs = references))
        characters += metadataCharacters.toInt() + text.length
        if (live) liveCount++
    }
    val anchorPresent = tail.any { it.id == snapshot.anchorId }
    return snapshot.copy(messages = tail, activities = activities.asReversed(),
        turnState = snapshot.turnState.take(64), usage = snapshot.usage?.let { it.copy(currency = it.currency.take(16)) },
        anchorId = snapshot.anchorId.takeIf { anchorPresent }.orEmpty(),
        anchorOffset = if (anchorPresent) snapshot.anchorOffset.coerceAtLeast(0) else 0,
        atBottom = snapshot.atBottom || !anchorPresent)
}

/** All calls run on IO. Android's private cache directory is excluded from backups.
 * Corruption/eviction is harmless: the live stream remains authoritative. */
internal class AiConversationStore(root: File, private val json: Json, scope: String) {
    private val directory = File(root, "ai-conversations/" + digest(scope))

    @Synchronized
    fun load(sessionId: String): AiConversationSnapshot? = runCatching {
        val file = file(sessionId)
        if (!file.isFile || file.length() > MAX_BYTES) return null
        val snapshot = json.decodeFromString<AiConversationSnapshot>(file.readText())
        snapshot.takeIf { it.version == 1 && it.sessionId == sessionId }
            ?.let(::boundedAiConversationSnapshot)
    }.getOrNull()

    @Synchronized
    fun save(snapshot: AiConversationSnapshot) {
        if (snapshot.sessionId.isBlank()) return
        var bounded = boundedAiConversationSnapshot(snapshot)
        var bytes = json.encodeToString(AiConversationSnapshot.serializer(), bounded).toByteArray(Charsets.UTF_8)
        while (bytes.size > MAX_BYTES && (bounded.activities.isNotEmpty() || bounded.messages.isNotEmpty())) {
            // Prefer keeping the transcript when escaped activity text exceeds the byte budget.
            bounded = boundedAiConversationSnapshot(if (bounded.activities.isNotEmpty()) {
                bounded.copy(activities = bounded.activities.drop(1))
            } else {
                bounded.copy(messages = bounded.messages.drop(1))
            })
            bytes = json.encodeToString(AiConversationSnapshot.serializer(), bounded).toByteArray(Charsets.UTF_8)
        }
        // Other metadata can also be arbitrarily large; never write a file load() would reject.
        if (bytes.size > MAX_BYTES) return
        directory.mkdirs()
        val target = file(snapshot.sessionId)
        val temporary = File(directory, target.name + ".tmp")
        try {
            temporary.writeBytes(bytes)
            Files.move(temporary.toPath(), target.toPath(), StandardCopyOption.REPLACE_EXISTING)
        } finally {
            temporary.delete()
        }
        directory.listFiles { entry -> entry.extension == "json" }
            ?.sortedByDescending { it.lastModified() }
            ?.filter { it != target }?.drop(7)?.forEach { it.delete() }
    }

    @Synchronized
    fun remove(sessionId: String) { file(sessionId).delete() }

    private fun file(sessionId: String) = File(directory, digest(sessionId) + ".json")

    companion object {
        private const val MAX_BYTES = 512 * 1024
        private fun digest(value: String): String = MessageDigest.getInstance("SHA-256")
            .digest(value.toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }
    }
}
