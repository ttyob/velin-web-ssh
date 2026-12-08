package app.jeex.terminal.feature.hosts

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.widget.Toast
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.DesktopWindows
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.ScreenShare
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PlainTooltip
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TooltipBox
import androidx.compose.material3.TooltipDefaults
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberTooltipState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.model.CreateSessionRequest
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.EmptyBlock
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import app.jeex.terminal.ui.theme.LocalAppBackground
import kotlinx.coroutines.launch

private val VncLightColor = Color(0xFF0284C7)
private val VncDarkColor = Color(0xFF38BDF8)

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
    var searching by remember { mutableStateOf(false) }
    var query by remember { mutableStateOf("") }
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
    val shown = remember(hosts, group, query) {
        val byGroup = if (group.isEmpty()) hosts else hosts.filter { it.groupName == group }
        val q = query.trim().lowercase()
        if (q.isEmpty()) {
            byGroup
        } else {
            byGroup.filter { host ->
                host.name.lowercase().contains(q) ||
                    host.address.lowercase().contains(q) ||
                    host.username.lowercase().contains(q) ||
                    host.groupName.lowercase().contains(q) ||
                    host.tags.lowercase().contains(q)
            }
        }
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

    val hasBg = LocalAppBackground.current.hasImage
    val containerBg = if (hasBg) Color.Transparent else MaterialTheme.colorScheme.background

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        containerColor = containerBg,
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = containerBg,
                ),
                title = {
                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            text = "主机",
                            style = MaterialTheme.typography.titleLarge,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = when {
                                hosts.isEmpty() -> "SSH 与远程桌面"
                                query.isNotBlank() || group.isNotEmpty() ->
                                    "显示 ${shown.size} / ${hosts.size} 台主机"
                                else -> "${hosts.size} 台主机"
                            },
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                },
                actions = {
                    if (hosts.isNotEmpty()) {
                        Surface(
                            onClick = {
                                if (searching) {
                                    searching = false
                                    query = ""
                                } else {
                                    searching = true
                                }
                            },
                            shape = RoundedCornerShape(12.dp),
                            color = if (searching) {
                                MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
                            } else {
                                MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.65f)
                            },
                            contentColor = if (searching) {
                                MaterialTheme.colorScheme.primary
                            } else {
                                MaterialTheme.colorScheme.onSurfaceVariant
                            },
                            modifier = Modifier.padding(end = 12.dp).size(36.dp),
                        ) {
                            Box(contentAlignment = Alignment.Center) {
                                Icon(
                                    imageVector = if (searching) Icons.Rounded.Close else Icons.Rounded.Search,
                                    contentDescription = if (searching) "关闭搜索" else "搜索主机",
                                    modifier = Modifier.size(19.dp),
                                )
                            }
                        }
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
                    if (searching) {
                        HostSearchBar(
                            query = query,
                            onQueryChange = { query = it },
                            modifier = Modifier.padding(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 6.dp),
                        )
                    }
                    if (groups.isNotEmpty()) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState())
                                .padding(horizontal = 14.dp, vertical = 6.dp),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            GroupPill(
                                label = "全部",
                                selected = group.isEmpty(),
                                onClick = { group = "" },
                            )
                            groups.forEach { name ->
                                GroupPill(
                                    label = name,
                                    selected = group == name,
                                    onClick = { group = name },
                                )
                            }
                        }
                    }
                    PullToRefreshBox(
                        isRefreshing = refreshing,
                        onRefresh = { scope.launch { load(initial = false) } },
                        modifier = Modifier.fillMaxSize(),
                    ) {
                        if (shown.isEmpty()) {
                            EmptyBlock("没有匹配的主机", "尝试调整搜索关键词或切换分组")
                        } else {
                            LazyColumn(
                                modifier = Modifier.fillMaxSize(),
                                contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 6.dp, bottom = 16.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                items(shown, key = { it.id }) { host ->
                                    HostCard(
                                        host = host,
                                        showGroupBadge = group.isEmpty() && host.groupName.isNotBlank(),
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
                        style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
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
private fun HostSearchBar(
    query: String,
    onQueryChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val isLight = MaterialTheme.colorScheme.background.luminance() > 0.5f
    Surface(
        modifier = modifier.fillMaxWidth().height(40.dp),
        shape = RoundedCornerShape(12.dp),
        color = if (isLight) {
            MaterialTheme.colorScheme.surfaceContainerLowest
        } else {
            MaterialTheme.colorScheme.surfaceContainerLow
        },
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f)),
    ) {
        Row(
            modifier = Modifier.fillMaxSize().padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = Icons.Rounded.Search,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(18.dp),
            )
            Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                if (query.isEmpty()) {
                    Text(
                        text = "搜索主机名、地址、用户名或分组…",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                BasicTextField(
                    value = query,
                    onValueChange = onQueryChange,
                    singleLine = true,
                    textStyle = MaterialTheme.typography.bodyMedium.copy(
                        color = MaterialTheme.colorScheme.onSurface,
                    ),
                    cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (query.isNotEmpty()) {
                IconButton(
                    onClick = { onQueryChange("") },
                    modifier = Modifier.size(24.dp),
                ) {
                    Icon(
                        imageVector = Icons.Rounded.Close,
                        contentDescription = "清空",
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun GroupPill(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val isLight = MaterialTheme.colorScheme.background.luminance() > 0.5f
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(50),
        color = if (selected) {
            MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
        } else if (isLight) {
            MaterialTheme.colorScheme.surfaceContainerLowest
        } else {
            MaterialTheme.colorScheme.surfaceContainerLow
        },
        border = BorderStroke(
            width = 1.dp,
            color = if (selected) {
                MaterialTheme.colorScheme.primary.copy(alpha = 0.35f)
            } else {
                MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)
            },
        ),
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
            color = if (selected) {
                MaterialTheme.colorScheme.primary
            } else {
                MaterialTheme.colorScheme.onSurfaceVariant
            },
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
        )
    }
}

@Composable
private fun HostCard(
    host: Host,
    showGroupBadge: Boolean,
    busy: Boolean,
    onOpen: () -> Unit,
    onFiles: () -> Unit,
) {
    val context = LocalContext.current
    var menu by remember(host.id) { mutableStateOf(false) }
    val isLight = MaterialTheme.colorScheme.background.luminance() > 0.5f
    val hasBg = LocalAppBackground.current.hasImage
    val baseCardColor = if (isLight) {
        MaterialTheme.colorScheme.surfaceContainerLowest
    } else {
        MaterialTheme.colorScheme.surfaceContainerLow
    }
    val cardColor = if (hasBg) baseCardColor.copy(alpha = 0.88f) else baseCardColor
    val protocol = host.protocol.ifBlank { "ssh" }.lowercase()
    val protocolColor = when (protocol) {
        "rdp" -> MaterialTheme.colorScheme.tertiary
        "vnc" -> if (isLight) VncLightColor else VncDarkColor
        else -> MaterialTheme.colorScheme.primary
    }
    val protocolIcon = when (protocol) {
        "rdp" -> Icons.Rounded.DesktopWindows
        "vnc" -> Icons.Rounded.ScreenShare
        else -> Icons.Rounded.Terminal
    }
    val defaultPort = when (protocol) {
        "rdp" -> 3389
        "vnc" -> 5900
        else -> 22
    }
    val address = if (host.address.contains(':') && !host.address.startsWith('[')) {
        "[${host.address}]"
    } else {
        host.address
    }
    val prefix = if (host.username.isBlank()) "" else "${host.username}@"
    val fullTarget = "$prefix$address:${host.port}"
    val displayTarget = if (host.port == defaultPort || host.port <= 0) {
        "$prefix$address"
    } else {
        fullTarget
    }

    Surface(
        onClick = onOpen,
        enabled = !busy,
        shape = RoundedCornerShape(14.dp),
        color = cardColor,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 14.dp, end = 8.dp, top = 12.dp, bottom = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                modifier = Modifier
                    .size(40.dp)
                    .background(
                        color = protocolColor.copy(alpha = 0.12f),
                        shape = RoundedCornerShape(12.dp),
                    ),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = protocolIcon,
                    contentDescription = null,
                    tint = protocolColor,
                    modifier = Modifier.size(20.dp),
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
                        text = host.name.ifBlank { host.address },
                        style = MaterialTheme.typography.titleSmall.copy(fontSize = 15.sp),
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    Surface(
                        shape = RoundedCornerShape(6.dp),
                        color = protocolColor.copy(alpha = 0.12f),
                    ) {
                        Text(
                            text = protocol.uppercase(),
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontSize = 10.sp,
                                lineHeight = 12.sp,
                            ),
                            fontWeight = FontWeight.SemiBold,
                            color = protocolColor,
                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                        )
                    }
                }

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = displayTarget,
                        style = MaterialTheme.typography.bodySmall.copy(
                            fontFamily = FontFamily.Monospace,
                            fontSize = 12.sp,
                        ),
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (showGroupBadge) {
                        Surface(
                            shape = RoundedCornerShape(5.dp),
                            color = MaterialTheme.colorScheme.surfaceContainerHigh,
                        ) {
                            Text(
                                text = host.groupName,
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontSize = 10.sp,
                                    lineHeight = 12.sp,
                                ),
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                            )
                        }
                    }
                }
            }

            HostFilesButton(enabled = !busy, onClick = onFiles)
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
                            contentDescription = "更多主机操作",
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }
                DropdownMenu(expanded = menu && !busy, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(
                        text = { Text("连接选项") },
                        leadingIcon = { Icon(Icons.Rounded.Terminal, contentDescription = null) },
                        onClick = { menu = false; onOpen() },
                    )
                    DropdownMenuItem(
                        text = { Text("文件管理") },
                        leadingIcon = { Icon(Icons.Rounded.Folder, contentDescription = null) },
                        onClick = { menu = false; onFiles() },
                    )
                    DropdownMenuItem(
                        text = { Text("复制连接地址") },
                        leadingIcon = { Icon(Icons.Rounded.ContentCopy, contentDescription = null) },
                        onClick = {
                            menu = false
                            (context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager)
                                .setPrimaryClip(ClipData.newPlainText("host", fullTarget))
                            Toast.makeText(context, "已复制连接地址", Toast.LENGTH_SHORT).show()
                        },
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun HostFilesButton(
    enabled: Boolean,
    onClick: () -> Unit,
) {
    TooltipBox(
        positionProvider = TooltipDefaults.rememberPlainTooltipPositionProvider(),
        tooltip = { PlainTooltip { Text("文件管理") } },
        state = rememberTooltipState(),
    ) {
        Surface(
            onClick = onClick,
            enabled = enabled,
            shape = RoundedCornerShape(10.dp),
            color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.65f),
            contentColor = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.size(34.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                Icon(
                    imageVector = Icons.Rounded.Folder,
                    contentDescription = "文件管理",
                    modifier = Modifier.size(17.dp),
                )
            }
        }
    }
}
