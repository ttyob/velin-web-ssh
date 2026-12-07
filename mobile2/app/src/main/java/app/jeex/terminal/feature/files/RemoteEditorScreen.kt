package app.jeex.terminal.feature.files

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.rounded.Save
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.model.RemoteTextFile
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import kotlinx.coroutines.launch

/**
 * Small remote text editor: reads through the same SFTP bridge as the file
 * manager and writes back with the version the server returned, so a file
 * changed elsewhere is rejected instead of overwritten silently.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RemoteEditorScreen(
    api: JeexApi,
    hostId: String,
    hostName: String,
    sessionId: String?,
    path: String,
    onBack: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }

    var file by remember(path) { mutableStateOf<RemoteTextFile?>(null) }
    var text by remember(path) { mutableStateOf("") }
    var loading by remember(path) { mutableStateOf(true) }
    var saving by remember { mutableStateOf(false) }
    var error by remember(path) { mutableStateOf<String?>(null) }
    var dirty by remember(path) { mutableStateOf(false) }
    var confirmDiscard by remember { mutableStateOf(false) }

    fun reload() {
        scope.launch {
            loading = true
            try {
                val loaded = api.sftpReadText(hostId, path, sessionId)
                file = loaded
                text = loaded.content
                dirty = false
                error = null
            } catch (failure: Exception) {
                error = when (failure) {
                    is ApiException -> failure.message
                    else -> failure.message ?: "无法读取文件"
                }
            } finally {
                loading = false
            }
        }
    }

    LaunchedEffect(path) { reload() }

    fun save() {
        val current = file ?: return
        if (saving || current.readOnly) return
        scope.launch {
            saving = true
            try {
                val updated = api.sftpWriteText(hostId, path, text, current.version, sessionId)
                file = updated
                text = updated.content
                dirty = false
                snackbar.showSnackbar("已保存")
            } catch (failure: Exception) {
                snackbar.showSnackbar(failure.message ?: "保存失败")
            } finally {
                saving = false
            }
        }
    }

    BackHandler {
        if (dirty) confirmDiscard = true else onBack()
    }

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        snackbarHost = { SnackbarHost(snackbar) },
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = MaterialTheme.colorScheme.background,
                ),
                navigationIcon = {
                    IconButton(onClick = { if (dirty) confirmDiscard = true else onBack() }) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回")
                    }
                },
                title = {
                    Column {
                        Text(
                            path.substringAfterLast('/').ifBlank { path },
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            fontWeight = FontWeight.Medium,
                        )
                        Text(
                            hostName.ifBlank { path },
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                },
                actions = {
                    IconButton(
                        onClick = { save() },
                        enabled = dirty && !saving && file?.readOnly != true,
                    ) {
                        Icon(Icons.Rounded.Save, contentDescription = "保存")
                    }
                },
            )
        },
    ) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            val note = when {
                file?.readOnly == true -> "文件超过在线编辑上限，仅可查看"
                file?.truncated == true -> "内容已截断，仅可查看"
                dirty -> "有未保存的修改"
                saving -> "正在保存…"
                else -> "已同步远端"
            }
            Surface(
                color = MaterialTheme.colorScheme.surfaceContainerLow,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(
                    text = note,
                    style = MaterialTheme.typography.labelSmall,
                    color = if (dirty) {
                        MaterialTheme.colorScheme.tertiary
                    } else {
                        MaterialTheme.colorScheme.onSurfaceVariant
                    },
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp),
                )
            }
            when {
                loading -> LoadingBlock("读取文件…")
                error != null -> ErrorBlock(error.orEmpty()) { reload() }
                else -> OutlinedTextField(
                    value = text,
                    onValueChange = {
                        text = it
                        dirty = it != file?.content
                    },
                    modifier = Modifier.fillMaxSize().padding(8.dp),
                    readOnly = file?.readOnly == true,
                    textStyle = TextStyle(
                        fontFamily = FontFamily.Monospace,
                        fontSize = 13.sp,
                        lineHeight = 19.sp,
                    ),
                    shape = RoundedCornerShape(10.dp),
                    placeholder = { Text("空文件") },
                )
            }
        }
    }

    if (confirmDiscard) {
        AlertDialog(
            onDismissRequest = { confirmDiscard = false },
            title = { Text("放弃未保存的修改？") },
            text = { Text("返回后这次编辑不会写入远端文件。") },
            confirmButton = {
                TextButton(
                    onClick = {
                        confirmDiscard = false
                        dirty = false
                        onBack()
                    },
                ) { Text("放弃") }
            },
            dismissButton = {
                TextButton(onClick = { confirmDiscard = false }) { Text("继续编辑") }
            },
        )
    }
}

