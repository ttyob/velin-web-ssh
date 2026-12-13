package app.jeex.terminal.feature.ai

import androidx.compose.runtime.mutableStateMapOf

/** Conversation-scoped expansion state shared by reasoning cards and the
 * compact collapse control above the composer. */
internal class AiReasoningExpansionState {
    private val expandedKeys = mutableStateMapOf<String, Boolean>()

    fun isExpanded(key: String): Boolean = key.isNotBlank() && expandedKeys[key] == true

    fun toggle(key: String) {
        if (key.isBlank()) return
        if (isExpanded(key)) expandedKeys.remove(key) else expandedKeys[key] = true
    }

    fun collapse(key: String) {
        if (key.isNotBlank()) expandedKeys.remove(key)
    }

    fun collapseAll() {
        expandedKeys.clear()
    }

    fun anyExpanded(keys: Collection<String>): Boolean = keys.any(::isExpanded)
}
