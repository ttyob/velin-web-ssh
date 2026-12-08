package app.jeex.terminal.feature.sessions

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Card
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.EmptyBlock
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SessionListScreen(
    api: JeexApi,
    onOpenSession: (SessionRecord) -> Unit,
    onOpenFiles: (String, String, String?) -> Unit,
    onSignedOut: () -> Unit,
) {
    val viewModel: SessionsViewModel = viewModel(factory = SessionsViewModel.factory(api))
    val state by viewModel.state.collectAsStateWithLifecycle()
    val activeSessions = remember(state.sessions) {
        state.sessions.filter { it.isActive }.sortedByDescending { it.updatedAt }
    }
    val hostsById = remember(state.hosts) { state.hosts.associateBy { it.id } }

    var showCreate by remember { mutableStateOf(false) }
    var renaming by remember { mutableStateOf<SessionRecord?>(null) }
    var disconnecting by remember { mutableStateOf<SessionRecord?>(null) }

    LaunchedEffect(state.signedOut) {
        if (state.signedOut) {
            viewModel.signedOutHandled()
            onSignedOut()
        }
    }

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        topBar = {
            TopAppBar(
                title = {
                    Column {
                        Text("会话")
                        Text(
                            text = activeSessions.size.toString() + " 个活跃 · " +
                                viewModel.serverLabel.removePrefix("https://").removePrefix("http://"),
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                },
                actions = {
                    IconButton(onClick = { showCreate = true }) {
                        Icon(Icons.Rounded.Add, contentDescription = "新建会话")
                    }
                },
            )
        },
    ) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            when {
                state.loading -> LoadingBlock("正在读取会话")
                state.error != null && activeSessions.isEmpty() ->
                    ErrorBlock(state.error.orEmpty()) { viewModel.refresh(initial = true) }

                else -> PullToRefreshBox(
                    isRefreshing = state.refreshing,
                    onRefresh = { viewModel.refresh() },
                    modifier = Modifier.fillMaxSize(),
                ) {
                    if (activeSessions.isEmpty()) {
                        EmptyBlock("没有会话", "点右上角新建一个 tmux 会话")
                    } else {
                        LazyColumn(
                            modifier = Modifier.fillMaxSize(),
                            contentPadding = PaddingValues(start = 12.dp, end = 12.dp, top = 8.dp, bottom = 96.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            items(activeSessions, key = { it.id }) { session ->
                                val host = hostsById[session.hostId]
                                SessionCard(
                                    session = session,
                                    host = host,
                                    busy = state.busySessionId == session.id,
                                    onOpen = { onOpenSession(session) },
                                    onFiles = {
                                        onOpenFiles(
                                            session.hostId,
                                            host?.name.orEmpty(),
                                            session.id,
                                        )
                                    },
                                    onRename = { renaming = session },
                                    onDisconnect = { disconnecting = session },
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    if (showCreate) {
        CreateSessionDialog(
            hosts = state.hosts,
            busy = state.creating,
            onDismiss = { showCreate = false },
            onCreate = { hostId, name, mode ->
                viewModel.create(hostId, name, mode) { created ->
                    showCreate = false
                    onOpenSession(created)
                }
            },
        )
    }

    renaming?.let { session ->
        RenameDialog(
            initial = session.name,
            onDismiss = { renaming = null },
            onConfirm = { name ->
                viewModel.rename(session.id, name)
                renaming = null
            },
        )
    }

    disconnecting?.let { session ->
        AlertDialog(
            onDismissRequest = { disconnecting = null },
            title = { Text("断开会话") },
            text = { Text("将结束「" + session.name + "」并结束远端进程，确定继续？") },
            confirmButton = {
                TextButton(onClick = {
                    viewModel.terminate(session.id)
                    disconnecting = null
                }) { Text("断开") }
            },
            dismissButton = {
                TextButton(onClick = { disconnecting = null }) { Text("取消") }
            },
        )
    }
}

@Composable
private fun SessionCard(
    session: SessionRecord,
    host: Host?,
    busy: Boolean,
    onOpen: () -> Unit,
    onFiles: () -> Unit,
    onRename: () -> Unit,
    onDisconnect: () -> Unit,
) {
    var menu by remember { mutableStateOf(false) }
    Card(modifier = Modifier.fillMaxWidth().clickable(enabled = !busy, onClick = onOpen)) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(start = 16.dp, end = 4.dp, top = 12.dp, bottom = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                Modifier
                    .size(8.dp)
                    .background(
                        color = if (session.isActive) MaterialTheme.colorScheme.primary
                        else MaterialTheme.colorScheme.outlineVariant,
                        shape = CircleShape,
                    ),
            )
            Column(Modifier.weight(1f).padding(start = 12.dp)) {
                Text(
                    text = session.name.ifBlank { "未命名会话" },
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Medium,
                )
                Text(
                    text = listOfNotNull(
                        host?.name?.ifBlank { null },
                        session.remoteUser.ifBlank { null },
                        if (session.sessionMode == "tmux") "tmux" else "普通",
                    ).joinToString(" · "),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (session.lastError.isNotBlank() && session.isActive) {
                    Text(
                        text = session.lastError,
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.error,
                    )
                }
            }
            Box {
                IconButton(onClick = { menu = true }) {
                    Icon(Icons.Rounded.MoreVert, contentDescription = "更多")
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(text = { Text("打开终端") }, onClick = { menu = false; onOpen() })
                    DropdownMenuItem(text = { Text("文件") }, onClick = { menu = false; onFiles() })
                    DropdownMenuItem(text = { Text("重命名") }, onClick = { menu = false; onRename() })
                    DropdownMenuItem(text = { Text("断开") }, onClick = { menu = false; onDisconnect() })
                }
            }
        }
    }
}

@Composable
private fun CreateSessionDialog(
    hosts: List<Host>,
    busy: Boolean,
    onDismiss: () -> Unit,
    onCreate: (String, String, String) -> Unit,
) {
    var selected by remember { mutableStateOf(hosts.firstOrNull()) }
    var name by remember { mutableStateOf("") }
    var mode by remember { mutableStateOf("tmux") }
    var hostMenu by remember { mutableStateOf(false) }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("新建会话") },
        text = {
            Column {
                Box {
                    AssistChip(
                        onClick = { hostMenu = true },
                        label = { Text(selected?.let { it.name.ifBlank { it.address } } ?: "选择主机") },
                    )
                    DropdownMenu(expanded = hostMenu, onDismissRequest = { hostMenu = false }) {
                        hosts.forEach { host ->
                            DropdownMenuItem(
                                text = { Text(host.name.ifBlank { host.address }) },
                                onClick = { selected = host; hostMenu = false },
                            )
                        }
                    }
                }
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text("会话名称（可选）") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth().padding(top = 12.dp),
                )
                Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(selected = mode == "tmux", onClick = { mode = "tmux" }, label = { Text("tmux 可恢复") })
                    FilterChip(selected = mode == "normal", onClick = { mode = "normal" }, label = { Text("普通") })
                }
            }
        },
        confirmButton = {
            TextButton(
                enabled = selected != null && !busy,
                onClick = { selected?.let { onCreate(it.id, name.trim(), mode) } },
            ) { Text(if (busy) "创建中…" else "创建") }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("取消") } },
    )
}

@Composable
private fun RenameDialog(initial: String, onDismiss: () -> Unit, onConfirm: (String) -> Unit) {
    var value by remember { mutableStateOf(initial) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("重命名会话") },
        text = {
            OutlinedTextField(
                value = value,
                onValueChange = { value = it },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
        },
        confirmButton = {
            TextButton(
                enabled = value.isNotBlank(),
                onClick = { onConfirm(value.trim()) },
            ) { Text("保存") }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("取消") } },
    )
}
