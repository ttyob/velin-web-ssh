package app.jeex.terminal.feature.ai

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.rounded.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.*
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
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
    val titles = listOf("选择主机", "选择工作目录", "选择 Agent", "会话名称")
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(titles[step]) },
                navigationIcon = { IconButton(onClick = { back() }, enabled = !busy) {
                    Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回")
                } },
            )
        },
        bottomBar = {
            if (step > 0) Column(Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(16.dp)) {
                if (error != null) Text(error.orEmpty(), color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(bottom = 8.dp))
                if (created != null && !busy) TextButton(onClick = { onOpenTerminal(created!!) }) { Text("打开已创建的终端") }
                Button(
                    onClick = { if (step == 3) create() else step++ },
                    enabled = !busy && when (step) {
                        1 -> directory.isNotBlank() && root.isNotBlank()
                        2 -> cli.isNotBlank() && !toolLoading
                        else -> name.isNotBlank()
                    },
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    if (busy) { CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp); Spacer(Modifier.width(8.dp)) }
                    Text(if (busy) progress else if (step < 3) "下一步" else if (launchAttempted) "检查启动状态" else if (created != null) "继续启动" else "创建并打开对话")
                }
            }
        },
    ) { padding ->
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp)) {
            when (step) {
                0 -> {
                    val options = hosts.filter { it.protocol.isBlank() || it.protocol == "ssh" }
                    if (options.isEmpty()) item { Text("暂无 SSH 主机") }
                    items(options, key = { it.id }) { option ->
                        ListItem(
                            headlineContent = { Text(option.name.ifBlank { option.address }) },
                            supportingContent = { Text(option.displayTarget) },
                            leadingContent = { Icon(Icons.Rounded.Dns, contentDescription = null) },
                            trailingContent = { Icon(Icons.Rounded.ChevronRight, contentDescription = null) },
                            modifier = Modifier.clickable {
                                host = option
                                root = ""
                                directory = ""
                                name = option.name.ifBlank { option.address }
                                error = null
                                step = 1
                            },
                        )
                    }
                }
                1 -> {
                    item {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            IconButton(enabled = root.isNotBlank() && root != "/" && pending.isEmpty(), onClick = {
                                scope.launch {
                                    try { listFolder(root.trimEnd('/').substringBeforeLast('/').ifBlank { "/" }, true) }
                                    catch (failure: Exception) { if (failure is CancellationException) throw failure; error = failure.message }
                                }
                            }) { Icon(Icons.Rounded.ArrowUpward, "上一级") }
                            Text(directory, modifier = Modifier.weight(1f), style = MaterialTheme.typography.bodySmall)
                            IconButton(onClick = { reload++ }) { Icon(Icons.Rounded.Refresh, "刷新目录") }
                            IconButton(enabled = directory.isNotBlank() && pending.isEmpty(), onClick = { folderName = ""; folderDialog = true }) {
                                Icon(Icons.Rounded.CreateNewFolder, "新建目录")
                            }
                        }
                    }
                    if (pending.isNotEmpty()) item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
                    items(nodes, key = { it.path }) { node ->
                        Row(Modifier.fillMaxWidth().clickable { directory = node.path }
                            .padding(start = (node.depth.coerceAtMost(5) * 16).dp, end = 8.dp),
                            verticalAlignment = Alignment.CenterVertically) {
                            IconButton(enabled = pending[node.path] != true, onClick = {
                                if (expanded[node.path] == true) expanded[node.path] = false
                                else scope.launch {
                                    try { listFolder(node.path) }
                                    catch (failure: Exception) { if (failure is CancellationException) throw failure; error = failure.message }
                                }
                            }) { Icon(if (expanded[node.path] == true) Icons.Rounded.ExpandMore else Icons.Rounded.ChevronRight, "展开或收起目录") }
                            Icon(Icons.Rounded.Folder, contentDescription = null, tint = MaterialTheme.colorScheme.secondary)
                            Text(node.name, modifier = Modifier.weight(1f).padding(horizontal = 8.dp), maxLines = 1, overflow = TextOverflow.Ellipsis)
                            RadioButton(selected = directory == node.path, onClick = { directory = node.path })
                        }
                    }
                }
                2 -> {
                    item {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(host?.name.orEmpty(), modifier = Modifier.weight(1f), style = MaterialTheme.typography.titleSmall)
                            IconButton(enabled = !toolLoading, onClick = { toolReload++ }) {
                                Icon(Icons.Rounded.Refresh, contentDescription = "重新检测 Agent")
                            }
                        }
                    }
                    if (toolLoading) item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
                    if (toolError != null) item {
                        Text(toolError.orEmpty(), color = MaterialTheme.colorScheme.error)
                        TextButton(onClick = { toolReload++ }) { Text("重新检测") }
                    }
                    items(tools, key = { it.id }) { tool ->
                        ListItem(
                            headlineContent = { Text(tool.label) },
                            supportingContent = { Text(if (tool.available) tool.path else "未安装或无执行权限") },
                            leadingContent = { AiBrandIcon(cli = tool.id, modifier = Modifier.size(24.dp)) },
                            trailingContent = { RadioButton(selected = cli == tool.id, enabled = tool.available, onClick = { cli = tool.id }) },
                            modifier = Modifier.clickable(enabled = tool.available) { cli = tool.id },
                        )
                    }
                }
                3 -> {
                    item {
                        OutlinedTextField(value = name, onValueChange = { name = it }, label = { Text("会话名称") },
                            singleLine = true, enabled = !busy && created == null, modifier = Modifier.fillMaxWidth())
                    }
                    item { Text(host?.displayTarget.orEmpty(), style = MaterialTheme.typography.bodyMedium) }
                    item { Text(directory, style = MaterialTheme.typography.bodySmall) }
                    item { Text(tools.firstOrNull { it.id == cli }?.label.orEmpty(), style = MaterialTheme.typography.bodyMedium) }
                }
            }
        }
    }
    if (folderDialog) AlertDialog(
        onDismissRequest = { if (!busy) folderDialog = false },
        title = { Text("新建目录") },
        text = { OutlinedTextField(value = folderName, onValueChange = { folderName = it }, singleLine = true, label = { Text("目录名称") }, enabled = !busy) },
        confirmButton = { TextButton(enabled = !busy && folderName.isNotBlank() && folderName !in listOf(".", "..") && !folderName.contains('/') && !folderName.contains('\u0000'), onClick = {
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
                } finally { busy = false }
            }
        }) { Text("创建") } },
        dismissButton = { TextButton(enabled = !busy, onClick = { folderDialog = false }) { Text("取消") } },
    )
}
