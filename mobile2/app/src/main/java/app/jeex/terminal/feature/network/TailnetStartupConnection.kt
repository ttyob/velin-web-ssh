package app.jeex.terminal.feature.network

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.withTimeout

internal enum class TailnetStartupStage { Initializing, Connecting, Authorizing, CheckingServer, Failed, Ready }

internal data class TailnetStartupState(
    val stage: TailnetStartupStage = TailnetStartupStage.Initializing,
    val authUrl: String = "",
    val error: String = "",
)

/** Keeps the workspace unmounted until both the private network and HTTP endpoint work. */
internal suspend fun connectTailnetWorkspace(
    serverId: String,
    statuses: StateFlow<TailnetUiState>,
    verifyServer: suspend () -> Unit,
    update: (TailnetStartupState) -> Unit,
    networkTimeoutMillis: Long = 45_000,
    authorizationTimeoutMillis: Long = 180_000,
) {
    var stage = TailnetStartupStage.Initializing
    fun publish(next: TailnetStartupStage, authUrl: String = "", error: String = "") {
        stage = next
        update(TailnetStartupState(next, authUrl, error))
    }
    fun TailnetUiState.ready() = connected && proxyAddress.isNotBlank()
    try {
        val status = withTimeout(networkTimeoutMillis) {
            statuses.onEach {
                if (it.serverId == serverId && it.running) publish(TailnetStartupStage.Connecting)
            }.first {
                it.serverId == serverId && (it.ready() || it.error.isNotBlank() || it.authUrl.isNotBlank())
            }
        }
        if (status.error.isNotBlank()) error(status.error)
        if (!status.ready()) {
            publish(TailnetStartupStage.Authorizing, authUrl = status.authUrl)
            val authorized = withTimeout(authorizationTimeoutMillis) {
                statuses.first { it.serverId == serverId && (it.ready() || it.error.isNotBlank()) }
            }
            if (authorized.error.isNotBlank()) error(authorized.error)
        }
        publish(TailnetStartupStage.CheckingServer)
        verifyServer()
        publish(TailnetStartupStage.Ready)
    } catch (failure: TimeoutCancellationException) {
        currentCoroutineContext().ensureActive()
        val message = if (stage == TailnetStartupStage.Authorizing) "授权等待超时，请重试或切换服务器"
            else "私网连接超时，请检查手机网络后重试"
        publish(TailnetStartupStage.Failed, error = message)
    } catch (failure: CancellationException) {
        throw failure
    } catch (failure: Exception) {
        val prefix = if (stage == TailnetStartupStage.CheckingServer) "私网已连接，但无法访问服务器" else "无法连接 Tailscale"
        publish(TailnetStartupStage.Failed, error = "$prefix：${failure.message ?: "请稍后重试"}")
    }
}
