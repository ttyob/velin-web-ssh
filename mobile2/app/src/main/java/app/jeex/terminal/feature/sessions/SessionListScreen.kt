package app.jeex.terminal.feature.sessions

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.DriveFileRenameOutline
import androidx.compose.material.icons.rounded.ErrorOutline
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.AssistChip
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.viewmodel.compose.viewModel
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.EmptyBlock
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import app.jeex.terminal.ui.SyncStatusBar
import app.jeex.terminal.ui.theme.LocalAppBackground
import java.time.Duration
import java.time.Instant
import java.time.OffsetDateTime

private val ActiveDotColor = Color(0xFF22C55E)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SessionListScreen(
    api: JeexApi,
    onOpenSession: (SessionRecord) -> Unit,
    onOpenFiles: (String, String, String?) -> Unit,
    onSignedOut: () -> Unit,
    onCreateAiSession: (() -> Unit)? = null,
    refreshKey: Int = 0,
    active: Boolean = true,
) {
    val context = LocalContext.current
    val cache = remember(api, api.auth.serverUrl, api.auth.lastUsername) {
        SessionListCache(
            context = context,
            json = api.json,
            scope = api.auth.serverUrl + "\u0000" + api.auth.lastUsername,
        )
    }
    val viewModel: SessionsViewModel = viewModel(
        key = api.auth.serverUrl + "\u0000" + api.auth.lastUsername,
        factory = SessionsViewModel.factory(api, cache),
    )
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val activeSessions = remember(state.sessions) {
        state.sessions.filter { it.isActive }.sortedByDescending { it.updatedAt }
    }
    val hostsById = remember(state.hosts) { state.hosts.associateBy { it.id } }

    var showCreate by remember { mutableStateOf(false) }
    var newSessionMenu by remember { mutableStateOf(false) }
    var renaming by remember { mutableStateOf<SessionRecord?>(null) }
    var disconnecting by remember { mutableStateOf<SessionRecord?>(null) }

    LaunchedEffect(refreshKey) {
        if (refreshKey > 0) viewModel.refresh(silent = state.sessions.isNotEmpty())
    }

    LifecycleStartEffect(active) {
        if (active) viewModel.refreshOnVisible()
        onStopOrDispose { }
    }

    LaunchedEffect(state.errorEvent) {
        if (state.errorEvent <= 0) return@LaunchedEffect
        val result = snackbar.showSnackbar(
            message = state.error ?: "刷新会话失败",
            actionLabel = "重试",
            withDismissAction = true,
            duration = SnackbarDuration.Long,
        )
        if (result == SnackbarResult.ActionPerformed) viewModel.refresh(silent = state.sessions.isNotEmpty())
    }

    LaunchedEffect(state.signedOut) {
        if (state.signedOut) {
            viewModel.signedOutHandled()
            onSignedOut()
        }
    }

    val hasBg = LocalAppBackground.current.hasImage
    val containerBg = if (hasBg) Color.Transparent else MaterialTheme.colorScheme.background

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        containerColor = containerBg,
        snackbarHost = { SnackbarHost(snackbar) },
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = containerBg,
                ),
                title = {
                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            text = "会话",
                            style = MaterialTheme.typography.titleLarge,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = "${activeSessions.size} 个活跃 · " +
                                viewModel.serverLabel.removePrefix("https://").removePrefix("http://"),
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                },
                actions = {
                    Box {
                    Surface(
                        onClick = { newSessionMenu = true },
                        shape = RoundedCornerShape(12.dp),
                        color = MaterialTheme.colorScheme.primary.copy(alpha = 0.12f),
                        contentColor = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.padding(end = 12.dp).size(36.dp),
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Icon(
                                Icons.Rounded.Add,
                                contentDescription = "新建会话",
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                    DropdownMenu(expanded = newSessionMenu, onDismissRequest = { newSessionMenu = false }) {
                        state.localTerminal?.takeIf { it.available }?.let { local ->
                            DropdownMenuItem(
                                text = { Column {
                                    Text("本地终端")
                                    Text("${if (local.container) "Jeex 容器内" else "Jeex 所在机器"} · ${local.platform} · ${local.shell}", style = MaterialTheme.typography.labelSmall)
                                } },
                                enabled = !state.creating,
                                onClick = {
                                    newSessionMenu = false
                                    viewModel.create("local", "", "normal") { onOpenSession(it) }
                                },
                            )
                        }
                        DropdownMenuItem(text = { Text("SSH 终端") }, onClick = { newSessionMenu = false; showCreate = true })
                        if (onCreateAiSession != null) {
                            DropdownMenuItem(text = { Text("AI 会话") }, onClick = { newSessionMenu = false; onCreateAiSession() })
                        }
                    }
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
                    Column(Modifier.fillMaxSize()) {
                        SyncStatusBar(
                            syncing = state.syncing,
                            lastSyncedAt = state.lastSyncedAt,
                            error = state.error,
                            onRetry = { viewModel.refresh(silent = state.sessions.isNotEmpty()) },
                            modifier = Modifier.padding(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 6.dp),
                        )
                        if (activeSessions.isEmpty()) {
                            EmptyBlock("没有会话", "点右上角新建一个 tmux 会话")
                        } else {
                            LazyColumn(
                                modifier = Modifier.fillMaxSize(),
                                contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 16.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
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
                }) { Text("断开", color = MaterialTheme.colorScheme.error) }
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
    val isLight = MaterialTheme.colorScheme.background.luminance() > 0.5f
    val hasBg = LocalAppBackground.current.hasImage
    val baseCardColor = if (isLight) {
        MaterialTheme.colorScheme.surfaceContainerLowest
    } else {
        MaterialTheme.colorScheme.surfaceContainerLow
    }
    val cardColor = if (hasBg) baseCardColor.copy(alpha = 0.88f) else baseCardColor
    val hasError = session.lastError.isNotBlank() && session.isActive
    val isTmux = session.sessionMode == "tmux"
    val accentColor = if (hasError) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary
    val statusDotColor = when {
        hasError -> MaterialTheme.colorScheme.error
        session.isActive -> ActiveDotColor
        else -> MaterialTheme.colorScheme.outlineVariant
    }
    val metaLine = remember(host?.name, session.remoteUser) {
        listOfNotNull(
            host?.name?.ifBlank { null },
            session.remoteUser.ifBlank { null },
        ).joinToString(" · ")
    }
    val relativeTime = remember(session.updatedAt) { formatRelativeTime(session.updatedAt) }

    Surface(
        onClick = onOpen,
        enabled = !busy,
        shape = RoundedCornerShape(14.dp),
        color = cardColor,
        border = BorderStroke(
            width = 1.dp,
            color = if (hasError) {
                MaterialTheme.colorScheme.error.copy(alpha = 0.35f)
            } else {
                MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)
            },
        ),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 14.dp, end = 8.dp, top = 12.dp, bottom = 12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                // 40dp icon badge with status indicator dot
                Box(modifier = Modifier.size(40.dp)) {
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .background(
                                color = accentColor.copy(alpha = 0.12f),
                                shape = RoundedCornerShape(12.dp),
                            ),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Terminal,
                            contentDescription = null,
                            tint = accentColor,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                    Box(
                        modifier = Modifier
                            .align(Alignment.BottomEnd)
                            .size(10.dp)
                            .background(statusDotColor, CircleShape)
                            .border(1.5.dp, cardColor, CircleShape),
                    )
                }

                Column(
                    modifier = Modifier
                        .weight(1f)
                        .padding(start = 12.dp, end = 6.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = session.name.ifBlank { "未命名会话" },
                            style = MaterialTheme.typography.titleSmall.copy(fontSize = 15.sp),
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        Surface(
                            shape = RoundedCornerShape(6.dp),
                            color = if (isTmux) {
                                MaterialTheme.colorScheme.primary.copy(alpha = 0.12f)
                            } else {
                                MaterialTheme.colorScheme.surfaceContainerHigh
                            },
                        ) {
                            Text(
                                text = if (session.hostId == "local") "本地" else if (isTmux) "tmux" else "普通",
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontSize = 10.sp,
                                    lineHeight = 12.sp,
                                ),
                                fontWeight = FontWeight.Medium,
                                color = if (isTmux) {
                                    MaterialTheme.colorScheme.primary
                                } else {
                                    MaterialTheme.colorScheme.onSurfaceVariant
                                },
                                modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                            )
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (metaLine.isNotEmpty()) {
                            Text(
                                text = metaLine,
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                        }
                        if (relativeTime.isNotEmpty()) {
                            if (metaLine.isNotEmpty()) {
                                Text(
                                    text = "·",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.6f),
                                )
                            }
                            Text(
                                text = relativeTime,
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.78f),
                                maxLines = 1,
                            )
                        }
                    }
                }

                // Quick actions
                Surface(
                    onClick = onFiles,
                    enabled = !busy && session.hostId != "local",
                    shape = RoundedCornerShape(10.dp),
                    color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.65f),
                    contentColor = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(34.dp),
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(
                            imageVector = Icons.Rounded.Folder,
                            contentDescription = "文件",
                            modifier = Modifier.size(17.dp),
                        )
                    }
                }

                Spacer(Modifier.width(2.dp))

                Box(Modifier.size(36.dp), contentAlignment = Alignment.Center) {
                    if (busy) {
                        CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                    } else {
                        IconButton(
                            onClick = { menu = true },
                            modifier = Modifier.size(36.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.MoreVert,
                                contentDescription = "更多",
                                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                    if (menu && !busy) {
                        DropdownMenu(expanded = true, onDismissRequest = { menu = false }) {
                        DropdownMenuItem(
                            text = { Text("打开终端") },
                            leadingIcon = { Icon(Icons.Rounded.Terminal, contentDescription = null) },
                            onClick = { menu = false; onOpen() },
                        )
                        DropdownMenuItem(
                            text = { Text("文件") },
                            leadingIcon = { Icon(Icons.Rounded.Folder, contentDescription = null) },
                            onClick = { menu = false; onFiles() },
                        )
                        DropdownMenuItem(
                            text = { Text("重命名") },
                            leadingIcon = { Icon(Icons.Rounded.DriveFileRenameOutline, contentDescription = null) },
                            onClick = { menu = false; onRename() },
                        )
                        DropdownMenuItem(
                            text = { Text("断开", color = MaterialTheme.colorScheme.error) },
                            leadingIcon = {
                                Icon(
                                    Icons.Rounded.Close,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.error,
                                )
                            },
                            onClick = { menu = false; onDisconnect() },
                        )
                    }
                    }
                }
            }

            if (hasError) {
                Surface(
                    shape = RoundedCornerShape(8.dp),
                    color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.55f),
                    modifier = Modifier.fillMaxWidth().padding(end = 6.dp),
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.ErrorOutline,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.error,
                            modifier = Modifier.size(14.dp),
                        )
                        Text(
                            text = session.lastError,
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onErrorContainer,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        }
    }
}

private fun formatRelativeTime(iso: String): String {
    if (iso.isBlank()) return ""
    val instant = runCatching { Instant.parse(iso) }.getOrNull()
        ?: runCatching { OffsetDateTime.parse(iso).toInstant() }.getOrNull()
        ?: return ""
    val seconds = Duration.between(instant, Instant.now()).seconds
    if (seconds < 0) return "刚刚"
    return when {
        seconds < 60 -> "刚刚"
        seconds < 3600 -> "${seconds / 60} 分钟前"
        seconds < 86400 -> "${seconds / 3600} 小时前"
        seconds < 86400 * 30 -> "${seconds / 86400} 天前"
        else -> "${seconds / (86400 * 30)} 个月前"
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
