package app.jeex.terminal.feature.ai

import android.content.Context
import android.widget.Toast
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsTopHeight
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.KeyboardReturn
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.ContentPaste
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.OpenInFull
import androidx.compose.material.icons.rounded.LinkOff
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import app.jeex.terminal.core.net.ObserveNetworkRecovery
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import app.jeex.terminal.core.model.AiControls
import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiStream
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.EmptyBlock
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlin.math.abs

// Keeps the chosen conversation across tab switches; the screen itself is
// removed from the composition when another tab is shown.
// A message must reach the CLI even if the reader leaves this screen before
// the request returns; the next entry re-reads the transcript from the server.
private val aiSendScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AiScreen(api: JeexApi, active: Boolean = true, onBack: () -> Unit) {
    val context = LocalContext.current
    val store = remember(api) { AiBindingStore(context, api.json, api.auth) }
    var bindings by remember { mutableStateOf(store.load()) }
    var sessions by remember { mutableStateOf<List<SessionRecord>>(emptyList()) }
    var hosts by remember { mutableStateOf<List<Host>>(emptyList()) }
    var loading by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf<String?>(null) }
    var currentId by remember {
        mutableStateOf(bindings.maxByOrNull { it.lastUsedAt }?.sessionId.orEmpty())
    }
    var showBind by remember { mutableStateOf(bindings.isEmpty()) }
    var switchOpen by remember { mutableStateOf(false) }
    var refreshKey by remember { mutableStateOf(0) }
    var chromeVisible by remember { mutableStateOf(true) }
    var inForeground by remember { mutableStateOf(true) }
    val scope = rememberCoroutineScope()

    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner) {
        var wasBackgrounded = false
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_STOP -> {
                    wasBackgrounded = true
                    inForeground = false
                }
                Lifecycle.Event.ON_START -> {
                    inForeground = true
                    if (wasBackgrounded) {
                        wasBackgrounded = false
                        if (sessions.isEmpty() || error != null) refreshKey++
                    }
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    ObserveNetworkRecovery(enabled = active && inForeground) {
        if (sessions.isEmpty() || error != null) refreshKey++
    }

    LaunchedEffect(refreshKey) {
        loading = true
        try {
            sessions = api.sessions()
                .filter { it.isActive }
                .sortedByDescending { it.updatedAt }
            hosts = runCatching { api.hosts() }.getOrDefault(emptyList())
            error = null
        } catch (failure: Exception) {
            error = failure.message ?: "读取会话失败"
        } finally {
            loading = false
        }
    }

    LaunchedEffect(bindings, currentId) {
        if (bindings.isEmpty()) {
            showBind = true
            currentId = ""
        } else if (bindings.none { it.sessionId == currentId }) {
            currentId = bindings.maxByOrNull { it.lastUsedAt }?.sessionId.orEmpty()
        }
    }

    LaunchedEffect(currentId, showBind) {
        if (!showBind && currentId.isNotBlank()) {
            val updated = store.touch(currentId)
            if (updated != bindings) bindings = updated
        }
    }
    LaunchedEffect(currentId) { chromeVisible = true }

    val current = remember(bindings, currentId) {
        bindings.firstOrNull { it.sessionId == currentId }
            ?: bindings.maxByOrNull { it.lastUsedAt }
    }
    val selected = remember(current, sessions) {
        current?.let { binding -> sessions.firstOrNull { it.id == binding.sessionId } }
    }
    val activeIds = remember(sessions) { sessions.mapTo(HashSet()) { it.id } }

    fun unbind(sessionId: String) {
        val remaining = store.remove(sessionId)
        bindings = remaining
        if (currentId == sessionId) {
            currentId = remaining.maxByOrNull { it.lastUsedAt }?.sessionId.orEmpty()
        }
        if (remaining.isEmpty()) showBind = true
    }

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        topBar = {
            Column {
                Spacer(Modifier.windowInsetsTopHeight(WindowInsets.statusBars))
                if (showBind) {
                    BindingTopBar(
                        boundCount = bindings.size,
                        onBack = onBack,
                        onRefresh = { refreshKey++ },
                    )
                } else {
                    AnimatedVisibility(
                        visible = chromeVisible,
                        enter = expandVertically(tween(200)) + fadeIn(tween(200)),
                        exit = shrinkVertically(tween(200)) + fadeOut(tween(160)),
                    ) {
                        ConversationTopBar(
                            binding = current,
                            bindings = bindings,
                            activeIds = activeIds,
                            selectedId = currentId,
                            switchOpen = switchOpen,
                            onSwitchOpen = { switchOpen = it },
                            onSelect = { id ->
                                currentId = id
                                switchOpen = false
                            },
                            onManage = {
                                switchOpen = false
                                showBind = true
                            },
                            onRefresh = { refreshKey++ },
                            onBack = onBack,
                        )
                    }
                }
            }
        },
    ) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            when {
                loading && sessions.isEmpty() -> LoadingBlock("正在读取会话")
                error != null && sessions.isEmpty() -> ErrorBlock(error.orEmpty()) {
                    refreshKey++
                }

                showBind -> AiBindingScreen(
                    api = api,
                    sessions = sessions,
                    hosts = hosts,
                    bindings = bindings,
                    initialHostId = current?.hostId.orEmpty(),
                    refreshKey = refreshKey,
                    onOpen = { id ->
                        currentId = id
                        showBind = false
                    },
                    onBind = { session, info ->
                        val now = System.currentTimeMillis()
                        val binding = AiBinding(
                            sessionId = session.id,
                            hostId = session.hostId,
                            hostName = hosts.firstOrNull { it.id == session.hostId }?.name
                                ?: session.hostId,
                            title = session.name.ifBlank {
                                info.label.ifBlank { "未命名会话" }
                            },
                            cli = info.cli,
                            label = info.label,
                            directory = info.directory,
                            boundAt = now,
                            lastUsedAt = now,
                        )
                        bindings = store.upsert(binding)
                        currentId = session.id
                        showBind = false
                    },
                    onUnbind = { unbind(it) },
                )

                current == null -> EmptyBlock(
                    "还没有绑定 AI 会话",
                    "先绑定一个正在运行 Codex、Claude Code 或 Antigravity 的终端会话",
                )

                selected == null -> StaleBindingNotice(
                    binding = current,
                    onRebind = { showBind = true },
                    onUnbind = { unbind(current.sessionId) },
                )

                else -> AiConversation(
                    api = api,
                    session = selected,
                    active = active && inForeground,
                    chromeVisible = chromeVisible,
                    onChromeVisibilityChange = { chromeVisible = it },
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun BindingTopBar(boundCount: Int, onBack: () -> Unit, onRefresh: () -> Unit) {
    TopAppBar(
        windowInsets = WindowInsets(0, 0, 0, 0),
        navigationIcon = {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回")
            }
        },
        title = {
            Column {
                Text("AI 会话")
                Text(
                    text = if (boundCount > 0) {
                        "已绑定 " + boundCount + " 个 · 可继续绑定"
                    } else {
                        "选择要绑定的终端"
                    },
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        },
        actions = {
            IconButton(onClick = onRefresh) {
                Icon(Icons.Rounded.Refresh, contentDescription = "刷新会话")
            }
        },
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ConversationTopBar(
    binding: AiBinding?,
    bindings: List<AiBinding>,
    activeIds: Set<String>,
    selectedId: String,
    switchOpen: Boolean,
    onSwitchOpen: (Boolean) -> Unit,
    onSelect: (String) -> Unit,
    onManage: () -> Unit,
    onRefresh: () -> Unit,
    onBack: () -> Unit,
) {
    TopAppBar(
        windowInsets = WindowInsets(0, 0, 0, 0),
        navigationIcon = {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回")
            }
        },
        title = {
            Column {
                Text("AI 对话")
                Text(
                    text = binding?.title?.takeIf { it.isNotBlank() }
                        ?: binding?.hostName?.takeIf { it.isNotBlank() }
                        ?: "选择会话",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        },
        actions = {
            Box {
                IconButton(
                    onClick = { onSwitchOpen(true) },
                    enabled = bindings.isNotEmpty(),
                ) {
                    Icon(Icons.Rounded.ExpandMore, contentDescription = "切换会话")
                }
                DropdownMenu(
                    expanded = switchOpen,
                    onDismissRequest = { onSwitchOpen(false) },
                ) {
                    bindings.sortedByDescending { it.lastUsedAt }.forEach { item ->
                        DropdownMenuItem(
                            text = {
                                Column {
                                    Text(
                                        text = item.title.ifBlank { "未命名会话" },
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Text(
                                        text = listOf(
                                            item.hostName.ifBlank { item.hostId },
                                            aiToolName(item.cli, item.label),
                                        ).filter { it.isNotBlank() }.joinToString(" · "),
                                        style = MaterialTheme.typography.labelSmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            },
                            leadingIcon = {
                                Icon(aiToolIcon(item.cli), contentDescription = null)
                            },
                            trailingIcon = {
                                if (item.sessionId == selectedId) {
                                    Icon(
                                        Icons.Rounded.Check,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.primary,
                                    )
                                }
                            },
                            enabled = activeIds.contains(item.sessionId),
                            onClick = { onSelect(item.sessionId) },
                        )
                    }
                    HorizontalDivider()
                    DropdownMenuItem(
                        text = { Text("管理绑定 / 绑定新会话") },
                        leadingIcon = { Icon(Icons.Rounded.Add, contentDescription = null) },
                        onClick = onManage,
                    )
                }
            }
            IconButton(onClick = onRefresh) {
                Icon(Icons.Rounded.Refresh, contentDescription = "刷新会话")
            }
        },
    )
}

@Composable
private fun StaleBindingNotice(
    binding: AiBinding,
    onRebind: () -> Unit,
    onUnbind: () -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxSize().padding(32.dp),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Surface(
            color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.7f),
            shape = CircleShape,
            modifier = Modifier.size(56.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                Icon(
                    Icons.Rounded.LinkOff,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onErrorContainer,
                    modifier = Modifier.size(26.dp),
                )
            }
        }
        Text(
            text = "会话已结束",
            style = MaterialTheme.typography.titleMedium,
            modifier = Modifier.padding(top = 14.dp),
        )
        Text(
            text = binding.title.ifBlank { binding.hostName },
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
            modifier = Modifier.padding(top = 6.dp),
        )
        Row(Modifier.padding(top = 16.dp)) {
            TextButton(onClick = onRebind) { Text("重新绑定") }
            TextButton(onClick = onUnbind) { Text("解绑") }
        }
    }
}

@Composable
private fun AiConversation(
    api: JeexApi,
    session: SessionRecord,
    active: Boolean,
    chromeVisible: Boolean,
    onChromeVisibilityChange: (Boolean) -> Unit,
) {
    val sessionId = session.id
    val listState = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val density = LocalDensity.current
    val enterPrefs = remember {
        context.getSharedPreferences("jeex_terminal", Context.MODE_PRIVATE)
    }

    var info by remember(sessionId) { mutableStateOf<AiInfo?>(null) }
    var messages by remember(sessionId) { mutableStateOf<List<AiMessage>>(emptyList()) }
    var turnState by remember(sessionId) { mutableStateOf("") }
    var error by remember(sessionId) { mutableStateOf<String?>(null) }
    var loading by remember(sessionId) { mutableStateOf(true) }
    var sending by remember(sessionId) { mutableStateOf(false) }
    var signature by remember(sessionId) { mutableStateOf("") }
    var after by remember(sessionId) { mutableStateOf("") }
    var record by remember(sessionId) { mutableStateOf("") }
    var enterSends by remember(sessionId) {
        mutableStateOf(enterPrefs.getBoolean("aiEnterSends", true))
    }
    var pollTick by remember(sessionId) { mutableStateOf(0) }
    var lastSentAt by remember(sessionId) { mutableStateOf(0L) }
    var localSeq by remember(sessionId) { mutableStateOf(0) }
    var runningSince by remember(sessionId) { mutableStateOf(0L) }
    var pendingSend by remember(sessionId) { mutableStateOf(false) }
    // A running CLI writes its resume record with the first prompt, so a bound
    // conversation without a record yet is empty rather than unavailable.
    var pendingTranscript by remember(sessionId) { mutableStateOf(false) }
    var lastRestoreAt by remember(sessionId) { mutableStateOf(0L) }
    var restoreTries by remember(sessionId) { mutableStateOf(0) }
    var controls by remember(sessionId) { mutableStateOf<AiControls?>(null) }
    var controlsOpen by remember(sessionId) { mutableStateOf(false) }
    var controlsLoading by remember(sessionId) { mutableStateOf(false) }
    var controlsError by remember(sessionId) { mutableStateOf<String?>(null) }
    var controlsAt by remember(sessionId) { mutableStateOf(0L) }
    var controlBusy by remember(sessionId) { mutableStateOf("") }
    // Codex / Claude / agy only re-log their model on the next turn, so a
    // successful switch is shown optimistically until the record catches up.
    var appliedModel by remember(sessionId) { mutableStateOf("") }
    var appliedEffort by remember(sessionId) { mutableStateOf("") }
    var appliedAt by remember(sessionId) { mutableStateOf(0L) }

    // A delivered message whose turn start the CLI has not logged yet is still
    // an active turn; without it the composer would look idle right after send.
    val effectiveTurnState = when {
        turnState == "running" || pendingSend -> "running"
        turnState == "awaiting_input" -> "awaiting_input"
        messages.isNotEmpty() -> "idle"
        else -> ""
    }

    LaunchedEffect(effectiveTurnState) {
        if (effectiveTurnState == "running") {
            if (runningSince == 0L) runningSince = System.currentTimeMillis()
        } else {
            runningSince = 0L
        }
    }

    suspend fun applyStream(stream: AiStream) {
        // The server reports the CLI's live turn boundary on every poll, so the
        // badge follows Codex / Claude even when no message changed.
        if (signature != stream.signature) signature = stream.signature
        if (record != stream.record) record = stream.record
        if (turnState != stream.turnState) turnState = stream.turnState
        if (pendingTranscript != stream.pending) pendingTranscript = stream.pending
        if (stream.turnState == "running" && runningSince == 0L) {
            // Re-entry mid-turn: count from the prompt that opened the turn
            // instead of from this screen opening.
            runningSince = stream.messages
                .lastOrNull { it.role.equals("user", ignoreCase = true) }
                ?.timestamp
                ?.let { parseAiTimestamp(it) }
                ?: System.currentTimeMillis()
        }
        if (stream.changed) {
            val currentMessages = messages
            val (merged, hasNewAssistant) = withContext(Dispatchers.Default) {
                val previousAssistant = if (pendingSend) {
                    currentMessages
                        .filter { it.role.equals("assistant", ignoreCase = true) }
                        .mapTo(HashSet()) { it.id }
                } else {
                    emptySet()
                }
                val result = mergeAiTranscript(currentMessages, stream)
                val replied = pendingSend && result.messages.any {
                    it.role.equals("assistant", ignoreCase = true) && it.id !in previousAssistant
                }
                result to replied
            }
            messages = merged.messages
            if (merged.lastTranscriptId.isNotEmpty() && after != merged.lastTranscriptId) {
                after = merged.lastTranscriptId
            }
            if (stream.turnState == "running" || hasNewAssistant) {
                pendingSend = false
            }
        } else if (stream.turnState == "running") {
            pendingSend = false
        }
    }

    ObserveNetworkRecovery(enabled = active) {
        error = null
        pollTick++
    }

    LaunchedEffect(sessionId, pollTick, active) {
        if (!active) return@LaunchedEffect
        error = null
        while (isActive) {
            try {
                // Re-detect only while the terminal has no recognised CLI: a
                // bound Antigravity session stays detected but unstreamable.
                if (info == null || info?.cli.isNullOrBlank()) {
                    info = api.aiInfo(sessionId)
                }
                if (info?.available == true) {
                    val stream = api.aiTranscript(
                        sessionId = sessionId,
                        since = signature,
                        after = after,
                        record = record,
                    )
                    applyStream(stream)
                    error = null
                }
            } catch (failure: ApiException) {
                error = failure.message
                if (failure.code == "session_not_attached" &&
                    System.currentTimeMillis() - lastRestoreAt > 5_000
                ) {
                    // Entering the conversation must read the CLI's live state,
                    // which needs the terminal attached again after a restart.
                    lastRestoreAt = System.currentTimeMillis()
                    restoreTries += 1
                    runCatching {
                        api.restoreSession(sessionId)
                        error = null
                        pollTick++
                    }
                }
                if (failure.status == 409 || failure.status == 404) {
                    info = null
                }
            } catch (failure: Exception) {
                error = failure.message ?: "读取会话失败"
            }
            loading = false
            val recent = lastSentAt > 0 && System.currentTimeMillis() - lastSentAt < 10_000
            delay(
                when {
                    info?.available != true -> 5000L
                    recent -> 800L
                    effectiveTurnState == "running" -> 1400L
                    else -> 2500L
                },
            )
        }
    }

    fun mergeControls(fresh: AiControls) {
        var merged = fresh
        if (appliedAt > 0 && System.currentTimeMillis() - appliedAt < 10 * 60_000) {
            if (appliedModel.isNotEmpty()) {
                if (fresh.model == appliedModel) appliedModel = "" else merged = merged.copy(model = appliedModel)
            }
            if (appliedEffort.isNotEmpty()) {
                if (fresh.effort == appliedEffort) appliedEffort = "" else merged = merged.copy(effort = appliedEffort)
            }
        }
        controls = merged
        controlsAt = System.currentTimeMillis()
    }

    fun reloadControls() {
        if (controlsLoading) return
        controlsLoading = true
        scope.launch {
            try {
                mergeControls(api.aiControls(sessionId))
                controlsError = null
            } catch (failure: Exception) {
                if (controls == null) controlsError = failure.message ?: "读取模型信息失败"
            } finally {
                controlsLoading = false
            }
        }
    }

    fun applyControl(action: String, model: String = "", effort: String = "") {
        if (controlBusy.isNotEmpty()) return
        scope.launch {
            controlBusy = action
            try {
                val result = api.aiControl(sessionId, action, model, effort)
                if (action == "model" || action == "effort") {
                    val nextModel = result.model.ifBlank { model }.ifBlank { controls?.model.orEmpty() }
                    val nextEffort = result.effort.ifBlank { effort }
                    appliedModel = nextModel
                    appliedEffort = nextEffort
                    appliedAt = System.currentTimeMillis()
                    val efforts = controls?.models?.firstOrNull { it.id == nextModel }?.efforts
                        ?.takeIf { it.isNotEmpty() } ?: controls?.efforts.orEmpty()
                    controls = controls?.copy(model = nextModel, effort = nextEffort, efforts = efforts)
                    val message = if (action == "model") {
                        "已切换到 " + (controls?.models?.firstOrNull { it.id == nextModel }?.name ?: nextModel)
                    } else {
                        "推理强度已设为 " + aiEffortLabel(nextEffort)
                    }
                    Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
                } else {
                    Toast.makeText(context, "已请求压缩上下文", Toast.LENGTH_SHORT).show()
                }
                controlsError = null
            } catch (failure: Exception) {
                val message = failure.message ?: "操作失败"
                controlsError = message
                Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
            } finally {
                controlBusy = ""
            }
        }
    }

    LaunchedEffect(sessionId) {
        // Give the transcript probe a moment so a restored terminal is attached.
        delay(900)
        reloadControls()
    }

    LaunchedEffect(effectiveTurnState, controlsOpen) {
        // Usage only moves when a turn ends; the sheet also refreshes on open.
        if (controlsOpen || effectiveTurnState != "running") {
            if (controls != null && System.currentTimeMillis() - controlsAt < 10_000) return@LaunchedEffect
            reloadControls()
        }
    }

    // Collapsing or expanding the chrome resizes the viewport, which moves the
    // first visible row by itself; programmatic scrolling does the same. Both
    // must stay out of the gesture detector.
    val quietUntil = remember { longArrayOf(0L) }

    LaunchedEffect(messages.size, effectiveTurnState) {
        val extra = if (effectiveTurnState == "running") 1 else 0
        if (messages.isNotEmpty() || extra > 0) {
            quietUntil[0] = System.currentTimeMillis() + 800L
            listState.animateScrollToItem(messages.size + extra - 1)
        }
    }

    val chromeState = rememberUpdatedState(chromeVisible)
    val onChromeChange = rememberUpdatedState(onChromeVisibilityChange)

    LaunchedEffect(listState) {
        // Scrolling down (toward newer rows) hands the chrome's space to the
        // transcript; scrolling back up brings it in again.
        val threshold = with(density) { 28.dp.toPx() }
        var lastIndex = listState.firstVisibleItemIndex
        var lastOffset = listState.firstVisibleItemScrollOffset
        var lastDirection = 0
        var travelled = 0f
        snapshotFlow {
            listState.firstVisibleItemIndex to listState.firstVisibleItemScrollOffset
        }.collect { (index, offset) ->
            if (System.currentTimeMillis() < quietUntil[0]) {
                lastIndex = index
                lastOffset = offset
                return@collect
            }
            val direction = when {
                index > lastIndex -> 1
                index < lastIndex -> -1
                else -> (offset - lastOffset).coerceIn(-1, 1)
            }
            if (direction != 0) {
                if (direction != lastDirection) travelled = 0f
                travelled += if (index != lastIndex) {
                    threshold
                } else {
                    abs((offset - lastOffset).toFloat())
                }
                if (travelled >= threshold) {
                    val visible = direction < 0
                    if (visible != chromeState.value) {
                        onChromeChange.value(visible)
                        quietUntil[0] = System.currentTimeMillis() + 350L
                    }
                    travelled = 0f
                }
                lastDirection = direction
            }
            lastIndex = index
            lastOffset = offset
        }
    }

    val inputEnabled = info?.available == true && info?.inputAvailable != false
    val unavailable = when {
        info?.available == false && info?.cli == "agy" ->
            "无法确认 Antigravity 的会话记录；审批选择请在终端页完成"
        info?.available == false ->
            info?.reason?.takeIf { it.isNotBlank() } ?: "当前会话没有可用的 AI 对话"
        messages.isEmpty() && error != null -> error
        else -> null
    }

    fun send(rawText: String, onRestoreDraft: (String) -> Unit) {
        val text = rawText.trim()
        if (text.isEmpty() || !inputEnabled || sending) return
        sending = true
        localSeq += 1
        val localId = LOCAL_AI_MESSAGE_PREFIX + localSeq
        messages = messages + AiMessage(id = localId, role = "user", content = text)
        pendingSend = true
        // The request outlives this screen so leaving mid-send never loses the
        // message; the next entry re-reads the transcript from the server.
        aiSendScope.launch {
            try {
                api.aiSend(sessionId, text)
                // Keep the cursors: the next poll asks only for what the CLI
                // appended instead of downloading the whole history again.
                lastSentAt = System.currentTimeMillis()
                pollTick++
            } catch (failure: Exception) {
                error = failure.message
                pendingSend = false
                messages = messages.filterNot { it.id == localId }
                onRestoreDraft(text)
            } finally {
                sending = false
            }
        }
    }

    val cli = info?.cli.orEmpty()
    val senderFallback = remember(controls?.model, controls?.models, cli) {
        aiModelDisplayName(
            controls?.model.orEmpty(),
            controls?.models.orEmpty(),
        ).ifBlank { aiSenderName(cli) }
    }
    val fallbackModel = remember(messages) {
        messages.lastOrNull {
            it.role.equals("assistant", ignoreCase = true) && it.model.isNotBlank()
        }?.model.orEmpty()
    }

    Column(Modifier.fillMaxSize().imePadding()) {
        // The nav row collapses on scroll; this status row stays so the
        // live turn state and elapsed time never scroll out of sight.
        ConversationHeader(
            info = info,
            turnState = effectiveTurnState,
            runningSince = runningSince,
        )

        Box(Modifier.fillMaxWidth().weight(1f)) {
            when {
                loading && messages.isEmpty() -> Box(
                    modifier = Modifier.fillMaxSize(),
                    contentAlignment = Alignment.Center,
                ) {
                    CircularProgressIndicator()
                }

                unavailable != null && messages.isEmpty() -> ConversationNotice(
                    title = if (info?.cli == "agy") "Antigravity 会话已绑定" else "还没有可用的对话",
                    message = unavailable,
                    cli = info?.cli.orEmpty(),
                )

                messages.isEmpty() && effectiveTurnState == "running" -> ConversationNotice(
                    title = "正在执行",
                    message = "任务已提交，回复会实时显示在这里。",
                    cli = info?.cli.orEmpty(),
                )

                messages.isEmpty() && (pendingTranscript || info?.available == true) ->
                    ConversationNotice(
                        title = "对话已就绪",
                        message = "这条会话还没有消息，在下方发送第一条后会自动同步回复。",
                        cli = info?.cli.orEmpty(),
                )

                messages.isEmpty() -> ConversationNotice(
                    title = "对话已就绪",
                    message = "在终端里启动 Codex 或 Claude Code，消息会自动出现在这里。",
                    cli = info?.cli.orEmpty(),
                )

                else -> LazyColumn(
                    state = listState,
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    itemsIndexed(messages, key = { _, message -> message.id }) { _, message ->
                        MessageBubble(
                            message = message,
                            cli = cli,
                            senderFallback = senderFallback,
                        )
                    }
                    if (effectiveTurnState == "running") {
                        item(key = "typing") { TypingIndicator(cli = cli) }
                    }
                }
            }
        }

        if (error != null && messages.isNotEmpty()) {
            Surface(
                color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.55f),
                shape = RoundedCornerShape(10.dp),
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp),
            ) {
                Text(
                    text = error.orEmpty(),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onErrorContainer,
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                )
            }
        }

        fun interrupt() {
            scope.launch {
                try {
                    api.aiInterrupt(sessionId)
                    // The cancel request releases the local guard; the next poll
                    // confirms the CLI's own boundary.
                    pendingSend = false
                } catch (failure: Exception) {
                    error = failure.message
                }
            }
        }

        Composer(
            sessionId = sessionId,
            enabled = inputEnabled,
            running = effectiveTurnState == "running",
            sending = sending,
            enterSends = enterSends,
            onToggleEnterSends = {
                enterSends = !enterSends
                enterPrefs.edit().putBoolean("aiEnterSends", enterSends).apply()
            },
            placeholder = when {
                !inputEnabled -> "当前会话不可输入"
                effectiveTurnState == "running" -> "先写下一条需求…"
                else -> "输入需求…"
            },
            controls = controls,
            fallbackModel = fallbackModel,
            onOpenControls = { controlsOpen = true },
            onStop = { interrupt() },
            onSend = { text, restore -> send(text, restore) },
        )
    }

    if (controlsOpen) {
        AiControlsSheet(
            controls = controls,
            loading = controlsLoading,
            error = controlsError,
            running = effectiveTurnState == "running",
            busy = controlBusy,
            onDismiss = { controlsOpen = false },
            onReload = { reloadControls() },
            onModel = { id ->
                val choice = controls?.models?.firstOrNull { it.id == id }
                val currentEffort = controls?.effort.orEmpty()
                // Antigravity encodes the reasoning level in the model id, so
                // keep the effort readout in step with the picked variant.
                val suffixEffort = if (controls?.cli == "agy") {
                    aiEffortFromModelID(id)
                } else {
                    ""
                }
                val effort = when {
                    suffixEffort.isNotEmpty() -> suffixEffort
                    choice == null -> ""
                    choice.efforts.contains(currentEffort) -> currentEffort
                    else -> choice.defaultEffort.ifBlank { choice.efforts.firstOrNull().orEmpty() }
                }
                applyControl("model", id, effort)
            },
            onEffort = { level -> applyControl("effort", controls?.model.orEmpty(), level) },
            onCompact = { applyControl("compact") },
        )
    }
}

@Composable
private fun ConversationHeader(
    info: AiInfo?,
    turnState: String,
    runningSince: Long,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(start = 16.dp, end = 16.dp, top = 6.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val cli = info?.cli.orEmpty()
        Surface(
            color = aiBrandContainer(cli),
            shape = CircleShape,
            modifier = Modifier.size(38.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                AiBrandIcon(cli = cli, size = 20.dp)
            }
        }
        Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
            Text(
                text = info?.label?.takeIf { it.isNotBlank() } ?: "AI 对话",
                style = MaterialTheme.typography.titleSmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            val directory = info?.directory?.takeIf { it.isNotBlank() }
            if (directory != null) {
                Text(
                    text = directory,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        TurnBadge(turnState = turnState, runningSince = runningSince)
    }
}

@Composable
private fun ConversationNotice(title: String, message: String, cli: String) {
    Column(
        modifier = Modifier.fillMaxSize().padding(horizontal = 32.dp),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Surface(
            color = aiBrandContainer(cli),
            shape = CircleShape,
            modifier = Modifier.size(56.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                AiBrandIcon(cli = cli, size = 30.dp)
            }
        }
        Text(
            text = title,
            style = MaterialTheme.typography.titleMedium,
            modifier = Modifier.padding(top = 14.dp),
        )
        Text(
            text = message,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
            modifier = Modifier.padding(top = 6.dp),
        )
    }
}

@Composable
private fun Composer(
    sessionId: String,
    enabled: Boolean,
    running: Boolean,
    sending: Boolean,
    enterSends: Boolean,
    onToggleEnterSends: () -> Unit,
    placeholder: String,
    controls: AiControls?,
    fallbackModel: String,
    onOpenControls: () -> Unit,
    onStop: () -> Unit,
    onSend: (String, (String) -> Unit) -> Unit,
) {
    val clipboard = LocalClipboardManager.current
    val focusRequester = remember { FocusRequester() }
    var value by remember(sessionId) { mutableStateOf("") }
    var attachOpen by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<String?>(null) }

    fun pasteText() {
        val text = clipboard.getText()?.text
        if (text.isNullOrBlank()) return
        value = if (value.isBlank()) text else value.trimEnd() + "\n" + text
    }

    fun submit() {
        if (!enabled) {
            notice = "当前会话不可输入"
            return
        }
        if (running) {
            notice = "当前任务仍在执行，草稿已保留"
            return
        }
        if (value.isBlank() || sending) return
        val pending = value
        value = ""
        notice = null
        onSend(pending) { failedText ->
            if (value.isBlank()) value = failedText
        }
        // Sending must not steal focus: the keyboard stays up for the next turn.
        focusRequester.requestFocus()
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(start = 12.dp, end = 12.dp, top = 4.dp, bottom = 10.dp),
    ) {
        notice?.let { message ->
            Text(
                text = message,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.tertiary,
                modifier = Modifier.padding(start = 14.dp, bottom = 6.dp),
            )
        }
        Surface(
            shape = RoundedCornerShape(22.dp),
            color = MaterialTheme.colorScheme.surfaceContainerHigh,
            shadowElevation = 2.dp,
            border = BorderStroke(
                0.5.dp,
                MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f),
            ),
        ) {
            Column(modifier = Modifier.fillMaxWidth()) {
                val inputStyle = MaterialTheme.typography.bodyLarge.copy(
                    color = MaterialTheme.colorScheme.onSurface,
                    lineHeight = 22.sp,
                )
                BasicTextField(
                    value = value,
                    onValueChange = {
                        notice = null
                        value = it
                    },
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = 42.dp)
                        .padding(start = 16.dp, end = 16.dp, top = 12.dp, bottom = 6.dp)
                        .focusRequester(focusRequester),
                    enabled = true,
                    readOnly = !enabled,
                    textStyle = inputStyle,
                    cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                    maxLines = 5,
                    keyboardOptions = KeyboardOptions(
                        imeAction = if (enterSends) ImeAction.Send else ImeAction.Default,
                    ),
                    keyboardActions = KeyboardActions(onSend = { submit() }),
                    decorationBox = { innerTextField ->
                        Box(
                            modifier = Modifier.fillMaxWidth(),
                            contentAlignment = Alignment.CenterStart,
                        ) {
                            if (value.isEmpty()) {
                                Text(
                                    text = placeholder,
                                    style = inputStyle,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            innerTextField()
                        }
                    },
                )

                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 8.dp, end = 8.dp, top = 2.dp, bottom = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box {
                        Surface(
                            onClick = { attachOpen = true },
                            shape = CircleShape,
                            color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.7f),
                            modifier = Modifier.size(34.dp),
                        ) {
                            Box(contentAlignment = Alignment.Center) {
                                Icon(
                                    Icons.Rounded.Add,
                                    contentDescription = "附件与输入设置",
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.size(19.dp),
                                )
                            }
                        }
                        DropdownMenu(
                            expanded = attachOpen,
                            onDismissRequest = { attachOpen = false },
                        ) {
                            DropdownMenuItem(
                                text = { Text("粘贴文字") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.ContentPaste, contentDescription = null)
                                },
                                onClick = {
                                    attachOpen = false
                                    pasteText()
                                },
                            )
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        if (enterSends) {
                                            "Enter 发送 · 点击改为换行"
                                        } else {
                                            "Enter 换行 · 点击改为发送"
                                        },
                                    )
                                },
                                leadingIcon = {
                                    Icon(
                                        Icons.AutoMirrored.Rounded.KeyboardReturn,
                                        contentDescription = null,
                                    )
                                },
                                onClick = {
                                    attachOpen = false
                                    onToggleEnterSends()
                                },
                            )
                        }
                    }

                    Spacer(Modifier.width(6.dp))

                    ComposerModelChip(
                        controls = controls,
                        fallbackModel = fallbackModel,
                        onClick = onOpenControls,
                    )

                    Spacer(Modifier.weight(1f))

                    if (running) {
                        FilledIconButton(
                            onClick = onStop,
                            modifier = Modifier.size(34.dp),
                            shape = CircleShape,
                            colors = IconButtonDefaults.filledIconButtonColors(
                                containerColor = MaterialTheme.colorScheme.errorContainer,
                                contentColor = MaterialTheme.colorScheme.onErrorContainer,
                            ),
                        ) {
                            Icon(
                                Icons.Filled.Stop,
                                contentDescription = "停止当前任务",
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    } else {
                        val canSend = enabled && !sending && value.isNotBlank()
                        FilledIconButton(
                            onClick = { submit() },
                            enabled = canSend,
                            modifier = Modifier.size(34.dp),
                            shape = CircleShape,
                            colors = IconButtonDefaults.filledIconButtonColors(
                                containerColor = MaterialTheme.colorScheme.primary,
                                contentColor = MaterialTheme.colorScheme.onPrimary,
                                disabledContainerColor = MaterialTheme.colorScheme.surfaceContainerHighest,
                                disabledContentColor = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.45f),
                            ),
                        ) {
                            if (sending) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(16.dp),
                                    strokeWidth = 2.dp,
                                    color = MaterialTheme.colorScheme.onPrimary,
                                )
                            } else {
                                Icon(
                                    Icons.Rounded.ArrowUpward,
                                    contentDescription = "发送",
                                    modifier = Modifier.size(19.dp),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ComposerModelChip(
    controls: AiControls?,
    fallbackModel: String,
    onClick: () -> Unit,
) {
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(50),
        color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.7f),
        border = BorderStroke(
            0.5.dp,
            MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f),
        ),
    ) {
        Row(
            modifier = Modifier.padding(start = 10.dp, end = 8.dp, top = 7.dp, bottom = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(
                Icons.Rounded.Tune,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.primary,
                modifier = Modifier.size(14.dp),
            )
            Spacer(Modifier.width(5.dp))
            Text(
                text = when {
                    controls != null -> aiCompactModelLabel(aiModelShortLabel(controls))
                    fallbackModel.isNotBlank() -> aiCompactModelLabel(aiModelDisplayName(fallbackModel))
                    else -> "模型"
                },
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurface,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(max = 180.dp),
            )
            Spacer(Modifier.width(2.dp))
            Icon(
                Icons.Rounded.ExpandMore,
                contentDescription = "切换模型",
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(15.dp),
            )
        }
    }
}

private fun aiSenderName(cli: String): String = when (cli.lowercase()) {
    "codex" -> "Codex"
    "claude" -> "Claude"
    "agy", "antigravity" -> "Antigravity"
    else -> "AI"
}

@Composable
private fun MessageBubble(message: AiMessage, cli: String, senderFallback: String) {
    val isUser = message.role.equals("user", ignoreCase = true)
    val rendered = remember(message.content) { renderMarkdown(message.content) }
    if (isUser) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
            Surface(
                color = MaterialTheme.colorScheme.primaryContainer,
                contentColor = MaterialTheme.colorScheme.onPrimaryContainer,
                shape = RoundedCornerShape(
                    topStart = 16.dp,
                    topEnd = 16.dp,
                    bottomEnd = 4.dp,
                    bottomStart = 16.dp,
                ),
                modifier = Modifier.widthIn(max = 292.dp),
            ) {
                SelectionContainer {
                    Text(
                        text = rendered,
                        style = MaterialTheme.typography.bodyMedium,
                        lineHeight = 21.sp,
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    )
                }
            }
        }
    } else {
        val displaySender = remember(message.model, senderFallback) {
            aiModelDisplayName(message.model).ifBlank { senderFallback }
        }
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
            Surface(
                color = aiBrandContainer(cli),
                shape = CircleShape,
                modifier = Modifier.size(30.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    AiBrandIcon(cli = cli, size = 16.dp)
                }
            }
            Column(Modifier.weight(1f).padding(start = 10.dp)) {
                Text(
                    text = displaySender,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(start = 2.dp, bottom = 4.dp),
                )
                Surface(
                    color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.38f),
                    shape = RoundedCornerShape(
                        topStart = 4.dp,
                        topEnd = 16.dp,
                        bottomEnd = 16.dp,
                        bottomStart = 16.dp,
                    ),
                    border = BorderStroke(
                        1.dp,
                        MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f),
                    ),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    SelectionContainer {
                        Text(
                            text = rendered,
                            style = MaterialTheme.typography.bodyMedium,
                            lineHeight = 21.sp,
                            modifier = Modifier.padding(horizontal = 14.dp, vertical = 11.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun TurnBadge(turnState: String, runningSince: Long) {
    val label = when (turnState) {
        "running" -> "执行中"
        "awaiting_input" -> "待确认"
        "done", "idle" -> "空闲"
        "unknown" -> ""
        else -> if (turnState.isEmpty()) "" else turnState
    }
    if (label.isEmpty()) return
    val running = turnState == "running"
    val color = when (turnState) {
        "running" -> MaterialTheme.colorScheme.primary
        "awaiting_input" -> MaterialTheme.colorScheme.tertiary
        else -> MaterialTheme.colorScheme.outline
    }
    val elapsed = rememberElapsedSeconds(runningSince, running)
    Surface(
        color = color.copy(alpha = 0.14f),
        shape = RoundedCornerShape(50),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (running) {
                PulsingDot(color)
            } else {
                Box(Modifier.size(7.dp).background(color, CircleShape))
            }
            Text(
                text = label,
                color = color,
                style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.padding(start = 6.dp),
            )
            if (elapsed > 0) {
                Text(
                    text = " · " + formatElapsed(elapsed),
                    color = color.copy(alpha = 0.85f),
                    style = MaterialTheme.typography.labelSmall,
                )
            }
        }
    }
}

@Composable
private fun PulsingDot(color: Color, size: Dp = 7.dp) {
    val transition = rememberInfiniteTransition(label = "status-dot")
    val dotAlpha by transition.animateFloat(
        initialValue = 1f,
        targetValue = 0.25f,
        animationSpec = infiniteRepeatable(tween(700), RepeatMode.Reverse),
        label = "status-dot-alpha",
    )
    Box(Modifier.size(size).alpha(dotAlpha).background(color, CircleShape))
}

@Composable
private fun rememberElapsedSeconds(since: Long, active: Boolean): Long {
    var seconds by remember(since, active) { mutableStateOf(0L) }
    LaunchedEffect(since, active) {
        if (!active) return@LaunchedEffect
        while (isActive) {
            seconds = if (since <= 0L) 0L else (System.currentTimeMillis() - since).coerceAtLeast(0L) / 1000L
            delay(1000)
        }
    }
    return seconds
}

private fun parseAiTimestamp(value: String): Long? =
    runCatching { java.time.Instant.parse(value).toEpochMilli() }.getOrNull()

private fun formatElapsed(seconds: Long): String {
    val minutes = seconds / 60
    val rest = seconds % 60
    return if (minutes > 0) {
        minutes.toString() + ":" + rest.toString().padStart(2, '0')
    } else {
        rest.toString() + "s"
    }
}

@Composable
private fun TypingIndicator(cli: String) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
        Surface(
            color = aiBrandContainer(cli),
            shape = CircleShape,
            modifier = Modifier.size(30.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                AiBrandIcon(cli = cli, size = 16.dp)
            }
        }
        Column(Modifier.weight(1f).padding(start = 10.dp)) {
            Text(
                text = "AI",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(start = 2.dp, bottom = 4.dp),
            )
            Surface(
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.38f),
                shape = RoundedCornerShape(
                    topStart = 4.dp,
                    topEnd = 16.dp,
                    bottomEnd = 16.dp,
                    bottomStart = 16.dp,
                ),
                border = BorderStroke(
                    1.dp,
                    MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f),
                ),
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    val transition = rememberInfiniteTransition(label = "typing")
                    val phase by transition.animateFloat(
                        initialValue = 0f,
                        targetValue = 3f,
                        animationSpec = infiniteRepeatable(tween(1200, easing = LinearEasing)),
                        label = "typing-phase",
                    )
                    repeat(3) { index ->
                        val active = phase.toInt().coerceIn(0, 2) == index
                        Box(
                            Modifier
                                .padding(end = if (index < 2) 5.dp else 0.dp)
                                .size(7.dp)
                                .alpha(if (active) 1f else 0.3f)
                                .background(MaterialTheme.colorScheme.onSurfaceVariant, CircleShape),
                        )
                    }
                }
            }
        }
    }
}

private val markdownBoldStyle = SpanStyle(fontWeight = FontWeight.SemiBold)
private val markdownCodeStyle = SpanStyle(
    fontFamily = FontFamily.Monospace,
    background = Color(0x1F6F7A8A),
)

private fun renderMarkdown(text: String): AnnotatedString = buildAnnotatedString {
    val len = text.length
    var index = 0
    var plainStart = 0
    while (index < len) {
        val ch = text[index]
        if (ch == '*' && index + 1 < len && text[index + 1] == '*') {
            val end = text.indexOf("**", index + 2)
            if (end > index) {
                if (plainStart < index) append(text, plainStart, index)
                pushStyle(markdownBoldStyle)
                append(text, index + 2, end)
                pop()
                index = end + 2
                plainStart = index
                continue
            }
        } else if (ch == '`') {
            val end = text.indexOf('`', index + 1)
            if (end > index) {
                if (plainStart < index) append(text, plainStart, index)
                pushStyle(markdownCodeStyle)
                append(text, index + 1, end)
                pop()
                index = end + 1
                plainStart = index
                continue
            }
        }
        index++
    }
    if (plainStart < len) append(text, plainStart, len)
}
