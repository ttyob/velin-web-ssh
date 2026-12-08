package app.jeex.terminal.feature.ai

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.rounded.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.model.*
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.theme.LocalAppBackground
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private data class DirectoryNode(val path: String, val name: String, val depth: Int)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AiSessionCreateScreen(
    api: JeexApi,
    hosts: List<Host>,
    onBack: () -> Unit,
    onCreated: (SessionRecord, Host, AiInfo) -> Unit,
    onOpenTerminal: (SessionRecord) -> Unit,
) {
    val scope = rememberCoroutineScope()
    var step by remember { mutableIntStateOf(0) }
    var host by remember { mutableStateOf<Host?>(null) }
    var hostQuery by remember { mutableStateOf("") }
    var hostGroup by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var directory by remember { mutableStateOf("") }
    var root by remember { mutableStateOf("") }
    val children = remember { mutableStateMapOf<String, List<RemoteEntry>>() }
    val expanded = remember { mutableStateMapOf<String, Boolean>() }
    val pending = remember { mutableStateMapOf<String, Boolean>() }
    var tools by remember { mutableStateOf<List<AiLaunchTool>>(emptyList()) }
    var toolLoading by remember { mutableStateOf(false) }
    var toolError by remember { mutableStateOf<String?>(null) }
    var cli by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var progress by remember { mutableStateOf("") }
    var created by remember { mutableStateOf<SessionRecord?>(null) }
    var launchAttempted by remember { mutableStateOf(false) }
    var folderDialog by remember { mutableStateOf(false) }
    var folderName by remember { mutableStateOf("") }
    var reload by remember { mutableIntStateOf(0) }
    var toolReload by remember { mutableIntStateOf(0) }

    val sshHosts = remember(hosts) {
        hosts
            .filter { it.protocol.isBlank() || it.protocol.equals("ssh", ignoreCase = true) }
            .sortedWith(compareBy<Host> { it.sortOrder }.thenBy { it.name.ifBlank { it.address } })
    }
    val hostGroups = remember(sshHosts) {
        sshHosts.mapNotNull { it.groupName.trim().ifBlank { null } }.distinct()
    }
    if (hostGroup.isNotEmpty() && hostGroup !in hostGroups) hostGroup = ""
    val filteredHosts = remember(sshHosts, hostGroup, hostQuery) {
        val byGroup = if (hostGroup.isEmpty()) sshHosts else sshHosts.filter { it.groupName == hostGroup }
        val q = hostQuery.trim().lowercase()
        if (q.isEmpty()) byGroup else byGroup.filter { h ->
            h.name.lowercase().contains(q) ||
                h.address.lowercase().contains(q) ||
                h.username.lowercase().contains(q) ||
                h.groupName.lowercase().contains(q) ||
                h.tags.lowercase().contains(q)
        }
    }

    suspend fun listFolder(target: String, asRoot: Boolean = false) {
        val selected = host ?: return
        pending[target] = true
        try {
            val listing = api.sftpList(selected.id, target)
            if (host?.id != selected.id) return
            val actual = listing.path
            children[actual] = listing.entries.filter { it.directory && !it.symlink }.sortedBy { it.name.lowercase() }
            expanded[actual] = true
            if (asRoot) {
                root = actual
                directory = actual
            }
            error = null
        } finally {
            if (host?.id == selected.id) pending.remove(target)
        }
    }

    LaunchedEffect(host?.id, reload) {
        if (host == null) return@LaunchedEffect
        val target = root.ifBlank { host?.initialDirectory.orEmpty() }
        children.clear()
        expanded.clear()
        pending.clear()
        root = ""
        directory = ""
        try {
            listFolder(target, asRoot = true)
        } catch (failure: Exception) {
            if (failure is CancellationException) throw failure
            error = failure.message ?: "无法读取目录"
        }
    }
    LaunchedEffect(host?.id, toolReload) {
        val selected = host ?: return@LaunchedEffect
        tools = emptyList()
        cli = ""
        toolLoading = true
        toolError = null
        try {
            tools = api.aiLaunchTools(selected.id)
            cli = tools.firstOrNull { it.available }?.id.orEmpty()
        } catch (failure: Exception) {
            if (failure is CancellationException) throw failure
            toolError = if (failure is ApiException && failure.status == 404) {
                "服务端尚未支持创建 AI 会话，请更新服务端"
            } else failure.message ?: "检测失败"
        } finally {
            toolLoading = false
        }
    }

    fun back() {
        if (busy) return
        if (step > 0 && created == null) step-- else onBack()
    }
    BackHandler { back() }

    fun create() {
        val selectedHost = host ?: return
        if (busy || cli.isBlank()) return
        busy = true
        error = null
        scope.launch {
            try {
                progress = "正在创建会话…"
                var session = created ?: api.createSession(CreateSessionRequest(
                    hostId = selectedHost.id,
                    name = name.trim().ifBlank { selectedHost.name.ifBlank { selectedHost.address } },
                    sessionMode = "tmux",
                )).also { created = it }
                progress = "正在连接主机…"
                var attached = false
                for (attempt in 0 until 60) {
                    session = api.sessions().firstOrNull { it.id == session.id }
                        ?: throw IllegalStateException("新建会话已不存在")
                    created = session
                    if (session.status == "attached") { attached = true; break }
                    if (session.status in listOf("ended", "unreachable", "auth_required", "host_key_required")) {
                        throw IllegalStateException(session.lastError.ifBlank { "主机连接失败：" + session.status })
                    }
                    delay(500)
                }
                check(attached) { "连接超时，可打开终端检查后继续" }
                if (!launchAttempted) {
                    progress = "正在启动 Agent…"
                    launchAttempted = true
                    try {
                        api.aiLaunch(session.id, cli, directory)
                    } catch (failure: ApiException) {
                        if (failure.status in 400..499) launchAttempted = false
                        throw failure
                    }
                }
                progress = "正在确认 Agent 状态…"
                var info: AiInfo? = null
                for (attempt in 0 until 40) {
                    val detected = api.aiInfo(session.id)
                    if (detected.cli == cli && detected.available) { info = detected; break }
                    delay(500)
                }
                val ready = info ?: throw IllegalStateException("尚未检测到 Agent，请打开终端完成首次登录或确认提示，再检查状态")
                onCreated(session, selectedHost, ready)
            } catch (failure: Exception) {
                if (failure is CancellationException) throw failure
                error = failure.message ?: "创建失败"
            } finally {
                busy = false
                progress = ""
            }
        }
    }

    val nodes = buildList {
        fun append(target: String, label: String, depth: Int) {
            add(DirectoryNode(target, label, depth))
            if (expanded[target] == true) children[target].orEmpty().forEach {
                append(it.path, it.name, depth + 1)
            }
        }
        if (root.isNotBlank()) append(root, root, 0)
    }

    val isLight = MaterialTheme.colorScheme.background.luminance() > 0.5f
    val hasBg = LocalAppBackground.current.hasImage
    val containerBg = if (hasBg) Color.Transparent else MaterialTheme.colorScheme.background
    val baseCardColor = if (isLight) {
        MaterialTheme.colorScheme.surfaceContainerLowest
    } else {
        MaterialTheme.colorScheme.surfaceContainerLow
    }
    val cardColor = if (hasBg) baseCardColor.copy(alpha = 0.88f) else baseCardColor

    val titles = listOf("选择主机", "选择工作目录", "选择 Agent", "确认会话信息")
    Scaffold(
        containerColor = containerBg,
        topBar = {
            Column {
                TopAppBar(
                    colors = TopAppBarDefaults.topAppBarColors(containerColor = containerBg),
                    title = {
                        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            Text(
                                text = titles[step],
                                style = MaterialTheme.typography.titleLarge,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Text(
                                text = "新建 AI 对话 · 步骤 ${step + 1} / 4",
                                style = MaterialTheme.typography.labelMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    },
                    navigationIcon = {
                        IconButton(onClick = { back() }, enabled = !busy) {
                            Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回")
                        }
                    },
                )
                // 4-step segmented progress bar
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 4.dp),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    for (i in 0 until 4) {
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .height(3.dp)
                                .background(
                                    color = if (i <= step) {
                                        MaterialTheme.colorScheme.primary
                                    } else {
                                        MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)
                                    },
                                    shape = RoundedCornerShape(50),
                                ),
                        )
                    }
                }
            }
        },
        bottomBar = {
            if (step > 0) {
                Surface(
                    color = if (hasBg) cardColor else MaterialTheme.colorScheme.background,
                    border = BorderStroke(0.5.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f)),
                ) {
                    Column(
                        Modifier
                            .fillMaxWidth()
                            .navigationBarsPadding()
                            .imePadding()
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        if (error != null) {
                            Surface(
                                shape = RoundedCornerShape(10.dp),
                                color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.6f),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Icon(
                                        Icons.Rounded.ErrorOutline,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.error,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Text(
                                        text = error.orEmpty(),
                                        color = MaterialTheme.colorScheme.onErrorContainer,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                            }
                        }
                        if (created != null && !busy) {
                            OutlinedButton(
                                onClick = { onOpenTerminal(created!!) },
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.fillMaxWidth().height(42.dp),
                            ) {
                                Icon(Icons.Rounded.Terminal, contentDescription = null, modifier = Modifier.size(18.dp))
                                Spacer(Modifier.width(6.dp))
                                Text("打开已创建的终端")
                            }
                        }
                        Button(
                            onClick = { if (step == 3) create() else step++ },
                            enabled = !busy && when (step) {
                                1 -> directory.isNotBlank() && root.isNotBlank()
                                2 -> cli.isNotBlank() && !toolLoading
                                else -> name.isNotBlank()
                            },
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.fillMaxWidth().height(48.dp),
                        ) {
                            if (busy) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(18.dp),
                                    strokeWidth = 2.dp,
                                    color = MaterialTheme.colorScheme.onPrimary,
                                )
                                Spacer(Modifier.width(8.dp))
                            }
                            Text(
                                text = if (busy) progress
                                else if (step < 3) "下一步"
                                else if (launchAttempted) "检查启动状态"
                                else if (created != null) "继续启动"
                                else "创建并打开对话",
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }
            }
        },
    ) { padding ->
        LazyColumn(
            modifier = Modifier.fillMaxSize().padding(padding),
            contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 10.dp, bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            when (step) {
                0 -> {
                    if (sshHosts.isEmpty()) {
                        item {
                            Surface(
                                shape = RoundedCornerShape(14.dp),
                                color = cardColor,
                                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Column(
                                    modifier = Modifier.fillMaxWidth().padding(28.dp),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Icon(
                                        Icons.Rounded.Dns,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                        modifier = Modifier.size(32.dp),
                                    )
                                    Text("暂无可用的 SSH 主机", style = MaterialTheme.typography.titleSmall)
                                    Text(
                                        "请先在网页端添加 SSH 主机后再创建 AI 对话",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                        }
                    } else {
                        // Search bar for hosts
                        item(key = "host_search") {
                            Surface(
                                modifier = Modifier.fillMaxWidth().height(40.dp),
                                shape = RoundedCornerShape(12.dp),
                                color = cardColor,
                                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f)),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxSize().padding(horizontal = 12.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Icon(
                                        Icons.Rounded.Search,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                        modifier = Modifier.size(18.dp),
                                    )
                                    Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                                        if (hostQuery.isEmpty()) {
                                            Text(
                                                text = "搜索主机名、地址或分组…",
                                                style = MaterialTheme.typography.bodySmall,
                                                color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                                                maxLines = 1,
                                            )
                                        }
                                        BasicTextField(
                                            value = hostQuery,
                                            onValueChange = { hostQuery = it },
                                            singleLine = true,
                                            textStyle = MaterialTheme.typography.bodyMedium.copy(
                                                color = MaterialTheme.colorScheme.onSurface,
                                            ),
                                            cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                                            modifier = Modifier.fillMaxWidth(),
                                        )
                                    }
                                    if (hostQuery.isNotEmpty()) {
                                        IconButton(
                                            onClick = { hostQuery = "" },
                                            modifier = Modifier.size(24.dp),
                                        ) {
                                            Icon(
                                                Icons.Rounded.Close,
                                                contentDescription = "清空",
                                                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                                modifier = Modifier.size(16.dp),
                                            )
                                        }
                                    }
                                }
                            }
                        }

                        if (hostGroups.isNotEmpty()) {
                            item(key = "host_groups") {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .horizontalScroll(rememberScrollState()),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    CreateGroupPill("全部", hostGroup.isEmpty(), cardColor) { hostGroup = "" }
                                    hostGroups.forEach { g ->
                                        CreateGroupPill(g, hostGroup == g, cardColor) { hostGroup = g }
                                    }
                                }
                            }
                        }

                        if (filteredHosts.isEmpty()) {
                            item {
                                Text(
                                    text = "没有匹配的主机",
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(vertical = 24.dp, horizontal = 4.dp),
                                )
                            }
                        } else {
                            items(filteredHosts, key = { it.id }) { option ->
                                val address = if (option.address.contains(':') && !option.address.startsWith('[')) {
                                    "[${option.address}]"
                                } else {
                                    option.address
                                }
                                val prefix = if (option.username.isBlank()) "" else "${option.username}@"
                                val targetText = if (option.port == 22 || option.port <= 0) {
                                    "$prefix$address"
                                } else {
                                    "$prefix$address:${option.port}"
                                }
                                Surface(
                                    onClick = {
                                        host = option
                                        root = ""
                                        directory = ""
                                        name = option.name.ifBlank { option.address }
                                        error = null
                                        step = 1
                                    },
                                    shape = RoundedCornerShape(14.dp),
                                    color = cardColor,
                                    border = BorderStroke(
                                        1.dp,
                                        MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f),
                                    ),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(horizontal = 14.dp, vertical = 12.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .size(40.dp)
                                                .background(
                                                    color = MaterialTheme.colorScheme.primary.copy(alpha = 0.12f),
                                                    shape = RoundedCornerShape(12.dp),
                                                ),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            Icon(
                                                imageVector = Icons.Rounded.Terminal,
                                                contentDescription = null,
                                                tint = MaterialTheme.colorScheme.primary,
                                                modifier = Modifier.size(20.dp),
                                            )
                                        }
                                        Column(
                                            modifier = Modifier
                                                .weight(1f)
                                                .padding(start = 12.dp, end = 8.dp),
                                            verticalArrangement = Arrangement.spacedBy(4.dp),
                                        ) {
                                            Row(
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                            ) {
                                                Text(
                                                    text = option.name.ifBlank { option.address },
                                                    style = MaterialTheme.typography.titleSmall.copy(fontSize = 15.sp),
                                                    fontWeight = FontWeight.SemiBold,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                    modifier = Modifier.weight(1f, fill = false),
                                                )
                                                if (hostGroup.isEmpty() && option.groupName.isNotBlank()) {
                                                    Surface(
                                                        shape = RoundedCornerShape(6.dp),
                                                        color = MaterialTheme.colorScheme.surfaceContainerHigh,
                                                    ) {
                                                        Text(
                                                            text = option.groupName,
                                                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.sp),
                                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                            maxLines = 1,
                                                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                                        )
                                                    }
                                                }
                                            }
                                            Text(
                                                text = targetText,
                                                style = MaterialTheme.typography.bodySmall.copy(
                                                    fontFamily = FontFamily.Monospace,
                                                    fontSize = 12.sp,
                                                ),
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                        Icon(
                                            imageVector = Icons.Rounded.ChevronRight,
                                            contentDescription = null,
                                            tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                                            modifier = Modifier.size(20.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }
                }

                1 -> {
                    item(key = "dir_toolbar") {
                        Surface(
                            shape = RoundedCornerShape(12.dp),
                            color = cardColor,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                IconButton(
                                    enabled = root.isNotBlank() && root != "/" && pending.isEmpty(),
                                    onClick = {
                                        scope.launch {
                                            try {
                                                listFolder(root.trimEnd('/').substringBeforeLast('/').ifBlank { "/" }, true)
                                            } catch (failure: Exception) {
                                                if (failure is CancellationException) throw failure
                                                error = failure.message
                                            }
                                        }
                                    },
                                    modifier = Modifier.size(36.dp),
                                ) { Icon(Icons.Rounded.ArrowUpward, "上一级", modifier = Modifier.size(18.dp)) }
                                Text(
                                    text = directory.ifBlank { "读取中…" },
                                    modifier = Modifier.weight(1f).padding(horizontal = 4.dp),
                                    style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                                    color = MaterialTheme.colorScheme.onSurface,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                IconButton(
                                    onClick = { reload++ },
                                    modifier = Modifier.size(36.dp),
                                ) { Icon(Icons.Rounded.Refresh, "刷新目录", modifier = Modifier.size(18.dp)) }
                                IconButton(
                                    enabled = directory.isNotBlank() && pending.isEmpty(),
                                    onClick = { folderName = ""; folderDialog = true },
                                    modifier = Modifier.size(36.dp),
                                ) { Icon(Icons.Rounded.CreateNewFolder, "新建目录", modifier = Modifier.size(18.dp)) }
                            }
                        }
                    }
                    if (pending.isNotEmpty()) {
                        item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
                    }
                    items(nodes, key = { it.path }) { node ->
                        val selected = directory == node.path
                        Surface(
                            onClick = { directory = node.path },
                            shape = RoundedCornerShape(12.dp),
                            color = if (selected) {
                                MaterialTheme.colorScheme.primary.copy(alpha = 0.12f)
                            } else {
                                cardColor
                            },
                            border = BorderStroke(
                                1.dp,
                                if (selected) {
                                    MaterialTheme.colorScheme.primary.copy(alpha = 0.4f)
                                } else {
                                    MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f)
                                },
                            ),
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = (node.depth.coerceAtMost(4) * 14).dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(start = 4.dp, end = 8.dp, top = 4.dp, bottom = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                IconButton(
                                    enabled = pending[node.path] != true,
                                    onClick = {
                                        if (expanded[node.path] == true) expanded[node.path] = false
                                        else scope.launch {
                                            try {
                                                listFolder(node.path)
                                            } catch (failure: Exception) {
                                                if (failure is CancellationException) throw failure
                                                error = failure.message
                                            }
                                        }
                                    },
                                    modifier = Modifier.size(34.dp),
                                ) {
                                    Icon(
                                        imageVector = if (expanded[node.path] == true) {
                                            Icons.Rounded.ExpandMore
                                        } else {
                                            Icons.Rounded.ChevronRight
                                        },
                                        contentDescription = "展开或收起目录",
                                        modifier = Modifier.size(18.dp),
                                    )
                                }
                                Icon(
                                    imageVector = Icons.Rounded.Folder,
                                    contentDescription = null,
                                    tint = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.secondary,
                                    modifier = Modifier.size(19.dp),
                                )
                                Text(
                                    text = node.name,
                                    style = MaterialTheme.typography.bodyMedium.copy(
                                        fontFamily = if (node.depth == 0) FontFamily.Monospace else FontFamily.Default,
                                    ),
                                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                    modifier = Modifier.weight(1f).padding(horizontal = 8.dp),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                RadioButton(selected = selected, onClick = { directory = node.path })
                            }
                        }
                    }
                }

                2 -> {
                    item(key = "agent_host_header") {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 2.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = "目标主机：${host?.name.orEmpty()}",
                                modifier = Modifier.weight(1f),
                                style = MaterialTheme.typography.labelLarge,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            TextButton(enabled = !toolLoading, onClick = { toolReload++ }) {
                                Icon(Icons.Rounded.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                                Spacer(Modifier.width(4.dp))
                                Text("重新检测")
                            }
                        }
                    }
                    if (toolLoading) item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
                    if (toolError != null) {
                        item {
                            Surface(
                                shape = RoundedCornerShape(12.dp),
                                color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.6f),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Column(Modifier.padding(14.dp)) {
                                    Text(toolError.orEmpty(), color = MaterialTheme.colorScheme.onErrorContainer, style = MaterialTheme.typography.bodySmall)
                                    TextButton(onClick = { toolReload++ }) { Text("重新检测") }
                                }
                            }
                        }
                    }
                    items(tools, key = { it.id }) { tool ->
                        val selected = cli == tool.id
                        Surface(
                            onClick = { if (tool.available) cli = tool.id },
                            enabled = tool.available,
                            shape = RoundedCornerShape(14.dp),
                            color = if (selected) {
                                MaterialTheme.colorScheme.primary.copy(alpha = 0.12f)
                            } else {
                                cardColor
                            },
                            border = BorderStroke(
                                width = if (selected) 1.5.dp else 1.dp,
                                color = if (selected) {
                                    MaterialTheme.colorScheme.primary
                                } else {
                                    MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)
                                },
                            ),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Box(
                                    modifier = Modifier
                                        .size(40.dp)
                                        .background(
                                            color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.7f),
                                            shape = RoundedCornerShape(12.dp),
                                        ),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    AiBrandIcon(cli = tool.id, size = 22.dp)
                                }
                                Column(
                                    modifier = Modifier.weight(1f).padding(horizontal = 12.dp),
                                    verticalArrangement = Arrangement.spacedBy(3.dp),
                                ) {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        Text(
                                            text = tool.label,
                                            style = MaterialTheme.typography.titleSmall.copy(fontSize = 15.sp),
                                            fontWeight = FontWeight.SemiBold,
                                        )
                                        if (!tool.available) {
                                            Surface(
                                                shape = RoundedCornerShape(6.dp),
                                                color = MaterialTheme.colorScheme.surfaceContainerHigh,
                                            ) {
                                                Text(
                                                    text = "未安装",
                                                    style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.sp),
                                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                    modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                                )
                                            }
                                        }
                                    }
                                    Text(
                                        text = if (tool.available) tool.path else "未安装或无执行权限",
                                        style = MaterialTheme.typography.bodySmall.copy(
                                            fontFamily = if (tool.available) FontFamily.Monospace else FontFamily.Default,
                                            fontSize = 11.5.sp,
                                        ),
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                RadioButton(
                                    selected = selected,
                                    enabled = tool.available,
                                    onClick = { if (tool.available) cli = tool.id },
                                )
                            }
                        }
                    }
                }

                3 -> {
                    item(key = "session_name_card") {
                        Surface(
                            shape = RoundedCornerShape(14.dp),
                            color = cardColor,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(16.dp),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                OutlinedTextField(
                                    value = name,
                                    onValueChange = { name = it },
                                    label = { Text("会话名称") },
                                    singleLine = true,
                                    shape = RoundedCornerShape(12.dp),
                                    enabled = !busy && created == null,
                                    modifier = Modifier.fillMaxWidth(),
                                )
                                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f))
                                SummaryRow("目标主机", host?.let { "${it.name.ifBlank { it.address }} (${it.displayTarget})" }.orEmpty())
                                SummaryRow("工作目录", directory, mono = true)
                                SummaryRow("AI Agent", tools.firstOrNull { it.id == cli }?.label.orEmpty())
                            }
                        }
                    }
                }
            }
        }
    }

    if (folderDialog) AlertDialog(
        onDismissRequest = { if (!busy) folderDialog = false },
        title = { Text("新建目录") },
        text = {
            OutlinedTextField(
                value = folderName,
                onValueChange = { folderName = it },
                singleLine = true,
                shape = RoundedCornerShape(12.dp),
                label = { Text("目录名称") },
                enabled = !busy,
            )
        },
        confirmButton = {
            TextButton(
                enabled = !busy && folderName.isNotBlank() && folderName !in listOf(".", "..") && !folderName.contains('/') && !folderName.contains('\u0000'),
                onClick = {
                    busy = true
                    scope.launch {
                        try {
                            val target = directory.trimEnd('/') + "/" + folderName
                            api.sftpMkdir(host!!.id, target)
                            listFolder(directory)
                            directory = target
                            folderDialog = false
                        } catch (failure: Exception) {
                            if (failure is CancellationException) throw failure
                            error = failure.message
                            folderDialog = false
                        } finally {
                            busy = false
                        }
                    }
                },
            ) { Text("创建") }
        },
        dismissButton = { TextButton(enabled = !busy, onClick = { folderDialog = false }) { Text("取消") } },
    )
}

@Composable
private fun CreateGroupPill(
    label: String,
    selected: Boolean,
    cardColor: Color,
    onClick: () -> Unit,
) {
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(50),
        color = if (selected) MaterialTheme.colorScheme.primary.copy(alpha = 0.14f) else cardColor,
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
            color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
        )
    }
}

@Composable
private fun SummaryRow(label: String, value: String, mono: Boolean = false) {
    Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
        Text(
            text = label,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.width(74.dp),
        )
        Text(
            text = value.ifBlank { "-" },
            style = if (mono) {
                MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace)
            } else {
                MaterialTheme.typography.bodySmall
            },
            color = MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.weight(1f),
        )
    }
}
