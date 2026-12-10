package app.jeex.terminal.core.model

import kotlinx.serialization.Serializable

@Serializable
data class QuickChatImage(val id: String, val name: String = "", val mime: String = "")
@Serializable
data class QuickChatMessage(
    val id: String, val role: String, val content: String = "", val reasoning: String = "",
    val images: List<QuickChatImage> = emptyList(), val status: String = "complete", val totalTokens: Int = 0,
)
@Serializable
data class QuickChat(
    val revision: Long = 0, val model: String = "", val reasoningEffort: String = "",
    val messages: List<QuickChatMessage> = emptyList(),
)
@Serializable
data class QuickChatState(val chat: QuickChat, val configured: Boolean, val defaultModel: String = "", val busy: Boolean = false)
@Serializable
data class QuickChatRequest(
    val revision: Long, val content: String = "", val imageIDs: List<String> = emptyList(),
    val model: String = "", val reasoningEffort: String = "", val retry: Boolean = false, val editID: String = "",
)
@Serializable
data class QuickChatDelta(val content: String = "", val reasoning: String = "", val totalTokens: Int = 0)
@Serializable
data class QuickChatModels(val models: List<QuickChatModel> = emptyList())
@Serializable
data class QuickChatModel(val id: String, val reasoningEfforts: List<String> = emptyList())
