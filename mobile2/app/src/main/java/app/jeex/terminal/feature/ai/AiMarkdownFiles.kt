package app.jeex.terminal.feature.ai

import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import android.provider.DocumentsContract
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
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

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
    val download = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("*/*")) { uri ->
        val path = pendingPath
        pendingPath = null
        if (uri != null && path != null) scope.launch {
            downloading = true
            Toast.makeText(context, "正在下载 " + path.substringAfterLast('/'), Toast.LENGTH_SHORT).show()
            try {
                val sink = context.contentResolver.openOutputStream(uri) ?: error("无法写入所选位置")
                sink.use { api.sftpDownload(session.hostId, path, session.id, it) }
                Toast.makeText(context, "文件已保存", Toast.LENGTH_LONG).show()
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
