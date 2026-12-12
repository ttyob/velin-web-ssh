package app.jeex.terminal.feature.ai

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiRecordCandidate
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AiRecordPicker(
    api: JeexApi,
    sessionId: String,
    terminalName: String,
    onDismiss: () -> Unit,
    onSelected: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    var query by remember { mutableStateOf("") }
    var refresh by remember { mutableIntStateOf(0) }
    var rows by remember { mutableStateOf<List<AiRecordCandidate>>(emptyList()) }
    var process by remember { mutableStateOf("") }
    var selected by remember { mutableStateOf("") }
    var next by remember { mutableStateOf("") }
    var loading by remember { mutableStateOf(true) }
    var paging by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var expanded by remember { mutableStateOf("") }
    var previews by remember { mutableStateOf<Map<String, List<AiMessage>>>(emptyMap()) }
    var previewError by remember { mutableStateOf<String?>(null) }
    var previewLoading by remember { mutableStateOf(false) }
    val dateFormat = remember { SimpleDateFormat("MM-dd HH:mm", Locale.getDefault()) }

    LaunchedEffect(sessionId, query, refresh) {
        loading = true
        error = null
        rows = emptyList()
        next = ""
        expanded = ""
        delay(250)
        try {
            val result = api.aiRecordCandidates(sessionId, query = query.trim())
            rows = result.items
            process = result.process
            selected = result.selected
            next = result.next
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            error = e.message ?: "读取对话列表失败"
        } finally { loading = false }
    }
    LaunchedEffect(expanded) {
        previewError = null
        previewLoading = false
        if (expanded.isBlank() || previews.containsKey(expanded)) return@LaunchedEffect
        val id = expanded
        previewLoading = true
        try {
            previews = previews + (id to api.aiRecordPreview(sessionId, id).messages)
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            previewError = e.message ?: "读取最近消息失败"
        } finally { previewLoading = false }
    }

    ModalBottomSheet(
        onDismissRequest = { if (busy.isBlank()) onDismiss() },
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    ) {
        Column(Modifier.fillMaxWidth().fillMaxHeight(0.88f).padding(horizontal = 20.dp)) {
            Text("选择 Codex 对话", style = MaterialTheme.typography.titleLarge)
            Text(terminalName, style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(top = 6.dp))
            Text("请选择当前终端正在使用的对话。仅关联显示记录，消息仍发送到当前终端。",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 6.dp, bottom = 12.dp))
            OutlinedTextField(
                value = query, onValueChange = { query = it.take(256) },
                placeholder = { Text("搜索标题或会话 ID") }, singleLine = true,
                modifier = Modifier.fillMaxWidth(), enabled = busy.isBlank(),
            )
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                TextButton(onClick = { refresh++ }, enabled = busy.isBlank() && !loading) { Text("刷新列表") }
                TextButton(onClick = onDismiss, enabled = busy.isBlank()) { Text("暂不选择") }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error,
                style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(bottom = 8.dp)) }
            if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
            LazyColumn(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(10.dp),
                contentPadding = PaddingValues(bottom = 24.dp)) {
                if (!loading && rows.isEmpty()) item {
                    Text(if (query.isBlank()) "还没有对话记录，可先回到页面发送第一条消息。" else "没有匹配的对话",
                        style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(vertical = 24.dp))
                }
                items(rows, key = { it.id }) { item ->
                    OutlinedCard(Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(14.dp)) {
                            Text(item.title.ifBlank { "未命名对话" }, style = MaterialTheme.typography.titleSmall,
                                maxLines = 2, overflow = TextOverflow.Ellipsis)
                            Text(dateFormat.format(Date(item.updatedAt * 1000)) + " · " + item.id.takeLast(12),
                                style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(top = 6.dp))
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                TextButton(onClick = { expanded = if (expanded == item.id) "" else item.id }) {
                                    Text(if (expanded == item.id) "收起消息" else "查看最近消息")
                                }
                                TextButton(enabled = busy.isBlank() && !loading, onClick = {
                                    busy = item.id
                                    error = null
                                    scope.launch {
                                        try {
                                            api.selectAiRecord(sessionId, item.id, process)
                                            onSelected()
                                        } catch (e: Exception) {
                                            if (e is CancellationException) throw e
                                            error = e.message ?: "保存选择失败"
                                            if (e is ApiException && e.code == "ai_process_changed") refresh++
                                        } finally { busy = "" }
                                    }
                                }) { Text(if (busy == item.id) "正在关联…" else if (selected == item.id) "当前选择" else "选择") }
                            }
                            if (expanded == item.id) {
                                if (previewLoading) LinearProgressIndicator(Modifier.fillMaxWidth())
                                previewError?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
                                previews[item.id]?.let { messages ->
                                    if (messages.isEmpty()) Text("还没有可显示的消息", style = MaterialTheme.typography.bodySmall)
                                    messages.forEach { message ->
                                        Text(if (message.role == "user") "你" else "Codex", style = MaterialTheme.typography.labelSmall,
                                            color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(top = 8.dp))
                                        Text(message.content, style = MaterialTheme.typography.bodySmall, maxLines = 5,
                                            overflow = TextOverflow.Ellipsis)
                                    }
                                }
                            }
                        }
                    }
                }
                if (next.isNotBlank()) item {
                    TextButton(enabled = !loading && !paging && busy.isBlank(), modifier = Modifier.fillMaxWidth(), onClick = {
                        val expectedQuery = query
                        val expectedProcess = process
                        val cursor = next
                        val expectedRefresh = refresh
                        paging = true
                        scope.launch {
                            try {
                                val page = api.aiRecordCandidates(sessionId, cursor, expectedQuery.trim())
                                if (query == expectedQuery && refresh == expectedRefresh) {
                                    if (page.process != expectedProcess) {
                                        error = "Codex 进程已变化，请重新选择"
                                        refresh++
                                    } else {
                                        rows = (rows + page.items).distinctBy { it.id }
                                        next = page.next
                                    }
                                }
                            } catch (e: Exception) {
                                if (e is CancellationException) throw e
                                error = e.message ?: "加载更多失败"
                            } finally { paging = false }
                        }
                    }) { Text(if (paging) "正在加载…" else "加载更多对话") }
                }
            }
        }
    }
}
