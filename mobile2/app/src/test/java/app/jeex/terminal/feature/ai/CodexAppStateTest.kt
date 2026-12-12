package app.jeex.terminal.feature.ai

import kotlinx.serialization.json.*
import org.junit.Assert.*
import org.junit.Test

class CodexAppStateTest {
    private fun obj(text: String) = Json.parseToJsonElement(text).jsonObject

    @Test fun completedItemReplacesPartialDeltas() {
        var items = applyCodexItemEvent(emptyList(), "item/agentMessage/delta", obj("""{"itemId":"answer","turnId":"turn","delta":"partial"}"""))
        items = applyCodexItemEvent(items, "item/agentMessage/delta", obj("""{"itemId":"answer","turnId":"turn","delta":" response"}"""))
        assertEquals("partial response", items.single().text)
        items = applyCodexItemEvent(items, "item/completed", obj("""{"turnId":"turn","item":{"id":"answer","type":"agentMessage","text":"authoritative answer"}}"""))
        assertEquals(1, items.size)
        assertEquals("authoritative answer", items.single().text)
        assertEquals("turn", items.single().turnId)
    }

    @Test fun olderHistoryKeepsLiveVersionOfOverlappingItem() {
        val current = listOf(CodexDisplayItem("same", "assistant", "live", "turn"))
        val page = Json.parseToJsonElement("""[{"turnId":"older","item":{"id":"first","type":"userMessage","content":[{"type":"text","text":"hello"}]}},{"turnId":"turn","item":{"id":"same","type":"agentMessage","text":"stale"}}]""").jsonArray
        val merged = mergeCodexHistory(current, page, older = true)
        assertEquals(listOf("first", "same"), merged.map { it.id })
        assertEquals("live", merged.last().text)
    }

    @Test fun summariesNeverReadRawReasoning() {
        val item = codexDisplayItem(obj("""{"id":"r","type":"reasoning","summary":["published summary"],"content":["private reasoning"]}"""), "turn")!!
        assertEquals("published summary", item.text)
        assertFalse(item.text.contains("private"))
        assertEquals(emptyList<CodexDisplayItem>(), applyCodexItemEvent(emptyList(), "item/reasoning/textDelta", obj("""{"itemId":"r","delta":"raw"}""")))
    }
}
