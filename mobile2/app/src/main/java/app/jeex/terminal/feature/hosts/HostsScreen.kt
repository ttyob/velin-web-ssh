package app.jeex.terminal.feature.hosts

import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.CreateSessionRequest
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.EmptyBlock
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HostsScreen(
    api: JeexApi,
    onOpenSession: (SessionRecord) -> Unit,
    onOpenFiles: (String, String, String?) -> Unit,
) {
    var hosts by remember { mutableStateOf<List<Host>>(emptyList()) }
    var loading by remember { mutableStateOf(true) }
    var refreshing by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var actionError by remember { mutableStateOf<String?>(null) }
    var busyHost by remember { mutableStateOf<String?>(null) }
    var opening by remember { mutableStateOf<Host?>(null) }
    val scope = rememberCoroutineScope()

    suspend fun load(initial: Boolean) {
        if (initial) loading = true else refreshing = true
        try {
            hosts = api.hosts().sortedWith(
                compareBy<Host> { it.sortOrder }.thenBy { it.name.ifBlank { it.address } },
            )
            error = null
        } catch (failure: Exception) {
            error = failure.message ?: "读取主机失败"
        } finally {
            loading = false
            refreshing = false
        }
    }

    LaunchedEffect(Unit) { load(initial = true) }

    var group by remember { mutableStateOf("") }
    val groups = remember(hosts) {
        hosts.mapNotNull { it.groupName.trim().ifBlank { null } }.distinct()
    }
    if (group.isNotEmpty() && group !in groups) group = ""
    val shown = remember(hosts, group) {
        if (group.isEmpty()) hosts else hosts.filter { it.groupName == group }
    }

    fun createSession(host: Host, mode: String) {
        if (busyHost != null) return
        opening = null
        scope.launch {
            busyHost = host.id
            try {
                val session = api.createSession(
                    CreateSessionRequest(
                        hostId = host.id,
                        name = host.name.ifBlank { host.address },
                        sessionMode = mode,
                    ),
                )
                onOpenSession(session)
            } catch (failure: Exception) {
                actionError = failure.message ?: "创建会话失败"
            } finally {
                busyHost = null
            }
        }
    }

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        topBar = {
            TopAppBar(
                title = {
                    Column {
                        Text("主机")
                        Text(
                            text = if (hosts.isEmpty()) "SSH 与远程桌面" else hosts.size.toString() + " 台主机",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                },
                actions = {
                    IconButton(onClick = { scope.launch { load(initial = false) } }) {
                        Icon(Icons.Rounded.Refresh, contentDescription = "刷新")
                    }
                },
            )
        },
    ) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            when {
                loading -> LoadingBlock("正在读取主机")
                error != null && hosts.isEmpty() -> ErrorBlock(error.orEmpty()) {
                    scope.launch { load(initial = true) }
                }

                hosts.isEmpty() -> EmptyBlock("没有主机", "请先在网页端添加 SSH 主机")
                else -> Column(Modifier.fillMaxSize()) {
                    if (groups.isNotEmpty()) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState())
                                .padding(horizontal = 12.dp, vertical = 4.dp),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            FilterChip(
                                selected = group.isEmpty(),
                                onClick = { group = "" },
                                label = { Text("全部") },
                            )
                            groups.forEach { name ->
                                FilterChip(
                                    selected = group == name,
                                    onClick = { group = name },
                                    label = { Text(name) },
                                )
                            }
                        }
                    }
                    PullToRefreshBox(
                        isRefreshing = refreshing,
                        onRefresh = { scope.launch { load(initial = false) } },
                        modifier = Modifier.fillMaxSize(),
                    ) {
                    LazyColumn(
                        modifier = Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        items(shown, key = { it.id }) { host ->
                            HostCard(
                                host = host,
                                busy = busyHost == host.id,
                                onOpen = { opening = host },
                                onFiles = {
                                    onOpenFiles(
                                        host.id,
                                        host.name.ifBlank { host.address },
                                        null,
                                    )
                                },
                            )
                        }
                    }
                    }
                }
            }
        }
    }

    opening?.let { host ->
        var mode by remember(host.id) {
            mutableStateOf(host.sessionMode.ifBlank { "tmux" })
        }
        AlertDialog(
            onDismissRequest = { if (busyHost == null) opening = null },
            title = { Text(host.name.ifBlank { host.address }) },
            text = {
                Column {
                    Text(
                        text = host.displayTarget,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Row(
                        modifier = Modifier.padding(top = 14.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        FilterChip(
                            selected = mode == "tmux",
                            onClick = { mode = "tmux" },
                            label = { Text("tmux 可恢复") },
                        )
                        FilterChip(
                            selected = mode == "normal",
                            onClick = { mode = "normal" },
                            label = { Text("普通") },
                        )
                    }
                }
            },
            confirmButton = {
                TextButton(
                    enabled = busyHost == null,
                    onClick = { createSession(host, mode) },
                ) { Text(if (busyHost == host.id) "连接中…" else "打开") }
            },
            dismissButton = {
                TextButton(onClick = { opening = null }) { Text("取消") }
            },
        )
    }

    actionError?.let { message ->
        AlertDialog(
            onDismissRequest = { actionError = null },
            title = { Text("无法打开主机") },
            text = { Text(message) },
            confirmButton = { TextButton(onClick = { actionError = null }) { Text("知道了") } },
        )
    }
}

@Composable
private fun HostCard(
    host: Host,
    busy: Boolean,
    onOpen: () -> Unit,
    onFiles: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth().clickable(enabled = !busy, onClick = onOpen),
    ) {
        Column(Modifier.padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Surface(
                    color = MaterialTheme.colorScheme.primaryContainer,
                    shape = CircleShape,
                    modifier = Modifier.size(38.dp),
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(
                            Icons.Rounded.Dns,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.onPrimaryContainer,
                        )
                    }
                }
                Column(Modifier.weight(1f).padding(start = 12.dp)) {
                    Text(
                        text = host.name.ifBlank { host.address },
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = host.displayTarget,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (busy) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(20.dp),
                        strokeWidth = 2.dp,
                    )
                }
            }
            Row(
                modifier = Modifier.padding(top = 10.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (host.protocol.isNotBlank()) Tag(host.protocol.uppercase())
                if (host.groupName.isNotBlank()) Tag(host.groupName)
                if (host.sessionMode.isNotBlank()) Tag(host.sessionMode)
            }
            Row(
                modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
                horizontalArrangement = Arrangement.End,
            ) {
                TextButton(onClick = onFiles) {
                    Icon(Icons.Rounded.Folder, contentDescription = null, modifier = Modifier.size(18.dp))
                    Text("文件", modifier = Modifier.padding(start = 4.dp))
                }
                TextButton(onClick = onOpen, enabled = !busy) {
                    Icon(Icons.Rounded.PlayArrow, contentDescription = null, modifier = Modifier.size(18.dp))
                    Text("打开", modifier = Modifier.padding(start = 4.dp))
                }
            }
        }
    }
}

@Composable
private fun Tag(text: String) {
    Surface(
        color = MaterialTheme.colorScheme.secondaryContainer,
        shape = RoundedCornerShape(6.dp),
    ) {
        Text(
            text = text,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSecondaryContainer,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
        )
    }
}
