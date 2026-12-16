package app.jeex.terminal.feature.network

import android.content.Context
import android.content.Intent
import androidx.core.content.ContextCompat
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import java.net.URI

@Serializable
data class NativeTailnetPeer(
    val id: String = "",
    val name: String = "",
    val hostName: String = "",
    val dnsName: String = "",
    val os: String = "",
    val ips: List<String> = emptyList(),
    val online: Boolean = false,
    val active: Boolean = false,
    val route: String = "",
    val directAddress: String = "",
    val relay: String = "",
    val peerRelay: String = "",
    val lastSeen: String = "",
    val lastHandshake: String = "",
)

@Serializable
internal data class NativeTailnetStatus(
    val state: String = "",
    val authUrl: String = "",
    val ips: List<String> = emptyList(),
    val health: List<String> = emptyList(),
    val error: String = "",
    val peers: List<NativeTailnetPeer> = emptyList(),
)

data class TailnetUiState(
    val running: Boolean = false,
    val connected: Boolean = false,
    val state: String = "stopped",
    val ips: List<String> = emptyList(),
    val authUrl: String = "",
    val proxyAddress: String = "",
    val error: String = "",
    val serverId: String = "",
    val peers: List<NativeTailnetPeer> = emptyList(),
    val targetPeer: NativeTailnetPeer? = null,
    val targetRoute: String = "",
)

internal object TailnetRuntime {
    private val json = Json { ignoreUnknownKeys = true; isLenient = true }
    private val mutableState = MutableStateFlow(TailnetUiState())
    val state = mutableState.asStateFlow()
    private var requestedProfile: List<String>? = null

    @Synchronized
    fun ensureStarted(context: Context, forceRestart: Boolean = false) {
        val auth = app.jeex.terminal.core.net.AuthStore(context.applicationContext)
        if (auth.tailnetEnabled) {
            val profile = auth.activeTailnetProfile()
            val serverId = auth.activeServerId()
            val key = listOf(serverId, profile.hostname, profile.controlURL, profile.authKey)
            val current = mutableState.value
            if (!forceRestart && requestedProfile == key && current.serverId == serverId &&
                (current.running || current.state == "Starting" || current.error.isNotBlank())
            ) return
            requestedProfile = key
            starting(serverId)
            runCatching {
                ContextCompat.startForegroundService(
                    context.applicationContext,
                    Intent(context.applicationContext, TailnetService::class.java)
                        .setAction(if (forceRestart) TailnetService.ACTION_RESTART else TailnetService.ACTION_START),
                )
            }.onFailure { failure ->
                mutableState.value = mutableState.value.copy(
                    running = false,
                    connected = false,
                    state = "error",
                    error = failure.message ?: "无法启动 Tailnet 服务",
                )
            }
        }
    }

    fun disconnect(context: Context) {
        // Switching away must not disable the saved Tailnet profile.
        context.applicationContext.stopService(Intent(context.applicationContext, TailnetService::class.java))
        clear()
    }

    internal fun starting(serverId: String) {
        mutableState.value = TailnetUiState(state = "Starting", serverId = serverId)
    }

    fun stop(context: Context) {
        context.applicationContext.startService(
            Intent(context.applicationContext, TailnetService::class.java)
                .setAction(TailnetService.ACTION_STOP),
        )
    }

    internal fun update(
        status: NativeTailnetStatus,
        running: Boolean,
        proxyAddress: String,
        serverId: String,
        serverUrl: String,
    ) {
        val target = matchingPeer(status.peers, serverUrl)
        mutableState.value = TailnetUiState(
            running = running,
            connected = status.state.equals("Running", ignoreCase = true),
            state = status.state.ifBlank { if (running) "Starting" else "Stopped" },
            ips = status.ips,
            authUrl = status.authUrl,
            proxyAddress = proxyAddress,
            error = status.error,
            serverId = serverId,
            peers = status.peers,
            targetPeer = target,
            targetRoute = target?.route.orEmpty(),
        )
    }

    internal fun failure(message: String, serverId: String = "") {
        mutableState.value = mutableState.value.copy(
            running = false,
            connected = false,
            state = "error",
            proxyAddress = "",
            error = message,
            serverId = serverId.ifBlank { mutableState.value.serverId },
        )
    }

    internal fun clear() {
        mutableState.value = TailnetUiState()
    }

    internal fun parseStatus(raw: String): NativeTailnetStatus =
        runCatching { json.decodeFromString<NativeTailnetStatus>(raw) }
            .getOrElse { NativeTailnetStatus(state = "Error", error = it.message.orEmpty()) }
}

internal fun matchingPeer(peers: List<NativeTailnetPeer>, serverUrl: String): NativeTailnetPeer? {
    val host = runCatching { URI(serverUrl).host }
        .getOrNull()
        ?.trim()
        ?.trimEnd('.')
        ?.lowercase()
        ?.takeIf { it.isNotBlank() }
        ?: return null
    return peers.firstOrNull { peer ->
        peer.dnsName.trimEnd('.').equals(host, ignoreCase = true) ||
            peer.hostName.equals(host, ignoreCase = true) ||
            peer.ips.any { it.equals(host, ignoreCase = true) }
    }
}

internal fun NativeTailnetPeer.routeLabel(): String = when (route) {
    "direct" -> "直连"
    "derp" -> relay.takeIf { it.isNotBlank() }?.let { "DERP 中转 · $it" } ?: "DERP 中转"
    "peer-relay" -> "节点中转"
    "waiting" -> "正在建链"
    "idle" -> "已联机 · 空闲"
    "offline" -> "离线"
    else -> "已联机"
}
