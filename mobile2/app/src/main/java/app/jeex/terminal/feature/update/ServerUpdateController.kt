package app.jeex.terminal.feature.update

import app.jeex.terminal.core.model.ServerUpdateInfo
import app.jeex.terminal.core.net.ApiException
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

internal data class ServerUpdateState(
    val info: ServerUpdateInfo? = null,
    val admin: Boolean = false,
    val checking: Boolean = false,
    val starting: Boolean = false,
    val monitoring: Boolean = false,
    val reconnecting: Boolean = false,
    val awaitingConfirmation: Boolean = false,
    val error: String? = null,
) {
    val canStart: Boolean
        get() = admin && error == null && !checking && !starting && !monitoring &&
            info?.let { it.versionKnown && it.updateAvailable && it.selfUpdate.enabled && !it.selfUpdate.active } == true
}

/** Tracks one server's operation. A lost POST response is never automatically retried. */
internal class ServerUpdateController(
    private val load: suspend (refresh: Boolean) -> ServerUpdateInfo,
    private val loadAdmin: suspend () -> Boolean,
    private val start: suspend () -> ServerUpdateInfo,
    private val pause: suspend () -> Unit = { delay(2_000) },
    private val now: () -> Long = { System.nanoTime() / 1_000_000 },
) {
    private val mutableState = MutableStateFlow(ServerUpdateState())
    val state = mutableState.asStateFlow()
    private var startedAt = 0L
    private var baselineRequestID = ""
    private var targetVersion = ""
    private var polling = false

    suspend fun refresh(force: Boolean = false) {
        if (state.value.checking || state.value.starting || state.value.monitoring) return
        mutableState.value = state.value.copy(checking = true, error = null)
        try {
            val info = load(force)
            // Read the authenticated role, never a persisted username or UI flag.
            val admin = loadAdmin()
            mutableState.value = state.value.copy(info = info, admin = admin)
            if (info.selfUpdate.active) beginMonitoring(info.selfUpdate.targetVersion)
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            mutableState.value = state.value.copy(error = error.message ?: "无法检查服务端版本")
        } finally {
            mutableState.value = state.value.copy(checking = false)
        }
    }

    suspend fun requestUpdate() {
        if (!state.value.canStart) return
        val info = state.value.info ?: return
        baselineRequestID = info.selfUpdate.requestID
        targetVersion = info.latestVersion
        mutableState.value = state.value.copy(starting = true, error = null)
        try {
            val result = start()
            mutableState.value = state.value.copy(info = result, reconnecting = false)
            if (result.selfUpdate.active) beginMonitoring(result.selfUpdate.targetVersion.ifBlank { targetVersion })
        } catch (error: CancellationException) {
            throw error
        } catch (error: ApiException) {
            if (error.code == "self_update_in_progress") {
                // A browser or another administrator may have submitted first.
                beginMonitoring(targetVersion, uncertain = true)
            } else {
                mutableState.value = state.value.copy(error = error.message, admin = state.value.admin && error.status != 403)
            }
        } catch (error: IOException) {
            // The service may restart before returning its accepted response.
            beginMonitoring(targetVersion, uncertain = true)
            mutableState.value = state.value.copy(reconnecting = true)
        } catch (error: Exception) {
            mutableState.value = state.value.copy(error = error.message ?: "无法启动更新")
        } finally {
            mutableState.value = state.value.copy(starting = false)
        }
    }

    private fun beginMonitoring(target: String, uncertain: Boolean = false) {
        startedAt = now()
        targetVersion = target
        mutableState.value = state.value.copy(monitoring = true, awaitingConfirmation = uncertain, error = null)
    }

    suspend fun monitor() {
        if (polling) return
        polling = true
        try {
            while (state.value.monitoring) {
                pause()
                val timeout = if (state.value.awaitingConfirmation) 90_000L else 15 * 60_000L
                if (now() - startedAt >= timeout) {
                    mutableState.value = state.value.copy(
                        monitoring = false,
                        reconnecting = false,
                        awaitingConfirmation = false,
                        error = if (state.value.awaitingConfirmation) "未能确认更新是否已启动，请检查服务端状态后再试" else "暂时无法确认更新结果，请稍后重新检查",
                    )
                    break
                }
                try {
                    // Cached version data still reads the live self-update status;
                    // force-refreshing every poll would repeatedly hit GitHub.
                    val info = load(false)
                    val changedRequest = info.selfUpdate.requestID != baselineRequestID
                    val versionReached = targetVersion.isNotBlank() &&
                        info.currentVersion.removePrefix("v") == targetVersion.removePrefix("v")
                    if (state.value.awaitingConfirmation && !changedRequest && !info.selfUpdate.active && !versionReached) {
                        mutableState.value = state.value.copy(reconnecting = false)
                        continue
                    }
                    if (info.selfUpdate.state.isBlank() && !versionReached) {
                        mutableState.value = state.value.copy(info = info, reconnecting = true, awaitingConfirmation = true)
                        continue
                    }
                    val result = if (!info.selfUpdate.active && versionReached && info.selfUpdate.state.isBlank()) {
                        info.copy(selfUpdate = info.selfUpdate.copy(state = "succeeded", targetVersion = targetVersion))
                    } else info
                    mutableState.value = state.value.copy(
                        info = result,
                        reconnecting = false,
                        awaitingConfirmation = false,
                        monitoring = result.selfUpdate.active,
                        error = null,
                    )
                } catch (error: CancellationException) {
                    throw error
                } catch (error: ApiException) {
                    if (error.status in setOf(401, 403, 423)) {
                        mutableState.value = state.value.copy(monitoring = false, reconnecting = false, awaitingConfirmation = false, error = error.message)
                    } else mutableState.value = state.value.copy(reconnecting = true)
                } catch (error: Exception) {
                    mutableState.value = state.value.copy(reconnecting = true)
                }
            }
        } finally { polling = false }
    }
}
