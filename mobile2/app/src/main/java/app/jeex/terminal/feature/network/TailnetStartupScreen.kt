package app.jeex.terminal.feature.network

import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.ErrorOutline
import androidx.compose.material.icons.rounded.Hub
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.core.net.ServerProfile

@Composable
internal fun TailnetStartupGate(
    api: JeexApi,
    auth: AuthStore,
    onReady: () -> Unit,
    onSelectServer: (ServerProfile) -> Unit,
) {
    val context = LocalContext.current
    val profile = remember { auth.activeServer() }
    val servers = remember { auth.listServers() }
    var attempt by remember { mutableIntStateOf(0) }
    var state by remember { mutableStateOf(TailnetStartupState()) }
    LaunchedEffect(attempt) {
        state = TailnetStartupState()
        TailnetRuntime.ensureStarted(context, forceRestart = attempt > 0)
        connectTailnetWorkspace(
            serverId = auth.activeServerId(),
            statuses = TailnetRuntime.state,
            verifyServer = { api.checkConnection() },
            update = { state = it },
        )
        if (state.stage == TailnetStartupStage.Ready) onReady()
    }
    TailnetStartupScreen(
        serverName = profile?.displayName() ?: "当前服务器",
        serverAddress = profile?.displayAddress() ?: auth.serverUrl,
        serverId = profile?.id.orEmpty(),
        servers = servers,
        state = state,
        onRetry = { attempt++ },
        onSelectServer = onSelectServer,
        onAuthorize = {
            runCatching {
                context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(state.authUrl)))
            }.onFailure {
                state = state.copy(stage = TailnetStartupStage.Failed, error = "无法打开授权页面，请安装浏览器后重试")
            }
        },
    )
}

@Composable
internal fun TailnetStartupScreen(
    serverName: String,
    serverAddress: String,
    serverId: String,
    servers: List<ServerProfile>,
    state: TailnetStartupState,
    onRetry: () -> Unit,
    onSelectServer: (ServerProfile) -> Unit,
    onAuthorize: () -> Unit,
) {
    var choosingServer by remember { mutableStateOf(false) }
    val colors = MaterialTheme.colorScheme
    val failed = state.stage == TailnetStartupStage.Failed
    val authorizing = state.stage == TailnetStartupStage.Authorizing
    val accent = if (failed) colors.error else colors.primary
    val title = when {
        failed -> "连接暂时未能完成"
        authorizing -> "等待 Tailscale 授权"
        else -> "正在恢复连接"
    }
    val description = when (state.stage) {
        TailnetStartupStage.Initializing -> "正在初始化私有网络…"
        TailnetStartupStage.Connecting -> "正在安全连接你的 Tailscale 网络…"
        TailnetStartupStage.Authorizing -> "请在浏览器完成登录，返回后将继续连接"
        TailnetStartupStage.CheckingServer -> "私网已连接，正在确认服务器可用…"
        TailnetStartupStage.Ready -> "连接已就绪"
        TailnetStartupStage.Failed -> state.error
    }
    // An opaque base and deferred workspace composition hide all transient
    // offline errors, including on devices that do not support backdrop blur.
    Box(
        modifier = Modifier.fillMaxSize().background(
            Brush.verticalGradient(listOf(
                colors.primary.copy(alpha = 0.08f).compositeOver(colors.background),
                colors.background,
                colors.background,
            )),
        ).safeDrawingPadding().padding(horizontal = 24.dp),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            modifier = Modifier.widthIn(max = 392.dp).fillMaxWidth(),
            shape = RoundedCornerShape(28.dp),
            color = colors.surfaceContainerLow,
            border = BorderStroke(1.dp, colors.outlineVariant.copy(alpha = 0.6f)),
            shadowElevation = 10.dp,
        ) {
            Column(
                modifier = Modifier.verticalScroll(rememberScrollState()).padding(28.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                Text("私有网络连接", style = MaterialTheme.typography.labelLarge, color = colors.onSurfaceVariant)
                Box(Modifier.padding(vertical = 4.dp).size(88.dp), contentAlignment = Alignment.Center) {
                    Surface(shape = CircleShape, color = accent.copy(alpha = 0.1f), modifier = Modifier.size(66.dp)) {
                        Box(contentAlignment = Alignment.Center) {
                            Icon(
                                if (failed) Icons.Rounded.ErrorOutline else Icons.Rounded.Hub,
                                contentDescription = null,
                                modifier = Modifier.size(30.dp),
                                tint = accent,
                            )
                        }
                    }
                    if (!failed) CircularProgressIndicator(
                        modifier = Modifier.fillMaxSize(),
                        color = accent,
                        strokeWidth = 2.dp,
                        trackColor = accent.copy(alpha = 0.1f),
                    )
                }
                Text(title, fontSize = 22.sp, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
                Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(serverName, fontSize = 16.sp, fontWeight = FontWeight.Medium, maxLines = 2, overflow = TextOverflow.Ellipsis, textAlign = TextAlign.Center)
                    Text(serverAddress, fontSize = 14.sp, color = colors.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis, textAlign = TextAlign.Center)
                }
                if (!failed) StartupSteps(state.stage)
                Text(
                    description,
                    style = MaterialTheme.typography.bodyMedium,
                    color = if (failed) colors.error else colors.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (authorizing) Button(
                        onClick = onAuthorize,
                        modifier = Modifier.fillMaxWidth().heightIn(min = 46.dp),
                        shape = RoundedCornerShape(12.dp),
                    ) {
                        Icon(Icons.AutoMirrored.Rounded.OpenInNew, null, Modifier.padding(end = 8.dp).size(18.dp))
                        Text("打开 Tailscale 授权")
                    }
                    if (failed) Button(
                        onClick = onRetry,
                        modifier = Modifier.fillMaxWidth().heightIn(min = 46.dp),
                        shape = RoundedCornerShape(12.dp),
                    ) { Text("重新连接") }
                    OutlinedButton(
                        onClick = { choosingServer = true },
                        modifier = Modifier.fillMaxWidth().heightIn(min = 46.dp),
                        shape = RoundedCornerShape(12.dp),
                    ) { Text("切换服务器") }
                }
            }
        }
    }
    if (choosingServer) AlertDialog(
        onDismissRequest = { choosingServer = false },
        title = { Text("选择服务器") },
        text = {
            Column(Modifier.heightIn(max = 340.dp).verticalScroll(rememberScrollState())) {
                servers.forEachIndexed { index, server ->
                    if (index > 0) HorizontalDivider(color = colors.outlineVariant.copy(alpha = 0.5f))
                    val selected = server.id == serverId
                    Row(
                        Modifier.fillMaxWidth().clickable(enabled = !selected) {
                            choosingServer = false
                            onSelectServer(server)
                        }.padding(vertical = 14.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Icon(Icons.Rounded.Dns, null, tint = if (selected) colors.primary else colors.onSurfaceVariant)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                            Text(server.displayName(), fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(if (server.tailnet.enabled) "Tailscale 私网" else "直接连接", style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                        }
                        if (selected) Icon(Icons.Rounded.Check, "当前服务器", tint = colors.primary, modifier = Modifier.size(20.dp))
                    }
                }
                if (servers.size < 2) Text("暂无其他已保存的服务器", color = colors.onSurfaceVariant, modifier = Modifier.padding(top = 8.dp))
            }
        },
        confirmButton = { TextButton(onClick = { choosingServer = false }) { Text("取消") } },
    )
}

@Composable
private fun StartupSteps(stage: TailnetStartupStage) {
    val active = when (stage) {
        TailnetStartupStage.Initializing -> 0
        TailnetStartupStage.Connecting, TailnetStartupStage.Authorizing -> 1
        else -> 2
    }
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        listOf("初始化", "连接网络", "验证服务器").forEachIndexed { index, label ->
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(7.dp)) {
                Box(Modifier.fillMaxWidth().height(3.dp).background(
                    if (index <= active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant,
                    RoundedCornerShape(2.dp),
                ))
                Text(label, fontSize = 12.sp, color = if (index == active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}
