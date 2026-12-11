package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiRemoteQueue
import app.jeex.terminal.core.net.ApiException
import java.io.IOException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import org.junit.Assert.*
import org.junit.Test

class AiServerQueueControllerTest {
    private class Outbox : AiQueueOutbox {
        val pending = linkedMapOf<String, QueuedAiTask>()
        val old = linkedMapOf<String, QueuedAiTask>()
        override fun load() = pending.values.toList()
        override fun put(task: QueuedAiTask) { pending[task.id] = task }
        override fun remove(id: String) { pending.remove(id) }
        override fun legacy() = old.values.toList()
        override fun removeLegacy(id: String) { old.remove(id) }
    }
    private class Gateway : AiQueueGateway {
        var snapshot = AiRemoteQueue()
        var posts = 0
        var accepted = 0
        var loseResponse = false
        var unavailable = false
        var reject = false
        var submitFailure: Exception? = null
        val operations = mutableListOf<String>()
        override suspend fun load(): AiRemoteQueue {
            if (unavailable) throw ApiException(404,"not_found","old server")
            return snapshot
        }
        override suspend fun submit(task: QueuedAiTask): AiRemoteQueue {
            posts++
            if (reject) throw ApiException(400,"invalid_ai_task","内容无效")
            submitFailure?.let { throw it }
            if (snapshot.tasks.none { it.id == task.id }) {
                accepted++
                snapshot = snapshot.copy(revision = snapshot.revision + 1, paused = snapshot.paused || task.migrated, tasks = snapshot.tasks + task.copy(status = "queued"))
            }
            if (loseResponse) { loseResponse = false; throw IOException("response lost") }
            return snapshot
        }
        override suspend fun control(action: String, revision: Long): AiRemoteQueue {
            assertEquals(snapshot.revision,revision)
            operations += action
            snapshot = snapshot.copy(revision = revision + 1, paused = action == "pause")
            return snapshot
        }
        override suspend fun edit(id: String, action: String, text: String, revision: Long): AiRemoteQueue {
            assertEquals(snapshot.revision,revision);operations += "$action:$id"
            snapshot = snapshot.copy(revision = revision + 1, tasks = snapshot.tasks.map { if(it.id == id) it.copy(text = text) else it })
            return snapshot
        }
        override suspend fun delete(id: String, revision: Long): AiRemoteQueue {
            assertEquals(snapshot.revision,revision);operations += "delete:$id"
            snapshot = snapshot.copy(revision = revision + 1,tasks = snapshot.tasks.filterNot { it.id == id })
            return snapshot
        }
    }
    @Test fun durableOutboxKeysAreXmlSafeAndIsolatedByServerAccountAndSession() {
        val key=aiQueueOutboxKey("https://server.example\u0000owner", "session")
        assertTrue(key.matches(Regex("v2\\|[a-f0-9]{64}")))
        assertFalse(key.contains('\u0000'))
        assertEquals(key,aiQueueOutboxKey("https://server.example\u0000owner", "session"))
        assertNotEquals(key,aiQueueOutboxKey("https://other.example\u0000owner", "session"))
        assertNotEquals(key,aiQueueOutboxKey("https://server.example\u0000other", "session"))
        assertNotEquals(key,aiQueueOutboxKey("https://server.example\u0000owner", "different"))
    }

    @Test fun queuedTasksSubmitWithoutAnyPageOrActiveFlagAndAreServerOwned() {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        try {
            val box = Outbox();val api = Gateway();val c = AiServerQueueController(api,box,scope)
            assertTrue(c.enqueue("work", emptyList(),"claude","/project","record.jsonl"))
            assertEquals(1,api.accepted)
            assertTrue(box.pending.isEmpty())
            assertEquals("work",c.state.value.tasks.single().text)
            c.control("pause");assertTrue(c.state.value.paused)
            c.control("resume");assertFalse(c.state.value.paused)
            c.edit(c.state.value.tasks.single(),"edit","changed")
            assertEquals("changed",api.snapshot.tasks.single().text)
            c.delete(c.state.value.tasks.single());assertTrue(c.state.value.tasks.isEmpty())
        } finally { scope.cancel() }
    }
    @Test fun acceptedPostWithLostResponseRetainsUuidAndCannotDuplicate() = runBlocking {
        val scope=CoroutineScope(SupervisorJob()+Dispatchers.Unconfined)
        try {
            val box=Outbox();val api=Gateway().apply { loseResponse=true };val c=AiServerQueueController(api,box,scope)
            assertTrue(c.enqueue("work", emptyList(),"codex","/project","r.jsonl"))
            val original=box.pending.values.single()
            assertEquals(1,api.accepted);assertEquals("submitting",c.state.value.tasks.single().status)
            // Recreate the screen/controller, including its outbox, after a lost response.
            val reopened=AiServerQueueController(api,box,scope)
            reopened.sync("codex","/project","r.jsonl")
            assertTrue(box.pending.isEmpty());assertEquals(1,api.accepted)
            assertEquals(original.id,reopened.state.value.tasks.single().id)
        } finally { scope.cancel() }
    }
    @Test fun legacyMigrationIsPausedAndBindsDestinationOnlyOnce() = runBlocking {
        val scope=CoroutineScope(SupervisorJob()+Dispatchers.Unconfined)
        try {
            val box=Outbox().apply { old["legacy-uuid"]=QueuedAiTask("legacy-uuid","old draft") }
            val api=Gateway().apply { loseResponse=true };val c=AiServerQueueController(api,box,scope)
            c.sync("claude","/old-project","old.jsonl")
            assertTrue(box.old.isEmpty());assertTrue(box.pending.values.single().migrated)
            c.sync("codex","/new-project","new.jsonl")
            assertTrue(c.state.value.paused);assertEquals(1,api.accepted)
            assertEquals("/old-project",api.snapshot.tasks.single().directory)
            assertEquals("old.jsonl",api.snapshot.tasks.single().record)
        } finally { scope.cancel() }
    }
    @Test fun oldServerNeverFallsBackToPhoneDeliveryOrDropsDrafts() = runBlocking {
        val scope=CoroutineScope(SupervisorJob()+Dispatchers.Unconfined)
        try {
            val box=Outbox().apply { old["legacy-uuid"]=QueuedAiTask("legacy-uuid","old") }
            val api=Gateway().apply { unavailable=true };val c=AiServerQueueController(api,box,scope)
            c.sync("claude","/p","r")
            assertEquals(1,box.old.size);assertEquals(0,api.posts)
            assertTrue(c.enqueue("new",emptyList(),"claude","/p","r"))
            assertEquals(1,box.pending.size);assertEquals(2,c.state.value.tasks.size)
            assertTrue(c.state.value.error.orEmpty().contains("升级服务端"))
        } finally { scope.cancel() }
    }
    @Test fun definiteRejectionCanBeEditedOrRemovedButUncertainSubmissionCannotBeDropped() {
        val scope=CoroutineScope(SupervisorJob()+Dispatchers.Unconfined)
        try {
            val box=Outbox();val api=Gateway().apply { reject=true };val c=AiServerQueueController(api,box,scope)
            c.enqueue("bad",emptyList(),"claude","/p","r")
            assertEquals("failed_local",c.state.value.tasks.single().status)
            api.reject=false;c.edit(c.state.value.tasks.single(),"edit","fixed")
            assertTrue(box.pending.isEmpty());assertEquals("fixed",api.snapshot.tasks.single().text)
            api.reject=true;c.enqueue("another bad",emptyList(),"claude","/p","r")
            c.delete(c.state.value.tasks.first { it.status=="failed_local" });assertTrue(box.pending.isEmpty())
            api.reject=false;api.submitFailure=IOException("offline")
            c.enqueue("uncertain",emptyList(),"claude","/p","r")
            c.delete(c.state.value.tasks.first { it.status=="submitting" })
            assertEquals(1,box.pending.size);assertTrue(c.state.value.error.orEmpty().contains("尚未确认"))
        } finally { scope.cancel() }
    }
    @Test fun staleClientStateRefreshesRevisionBeforeMutations() = runBlocking {
        val scope=CoroutineScope(SupervisorJob()+Dispatchers.Unconfined)
        try {
            val box=Outbox();val api=Gateway();val c=AiServerQueueController(api,box,scope)
            c.sync("claude","/p","r")
            api.snapshot=api.snapshot.copy(revision=10)
            c.control("pause");assertEquals(11,api.snapshot.revision)
        } finally { scope.cancel() }
    }
}
