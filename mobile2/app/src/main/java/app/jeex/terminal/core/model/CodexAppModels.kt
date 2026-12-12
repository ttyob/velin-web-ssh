package app.jeex.terminal.core.model

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject

@Serializable
data class CodexThread(
    val id: String = "",
    val name: String? = null,
    val preview: String = "",
    val cwd: String = "",
    val status: JsonObject? = null,
)

@Serializable
data class CodexThreadPage(
    val data: List<CodexThread> = emptyList(),
    val nextCursor: String? = null,
)
