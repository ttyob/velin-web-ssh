package app.jeex.terminal.core.model

import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AiQueueWireTest {
    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        explicitNulls = false
        encodeDefaults = true
        coerceInputValues = true
    }

    @Test
    fun migratedTaskDoesNotLeakLocalFlagToStrictServer() {
        val task = AiQueueTask(
            id = "task-uuid",
            text = "work",
            cli = "claude",
            directory = "/project",
            record = "record.jsonl",
            migrated = true,
        )
        val body = json.encodeToString(AiQueueSubmit(task.toWire(), paused = true))
        assertFalse("local migration flag must stay off the wire", body.contains("migrated"))
        assertTrue(body.contains("\"paused\":true"))
        assertTrue(body.contains("\"id\":\"task-uuid\""))
        assertTrue(body.contains("\"directory\":\"/project\""))
    }

    @Test
    fun everyQueueRequestOnlySendsFieldsTheServerDecodes() {
        val task = AiQueueTask(
            id = "task-uuid",
            text = "work",
            cli = "claude",
            directory = "/project",
            record = "record.jsonl",
            migrated = true,
        )
        val submit = json.parseToJsonElement(json.encodeToString(AiQueueSubmit(task.toWire(), paused = true))).jsonObject
        assertEquals(setOf("task", "paused"), submit.keys)
        assertEquals(
            setOf("id", "text", "attachments", "cli", "directory", "record", "status", "error", "createdAt", "updatedAt"),
            submit.getValue("task").jsonObject.keys,
        )
        assertEquals(
            setOf("action", "revision"),
            json.parseToJsonElement(json.encodeToString(AiQueueControl("pause", 3))).jsonObject.keys,
        )
        assertEquals(
            setOf("action", "text", "revision"),
            json.parseToJsonElement(json.encodeToString(AiQueueEdit("edit", "x", 3))).jsonObject.keys,
        )
        assertEquals(
            setOf("revision"),
            json.parseToJsonElement(json.encodeToString(AiQueueDelete(3))).jsonObject.keys,
        )
    }
}
