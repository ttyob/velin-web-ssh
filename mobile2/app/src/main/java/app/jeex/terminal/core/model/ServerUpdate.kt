package app.jeex.terminal.core.model

import kotlinx.serialization.Serializable

@Serializable
data class ServerUpdateInfo(
    val currentVersion: String = "",
    val latestVersion: String = "",
    val versionKnown: Boolean = false,
    val updateAvailable: Boolean = false,
    val releaseURL: String = "",
    val releaseName: String = "",
    val publishedAt: String = "",
    val checkedAt: String = "",
    val selfUpdate: ServerSelfUpdate = ServerSelfUpdate(),
)

@Serializable
data class ServerSelfUpdate(
    val enabled: Boolean = false,
    val requestID: String = "",
    val state: String = "",
    val targetVersion: String = "",
    val message: String = "",
    val requestedAt: String = "",
    val updatedAt: String = "",
) {
    val active: Boolean
        get() = state in setOf("queued", "pulling", "restarting", "verifying", "rolling_back")

    val label: String
        get() = message.ifBlank {
            when (state) {
                "queued" -> "等待更新"
                "pulling" -> "正在下载更新"
                "restarting" -> "正在重启服务"
                "verifying" -> "正在检查服务"
                "rolling_back" -> "正在恢复上一版本"
                "succeeded" -> "更新完成"
                "failed" -> "更新失败"
                else -> ""
            }
        }
}
