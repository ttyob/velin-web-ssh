package app.jeex.terminal.feature.network

import android.content.Context
import android.content.Intent
import androidx.core.content.ContextCompat
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

@Serializable
internal data class NativeTailnetStatus(
    val state: String = "",
    val authUrl: String = "",
    val ips: List<String> = emptyList(),
    val health: List<String> = emptyList(),
    val error: String = "",
)

data class TailnetUiState(
    val running: Boolean = false,
    val connected: Boolean = false,
    val state: String = "stopped",
    val ips: List<String> = emptyList(),
    val authUrl: String = "",
    val proxyAddress: String = "",
    val error: String = "",
)

internal object TailnetRuntime {
    private val json = Json { ignoreUnknownKeys = true; isLenient = true }
    private val mutableState = MutableStateFlow(TailnetUiState())
    val state = mutableState.asStateFlow()

    fun ensureStarted(context: Context) {
        val auth = app.jeex.terminal.core.net.AuthStore(context.applicationContext)
        if (auth.tailnetEnabled) {
            runCatching {
                ContextCompat.startForegroundService(
                    context.applicationContext,
                    Intent(context.applicationContext, TailnetService::class.java)
                        .setAction(TailnetService.ACTION_START),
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

    fun stop(context: Context) {
        context.applicationContext.startService(
            Intent(context.applicationContext, TailnetService::class.java)
                .setAction(TailnetService.ACTION_STOP),
        )
    }

    internal fun update(status: NativeTailnetStatus, running: Boolean, proxyAddress: String) {
        mutableState.value = TailnetUiState(
            running = running,
            connected = status.state.equals("Running", ignoreCase = true),
            state = status.state.ifBlank { if (running) "Starting" else "Stopped" },
            ips = status.ips,
            authUrl = status.authUrl,
            proxyAddress = proxyAddress,
            error = status.error,
        )
    }

    internal fun failure(message: String) {
        mutableState.value = mutableState.value.copy(
            running = false,
            connected = false,
            state = "error",
            proxyAddress = "",
            error = message,
        )
    }

    internal fun clear() {
        mutableState.value = TailnetUiState()
    }

    internal fun parseStatus(raw: String): NativeTailnetStatus =
        runCatching { json.decodeFromString<NativeTailnetStatus>(raw) }
            .getOrElse { NativeTailnetStatus(state = "Error", error = it.message.orEmpty()) }
}
