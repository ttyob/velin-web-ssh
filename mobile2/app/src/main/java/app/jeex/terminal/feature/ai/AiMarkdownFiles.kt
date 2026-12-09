package app.jeex.terminal.feature.ai

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.DocumentsContract
import android.webkit.MimeTypeMap
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.feature.update.InstallLaunchResult
import app.jeex.terminal.feature.update.installDownloadedApk
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

private data class DownloadedAiFile(
    val fileName: String,
    val uri: Uri,
) {
    val isApk: Boolean get() = fileName.endsWith(".apk", ignoreCase = true)
}

private fun guessMimeType(context: Context, fileName: String, uri: Uri): String {
    val ext = fileName.substringAfterLast('.', "").lowercase()
    if (ext == "apk") return "application/vnd.android.package-archive"
    if (ext.isNotEmpty()) {
        MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext)?.let { return it }
    }
    context.contentResolver.getType(uri)?.takeIf { it.isNotBlank() && it != "application/octet-stream" }?.let {
        return it
    }
    return "*/*"
}

private suspend fun openDownloadedAiFile(context: Context, item: DownloadedAiFile) {
    if (item.isApk) {
        val safeName = item.fileName.replace(Regex("[^A-Za-z0-9._-]"), "_").ifBlank { "download.apk" }
        val target = withContext(Dispatchers.IO) {
            val dir = File(context.cacheDir, "updates").apply { mkdirs() }
            val outFile = File(dir, safeName)
            val input = context.contentResolver.openInputStream(item.uri)
                ?: throw IllegalStateException("无法读取已保存的安装包")
            input.use { src ->
                outFile.outputStream().use { dst -> src.copyTo(dst) }
            }
            outFile
        }
        when (installDownloadedApk(context, target)) {
            InstallLaunchResult.Started -> Unit
            InstallLaunchResult.NeedsPermission -> Toast.makeText(
                context,
                "请先授予“安装未知应用”权限，再重新安装",
                Toast.LENGTH_LONG,
            ).show()
            InstallLaunchResult.Failed -> Toast.makeText(context, "无法拉起系统安装器", Toast.LENGTH_LONG).show()
        }
        return
    }

    val mime = guessMimeType(context, item.fileName, item.uri)
    val intent = Intent(Intent.ACTION_VIEW).apply {
        setDataAndType(item.uri, mime)
        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    try {
        context.startActivity(intent)
    } catch (_: ActivityNotFoundException) {
        Toast.makeText(context, "没有可打开此文件的应用", Toast.LENGTH_SHORT).show()
    }
}

@Composable
internal fun rememberAiMarkdownLinkHandler(
    api: JeexApi,
    session: SessionRecord,
    directory: String,
    onOpenFiles: ((String) -> Unit)?,
): (String) -> Unit {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var selectedPath by remember(session.id) { mutableStateOf<String?>(null) }
    var pendingPath by rememberSaveable(session.id) { mutableStateOf<String?>(null) }
    var downloading by remember(session.id) { mutableStateOf(false) }
    var downloadedFile by remember(session.id) { mutableStateOf<DownloadedAiFile?>(null) }
    var openingDownloaded by remember(session.id) { mutableStateOf(false) }

    val download = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("*/*")) { uri ->
        val path = pendingPath
        pendingPath = null
        if (uri != null && path != null) scope.launch {
            downloading = true
            val fileName = path.substringAfterLast('/').ifBlank { "download" }
            Toast.makeText(context, "正在下载 $fileName", Toast.LENGTH_SHORT).show()
            try {
                val sink = context.contentResolver.openOutputStream(uri) ?: error("无法写入所选位置")
                sink.use { api.sftpDownload(session.hostId, path, session.id, it) }
                downloadedFile = DownloadedAiFile(fileName = fileName, uri = uri)
            } catch (failure: Exception) {
                runCatching { DocumentsContract.deleteDocument(context.contentResolver, uri) }
                    .onFailure { runCatching { context.contentResolver.delete(uri, null, null) } }
                if (failure is CancellationException) throw failure
                Toast.makeText(context, failure.message ?: "下载失败", Toast.LENGTH_LONG).show()
            } finally {
                downloading = false
            }
        }
    }

    selectedPath?.let { path ->
        AlertDialog(
            onDismissRequest = { selectedPath = null },
            title = { Text(path.substringAfterLast('/').ifBlank { path }) },
            text = { Text(path) },
            confirmButton = {
                TextButton(enabled = !downloading, onClick = {
                    pendingPath = path
                    selectedPath = null
                    download.launch(path.substringAfterLast('/').ifBlank { "download" })
                }) { Text("下载") }
            },
            dismissButton = {
                if (onOpenFiles != null) {
                    TextButton(onClick = {
                        selectedPath = null
                        onOpenFiles(path.substringBeforeLast('/').ifBlank { "/" })
                    }) { Text("打开所在目录") }
                } else {
                    TextButton(onClick = { selectedPath = null }) { Text("取消") }
                }
            },
        )
    }

    downloadedFile?.let { item ->
        AlertDialog(
            onDismissRequest = { if (!openingDownloaded) downloadedFile = null },
            title = { Text("下载完成") },
            text = {
                Text(
                    if (item.isApk) {
                        "「${item.fileName}」已保存，是否立即打开安装？"
                    } else {
                        "「${item.fileName}」已保存，是否立即打开？"
                    },
                )
            },
            confirmButton = {
                TextButton(
                    enabled = !openingDownloaded,
                    onClick = {
                        openingDownloaded = true
                        scope.launch {
                            try {
                                openDownloadedAiFile(context, item)
                                downloadedFile = null
                            } catch (failure: Exception) {
                                if (failure is CancellationException) throw failure
                                Toast.makeText(context, failure.message ?: "打开文件失败", Toast.LENGTH_LONG).show()
                            } finally {
                                openingDownloaded = false
                            }
                        }
                    },
                ) {
                    Text(if (openingDownloaded) "打开中…" else if (item.isApk) "立即安装" else "打开")
                }
            },
            dismissButton = {
                TextButton(
                    enabled = !openingDownloaded,
                    onClick = { downloadedFile = null },
                ) { Text("取消") }
            },
        )
    }

    return { destination ->
        when (val link = resolveAiMarkdownLink(destination, directory)) {
            is AiMarkdownLink.BrowserLink -> try {
                context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(link.url)))
            } catch (_: ActivityNotFoundException) {
                Toast.makeText(context, "没有可打开此链接的应用", Toast.LENGTH_SHORT).show()
            }
            is AiMarkdownLink.RemoteFile -> {
                if (link.directory && onOpenFiles != null) onOpenFiles(link.path) else selectedPath = link.path
            }
            is AiMarkdownLink.Fragment -> Unit
            AiMarkdownLink.Unsupported -> Toast.makeText(context, "无法打开此链接", Toast.LENGTH_SHORT).show()
        }
    }
}
