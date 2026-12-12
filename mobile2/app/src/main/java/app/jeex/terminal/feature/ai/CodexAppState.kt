package app.jeex.terminal.feature.ai

import kotlinx.serialization.json.*

internal data class CodexDisplayItem(val id: String, val role: String, val text: String, val turnId: String)

internal fun JsonObject.string(key: String): String = (get(key) as? JsonPrimitive)?.contentOrNull.orEmpty()

internal fun codexDisplayItem(item: JsonObject, turnId: String): CodexDisplayItem? {
    val id = item.string("id")
    if (id.isBlank()) return null
    val (role, text) = when (item.string("type")) {
        "userMessage" -> "user" to (item["content"] as? JsonArray).orEmpty().mapNotNull {
            val block = it as? JsonObject ?: return@mapNotNull null
            if (block.string("type") == "text") block.string("text") else null
        }.joinToString("\n")
        "agentMessage" -> "assistant" to item.string("text")
        // Only display published summaries, never raw reasoning content.
        "reasoning" -> "summary" to (item["summary"] as? JsonArray).orEmpty()
            .mapNotNull { (it as? JsonPrimitive)?.contentOrNull }.joinToString("\n")
        "commandExecution" -> "tool" to item.string("command")
        "fileChange" -> "tool" to "文件变更 · ${item.string("status")}"
        "mcpToolCall" -> "tool" to "${item.string("server")} / ${item.string("tool")}"
        "plan" -> "summary" to item.string("text")
        else -> return null
    }
    return CodexDisplayItem(id, role, text, turnId)
}

internal fun mergeCodexHistory(current: List<CodexDisplayItem>, entries: JsonArray, older: Boolean): List<CodexDisplayItem> {
    val incoming = entries.mapNotNull { entry ->
        val wrapper = entry as? JsonObject ?: return@mapNotNull null
        val item = wrapper["item"] as? JsonObject ?: return@mapNotNull null
        codexDisplayItem(item, wrapper.string("turnId"))
    }
    if (!older) return incoming
    val live = current.associateBy { it.id }
    return (incoming.map { live[it.id] ?: it } + current).distinctBy { it.id }
}

internal fun applyCodexItemEvent(current: List<CodexDisplayItem>, method: String, params: JsonObject): List<CodexDisplayItem> {
    val turnId = params.string("turnId")
    if (method == "item/started" || method == "item/completed") {
        val item = params["item"] as? JsonObject ?: return current
        val incoming = codexDisplayItem(item, turnId) ?: return current
        val index = current.indexOfFirst { it.id == incoming.id }
        return if (index < 0) current + incoming else current.toMutableList().apply { set(index, incoming) }
    }
    val role = when (method) {
        "item/agentMessage/delta" -> "assistant"
        "item/reasoning/summaryTextDelta", "item/plan/delta" -> "summary"
        else -> return current
    }
    val id = params.string("itemId")
    if (id.isBlank()) return current
    val index = current.indexOfFirst { it.id == id }
    val delta = params.string("delta")
    return if (index < 0) current + CodexDisplayItem(id, role, delta, turnId)
    else current.toMutableList().apply { set(index, get(index).copy(text = get(index).text + delta)) }
}
