package app.jeex.terminal.feature.ai

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.feature.downloads.DownloadRequest
import app.jeex.terminal.feature.downloads.StoredDownload
import app.jeex.terminal.feature.downloads.openDownloadedFile
import app.jeex.terminal.feature.downloads.rememberRemoteDownloadLauncher
import app.jeex.terminal.feature.downloads.showOpenDownloadMessage

@Composable
internal fun rememberAiMarkdownLinkHandler(
    api: JeexApi,
    session: SessionRecord,
    directory: String,
    onOpenFiles: ((String) -> Unit)?,
): (String) -> Unit {
    val context = LocalContext.current
    val remoteDownloader = rememberRemoteDownloadLauncher(api)
    var selectedPath by remember(session.id) { mutableStateOf<String?>(null) }
    var downloading by remember(session.id) { mutableStateOf(false) }
    var downloadedFile by remember(session.id) { mutableStateOf<StoredDownload?>(null) }

    fun downloadRemoteFile(path: String) {
        if (downloading) return
        val fileName = path.substringAfterLast('/').ifBlank { "download" }
        remoteDownloader.download(
            DownloadRequest(
                hostId = session.hostId,
                remotePath = path,
                sessionId = session.id,
                suggestedName = fileName,
                hostName = session.name,
            ),
            onStarted = {
                downloading = true
                Toast.makeText(context, "正在下载 $fileName", Toast.LENGTH_SHORT).show()
            },
            onSuccess = { record ->
                downloading = false
                downloadedFile = record
            },
            onError = { failure ->
                downloading = false
                Toast.makeText(context, failure.message ?: "下载失败", Toast.LENGTH_LONG).show()
            },
        )
    }

    selectedPath?.let { path ->
        AlertDialog(
            onDismissRequest = { selectedPath = null },
            title = { Text(path.substringAfterLast('/').ifBlank { path }) },
            text = { Text(path) },
            confirmButton = {
                TextButton(enabled = !downloading, onClick = {
                    selectedPath = null
                    downloadRemoteFile(path)
                }) { Text("下载到手机") }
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
            onDismissRequest = { downloadedFile = null },
            title = { Text("下载完成") },
            text = { Text("「${item.displayName}」已保存到手机 Downloads 目录，可在下载中心查看历史记录。") },
            confirmButton = {
                TextButton(onClick = {
                    downloadedFile = null
                    showOpenDownloadMessage(context, openDownloadedFile(context, item))
                }) { Text("打开") }
            },
            dismissButton = {
                TextButton(onClick = { downloadedFile = null }) { Text("关闭") }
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
