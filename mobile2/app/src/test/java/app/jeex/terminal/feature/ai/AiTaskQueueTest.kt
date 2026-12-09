package app.jeex.terminal.feature.ai

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AiTaskQueueTest {

    @Test
    fun enqueueEnforcesNonEmptyAndMaxSize() {
        var list = emptyList<QueuedAiTask>()
        val (unchanged, emptyAdded) = AiTaskQueueOps.enqueue(list, "   ", emptyList())
        assertFalse(emptyAdded)
        assertTrue(unchanged.isEmpty())

        repeat(MAX_AI_QUEUE_SIZE) { idx ->
            val (next, ok) = AiTaskQueueOps.enqueue(list, "任务 ${idx + 1}", emptyList(), now = idx.toLong())
            assertTrue(ok)
            list = next
        }
        assertEquals(MAX_AI_QUEUE_SIZE, list.size)

        val (overflow, added) = AiTaskQueueOps.enqueue(list, "超限任务", emptyList())
        assertFalse(added)
        assertEquals(MAX_AI_QUEUE_SIZE, overflow.size)
    }

    @Test
    fun editMoveToFrontPopAndPrependRollback() {
        var list = emptyList<QueuedAiTask>()
        list = AiTaskQueueOps.enqueue(list, "第一条", emptyList()).first
        list = AiTaskQueueOps.enqueue(list, "第二条", emptyList()).first
        list = AiTaskQueueOps.enqueue(list, "第三条", emptyList()).first

        val thirdId = list[2].id
        list = AiTaskQueueOps.updateText(list, thirdId, "第三条已修改")
        assertEquals("第三条已修改", list[2].text)

        list = AiTaskQueueOps.moveToFront(list, thirdId)
        assertEquals(listOf("第三条已修改", "第一条", "第二条"), list.map { it.text })

        val (head, rest) = AiTaskQueueOps.popFirst(list)
        assertNotNull(head)
        assertEquals("第三条已修改", head!!.text)
        assertEquals(2, rest.size)

        // Rollback puts failed head back to front without duplicating
        val rolledBack = AiTaskQueueOps.prepend(rest, head)
        assertEquals(listOf("第三条已修改", "第一条", "第二条"), rolledBack.map { it.text })
        assertEquals(3, AiTaskQueueOps.prepend(rolledBack, head).size)

        // Blank edit on text-only item removes it
        val removed = AiTaskQueueOps.updateText(rolledBack, head.id, "   ")
        assertEquals(listOf("第一条", "第二条"), removed.map { it.text })
    }

    @Test
    fun payloadQuotesPathsWithSpacesAndBuildsPreview() {
        val attachments = listOf(
            QueuedAttachment("/proj/clipboard/a b.png", "图片 1.png", isImage = true),
            QueuedAttachment("/proj/clipboard/c.txt", "c.txt", isImage = false),
        )
        val task = QueuedAiTask(id = "t1", text = "看看这两张图", attachments = attachments)
        assertEquals(
            "看看这两张图\n\"/proj/clipboard/a b.png\"\n/proj/clipboard/c.txt",
            task.toPayload(),
        )
        assertEquals("看看这两张图", task.previewLabel())

        val filesOnly = QueuedAiTask(id = "t2", text = "", attachments = attachments)
        assertEquals("图片 1.png 等 2 个附件", filesOnly.previewLabel())

        val (emptyPop, stillEmpty) = AiTaskQueueOps.popFirst(emptyList())
        assertNull(emptyPop)
        assertTrue(stillEmpty.isEmpty())
    }
}
