package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiRemoteQueue
import app.jeex.terminal.core.net.ApiException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.util.UUID

internal interface AiQueueGateway {
    suspend fun load(): AiRemoteQueue
    suspend fun submit(task: QueuedAiTask): AiRemoteQueue
    suspend fun control(action: String, revision: Long): AiRemoteQueue
    suspend fun edit(id: String, action: String, text: String, revision: Long): AiRemoteQueue
    suspend fun delete(id: String, revision: Long): AiRemoteQueue
}
internal interface AiQueueOutbox {
    fun load(): List<QueuedAiTask>
    fun put(task: QueuedAiTask)
    fun remove(id: String)
    fun legacy(): List<QueuedAiTask>
    fun removeLegacy(id: String)
}
internal data class AiServerQueueState(
    val remote: AiRemoteQueue? = null,
    val local: List<QueuedAiTask> = emptyList(),
    val busy: Boolean = false,
    val error: String? = null,
) {
    val tasks: List<QueuedAiTask> get() {
        val known = remote?.tasks.orEmpty().mapTo(HashSet()) { it.id }
        return remote?.tasks.orEmpty().filter { it.pending } + local.filterNot { it.id in known }.map { it.copy(status = if(it.status == "rejected") "failed_local" else "submitting") }
    }
    val paused: Boolean get() = remote?.paused ?: true
    val message: String get() = error ?: if (local.any { it.status == "rejected" }) "有任务未能提交，请查看原因并修改或删除" else if (local.isNotEmpty()) "任务尚未提交到服务端，恢复连接后会重试" else remote?.message.orEmpty()
}

/** Only persists/submits/synchronizes. It never writes to the terminal. */
internal class AiServerQueueController(
    private val gateway: AiQueueGateway,
    private val outbox: AiQueueOutbox,
    private val scope: CoroutineScope,
) {
    private val mutex = Mutex()
    private val mutable = MutableStateFlow(AiServerQueueState(local = outbox.load() + outbox.legacy()))
    val state = mutable.asStateFlow()

    fun enqueue(text: String, attachments: List<QueuedAttachment>, cli: String, directory: String, record: String): Boolean {
        if ((text.isBlank() && attachments.isEmpty()) || cli !in setOf("codex", "claude", "agy") || !directory.startsWith('/') || state.value.tasks.size >= MAX_AI_QUEUE_SIZE) return false
        val task = QueuedAiTask(UUID.randomUUID().toString(), text.trim(), attachments, createdAt = System.currentTimeMillis(), cli = cli, directory = directory, record = record)
        outbox.put(task)
        localChanged()
        scope.launch { sync(cli, directory, record) }
        return true
    }
    private fun localChanged() { mutable.value = state.value.copy(local = (outbox.load() + outbox.legacy()).distinctBy { it.id }) }
    private fun failure(error: Exception) {
        if (error is CancellationException) throw error
        val message = if (error is ApiException && error.status == 404) "当前服务端不支持异步队列，请先升级服务端；任务仍保存在本机" else error.message ?: "队列同步失败，任务仍保存在本机"
        localChanged()
        mutable.value = state.value.copy(error = message)
    }
    suspend fun sync(cli: String, directory: String, record: String) = mutex.withLock {
        mutable.value = state.value.copy(busy = true)
        try {
            mutable.value = state.value.copy(remote = gateway.load())
            // Legacy queues were drafts. Persist their resolved destination once
            // and import paused, keeping UUIDs stable across lost responses.
            if (cli in setOf("codex", "claude", "agy") && directory.startsWith('/')) {
                for (legacy in outbox.legacy()) {
                    if (state.value.remote?.tasks.orEmpty().none { it.id == legacy.id } && outbox.load().none { it.id == legacy.id }) {
                        outbox.put(legacy.copy(cli = cli, directory = directory, record = record, migrated = true))
                    }
                    outbox.removeLegacy(legacy.id)
                }
            }
            for (task in outbox.load()) {
                if (task.status == "rejected") continue
                val result = try { gateway.submit(task) } catch (error: ApiException) {
                    if (error.status == 400) outbox.put(task.copy(status = "rejected", error = error.message))
                    throw error
                }
                outbox.remove(task.id)
                mutable.value = state.value.copy(remote = result)
            }
            localChanged()
            mutable.value = state.value.copy(error = outbox.load().firstOrNull { it.status == "rejected" }?.error)
        } catch (error: Exception) { failure(error) }
        finally { mutable.value = state.value.copy(busy = false) }
    }
    fun control(action: String) = mutate { current ->
        if (action == "clear" && outbox.load().isNotEmpty()) error("还有任务提交结果未确认，请联网同步后再清空")
        gateway.control(action, current.revision)
    }
    fun edit(task: QueuedAiTask, action: String, text: String = task.text) {
        val rejected = outbox.load().firstOrNull { it.id == task.id && it.status == "rejected" }
        if (rejected != null && action == "edit") {
            outbox.put(rejected.copy(text = text.trim(), status = "queued", error = "")); localChanged()
            scope.launch { sync(rejected.cli, rejected.directory, rejected.record) }
        } else mutate { current -> checkKnown(task.id, current); gateway.edit(task.id, action, text, current.revision) }
    }
    fun delete(task: QueuedAiTask) {
        if (outbox.load().any { it.id == task.id && it.status == "rejected" }) {
            outbox.remove(task.id); localChanged(); mutable.value = state.value.copy(error = null)
        } else mutate { current -> checkKnown(task.id, current); gateway.delete(task.id, current.revision) }
    }
    private fun checkKnown(id: String, remote: AiRemoteQueue) {
        check(remote.tasks.any { it.id == id }) { "任务提交结果尚未确认，请联网同步后再操作" }
    }
    private fun mutate(action: suspend (AiRemoteQueue) -> AiRemoteQueue) {
        scope.launch {
            mutex.withLock {
                mutable.value = state.value.copy(busy = true)
                try {
                    val latest = gateway.load()
                    mutable.value = state.value.copy(remote = latest)
                    mutable.value = state.value.copy(remote = action(latest), error = null)
                } catch (error: Exception) { failure(error) }
                finally { mutable.value = state.value.copy(busy = false) }
            }
        }
    }
}
