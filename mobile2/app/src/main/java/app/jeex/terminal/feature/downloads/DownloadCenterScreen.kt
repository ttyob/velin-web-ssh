package app.jeex.terminal.feature.downloads

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.DeleteSweep
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import app.jeex.terminal.feature.files.RemoteFileIcon
import java.text.DateFormat
import java.util.Date
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch

private const val DOWNLOAD_PAGE_SIZE = 30

@OptIn(ExperimentalMaterial3Api::class, ExperimentalFoundationApi::class)
@Composable
fun DownloadCenterScreen(
    repository: DownloadRepository,
    visible: Boolean,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    val listState = rememberLazyListState()
    val revision by repository.revision.collectAsStateWithLifecycle()
    var records by remember { mutableStateOf<List<StoredDownload>>(emptyList()) }
    var total by remember { mutableIntStateOf(0) }
    var initialLoading by remember { mutableStateOf(true) }
    var loadingMore by remember { mutableStateOf(false) }
    var hasMore by remember { mutableStateOf(false) }
    var deleteTarget by remember { mutableStateOf<StoredDownload?>(null) }
    var clearOpen by remember { mutableStateOf(false) }
    var clearing by remember { mutableStateOf(false) }

    suspend fun loadFirstPage() {
        initialLoading = true
        runCatching { repository.page(0, DOWNLOAD_PAGE_SIZE) }
            .onSuccess { page ->
                records = page.items
                total = page.total
                hasMore = page.items.size < page.total
            }
            .onFailure { snackbar.showSnackbar(it.message ?: "读取下载记录失败") }
        initialLoading = false
    }

    suspend fun loadNextPage() {
        if (!hasMore || loadingMore || initialLoading) return
        loadingMore = true
        runCatching { repository.page(records.size, DOWNLOAD_PAGE_SIZE) }
            .onSuccess { page ->
                val known = records.mapTo(HashSet()) { it.id }
                records = records + page.items.filter { known.add(it.id) }
                total = page.total
                hasMore = records.size < page.total
            }
            .onFailure { snackbar.showSnackbar(it.message ?: "加载更多下载记录失败") }
        loadingMore = false
    }

    LaunchedEffect(visible, revision) {
        if (visible) loadFirstPage()
    }
    LaunchedEffect(visible, records.size, hasMore) {
        if (!visible || !hasMore) return@LaunchedEffect
        snapshotFlow { listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1 }
            .distinctUntilChanged()
            .collect { lastVisible ->
                if (lastVisible >= records.lastIndex - 5) loadNextPage()
            }
    }

    Scaffold(
        modifier = modifier.fillMaxSize(),
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        snackbarHost = { SnackbarHost(snackbar) },
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background),
                title = {
                    Column(verticalArrangement = Arrangement.spacedBy(1.dp)) {
                        Text("下载中心", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                        Text(
                            if (total > 0) "$total 个下载记录 · 自动保存在手机 Downloads 目录" else "自动保存在手机 Downloads 目录",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                },
                actions = {
                    IconButton(
                        enabled = !initialLoading,
                        onClick = { scope.launch { loadFirstPage() } },
                    ) {
                        Icon(Icons.Rounded.Refresh, contentDescription = "刷新下载记录")
                    }
                    IconButton(
                        enabled = total > 0 && !clearing,
                        onClick = { clearOpen = true },
                    ) {
                        Icon(Icons.Rounded.DeleteSweep, contentDescription = "清空下载记录")
                    }
                },
            )
        },
    ) { padding ->
        Box(
            modifier = Modifier
                .padding(padding)
                .fillMaxSize()
                .navigationBarsPadding(),
        ) {
            when {
                initialLoading && records.isEmpty() -> {
                    Column(
                        modifier = Modifier.align(Alignment.Center),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        CircularProgressIndicator(modifier = Modifier.size(26.dp), strokeWidth = 2.dp)
                        Spacer(Modifier.height(10.dp))
                        Text("正在读取下载记录", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                records.isEmpty() -> {
                    Column(
                        modifier = Modifier.align(Alignment.Center),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Icon(Icons.Rounded.Download, contentDescription = null, modifier = Modifier.size(42.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                        Spacer(Modifier.height(10.dp))
                        Text("还没有下载文件", style = MaterialTheme.typography.titleMedium)
                        Text("从文件管理器或 AI 对话下载的文件会出现在这里", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                else -> {
                    LazyColumn(
                        state = listState,
                        modifier = Modifier.fillMaxSize(),
                        contentPadding = androidx.compose.foundation.layout.PaddingValues(start = 14.dp, end = 14.dp, top = 8.dp, bottom = 88.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        items(records, key = { it.id }) { record ->
                            DownloadRow(
                                record = record,
                                onClick = {
                                    showOpenDownloadMessage(context, openDownloadedFile(context, record))
                                },
                                onLongClick = { deleteTarget = record },
                            )
                        }
                        if (loadingMore) {
                            item(key = "loading-more") {
                                Row(
                                    modifier = Modifier.fillMaxWidth().padding(vertical = 14.dp),
                                    horizontalArrangement = Arrangement.Center,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp)
                                    Spacer(Modifier.width(8.dp))
                                    Text("正在加载更多…", style = MaterialTheme.typography.labelMedium)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    deleteTarget?.let { record ->
        AlertDialog(
            onDismissRequest = { deleteTarget = null },
            title = { Text("删除下载") },
            text = { Text("将同时删除记录和手机下载目录中的「${record.displayName}」。此操作无法撤销。") },
            confirmButton = {
                TextButton(onClick = {
                    deleteTarget = null
                    scope.launch {
                        runCatching { repository.delete(record) }
                            .onFailure { snackbar.showSnackbar(it.message ?: "删除下载失败") }
                    }
                }) { Text("删除") }
            },
            dismissButton = { TextButton(onClick = { deleteTarget = null }) { Text("取消") } },
        )
    }

    if (clearOpen) {
        AlertDialog(
            onDismissRequest = { if (!clearing) clearOpen = false },
            title = { Text("清空下载记录") },
            text = { Text("将删除全部下载记录，并同时删除本应用下载到手机 Downloads 目录中的文件。此操作无法撤销。") },
            confirmButton = {
                TextButton(enabled = !clearing, onClick = {
                    clearing = true
                    scope.launch {
                        runCatching { repository.clearAll() }
                            .onSuccess { snackbar.showSnackbar("下载记录和本地文件已清空") }
                            .onFailure { snackbar.showSnackbar(it.message ?: "清空下载失败") }
                        clearing = false
                        clearOpen = false
                    }
                }) { Text(if (clearing) "正在清理…" else "全部删除") }
            },
            dismissButton = { TextButton(enabled = !clearing, onClick = { clearOpen = false }) { Text("取消") } },
        )
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun DownloadRow(
    record: StoredDownload,
    onClick: () -> Unit,
    onLongClick: () -> Unit,
) {
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .combinedClickable(onClick = onClick, onLongClick = onLongClick),
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        tonalElevation = 1.dp,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 13.dp, vertical = 11.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            RemoteFileIcon(entryName = record.displayName, directory = false, symlink = false, size = 38.dp)
            Spacer(Modifier.width(11.dp))
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(
                    text = record.displayName,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = if (record.hostName.isBlank()) record.sourcePath else "${record.hostName} · ${record.sourcePath}",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = "${formatDownloadSize(record.size)} · ${formatDownloadTime(record.downloadedAt)}",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Text("长按删除", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.72f))
        }
    }
}

private fun formatDownloadSize(bytes: Long): String {
    if (bytes < 1024) return "$bytes B"
    val units = listOf("KB", "MB", "GB", "TB")
    var value = bytes / 1024.0
    var index = 0
    while (value >= 1024 && index < units.lastIndex) {
        value /= 1024
        index++
    }
    return if (value >= 10) "%.0f %s".format(value, units[index]) else "%.1f %s".format(value, units[index])
}

private fun formatDownloadTime(value: Long): String =
    DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT).format(Date(value))

