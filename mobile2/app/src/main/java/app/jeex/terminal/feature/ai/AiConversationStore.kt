package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiMessage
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
)

internal fun boundedAiConversationSnapshot(snapshot: AiConversationSnapshot): AiConversationSnapshot {
    val confirmed = snapshot.messages.filter { it.id.isNotBlank() && !it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }
    var characters = 0
    val tail = confirmed.asReversed().take(80).takeWhile { message ->
        characters += message.content.length
        characters <= 160_000
    }.asReversed()
    val anchorPresent = tail.any { it.id == snapshot.anchorId }
    return snapshot.copy(messages = tail, anchorId = snapshot.anchorId.takeIf { anchorPresent }.orEmpty(),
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
        while (bytes.size > MAX_BYTES && bounded.messages.isNotEmpty()) {
            bounded = boundedAiConversationSnapshot(bounded.copy(messages = bounded.messages.drop(1)))
            bytes = json.encodeToString(AiConversationSnapshot.serializer(), bounded).toByteArray(Charsets.UTF_8)
        }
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
