package app.jeex.terminal.feature.ai

import android.content.Context
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import java.util.UUID

internal const val MAX_AI_QUEUE_SIZE = 10

@Serializable
internal data class QueuedAttachment(
    val remotePath: String,
    val label: String,
    val isImage: Boolean,
)

@Serializable
internal data class QueuedAiTask(
    val id: String,
    val text: String,
    val attachments: List<QueuedAttachment> = emptyList(),
    val createdAt: Long = 0L,
) {
    fun toPayload(): String {
        val draftText = text.trim()
        val fileLines = attachments.joinToString("\n") { item ->
            if (item.remotePath.any { it.isWhitespace() }) "\"${item.remotePath}\"" else item.remotePath
        }
        return when {
            draftText.isEmpty() -> fileLines
            fileLines.isEmpty() -> draftText
            else -> "$draftText\n$fileLines"
        }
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

internal object AiTaskQueueOps {
    fun enqueue(
        list: List<QueuedAiTask>,
        text: String,
        attachments: List<QueuedAttachment>,
        now: Long = System.currentTimeMillis(),
        maxSize: Int = MAX_AI_QUEUE_SIZE,
    ): Pair<List<QueuedAiTask>, Boolean> {
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return list to false
        if (list.size >= maxSize) return list to false
        val item = QueuedAiTask(
            id = UUID.randomUUID().toString(),
            text = trimmed,
            attachments = attachments,
            createdAt = now,
        )
        return (list + item) to true
    }

    fun updateText(
        list: List<QueuedAiTask>,
        id: String,
        newText: String,
    ): List<QueuedAiTask> {
        val trimmed = newText.trim()
        return list.mapNotNull { item ->
            if (item.id != id) {
                item
            } else if (trimmed.isEmpty() && item.attachments.isEmpty()) {
                null
            } else {
                item.copy(text = trimmed)
            }
        }
    }

    fun moveToFront(list: List<QueuedAiTask>, id: String): List<QueuedAiTask> {
        val target = list.firstOrNull { it.id == id } ?: return list
        if (list.firstOrNull()?.id == id) return list
        return listOf(target) + list.filterNot { it.id == id }
    }

    fun remove(list: List<QueuedAiTask>, id: String): List<QueuedAiTask> =
        list.filterNot { it.id == id }

    fun popFirst(list: List<QueuedAiTask>): Pair<QueuedAiTask?, List<QueuedAiTask>> {
        val head = list.firstOrNull() ?: return null to list
        return head to list.drop(1)
    }

    fun prepend(list: List<QueuedAiTask>, task: QueuedAiTask): List<QueuedAiTask> {
        if (list.any { it.id == task.id }) return list
        return listOf(task) + list
    }
}

internal class AiTaskQueueStore(
    context: Context,
    private val json: Json,
) {
    private val prefs = context.getSharedPreferences("jeex_terminal", Context.MODE_PRIVATE)

    private fun key(sessionId: String): String = "aiQueue|$sessionId"

    fun load(sessionId: String): List<QueuedAiTask> {
        if (sessionId.isBlank()) return emptyList()
        val raw = prefs.getString(key(sessionId), null).orEmpty()
        if (raw.isBlank()) return emptyList()
        return runCatching {
            json.decodeFromString(ListSerializer(QueuedAiTask.serializer()), raw)
        }.getOrDefault(emptyList())
    }

    fun save(sessionId: String, tasks: List<QueuedAiTask>) {
        if (sessionId.isBlank()) return
        val editor = prefs.edit()
        if (tasks.isEmpty()) {
            editor.remove(key(sessionId))
        } else {
            val encoded = runCatching {
                json.encodeToString(ListSerializer(QueuedAiTask.serializer()), tasks)
            }.getOrNull()
            if (encoded != null) {
                editor.putString(key(sessionId), encoded)
            }
        }
        editor.apply()
    }
}
