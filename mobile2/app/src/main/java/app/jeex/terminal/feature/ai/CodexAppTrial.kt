package app.jeex.terminal.feature.ai

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import app.jeex.terminal.core.model.CodexThread
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.core.net.ApiException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import kotlinx.serialization.json.*
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.net.URLEncoder
import java.util.concurrent.atomic.AtomicBoolean

/** An opt-in shared-daemon trial. It never reuses the terminal's input path. */
@Composable
internal fun CodexAppTrial(api: JeexApi, sessionId: String, onDismiss: () -> Unit) {
    var selected by rememberSaveable(sessionId) { mutableStateOf<String?>(null) }
    Dialog(onDismissRequest = { if (selected == null) onDismiss() else selected = null },
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Surface(Modifier.fillMaxSize()) {
            Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing).imePadding()) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp)) {
                    TextButton(onClick = { if (selected == null) onDismiss() else selected = null }) {
                        Text(if (selected == null) "关闭" else "会话列表")
                    }
                    Text("Codex 试用", style = MaterialTheme.typography.titleMedium,
                        modifier = Modifier.weight(1f).padding(top = 12.dp, start = 8.dp))
                    if (selected == null) TextButton(onClick = { selected = "new" }) { Text("新建") }
                }
                HorizontalDivider()
                val threadId = selected
                if (threadId == null) CodexThreadPicker(api, sessionId, onSelect = { selected = it })
                else key(threadId) { CodexTrialConversation(api, sessionId, threadId) }
            }
        }
    }
}

@Composable
internal fun ColumnScope.CodexThreadPicker(api: JeexApi, sessionId: String, onSelect: (String) -> Unit) {
    val scope = rememberCoroutineScope()
    var threads by remember { mutableStateOf<List<CodexThread>>(emptyList()) }
    var cursor by remember { mutableStateOf<String?>(null) }
    var loading by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    fun load(older: Boolean = false) {
        if (loading) return
        loading = true; error = null
        scope.launch {
            try {
                val page = api.codexAppThreads(sessionId, if (older) cursor.orEmpty() else "")
                threads = if (older) (threads + page.data).distinctBy { it.id } else page.data
                cursor = page.nextCursor
            } catch (e: CancellationException) { throw e }
            catch (e: ApiException) { error = codexServiceError(api.auth.serverUrl, e.status, e.message) }
            catch (e: Exception) { error = e.message ?: "无法读取 Codex 会话" }
            finally { loading = false }
        }
    }
    LaunchedEffect(api, sessionId) { load() }
    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp)) {
        Text("选择会话", modifier = Modifier.weight(1f).padding(top = 14.dp))
        TextButton(enabled = !loading, onClick = { load() }) { Text("刷新") }
    }
    if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
    error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(16.dp)) }
    LazyColumn(Modifier.weight(1f), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (!loading && threads.isEmpty() && error == null) item { Text("暂无 Codex 会话，可以在当前目录新建。", Modifier.padding(12.dp)) }
        items(threads, key = { it.id }) { thread ->
            Surface(onClick = { onSelect(thread.id) }, shape = MaterialTheme.shapes.medium,
                color = MaterialTheme.colorScheme.surfaceContainer) {
                Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                    Text(thread.name?.takeIf { it.isNotBlank() } ?: thread.preview.ifBlank { "未命名会话" },
                        style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Text(thread.cwd, style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(thread.id, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
        if (cursor != null) item { TextButton(enabled = !loading, onClick = { load(true) }) { Text("加载更多会话") } }
    }
}

@Composable
internal fun ColumnScope.CodexTrialConversation(api: JeexApi, sessionId: String, selectedId: String,
    onThreadReady: (String) -> Unit = {},
) {
    val scope = rememberCoroutineScope()
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    var retry by remember { mutableIntStateOf(0) }
    var connectedThreadId by rememberSaveable { mutableStateOf(if (selectedId == "new") "" else selectedId) }
    var title by remember { mutableStateOf("") }
    var directory by remember { mutableStateOf("") }
    var connecting by remember { mutableStateOf(true) }
    var connected by remember { mutableStateOf(false) }
    var historyLoading by remember { mutableStateOf(false) }
    var running by remember { mutableStateOf(false) }
    var currentTurn by remember { mutableStateOf("") }
    var items by remember { mutableStateOf<List<CodexDisplayItem>>(emptyList()) }
    var cursor by remember { mutableStateOf<String?>(null) }
    var draft by rememberSaveable { mutableStateOf("") }
    var pendingText by remember { mutableStateOf<String?>(null) }
    var uncertainSend by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var approvals by remember { mutableStateOf<Map<String, JsonObject>>(emptyMap()) }
    var socket by remember { mutableStateOf<WebSocket?>(null) }
    val listState = rememberLazyListState()
    var follow by remember { mutableStateOf(true) }
    val readyCallback by rememberUpdatedState(onThreadReady)

    DisposableEffect(api, sessionId, retry) {
        val alive = AtomicBoolean(true)
        connecting = true; connected = false; error = null; approvals = emptyMap()
        val target = connectedThreadId.ifBlank { selectedId }
        val path = "/ws/sessions/$sessionId/codex-app-server?threadId=" + URLEncoder.encode(target, "UTF-8")
        val ws = api.openWebSocket(path, object : WebSocketListener() {
            override fun onMessage(webSocket: WebSocket, text: String) {
                val frame = runCatching { Json.parseToJsonElement(text).jsonObject }.getOrNull() ?: return
                scope.launch {
                    if (!alive.get()) return@launch
                    when (frame.string("type")) {
                        "ready" -> {
                            val thread = frame["thread"] as? JsonObject ?: return@launch
                            connectedThreadId = thread.string("id"); title = thread.string("name"); directory = thread.string("cwd")
                            readyCallback(connectedThreadId)
                            running = (thread["status"] as? JsonObject)?.string("type") == "active"
                        }
                        "history" -> {
                            val older = (frame["older"] as? JsonPrimitive)?.booleanOrNull == true
                            val entries = frame["items"] as? JsonArray ?: JsonArray(emptyList())
                            items = mergeCodexHistory(items, entries, older)
                            if (!older) currentTurn = (entries.lastOrNull() as? JsonObject)?.string("turnId").orEmpty()
                            cursor = (frame["nextCursor"] as? JsonPrimitive)?.contentOrNull
                            historyLoading = false; connecting = false; connected = true
                        }
                        "event" -> {
                            val event = frame["event"] as? JsonObject ?: return@launch
                            val method = event.string("method")
                            val params = event["params"] as? JsonObject ?: return@launch
                            val requestId = event["id"]
                            if (requestId != null && requestId !is JsonNull) {
                                approvals = approvals + (requestId.toString() to event)
                            } else {
                                items = applyCodexItemEvent(items, method, params)
                                if (method == "turn/started") { running = true; currentTurn = (params["turn"] as? JsonObject)?.string("id").orEmpty() }
                                if (method == "turn/completed") {
                                    running = false
                                    val turn = params["turn"] as? JsonObject
                                    val failure = turn?.get("error") as? JsonObject
                                    if (failure != null) error = failure.string("message")
                                }
                                if (method == "thread/status/changed") {
                                    running = (params["status"] as? JsonObject)?.string("type") == "active"
                                }
                                if (method == "serverRequest/resolved") approvals = approvals - params["requestId"].toString()
                                if (method == "error") error = (params["error"] as? JsonObject)?.string("message") ?: "Codex 执行出错"
                            }
                        }
                        "ack" -> if (frame.string("requestType") == "send") {
                            if (draft.trim() == pendingText) draft = ""
                            pendingText = null; uncertainSend = false
                        }
                        "error" -> {
                            error = frame.string("message"); historyLoading = false
                            if (frame.string("requestType") == "send") { pendingText = null; uncertainSend = true }
                        }
                    }
                }
            }
            private fun disconnected(message: String) {
                scope.launch {
                    if (!alive.get()) return@launch
                    connecting = false; connected = false; historyLoading = false; error = error ?: message
                    if (pendingText != null) { uncertainSend = true; pendingText = null }
                }
            }
            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                val detail = runCatching { response?.body?.string()?.let { Json.parseToJsonElement(it).jsonObject.string("message") } }.getOrNull()
                val fallback = detail?.takeIf { it.isNotBlank() } ?: "连接失败${response?.code?.let { "（$it）" }.orEmpty()}：${t.message.orEmpty()}。请确认主机已运行新版 Codex 共享 daemon。"
                disconnected(codexServiceError(api.auth.serverUrl, response?.code ?: 0, fallback))
            }
            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) { disconnected("连接已断开，请重新同步") }
            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) { webSocket.close(code, reason) }
        })
        socket = ws
        onDispose { alive.set(false); ws.close(1000, "leave trial"); socket = null }
    }
    fun command(type: String, body: JsonObjectBuilder.() -> Unit = {}): Boolean {
        val sent = socket?.send(buildJsonObject { put("type", type); body() }.toString()) == true
        if (!sent) error = "连接不可用，请重新同步"
        return sent
    }
    // Scrolling up keeps the viewport in place while new deltas arrive.
    LaunchedEffect(listState.isScrollInProgress) {
        if (listState.isScrollInProgress) follow = !listState.canScrollForward
    }
    LaunchedEffect(items.size, items.lastOrNull()?.text?.length) {
        if (follow && items.isNotEmpty()) listState.scrollToItem(items.lastIndex + if (cursor != null) 1 else 0)
    }
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
        Text(title.ifBlank { "Codex" }, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(directory, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
        Row(Modifier.fillMaxWidth()) {
            Text(if (connecting) "正在同步…" else if (!connected) "已断开" else if (running) "执行中" else "已连接",
                style = MaterialTheme.typography.labelSmall, modifier = Modifier.weight(1f).padding(top = 12.dp))
            TextButton(enabled = !connecting, onClick = { retry++ }) { Text("重新同步") }
        }
    }
    if (connecting) LinearProgressIndicator(Modifier.fillMaxWidth())
    error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall,
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp)) }
    LazyColumn(state = listState, modifier = Modifier.weight(1f), contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (cursor != null) item(key = "older") {
            TextButton(enabled = connected && !historyLoading, onClick = {
                follow = false; historyLoading = command("history") { put("cursor", cursor) }
            }) { Text(if (historyLoading) "正在加载…" else "加载更早消息") }
        }
        items(items, key = { it.id }) { item ->
            if (item.text.isNotBlank()) Surface(shape = MaterialTheme.shapes.medium,
                color = if (item.role == "user") MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceContainer) {
                Column(Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(when (item.role) { "user" -> "你"; "assistant" -> "Codex"; "summary" -> "思考摘要"; else -> "工具" },
                        style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    SelectionContainer {
                        if (item.role == "tool") Text(item.text, style = MaterialTheme.typography.bodySmall,
                            maxLines = 4, overflow = TextOverflow.Ellipsis)
                        else AiMarkdown(item.text, compact = item.role == "summary")
                    }
                }
            }
        }
    }
    approvals.forEach { (id, event) ->
        val method = event.string("method")
        val params = event["params"] as? JsonObject
        val supported = method == "item/commandExecution/requestApproval" || method == "item/fileChange/requestApproval"
        Surface(color = MaterialTheme.colorScheme.secondaryContainer) {
            Column(Modifier.fillMaxWidth().padding(12.dp)) {
                Text(params?.string("command")?.ifBlank { params.string("reason") }?.ifBlank { "Codex 等待确认" } ?: "Codex 等待确认",
                    maxLines = 4, overflow = TextOverflow.Ellipsis)
                if (supported) Row {
                    TextButton(onClick = { if (command("approval") { put("requestId", id); put("decision", "decline") }) approvals = approvals - id }) { Text("拒绝") }
                    TextButton(onClick = { if (command("approval") { put("requestId", id); put("decision", "accept") }) approvals = approvals - id }) { Text("允许一次") }
                } else Text("此类交互请回终端处理", style = MaterialTheme.typography.bodySmall)
            }
        }
    }
    if (uncertainSend) Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) {
        Text("发送结果待确认，请先同步查看消息。", style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f))
        TextButton(onClick = { uncertainSend = false }) { Text("已核对") }
    }
    Row(Modifier.fillMaxWidth().padding(12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedTextField(value = draft, onValueChange = { draft = it }, modifier = Modifier.weight(1f), maxLines = 5,
            placeholder = { Text("发送消息") })
        Column {
            TextButton(enabled = connected && pendingText == null && !uncertainSend && draft.isNotBlank(), onClick = {
                val text = draft.trim()
                if (command("send") { put("text", text) }) {
                    pendingText = text; error = null; follow = true
                    focusManager.clearFocus(); keyboardController?.hide()
                }
            }) { Text(if (pendingText != null) "发送中" else "发送") }
            if (running) TextButton(enabled = connected && currentTurn.isNotBlank(), onClick = {
                command("interrupt") { put("turnId", currentTurn) }
            }) { Text("停止") }
        }
    }
}
