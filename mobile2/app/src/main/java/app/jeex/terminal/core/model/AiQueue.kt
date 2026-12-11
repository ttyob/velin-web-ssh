package app.jeex.terminal.core.model

import kotlinx.serialization.Serializable

@Serializable
data class AiQueueAttachment(val remotePath: String, val label: String, val isImage: Boolean)

@Serializable
data class AiQueueTask(
    val id: String,
    val text: String,
    val attachments: List<AiQueueAttachment> = emptyList(),
    val createdAt: Long = 0L,
    val updatedAt: Long = 0L,
    val cli: String = "",
    val directory: String = "",
    val record: String = "",
    val status: String = "queued",
    val error: String = "",
    val migrated: Boolean = false,
) {
    val pending: Boolean get() = status in setOf("queued", "dispatching", "failed", "unknown", "submitting")
    fun toPayload(): String {
        val fileLines = attachments.joinToString("\n") { item ->
            if (item.remotePath.any { it.isWhitespace() || it == '"' || it == '\\' })
                "\"${item.remotePath.replace("\\", "\\\\").replace("\"", "\\\"")}\""
            else item.remotePath
        }
        return listOf(text.trim(), fileLines).filter { it.isNotBlank() }.joinToString("\n")
    }
    fun previewLabel(): String {
        val singleLine = text.trim().replace(Regex("\\s+"), " ")
        if (singleLine.isNotEmpty()) return singleLine
        val first = attachments.firstOrNull()?.label?.trim().orEmpty()
        return when {
            attachments.size > 1 && first.isNotEmpty() -> "$first 等 ${attachments.size} 个附件"
            first.isNotEmpty() -> first
            attachments.isNotEmpty() -> "${attachments.size} 个附件"
            else -> "空任务"
        }
    }
}

@Serializable
data class AiRemoteQueue(
    val sessionID: String = "",
    val revision: Long = 0L,
    val paused: Boolean = false,
    val message: String = "",
    val tasks: List<AiQueueTask> = emptyList(),
)

/**
 * Strict servers reject unknown JSON fields, so local-only flags such as
 * [AiQueueTask.migrated] must never be sent over the wire.
 */
@Serializable
data class AiQueueWireTask(
    val id: String,
    val text: String,
    val attachments: List<AiQueueAttachment> = emptyList(),
    val cli: String = "",
    val directory: String = "",
    val record: String = "",
    val status: String = "queued",
    val error: String = "",
    val createdAt: Long = 0L,
    val updatedAt: Long = 0L,
)

fun AiQueueTask.toWire(): AiQueueWireTask = AiQueueWireTask(
    id = id,
    text = text,
    attachments = attachments,
    cli = cli,
    directory = directory,
    record = record,
    status = status,
    error = error,
    createdAt = createdAt,
    updatedAt = updatedAt,
)

@Serializable
data class AiQueueSubmit(val task: AiQueueWireTask, val paused: Boolean = false)
/**
 * Each queue endpoint decodes into a different strict struct, so the payloads
 * are split instead of sharing one superset object.
 */
@Serializable
data class AiQueueControl(val action: String, val revision: Long)

@Serializable
data class AiQueueEdit(val action: String, val text: String, val revision: Long)

@Serializable
data class AiQueueDelete(val revision: Long)
