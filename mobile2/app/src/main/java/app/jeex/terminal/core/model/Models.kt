package app.jeex.terminal.core.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class User(
    val id: String = "",
    val username: String = "",
    val role: String = "",
    val disabled: Boolean = false,
    val forcePasswordChange: Boolean = false,
)

@Serializable
data class AuthResponse(
    val user: User = User(),
)

@Serializable
data class Host(
    val id: String = "",
    val name: String = "",
    val address: String = "",
    val port: Int = 22,
    val protocol: String = "ssh",
    val username: String = "",
    val groupName: String = "",
    val tags: String = "",
    val notes: String = "",
    @SerialName("credentialID") val credentialId: String = "",
    val authMode: String = "",
    val hasPassword: Boolean = false,
    val sessionMode: String = "",
    val initialDirectory: String = "",
    val defaultShell: String = "",
    val sortOrder: Int = 0,
) {
    val displayTarget: String
        get() = if (username.isBlank()) address else "$username@$address"
}

@Serializable
data class SessionRecord(
    val id: String = "",
    @SerialName("hostID") val hostId: String = "",
    val name: String = "",
    val remoteUser: String = "",
    val sessionMode: String = "",
    val status: String = "",
    val lastError: String = "",
    val createdAt: String = "",
    val updatedAt: String = "",
) {
    val isActive: Boolean get() = status != "ended"
}

@Serializable
data class CreateSessionRequest(
    @SerialName("hostID") val hostId: String,
    val name: String = "",
    val sessionMode: String = "tmux",
    val secret: String = "",
    val passphrase: String = "",
    val trustFingerprint: String = "",
)

@Serializable
data class HostKeyPrompt(
    val code: String = "",
    val message: String = "",
    val fingerprint: String = "",
    val hostName: String = "",
    val hostAddress: String = "",
)

@Serializable
data class AiInfo(
    val available: Boolean = false,
    val cli: String = "",
    val label: String = "",
    val reason: String = "",
    val directory: String = "",
    val inputAvailable: Boolean = false,
    val supportsFiles: Boolean = false,
    val sessionDetected: Boolean = false,
    val recordSelectionRequired: Boolean = false,
)

@Serializable
data class AiRecordCandidate(val id: String = "", val title: String = "", val updatedAt: Long = 0)

@Serializable
data class AiRecordCandidates(
    val items: List<AiRecordCandidate> = emptyList(),
    val next: String = "",
    val process: String = "",
    val selected: String = "",
)

@Serializable
data class AiRecordPreview(val messages: List<AiMessage> = emptyList())

@Serializable
data class AiLaunchTool(
    val id: String = "",
    val label: String = "",
    val available: Boolean = false,
    val path: String = "",
)

@Serializable
data class AiLaunchTools(val tools: List<AiLaunchTool> = emptyList())

@Serializable
data class AiLaunchRequest(val cli: String, val directory: String)

@Serializable
data class AiTerminalPending(val kind: String = "", val title: String = "")

@Serializable
data class AiTerminalInteraction(
    val requestID: String = "",
    val fingerprint: String = "",
    val expiresAt: String = "",
    val cli: String = "",
    val text: String = "",
    val awaitingInput: Boolean = false,
    val pending: AiTerminalPending? = null,
    val actions: List<String> = emptyList(),
)

@Serializable
data class AiTerminalReply(val requestID: String, val fingerprint: String, val action: String)

@Serializable
data class AiMessage(
    val id: String = "",
    val role: String = "",
    val content: String = "",
    val timestamp: String = "",
    val model: String = "",
    val tokens: Int = 0,
    val sourceOffset: Long? = null,
)

@Serializable
data class AiActivity(
    val id: String = "",
    val turnID: String = "",
    val text: String = "",
    val kind: String = "",
    val timestamp: String = "",
    val messageIDs: List<String> = emptyList(),
)

@Serializable
data class AiSessionUsage(
    val inputTokens: Long = 0,
    val cachedTokens: Long = 0,
    val cacheWriteTokens: Long = 0,
    val outputTokens: Long = 0,
    val reasoningTokens: Long = 0,
    val totalTokens: Long = 0,
    val cost: Double = 0.0,
    val currency: String = "",
    val costKnown: Boolean = false,
    val estimated: Boolean = false,
)

@Serializable
data class AiAccountUsage(
    val description: String = "",
    val groups: List<AiAccountUsageGroup> = emptyList(),
    val fetchedAt: String = "",
)

@Serializable
data class AiAccountUsageGroup(
    val name: String = "",
    val description: String = "",
    val buckets: List<AiAccountUsageBucket> = emptyList(),
)

@Serializable
data class AiAccountUsageBucket(
    val id: String = "",
    val name: String = "",
    val description: String = "",
    val window: String = "",
    val remainingFraction: Double = 0.0,
    val disabled: Boolean = false,
    val resetTime: String = "",
)

@Serializable
data class AiStream(
    val changed: Boolean = false,
    val pending: Boolean = false,
    val signature: String = "",
    val cli: String = "",
    val label: String = "",
    val replace: Boolean = false,
    val count: Int = 0,
    val record: String = "",
    val turnState: String = "",
    val directory: String = "",
    val messages: List<AiMessage> = emptyList(),
    val activitySignature: String = "",
    val activity: List<AiActivity>? = null,
    val usage: AiSessionUsage? = null,
    val generation: String = "",
    val windowStart: Long? = null,
    val replaceScope: String = "",
    val historyCursor: String = "",
    val hasMoreHistory: Boolean = false,
    val catchingUp: Boolean = false,
)

@Serializable
data class AiHistoryPage(
    val generation: String = "",
    val record: String = "",
    val windowStart: Long? = null,
    val historyCursor: String = "",
    val hasMoreHistory: Boolean = false,
    val messages: List<AiMessage> = emptyList(),
)

@Serializable
data class AiModelChoice(
    val id: String = "",
    val name: String = "",
    val detail: String = "",
    val efforts: List<String> = emptyList(),
    val defaultEffort: String = "",
    val contextWindow: Long = 0,
)

@Serializable
data class AiControls(
    val sessionId: String = "",
    val cli: String = "",
    val label: String = "",
    val model: String = "",
    val effort: String = "",
    val efforts: List<String> = emptyList(),
    val models: List<AiModelChoice> = emptyList(),
    val used: Long = 0,
    val window: Long = 0,
    val modelSupported: Boolean = false,
    val effortSupported: Boolean = false,
    val compactSupported: Boolean = false,
    val reason: String = "",
    val effortSource: String = "",
    val effortConfirmed: Boolean = false,
    val effectiveEffortConfirmed: Boolean = false,
    val directory: String = "",
    val record: String = "",
    val modelSource: String = "",
    val accountUsage: AiAccountUsage? = null,
    val accountUsageError: String = "",
)

@Serializable
data class AiControlResult(
    val success: Boolean = false,
    val sessionId: String = "",
    val command: String = "",
    val cli: String = "",
    val model: String = "",
    val effort: String = "",
    val submitted: Boolean = false,
    val confirmed: Boolean = false,
    val status: String = "",
    val requestedModel: String = "",
    val requestedEffort: String = "",
    val reason: String = "",
    val effectiveEffortConfirmed: Boolean = false,
    val confirmationSource: String = "",
    val directory: String = "",
    val record: String = "",
)

@Serializable
data class RemoteEntry(
    val name: String = "",
    val path: String = "",
    val size: Long = 0,
    val mode: String = "",
    val directory: Boolean = false,
    val symlink: Boolean = false,
    val modifiedAt: String = "",
)

@Serializable
data class RemoteListing(
    val path: String = "",
    val entries: List<RemoteEntry> = emptyList(),
)

@Serializable
data class RemoteTextFile(
    val path: String = "",
    val content: String = "",
    val version: String = "",
    val size: Long = 0,
    val truncated: Boolean = false,
    val readOnly: Boolean = false,
)

@Serializable
data class ArchiveTask(
    val id: String = "",
    val hostId: String = "",
    val action: String = "",
    val state: String = "",
    val stage: String = "",
    val progress: Int = 0,
    val total: Int = 0,
    val done: Int = 0,
    val output: String = "",
    val error: String = "",
)

@Serializable
data class SimpleOk(
    val ok: Boolean = false,
)

@Serializable
internal data class ApiErrorBody(
    val code: String = "",
    val message: String = "",
)


@Serializable
data class LoginRequest(
    val username: String,
    val password: String,
    val totpCode: String = "",
    val remember: Boolean = true,
)

@Serializable
data class WebService(
    val id: String = "",
    @SerialName("hostID") val hostId: String = "",
    val name: String = "",
    val proxyMode: String = "path",
    val pageMode: String = "html",
    val listenPort: Int = 0,
    val targetURL: String = "",
    val upstreamHost: String = "",
    val skipTLSVerify: Boolean = false,
    val createdAt: String = "",
    val updatedAt: String = "",
)

@Serializable
data class SaveWebServiceRequest(
    @SerialName("hostID") val hostId: String,
    val name: String,
    val proxyMode: String = "path",
    val pageMode: String = "html",
    val listenPort: Int = 0,
    val targetURL: String,
    val upstreamHost: String = "",
    val skipTLSVerify: Boolean = false,
)

@Serializable
data class OpenWebServiceResponse(
    val url: String = "",
)

@Serializable
data class Credential(
    val id: String = "",
    val name: String = "",
    val kind: String = "",
)

@Serializable
data class SaveHostRequest(
    val name: String,
    val address: String,
    val port: Int = 22,
    val protocol: String = "ssh",
    val username: String = "",
    val groupName: String = "",
    val tags: String = "",
    val notes: String = "",
    val authMode: String = "password",
    @SerialName("credentialID") val credentialId: String = "",
    val password: String = "",
    val sessionMode: String = "tmux",
    val initialDirectory: String = "",
)

@Serializable
data class HostTestResult(
    val latencyMs: Int = 0,
    val protocol: String = "",
)

@Serializable
data class AiTaskSummary(
    val sessionID: String = "",
    val name: String = "",
    val hostID: String = "",
    val hostName: String = "",
    val cli: String = "",
    val label: String = "",
    val directory: String = "",
    val state: String = "",
    val pendingTitle: String = "",
    val lastMessage: String = "",
    val lastTurnSeconds: Long = 0,
    val detail: String = "",
    val turnSignature: String = "",
)

@Serializable
data class AiTaskListResponse(
    val tasks: List<AiTaskSummary> = emptyList(),
)

@Serializable
data class Snippet(
    val id: String = "",
    val name: String = "",
    val groupName: String = "",
    val tags: String = "",
    val command: String = "",
    val description: String = "",
    val updatedAt: String = "",
)

@Serializable
data class SaveSnippetRequest(
    val name: String,
    val command: String,
    val groupName: String = "",
    val tags: String = "",
    val description: String = "",
)

@Serializable
data class CreateFileShareRequest(
    val path: String,
    val sessionID: String = "",
    val password: String = "",
    val expiresInMinutes: Int = 60,
)

@Serializable
data class FileShareResult(
    val id: String = "",
    val fileName: String = "",
    val url: String = "",
    val expiresAt: String = "",
)

@Serializable
data class HostSystemInfo(
    val hostname: String = "",
    val os: String = "",
    val arch: String = "",
    val kernel: String = "",
)

@Serializable
data class HostMemory(
    val totalBytes: Long = 0,
    val availableBytes: Long = 0,
    val usedBytes: Long = 0,
    val usedPercent: Double = 0.0,
)

@Serializable
data class HostDisk(
    val path: String = "",
    val totalBytes: Long = 0,
    val freeBytes: Long = 0,
    val usedBytes: Long = 0,
    val usedPercent: Double = 0.0,
)

@Serializable
data class HostSnapshot(
    val system: HostSystemInfo = HostSystemInfo(),
    val uptimeSeconds: Double = 0.0,
    val load1: Double = 0.0,
    val load5: Double = 0.0,
    val load15: Double = 0.0,
    val memory: HostMemory = HostMemory(),
    val disks: List<HostDisk> = emptyList(),
)

@Serializable
data class HostProcess(
    val pid: Int = 0,
    val user: String = "",
    val state: String = "",
    val memoryBytes: Long = 0,
    val command: String = "",
)

@Serializable
data class DeviceSession(
    val id: String = "",
    val userAgent: String = "",
    val ip: String = "",
    val createdAt: String = "",
    val lastSeenAt: String = "",
    val expiresAt: String = "",
    val current: Boolean = false,
)

@Serializable
data class ChangePasswordRequest(
    val currentPassword: String,
    val newPassword: String,
)

@Serializable
data class LocalTerminalInfo(
    val available: Boolean = false,
    val platform: String = "",
    val shell: String = "",
    val directory: String = "",
    val user: String = "",
    val container: Boolean = false,
    val reason: String = "",
)
