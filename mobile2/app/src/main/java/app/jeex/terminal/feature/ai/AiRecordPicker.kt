package app.jeex.terminal.feature.ai

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Search
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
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

    val sheetMaxHeight = (LocalConfiguration.current.screenHeightDp.dp * 0.52f).coerceAtMost(440.dp)

    fun select(item: AiRecordCandidate) {
        if (busy.isNotBlank() || loading) return
        if (selected == item.id) { onDismiss(); return }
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
    }

    ModalBottomSheet(
        onDismissRequest = { if (busy.isBlank()) onDismiss() },
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surfaceContainerLow,
        shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        dragHandle = {
            Box(Modifier.fillMaxWidth().padding(top = 10.dp, bottom = 6.dp), contentAlignment = Alignment.Center) {
                Box(Modifier.size(28.dp, 3.dp).clip(CircleShape)
                    .background(MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.7f)))
            }
        },
    ) {
        Column(Modifier.fillMaxWidth().heightIn(max = sheetMaxHeight).padding(horizontal = 16.dp)) {
            Row(Modifier.fillMaxWidth().padding(bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("对话记录", style = MaterialTheme.typography.titleMedium)
                    Text(terminalName, style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                IconButton(onClick = { refresh++ }, enabled = busy.isBlank() && !loading, modifier = Modifier.size(36.dp)) {
                    Icon(Icons.Rounded.Refresh, contentDescription = "刷新对话记录", modifier = Modifier.size(18.dp))
                }
                IconButton(onClick = onDismiss, enabled = busy.isBlank(), modifier = Modifier.size(36.dp)) {
                    Icon(Icons.Rounded.Close, contentDescription = "关闭对话记录", modifier = Modifier.size(18.dp))
                }
            }
            Surface(color = MaterialTheme.colorScheme.surfaceContainerHigh, shape = RoundedCornerShape(12.dp)) {
                BasicTextField(
                    value = query, onValueChange = { query = it.take(256) }, singleLine = true,
                    enabled = busy.isBlank(), textStyle = MaterialTheme.typography.bodyMedium.copy(color = MaterialTheme.colorScheme.onSurface),
                    cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                    modifier = Modifier.fillMaxWidth().height(40.dp),
                    decorationBox = { field ->
                        Row(Modifier.fillMaxSize().padding(start = 12.dp, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                            Icon(Icons.Rounded.Search, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.size(17.dp))
                            Box(Modifier.weight(1f).padding(horizontal = 8.dp)) {
                                if (query.isEmpty()) Text("搜索对话", style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f))
                                field()
                            }
                            if (query.isNotEmpty()) IconButton(onClick = { query = "" }, enabled = busy.isBlank(), modifier = Modifier.size(32.dp)) {
                                Icon(Icons.Rounded.Close, contentDescription = "清空搜索", modifier = Modifier.size(16.dp))
                            }
                        }
                    },
                )
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error,
                style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(top = 8.dp)) }
            Box(Modifier.fillMaxWidth().height(8.dp), contentAlignment = Alignment.Center) {
                if (loading) LinearProgressIndicator(Modifier.fillMaxWidth().height(2.dp))
            }
            LazyColumn(Modifier.weight(1f, fill = false).heightIn(min = 72.dp), contentPadding = PaddingValues(bottom = 4.dp)) {
                if (!loading && rows.isEmpty()) item {
                    Box(Modifier.fillMaxWidth().height(72.dp), contentAlignment = Alignment.Center) {
                        Text(if (query.isBlank()) "暂无记录，可先发送第一条消息" else "没有匹配的对话",
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                items(rows, key = { it.id }) { item ->
                    val isSelected = selected == item.id
                    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
                        .background(if (isSelected) MaterialTheme.colorScheme.primary.copy(alpha = 0.07f) else Color.Transparent)) {
                        Row(
                            Modifier.fillMaxWidth().clickable(enabled = busy.isBlank() && !loading, role = Role.RadioButton) { select(item) }
                                .semantics { this.selected = isSelected }.padding(start = 10.dp, end = 4.dp, top = 9.dp, bottom = 9.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Box(Modifier.width(22.dp), contentAlignment = Alignment.CenterStart) {
                                if (busy == item.id) CircularProgressIndicator(Modifier.size(15.dp), strokeWidth = 1.5.dp)
                                else if (isSelected) Icon(Icons.Rounded.Check, contentDescription = "当前选择",
                                    tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(17.dp))
                            }
                            Column(Modifier.weight(1f)) {
                                Text(item.title.ifBlank { "未命名对话" }, style = MaterialTheme.typography.bodyMedium,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(dateFormat.format(Date(item.updatedAt * 1000)) + " · " + item.id.takeLast(8),
                                    style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(top = 2.dp))
                            }
                            IconButton(onClick = { expanded = if (expanded == item.id) "" else item.id },
                                enabled = busy.isBlank(), modifier = Modifier.size(36.dp)) {
                                Icon(if (expanded == item.id) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                                    contentDescription = if (expanded == item.id) "收起最近消息" else "查看最近消息",
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(18.dp))
                            }
                        }
                        if (expanded == item.id) {
                            Column(Modifier.fillMaxWidth().padding(start = 32.dp, end = 12.dp, bottom = 12.dp)) {
                                if (previewLoading) LinearProgressIndicator(Modifier.fillMaxWidth().padding(top = 8.dp).height(2.dp))
                                previewError?.let { Text(it, color = MaterialTheme.colorScheme.error,
                                    style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 6.dp)) }
                                previews[item.id]?.let { messages ->
                                    if (messages.isEmpty()) Text("还没有可显示的消息", style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 8.dp))
                                    messages.takeLast(2).forEach { message ->
                                        Text(if (message.role == "user") "你" else "Codex", style = MaterialTheme.typography.labelSmall,
                                            color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(top = 8.dp))
                                        Text(message.content, style = MaterialTheme.typography.bodySmall, maxLines = 3,
                                            overflow = TextOverflow.Ellipsis)
                                    }
                                }
                            }
                        }
                    }
                    HorizontalDivider(Modifier.padding(start = 32.dp, end = 8.dp),
                        color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.25f))
                }
                if (next.isNotBlank()) item {
                    TextButton(enabled = !loading && !paging && busy.isBlank(), modifier = Modifier.fillMaxWidth().height(36.dp), onClick = {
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
                    }) { Text(if (paging) "正在加载…" else "更多对话", style = MaterialTheme.typography.labelMedium) }
                }
            }
            Text("仅切换显示记录，消息仍发送到当前终端", fontSize = 11.sp,
                color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                modifier = Modifier.padding(start = 4.dp, top = 8.dp, bottom = 12.dp))
        }
    }
}
