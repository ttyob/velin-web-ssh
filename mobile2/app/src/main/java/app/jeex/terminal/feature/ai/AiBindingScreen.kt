package app.jeex.terminal.feature.ai

import android.widget.Toast
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Bolt
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.SmartToy
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private sealed interface AiProbe {
    data object Loading : AiProbe
    data class Ready(val info: AiInfo) : AiProbe
    data class Failed(val message: String) : AiProbe
}

@Composable
internal fun AiBindingScreen(
    api: JeexApi,
    sessions: List<SessionRecord>,
    hosts: List<Host>,
    bindings: List<AiBinding>,
    initialHostId: String,
    refreshKey: Int,
    onOpen: (String) -> Unit,
    onBind: (SessionRecord, AiInfo) -> Unit,
    onUnbind: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val hostOptions = remember(hosts, sessions) {
        val byId = hosts.associateBy { it.id }
        sessions.map { it.hostId }.distinct().map { id ->
            byId[id] ?: Host(id = id, name = id)
        }
    }
    var hostId by rememberSaveable {
        mutableStateOf(initialHostId.ifBlank { hostOptions.firstOrNull()?.id.orEmpty() })
    }
    LaunchedEffect(hostOptions) {
        if (hostOptions.none { it.id == hostId }) {
            hostId = hostOptions.firstOrNull()?.id.orEmpty()
        }
    }

    val probes = remember { mutableStateMapOf<String, AiProbe>() }
    var bindingId by remember { mutableStateOf("") }
    val hostSessions = sessions.filter { it.hostId == hostId }
    val activeIds = sessions.mapTo(HashSet()) { it.id }

    LaunchedEffect(hostId, refreshKey, sessions) {
        hostSessions.forEach { probes[it.id] = AiProbe.Loading }
        coroutineScope {
            hostSessions.map { session ->
                async {
                    probes[session.id] = probeConversation(api, session.id)
                }
            }.awaitAll()
        }
    }

    fun bind(session: SessionRecord, known: AiInfo?) {
        if (bindingId.isNotBlank()) return
        bindingId = session.id
        scope.launch {
            var info = known
            if (info == null || info.cli.isBlank()) {
                info = runCatching { api.aiInfo(session.id) }.getOrNull()
            }
            if (info == null || info.cli.isBlank()) {
                // A server restart drops the in-memory terminal while tmux keeps
                // running; reattach once before giving up on this session.
                runCatching { api.restoreSession(session.id) }
                delay(250)
                info = runCatching { api.aiInfo(session.id) }.getOrNull()
            }
            if (info != null && info.cli.isNotBlank()) {
                probes[session.id] = AiProbe.Ready(info)
                onBind(session, info)
            } else {
                val message = info?.reason?.takeIf { it.isNotBlank() }
                    ?: "未检测到 AI CLI，请先在终端里启动 Codex、Claude Code 或 Antigravity"
                probes[session.id] = AiProbe.Failed(message)
                Toast.makeText(context, message, Toast.LENGTH_LONG).show()
            }
            bindingId = ""
        }
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 28.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        if (bindings.isNotEmpty()) {
            item(key = "bound-title") {
                SectionHeader("已绑定", "${bindings.size} 个会话")
            }
            items(bindings.sortedByDescending { it.lastUsedAt }, key = { "bound-" + it.sessionId }) { binding ->
                BoundRow(
                    binding = binding,
                    active = activeIds.contains(binding.sessionId),
                    onOpen = { onOpen(binding.sessionId) },
                    onUnbind = { onUnbind(binding.sessionId) },
                )
            }
            item(key = "bound-divider") {
                HorizontalDivider(
                    modifier = Modifier.padding(vertical = 10.dp),
                    color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.6f),
                )
            }
        }

        item(key = "bind-title") {
            SectionHeader("绑定会话", "选择正在运行 AI CLI 的终端")
        }

        if (hostOptions.isEmpty()) {
            item(key = "no-sessions") {
                Surface(
                    shape = RoundedCornerShape(16.dp),
                    color = MaterialTheme.colorScheme.surfaceContainerLow,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(20.dp)) {
                        Text("没有活跃会话", style = MaterialTheme.typography.titleSmall)
                        Text(
                            "先在会话页打开一个终端，再回来绑定。",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(top = 6.dp),
                        )
                    }
                }
            }
            return@LazyColumn
        }

        item(key = "hosts") {
            LazyRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                contentPadding = PaddingValues(vertical = 2.dp),
            ) {
                items(hostOptions, key = { it.id }) { host ->
                    val count = sessions.count { it.hostId == host.id }
                    FilterChip(
                        selected = host.id == hostId,
                        onClick = { hostId = host.id },
                        label = {
                            Text(
                                text = host.name.ifBlank { host.address }.ifBlank { "未知主机" } +
                                    " · " + count,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        },
                    )
                }
            }
        }

        if (hostSessions.isEmpty()) {
            item(key = "host-empty") {
                Text(
                    "这台主机没有活跃会话",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(vertical = 16.dp),
                )
            }
        }

        items(hostSessions, key = { it.id }) { session ->
            val probe = probes[session.id]
            val owner = hostOptions.firstOrNull { it.id == session.hostId }
            SessionBindCard(
                session = session,
                hostName = owner?.name.orEmpty(),
                hostAddress = owner?.address.orEmpty(),
                probe = probe,
                binding = bindingId == session.id,
                bound = bindings.any { it.sessionId == session.id },
                onBind = {
                    bind(session, (probe as? AiProbe.Ready)?.info)
                },
                onOpen = { onOpen(session.id) },
            )
        }
    }
}

@Composable
private fun SectionHeader(title: String, hint: String) {
    Row(
        modifier = Modifier.fillMaxWidth().padding(top = 4.dp, bottom = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, style = MaterialTheme.typography.titleSmall)
        Spacer(Modifier.weight(1f))
        Text(
            hint,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun BoundRow(
    binding: AiBinding,
    active: Boolean,
    onOpen: () -> Unit,
    onUnbind: () -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surfaceContainer,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
        modifier = Modifier.fillMaxWidth().clickable(enabled = active, onClick = onOpen),
    ) {
        Row(
            modifier = Modifier.padding(start = 12.dp, end = 4.dp, top = 10.dp, bottom = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ToolBadge(binding.cli)
            Column(Modifier.weight(1f).padding(horizontal = 10.dp)) {
                Text(
                    binding.title.ifBlank { "未命名会话" },
                    style = MaterialTheme.typography.bodyMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    listOf(
                        binding.hostName.ifBlank { binding.hostId },
                        aiToolName(binding.cli, binding.label),
                        if (active) "" else "会话已结束",
                    ).filter { it.isNotBlank() }.joinToString(" · "),
                    style = MaterialTheme.typography.labelSmall,
                    color = if (active) {
                        MaterialTheme.colorScheme.onSurfaceVariant
                    } else {
                        MaterialTheme.colorScheme.error
                    },
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            IconButton(onClick = onUnbind) {
                Icon(
                    Icons.Rounded.Close,
                    contentDescription = "解绑 " + binding.title,
                    modifier = Modifier.size(18.dp),
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Composable
private fun SessionBindCard(
    session: SessionRecord,
    hostName: String,
    hostAddress: String,
    probe: AiProbe?,
    binding: Boolean,
    bound: Boolean,
    onBind: () -> Unit,
    onOpen: () -> Unit,
) {
    val info = (probe as? AiProbe.Ready)?.info
    val failed = probe as? AiProbe.Failed
    val detected = info != null && info.cli.isNotBlank()
    val title = session.name.ifBlank { info?.label?.takeIf { it.isNotBlank() } ?: "未命名会话" }
    val directory = info?.directory?.takeIf { it.isNotBlank() }

    Surface(
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        border = BorderStroke(
            1.dp,
            if (detected) {
                toolColor(info?.cli.orEmpty()).copy(alpha = 0.35f)
            } else {
                MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)
            },
        ),
        modifier = Modifier.fillMaxWidth().clickable(enabled = !binding) {
            if (bound) onOpen() else onBind()
        },
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 13.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ToolBadge(info?.cli.orEmpty())
            Column(Modifier.weight(1f).padding(start = 12.dp, end = 8.dp)) {
                Text(
                    title,
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    // The session name often repeats the host name; show the
                    // address in that case instead of the same word twice.
                    if (hostName.isNotBlank() && hostName != title) {
                        hostName
                    } else {
                        hostAddress.ifBlank { session.hostId }
                    },
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(top = 2.dp),
                )
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.padding(top = 4.dp),
                ) {
                    if (detected) {
                        Text(
                            aiToolName(info?.cli.orEmpty(), info?.label.orEmpty()),
                            style = MaterialTheme.typography.labelMedium,
                            color = toolColor(info?.cli.orEmpty()),
                            maxLines = 1,
                        )
                        if (info?.available != true) {
                            Text(
                                " · 仅绑定",
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    } else {
                        Text(
                            when (probe) {
                                is AiProbe.Loading, null -> "正在检测 AI 进程…"
                                is AiProbe.Failed -> failed?.message.orEmpty()
                                else -> "未检测到 AI 进程"
                            },
                            style = MaterialTheme.typography.labelSmall,
                            color = if (failed != null) {
                                MaterialTheme.colorScheme.error
                            } else {
                                MaterialTheme.colorScheme.onSurfaceVariant
                            },
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                if (directory != null) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.padding(top = 3.dp),
                    ) {
                        Icon(
                            Icons.Rounded.Folder,
                            contentDescription = null,
                            modifier = Modifier.size(12.dp),
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Text(
                            directory,
                            style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.padding(start = 4.dp),
                        )
                    }
                }
            }
            when {
                bound -> TextButton(onClick = onOpen) { Text("进入") }
                binding -> CircularProgressIndicator(
                    modifier = Modifier.size(20.dp),
                    strokeWidth = 2.dp,
                )
                detected -> TextButton(onClick = onBind) { Text("绑定") }
                failed != null -> TextButton(onClick = onBind) { Text("重试") }
                else -> CircularProgressIndicator(
                    modifier = Modifier.size(16.dp),
                    strokeWidth = 2.dp,
                )
            }
        }
    }
}

@Composable
private fun ToolBadge(cli: String) {
    val color = toolColor(cli)
    Surface(color = color.copy(alpha = 0.14f), shape = RoundedCornerShape(11.dp)) {
        Box(
            modifier = Modifier.size(38.dp),
            contentAlignment = Alignment.Center,
        ) {
            AiBrandIcon(cli = cli, size = 20.dp, color = color)
        }
    }
}

@Composable
private fun toolColor(cli: String): Color = when (cli.lowercase()) {
    "codex" -> MaterialTheme.colorScheme.primary
    "claude" -> MaterialTheme.colorScheme.tertiary
    "agy", "antigravity" -> MaterialTheme.colorScheme.secondary
    else -> MaterialTheme.colorScheme.outline
}

internal fun aiToolIcon(cli: String): ImageVector = when (cli.lowercase()) {
    "codex" -> Icons.Rounded.Terminal
    "claude" -> Icons.Rounded.AutoAwesome
    "agy", "antigravity" -> Icons.Rounded.Bolt
    else -> Icons.Rounded.SmartToy
}

internal fun aiToolName(cli: String, label: String): String {
    if (label.isNotBlank()) return label
    return when (cli.lowercase()) {
        "codex" -> "OpenAI Codex"
        "claude" -> "Claude Code"
        "agy", "antigravity" -> "Antigravity"
        "opencode" -> "OpenCode"
        "gemini" -> "Gemini CLI"
        else -> cli.ifBlank { "AI 终端" }
    }
}

private suspend fun probeConversation(api: JeexApi, sessionId: String): AiProbe =
    try {
        val info = api.aiInfo(sessionId)
        if (info.cli.isBlank()) {
            AiProbe.Failed(info.reason.ifBlank { "未检测到 AI CLI" })
        } else {
            AiProbe.Ready(info)
        }
    } catch (failure: ApiException) {
        AiProbe.Failed(failure.message)
    } catch (failure: Exception) {
        AiProbe.Failed(failure.message ?: "检测失败")
    }
