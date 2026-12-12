package app.jeex.terminal.feature.files

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.rounded.*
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
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconToggleButton
import androidx.compose.material3.PlainTooltip
import androidx.compose.material3.TooltipBox
import androidx.compose.material3.TooltipDefaults
import androidx.compose.material3.rememberTooltipState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.rememberUpdatedState
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.Alignment
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.platform.LocalContext
import app.jeex.terminal.core.model.RemoteTextFile
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import kotlinx.coroutines.launch
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import io.github.rosemoe.sora.widget.CodeEditor
import io.github.rosemoe.sora.widget.EditorSearcher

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
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    val draftStore = remember(context) { EditorDraftStore(context) }
    val draftScope = remember(api.auth.serverUrl, api.auth.lastUsername, hostId, path) {
        api.auth.serverUrl + "\u0000" + api.auth.lastUsername + "\u0000" + hostId + "\u0000" + path
    }

    var file by remember(path) { mutableStateOf<RemoteTextFile?>(null) }
    var text by remember(path) { mutableStateOf("") }
    var loading by remember(path) { mutableStateOf(true) }
    var saving by remember { mutableStateOf(false) }
    var error by remember(path) { mutableStateOf<String?>(null) }
    var dirty by remember(path) { mutableStateOf(false) }
    var confirmDiscard by remember { mutableStateOf(false) }
    var editor by remember(path) { mutableStateOf<CodeEditor?>(null) }
    var editorRevision by remember(path) { mutableStateOf(0) }
    var wordWrap by remember { mutableStateOf(false) }
    var searchOpen by remember(path) { mutableStateOf(false) }
    var searchQuery by remember(path) { mutableStateOf("") }
    var replacement by remember(path) { mutableStateOf("") }
    var replaceOpen by remember(path) { mutableStateOf(false) }
    var matchCase by remember { mutableStateOf(false) }
    var goToLine by remember { mutableStateOf(false) }
    var lineInput by remember { mutableStateOf("") }
    val readOnly = file?.readOnly == true || file?.truncated == true
    val language = remember(path, file?.content) { codeEditorLanguage(path, file?.content.orEmpty()) }
    val canUndo = editorRevision.let { editor?.canUndo() == true && !readOnly }
    val canRedo = editorRevision.let { editor?.canRedo() == true && !readOnly }
    val line = editorRevision.let { (editor?.cursor?.leftLine ?: 0) + 1 }
    val column = editorRevision.let { (editor?.cursor?.leftColumn ?: 0) + 1 }
    val lineCount = editorRevision.let { editor?.text?.lineCount ?: 1 }
    val matches = editorRevision.let {
        editor?.searcher?.takeIf { searchOpen && searchQuery.isNotEmpty() && it.hasQuery() }
            ?.matchedPositionCount ?: 0
    }

    LaunchedEffect(editor, searchOpen, searchQuery, matchCase) {
        val searcher = editor?.searcher ?: return@LaunchedEffect
        if (searchOpen && searchQuery.isNotEmpty()) {
            searcher.search(searchQuery, EditorSearcher.SearchOptions(!matchCase, false))
        } else {
            searcher.stopSearch()
        }
    }

    fun reload() {
        scope.launch {
            loading = true
            try {
                val loaded = api.sftpReadText(hostId, path, sessionId)
                val draft = withContext(Dispatchers.IO) { draftStore.load(draftScope) }
                file = loaded
                text = draft ?: loaded.content
                dirty = text != loaded.content
                error = null
                if (dirty) snackbar.showSnackbar("已恢复上次未保存的本地草稿")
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
        if (saving || readOnly || !dirty) return
        val submitted = text
        saving = true
        scope.launch {
            try {
                val updated = api.sftpWriteText(hostId, path, submitted, current.version, sessionId)
                file = updated
                // Edits made while uploading remain in the buffer for the next save.
                if (text == submitted) text = updated.content
                dirty = text != updated.content
                if (!dirty) withContext(Dispatchers.IO) { draftStore.clear(draftScope) }
                snackbar.showSnackbar("已保存")
            } catch (failure: Exception) {
                snackbar.showSnackbar(failure.message ?: "保存失败")
            } finally {
                saving = false
            }
        }
    }

    LaunchedEffect(text, dirty, loading, error, readOnly, file?.version) {
        if (loading || error != null || file == null || readOnly) return@LaunchedEffect
        delay(450L)
        withContext(Dispatchers.IO) {
            if (dirty) draftStore.save(draftScope, text) else draftStore.clear(draftScope)
        }
    }

    // Flush the last debounced edit before activity recreation or leaving the
    // editor; the composition's coroutine scope is cancelled on disposal.
    val flushDraft = rememberUpdatedState {
        if (!loading && error == null && file != null && !readOnly) {
            if (dirty) draftStore.save(draftScope, text) else draftStore.clear(draftScope)
        }
    }
    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner, draftScope) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_STOP) flushDraft.value()
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            flushDraft.value()
        }
    }

    BackHandler {
        if (searchOpen) searchOpen = false else if (dirty) confirmDiscard = true else onBack()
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
                    EditorIconButton(Icons.Rounded.Undo, "撤销", canUndo) { editor?.undo() }
                    EditorIconButton(Icons.Rounded.Redo, "重做", canRedo) { editor?.redo() }
                    EditorIconButton(Icons.Rounded.Search, "查找", editor != null) { searchOpen = !searchOpen }
                    IconButton(
                        onClick = { save() },
                        enabled = dirty && !saving && !readOnly,
                    ) {
                        Icon(Icons.Rounded.Save, contentDescription = "保存")
                    }
                },
            )
        },
    ) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            val note = when {
                file?.truncated == true -> "内容已截断，仅可查看"
                file?.readOnly == true -> "只读"
                saving -> "正在保存…"
                dirty -> "未保存"
                else -> "已保存"
            }
            Surface(
                color = MaterialTheme.colorScheme.surfaceContainerLow,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Row(
                    Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(language.label, style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.primary, modifier = Modifier.weight(1f))
                    Text(
                        text = note,
                        style = MaterialTheme.typography.labelSmall,
                        color = if (dirty) {
                            MaterialTheme.colorScheme.tertiary
                        } else {
                            MaterialTheme.colorScheme.onSurfaceVariant
                        },
                    )
                }
            }
            if (searchOpen) {
                Column(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        OutlinedTextField(
                            value = searchQuery, onValueChange = { searchQuery = it },
                            modifier = Modifier.weight(1f), singleLine = true,
                            placeholder = { Text("查找") },
                            trailingIcon = {
                                IconToggleButton(checked = matchCase, onCheckedChange = { matchCase = it }) {
                                    Icon(Icons.Rounded.TextFields, contentDescription = "区分大小写")
                                }
                            },
                        )
                        Text("$matches", modifier = Modifier.padding(horizontal = 6.dp),
                            style = MaterialTheme.typography.labelSmall)
                        EditorIconButton(Icons.Rounded.KeyboardArrowUp, "上一个匹配", matches > 0) { editor?.searcher?.gotoPrevious() }
                        EditorIconButton(Icons.Rounded.KeyboardArrowDown, "下一个匹配", matches > 0) { editor?.searcher?.gotoNext() }
                        EditorIconButton(Icons.Rounded.Close, "关闭查找") { searchOpen = false }
                    }
                    if (!readOnly) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            IconToggleButton(checked = replaceOpen, onCheckedChange = { replaceOpen = it }) {
                                Icon(Icons.Rounded.FindReplace, contentDescription = "替换")
                            }
                            if (replaceOpen) {
                                OutlinedTextField(
                                    value = replacement, onValueChange = { replacement = it },
                                    modifier = Modifier.weight(1f), singleLine = true,
                                    placeholder = { Text("替换为") },
                                )
                                EditorIconButton(Icons.Rounded.FindReplace, "替换当前", matches > 0) { editor?.searcher?.replaceCurrentMatch(replacement) }
                                EditorIconButton(Icons.Rounded.DoneAll, "全部替换", matches > 0) { editor?.searcher?.replaceAll(replacement) }
                            }
                        }
                    }
                }
            }
            when {
                loading -> LoadingBlock("读取文件…")
                error != null -> ErrorBlock(error.orEmpty()) { reload() }
                else -> CodeEditorView(
                    path = path,
                    text = text,
                    onChange = {
                        text = it
                        dirty = it != file?.content
                    },
                    readOnly = readOnly,
                    wordWrap = wordWrap,
                    onReady = { editor = it; editorRevision++ },
                    onStateChange = { editorRevision++ },
                    modifier = Modifier.weight(1f).fillMaxWidth(),
                )
            }
            if (editor != null && !loading && error == null) {
                HorizontalDivider()
                Row(
                    Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    EditorIconButton(Icons.Rounded.FormatListNumbered, "跳转到行") {
                        lineInput = line.toString()
                        goToLine = true
                    }
                    IconToggleButton(checked = wordWrap, onCheckedChange = { wordWrap = it }) {
                        Icon(Icons.Rounded.WrapText, contentDescription = "自动换行")
                    }
                    if (!readOnly) {
                        EditorIconButton(Icons.Rounded.KeyboardTab, "缩进") { editor?.indentSelection() }
                        EditorIconButton(Icons.Rounded.FormatIndentDecrease, "减少缩进") { editor?.unindentSelection() }
                        for (symbol in listOf("{", "}", "(", ")", "[", "]", "=", ";", ":", "\"", "'", "/")) {
                            TextButton(onClick = { editor?.insertText(symbol, 1) }, modifier = Modifier.width(40.dp),
                                contentPadding = PaddingValues(0.dp)) {
                                Text(symbol, fontFamily = FontFamily.Monospace, fontSize = 16.sp)
                            }
                        }
                    }
                }
                Surface(color = MaterialTheme.colorScheme.surfaceContainerLow) {
                    Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 5.dp)) {
                        Text("行 $line, 列 $column", style = MaterialTheme.typography.labelSmall, modifier = Modifier.weight(1f))
                        Text("$lineCount 行 · UTF-8", style = MaterialTheme.typography.labelSmall)
                    }
                }
            }
        }
    }

    if (goToLine) {
        val target = lineInput.toIntOrNull()
        AlertDialog(
            onDismissRequest = { goToLine = false },
            title = { Text("跳转到行") },
            text = {
                OutlinedTextField(
                    value = lineInput, onValueChange = { lineInput = it.filter(Char::isDigit) },
                    singleLine = true, label = { Text("行号 (1–$lineCount)") },
                    isError = target == null || target !in 1..lineCount,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                )
            },
            confirmButton = {
                TextButton(enabled = target != null && target in 1..lineCount, onClick = {
                    target?.let { editor?.setSelection(it - 1, 0) }
                    editor?.requestFocus()
                    goToLine = false
                }) { Text("跳转") }
            },
            dismissButton = { TextButton(onClick = { goToLine = false }) { Text("取消") } },
        )
    }

    if (confirmDiscard) {
        AlertDialog(
            onDismissRequest = { confirmDiscard = false },
            title = { Text("放弃未保存的修改？") },
            text = { Text("返回后这次编辑不会写入远端文件。") },
            confirmButton = {
                TextButton(
                    onClick = {
                        scope.launch {
                            withContext(Dispatchers.IO) { draftStore.clear(draftScope) }
                            confirmDiscard = false
                            dirty = false
                            onBack()
                        }
                    },
                ) { Text("放弃") }
            },
            dismissButton = {
                TextButton(onClick = { confirmDiscard = false }) { Text("继续编辑") }
            },
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun EditorIconButton(icon: ImageVector, label: String, enabled: Boolean = true, onClick: () -> Unit) {
    TooltipBox(
        positionProvider = TooltipDefaults.rememberPlainTooltipPositionProvider(),
        tooltip = { PlainTooltip { Text(label) } },
        state = rememberTooltipState(),
    ) {
        IconButton(onClick = onClick, enabled = enabled, modifier = Modifier.size(40.dp)) {
            Icon(icon, contentDescription = label, modifier = Modifier.size(20.dp))
        }
    }
}

