package app.jeex.terminal.feature.ai

import android.content.Context
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import java.util.UUID
import java.security.MessageDigest

internal const val MAX_AI_QUEUE_SIZE = 10

// Scope contains a NUL delimiter, which cannot appear in SharedPreferences XML.
// Hash the complete identity before using it as a preference key.
internal fun aiQueueOutboxKey(scope: String, sessionId: String): String {
    val bytes = MessageDigest.getInstance("SHA-256").digest((scope + "\u0000" + sessionId).toByteArray(Charsets.UTF_8))
    return "v2|" + bytes.joinToString("") { "%02x".format(it) }
}


internal typealias QueuedAttachment = app.jeex.terminal.core.model.AiQueueAttachment
internal typealias QueuedAiTask = app.jeex.terminal.core.model.AiQueueTask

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

    @Synchronized
    fun outbox(scope: String, sessionId: String): List<QueuedAiTask> = load(aiQueueOutboxKey(scope, sessionId))

    fun putOutbox(scope: String, sessionId: String, task: QueuedAiTask) {
        synchronized(AiTaskQueueStore::class.java) {
            val key = aiQueueOutboxKey(scope, sessionId)
            val current = load(key)
            save(key, current.filterNot { it.id == task.id } + task)
        }
    }

    fun removeOutbox(scope: String, sessionId: String, id: String) {
        synchronized(AiTaskQueueStore::class.java) {
            val key = aiQueueOutboxKey(scope, sessionId)
            save(key, load(key).filterNot { it.id == id })
        }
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
