package app.jeex.terminal.feature.ai

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Bolt
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.PushPin
import androidx.compose.material.icons.rounded.SmartToy
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material.icons.rounded.StarBorder
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord

@Composable
internal fun AiSessionListScreen(
    listState: LazyListState,
    usableIds: Set<String>,
    sessions: List<SessionRecord>,
    hosts: List<Host>,
    entries: List<AiBinding>,
    states: Map<String, String>,
    detecting: Boolean,
    error: String?,
    onOpen: (String) -> Unit,
    onFavorite: (AiBinding) -> Unit,
    onPin: (AiBinding) -> Unit,
    onForget: (String) -> Unit,
) {
    var hostId by rememberSaveable { mutableStateOf("") }
    val activeIds = remember(sessions) { sessions.filter { it.isActive }.mapTo(HashSet()) { it.id } }
    val hostOptions = remember(hosts, entries) {
        val byId = hosts.associateBy { it.id }
        entries.distinctBy { it.hostId }.map { entry ->
            byId[entry.hostId] ?: Host(id = entry.hostId, name = entry.hostName)
        }
    }
    LaunchedEffect(hostOptions) { if (hostOptions.none { it.id == hostId }) hostId = "" }
    val visible = remember(entries, hostId) { entries.filter { hostId.isBlank() || it.hostId == hostId } }
    val firstUnavailable = remember(visible, usableIds) { visible.firstOrNull { it.sessionId !in usableIds }?.sessionId }
    // Keep row callbacks stable when detection/monitor state updates the screen.
    val latestOpen by rememberUpdatedState(onOpen)
    val latestFavorite by rememberUpdatedState(onFavorite)
    val latestPin by rememberUpdatedState(onPin)
    val latestForget by rememberUpdatedState(onForget)
    val openEntry = remember { { id: String -> latestOpen(id) } }
    val favoriteEntry = remember { { entry: AiBinding -> latestFavorite(entry) } }
    val pinEntry = remember { { entry: AiBinding -> latestPin(entry) } }
    val forgetEntry = remember { { id: String -> latestForget(id) } }
    LazyColumn(
        state = listState,
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 28.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item(key = "summary") {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text("选择 AI 会话", style = MaterialTheme.typography.titleSmall)
                Spacer(Modifier.weight(1f))
                if (detecting) CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                Text("${usableIds.size} 个可进入", modifier = Modifier.padding(start = 8.dp),
                    style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (error != null) item(key = "error") {
            Text(error, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
        }
        if (hostOptions.size > 1) item(key = "hosts") {
            LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                item { FilterChip(selected = hostId.isBlank(), onClick = { hostId = "" }, label = { Text("全部主机") }) }
                items(hostOptions, key = { it.id }) { host ->
                    FilterChip(selected = host.id == hostId, onClick = { hostId = host.id },
                        label = { Text(host.name.ifBlank { host.address }.ifBlank { host.id }) })
                }
            }
        }
        if (visible.isEmpty()) item(key = "empty") {
            Column(Modifier.fillMaxWidth().padding(vertical = 24.dp)) {
                Text(if (detecting) "正在发现 AI 会话…" else "还没有发现 AI 会话", style = MaterialTheme.typography.titleSmall)
                Text("可以新建 AI 会话，或在已有终端启动 AI CLI 后刷新。", modifier = Modifier.padding(top = 6.dp),
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        items(visible, key = { it.sessionId }, contentType = { "ai-session" }) { entry ->
            val usable = entry.sessionId in usableIds
            val state = when {
                entry.sessionId !in activeIds -> "会话已结束"
                !usable -> if (detecting) "检测中" else "待连接"
                else -> aiSessionStateLabel(states[entry.sessionId].orEmpty(), true)
            }
            if (entry.sessionId == firstUnavailable) Text(
                "暂不可用的记录", style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 12.dp, bottom = 6.dp),
            )
            AiSessionRow(entry, entry.sessionId in activeIds, state, openEntry, favoriteEntry, pinEntry, forgetEntry)
        }
    }
}

@Composable
private fun AiSessionRow(
    entry: AiBinding,
    active: Boolean,
    state: String,
    onOpen: (String) -> Unit,
    onFavorite: (AiBinding) -> Unit,
    onPin: (AiBinding) -> Unit,
    onForget: (String) -> Unit,
) {
            Surface(
                modifier = Modifier.fillMaxWidth().clickable(enabled = active) { onOpen(entry.sessionId) },
                shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainerLow,
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = .45f)),
            ) {
                Column(Modifier.padding(horizontal = 14.dp, vertical = 10.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        AiBrandIcon(cli = entry.cli, size = 22.dp, color = toolColor(entry.cli))
                        Column(Modifier.weight(1f).padding(horizontal = 10.dp)) {
                            Text(entry.title, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(listOf(entry.hostName.ifBlank { entry.hostId }, aiToolName(entry.cli, entry.label)).filter { it.isNotBlank() }.joinToString(" · "),
                                style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        Text(state, style = MaterialTheme.typography.labelSmall,
                            color = if (state == "待确认") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    if (entry.directory.isNotBlank()) Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 6.dp)) {
                        Icon(Icons.Rounded.Folder, contentDescription = null, modifier = Modifier.size(12.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                        Text(entry.directory, modifier = Modifier.padding(start = 5.dp), maxLines = 1, overflow = TextOverflow.Ellipsis,
                            style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace), color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        IconButton(onClick = { onFavorite(entry) }) {
                            Icon(if (entry.favorite) Icons.Rounded.Star else Icons.Rounded.StarBorder,
                                contentDescription = if (entry.favorite) "取消收藏 ${entry.title}" else "收藏 ${entry.title}",
                                tint = if (entry.favorite) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.size(20.dp))
                        }
                        IconButton(onClick = { onPin(entry) }) {
                            Icon(Icons.Rounded.PushPin, contentDescription = if (entry.pinned) "取消置顶 ${entry.title}" else "置顶 ${entry.title}",
                                tint = if (entry.pinned) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.size(19.dp))
                        }
                        Spacer(Modifier.weight(1f))
                        if (active) TextButton(onClick = { onOpen(entry.sessionId) }) { Text("进入") }
                        else if (entry.favorite || entry.pinned || entry.lastUsedAt > 0)
                            TextButton(onClick = { onForget(entry.sessionId) }) { Text("移除记录") }
                    }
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
