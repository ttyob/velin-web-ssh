package app.jeex.terminal.feature.files

import android.net.Uri
import android.provider.DocumentsContract
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.Archive
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.CreateNewFolder
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.DriveFileRenameOutline
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Unarchive
import androidx.compose.material.icons.rounded.Upload
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.RemoteEntry
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.io.IOException

private val archiveExtensions = setOf("zip", "tar", "gz", "tgz", "bz2", "xz", "7z")

private fun isArchive(name: String): Boolean {
    val lower = name.lowercase()
    if (lower.endsWith(".tar.gz") || lower.endsWith(".tar.bz2") || lower.endsWith(".tar.xz")) return true
    return lower.substringAfterLast('.', "") in archiveExtensions
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FilesScreen(
    api: JeexApi,
    hostId: String,
    hostName: String,
    sessionId: String?,
    onBack: () -> Unit,
    onOpenEditor: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }

    var path by remember { mutableStateOf("") }
    var entries by remember { mutableStateOf<List<RemoteEntry>>(emptyList()) }
    var loading by remember { mutableStateOf(true) }
    var refreshing by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var busyLabel by remember { mutableStateOf("") }
    var showHidden by remember { mutableStateOf(false) }
    var actionsFor by remember { mutableStateOf<RemoteEntry?>(null) }
    var renaming by remember { mutableStateOf<RemoteEntry?>(null) }
    var deleting by remember { mutableStateOf<RemoteEntry?>(null) }
    var creating by remember { mutableStateOf(false) }
    var overflow by remember { mutableStateOf(false) }
    var draft by remember { mutableStateOf("") }

    suspend fun load(target: String?, quiet: Boolean = false) {
        if (quiet) refreshing = true else loading = true
        error = null
        try {
            val listing = api.sftpList(hostId, target.orEmpty(), sessionId)
            entries = listing.entries.sortedWith(
                compareByDescending<RemoteEntry> { it.directory }
                    .thenBy { it.name.lowercase() },
            )
            path = listing.path.ifBlank { target.orEmpty() }
        } catch (failure: Exception) {
            error = failure.message ?: "无法读取目录"
        } finally {
            loading = false
            refreshing = false
        }
    }

    LaunchedEffect(hostId, sessionId) { load(null) }

    fun join(name: String): String {
        val base = path.ifEmpty { "/" }
        return if (base.endsWith("/")) base + name else base + "/" + name
    }

    val shown = remember(entries, showHidden) {
        if (showHidden) entries else entries.filterNot { it.name.startsWith(".") }
    }
    val parent = parentOf(path)

    fun archive(entry: RemoteEntry, action: String) {
        val target = entry.path.ifEmpty { join(entry.name) }
        scope.launch {
            busy = true
            busyLabel = if (action == "compress") "正在压缩 " + entry.name else "正在解压 " + entry.name
            try {
                var task = api.sftpArchive(hostId, action, path, target, sessionId)
                var waited = 0
                while (task.state == "queued" || task.state == "running") {
                    if (waited >= 180) break
                    delay(900)
                    waited += 1
                    task = api.sftpArchiveTask(hostId, task.id, sessionId)
                    busyLabel = task.stage.ifBlank { busyLabel }
                }
                val message = when {
                    task.state == "done" -> if (action == "compress") "压缩完成" else "解压完成"
                    task.state == "failed" -> task.error.ifBlank { "操作失败" }
                    task.state == "canceled" -> "操作已取消"
                    else -> "任务仍在后台执行，稍后刷新查看"
                }
                snackbar.showSnackbar(message)
                load(path, quiet = true)
            } catch (failure: Exception) {
                snackbar.showSnackbar(failure.message ?: "操作失败")
            } finally {
                busy = false
                busyLabel = ""
            }
        }
    }

    val uploadLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.OpenDocument(),
    ) { uri: Uri? ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            busy = true
            busyLabel = "正在上传"
            try {
                val name = queryName(context, uri) ?: "upload.bin"
                val bytes = context.contentResolver.openInputStream(uri)?.use { it.readBytes() }
                if (bytes == null) {
                    snackbar.showSnackbar("无法读取所选文件")
                } else {
                    api.sftpUpload(hostId, join(name), bytes, sessionId)
                    snackbar.showSnackbar("已上传 " + name)
                    load(path, quiet = true)
                }
            } catch (failure: Exception) {
                snackbar.showSnackbar(failure.message ?: "上传失败")
            }
            busy = false
            busyLabel = ""
        }
    }

    // The picker returns after the sheet has closed, so the entry has to be
    // remembered here: reading actionsFor in the callback always came back
    // null and left an empty document behind. Stream straight into the SAF
    // target as well, so a failure cannot fake a finished 0 KB download.
    var pendingDownload by remember { mutableStateOf<RemoteEntry?>(null) }
    val downloadLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.CreateDocument("*/*"),
    ) { uri: Uri? ->
        val entry = pendingDownload
        pendingDownload = null
        if (uri == null || entry == null) return@rememberLauncherForActivityResult
        scope.launch {
            busy = true
            busyLabel = "正在下载 " + entry.name
            val resolver = context.contentResolver
            try {
                val remote = entry.path.ifEmpty { join(entry.name) }
                val sink = resolver.openOutputStream(uri)
                    ?: throw IOException("无法写入所选位置")
                val saved = sink.use { output -> api.sftpDownload(hostId, remote, sessionId, output) }
                snackbar.showSnackbar("已保存 " + entry.name + " · " + formatSize(saved))
            } catch (failure: Exception) {
                // Drop the shell the picker just created; otherwise a failed
                // transfer leaves a 0 KB file that looks like a real download.
                runCatching { DocumentsContract.deleteDocument(resolver, uri) }
                    .onFailure { runCatching { resolver.delete(uri, null, null) } }
                snackbar.showSnackbar(failure.message ?: "下载失败")
            }
            busy = false
            busyLabel = ""
        }
    }

    BackHandler { if (path.isEmpty() || path == "/") onBack() else scope.launch { load(parent) } }

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        snackbarHost = { SnackbarHost(snackbar) },
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = MaterialTheme.colorScheme.background,
                ),
                title = {
                    Column {
                        Text(
                            hostName.ifBlank { "文件" },
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            shown.size.toString() + " 项",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                },
                navigationIcon = {
                    IconButton(onClick = {
                        if (path.isEmpty() || path == "/") onBack() else scope.launch { load(parent) }
                    }) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回")
                    }
                },
                actions = {
                    IconButton(onClick = { showHidden = !showHidden }) {
                        Icon(
                            if (showHidden) Icons.Rounded.VisibilityOff else Icons.Rounded.Visibility,
                            contentDescription = if (showHidden) "隐藏隐藏文件" else "显示隐藏文件",
                        )
                    }
                    Box {
                        IconButton(onClick = { overflow = true }) {
                            Icon(Icons.Rounded.MoreVert, contentDescription = "更多")
                        }
                        DropdownMenu(expanded = overflow, onDismissRequest = { overflow = false }) {
                            DropdownMenuItem(
                                text = { Text("新建目录") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.CreateNewFolder, contentDescription = null)
                                },
                                onClick = {
                                    overflow = false
                                    draft = ""
                                    creating = true
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("上传文件") },
                                leadingIcon = { Icon(Icons.Rounded.Upload, contentDescription = null) },
                                onClick = {
                                    overflow = false
                                    uploadLauncher.launch(arrayOf("*/*"))
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("刷新") },
                                leadingIcon = { Icon(Icons.Rounded.Refresh, contentDescription = null) },
                                onClick = {
                                    overflow = false
                                    scope.launch { load(path, quiet = true) }
                                },
                            )
                        }
                    }
                    IconButton(onClick = onBack) {
                        Icon(Icons.Rounded.Close, contentDescription = "关闭")
                    }
                },
            )
        },
    ) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            // Path bar: up one level plus the full remote path.
            Surface(color = MaterialTheme.colorScheme.surfaceContainerLow) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(start = 4.dp, end = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = { if (path.isNotEmpty() && path != "/") scope.launch { load(parent) } },
                        enabled = path.isNotEmpty() && path != "/",
                    ) {
                        Icon(Icons.Rounded.ArrowUpward, contentDescription = "上一级")
                    }
                    Text(
                        text = path.ifBlank { "/" },
                        fontFamily = FontFamily.Monospace,
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        modifier = Modifier
                            .weight(1f)
                            .horizontalScroll(rememberScrollState()),
                    )
                }
            }
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f))

            Box(Modifier.fillMaxSize()) {
                when {
                    loading && entries.isEmpty() -> LoadingBlock("读取目录…")
                    error != null && entries.isEmpty() ->
                        ErrorBlock(error.orEmpty()) { scope.launch { load(path) } }

                    shown.isEmpty() -> EmptyDirectory(path)
                    else -> PullToRefreshBox(
                        isRefreshing = refreshing,
                        onRefresh = { scope.launch { load(path, quiet = true) } },
                        modifier = Modifier.fillMaxSize(),
                    ) {
                        LazyColumn(
                            modifier = Modifier.fillMaxSize(),
                            contentPadding = PaddingValues(bottom = 24.dp),
                        ) {
                            items(shown, key = { it.path.ifEmpty { it.name } }) { entry ->
                                FileRow(
                                    entry = entry,
                                    onClick = {
                                        if (entry.directory) {
                                            scope.launch { load(entry.path.ifEmpty { join(entry.name) }) }
                                        } else {
                                            actionsFor = entry
                                        }
                                    },
                                    onMore = { actionsFor = entry },
                                )
                            }
                        }
                    }
                }
                if (busy) {
                    Surface(
                        color = MaterialTheme.colorScheme.surfaceContainerHigh,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.align(Alignment.BottomCenter).padding(16.dp),
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp)
                            Text(busyLabel.ifBlank { "处理中…" }, style = MaterialTheme.typography.labelMedium)
                        }
                    }
                }
            }
        }
    }

    actionsFor?.let { entry ->
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        ModalBottomSheet(
            onDismissRequest = { actionsFor = null },
            sheetState = sheetState,
        ) {
            Column(Modifier.padding(bottom = 24.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    RemoteFileIcon(entry.name, entry.directory, entry.symlink, size = 42.dp)
                    Column(Modifier.padding(start = 12.dp)) {
                        Text(
                            entry.name,
                            style = MaterialTheme.typography.titleMedium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            entry.path.ifBlank { join(entry.name) },
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                HorizontalDivider(Modifier.padding(vertical = 4.dp))
                if (!entry.directory) {
                    SheetAction(Icons.Rounded.Edit, "编辑文本") {
                        actionsFor = null
                        onOpenEditor(entry.path.ifEmpty { join(entry.name) })
                    }
                    SheetAction(Icons.Rounded.Download, "下载") {
                        pendingDownload = entry
                        actionsFor = null
                        downloadLauncher.launch(entry.name)
                    }
                }
                SheetAction(Icons.Rounded.DriveFileRenameOutline, "重命名") {
                    draft = entry.name
                    renaming = entry
                    actionsFor = null
                }
                SheetAction(Icons.Rounded.Archive, "压缩为 tar.gz") {
                    actionsFor = null
                    archive(entry, "compress")
                }
                if (!entry.directory && isArchive(entry.name)) {
                    SheetAction(Icons.Rounded.Unarchive, "解压到当前目录") {
                        actionsFor = null
                        archive(entry, "extract")
                    }
                }
                SheetAction(Icons.Rounded.Delete, "删除") {
                    deleting = entry
                    actionsFor = null
                }
            }
        }
    }

    if (creating) {
        AlertDialog(
            onDismissRequest = { creating = false },
            title = { Text("新建目录") },
            text = {
                OutlinedTextField(
                    value = draft,
                    onValueChange = { draft = it },
                    singleLine = true,
                    label = { Text("目录名") },
                )
            },
            confirmButton = {
                TextButton(
                    enabled = draft.isNotBlank() && !busy,
                    onClick = {
                        val name = draft.trim()
                        creating = false
                        scope.launch {
                            busy = true
                            busyLabel = "正在创建目录"
                            try {
                                api.sftpMkdir(hostId, join(name), sessionId)
                                load(path, quiet = true)
                            } catch (failure: Exception) {
                                snackbar.showSnackbar(failure.message ?: "创建失败")
                            }
                            busy = false
                            busyLabel = ""
                        }
                    },
                ) { Text("创建") }
            },
            dismissButton = { TextButton(onClick = { creating = false }) { Text("取消") } },
        )
    }

    renaming?.let { entry ->
        AlertDialog(
            onDismissRequest = { renaming = null },
            title = { Text("重命名") },
            text = {
                OutlinedTextField(
                    value = draft,
                    onValueChange = { draft = it },
                    singleLine = true,
                    label = { Text("新名称") },
                )
            },
            confirmButton = {
                TextButton(
                    enabled = draft.isNotBlank() && !busy,
                    onClick = {
                        val name = draft.trim()
                        val source = entry.path.ifEmpty { join(entry.name) }
                        renaming = null
                        scope.launch {
                            busy = true
                            busyLabel = "正在重命名"
                            try {
                                api.sftpRename(hostId, source, join(name), sessionId)
                                load(path, quiet = true)
                            } catch (failure: Exception) {
                                snackbar.showSnackbar(failure.message ?: "重命名失败")
                            }
                            busy = false
                            busyLabel = ""
                        }
                    },
                ) { Text("保存") }
            },
            dismissButton = { TextButton(onClick = { renaming = null }) { Text("取消") } },
        )
    }

    deleting?.let { entry ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text("删除确认") },
            text = {
                Text(
                    entry.path.ifBlank { join(entry.name) } + "\n" +
                        if (entry.directory) "目录及其内容将被永久删除。" else "此操作不可撤销。",
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        val target = entry.path.ifEmpty { join(entry.name) }
                        deleting = null
                        scope.launch {
                            busy = true
                            busyLabel = "正在删除"
                            try {
                                api.sftpDelete(hostId, target, entry.directory, sessionId)
                                load(path, quiet = true)
                            } catch (failure: Exception) {
                                snackbar.showSnackbar(failure.message ?: "删除失败")
                            }
                            busy = false
                            busyLabel = ""
                        }
                    },
                ) { Text("删除") }
            },
            dismissButton = { TextButton(onClick = { deleting = null }) { Text("取消") } },
        )
    }
}

@Composable
private fun FileRow(entry: RemoteEntry, onClick: () -> Unit, onMore: () -> Unit) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(start = 14.dp, end = 4.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RemoteFileIcon(
            entryName = entry.name,
            directory = entry.directory,
            symlink = entry.symlink,
        )
        Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
            Text(
                entry.name,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = if (entry.directory) FontWeight.Medium else FontWeight.Normal,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = if (entry.directory) {
                    "文件夹"
                } else {
                    listOfNotNull(
                        formatSize(entry.size),
                        entry.modifiedAt.takeIf { it.isNotBlank() }?.replace('T', ' ')?.take(16),
                    ).joinToString(" · ")
                },
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        IconButton(onClick = onMore) {
            Icon(
                Icons.Rounded.MoreVert,
                contentDescription = "文件操作",
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(20.dp),
            )
        }
    }
}

@Composable
private fun SheetAction(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    label: String,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 20.dp, vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(label, modifier = Modifier.padding(start = 16.dp), style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
private fun EmptyDirectory(path: String) {
    Column(
        modifier = Modifier.fillMaxSize().padding(32.dp),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        RemoteFileIcon(entryName = "", directory = true, symlink = false, size = 56.dp)
        Text(
            "目录为空",
            style = MaterialTheme.typography.titleSmall,
            modifier = Modifier.padding(top = 14.dp),
        )
        Text(
            path.ifBlank { "/" },
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(top = 4.dp),
        )
    }
}

private fun parentOf(path: String): String {
    val trimmed = path.trimEnd('/')
    val index = trimmed.lastIndexOf('/')
    return if (index <= 0) "/" else trimmed.substring(0, index)
}

private fun formatSize(bytes: Long): String {
    if (bytes < 1024) return bytes.toString() + " B"
    val units = arrayOf("KB", "MB", "GB", "TB")
    var value = bytes.toDouble() / 1024.0
    var index = 0
    while (value >= 1024 && index < units.lastIndex) {
        value /= 1024.0
        index++
    }
    return String.format("%.1f %s", value, units[index])
}

private fun queryName(context: android.content.Context, uri: Uri): String? {
    val projection = arrayOf(android.provider.OpenableColumns.DISPLAY_NAME)
    return try {
        context.contentResolver.query(uri, projection, null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) cursor.getString(0) else null
        } ?: uri.lastPathSegment
    } catch (error: Exception) {
        uri.lastPathSegment
    }
}

