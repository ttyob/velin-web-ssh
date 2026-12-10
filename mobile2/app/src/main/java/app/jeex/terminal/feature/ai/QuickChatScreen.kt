package app.jeex.terminal.feature.ai

import android.graphics.BitmapFactory
import android.net.Uri
import android.widget.EditText
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.ui.graphics.luminance
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.ViewCompat
import app.jeex.terminal.core.model.*
import app.jeex.terminal.core.net.JeexApi
import io.noties.markwon.Markwon
import io.noties.markwon.ext.tables.TablePlugin
import io.noties.markwon.ext.strikethrough.StrikethroughPlugin
import kotlinx.coroutines.*
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

@Composable
fun QuickChatScreen(api: JeexApi, active: Boolean = true, onBack: () -> Unit) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val clipboard = LocalClipboardManager.current
    val list = rememberLazyListState()
    var chat by remember(api) { mutableStateOf(QuickChat()) }
    var loaded by remember(api) { mutableStateOf(false) }
    var configured by remember(api) { mutableStateOf(true) }
    var remoteBusy by remember(api) { mutableStateOf(false) }
    var input by remember(api) { mutableStateOf("") }
    var editId by remember(api) { mutableStateOf("") }
    var images by remember(api) { mutableStateOf(emptyList<QuickChatImage>()) }
    var models by remember(api) { mutableStateOf(emptyList<QuickChatModel>()) }
    var busy by remember(api) { mutableStateOf(false) }
    var uploading by remember(api) { mutableStateOf(false) }
    var error by remember(api) { mutableStateOf("") }
    var streamJob by remember { mutableStateOf<Job?>(null) }
    var confirmClear by remember { mutableStateOf(false) }
    var modelMenu by remember { mutableStateOf(false) }
    var effortMenu by remember { mutableStateOf(false) }
    val colors = MaterialTheme.colorScheme
    val markwon = remember(context, colors) {
        Markwon.builder(context)
            .usePlugin(TablePlugin.create(context))
            .usePlugin(StrikethroughPlugin.create())
            .build()
    }
    val disabled = busy || remoteBusy || uploading || !loaded
    suspend fun reload() {
        val result = api.quickChat()
        if (!loaded || chat.revision != result.chat.revision || remoteBusy != result.busy) {
            chat = result.chat.let { if (it.model.isEmpty()) it.copy(model = result.defaultModel) else it }
        }
        configured = result.configured; remoteBusy = result.busy; loaded = true
    }
    fun upload(uris: List<Uri>) {
        if (disabled) return
        if (images.size + uris.size > 4) { error = "每条消息最多 4 张图片"; return }
        scope.launch {
            uploading = true; error = ""
            try {
                for (uri in uris) {
                    val bytes = withContext(Dispatchers.IO) {
                        context.contentResolver.openInputStream(uri)?.use { it.readBytesBounded(8 * 1024 * 1024) }
                            ?: throw IllegalStateException("无法读取图片")
                    }
                    images = images + api.uploadQuickChatImage(bytes, "image-${System.currentTimeMillis()}.png")
                }
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { error = e.message ?: "上传失败" }
            finally { uploading = false }
        }
    }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { upload(it) }
    fun send(retry: Boolean = false) {
        if (disabled || (!retry && input.isBlank() && images.isEmpty())) return
        val request = QuickChatRequest(chat.revision, input, images.map { it.id }, chat.model, chat.reasoningEffort, retry, if (retry) "" else editId)
        busy = true; error = ""
        streamJob = scope.launch {
            var accepted = false
            try {
                api.streamQuickChat(request) { event, raw ->
                    withContext(Dispatchers.Main) {
                        when (event) {
                            "state", "done" -> {
                                chat = api.json.decodeFromString<QuickChat>(raw)
                                if (event == "state") { accepted = true; if (!retry) { input = ""; images = emptyList(); editId = "" } }
                            }
                            "delta" -> {
                                val delta = api.json.decodeFromString<QuickChatDelta>(raw)
                                val last = chat.messages.lastOrNull()
                                if (last != null) chat = chat.copy(messages = chat.messages.dropLast(1) + last.copy(
                                    content = last.content + delta.content, reasoning = last.reasoning + delta.reasoning,
                                    totalTokens = if (delta.totalTokens > 0) delta.totalTokens else last.totalTokens,
                                ))
                            }
                            "error" -> error = api.json.parseToJsonElement(raw).jsonObject["message"]?.jsonPrimitive?.content ?: "生成失败"
                        }
                    }
                }
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { error = e.message ?: "生成失败" }
            finally {
                busy = false
                if (accepted) withContext(NonCancellable) {
                    try { reload() } catch (_: Exception) { }
                }
            }
        }
    }
    LaunchedEffect(api, active) {
        if (!active) return@LaunchedEffect
        launch {
            try { models = api.quickChatModels().models } catch (e: CancellationException) { throw e } catch (_: Exception) { }
        }
        while (isActive) {
            if (!busy && !uploading) {
                try { reload() } catch (e: CancellationException) { throw e }
                catch (e: Exception) { error = e.message ?: "读取失败" }
            }
            delay(4000)
        }
    }
    val following by remember { derivedStateOf { !list.canScrollForward || list.layoutInfo.visibleItemsInfo.lastOrNull()?.index == chat.messages.lastIndex } }
    LaunchedEffect(chat.messages.lastOrNull()?.content?.length, chat.messages.lastOrNull()?.reasoning?.length, chat.messages.size) {
        if (following && chat.messages.isNotEmpty()) list.scrollToItem(chat.messages.lastIndex)
    }
    BackHandler { streamJob?.cancel(); onBack() }
    Column(Modifier.fillMaxSize().statusBarsPadding().navigationBarsPadding().imePadding()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
            IconButton(onClick = { streamJob?.cancel(); onBack() }) { Icon(Icons.AutoMirrored.Rounded.ArrowBack, "返回") }
            Text("AI 聊天", style = MaterialTheme.typography.titleLarge, modifier = Modifier.weight(1f))
            IconButton(enabled = !disabled, onClick = { scope.launch { try { reload() } catch (e: Exception) { error = e.message.orEmpty() } } }) { Icon(Icons.Rounded.Refresh, "刷新") }
            IconButton(enabled = !disabled, onClick = { confirmClear = true }) { Icon(Icons.Rounded.Add, "新对话") }
        }
        if (!configured) Text("请在 Web 工作区的设置中配置 AI 模型服务。", color = colors.error, modifier = Modifier.padding(16.dp))
        if (loaded && chat.messages.isEmpty()) {
            Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = androidx.compose.ui.Alignment.Center) {
                Column(horizontalAlignment = androidx.compose.ui.Alignment.CenterHorizontally) {
                    Icon(Icons.Rounded.AutoAwesome, null, Modifier.size(36.dp), tint = colors.primary)
                    Text("有什么想聊的？", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.padding(top = 16.dp))
                    Text("提问、整理思路，或添加图片", style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
                }
            }
        } else LazyColumn(state = list, modifier = Modifier.weight(1f), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(22.dp)) {
            items(chat.messages, key = { it.id }) { message ->
                Surface(color = if (message.role == "user") colors.surfaceContainerHigh else androidx.compose.ui.graphics.Color.Transparent, shape = MaterialTheme.shapes.large) {
                    Column(Modifier.fillMaxWidth().padding(12.dp)) {
                        Text(if (message.role == "user") "你" else "AI", style = MaterialTheme.typography.labelSmall, color = colors.onSurfaceVariant)
                        message.images.forEach { QuickChatThumbnail(api, it) }
                        if (message.reasoning.isNotEmpty()) {
                            var expanded by remember(message.id) { mutableStateOf(false) }
                            TextButton(onClick = { expanded = !expanded }) { Text(if (expanded) "收起思考过程" else "思考过程") }
                            if (expanded) SelectionContainer { Text(message.reasoning, color = colors.onSurfaceVariant, style = MaterialTheme.typography.bodySmall) }
                        }
                        SelectionContainer {
                            if (message.role == "user") Text(message.content)
                            else Column {
                                val blocks = remember(markwon, message.content) { aiMarkdownBlocks(markwon.parse(message.content)) }
                                blocks.forEach { block ->
                                    AiMarkdownBlockView(markwon, block, colors.onSurface) { language, code ->
                                        Column(Modifier.fillMaxWidth().padding(vertical = 8.dp)) {
                                            Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                                                Text(language.ifBlank { "text" }, style = MaterialTheme.typography.labelSmall, modifier = Modifier.weight(1f))
                                                TextButton(onClick = { clipboard.setText(AnnotatedString(code)) }) { Text("复制代码") }
                                            }
                                            val dark = colors.surface.luminance() < 0.5f
                                            Text(highlightCodeBlock(code, language, dark), fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace, modifier = Modifier.horizontalScroll(rememberScrollState()))
                                        }
                                    }
                                }
                            }
                        }
                        if (message.status != "complete") Text(if (message.status == "streaming") "正在生成…" else "生成已停止", style = MaterialTheme.typography.labelSmall, color = colors.onSurfaceVariant)
                        Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                            IconButton(onClick = { clipboard.setText(AnnotatedString(message.content)) }) { Icon(Icons.Rounded.ContentCopy, "复制", Modifier.size(16.dp)) }
                            if (message.role == "user") IconButton(enabled = !disabled, onClick = { input = message.content; images = message.images; editId = message.id }) { Icon(Icons.Rounded.Edit, "编辑并重发", Modifier.size(16.dp)) }
                            if (message.role == "assistant" && chat.messages.lastOrNull()?.id == message.id) TextButton(enabled = !disabled, onClick = { send(true) }) { Text("重新生成") }
                            if (message.totalTokens > 0) Text("${message.totalTokens} tokens", style = MaterialTheme.typography.labelSmall, color = colors.onSurfaceVariant)
                        }
                    }
                }
            }
        }
        if (error.isNotEmpty()) Text(error, color = colors.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 16.dp))
        if (remoteBusy && !busy) Text("其他窗口正在生成，回复会自动同步。", modifier = Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.bodySmall)
        Surface(Modifier.fillMaxWidth().padding(10.dp), shape = MaterialTheme.shapes.extraLarge, color = colors.surfaceContainer) {
            Column(Modifier.padding(10.dp)) {
                if (editId.isNotEmpty()) Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                    Text("编辑提问将替换后续消息", style = MaterialTheme.typography.labelSmall, modifier = Modifier.weight(1f))
                    TextButton(onClick = { editId = ""; input = ""; images = emptyList() }) { Text("取消") }
                }
                if (images.isNotEmpty()) Row {
                    images.forEach { image ->
                        Column(Modifier.width(76.dp)) {
                            QuickChatThumbnail(api, image, Modifier.size(64.dp))
                            TextButton(enabled = !disabled, onClick = { images = images.filterNot { it.id == image.id } }) { Text("移除") }
                        }
                    }
                }
                // Android's native receive-content pipeline accepts pasted images from clipboard and IME.
                AndroidView(
                    modifier = Modifier.fillMaxWidth().heightIn(min = 70.dp, max = 150.dp),
                    factory = { ctx -> EditText(ctx).apply {
                        hint = "输入问题，或粘贴图片…"; setTextColor(colors.onSurface.toArgb()); setHintTextColor(colors.onSurfaceVariant.toArgb())
                        setBackgroundColor(android.graphics.Color.TRANSPARENT); textSize = 16f; minLines = 2; maxLines = 5
                        inputType = android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_FLAG_MULTI_LINE or android.text.InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
                        filters = arrayOf(android.text.InputFilter.LengthFilter(64000))
                        addTextChangedListener(object : android.text.TextWatcher {
                            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) { }
                            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) { input = s?.toString().orEmpty() }
                            override fun afterTextChanged(s: android.text.Editable?) { }
                        })
                    } },
                    update = { view ->
                        view.isEnabled = loaded && !busy && !remoteBusy
                        view.setTextColor(colors.onSurface.toArgb()); view.setHintTextColor(colors.onSurfaceVariant.toArgb())
                        if (view.text.toString() != input) { view.setText(input); view.setSelection(view.text.length) }
                        ViewCompat.setOnReceiveContentListener(view, arrayOf("image/*")) { _, content ->
                            val uris = (0 until content.clip.itemCount).mapNotNull { content.clip.getItemAt(it).uri }
                            if (uris.isEmpty() || disabled) content else {
                                upload(uris)
                                val remaining = content.partition { it.uri != null }.second
                                remaining
                            }
                        }
                    },
                )
                Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                    IconButton(enabled = !disabled, onClick = { picker.launch("image/*") }) { Icon(Icons.Rounded.AddPhotoAlternate, "添加图片") }
                    Box(Modifier.weight(1f)) {
                        TextButton(enabled = !disabled, onClick = { modelMenu = true }) { Text(chat.model.ifBlank { "默认模型" }, maxLines = 1) }
                        DropdownMenu(expanded = modelMenu, onDismissRequest = { modelMenu = false }) {
                            models.forEach { model -> DropdownMenuItem(text = { Text(model.id) }, onClick = { chat = chat.copy(model = model.id, reasoningEffort = ""); modelMenu = false }) }
                        }
                    }
                    val efforts = models.find { it.id == chat.model }?.reasoningEfforts.orEmpty()
                    if (efforts.isNotEmpty()) Box {
                        TextButton(enabled = !disabled, onClick = { effortMenu = true }) { Text(chat.reasoningEffort.ifBlank { "思考" }) }
                        DropdownMenu(expanded = effortMenu, onDismissRequest = { effortMenu = false }) {
                            (listOf("") + efforts).forEach { effort -> DropdownMenuItem(text = { Text(effort.ifBlank { "默认" }) }, onClick = { chat = chat.copy(reasoningEffort = effort); effortMenu = false }) }
                        }
                    }
                    if (busy) IconButton(onClick = { streamJob?.cancel() }) { Icon(Icons.Rounded.Stop, "停止生成") }
                    else IconButton(enabled = !disabled && configured && (input.isNotBlank() || images.isNotEmpty()), onClick = { send() }) { Icon(Icons.AutoMirrored.Rounded.Send, "发送", tint = colors.primary) }
                }
                if (uploading) LinearProgressIndicator(Modifier.fillMaxWidth())
            }
        }
    }
    if (confirmClear) AlertDialog(onDismissRequest = { confirmClear = false }, title = { Text("新对话") }, text = { Text("将清空当前对话，是否继续？") },
        confirmButton = { TextButton(onClick = {
            confirmClear = false
            scope.launch {
                try { chat = api.clearQuickChat(chat.revision); input = ""; images = emptyList(); editId = ""; error = "" }
                catch (e: Exception) { error = e.message ?: "清空失败" }
            }
        }) { Text("新对话") } }, dismissButton = { TextButton(onClick = { confirmClear = false }) { Text("取消") } })
}

private fun java.io.InputStream.readBytesBounded(max: Int): ByteArray {
    val output = java.io.ByteArrayOutputStream()
    val buffer = ByteArray(8192)
    while (true) {
        val n = read(buffer); if (n < 0) break
        if (output.size() + n > max) throw IllegalArgumentException("图片不能超过 8 MB")
        output.write(buffer, 0, n)
    }
    return output.toByteArray()
}

@Composable
private fun QuickChatThumbnail(api: JeexApi, image: QuickChatImage, modifier: Modifier = Modifier.fillMaxWidth().heightIn(max = 200.dp)) {
    val bitmap by produceState<androidx.compose.ui.graphics.ImageBitmap?>(null, api, image.id) {
        try {
            val bytes = api.quickChatImage(image.id)
            value = withContext(Dispatchers.Default) {
                val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
                val options = BitmapFactory.Options().apply { inSampleSize = maxOf(1, maxOf(bounds.outWidth, bounds.outHeight) / 1000) }
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)?.asImageBitmap()
            }
        } catch (e: CancellationException) { throw e } catch (_: Exception) { }
    }
    if (bitmap != null) Image(bitmap!!, image.name, modifier.padding(vertical = 4.dp))
    else Text(image.name.ifBlank { "图片" }, style = MaterialTheme.typography.labelSmall)
}
