package app.jeex.terminal.feature.hosts

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.widget.Toast
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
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
import androidx.compose.material.icons.automirrored.rounded.ScreenShare
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.DesktopWindows
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Memory
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.Language
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.NetworkCheck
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
import androidx.compose.material3.Scaffold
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
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.LifecycleStartEffect
import app.jeex.terminal.core.model.CreateSessionRequest
import app.jeex.terminal.core.model.Credential
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.model.WebService
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.feature.proxy.WebProxyListContent
import app.jeex.terminal.feature.proxy.WebServiceEditorDialog
import app.jeex.terminal.feature.proxy.openExternalUrl
import app.jeex.terminal.ui.EmptyBlock
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import app.jeex.terminal.ui.SyncStatusBar
import app.jeex.terminal.ui.theme.LocalAppBackground
import kotlinx.coroutines.launch

private val VncLightColor = Color(0xFF0284C7)
private val VncDarkColor = Color(0xFF38BDF8)

private enum class HostsSubTab(val label: String) {
    Hosts("主机"),
    Proxy("反向代理"),
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HostsScreen(
    api: JeexApi,
    active: Boolean = true,
    onOpenSession: (SessionRecord) -> Unit,
    onOpenFiles: (String, String, String?) -> Unit,
    onOpenWebProxy: (String, String) -> Unit,
) {
    val context = LocalContext.current
    val cache = remember(api, api.auth.serverUrl, api.auth.lastUsername) {
        HostsCache(
            context = context,
            json = api.json,
            scope = api.auth.serverUrl + "\u0000" + api.auth.lastUsername,
        )
    }
    val cached = remember(cache) { cache.load() }
    var subTab by remember { mutableStateOf(HostsSubTab.Hosts) }
    var hosts by remember(cache) { mutableStateOf(cached?.hosts.orEmpty()) }
    var credentials by remember { mutableStateOf<List<Credential>>(emptyList()) }
    var webServices by remember(cache) { mutableStateOf(cached?.webServices.orEmpty()) }
    var loading by remember(cache) { mutableStateOf(cached == null) }
    var refreshing by remember { mutableStateOf(false) }
    var syncing by remember { mutableStateOf(false) }
    var loadInFlight by remember { mutableStateOf(false) }
    var lastSyncedAt by remember(cache) { mutableStateOf(cached?.syncedAt ?: 0L) }
    var error by remember { mutableStateOf<String?>(null) }
    var actionError by remember { mutableStateOf<String?>(null) }
    var busyHost by remember { mutableStateOf<String?>(null) }
    var busyServiceId by remember { mutableStateOf<String?>(null) }
    var opening by remember { mutableStateOf<Host?>(null) }
    var creatingHost by remember { mutableStateOf(false) }
    var editingHost by remember { mutableStateOf<Host?>(null) }
    var monitoringHost by remember { mutableStateOf<Host?>(null) }
    var deletingHost by remember { mutableStateOf<Host?>(null) }
    var savingHost by remember { mutableStateOf(false) }
    var editingService by remember { mutableStateOf<WebService?>(null) }
    var creatingService by remember { mutableStateOf(false) }
    var deletingService by remember { mutableStateOf<WebService?>(null) }
    var savingService by remember { mutableStateOf(false) }
    var searching by remember { mutableStateOf(false) }
    var query by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()

    val hostsById = remember(hosts) { hosts.associateBy { it.id } }

    suspend fun load(initial: Boolean, silent: Boolean = false) {
        if (loadInFlight) return
        loadInFlight = true
        error = null
        if (initial) loading = true else if (silent) syncing = true else refreshing = true
        try {
            hosts = api.hosts().sortedWith(
                compareBy<Host> { it.sortOrder }.thenBy { it.name.ifBlank { it.address } },
            )
            webServices = runCatching { api.webServices() }.getOrDefault(webServices)
            credentials = runCatching { api.credentials() }.getOrDefault(credentials)
            error = null
            lastSyncedAt = System.currentTimeMillis()
            cache.save(HostsCacheSnapshot(hosts = hosts, webServices = webServices, syncedAt = lastSyncedAt))
        } catch (failure: Exception) {
            error = failure.message ?: "读取主机失败"
        } finally {
            loading = false
            refreshing = false
            syncing = false
            loadInFlight = false
        }
    }

    suspend fun loadWebServicesOnly() {
        error = null
        refreshing = true
        try {
            webServices = api.webServices()
            lastSyncedAt = System.currentTimeMillis()
            cache.save(HostsCacheSnapshot(hosts = hosts, webServices = webServices, syncedAt = lastSyncedAt))
        } catch (failure: Exception) {
            actionError = failure.message ?: "读取反向代理失败"
        } finally {
            refreshing = false
        }
    }

    LaunchedEffect(Unit) { load(initial = cached == null, silent = cached != null) }

    LifecycleStartEffect(active) {
        if (active && lastSyncedAt > 0L) scope.launch { load(initial = false, silent = true) }
        onStopOrDispose { }
    }

    val shownServices = remember(webServices, hostsById, query) {
        val q = query.trim().lowercase()
        if (q.isEmpty()) webServices else webServices.filter { s ->
            val hostName = hostsById[s.hostId]?.name.orEmpty().lowercase()
            s.name.lowercase().contains(q) ||
                s.targetURL.lowercase().contains(q) ||
                hostName.contains(q)
        }
    }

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
    val bgColor = MaterialTheme.colorScheme.background
    val isLight = remember(bgColor) { bgColor.luminance() > 0.5f }
    val containerBg = if (hasBg) Color.Transparent else bgColor
    val baseCardColor = if (isLight) {
        MaterialTheme.colorScheme.surfaceContainerLowest
    } else {
        MaterialTheme.colorScheme.surfaceContainerLow
    }
    val cardColor = if (hasBg) baseCardColor.copy(alpha = 0.88f) else baseCardColor
    val cardBorderColor = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)
    val filesBtnColor = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.65f)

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
                            text = if (subTab == HostsSubTab.Hosts) "主机" else "反向代理",
                            style = MaterialTheme.typography.titleLarge,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = if (subTab == HostsSubTab.Hosts) {
                                when {
                                    hosts.isEmpty() -> "SSH 与远程桌面"
                                    query.isNotBlank() || group.isNotEmpty() ->
                                        "显示 ${shown.size} / ${hosts.size} 台主机"
                                    else -> "${hosts.size} 台主机"
                                }
                            } else {
                                if (webServices.isEmpty()) "内网 Web 反向代理"
                                else "${shownServices.size} 个反代服务"
                            },
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                },
                actions = {
                    Row(
                        modifier = Modifier.padding(end = 12.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Surface(
                            onClick = {
                                if (subTab == HostsSubTab.Hosts) {
                                    creatingHost = true
                                } else {
                                    creatingService = true
                                }
                            },
                            shape = RoundedCornerShape(12.dp),
                            color = MaterialTheme.colorScheme.primary.copy(alpha = 0.14f),
                            contentColor = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.size(36.dp),
                        ) {
                            Box(contentAlignment = Alignment.Center) {
                                Icon(
                                    imageVector = Icons.Rounded.Add,
                                    contentDescription = if (subTab == HostsSubTab.Hosts) "添加主机" else "添加反向代理",
                                    modifier = Modifier.size(20.dp),
                                )
                            }
                        }
                        if (hosts.isNotEmpty() || webServices.isNotEmpty()) {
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
                                modifier = Modifier.size(36.dp),
                            ) {
                                Box(contentAlignment = Alignment.Center) {
                                    Icon(
                                        imageVector = if (searching) Icons.Rounded.Close else Icons.Rounded.Search,
                                        contentDescription = if (searching) "关闭搜索" else "搜索",
                                        modifier = Modifier.size(19.dp),
                                    )
                                }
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
                error != null && hosts.isEmpty() && webServices.isEmpty() -> ErrorBlock(error.orEmpty()) {
                    scope.launch { load(initial = true) }
                }

                else -> Column(Modifier.fillMaxSize()) {
                    SyncStatusBar(
                        syncing = syncing,
                        lastSyncedAt = lastSyncedAt,
                        error = error.takeIf { hosts.isNotEmpty() || webServices.isNotEmpty() },
                        onRetry = { scope.launch { load(initial = false, silent = true) } },
                        modifier = Modifier.padding(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 6.dp),
                    )
                    // Sub-tab switcher: Hosts vs Reverse Proxy
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 6.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        HostsSubTabButton(
                            icon = Icons.Rounded.Dns,
                            label = "主机 (${hosts.size})",
                            selected = subTab == HostsSubTab.Hosts,
                            cardColor = cardColor,
                            borderColor = cardBorderColor,
                            onClick = { subTab = HostsSubTab.Hosts },
                            modifier = Modifier.weight(1f),
                        )
                        HostsSubTabButton(
                            icon = Icons.Rounded.Language,
                            label = "反向代理 (${webServices.size})",
                            selected = subTab == HostsSubTab.Proxy,
                            cardColor = cardColor,
                            borderColor = cardBorderColor,
                            onClick = { subTab = HostsSubTab.Proxy },
                            modifier = Modifier.weight(1f),
                        )
                    }

                    if (searching) {
                        HostSearchBar(
                            query = query,
                            onQueryChange = { query = it },
                            placeholder = if (subTab == HostsSubTab.Hosts) {
                                "搜索主机名、地址、用户名或分组…"
                            } else {
                                "搜索反代名称、目标地址或主机…"
                            },
                            modifier = Modifier.padding(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 6.dp),
                        )
                    }

                    if (subTab == HostsSubTab.Proxy) {
                        WebProxyListContent(
                            services = shownServices,
                            hostsById = hostsById,
                            refreshing = refreshing,
                            busyServiceId = busyServiceId,
                            isLight = isLight,
                            cardColor = cardColor,
                            borderColor = cardBorderColor,
                            actionBtnColor = filesBtnColor,
                            onRefresh = { scope.launch { loadWebServicesOnly() } },
                            onOpen = { service, external ->
                                if (busyServiceId != null) return@WebProxyListContent
                                scope.launch {
                                    busyServiceId = service.id
                                    try {
                                        val url = api.openWebService(service.id)
                                        if (external) {
                                            openExternalUrl(context, url)
                                        } else {
                                            onOpenWebProxy(service.name.ifBlank { service.targetURL }, url)
                                        }
                                    } catch (failure: Exception) {
                                        actionError = failure.message ?: "无法打开反向代理"
                                    } finally {
                                        busyServiceId = null
                                    }
                                }
                            },
                            onEdit = { editingService = it },
                            onDelete = { deletingService = it },
                        )
                    } else if (hosts.isEmpty()) {
                        EmptyBlock("没有主机", "请先在网页端添加 SSH 主机")
                    } else {
                        if (groups.isNotEmpty()) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .horizontalScroll(rememberScrollState())
                                    .padding(horizontal = 14.dp, vertical = 4.dp),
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
                                    items(shown, key = { it.id }, contentType = { "host" }) { host ->
                                        HostCard(
                                            host = host,
                                            showGroupBadge = group.isEmpty() && host.groupName.isNotBlank(),
                                            busy = busyHost == host.id,
                                            isLight = isLight,
                                            cardColor = cardColor,
                                            borderColor = cardBorderColor,
                                            filesBtnColor = filesBtnColor,
                                            onOpen = { opening = host },
                                            onFiles = {
                                                onOpenFiles(
                                                    host.id,
                                                    host.name.ifBlank { host.address },
                                                    null,
                                                )
                                            },
                                            onTest = {
                                                if (busyHost != null) return@HostCard
                                                scope.launch {
                                                    busyHost = host.id
                                                    try {
                                                        val res = api.testHost(host.id)
                                                        Toast.makeText(
                                                            context,
                                                            "连接成功 · ${res.latencyMs} ms",
                                                            Toast.LENGTH_SHORT,
                                                        ).show()
                                                    } catch (failure: Exception) {
                                                        actionError = failure.message ?: "连接测试失败"
                                                    } finally {
                                                        busyHost = null
                                                    }
                                                }
                                            },
                                            onMonitor = { monitoringHost = host },
                                            onEdit = { editingHost = host },
                                            onDelete = { deletingHost = host },
                                        )
                                    }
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

    monitoringHost?.let { host ->
        HostMonitorSheet(
            api = api,
            host = host,
            onDismiss = { monitoringHost = null },
        )
    }

    if (creatingHost || editingHost != null) {
        val current = editingHost
        HostEditorDialog(
            initial = current,
            existingGroups = groups,
            credentials = credentials,
            busy = savingHost,
            onDismiss = {
                creatingHost = false
                editingHost = null
            },
            onSave = { req ->
                scope.launch {
                    savingHost = true
                    try {
                        if (current == null) {
                            api.createHost(req)
                            Toast.makeText(context, "已添加主机", Toast.LENGTH_SHORT).show()
                        } else {
                            api.updateHost(current.id, req)
                            Toast.makeText(context, "已保存主机", Toast.LENGTH_SHORT).show()
                        }
                        creatingHost = false
                        editingHost = null
                        load(initial = false)
                    } catch (failure: Exception) {
                        actionError = failure.message ?: "保存主机失败"
                    } finally {
                        savingHost = false
                    }
                }
            },
        )
    }

    deletingHost?.let { target ->
        AlertDialog(
            onDismissRequest = { deletingHost = null },
            title = { Text("删除主机") },
            text = { Text("确定删除主机「${target.name.ifBlank { target.address }}」？") },
            confirmButton = {
                TextButton(
                    onClick = {
                        val id = target.id
                        deletingHost = null
                        scope.launch {
                            busyHost = id
                            try {
                                api.deleteHost(id)
                                Toast.makeText(context, "已删除主机", Toast.LENGTH_SHORT).show()
                                load(initial = false)
                            } catch (failure: Exception) {
                                actionError = failure.message ?: "删除主机失败"
                            } finally {
                                busyHost = null
                            }
                        }
                    },
                ) { Text("删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = {
                TextButton(onClick = { deletingHost = null }) { Text("取消") }
            },
        )
    }

    if (creatingService || editingService != null) {
        val current = editingService
        WebServiceEditorDialog(
            initial = current,
            hosts = hosts,
            busy = savingService,
            onDismiss = {
                creatingService = false
                editingService = null
            },
            onSave = { req ->
                scope.launch {
                    savingService = true
                    try {
                        if (current == null) {
                            api.createWebService(req)
                            Toast.makeText(context, "已添加反向代理", Toast.LENGTH_SHORT).show()
                        } else {
                            api.updateWebService(current.id, req)
                            Toast.makeText(context, "已保存修改", Toast.LENGTH_SHORT).show()
                        }
                        creatingService = false
                        editingService = null
                        webServices = api.webServices()
                    } catch (failure: Exception) {
                        actionError = failure.message ?: "保存反向代理失败"
                    } finally {
                        savingService = false
                    }
                }
            },
        )
    }

    deletingService?.let { service ->
        AlertDialog(
            onDismissRequest = { deletingService = null },
            title = { Text("删除反向代理") },
            text = { Text("确定删除「${service.name.ifBlank { service.targetURL }}」？") },
            confirmButton = {
                TextButton(
                    onClick = {
                        val targetId = service.id
                        deletingService = null
                        scope.launch {
                            busyServiceId = targetId
                            try {
                                api.deleteWebService(targetId)
                                webServices = api.webServices()
                                Toast.makeText(context, "已删除", Toast.LENGTH_SHORT).show()
                            } catch (failure: Exception) {
                                actionError = failure.message ?: "删除失败"
                            } finally {
                                busyServiceId = null
                            }
                        }
                    },
                ) { Text("删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = {
                TextButton(onClick = { deletingService = null }) { Text("取消") }
            },
        )
    }

    actionError?.let { message ->
        AlertDialog(
            onDismissRequest = { actionError = null },
            title = { Text("操作失败") },
            text = { Text(message) },
            confirmButton = { TextButton(onClick = { actionError = null }) { Text("知道了") } },
        )
    }
}

@Composable
private fun HostsSubTabButton(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    label: String,
    selected: Boolean,
    cardColor: Color,
    borderColor: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val shape = RoundedCornerShape(12.dp)
    val bg = if (selected) MaterialTheme.colorScheme.primary.copy(alpha = 0.14f) else cardColor
    val bd = if (selected) MaterialTheme.colorScheme.primary.copy(alpha = 0.4f) else borderColor
    val fg = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant
    Row(
        modifier = modifier
            .height(36.dp)
            .clip(shape)
            .background(bg)
            .border(1.dp, bd, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Center,
    ) {
        Icon(icon, contentDescription = null, tint = fg, modifier = Modifier.size(16.dp))
        Spacer(Modifier.width(6.dp))
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            color = fg,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun HostSearchBar(
    query: String,
    onQueryChange: (String) -> Unit,
    placeholder: String,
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
                        text = placeholder,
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

private val HostCardShape = RoundedCornerShape(14.dp)
private val HostIconShape = RoundedCornerShape(12.dp)
private val HostBadgeShape = RoundedCornerShape(6.dp)
private val HostGroupShape = RoundedCornerShape(5.dp)
private val HostActionShape = RoundedCornerShape(10.dp)

@Composable
private fun HostCard(
    host: Host,
    showGroupBadge: Boolean,
    busy: Boolean,
    isLight: Boolean,
    cardColor: Color,
    borderColor: Color,
    filesBtnColor: Color,
    onOpen: () -> Unit,
    onFiles: () -> Unit,
    onTest: () -> Unit,
    onMonitor: () -> Unit,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    val context = LocalContext.current
    var menu by remember(host.id) { mutableStateOf(false) }
    val protocol = host.protocol.ifBlank { "ssh" }.lowercase()
    val protocolColor = when (protocol) {
        "rdp" -> MaterialTheme.colorScheme.tertiary
        "vnc" -> if (isLight) VncLightColor else VncDarkColor
        else -> MaterialTheme.colorScheme.primary
    }
    val protocolIcon = when (protocol) {
        "rdp" -> Icons.Rounded.DesktopWindows
        "vnc" -> Icons.AutoMirrored.Rounded.ScreenShare
        else -> Icons.Rounded.Terminal
    }
    val (displayTarget, fullTarget) = remember(host.username, host.address, host.port, protocol) {
        val defaultPort = when (protocol) {
            "rdp" -> 3389
            "vnc" -> 5900
            else -> 22
        }
        val addr = if (host.address.contains(':') && !host.address.startsWith('[')) {
            "[${host.address}]"
        } else {
            host.address
        }
        val prefix = if (host.username.isBlank()) "" else "${host.username}@"
        val full = "$prefix$addr:${host.port}"
        val shown = if (host.port == defaultPort || host.port <= 0) "$prefix$addr" else full
        shown to full
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(HostCardShape)
            .background(cardColor)
            .border(1.dp, borderColor, HostCardShape)
            .clickable(enabled = !busy, onClick = onOpen)
            .padding(start = 14.dp, end = 8.dp, top = 12.dp, bottom = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(40.dp)
                .background(color = protocolColor.copy(alpha = 0.12f), shape = HostIconShape),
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
                Box(
                    modifier = Modifier
                        .background(protocolColor.copy(alpha = 0.12f), HostBadgeShape)
                        .padding(horizontal = 6.dp, vertical = 2.dp),
                ) {
                    Text(
                        text = protocol.uppercase(),
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontSize = 10.sp,
                            lineHeight = 12.sp,
                        ),
                        fontWeight = FontWeight.SemiBold,
                        color = protocolColor,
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
                    Box(
                        modifier = Modifier
                            .background(MaterialTheme.colorScheme.surfaceContainerHigh, HostGroupShape)
                            .padding(horizontal = 5.dp, vertical = 1.dp),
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
                        )
                    }
                }
            }
        }

        Box(
            modifier = Modifier
                .size(34.dp)
                .clip(HostActionShape)
                .background(filesBtnColor)
                .clickable(enabled = !busy, onClick = onFiles),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = Icons.Rounded.Folder,
                contentDescription = "文件管理",
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(17.dp),
            )
        }

        Spacer(Modifier.width(2.dp))

        Box(Modifier.size(36.dp), contentAlignment = Alignment.Center) {
            if (busy) {
                CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
            } else {
                Box(
                    modifier = Modifier
                        .size(36.dp)
                        .clip(HostActionShape)
                        .clickable { menu = true },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Rounded.MoreVert,
                        contentDescription = "更多主机操作",
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(20.dp),
                    )
                }
            }
            if (menu && !busy) {
                DropdownMenu(expanded = true, onDismissRequest = { menu = false }) {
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
                    if (protocol == "ssh") {
                        DropdownMenuItem(
                            text = { Text("资源监控") },
                            leadingIcon = { Icon(Icons.Rounded.Memory, contentDescription = null) },
                            onClick = { menu = false; onMonitor() },
                        )
                    }
                    DropdownMenuItem(
                        text = { Text("测试连通性") },
                        leadingIcon = { Icon(Icons.Rounded.NetworkCheck, contentDescription = null) },
                        onClick = { menu = false; onTest() },
                    )
                    DropdownMenuItem(
                        text = { Text("编辑主机") },
                        leadingIcon = { Icon(Icons.Rounded.Edit, contentDescription = null) },
                        onClick = { menu = false; onEdit() },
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
                    DropdownMenuItem(
                        text = { Text("删除主机", color = MaterialTheme.colorScheme.error) },
                        leadingIcon = {
                            Icon(Icons.Rounded.Delete, contentDescription = null, tint = MaterialTheme.colorScheme.error)
                        },
                        onClick = { menu = false; onDelete() },
                    )
                }
            }
        }
    }
}
