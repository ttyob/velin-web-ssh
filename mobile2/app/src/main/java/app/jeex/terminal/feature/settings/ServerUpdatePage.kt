package app.jeex.terminal.feature.settings

import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.repeatOnLifecycle
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.feature.update.ServerUpdateController
import kotlinx.coroutines.launch

@Composable
internal fun ServerUpdatePage(api: JeexApi, serverUrl: String) {
    val controller = remember(api, serverUrl) {
        ServerUpdateController(
            load = { refresh ->
                check(api.auth.serverUrl == serverUrl) { "服务器已切换，请重新打开更新页面" }
                api.serverUpdate(refresh)
            },
            loadAdmin = { api.me().role == "admin" },
            start = {
                check(api.auth.serverUrl == serverUrl) { "服务器已切换，请重新打开更新页面" }
                api.startServerUpdate()
            },
        )
    }
    val state by controller.state.collectAsStateWithLifecycle()
    val lifecycle = LocalLifecycleOwner.current
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var confirm by remember(controller) { mutableStateOf(false) }
    LaunchedEffect(controller, lifecycle) {
        lifecycle.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { controller.refresh() }
    }
    LaunchedEffect(controller, lifecycle, state.monitoring) {
        if (state.monitoring) lifecycle.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { controller.monitor() }
    }
    val info = state.info
    val status = when {
        state.starting -> "正在提交更新"
        state.reconnecting -> "等待服务恢复"
        state.awaitingConfirmation && state.monitoring -> "正在确认更新状态"
        state.monitoring -> info?.selfUpdate?.label.orEmpty().ifBlank { "正在更新" }
        state.checking -> "正在检查"
        state.error != null -> "检查未完成"
        info == null -> "尚未检查"
        info.selfUpdate.state == "failed" -> "更新失败"
        info.selfUpdate.state == "succeeded" && !info.updateAvailable -> "更新完成"
        !info.versionKnown -> "开发版本"
        info.updateAvailable -> "发现新版本"
        else -> "已是最新"
    }
    Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
        Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer) {
            Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("当前连接的服务端", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(serverUrl, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium)
                Text(status, style = MaterialTheme.typography.titleMedium, color = if (state.error != null || info?.selfUpdate?.state == "failed") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary)
                if (state.monitoring || state.starting || state.checking) LinearProgressIndicator(Modifier.fillMaxWidth())
            }
        }
        Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer) {
            Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                VersionRow("当前版本", info?.currentVersion.orEmpty().ifBlank { "—" })
                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                VersionRow("最新版本", info?.latestVersion.orEmpty().ifBlank { "—" })
                info?.releaseName?.takeIf { it.isNotBlank() }?.let {
                    Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                info?.selfUpdate?.targetVersion?.takeIf { it.isNotBlank() && !state.awaitingConfirmation }?.let { VersionRow("更新目标", it) }
                info?.selfUpdate?.message?.takeIf { it.isNotBlank() && it != status && !state.awaitingConfirmation }?.let {
                    Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
        state.error?.let { message ->
            Surface(shape = RoundedCornerShape(10.dp), color = MaterialTheme.colorScheme.errorContainer) {
                Text(message, Modifier.fillMaxWidth().padding(12.dp), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onErrorContainer)
            }
        }
        if (state.monitoring) {
            Text(
                when {
                    state.awaitingConfirmation -> "正在确认请求是否已送达，期间不会重复提交更新。"
                    state.reconnecting -> "服务重启时连接会暂时断开，正在自动检查恢复状态。"
                    else -> "更新任务已提交，可离开此页；重新进入会继续检查进度。"
                },
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        } else if (info != null) {
            val hint = when {
                !info.versionKnown -> "开发版本仅支持检查，无法在线升级。"
                !info.selfUpdate.enabled -> "当前部署未启用一键更新，可查看发布说明手动升级。"
                !state.admin -> "仅管理员可发起服务端更新。"
                else -> null
            }
            hint?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            OutlinedButton(
                onClick = { scope.launch { controller.refresh(force = true) } },
                enabled = !state.checking && !state.starting && !state.monitoring,
                modifier = Modifier.weight(1f),
            ) { Text(if (state.checking) "检查中…" else "检查更新") }
            if (state.admin && info?.selfUpdate?.enabled == true && info.versionKnown && info.updateAvailable) {
                Button(onClick = { confirm = true }, enabled = state.canStart, modifier = Modifier.weight(1f)) { Text("一键更新") }
            }
        }
        info?.releaseURL?.takeIf { it.startsWith("https://github.com/ttyob/velin-web-ssh/releases/") }?.let { releaseUrl ->
            TextButton(onClick = {
                runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(releaseUrl))) }
                    .onFailure { Toast.makeText(context, "无法打开发布页面", Toast.LENGTH_SHORT).show() }
            }) { Text("查看发布说明") }
        }
    }
    if (confirm) AlertDialog(
        onDismissRequest = { confirm = false },
        title = { Text("确认更新服务端") },
        text = { Text("将 $serverUrl 升级到 ${info?.latestVersion.orEmpty()}？服务会短暂重启，现有连接会暂时断开。") },
        confirmButton = {
            TextButton(enabled = state.canStart, onClick = { confirm = false; scope.launch { controller.requestUpdate() } }) { Text("开始更新") }
        },
        dismissButton = { TextButton(onClick = { confirm = false }) { Text("取消") } },
    )
}

@Composable
private fun VersionRow(label: String, value: String) {
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(label, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Spacer(Modifier.weight(1f))
        Text(value, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium)
    }
}
