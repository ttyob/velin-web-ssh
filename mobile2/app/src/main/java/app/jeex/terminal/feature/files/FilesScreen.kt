package app.jeex.terminal.feature.files

import android.content.Intent
import android.net.Uri
import android.provider.DocumentsContract
import android.webkit.MimeTypeMap
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.Sort
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.Archive
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.CreateNewFolder
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.DriveFileRenameOutline
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.Share
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Search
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.model.RemoteEntry
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import app.jeex.terminal.ui.theme.LocalAppBackground
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.withContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.io.IOException

private data class UploadFile(
    val uri: Uri,
    val directory: String,
    val name: String = "",
    val size: Long = -1,
) {
    val remotePath: String get() = directory.trimEnd('/') + "/" + name
}

private data class DownloadedFile(
    val name: String,
    val size: Long,
    val uri: Uri,
)

private fun guessMimeType(context: android.content.Context, uri: Uri, name: String): String {
    val ext = name.substringAfterLast('.', "").lowercase()
    if (ext == "apk") return "application/vnd.android.package-archive"
    val fromExt = if (ext.isNotEmpty()) MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext) else null
    if (!fromExt.isNullOrBlank()) return fromExt
    val fromResolver = runCatching { context.contentResolver.getType(uri) }.getOrNull()
    if (!fromResolver.isNullOrBlank() && fromResolver != "application/octet-stream") return fromResolver
    return "*/*"
}

private enum class FileSort(val label: String) {
    Name("按名称排序"),
    Time("按修改时间排序"),
    Size("按大小排序"),
}

private data class Breadcrumb(val label: String, val fullPath: String)

private fun buildBreadcrumbs(path: String): List<Breadcrumb> {
    val normalized = path.trim()
    if (normalized.isEmpty() || normalized == "/") return listOf(Breadcrumb("/", "/"))
    val result = mutableListOf(Breadcrumb("/", "/"))
    var acc = ""
    normalized.trim('/').split('/').filter { it.isNotEmpty() }.forEach { part ->
        acc += "/$part"
        result += Breadcrumb(part, acc)
    }
    return result
}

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
    initialPath: String = "",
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
    var searchOpen by remember { mutableStateOf(false) }
    var searchQuery by remember { mutableStateOf("") }
    var sortMode by remember { mutableStateOf(FileSort.Name) }
    var actionsFor by remember { mutableStateOf<RemoteEntry?>(null) }
    var previewingImage by remember { mutableStateOf<RemoteEntry?>(null) }
    var sharingEntry by remember { mutableStateOf<RemoteEntry?>(null) }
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
            entries = listing.entries
            path = listing.path.ifBlank { target.orEmpty() }
            if (!quiet) searchQuery = ""
        } catch (failure: Exception) {
            error = failure.message ?: "无法读取目录"
        } finally {
            loading = false
            refreshing = false
        }
    }

    LaunchedEffect(hostId, sessionId, initialPath) {
        load(initialPath.trim().ifEmpty { null })
    }

    fun join(name: String): String {
        val base = path.ifEmpty { "/" }
        return if (base.endsWith("/")) base + name else base + "/" + name
    }

    val shown = remember(entries, showHidden, searchQuery, sortMode) {
        val q = searchQuery.trim().lowercase()
        val filtered = entries.filter { entry ->
            (showHidden || !entry.name.startsWith(".")) &&
                (q.isEmpty() || entry.name.lowercase().contains(q))
        }
        val comparator = when (sortMode) {
            FileSort.Name -> compareByDescending<RemoteEntry> { it.directory }
                .thenBy { it.name.lowercase() }
            FileSort.Time -> compareByDescending<RemoteEntry> { it.directory }
                .thenByDescending { it.modifiedAt }
                .thenBy { it.name.lowercase() }
            FileSort.Size -> compareByDescending<RemoteEntry> { it.directory }
                .thenByDescending { it.size }
                .thenBy { it.name.lowercase() }
        }
        filtered.sortedWith(comparator)
    }
    val breadcrumbs = remember(path) { buildBreadcrumbs(path) }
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

    var uploadFile by remember { mutableStateOf<UploadFile?>(null) }
    var uploadJob by remember { mutableStateOf<Job?>(null) }
    var uploadedBytes by remember { mutableStateOf(0L) }
    var uploadMessage by remember { mutableStateOf<String?>(null) }
    var uploadComplete by remember { mutableStateOf(false) }
    var pickerDirectory by remember { mutableStateOf<String?>(null) }

    fun startUpload(selected: UploadFile) {
        if (uploadJob != null) return
        uploadFile = selected
        uploadedBytes = 0
        uploadMessage = null
        uploadComplete = false
        uploadJob = scope.launch {
            try {
                val file = if (selected.name.isNotEmpty()) selected else withContext(Dispatchers.IO) {
                    val name = queryName(context, selected.uri).orEmpty()
                        .substringAfterLast('/').substringAfterLast('\\')
                        .filter { !it.isISOControl() }
                        .takeUnless { it.isBlank() || it == "." || it == ".." } ?: "upload.bin"
                    selected.copy(name = name, size = queryUploadSize(context, selected.uri))
                }
                uploadFile = file
                api.sftpUpload(
                    hostId = hostId,
                    remotePath = file.remotePath,
                    size = file.size,
                    openSource = {
                        context.contentResolver.openInputStream(file.uri)
                            ?: throw IOException("无法读取所选文件")
                    },
                    sessionId = sessionId,
                    onProgress = { uploadedBytes = it },
                )
                uploadComplete = true
                uploadMessage = "上传完成"
                if (path == file.directory) load(path, quiet = true)
            } catch (cancelled: CancellationException) {
                uploadMessage = "上传已取消，远程可能保留不完整文件"
                throw cancelled
            } catch (failure: Exception) {
                uploadMessage = failure.message ?: "上传失败"
            } finally {
                uploadJob = null
            }
        }
    }

    val uploadLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.OpenDocument(),
    ) { uri: Uri? ->
        val directory = pickerDirectory
        pickerDirectory = null
        if (uri != null && directory != null) startUpload(UploadFile(uri, directory))
    }

    fun chooseUpload() {
        if (uploadJob != null || pickerDirectory != null || loading || path.isBlank()) return
        pickerDirectory = path
        uploadLauncher.launch(arrayOf("*/*"))
    }

    // The picker returns after the sheet has closed, so the entry has to be
    // remembered here: reading actionsFor in the callback always came back
    // null and left an empty document behind. Stream straight into the SAF
    // target as well, so a failure cannot fake a finished 0 KB download.
    var pendingDownload by remember { mutableStateOf<RemoteEntry?>(null) }
    var downloadedFile by remember { mutableStateOf<DownloadedFile?>(null) }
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
                downloadedFile = DownloadedFile(entry.name, saved, uri)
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

    val isLight = MaterialTheme.colorScheme.background.luminance() > 0.5f
    val hasBg = LocalAppBackground.current.hasImage
    val containerBg = if (hasBg) Color.Transparent else MaterialTheme.colorScheme.background
    val baseCardColor = if (isLight) {
        MaterialTheme.colorScheme.surfaceContainerLowest
    } else {
        MaterialTheme.colorScheme.surfaceContainerLow
    }
    val cardColor = if (hasBg) baseCardColor.copy(alpha = 0.88f) else baseCardColor

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        snackbarHost = { SnackbarHost(snackbar) },
        containerColor = containerBg,
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = containerBg,
                ),
                title = {
                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            text = hostName.ifBlank { "文件" },
                            style = MaterialTheme.typography.titleLarge,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = "${shown.size} 项 · ${sortMode.label.removePrefix("按").removeSuffix("排序")}",
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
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
                    Row(
                        modifier = Modifier.padding(end = 10.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        FileTopAction(
                            icon = if (searchOpen) Icons.Rounded.Close else Icons.Rounded.Search,
                            contentDescription = if (searchOpen) "关闭搜索" else "搜索文件",
                            active = searchOpen,
                            onClick = {
                                searchOpen = !searchOpen
                                if (!searchOpen) searchQuery = ""
                            },
                        )
                        Box {
                            FileTopAction(
                                icon = Icons.Rounded.MoreVert,
                                contentDescription = "更多",
                                onClick = { overflow = true },
                            )
                            DropdownMenu(expanded = overflow, onDismissRequest = { overflow = false }) {
                                DropdownMenuItem(
                                    text = { Text("新建目录") },
                                    leadingIcon = { Icon(Icons.Rounded.CreateNewFolder, contentDescription = null) },
                                    onClick = {
                                        overflow = false
                                        draft = ""
                                        creating = true
                                    },
                                )
                                DropdownMenuItem(
                                    text = { Text("上传文件") },
                                    enabled = uploadJob == null && pickerDirectory == null && !loading && path.isNotBlank(),
                                    leadingIcon = { Icon(Icons.Rounded.Upload, contentDescription = null) },
                                    onClick = {
                                        overflow = false
                                        chooseUpload()
                                    },
                                )
                                DropdownMenuItem(
                                    text = { Text(if (showHidden) "隐藏隐藏文件" else "显示隐藏文件") },
                                    leadingIcon = {
                                        Icon(
                                            if (showHidden) Icons.Rounded.VisibilityOff else Icons.Rounded.Visibility,
                                            contentDescription = null,
                                        )
                                    },
                                    onClick = {
                                        overflow = false
                                        showHidden = !showHidden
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
                        FileTopAction(
                            icon = Icons.Rounded.Close,
                            contentDescription = "关闭",
                            onClick = onBack,
                        )
                    }
                },
            )
        },
    ) { padding ->
        Column(
            Modifier
                .padding(padding)
                .fillMaxSize()
                .navigationBarsPadding(),
        ) {
            if (searchOpen) {
                Surface(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 8.dp)
                        .height(40.dp),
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
                            if (searchQuery.isEmpty()) {
                                Text(
                                    text = "搜索当前目录文件名…",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                                    maxLines = 1,
                                )
                            }
                            BasicTextField(
                                value = searchQuery,
                                onValueChange = { searchQuery = it },
                                singleLine = true,
                                textStyle = MaterialTheme.typography.bodyMedium.copy(
                                    color = MaterialTheme.colorScheme.onSurface,
                                ),
                                cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                        if (searchQuery.isNotEmpty()) {
                            IconButton(
                                onClick = { searchQuery = "" },
                                modifier = Modifier.size(24.dp),
                            ) {
                                Icon(
                                    Icons.Rounded.Close,
                                    contentDescription = "清空搜索",
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.size(16.dp),
                                )
                            }
                        }
                    }
                }
            }

            // Breadcrumb card
            Surface(
                shape = RoundedCornerShape(12.dp),
                color = cardColor,
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 14.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(start = 4.dp, end = 10.dp, top = 2.dp, bottom = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = { if (path.isNotEmpty() && path != "/") scope.launch { load(parent) } },
                        enabled = path.isNotEmpty() && path != "/",
                        modifier = Modifier.size(34.dp),
                    ) {
                        Icon(Icons.Rounded.ArrowUpward, contentDescription = "上一级", modifier = Modifier.size(18.dp))
                    }
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .horizontalScroll(rememberScrollState()),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        breadcrumbs.forEachIndexed { index, crumb ->
                            val isLast = index == breadcrumbs.lastIndex
                            Text(
                                text = crumb.label,
                                fontFamily = FontFamily.Monospace,
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = if (isLast) FontWeight.SemiBold else FontWeight.Normal,
                                color = if (isLast) {
                                    MaterialTheme.colorScheme.onSurface
                                } else {
                                    MaterialTheme.colorScheme.primary
                                },
                                maxLines = 1,
                                modifier = Modifier
                                    .clickable(enabled = !isLast) {
                                        scope.launch { load(crumb.fullPath) }
                                    }
                                    .padding(horizontal = 4.dp, vertical = 7.dp),
                            )
                            if (!isLast && crumb.label != "/") {
                                Text(
                                    text = "›",
                                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                                    style = MaterialTheme.typography.labelMedium,
                                    modifier = Modifier.padding(horizontal = 1.dp),
                                )
                            }
                        }
                    }
                }
            }

            // Quick action pill strip
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 14.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                FileQuickPill(
                    icon = Icons.Rounded.Upload,
                    label = "上传",
                    active = false,
                    enabled = uploadJob == null && pickerDirectory == null && !loading && path.isNotBlank(),
                    cardColor = cardColor,
                    onClick = { chooseUpload() },
                )
                FileQuickPill(
                    icon = Icons.Rounded.CreateNewFolder,
                    label = "新建目录",
                    active = false,
                    cardColor = cardColor,
                    onClick = { draft = ""; creating = true },
                )
                FileQuickPill(
                    icon = Icons.AutoMirrored.Rounded.Sort,
                    label = sortMode.label.removePrefix("按"),
                    active = sortMode != FileSort.Name,
                    cardColor = cardColor,
                    onClick = {
                        sortMode = FileSort.entries[(sortMode.ordinal + 1) % FileSort.entries.size]
                    },
                )
                FileQuickPill(
                    icon = if (showHidden) Icons.Rounded.Visibility else Icons.Rounded.VisibilityOff,
                    label = if (showHidden) "含隐藏文件" else "隐藏点文件",
                    active = showHidden,
                    cardColor = cardColor,
                    onClick = { showHidden = !showHidden },
                )
            }

            uploadFile?.let { file ->
                Surface(
                    color = cardColor,
                    shape = RoundedCornerShape(14.dp),
                    border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f)),
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 4.dp),
                ) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text(file.name.ifBlank { "准备上传…" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(
                                    file.directory,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            if (uploadJob != null) {
                                TextButton(onClick = { uploadJob?.cancel() }) { Text("取消") }
                            } else {
                                if (!uploadComplete) {
                                    TextButton(onClick = { startUpload(file) }) { Text("重试") }
                                }
                                TextButton(onClick = { uploadFile = null }) { Text("关闭") }
                            }
                        }
                        Text(
                            uploadMessage ?: when {
                                file.name.isBlank() -> "正在读取文件信息…"
                                file.size >= 0 && uploadedBytes >= file.size -> "正在等待服务器确认…"
                                file.size > 0 -> "${formatSize(uploadedBytes)} / ${formatSize(file.size)} · ${(uploadedBytes * 100 / file.size).coerceIn(0, 100)}%"
                                else -> "已发送 ${formatSize(uploadedBytes)}"
                            },
                            style = MaterialTheme.typography.labelSmall,
                            color = if (uploadMessage != null && !uploadComplete) MaterialTheme.colorScheme.error
                                else MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        if (uploadJob != null) {
                            if (file.size > 0 && uploadedBytes < file.size) {
                                LinearProgressIndicator(
                                    progress = { (uploadedBytes.toFloat() / file.size).coerceIn(0f, 1f) },
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            } else {
                                LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                            }
                        }
                    }
                }
            }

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
                            contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 24.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            items(shown, key = { it.path.ifEmpty { it.name } }) { entry ->
                                FileRow(
                                    entry = entry,
                                    cardColor = cardColor,
                                    onClick = {
                                        if (entry.directory) {
                                            scope.launch { load(entry.path.ifEmpty { join(entry.name) }) }
                                        } else if (isPreviewableImage(entry.name)) {
                                            previewingImage = entry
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
                        shape = RoundedCornerShape(14.dp),
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f)),
                        shadowElevation = 6.dp,
                        modifier = Modifier.align(Alignment.BottomCenter).padding(16.dp),
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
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

    downloadedFile?.let { file ->
        AlertDialog(
            onDismissRequest = { downloadedFile = null },
            title = { Text("下载完成") },
            text = {
                Text("已保存「" + file.name + "」（" + formatSize(file.size) + "），是否立即打开？")
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        downloadedFile = null
                        val mime = guessMimeType(context, file.uri, file.name)
                        val intent = Intent(Intent.ACTION_VIEW).apply {
                            setDataAndType(file.uri, mime)
                            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                        }
                        runCatching {
                            context.startActivity(Intent.createChooser(intent, "打开 " + file.name))
                        }.onFailure {
                            scope.launch { snackbar.showSnackbar("没有找到可打开此文件的应用") }
                        }
                    },
                ) {
                    Text("打开")
                }
            },
            dismissButton = {
                TextButton(onClick = { downloadedFile = null }) { Text("关闭") }
            },
        )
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
                    if (isPreviewableImage(entry.name)) {
                        SheetAction(Icons.Rounded.Image, "预览图片") {
                            previewingImage = entry
                            actionsFor = null
                        }
                    }
                    SheetAction(Icons.Rounded.Edit, "编辑文本") {
                        actionsFor = null
                        onOpenEditor(entry.path.ifEmpty { join(entry.name) })
                    }
                    SheetAction(Icons.Rounded.Share, "生成分享链接") {
                        sharingEntry = entry
                        actionsFor = null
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
                SheetAction(Icons.Rounded.Delete, "删除", destructive = true) {
                    deleting = entry
                    actionsFor = null
                }
            }
        }
    }

    previewingImage?.let { entry ->
        val remotePath = entry.path.ifEmpty { join(entry.name) }
        FileImagePreviewDialog(
            api = api,
            hostId = hostId,
            sessionId = sessionId,
            fileName = entry.name,
            remotePath = remotePath,
            onShare = {
                previewingImage = null
                sharingEntry = entry
            },
            onDismiss = { previewingImage = null },
        )
    }

    sharingEntry?.let { entry ->
        val remotePath = entry.path.ifEmpty { join(entry.name) }
        FileShareDialog(
            api = api,
            hostId = hostId,
            sessionId = sessionId,
            fileName = entry.name,
            remotePath = remotePath,
            onDismiss = { sharingEntry = null },
        )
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
private fun FileTopAction(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    contentDescription: String,
    active: Boolean = false,
    onClick: () -> Unit,
) {
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(11.dp),
        color = if (active) {
            MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
        } else {
            MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.65f)
        },
        contentColor = if (active) {
            MaterialTheme.colorScheme.primary
        } else {
            MaterialTheme.colorScheme.onSurfaceVariant
        },
        modifier = Modifier.size(34.dp),
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(icon, contentDescription = contentDescription, modifier = Modifier.size(18.dp))
        }
    }
}

@Composable
private fun FileQuickPill(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    label: String,
    active: Boolean,
    cardColor: Color,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    Surface(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(50),
        color = if (active) MaterialTheme.colorScheme.primary.copy(alpha = 0.14f) else cardColor,
        border = BorderStroke(
            1.dp,
            if (active) {
                MaterialTheme.colorScheme.primary.copy(alpha = 0.35f)
            } else {
                MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)
            },
        ),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(14.dp),
            )
            Text(
                text = label,
                style = MaterialTheme.typography.labelSmall,
                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                color = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun FileRow(
    entry: RemoteEntry,
    cardColor: Color,
    onClick: () -> Unit,
    onMore: () -> Unit,
) {
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(13.dp),
        color = cardColor,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.42f)),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 12.dp, end = 6.dp, top = 10.dp, bottom = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            RemoteFileIcon(
                entryName = entry.name,
                directory = entry.directory,
                symlink = entry.symlink,
            )
            Column(
                modifier = Modifier.weight(1f).padding(start = 12.dp, end = 4.dp),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Text(
                    text = entry.name,
                    style = MaterialTheme.typography.bodyMedium.copy(fontSize = 14.5.sp),
                    fontWeight = if (entry.directory) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = if (entry.directory) {
                        listOfNotNull(
                            "文件夹",
                            entry.modifiedAt.takeIf { it.isNotBlank() }?.replace('T', ' ')?.take(16),
                        ).joinToString(" · ")
                    } else {
                        listOfNotNull(
                            formatSize(entry.size),
                            entry.modifiedAt.takeIf { it.isNotBlank() }?.replace('T', ' ')?.take(16),
                        ).joinToString(" · ")
                    },
                    style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            IconButton(
                onClick = onMore,
                modifier = Modifier.size(36.dp),
            ) {
                Icon(
                    Icons.Rounded.MoreVert,
                    contentDescription = "文件操作",
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(20.dp),
                )
            }
        }
    }
}

@Composable
private fun SheetAction(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    label: String,
    destructive: Boolean = false,
    onClick: () -> Unit,
) {
    val contentColor = if (destructive) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface
    val iconBg = if (destructive) {
        MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.55f)
    } else {
        MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.75f)
    }
    val iconTint = if (destructive) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 20.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(34.dp)
                .background(iconBg, RoundedCornerShape(10.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(icon, contentDescription = null, tint = iconTint, modifier = Modifier.size(18.dp))
        }
        Text(
            text = label,
            color = contentColor,
            fontWeight = if (destructive) FontWeight.Medium else FontWeight.Normal,
            modifier = Modifier.padding(start = 14.dp),
            style = MaterialTheme.typography.bodyMedium,
        )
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

private fun queryUploadSize(context: android.content.Context, uri: Uri): Long {
    val column = android.provider.OpenableColumns.SIZE
    return runCatching {
        context.contentResolver.query(uri, arrayOf(column), null, null, null)?.use { cursor ->
            if (cursor.moveToFirst() && !cursor.isNull(0)) cursor.getLong(0) else -1L
        } ?: -1L
    }.getOrDefault(-1L).coerceAtLeast(-1L)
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

