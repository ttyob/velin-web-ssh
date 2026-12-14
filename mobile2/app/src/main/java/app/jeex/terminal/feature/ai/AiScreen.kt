package app.jeex.terminal.feature.ai

import app.jeex.terminal.feature.pip.LocalSessionPictureInPicture
import app.jeex.terminal.feature.pip.PictureInPictureTarget
import app.jeex.terminal.feature.pip.hideInPictureInPicture

import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.foundation.combinedClickable
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.OpenableColumns
import android.widget.Toast
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.togetherWith
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.basicMarquee
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.ui.layout.onSizeChanged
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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.PlaylistAdd
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.ArrowDownward
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.AttachFile
import androidx.compose.material.icons.rounded.Build
import androidx.compose.material.icons.rounded.ChatBubbleOutline
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.CheckCircleOutline
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.FolderOpen
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Psychology
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.LinkOff
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.AlertDialog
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
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.withFrameNanos
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import app.jeex.terminal.core.net.ObserveNetworkRecovery
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.model.AiActivity
import app.jeex.terminal.core.model.AiControls
import app.jeex.terminal.core.model.AiTaskSummary
import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiSessionUsage
import app.jeex.terminal.core.model.AiStream
import app.jeex.terminal.core.model.AiTerminalInteraction
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.EmptyBlock
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.selects.select
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream

// Keeps the chosen conversation across tab switches; the screen itself is
// removed from the composition when another tab is shown.
// A message must reach the CLI even if the reader leaves this screen before
// the request returns; the next entry re-reads the transcript from the server.
private val aiSendScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AiScreen(
    api: JeexApi,
    active: Boolean = true,
    onOpenTerminal: ((SessionRecord) -> Unit)? = null,
    onOpenFiles: ((hostId: String, hostName: String, sessionId: String, initialPath: String) -> Unit)? = null,
    onBack: () -> Unit,
    openSession: SessionRecord? = null,
    onCreateSession: (() -> Unit)? = null,
    openSessionId: String? = null,
    onOpenSessionConsumed: (() -> Unit)? = null,
) {
    val pip = LocalSessionPictureInPicture.current
    val inPip = pip?.active == true
    val context = LocalContext.current
    val density = LocalDensity.current
    val screenFocusManager = LocalFocusManager.current
    val screenKeyboardController = LocalSoftwareKeyboardController.current
    val store = remember(api) { AiBindingStore(context, api.json, api.auth) }
    val snapshotStore = remember(api) {
        AiConversationStore(context.cacheDir, api.json, api.auth.serverUrl + "\u0000" + api.auth.lastUsername)
    }
    val conversationSavedState = rememberSaveableStateHolder()
    val conversationStates = remember(api) { AiConversationStateCache() }
    val screenScope = rememberCoroutineScope()
    var preferences by remember { mutableStateOf(store.load()) }
    var sessions by remember { mutableStateOf<List<SessionRecord>>(emptyList()) }
    var hosts by remember { mutableStateOf<List<Host>>(emptyList()) }
    var tasks by remember { mutableStateOf<List<AiTaskSummary>>(emptyList()) }
    var probes by remember { mutableStateOf<Map<String, AiInfo>>(emptyMap()) }
    var detecting by remember { mutableStateOf(false) }
    var loading by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf<String?>(null) }
    var currentId by remember {
        mutableStateOf(openSessionId?.takeIf { it.isNotBlank() } ?: openSession?.id
            ?: preferences.filter { it.lastUsedAt > 0 }.maxByOrNull { it.lastUsedAt }?.sessionId.orEmpty())
    }
    var showSessions by remember { mutableStateOf(currentId.isBlank()) }
    var restorePending by remember {
        mutableStateOf(currentId.isNotBlank() && openSession == null && openSessionId.isNullOrBlank())
    }
    PictureInPictureTarget(enabled = active && !showSessions && currentId.isNotBlank())
    val sessionListState = rememberLazyListState()
    val bindings = remember(sessions, hosts, tasks, probes, preferences, currentId) {
        discoveredAiSessions(sessions, hosts, tasks, probes, preferences, currentId)
    }
    val liveTaskStates by AiMonitorState.sessionStates.collectAsState()
    val taskStates = remember(tasks, liveTaskStates) { tasks.associate { it.sessionID to it.state } + liveTaskStates }
    val usableIds = remember(sessions, tasks, probes) { usableAiSessionIds(sessions, tasks, probes) }
    var switchOpen by remember { mutableStateOf(false) }
    var refreshKey by remember { mutableStateOf(0) }
    var chromeVisible by remember { mutableStateOf(true) }
    var expandedChromeHeight by remember { mutableStateOf(64.dp) }
    var inForeground by remember { mutableStateOf(true) }
    BackHandler(enabled = active && !showSessions, onBack = onBack)

    // Clear an IME restored with the screen when entering this tab. Switching
    // conversations keeps the current focus and keyboard because active does
    // not change.
    LaunchedEffect(active) {
        if (active) {
            screenFocusManager.clearFocus(force = true)
            screenKeyboardController?.hide()
        }
    }

    LaunchedEffect(openSession?.id) {
        openSession?.let { session ->
            restorePending = false
            preferences = store.load()
            sessions = sessions.filterNot { it.id == session.id } + session
            currentId = session.id
            showSessions = false
            refreshKey++
            onOpenSessionConsumed?.invoke()
        }
    }

    // Notification navigation fixes the target id directly; no local favorite
    // or binding is needed, and discovery must never replace this selection.
    LaunchedEffect(openSessionId, loading) {
        val id = openSessionId?.takeIf { it.isNotBlank() } ?: return@LaunchedEffect
        if (loading) return@LaunchedEffect
        restorePending = false
        currentId = id
        showSessions = false
        onOpenSessionConsumed?.invoke()
    }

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

    // Host labels and task badges are supplementary. They must never gate
    // opening the last conversation or its first transcript frame.
    LaunchedEffect(refreshKey, active, inForeground, showSessions) {
        if (!active || !inForeground) return@LaunchedEffect
        do {
            coroutineScope {
                launch {
                    runCatching { api.hosts() }.onSuccess {
                        if (showSessions) snapshotFlow { sessionListState.isScrollInProgress }.first { idle -> !idle }
                        hosts = it
                    }.onFailure { if (it is CancellationException) throw it }
                }
                launch {
                    runCatching { api.aiTasks() }.onSuccess {
                        if (showSessions) snapshotFlow { sessionListState.isScrollInProgress }.first { idle -> !idle }
                        tasks = it
                    }.onFailure { if (it is CancellationException) throw it }
                }
            }
            if (!showSessions) break
            delay(30_000)
        } while (isActive)
    }

    LaunchedEffect(refreshKey, active, inForeground, showSessions) {
        if (!active || !inForeground) return@LaunchedEffect
        suspend fun waitForScrollIdle() {
            if (showSessions) snapshotFlow { sessionListState.isScrollInProgress }.first { !it }
        }
        suspend fun probe(id: String): AiInfo? = withContext(Dispatchers.IO) {
            try { withTimeoutOrNull(4_000) { api.aiInfo(id, timeoutMillis = 4_000) } }
            catch (failure: CancellationException) { throw failure }
            catch (_: Exception) { null }
        }
        do {
            waitForScrollIdle()
            try {
                val freshSessions = withContext(Dispatchers.IO) {
                    api.sessions().filter { it.isActive }.sortedByDescending { it.updatedAt }
                }
                waitForScrollIdle()
                sessions = freshSessions
                error = null
                if (restorePending && freshSessions.any { it.id == currentId && it.status != "attached" }) {
                    restorePending = false
                    showSessions = false
                }
                if (restorePending) {
                    val checked = mutableMapOf<String, AiInfo>()
                    var retryCurrent = false
                    for (id in recentAiSessionCandidates(preferences, sessions)) {
                        val detected = probe(id)
                        // A timeout is not proof that the last conversation ended.
                        // Keep its preview while its own stream retries connecting.
                        if (detected == null && id == currentId) {
                            retryCurrent = true
                            break
                        }
                        val info = detected ?: AiInfo(reason = "暂时无法连接")
                        checked[id] = info
                        if (info.cli.isNotBlank()) break
                    }
                    probes = probes + checked
                    if (!retryCurrent) currentId = restorableAiSessionId(preferences, sessions, tasks, probes).orEmpty()
                    restorePending = false
                    showSessions = currentId.isBlank()
                }
                loading = false
                detecting = showSessions
                val targets = if (showSessions) sessions.filter { it.status == "attached" }
                    else emptyList() // The selected conversation is validated by its stream.
                // Publish one immutable snapshot instead of sorting/recomposing
                // the whole list separately for every terminal that replies.
                for (batch in targets.chunked(6)) {
                    waitForScrollIdle()
                    val results = withContext(Dispatchers.IO) {
                        val limit = Semaphore(3)
                        coroutineScope {
                            batch.map { session -> async {
                                limit.acquire()
                                try { session.id to (probe(session.id) ?: AiInfo(reason = "暂时无法检测，请刷新重试")) }
                                finally { limit.release() }
                            } }.awaitAll().toMap()
                        }
                    }
                    waitForScrollIdle()
                    probes = probes + results
                }
            } catch (failure: CancellationException) {
                throw failure
            } catch (failure: Exception) {
                error = failure.message ?: "读取会话失败"
            } finally {
                loading = false
                detecting = false
            }
            if (!showSessions) break
            delay(30_000)
        } while (isActive)
    }

    LaunchedEffect(currentId, showSessions, loading, restorePending) {
        if (!showSessions && !loading && !restorePending && currentId.isNotBlank()) {
            val entry = bindings.firstOrNull { it.sessionId == currentId }
                ?: AiBinding(sessionId = currentId, title = "AI 会话", favorite = false)
            // This effect runs on navigation, not every frame. Record exact
            // recency so switching twice within a minute restores the last one.
            preferences = store.upsert(entry)
        }
    }
    LaunchedEffect(currentId) { chromeVisible = true }

    val current = remember(bindings, currentId) {
        bindings.firstOrNull { it.sessionId == currentId }
            ?: currentId.takeIf { it.isNotBlank() }?.let { AiBinding(sessionId = it, title = "AI 会话", favorite = false) }
    }
    val selected = remember(currentId, sessions, current, loading, restorePending, error) {
        sessions.firstOrNull { it.id == currentId }
            ?: current?.takeIf { (loading || restorePending || error != null) && it.hostId.isNotBlank() }?.let {
                // Display cached history immediately. This placeholder never
                // grants a connection or input permission.
                SessionRecord(id = it.sessionId, hostId = it.hostId, name = it.title, status = "cached")
            }
    }
    // Opening a conversation is allowed before its AI probe succeeds. The
    // conversation performs restore/verification; usableIds only ranks readiness.
    val switchableIds = remember(sessions) {
        sessions.filter { it.isActive }.mapTo(HashSet()) { it.id }
    }

    fun forget(sessionId: String) {
        preferences = store.remove(sessionId)
        val stateKey = aiConversationStateKey(api.auth.serverUrl, api.auth.lastUsername, sessionId)
        conversationStates.remove(stateKey)
        conversationSavedState.removeState(stateKey)
        screenScope.launch(Dispatchers.IO) { snapshotStore.remove(sessionId) }
        if (currentId == sessionId) { currentId = ""; showSessions = true }
    }

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        topBar = {
            if (!inPip) Column {
                Spacer(Modifier.windowInsetsTopHeight(WindowInsets.statusBars))
                if (showSessions) {
                    SessionListTopBar(
                        sessionCount = usableIds.size,
                        onBack = onBack,
                        onRefresh = { refreshKey++ },
                        onCreate = onCreateSession,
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
                            switchableIds = switchableIds,
                            taskStates = taskStates,
                            selectedId = currentId,
                            switchOpen = switchOpen,
                            onSwitchOpen = { switchOpen = it },
                            onSelect = { id ->
                                currentId = id
                                switchOpen = false
                            },
                            onManage = {
                                switchOpen = false
                                showSessions = true
                            },
                            onOpenTerminal = selected?.takeIf { it.status != "cached" }?.let { sess ->
                                onOpenTerminal?.let { opener -> { opener(sess) } }
                            },
                            onRefresh = { refreshKey++ },
                            onBack = onBack,
                            modifier = Modifier.onSizeChanged { size ->
                                if (size.height > 0) expandedChromeHeight = with(density) { size.height.toDp() }
                            },
                        )
                    }
                }
            }
        },
    ) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            when {
                loading && sessions.isEmpty() && selected == null -> LoadingBlock("正在读取会话")
                error != null && sessions.isEmpty() && selected == null -> ErrorBlock(error.orEmpty()) {
                    refreshKey++
                }

                restorePending && selected == null -> LoadingBlock("正在恢复上次对话")

                showSessions -> AiSessionListScreen(
                    listState = sessionListState,
                    usableIds = usableIds,
                    sessions = sessions,
                    hosts = hosts,
                    entries = bindings,
                    states = taskStates,
                    detecting = detecting,
                    error = error,
                    onOpen = { id ->
                        currentId = id
                        showSessions = false
                    },
                    onFavorite = { entry ->
                        preferences = store.upsert(entry.copy(favorite = !entry.favorite), markUsed = false)
                    },
                    onPin = { entry ->
                        preferences = store.upsert(entry.copy(pinned = !entry.pinned), markUsed = false)
                    },
                    onForget = { forget(it) },
                )

                current == null -> EmptyBlock(
                    "选择一个 AI 会话",
                    "返回会话列表，或新建 AI 会话后直接进入",
                )

                selected == null -> UnavailableSessionNotice(
                    binding = current,
                    onRebind = { showSessions = true },
                    onUnbind = { forget(current.sessionId) },
                )

                else -> {
                    // Resolve optional callbacks outside the keyed content. A
                    // cached placeholder gaining terminal actions must not
                    // change the composition path owning conversation state.
                    val conversationInfo = probes[selected.id] ?: AiInfo(
                        cli = current.cli, label = current.label, directory = current.directory,
                    )
                    val terminalAction = remember(selected, onOpenTerminal) {
                        onOpenTerminal?.takeIf { selected.status != "cached" }
                            ?.let { open -> { open(selected) } }
                    }
                    val filesAction = remember(selected, current.hostName, onOpenFiles) {
                        onOpenFiles?.let { open ->
                            val hostLabel = current.hostName.ifBlank { selected.name.ifBlank { selected.hostId } }
                            val handler: (String) -> Unit = { dir ->
                                open(selected.hostId, hostLabel, selected.id, dir)
                            }
                            handler
                        }
                    }
                    // Tell the background monitor which conversation is on
                    // screen so it only stays quiet for this one.
                    DisposableEffect(selected.id, active) {
                        if (active) {
                            AiVisibleSession.sessionId = selected.id
                            AiMonitorProcessBridge.setVisibleSession(selected.id)
                        }
                        onDispose {
                            if (AiVisibleSession.sessionId == selected.id) {
                                AiVisibleSession.sessionId = null
                                AiMonitorProcessBridge.setVisibleSession(null)
                            }
                        }
                    }
                    val conversationKey = aiConversationStateKey(
                        api.auth.serverUrl,
                        api.auth.lastUsername,
                        selected.id,
                    )
                    val conversationState = conversationStates.getOrPut(conversationKey) {
                        AiConversationState(conversationInfo)
                    }
                    conversationSavedState.SaveableStateProvider(conversationKey) {
                        AiConversation(
                            state = conversationState,
                            api = api,
                            session = selected,
                            snapshotStore = snapshotStore,
                            sessionVerified = selected.status != "cached" && !restorePending,
                            entryError = error,
                            active = active && inForeground,
                            chromeVisible = chromeVisible,
                            chromeTopPadding = padding,
                            expandedChromeHeight = expandedChromeHeight,
                            onChromeVisibilityChange = { chromeVisible = it },
                            onOpenTerminal = terminalAction,
                            onOpenFiles = filesAction,
                        )
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SessionListTopBar(sessionCount: Int, onBack: () -> Unit, onRefresh: () -> Unit, onCreate: (() -> Unit)? = null) {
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
                    text = if (sessionCount > 0) "$sessionCount 个会话 · 点击直接进入" else "自动发现运行 AI 的终端",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        },
        actions = {
            onCreate?.let { create -> IconButton(onClick = create) {
                Icon(Icons.Rounded.Add, contentDescription = "新建 AI 会话")
            } }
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
    switchableIds: Set<String>,
    taskStates: Map<String, String>,
    selectedId: String,
    switchOpen: Boolean,
    onSwitchOpen: (Boolean) -> Unit,
    onSelect: (String) -> Unit,
    onManage: () -> Unit,
    onOpenTerminal: (() -> Unit)? = null,
    onRefresh: () -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val pip = LocalSessionPictureInPicture.current
    TopAppBar(
        modifier = modifier,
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
                ) {
                    Icon(Icons.Rounded.ExpandMore, contentDescription = "切换会话")
                }
                DropdownMenu(
                    expanded = switchOpen,
                    onDismissRequest = { onSwitchOpen(false) },
                ) {
                    bindings.forEach { item ->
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
                                AiBrandIcon(
                                    cli = item.cli,
                                    size = 22.dp,
                                    contentDescription = aiToolName(item.cli, item.label),
                                )
                            },
                            trailingIcon = {
                                val st = taskStates[item.sessionId].orEmpty()
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    when (st) {
                                        "awaiting_input" -> Surface(
                                            shape = RoundedCornerShape(50),
                                            color = MaterialTheme.colorScheme.errorContainer,
                                        ) {
                                            Text(
                                                text = "待确认",
                                                style = MaterialTheme.typography.labelSmall,
                                                color = MaterialTheme.colorScheme.onErrorContainer,
                                                modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                            )
                                        }
                                        "running", "pending" -> Surface(
                                            shape = RoundedCornerShape(50),
                                            color = MaterialTheme.colorScheme.primaryContainer,
                                        ) {
                                            Text(
                                                text = "执行中",
                                                style = MaterialTheme.typography.labelSmall,
                                                color = MaterialTheme.colorScheme.onPrimaryContainer,
                                                modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                            )
                                        }
                                    }
                                    if (item.sessionId == selectedId) {
                                        Icon(
                                            Icons.Rounded.Check,
                                            contentDescription = null,
                                            tint = MaterialTheme.colorScheme.primary,
                                            modifier = Modifier.size(17.dp),
                                        )
                                    }
                                }
                            },
                            enabled = switchableIds.contains(item.sessionId),
                            onClick = { onSelect(item.sessionId) },
                        )
                    }
                    HorizontalDivider()
                    if (pip?.supported == true) {
                        DropdownMenuItem(
                            text = { Text("进入小窗") },
                            leadingIcon = { Icon(Icons.Rounded.Terminal, contentDescription = null) },
                            onClick = { onSwitchOpen(false); pip.enter() },
                        )
                    }
                    DropdownMenuItem(
                        text = { Text("全部会话 / 收藏与置顶") },
                        leadingIcon = { Icon(Icons.Rounded.Add, contentDescription = null) },
                        onClick = onManage,
                    )
                }
            }
            if (onOpenTerminal != null) {
                IconButton(onClick = onOpenTerminal) {
                    Icon(Icons.Rounded.Terminal, contentDescription = "打开终端")
                }
            }
            IconButton(onClick = onRefresh) {
                Icon(Icons.Rounded.Refresh, contentDescription = "刷新会话")
            }
        },
    )
}

@Composable
private fun UnavailableSessionNotice(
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
            TextButton(onClick = onRebind) { Text("查看其他会话") }
            TextButton(onClick = onUnbind) { Text("移除记录") }
        }
    }
}

private data class AiComposerInsert(val id: Int, val text: String)

internal data class AiMessageMenuTarget(
    val message: AiMessage,
    val previousPrompt: String = "",
)

private class AiConversationStateCache(private val maxEntries: Int = 8) {
    private val states = LinkedHashMap<String, AiConversationState>(16, 0.75f, true)

    fun getOrPut(key: String, initial: () -> AiConversationState): AiConversationState {
        states[key]?.let { return it }
        return initial().also { state ->
            states[key] = state
            while (states.size > maxEntries) {
                val oldest = states.entries.iterator()
                if (oldest.hasNext()) {
                    oldest.next()
                    oldest.remove()
                }
            }
        }
    }

    fun remove(key: String) {
        states.remove(key)
    }
}

private fun aiConversationStateKey(serverUrl: String, username: String, sessionId: String): String =
    serverUrl + "\u0000" + username + "\u0000" + sessionId

/** Session state lives in one holder to keep Compose bytecode within Android 10 verifier limits. */
private class AiConversationState(initialInfo: AiInfo) {
    var info by mutableStateOf<AiInfo?>(initialInfo.copy(
        available = false, inputAvailable = false, sessionDetected = false,
    ))
    var connectionVerified by mutableStateOf(false)
    var cachedPosition by mutableStateOf<AiConversationSnapshot?>(null)
    var messages by mutableStateOf<List<AiMessage>>(emptyList())
    var activities by mutableStateOf<List<AiActivity>>(emptyList())
    var sessionUsage by mutableStateOf<AiSessionUsage?>(null)
    var usageDetailOpen by mutableStateOf(false)
    var initialSnapshotSeen by mutableStateOf(false)
    var typingMessageId by mutableStateOf<String?>(null)
    var typingScrollTick by mutableStateOf(0)
    var followOutput by mutableStateOf(true)
    var historyBrowsing by mutableStateOf(false)
    var initialScrollDone by mutableStateOf(false)
    var forceScrollBottom by mutableStateOf(false)
    var chromeRequest by mutableStateOf<Boolean?>(null)
    // A reconnect or returning to this screen restores an already completed
    // transcript. Its final answer should appear immediately; only replies
    // arriving after the restored snapshot use the typing animation.
    var skipTypingOnRestore by mutableStateOf(true)
    var turnState by mutableStateOf("")
    var error by mutableStateOf<String?>(null)
    var loading by mutableStateOf(true)
    var sending by mutableStateOf(false)
    var signature by mutableStateOf("")
    var after by mutableStateOf("")
    var record by mutableStateOf("")
    var history by mutableStateOf(AiConversationHistory())
    var historyLoading by mutableStateOf(false)
    var historyError by mutableStateOf<String?>(null)
    var catchingUp by mutableStateOf(false)
    var pollTick by mutableStateOf(0)
    var lastSentAt by mutableStateOf(0L)
    var localSeq by mutableStateOf(0)
    var runningSince by mutableStateOf(0L)
    var pendingSend by mutableStateOf(false)
    var pendingSendIsSlash by mutableStateOf(false)
    // Remembers the transcript signature at the moment the user pressed Stop so
    // a CLI that cancels without appending a new transcript record does not stay
    // stuck in "running" on stale pushes.
    var interruptedGuardSig by mutableStateOf<String?>(null)
    // A running CLI writes its resume record with the first prompt, so a bound
    // conversation without a record yet is empty rather than unavailable.
    var pendingTranscript by mutableStateOf(false)
    var lastRestoreAt by mutableStateOf(0L)
    var restoreTries by mutableStateOf(0)
    var wsFallback by mutableStateOf(false)
    // Restore a detached terminal before opening the AI stream. Opening the
    // stream first can race restore and replace the terminal SSH/PTY used by
    // the terminal screen during an AI/terminal switch.
    var restoreReady by mutableStateOf(false)
    var wsSocket by mutableStateOf<AiConversationSocket?>(null)
    var controls by mutableStateOf<AiControls?>(null)
    var controlsOpen by mutableStateOf(false)
    var controlsLoading by mutableStateOf(false)
    var controlsError by mutableStateOf<String?>(null)
    var controlsAt by mutableStateOf(0L)
    var controlBusy by mutableStateOf("")
    var controlsEpoch by mutableIntStateOf(0)
    // Codex / agy re-log their model on the next turn. Keep their accepted
    // selection until that record catches up; Claude requires a CLI acknowledgement.
    var appliedModel by mutableStateOf("")
    var appliedEffort by mutableStateOf("")
    var appliedAt by mutableStateOf(0L)
    var editingQueuedTask by mutableStateOf<QueuedAiTask?>(null)
    var showSynced by mutableStateOf(false)
    var composerInsert by mutableStateOf<AiComposerInsert?>(null)
    private var composerInsertSeq by mutableIntStateOf(0)

    fun queueComposerText(text: String) {
        if (text.isBlank()) return
        composerInsertSeq += 1
        composerInsert = AiComposerInsert(composerInsertSeq, text)
    }

    var recordPickerOpen by mutableStateOf(false)
    var recordChoiceNeeded by mutableStateOf(false)
    var recordChoicePrompted by mutableStateOf(false)
    var recordRefreshKey by mutableStateOf(0)

    fun invalidateControls() {
        controlsEpoch += 1
        controls = null
        controlsLoading = false
        controlsError = null
        controlsAt = 0L
        controlBusy = ""
        appliedModel = ""
        appliedEffort = ""
        appliedAt = 0L
    }
}

@Composable
private fun AiConversation(
    state: AiConversationState,
    api: JeexApi,
    session: SessionRecord,
    snapshotStore: AiConversationStore,
    sessionVerified: Boolean,
    entryError: String?,
    active: Boolean,
    chromeVisible: Boolean,
    chromeTopPadding: PaddingValues,
    expandedChromeHeight: Dp,
    onChromeVisibilityChange: (Boolean) -> Unit,
    onOpenTerminal: (() -> Unit)? = null,
    onOpenFiles: ((String) -> Unit)? = null,
) {
    state.ConversationContent(
        api, session, snapshotStore, sessionVerified, entryError, active,
        chromeVisible, chromeTopPadding, expandedChromeHeight,
        onChromeVisibilityChange, onOpenTerminal, onOpenFiles,
    )
}

@Composable
private fun AiConversationState.ConversationContent(
    api: JeexApi,
    session: SessionRecord,
    snapshotStore: AiConversationStore,
    sessionVerified: Boolean,
    entryError: String?,
    active: Boolean,
    chromeVisible: Boolean,
    chromeTopPadding: PaddingValues,
    expandedChromeHeight: Dp,
    onChromeVisibilityChange: (Boolean) -> Unit,
    onOpenTerminal: (() -> Unit)? = null,
    onOpenFiles: ((String) -> Unit)? = null,
) {
    val sessionId = session.id
    val reasoningExpansion = remember(sessionId) { AiReasoningExpansionState() }
    val listState = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val density = LocalDensity.current
    val streamMutex = remember(sessionId) { Mutex() }
    val markdownLinkHandler = rememberAiMarkdownLinkHandler(api, session, info?.directory.orEmpty(), onOpenFiles)
    val markdownImageTransformer = rememberAiMarkdownImageTransformer(
        api = api,
        hostId = session.hostId,
        sessionId = sessionId,
        directory = info?.directory.orEmpty(),
    )
    var messageMenuTarget by remember(sessionId) { mutableStateOf<AiMessageMenuTarget?>(null) }
    var rawMessage by remember(sessionId) { mutableStateOf<AiMessage?>(null) }
    val typedMessageIds = remember(sessionId) { HashSet<String>() }
    val chromeScrollIntent = remember(sessionId, density) { AiChromeScrollIntent(with(density) { 28.dp.toPx() }) }
    val transcriptScrollConnection = remember(sessionId, chromeScrollIntent) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (source == NestedScrollSource.UserInput && available.y != 0f) {
                    chromeScrollIntent.beginUserScroll()
                    followOutput = false
                    if (available.y < 0f) historyBrowsing = false
                    forceScrollBottom = false
                    initialScrollDone = true
                }
                return Offset.Zero
            }

            override fun onPostScroll(consumed: Offset, available: Offset, source: NestedScrollSource): Offset {
                if (chromeScrollIntent.userScrollActive && listState.isScrollInProgress) {
                    // Include the fling started by this touch, but never an
                    // unrelated restore, refresh or programmatic scroll.
                    chromeRequest = chromeScrollIntent.scroll(consumed.y)
                }
                return Offset.Zero
            }
        }
    }
    val queueStore = remember(context, api.json) { AiTaskQueueStore(context, api.json) }
    val queueIdentity = api.auth.serverUrl + "\u0000" + api.auth.lastUsername
    val queueController = remember(api, sessionId, queueIdentity) {
        val expectedServer = api.auth.serverUrl
        val expectedUser = api.auth.lastUsername
        fun checkIdentity() { check(api.auth.serverUrl == expectedServer && api.auth.lastUsername == expectedUser) { "服务器或账号已切换，请重新打开会话" } }
        AiServerQueueController(
            gateway = object : AiQueueGateway {
                override suspend fun load(): app.jeex.terminal.core.model.AiRemoteQueue { checkIdentity(); return api.aiQueue(sessionId) }
                override suspend fun submit(task: QueuedAiTask): app.jeex.terminal.core.model.AiRemoteQueue { checkIdentity(); return api.enqueueAiTask(sessionId, task, task.migrated) }
                override suspend fun control(action: String, revision: Long): app.jeex.terminal.core.model.AiRemoteQueue { checkIdentity(); return api.controlAiQueue(sessionId, action, revision) }
                override suspend fun edit(id: String, action: String, text: String, revision: Long): app.jeex.terminal.core.model.AiRemoteQueue { checkIdentity(); return api.editAiQueue(sessionId, id, action, text, revision) }
                override suspend fun delete(id: String, revision: Long): app.jeex.terminal.core.model.AiRemoteQueue { checkIdentity(); return api.deleteAiQueue(sessionId, id, revision) }
            },
            outbox = object : AiQueueOutbox {
                override fun load() = queueStore.outbox(queueIdentity, sessionId)
                override fun put(task: QueuedAiTask) = queueStore.putOutbox(queueIdentity, sessionId, task)
                override fun remove(id: String) = queueStore.removeOutbox(queueIdentity, sessionId, id)
                override fun legacy() = queueStore.load(sessionId)
                override fun removeLegacy(id: String) { synchronized(AiTaskQueueStore::class.java) { queueStore.save(sessionId, queueStore.load(sessionId).filterNot { it.id == id }) } }
            },
            scope = aiSendScope,
        )
    }
    val queueState by queueController.state.collectAsState()
    val queuedTasks = queueState.tasks
    val queuePaused = queueState.paused
    LaunchedEffect(active, sessionVerified, info?.cli, info?.directory, record, queueController) {
        if (active && sessionVerified) while (true) {
            queueController.sync(info?.cli.orEmpty(), info?.directory.orEmpty(), record)
            delay(3_000)
        }
    }

    val confirmation = rememberAiTerminalConfirmation(
        api = api,
        sessionId = sessionId,
        cli = info?.cli.orEmpty(),
        active = active,
        wsActive = !wsFallback,
    ) {
        wsSocket?.requestInteraction()
        wsSocket?.nudgeSync()
        pollTick++
    }

    // A delivered message whose turn start the CLI has not logged yet is still
    // an active turn; without it the composer would look idle right after send.
    val effectiveTurnState = effectiveAiTurnState(turnState, pendingSend, confirmation.waiting, messages.isNotEmpty())

    LaunchedEffect(effectiveTurnState) {
        if (effectiveTurnState == "running") {
            if (runningSince == 0L) runningSince = System.currentTimeMillis()
        } else {
            runningSince = 0L
        }
    }

    LaunchedEffect(pendingSend, pendingSendIsSlash, lastSentAt) {
        if (pendingSend && pendingSendIsSlash && lastSentAt > 0L) {
            delay(3_500L)
            if (pendingSend && pendingSendIsSlash && turnState != "running") {
                pendingSend = false
                pendingSendIsSlash = false
            }
        }
    }

    LaunchedEffect(sessionId) {
        val snapshot = withContext(Dispatchers.IO) { snapshotStore.load(sessionId) }
        if (snapshot != null && !initialSnapshotSeen && messages.isEmpty()) {
            // A live snapshot may have arrived while the cache was being read.
            streamMutex.withLock {
                if (!initialSnapshotSeen && messages.isEmpty()) {
                    Snapshot.withMutableSnapshot {
                        cachedPosition = snapshot
                        // Cached history is display-only. Never replace a fresh
                        // probe with the previous record's CLI or directory.
                        info = info?.copy(
                            cli = info?.cli.orEmpty().ifBlank { snapshot.cli },
                            label = info?.label.orEmpty().ifBlank { snapshot.label },
                            directory = info?.directory.orEmpty().ifBlank { snapshot.directory },
                        )
                        messages = snapshot.messages
                        activities = snapshot.activities
                        turnState = snapshot.turnState
                        runningSince = if (snapshot.turnState == "running") {
                            snapshot.messages.lastOrNull { it.role.equals("user", ignoreCase = true) }
                                ?.timestamp?.let { parseAiTimestamp(it) } ?: System.currentTimeMillis()
                        } else 0L
                        sessionUsage = snapshot.usage
                        history = history.copy(generation = snapshot.generation)
                        snapshot.messages.forEach { typedMessageIds.add(it.id) }
                    }
                    // Generation is source identity only. Never resume signature/after
                    // from this bounded display snapshot.
                    wsSocket?.updateCursors(signature, after, record, history.generation)
                }
            }
        }
    }

    LaunchedEffect(sessionId, active) {
        if (!active) return@LaunchedEffect
        snapshotFlow {
            AiConversationSnapshot(sessionId = sessionId, cli = info?.cli.orEmpty(),
                label = info?.label.orEmpty(), directory = info?.directory.orEmpty(),
                generation = history.generation, messages = messages,
                activities = activities, turnState = turnState, usage = sessionUsage,
                anchorId = messages.getOrNull(listState.firstVisibleItemIndex)?.id.orEmpty(),
                anchorOffset = listState.firstVisibleItemScrollOffset, atBottom = followOutput)
                .takeIf { initialSnapshotSeen && connectionVerified && (initialScrollDone || messages.isEmpty()) }
        }.collectLatest { snapshot ->
            if (snapshot != null) {
                delay(700)
                withContext(Dispatchers.IO) { runCatching { snapshotStore.save(snapshot) } }
            }
        }
    }

    suspend fun applyStreams(frames: List<AiStream>) {
        val currentMessages = messages
        val currentHistory = history
        val hadPendingSend = pendingSend
        // Finish background work before changing any visible state. Otherwise
        // activities/turn state can paint against the old message bodies.
        val (batch, hasNewAssistant, userEchoed) = withContext(Dispatchers.Default) {
            val prepared = prepareAiConversationStreamBatch(currentMessages, currentHistory, frames)
            val result = prepared.transcript
            val previousAssistant = if (hadPendingSend) {
                currentMessages.filter { it.role.equals("assistant", ignoreCase = true) }
                    .mapTo(HashSet()) { it.id }
            } else emptySet()
            val hadPendingLocal = hadPendingSend && currentMessages.any { it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }
            val replied = hadPendingSend && result?.messages?.any {
                it.role.equals("assistant", ignoreCase = true) && it.id !in previousAssistant
            } == true
            val echoed = hadPendingLocal && result?.messages?.none { it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) } == true
            Triple(prepared, replied, echoed)
        }
        val stream = batch.stream
        recordChoiceNeeded = false
        if (batch.awaitingTranscript) {
            // Keep the displayed cache, pagination and scroll anchor intact
            // until the server can identify an authoritative transcript.
            Snapshot.withMutableSnapshot {
                pendingTranscript = true
                loading = false
                error = null
                // A brand new CLI has no transcript until its first prompt;
                // keep its composer usable without acknowledging cached rows.
                if (messages.isEmpty() && history.generation.isBlank()) connectionVerified = true
                if (stream.cli.isNotEmpty() && messages.isEmpty()) {
                    info = AiInfo(
                        available = true, cli = stream.cli, label = stream.label,
                        directory = stream.directory, inputAvailable = true,
                        supportsFiles = true, sessionDetected = true,
                    )
                }
            }
            return
        }
        val reset = batch.reset
        val nextHistory = batch.history

        // Capture at publication time: the reader or a local send can move while
        // preparation runs. All presentation fields become visible together.
        val displayedBefore = messages
        val activitiesBefore = activities
        val liveBefore = effectiveAiTurnState(turnState, pendingSend, confirmation.waiting, messages.isNotEmpty()) == "running" || confirmation.waiting
        val visibleIndex = listState.firstVisibleItemIndex
        val visibleOffset = listState.firstVisibleItemScrollOffset
        val wasScrolling = listState.isScrollInProgress
        Snapshot.withMutableSnapshot {
            if (history.cursorInvalidated && !nextHistory.cursorInvalidated) historyError = null
            val previousInfo = info
            val modelSourceChanged = batch.sourceChanged ||
                aiControlSourceChanged(
                    previousCLI = previousInfo?.cli.orEmpty(),
                    previousDirectory = previousInfo?.directory.orEmpty(),
                    previousRecord = record,
                    nextCLI = stream.cli,
                    nextDirectory = stream.directory,
                    nextRecord = stream.record,
                )
            if (modelSourceChanged) invalidateControls()
            if (reset) {
                after = ""
                historyError = null
                if (batch.sourceChanged) {
                    typedMessageIds.clear()
                    typingMessageId = null
                    cachedPosition = null
                    activities = emptyList()
                    sessionUsage = null
                    interruptedGuardSig = null
                }
            }
            catchingUp = stream.catchingUp
            if (stream.cli.isNotEmpty() && (info?.available != true || info?.inputAvailable != true ||
                info?.cli != stream.cli || info?.directory != stream.directory)) {
                info = AiInfo(
                    available = true, cli = stream.cli, label = stream.label, directory = stream.directory,
                    inputAvailable = true, supportsFiles = true, sessionDetected = true,
                )
            }
            signature = stream.signature
            record = stream.record
            val guardedInterrupt = interruptedGuardSig != null &&
                stream.turnState == "running" && stream.signature == interruptedGuardSig
            if (!guardedInterrupt) {
                if (interruptedGuardSig != null && (stream.turnState != "running" || stream.signature != interruptedGuardSig)) {
                    interruptedGuardSig = null
                }
                turnState = stream.turnState
            } else {
                turnState = "idle"
            }
            pendingTranscript = stream.pending
            stream.activity?.let { activities = recentAiActivityWindow(batch.transcript?.messages ?: messages, it) }
            stream.usage?.let { sessionUsage = it }
            if (stream.turnState == "running" && runningSince == 0L) {
                runningSince = stream.messages.lastOrNull { it.role.equals("user", ignoreCase = true) }
                    ?.timestamp?.let { parseAiTimestamp(it) } ?: System.currentTimeMillis()
            }
            val merged = batch.transcript
            if (merged != null) {
                val completedRestore = skipTypingOnRestore && stream.turnState != "running" && !confirmation.waiting
                if (!initialSnapshotSeen || completedRestore) {
                    merged.messages.forEach { typedMessageIds.add(it.id) }
                    typingMessageId = null
                    if (completedRestore) skipTypingOnRestore = false
                    initialSnapshotSeen = true
                } else {
                    val unseenAssistants = merged.messages.filter {
                        it.role.equals("assistant", ignoreCase = true) && it.id !in typedMessageIds
                    }
                    if (unseenAssistants.isNotEmpty()) {
                        unseenAssistants.dropLast(1).forEach { typedMessageIds.add(it.id) }
                        typingMessageId = unseenAssistants.last().id
                    }
                }
                // Preserve sends and failures that occurred during preparation.
                messages = if (messages === currentMessages) merged.messages else {
                    val pendingNow = messages.filter { it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) }
                    val pendingIds = pendingNow.mapTo(HashSet()) { it.id }
                    val previousIds = currentMessages.mapTo(HashSet()) { it.id }
                    merged.messages.filter { !it.id.startsWith(LOCAL_AI_MESSAGE_PREFIX) || it.id in pendingIds } +
                        pendingNow.filter { it.id !in previousIds }
                }
                after = merged.lastTranscriptId
                if (stream.turnState == "running" || hasNewAssistant || (userEchoed && stream.turnState == "idle")) {
                    pendingSend = false
                    pendingSendIsSlash = false
                }
            } else {
                initialSnapshotSeen = true
                if (stream.turnState == "running") {
                    pendingSend = false
                    pendingSendIsSlash = false
                }
            }
            if (pendingSend && pendingSendIsSlash && stream.turnState == "idle" &&
                lastSentAt > 0L && System.currentTimeMillis() - lastSentAt >= 3_000L) {
                pendingSend = false
                pendingSendIsSlash = false
            }
            history = nextHistory
            connectionVerified = true
            error = null
            loading = false
        }
        val nextTurn = effectiveAiTurnState(turnState, pendingSend, confirmation.waiting, messages.isNotEmpty())
        val liveAfter = nextTurn == "running" || confirmation.waiting
        if (initialScrollDone && (displayedBefore != messages || activitiesBefore != activities || liveBefore != liveAfter)) {
            aiConversationRefreshTarget(
                previous = displayedBefore, next = messages,
                firstVisibleIndex = visibleIndex, firstVisibleOffset = visibleOffset,
                following = (followOutput && !historyBrowsing) || forceScrollBottom,
                scrolling = wasScrolling, sourceChanged = batch.sourceChanged,
                liveRows = if (liveAfter) 1 else 0,
                previousLiveRows = if (liveBefore) 1 else 0,
            )?.let { target ->
                // No suspend/second frame between publishing rows and pinning them.
                listState.requestScrollToItem(target.index, target.offset)
            }
        }
        wsSocket?.updateCursors(signature, after, record, history.generation)
    }

    ObserveNetworkRecovery(enabled = active) {
        error = null
        if (!wsFallback) {
            wsSocket?.ensureConnected(force = true)
        } else {
            pollTick++
        }
    }

    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner, sessionId, active, wsFallback) {
        if (!active || wsFallback) return@DisposableEffect onDispose {}
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                wsSocket?.ensureConnected(force = false)
                wsSocket?.nudgeSync()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    LaunchedEffect(sessionId, active, wsFallback, sessionVerified) {
        restoreReady = false
        if (messages.isEmpty() || info?.inputAvailable != true) connectionVerified = false
        if (!active || wsFallback || !sessionVerified) return@LaunchedEffect
        try {
            // The session list already tells us whether restore is necessary;
            // the stream performs the authoritative CLI/transcript inspection.
            if (session.status != "attached") api.restoreSession(sessionId)
            restoreReady = true
        } catch (failure: Exception) {
            if (failure is CancellationException) throw failure
            error = failure.message ?: "恢复终端会话失败"
            loading = false
        }
    }

    DisposableEffect(sessionId, active, wsFallback, restoreReady, recordRefreshKey) {
        if (!active || wsFallback || !restoreReady) {
            wsSocket = null
            return@DisposableEffect onDispose {}
        }
        val selectionEpoch = recordRefreshKey
        // The socket is recreated when the user returns to this conversation.
        // Treat its first completed stream as restored history.
        skipTypingOnRestore = true
        val streamFrames = Channel<AiStream>(Channel.UNLIMITED)
        val streamJob = scope.launch {
            for (first in streamFrames) {
                val frames = arrayListOf(first)
                // A fixed deadline (not a debounce) bounds latency under load.
                // Never conflate deltas: every frame is folded in source order.
                val deadline = async { delay(if (first.catchingUp) 100L else 16L) }
                try {
                    while (frames.size < 8) {
                        // Select a timeout without cancelling a pending receive:
                        // receive + withTimeout can consume an undelivered delta.
                        val next = select<AiStream?> {
                            deadline.onAwait { null }
                            streamFrames.onReceive { it }
                        } ?: break
                        frames.add(next)
                        if (first.catchingUp && !next.catchingUp) break
                    }
                } finally {
                    deadline.cancel()
                }
                streamMutex.withLock { if (selectionEpoch == recordRefreshKey) applyStreams(frames) }
            }
        }
        val socket = AiConversationSocket(
            api = api,
            sessionId = sessionId,
            listener = object : AiConversationSocket.Listener {
                override fun onStream(stream: AiStream) {
                    if (selectionEpoch == recordRefreshKey) streamFrames.trySend(stream)
                }

                override fun onStatus(nextInfo: AiInfo) {
                    scope.launch {
                        if (selectionEpoch != recordRefreshKey) return@launch
                        val previousInfo = info
                        val controlsSourceChanged = aiControlSourceChanged(
                            previousCLI = previousInfo?.cli.orEmpty(),
                            previousDirectory = previousInfo?.directory.orEmpty(),
                            previousRecord = record,
                            nextCLI = nextInfo.cli,
                            nextDirectory = nextInfo.directory,
                            nextRecord = record,
                        )
                        if (controlsSourceChanged) invalidateControls()
                        info = nextInfo.copy(directory = nextInfo.directory.ifBlank { info?.directory.orEmpty() })
                        if (nextInfo.recordSelectionRequired) {
                            if (!recordChoiceNeeded) {
                                messages = emptyList()
                                activities = emptyList()
                                sessionUsage = null
                                cachedPosition = null
                                invalidateControls()
                                signature = ""
                                after = ""
                                record = ""
                                history = AiConversationHistory()
                                turnState = "idle"
                                pendingSend = false
                                pendingSendIsSlash = false
                                initialScrollDone = false
                                initialSnapshotSeen = false
                            }
                            recordChoiceNeeded = true
                            if (!recordChoicePrompted) {
                                recordChoicePrompted = true
                                recordPickerOpen = true
                            }
                            // Input belongs to the terminal even before a history record exists.
                            connectionVerified = nextInfo.inputAvailable
                            error = null
                            loading = false
                            return@launch
                        }
                        recordChoiceNeeded = false
                        // A status probe does not acknowledge the restored
                        // transcript. Keep cached input disabled until its stream.
                        if (!nextInfo.inputAvailable) connectionVerified = false
                        error = nextInfo.reason.takeIf { it.isNotBlank() }
                        loading = false
                    }
                }

                override fun onInteraction(interaction: AiTerminalInteraction) {
                    scope.launch {
                        confirmation.applyPush(interaction)
                    }
                }

                override fun onError(code: String, message: String) {
                    scope.launch {
                        if (message.isNotBlank()) error = message
                        connectionVerified = false
                        loading = false
                    }
                }

                override fun onNeedRestore() {
                    scope.launch {
                        connectionVerified = false
                        if (System.currentTimeMillis() - lastRestoreAt > 5_000) {
                            lastRestoreAt = System.currentTimeMillis()
                            restoreTries += 1
                            runCatching {
                                api.restoreSession(sessionId)
                                error = null
                                wsSocket?.ensureConnected(force = true)
                            }.onFailure { failure ->
                                error = failure.message ?: "恢复终端会话失败"
                            }
                        }
                        loading = false
                    }
                }

                override fun onFallbackToPolling() {
                    scope.launch {
                        wsFallback = true
                    }
                }
            },
        )
        wsSocket = socket
        socket.start(since = signature, after = after, record = record, generation = history.generation)
        onDispose {
            socket.stop()
            streamJob.cancel()
            streamFrames.cancel()
            if (wsSocket === socket) wsSocket = null
        }
    }

    // Legacy HTTP polling fallback used only if the server does not expose
    // /ws/sessions/{id}/ai-conversation.
    LaunchedEffect(sessionId, pollTick, active, wsFallback, sessionVerified) {
        if (!active || !wsFallback || !sessionVerified) return@LaunchedEffect
        error = null
        while (isActive) {
            try {
                // A detected CLI can become readable after its first prompt.
                if (info?.available != true || info?.cli.isNullOrBlank()) {
                    info = api.aiInfo(sessionId)
                }
                if (info?.available == true) {
                    val stream = api.aiTranscript(
                        sessionId = sessionId,
                        since = signature,
                        after = after,
                        record = record,
                        generation = history.generation,
                    )
                    streamMutex.withLock {
                        applyStreams(listOf(stream))
                        error = null
                    }
                }
            } catch (failure: ApiException) {
                error = failure.message
                if (failure.code == "ai_record_choice_required") {
                    if (!recordChoiceNeeded) {
                        messages = emptyList(); activities = emptyList(); sessionUsage = null
                        signature = ""; after = ""; record = ""; history = AiConversationHistory()
                        initialScrollDone = false; turnState = "idle"; pendingSend = false
                    }
                    recordChoiceNeeded = true
                    connectionVerified = info?.inputAvailable == true
                    error = null
                    if (!recordChoicePrompted) { recordChoicePrompted = true; recordPickerOpen = true }
                }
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
                if ((failure.status == 409 || failure.status == 404) && failure.code != "transcript_not_found") {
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

    fun expectedControlIdentity() = AiControlIdentity(
        sessionId = sessionId,
        cli = info?.cli.orEmpty(),
        directory = info?.directory.orEmpty(),
        record = record,
    )

    fun mergeControls(fresh: AiControls): Boolean {
        val mismatch = aiControlIdentityMismatch(fresh.identity(), expectedControlIdentity())
        if (mismatch != null) {
            controls = null
            controlsAt = 0L
            appliedModel = ""
            appliedEffort = ""
            appliedAt = 0L
            controlsError = mismatch
            return false
        }
        var merged = fresh
        if (fresh.cli != "claude" && appliedAt > 0 && System.currentTimeMillis() - appliedAt < 10 * 60_000) {
            if (appliedModel.isNotEmpty()) {
                if (fresh.model == appliedModel) appliedModel = "" else merged = merged.copy(model = appliedModel)
            }
            if (appliedEffort.isNotEmpty()) {
                if (fresh.effort == appliedEffort) appliedEffort = "" else merged = merged.copy(effort = appliedEffort)
            }
        }
        controls = merged
        controlsAt = System.currentTimeMillis()
        return true
    }

    fun reloadControls() {
        if (controlsLoading) return
        val requestEpoch = controlsEpoch
        controlsLoading = true
        scope.launch {
            try {
                val fresh = api.aiControls(sessionId)
                if (requestEpoch == controlsEpoch && mergeControls(fresh)) controlsError = null
            } catch (failure: Exception) {
                if (failure is CancellationException) throw failure
                if (requestEpoch == controlsEpoch && controls == null) {
                    controlsError = failure.message ?: "读取模型信息失败"
                }
            } finally {
                if (requestEpoch == controlsEpoch) controlsLoading = false
            }
        }
    }

    fun applyControl(action: String, model: String = "", effort: String = "") {
        if (controlBusy.isNotEmpty()) return
        val requestEpoch = controlsEpoch
        scope.launch {
            controlBusy = action
            controlsError = null
            try {
                val rawResult = api.aiControl(sessionId, action, model, effort)
                if (requestEpoch != controlsEpoch) return@launch
                val result = rawResult.copy(cli = rawResult.cli.ifBlank {
                    controls?.cli?.takeIf { it.isNotBlank() } ?: info?.cli.orEmpty()
                })
                val mismatch = aiControlIdentityMismatch(result.identity(), expectedControlIdentity())
                if (mismatch != null) {
                    controls = null
                    controlsAt = 0L
                    appliedModel = ""
                    appliedEffort = ""
                    appliedAt = 0L
                    controlsError = mismatch
                    return@launch
                }
                if (action == "model" || action == "effort") {
                    controls = controls?.let { aiControlsAfterResult(it, result) }
                    if (result.cli != "claude" && aiControlConfirmed(result)) {
                        appliedModel = result.model
                        appliedEffort = result.effort
                        appliedAt = System.currentTimeMillis()
                    } else {
                        // Requested values are never evidence that Claude applied
                        // them. Keep subsequent reads authoritative immediately.
                        appliedModel = ""
                        appliedEffort = ""
                        appliedAt = 0
                    }
                } else wsSocket?.nudgeSync()
                val message = aiControlStatusMessage(result, action)
                if (action == "compact") controls = controls?.copy(reason = message)
                Toast.makeText(context, message, Toast.LENGTH_LONG).show()
                controlsError = null
            } catch (failure: Exception) {
                if (failure is CancellationException) throw failure
                if (requestEpoch != controlsEpoch) return@launch
                val message = failure.message ?: "操作失败"
                controlsError = message
                Toast.makeText(context, message, Toast.LENGTH_LONG).show()
            } finally {
                if (requestEpoch == controlsEpoch) controlBusy = ""
                // A local command can be acknowledged after the POST deadline.
                // Re-read session evidence, including explicit override/rejection
                // reasons, instead of retaining the submitted selection.
                if (requestEpoch == controlsEpoch &&
                    (controls?.cli == "claude" || info?.cli == "claude")
                ) {
                    controlsAt = 0
                    reloadControls()
                }
            }
        }
    }

    LaunchedEffect(
        active, connectionVerified, effectiveTurnState, controlsOpen,
        info?.cli, info?.directory, record, controlsEpoch, recordChoiceNeeded,
    ) {
        if (!active) return@LaunchedEffect
        // Codex can expose its model from the live footer without waiting for
        // transcript catch-up. Other CLIs retain the source-verified gate.
        val earlyCodex = info?.cli == "codex" && info?.directory?.isNotBlank() == true
        if (!connectionVerified && !earlyCodex) return@LaunchedEffect
        if (connectionVerified && !initialSnapshotSeen && !recordChoiceNeeded && !earlyCodex) {
            return@LaunchedEffect
        }
        // Model catalogs/context controls are secondary to the first transcript.
        // A record-choice state is different: Codex can still expose the live
        // TUI footer model while the user chooses which history to display.
        if (controls != null && System.currentTimeMillis() - controlsAt < 10_000) return@LaunchedEffect
        reloadControls()
    }

    // Collapsing or expanding the chrome resizes the viewport, which moves the
    // first visible row by itself; programmatic scrolling does the same. Both
    // must stay out of the gesture detector.
    val bottomTolerance = with(density) { 24.dp.roundToPx() }
    val atBottom by remember(listState, bottomTolerance) {
        derivedStateOf {
            val layout = listState.layoutInfo
            val last = layout.visibleItemsInfo.lastOrNull()
            aiTranscriptNearBottom(layout.totalItemsCount, last?.index,
                last?.let { it.offset + it.size }, layout.viewportEndOffset,
                layout.afterContentPadding, bottomTolerance)
        }
    }

    val liveActivities = remember(activities) {
        activities.filter { it.messageIDs.isEmpty() }
    }
    val reasoningExpansionKeys = remember(activities) {
        activities.map(::activityExpansionKey).filter { it.isNotBlank() }.toSet()
    }
    val hasExpandedReasoning = reasoningExpansion.anyExpanded(reasoningExpansionKeys)
    val liveExtraCount = if (effectiveTurnState == "running" || confirmation.waiting) 1 else 0
    val historyTopVisible by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex == 0 && listState.firstVisibleItemScrollOffset == 0 }
    }

    fun resyncHistoryCursor() {
        // The server sync frame forces fresh metadata even when no text changed.
        if (wsFallback) pollTick++ else wsSocket?.nudgeSync()
    }

    fun loadOlderHistory() {
        if (historyLoading || !history.initialized) return
        if (history.cursorInvalidated) {
            resyncHistoryCursor()
            return
        }
        if (!history.hasMore || history.cursor.isBlank()) return
        val request = history
        historyLoading = true
        historyError = null
        historyBrowsing = true
        followOutput = false
        forceScrollBottom = false
        scope.launch {
            try {
                // Never hold streamMutex over HTTP or while the reader is flinging.
                val page = api.aiHistory(sessionId, request.cursor, request.generation, request.record)
                var applied = false
                var needsResync = false
                while (!applied) {
                    snapshotFlow { listState.isScrollInProgress }.first { !it }
                    applied = streamMutex.withLock {
                        when {
                            !history.accepts(request) -> true
                            listState.isScrollInProgress -> false
                            else -> {
                                val next = history.afterPage(request, page)
                                if (next == null) {
                                    history = history.invalidate(request)
                                    historyError = "历史已变化，正在重新同步；点击重试"
                                    needsResync = true
                                } else if (page.hasMoreHistory &&
                                    (page.historyCursor.isBlank() || page.historyCursor == request.cursor)) {
                                    historyError = "历史游标未推进，点击重试"
                                } else {
                                    // Capture at publication time: the reader may have moved
                                    // during HTTP. Stable keys + one requested measure keep
                                    // the same visible message and pixel offset after prepend.
                                    val visible = listState.layoutInfo.visibleItemsInfo.firstOrNull { item ->
                                        messages.any { it.id == item.key }
                                    }
                                    val anchorId = visible?.key as? String
                                    val anchorOffset = if (visible?.index == listState.firstVisibleItemIndex) {
                                        listState.firstVisibleItemScrollOffset
                                    } else visible?.offset?.let { (-it).coerceAtLeast(0) } ?: 0
                                    val merged = mergeAiHistoryPage(messages, page, history.liveWindowStart)
                                    val inserted = merged !== messages
                                    val anchorIndex = merged.indexOfFirst { it.id == anchorId }
                                    page.messages.forEach { typedMessageIds.add(it.id) }
                                    followOutput = false
                                    forceScrollBottom = false
                                    historyBrowsing = true
                                    initialScrollDone = true
                                    messages = merged
                                    history = next
                                    if (inserted) {
                                        listState.requestScrollToItem(anchorIndex.coerceAtLeast(0),
                                            if (anchorIndex >= 0) anchorOffset else 0)
                                    }
                                }
                                true
                            }
                        }
                    }
                }
                if (needsResync) resyncHistoryCursor()
            } catch (failure: Exception) {
                if (failure is CancellationException) throw failure
                val needsResync = streamMutex.withLock {
                    if (!history.accepts(request)) false
                    else if (failure is ApiException && aiHistoryNeedsResync(failure.status, failure.code)) {
                        history = history.invalidate(request)
                        historyError = "历史游标已过期，正在重新同步；点击重试"
                        true
                    } else {
                        historyError = (failure.message ?: "读取历史失败") + "，点击重试"
                        false
                    }
                }
                if (needsResync) resyncHistoryCursor()
            } finally {
                historyLoading = false
            }
        }
    }

    LaunchedEffect(messages, liveExtraCount, initialScrollDone) {
        val count = messages.size + liveExtraCount
        if (initialScrollDone || count == 0) return@LaunchedEffect
        val position = cachedPosition?.takeIf { !it.atBottom }
        val anchor = position?.let { saved -> messages.indexOfFirst { it.id == saved.anchorId } } ?: -1
        if (anchor >= 0 && position != null) {
            listState.scrollToItem(anchor, position.anchorOffset)
            followOutput = false
        } else {
            listState.scrollToItem(messages.size + liveExtraCount - 1, 100_000)
        }
        // Only reveal once the initial anchor has been measured.
        withFrameNanos { }
        initialScrollDone = true
        cachedPosition = null
        forceScrollBottom = false
    }

    // Stream updates pin during publication. This effect is only for typing,
    // local sends and explicit follow actions; it must not scroll again one
    // frame after a refreshed message window has already been measured.
    LaunchedEffect(typingScrollTick, forceScrollBottom, followOutput, confirmation.waiting) {
        val count = messages.size + liveExtraCount
        if (initialScrollDone && count > 0 &&
            shouldFollowAiTranscript(true, followOutput, listState.isScrollInProgress, forceScrollBottom)) {
            listState.requestScrollToItem(count - 1, 100_000)
            forceScrollBottom = false
        }
    }

    val chromeState = rememberUpdatedState(chromeVisible)
    val onChromeChange = rememberUpdatedState(onChromeVisibilityChange)

    LaunchedEffect(listState, active, chromeScrollIntent) {
        chromeScrollIntent.reset()
        chromeRequest = null
        if (!active) return@LaunchedEffect
        snapshotFlow {
            Triple(listState.firstVisibleItemIndex, listState.firstVisibleItemScrollOffset,
                listState.isScrollInProgress) to chromeRequest
        }.collect { (position, requested) ->
            val scrolling = position.third
            if (!scrolling && atBottom && !historyBrowsing && !historyLoading) followOutput = true
            // Apply touch/drag-initiated fling intent as soon as its distance
            // threshold is reached. The stable viewport allows chrome to animate
            // during scrolling without moving the reader's content.
            val visible = if (!listState.canScrollBackward) true else requested
            if (visible != null && visible != chromeState.value) onChromeChange.value(visible)
            if (!scrolling) {
                chromeRequest = null
                chromeScrollIntent.reset()
            }
        }
    }

    val inputEnabled = sessionVerified && connectionVerified && aiConversationInputEnabled(info, confirmation.waiting)
    val unavailable = when {
        info?.available == false && info?.cli == "agy" ->
            "无法确认 Antigravity 的会话记录"
        info?.available == false ->
            info?.reason?.takeIf { it.isNotBlank() } ?: "当前会话没有可用的 AI 对话"
        messages.isEmpty() && error != null -> error
        else -> null
    }

    /** Returns false when nothing was sent, so callers can roll back a queue. */
    fun send(rawText: String, onRestoreDraft: (String) -> Unit): Boolean {
        val text = rawText.trim()
        if (text.isEmpty() || !inputEnabled || sending) return false
        interruptedGuardSig = null
        sending = true
        localSeq += 1
        val localId = LOCAL_AI_MESSAGE_PREFIX + localSeq
        messages = messages + AiMessage(id = localId, role = "user", content = text)
        pendingSend = true
        pendingSendIsSlash = text.startsWith("/")
        historyBrowsing = false
        forceScrollBottom = true
        // The request outlives this screen so leaving mid-send never loses the
        // message; the next entry re-reads the transcript from the server.
        aiSendScope.launch {
            try {
                api.aiSend(sessionId, text)
                // Keep the cursors: the next poll asks only for what the CLI
                // appended instead of downloading the whole history again.
                lastSentAt = System.currentTimeMillis()
                if (!wsFallback) {
                    wsSocket?.nudgeSync()
                } else {
                    pollTick++
                }
            } catch (failure: Exception) {
                error = failure.message
                pendingSend = false
                pendingSendIsSlash = false
                messages = messages.filterNot { it.id == localId }
                onRestoreDraft(text)
            } finally {
                sending = false
            }
        }
        return true
    }

    if (recordPickerOpen) {
        AiRecordPicker(api, sessionId, session.name,
            onDismiss = { recordPickerOpen = false },
            onSelected = {
                wsSocket?.stop()
                recordPickerOpen = false
                recordChoiceNeeded = false
                recordChoicePrompted = false
                messages = emptyList(); activities = emptyList(); sessionUsage = null
                cachedPosition = null; signature = ""; after = ""; record = ""
                history = AiConversationHistory(); historyError = null; catchingUp = false
                turnState = "idle"; pendingSend = false; pendingSendIsSlash = false
                interruptedGuardSig = null; initialSnapshotSeen = false; initialScrollDone = false
                connectionVerified = false; pendingTranscript = false; error = null; loading = true
                invalidateControls()
                recordRefreshKey++; pollTick++
            },
        )
    }

    val cli = info?.cli.orEmpty()
    val senderFallback = remember(controls?.model, controls?.models, cli) {
        aiModelDisplayName(
            controls?.model.orEmpty(),
            controls?.models.orEmpty(),
        ).ifBlank { aiSenderName(cli) }
    }
    val fallbackModel = remember(messages, connectionVerified, initialSnapshotSeen) {
        verifiedAiModelFallback(messages, sourceVerified = connectionVerified && initialSnapshotSeen)
    }

    var composerHeightPx by remember { mutableStateOf(0) }
    val composerHeightDp = with(density) { composerHeightPx.toDp() }.coerceAtLeast(108.dp)
    LaunchedEffect(active, connectionVerified, catchingUp) {
        showSynced = active && connectionVerified && !catchingUp
        if (showSynced) {
            delay(1_000)
            showSynced = false
        }
    }

    val inPip = LocalSessionPictureInPicture.current?.active == true
    if (inPip) {
        Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(session.name.ifBlank { "AI 对话" }, style = MaterialTheme.typography.labelMedium,
                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(
                    when {
                        confirmation.waiting -> "等待确认 · 点击返回处理"
                        error != null -> "连接异常"
                        effectiveTurnState == "running" -> "正在执行"
                        !connectionVerified -> "正在同步"
                        else -> "就绪"
                    },
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.primary,
                )
                Text(
                    messages.lastOrNull { it.role == "assistant" && it.content.isNotBlank() }?.content
                        ?.takeLast(1200) ?: liveActivities.lastOrNull()?.text ?: "等待新消息…",
                    style = MaterialTheme.typography.bodySmall,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }

    Column(Modifier.fillMaxSize().imePadding().hideInPictureInPicture(inPip)) {
        // The nav row collapses on scroll; this status row stays so the
        // live turn state and elapsed time never scroll out of sight.
        ConversationHeader(
            info = info,
            turnState = effectiveTurnState,
            runningSince = runningSince,
            usage = sessionUsage,
            onDirectoryClick = onOpenFiles?.let { open ->
                { open(info?.directory.orEmpty()) }
            },
            onUsageClick = if (sessionUsage != null && (sessionUsage?.totalTokens ?: 0L) > 0L) {
                { usageDetailOpen = true }
            } else null,
            onAccountQuotaClick = if (cli == "agy") { { controlsOpen = true } } else null,
            onConfirmation = if (confirmation.waiting) { { confirmation.open() } } else null,
            onSelectRecord = if (cli == "codex") { { recordPickerOpen = !recordPickerOpen } } else null,
            recordPickerExpanded = recordPickerOpen,
            recordChoiceNeeded = recordChoiceNeeded,
        )
        // Reserve this line so connecting/retrying never shifts the transcript.
        Row(Modifier.fillMaxWidth().height(22.dp).padding(horizontal = 16.dp),
            verticalAlignment = Alignment.CenterVertically) {
            val status = error?.takeIf { it.isNotBlank() } ?: entryError?.takeIf { !sessionVerified && it.isNotBlank() } ?: if (!connectionVerified) {
                if (messages.isEmpty()) "正在连接对话…" else "正在同步，显示上次内容"
            } else if (catchingUp) "正在追赶最新记录…" else if (showSynced) "已同步最新内容" else ""
            AnimatedContent(
                targetState = status,
                transitionSpec = { fadeIn(tween(160)) togetherWith fadeOut(tween(120)) },
                label = "conversationSyncStatus",
            ) { text ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (text.isNotBlank()) {
                        if (text == "已同步最新内容") {
                            Icon(Icons.Rounded.Check, contentDescription = null,
                                tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(13.dp))
                            Spacer(Modifier.width(6.dp))
                        } else if (error == null && (!connectionVerified || catchingUp)) {
                            CircularProgressIndicator(Modifier.size(11.dp), strokeWidth = 1.5.dp)
                            Spacer(Modifier.width(6.dp))
                        }
                        Text(text, style = MaterialTheme.typography.labelSmall,
                            color = if (error != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }

        Box(Modifier.fillMaxWidth().weight(1f)) {
            when {
                loading && messages.isEmpty() -> ConversationSkeleton(
                    Modifier.fillMaxSize().padding(bottom = composerHeightDp),
                )

                unavailable != null && messages.isEmpty() -> Box(Modifier.fillMaxSize().padding(bottom = composerHeightDp)) {
                    ConversationNotice(
                        title = if (info?.cli == "agy") "Antigravity 会话已连接" else "还没有可用的对话",
                        message = unavailable,
                        cli = info?.cli.orEmpty(),
                    )
                }

                messages.isEmpty() && effectiveTurnState == "running" && liveActivities.isEmpty() -> Box(Modifier.fillMaxSize().padding(bottom = composerHeightDp)) {
                    ConversationNotice(
                        title = "正在执行",
                        message = "任务已提交，回复会实时显示在这里。",
                        cli = info?.cli.orEmpty(),
                    )
                }

                messages.isEmpty() && liveActivities.isEmpty() && (pendingTranscript || info?.available == true) -> Box(Modifier.fillMaxSize().padding(bottom = composerHeightDp)) {
                    ConversationNotice(
                        title = "对话已就绪",
                        message = "这条会话还没有消息，在下方发送第一条后会自动同步回复。",
                        cli = info?.cli.orEmpty(),
                    )
                }

                messages.isEmpty() && liveActivities.isEmpty() -> Box(Modifier.fillMaxSize().padding(bottom = composerHeightDp)) {
                    ConversationNotice(
                        title = "对话已就绪",
                        message = "在终端里启动 Codex 或 Claude Code，消息会自动出现在这里。",
                        cli = info?.cli.orEmpty(),
                    )
                }

                else -> {
                    val activitiesByMessage = remember(activities) {
                        val grouped = HashMap<String, MutableList<AiActivity>>()
                        activities.forEach { act ->
                            act.messageIDs.forEach { mid ->
                                grouped.getOrPut(mid) { mutableListOf() }.add(act)
                            }
                        }
                        grouped
                    }
                    LazyColumn(
                        state = listState,
                        modifier = Modifier.fillMaxSize()
                            .aiChromeViewport(chromeTopPadding, WindowInsets.statusBars.asPaddingValues().calculateTopPadding())
                            .graphicsLayer {
                                alpha = if (initialScrollDone) 1f else 0f
                            }.nestedScroll(transcriptScrollConnection),
                        userScrollEnabled = initialScrollDone,
                        contentPadding = PaddingValues(
                            start = 12.dp,
                            end = 12.dp,
                            top = expandedChromeHeight + if (history.generation.isNotBlank()) 48.dp else 4.dp,
                            bottom = composerHeightDp + 12.dp,
                        ),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        itemsIndexed(messages, key = { _, message -> message.id }) { _, message ->
                            val bound = if (message.role.equals("assistant", ignoreCase = true)) {
                                activitiesByMessage[message.id].orEmpty()
                            } else {
                                emptyList()
                            }
                            val shouldType = message.role.equals("assistant", ignoreCase = true) &&
                                message.id == typingMessageId
                            MessageBubble(
                                message = message,
                                imageTransformer = markdownImageTransformer,
                                onLink = markdownLinkHandler,
                                cli = cli,
                                senderFallback = senderFallback,
                                activities = bound,
                                reasoningExpansion = reasoningExpansion,
                                onMessageMenu = {
                                    messageMenuTarget = AiMessageMenuTarget(message, aiPreviousUserPrompt(messages, message.id))
                                },
                                animateTyping = shouldType && followOutput,
                                onTypingTick = { typingScrollTick++ },
                                onTypingFinished = {
                                    typedMessageIds.add(message.id)
                                    if (typingMessageId == message.id) typingMessageId = null
                                },
                            )
                        }
                        if (effectiveTurnState == "running" || confirmation.waiting) {
                            item(key = "live-reply") {
                                LiveAssistantCard(
                                    cli = cli,
                                    senderFallback = senderFallback,
                                    activities = liveActivities,
                                    awaitingConfirmation = confirmation.waiting,
                                    onOpenConfirmation = { confirmation.open() },
                                    reasoningExpansion = reasoningExpansion,
                                )
                            }
                        }
                    }
                }
            }

            if (!initialScrollDone && messages.isNotEmpty()) {
                ConversationSkeleton(Modifier.fillMaxSize().padding(bottom = composerHeightDp))
            }

            // Overlay keeps message indices / snapshot anchors / bottom targets
            // identical to the list data. Each click fetches at most one page.
            if (history.initialized && history.generation.isNotBlank() &&
                (initialScrollDone || messages.isEmpty()) && (messages.isEmpty() || historyTopVisible)) {
                Surface(
                    shape = RoundedCornerShape(20.dp),
                    color = MaterialTheme.colorScheme.surfaceContainer,
                    shadowElevation = 2.dp,
                    modifier = Modifier.align(Alignment.TopCenter).padding(horizontal = 16.dp, vertical = 4.dp),
                ) {
                    TextButton(
                        onClick = { loadOlderHistory() },
                        enabled = !historyLoading && (history.hasMore || history.cursorInvalidated || historyError != null),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 4.dp),
                    ) {
                        if (historyLoading) {
                            CircularProgressIndicator(Modifier.size(13.dp), strokeWidth = 1.5.dp)
                            Spacer(Modifier.width(6.dp))
                        }
                        Text(
                            text = when {
                                historyLoading -> "正在读取更早记录…"
                                historyError != null -> historyError.orEmpty()
                                history.hasMore -> "加载更早记录"
                                else -> "已到最早记录"
                            },
                            color = if (historyError != null) MaterialTheme.colorScheme.error
                                else MaterialTheme.colorScheme.onSurfaceVariant,
                            style = MaterialTheme.typography.labelSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }

            androidx.compose.animation.AnimatedVisibility(
                visible = initialScrollDone && (!atBottom || historyBrowsing) && messages.isNotEmpty(),
                modifier = Modifier.align(Alignment.BottomEnd).padding(end = 14.dp, bottom = composerHeightDp + 10.dp),
                enter = fadeIn(tween(160)) + scaleIn(tween(180), initialScale = 0.92f),
                exit = fadeOut(tween(120)) + scaleOut(tween(120), targetScale = 0.96f),
            ) {
                val isDark = MaterialTheme.colorScheme.background.luminance() < 0.5f
                Surface(
                    onClick = {
                        val target = (messages.size + liveExtraCount - 1).coerceAtLeast(0)
                        historyBrowsing = false
                        followOutput = true
                        scope.launch { listState.animateScrollToItem(target, 100_000) }
                    },
                    shape = RoundedCornerShape(50),
                    color = if (isDark) {
                        MaterialTheme.colorScheme.surfaceContainer.copy(alpha = 0.92f)
                    } else {
                        Color.White.copy(alpha = 0.92f)
                    },
                    shadowElevation = 5.dp,
                    border = BorderStroke(
                        0.5.dp,
                        MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f),
                    ),
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 11.dp, vertical = 7.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            Icons.Rounded.ArrowDownward,
                            contentDescription = "回到底部",
                            tint = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(Modifier.width(4.dp))
                        Text(
                            text = "回到底部",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.primary,
                        )
                    }
                }
            }

            androidx.compose.animation.AnimatedVisibility(
                visible = hasExpandedReasoning,
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(bottom = composerHeightDp + 10.dp),
                enter = fadeIn(tween(140)) + scaleIn(tween(160), initialScale = 0.9f),
                exit = fadeOut(tween(100)) + scaleOut(tween(100), targetScale = 0.94f),
            ) {
                Surface(
                    onClick = { reasoningExpansion.collapseAll() },
                    shape = CircleShape,
                    color = MaterialTheme.colorScheme.surfaceContainer.copy(alpha = 0.94f),
                    shadowElevation = 4.dp,
                    border = BorderStroke(
                        0.5.dp,
                        MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f),
                    ),
                ) {
                    Box(Modifier.size(36.dp), contentAlignment = Alignment.Center) {
                        Icon(
                            imageVector = Icons.Rounded.ExpandLess,
                            contentDescription = "收起全部推理",
                            tint = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.size(19.dp),
                        )
                    }
                }
            }

            fun interrupt() {
                scope.launch {
                    try {
                        api.aiInterrupt(sessionId)
                        // Release the local guard immediately and suppress stale
                        // "running" pushes for the same transcript signature if
                        // the CLI cancels without writing a new record.
                        interruptedGuardSig = signature
                        turnState = "idle"
                        pendingSend = false
                        pendingSendIsSlash = false
                        wsSocket?.nudgeSync()
                    } catch (failure: Exception) {
                        error = failure.message
                    }
                }
            }

            val fadeBg = MaterialTheme.colorScheme.background
            val hasCustomBg = app.jeex.terminal.ui.theme.LocalAppBackground.current.hasImage
            Column(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .fillMaxWidth()
                    .let { base ->
                        if (hasCustomBg) base
                        else base.background(
                            Brush.verticalGradient(
                                0f to Color.Transparent,
                                0.35f to fadeBg.copy(alpha = 0.85f),
                                1f to fadeBg,
                            ),
                        )
                    }
                    .onGloballyPositioned { coords ->
                        if (coords.size.height > 0 && coords.size.height != composerHeightPx) {
                            composerHeightPx = coords.size.height
                        }
                    },
            ) {
                if (error != null && messages.isNotEmpty()) {
                    Surface(
                        color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.88f),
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

                if (queueState.message.isNotBlank() && (queuedTasks.isNotEmpty() || queueState.error != null)) {
                    Text(queueState.message, style = MaterialTheme.typography.labelSmall,
                        color = if (queueState.error != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
                }
                if (queuedTasks.isNotEmpty()) {
                    AiQueuedTasksStrip(
                        tasks = queuedTasks,
                        paused = queuePaused,
                        onResume = { queueController.control("resume") },
                        onPause = { queueController.control("pause") },
                        onEdit = { editingQueuedTask = it },
                        onRemove = { item -> queueController.delete(item) },
                        onClearAll = { queueController.control("clear") },
                        modifier = Modifier.padding(bottom = 2.dp),
                    )
                }

                Composer(
                    api = api,
                    hostId = session.hostId,
                    sessionId = sessionId,
                    cli = cli,
                    projectDirectory = info?.directory.orEmpty(),
                    active = active,
                    enabled = inputEnabled,
                    running = effectiveTurnState == "running",
                    sending = sending,
                    placeholder = when {
                        confirmation.waiting -> "等待终端确认"
                        !inputEnabled -> "当前会话不可输入"
                        effectiveTurnState == "running" -> "输入下一条任务，点右侧加入队列…"
                        else -> "输入需求…"
                    },
                    controls = controls,
                    fallbackModel = fallbackModel,
                    insert = composerInsert,
                    onInsertConsumed = { composerInsert = null },
                    onOpenControls = { controlsOpen = true },
                    onStop = { interrupt() },
                    onEnqueue = { text, files ->
                        val added = queueController.enqueue(text, files, cli, info?.directory.orEmpty(), record)
                        Toast.makeText(context, if (added) "正在提交到服务端队列" else "队列已满或当前会话暂不可排队", Toast.LENGTH_SHORT).show()
                        added
                    },
                    onSend = { text, restore -> send(text, restore) },
                )
            }
        }
    }

    if (active && !inPip) AiTerminalConfirmationDialog(confirmation, onOpenTerminal)

    editingQueuedTask?.let { editing ->
        val idx = queuedTasks.indexOfFirst { it.id == editing.id }
        if (idx < 0) {
            editingQueuedTask = null
        } else {
            AiQueuedTaskEditDialog(
                task = editing,
                index = idx,
                canSendNow = editing.status == "queued" && effectiveTurnState == "idle" && inputEnabled && !sending && !confirmation.waiting,
                onDismiss = { editingQueuedTask = null },
                onSave = { updatedText ->
                    queueController.edit(editing, "edit", updatedText)
                    editingQueuedTask = null
                },
                onMoveToFront = {
                    queueController.edit(editing, "first")
                    editingQueuedTask = null
                },
                onSendNow = { updatedText ->
                    queueController.edit(editing, "send", updatedText)
                    editingQueuedTask = null
                },
                onDelete = {
                    queueController.delete(editing)
                    editingQueuedTask = null
                },
            )
        }
    }

    if (active && !inPip) AiMessageActionDialogs(
        target = messageMenuTarget,
        rawMessage = rawMessage,
        canRetry = inputEnabled && !sending && !pendingSend && effectiveTurnState == "idle" && !confirmation.waiting,
        onDismissMenu = { messageMenuTarget = null },
        onDismissRaw = { rawMessage = null },
        onCopy = { text -> copyToSystemClipboard(context, "ai-message", text, "已复制消息") },
        onQuote = { text -> queueComposerText("> " + text.lineSequence().joinToString("\n> ")) },
        onViewRaw = { rawMessage = it },
        onRetry = { text -> send(text) { queueComposerText(it) } },
    )

    if (usageDetailOpen) {
        sessionUsage?.let { usage ->
            SessionUsageDialog(
                usage = usage,
                onDismiss = { usageDetailOpen = false },
            )
        }
    }

    if (controlsOpen) {
        AiControlsSheet(
            controls = controls,
            loading = controlsLoading,
            error = controlsError,
            running = effectiveTurnState == "running" || confirmation.waiting,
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
                    controls?.cli == "claude" -> ""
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
    usage: AiSessionUsage? = null,
    onDirectoryClick: (() -> Unit)? = null,
    onUsageClick: (() -> Unit)? = null,
    onAccountQuotaClick: (() -> Unit)? = null,
    onConfirmation: (() -> Unit)? = null,
    onSelectRecord: (() -> Unit)? = null,
    recordPickerExpanded: Boolean = false,
    recordChoiceNeeded: Boolean = false,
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
            modifier = Modifier.size(36.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                AiBrandIcon(cli = cli, size = 19.dp)
            }
        }
        Column(Modifier.weight(1f).padding(horizontal = 11.dp)) {
            val arrowRotation by animateFloatAsState(
                targetValue = if (recordPickerExpanded) 180f else 0f,
                animationSpec = tween(160), label = "recordPickerArrow",
            )
            Row(
                modifier = Modifier.clip(RoundedCornerShape(6.dp)).let { base ->
                    if (onSelectRecord != null) base
                        .clickable(role = Role.Button, onClick = onSelectRecord)
                        .semantics {
                            contentDescription = "选择对话记录"
                            stateDescription = if (recordPickerExpanded) "已展开" else "已收起"
                        }
                    else base
                }.padding(vertical = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = info?.label?.takeIf { it.isNotBlank() } ?: "AI 对话",
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (onSelectRecord != null) {
                    Icon(Icons.Rounded.ExpandMore, contentDescription = null,
                        tint = if (recordChoiceNeeded) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(start = 2.dp).size(16.dp).rotate(arrowRotation))
                }
            }
            val directory = info?.directory?.takeIf { it.isNotBlank() }
            if (directory != null) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .let { base ->
                            if (onDirectoryClick != null) {
                                base.clickable(onClick = onDirectoryClick)
                            } else {
                                base
                            }
                        }
                        .padding(vertical = 1.dp),
                ) {
                    if (onDirectoryClick != null) {
                        Icon(
                            imageVector = Icons.Rounded.FolderOpen,
                            contentDescription = "打开项目文件",
                            tint = MaterialTheme.colorScheme.primary.copy(alpha = 0.85f),
                            modifier = Modifier.size(13.dp),
                        )
                        Spacer(Modifier.width(4.dp))
                    }
                    Text(
                        text = directory,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (onDirectoryClick != null) {
                        Icon(
                            imageVector = Icons.Rounded.ChevronRight,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.65f),
                            modifier = Modifier.size(14.dp),
                        )
                    }
                }
            }
        }
        val isBusyTurn = turnState == "running" || turnState == "awaiting_input"
        if (!isBusyTurn && usage != null && usage.totalTokens > 0L) {
            Surface(
                shape = RoundedCornerShape(50),
                color = MaterialTheme.colorScheme.surfaceContainerHigh,
                border = BorderStroke(
                    0.5.dp,
                    MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f),
                ),
                modifier = Modifier.let { base ->
                    if (onUsageClick != null) base.clickable(onClick = onUsageClick) else base
                },
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Text(
                        text = formatCompactTokenCount(usage.totalTokens),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    if (usage.costKnown && usage.currency.isNotBlank()) {
                        Text(
                            text = "·",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.outline,
                        )
                        Text(
                            text = formatSessionUsageCost(usage.cost, usage.currency, usage.estimated),
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.Medium,
                            color = MaterialTheme.colorScheme.primary,
                        )
                    }
                }
            }
        } else {
            TurnBadge(turnState = turnState, runningSince = runningSince)
        }
        if (cli == "agy" && onAccountQuotaClick != null) {
            Text(
                text = "额度",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.primary,
                fontWeight = FontWeight.Medium,
                modifier = Modifier
                    .clickable(onClick = onAccountQuotaClick)
                    .padding(horizontal = 9.dp, vertical = 6.dp),
            )
        }
        onConfirmation?.let { open ->
            IconButton(onClick = open) {
                Icon(Icons.Rounded.Terminal, contentDescription = "终端确认", modifier = Modifier.size(20.dp))
            }
        }
    }
}

@Composable
private fun SessionUsageDialog(
    usage: AiSessionUsage,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("本会话消耗统计") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                UsageStatRow("总计 Token", formatExactTokenCount(usage.totalTokens), highlight = true)
                UsageStatRow("输入 Token", formatExactTokenCount(usage.inputTokens))
                if (usage.cachedTokens > 0L) {
                    UsageStatRow("缓存命中", formatExactTokenCount(usage.cachedTokens))
                }
                if (usage.cacheWriteTokens > 0L) {
                    UsageStatRow("缓存写入", formatExactTokenCount(usage.cacheWriteTokens))
                }
                UsageStatRow("输出 Token", formatExactTokenCount(usage.outputTokens))
                if (usage.reasoningTokens > 0L) {
                    UsageStatRow("推理输出", formatExactTokenCount(usage.reasoningTokens))
                }
                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f))
                if (usage.costKnown && usage.currency.isNotBlank()) {
                    UsageStatRow(
                        label = if (usage.estimated) "估算金额" else "会话金额",
                        value = formatSessionUsageCost(usage.cost, usage.currency, usage.estimated),
                        highlight = true,
                    )
                    if (usage.estimated) {
                        Text(
                            text = "按模型官方单价（${usage.currency}）估算，实际费用以账号账单为准。",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                } else {
                    Text(
                        text = "当前模型暂无内置单价，仅统计 Token 消耗。",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onDismiss) { Text("关闭") }
        },
    )
}

@Composable
private fun UsageStatRow(label: String, value: String, highlight: Boolean = false) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Text(
            text = value,
            style = MaterialTheme.typography.bodySmall,
            fontFamily = FontFamily.Monospace,
            fontWeight = if (highlight) FontWeight.SemiBold else FontWeight.Normal,
            color = if (highlight) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
        )
    }
}

private fun commonPrefixLength(a: String, b: String): Int {
    val limit = minOf(a.length, b.length)
    var i = 0
    while (i < limit && a[i] == b[i]) i++
    return i
}

private fun formatCompactTokenCount(value: Long): String = when {
    value >= 1_000_000L -> String.format("%.2fM", value / 1_000_000.0)
    value >= 1_000L -> String.format("%.1fK", value / 1_000.0)
    else -> value.toString()
}

private fun formatExactTokenCount(value: Long): String = String.format("%,d", value)

private fun formatSessionUsageCost(cost: Double, currency: String, estimated: Boolean): String {
    val prefix = if (estimated) "~" else ""
    val formattedNum = when {
        cost == 0.0 -> "0.00"
        cost < 0.01 -> String.format("%.4f", cost)
        cost < 1.0 -> String.format("%.3f", cost)
        else -> String.format("%.2f", cost)
    }
    return when (currency.uppercase()) {
        "USD" -> "$prefix$$formattedNum"
        "CNY", "RMB" -> "${prefix}¥$formattedNum"
        "EUR" -> "${prefix}€$formattedNum"
        "GBP" -> "${prefix}£$formattedNum"
        else -> "$prefix$formattedNum ${currency.uppercase()}"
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

private data class UploadedAttachment(
    val id: String,
    val label: String,
    val remotePath: String,
    val isImage: Boolean,
)

@Composable
private fun Composer(
    api: JeexApi,
    hostId: String,
    sessionId: String,
    cli: String,
    projectDirectory: String,
    active: Boolean,
    enabled: Boolean,
    running: Boolean,
    sending: Boolean,
    placeholder: String,
    controls: AiControls?,
    fallbackModel: String,
    insert: AiComposerInsert? = null,
    onInsertConsumed: () -> Unit = {},
    onOpenControls: () -> Unit,
    onStop: () -> Unit,
    onEnqueue: (String, List<QueuedAttachment>) -> Boolean,
    onSend: (String, (String) -> Unit) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val focusRequester = remember { FocusRequester() }
    var value by rememberSaveable(api.auth.serverUrl, api.auth.lastUsername, sessionId) { mutableStateOf("") }
    val attachments = remember(sessionId) { mutableStateListOf<UploadedAttachment>() }
    var attachOpen by remember { mutableStateOf(false) }
    var uploading by remember(sessionId) { mutableStateOf(false) }
    var notice by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(insert?.id) {
        val request = insert ?: return@LaunchedEffect
        value = listOf(value.trimEnd(), request.text).filter { it.isNotBlank() }.joinToString("\n\n")
        onInsertConsumed()
        focusRequester.requestFocus()
    }

    fun addAttachment(label: String, remotePath: String, isImage: Boolean) {
        attachments.add(
            UploadedAttachment(
                id = remotePath + "#" + System.nanoTime(),
                label = label,
                remotePath = remotePath,
                isImage = isImage,
            ),
        )
    }

    suspend fun resolveClipboardDir(): String {
        val base = projectDirectory.trim().trimEnd('/')
            .ifEmpty {
                runCatching { api.aiInfo(sessionId).directory.trim().trimEnd('/') }.getOrDefault("")
            }
            .ifEmpty {
                runCatching { api.sftpList(hostId, "", sessionId).path.trim().trimEnd('/') }.getOrDefault("")
            }
        if (base.isEmpty()) {
            throw IllegalStateException("无法获取当前项目目录，请稍后重试")
        }
        val clipDir = "$base/clipboard"
        runCatching { api.sftpMkdir(hostId, clipDir, sessionId) }
        return clipDir
    }

    val pickImage = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            uploading = true
            try {
                val bytes = withContext(Dispatchers.IO) {
                    val bitmap = context.contentResolver.openInputStream(uri)?.use {
                        BitmapFactory.decodeStream(it)
                    } ?: throw IllegalStateException("无法读取图片")
                    val maxSide = 2048
                    val scale = minOf(1f, maxSide.toFloat() / maxOf(bitmap.width, bitmap.height))
                    val scaled = if (scale < 1f) {
                        Bitmap.createScaledBitmap(
                            bitmap,
                            (bitmap.width * scale).toInt().coerceAtLeast(1),
                            (bitmap.height * scale).toInt().coerceAtLeast(1),
                            true,
                        )
                    } else {
                        bitmap
                    }
                    try {
                        ByteArrayOutputStream().use { out ->
                            scaled.compress(Bitmap.CompressFormat.PNG, 100, out)
                            out.toByteArray()
                        }
                    } finally {
                        if (scaled !== bitmap) scaled.recycle()
                        bitmap.recycle()
                    }
                }
                if (bytes.size > 25 * 1024 * 1024) {
                    throw IllegalStateException("图片超过 25 MB，请先裁剪")
                }
                val ts = System.currentTimeMillis()
                val clipDir = resolveClipboardDir()
                val remotePath = "$clipDir/clipboard-$ts-image.png"
                api.sftpUpload(hostId, remotePath, bytes, sessionId)
                addAttachment("图片 " + (attachments.count { it.isImage } + 1) + ".png", remotePath, true)
                Toast.makeText(context, "图片已上传", Toast.LENGTH_SHORT).show()
            } catch (failure: Exception) {
                Toast.makeText(
                    context,
                    failure.message ?: "图片上传失败",
                    Toast.LENGTH_LONG,
                ).show()
            } finally {
                uploading = false
            }
        }
    }

    val pickAttachment = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            uploading = true
            try {
                val displayName = queryAttachmentName(context, uri)
                val safeName = sanitizeAttachmentName(displayName)
                val bytes = withContext(Dispatchers.IO) {
                    context.contentResolver.openInputStream(uri)?.use { it.readBytes() }
                        ?: throw IllegalStateException("无法读取附件")
                }
                if (bytes.size > 25 * 1024 * 1024) {
                    throw IllegalStateException("附件超过 25 MB")
                }
                val clipDir = resolveClipboardDir()
                val remotePath = "$clipDir/clipboard-" + System.currentTimeMillis() + "-" + safeName
                api.sftpUpload(hostId, remotePath, bytes, sessionId)
                addAttachment(displayName, remotePath, false)
                Toast.makeText(context, "已上传 " + displayName, Toast.LENGTH_SHORT).show()
            } catch (failure: Exception) {
                Toast.makeText(
                    context,
                    failure.message ?: "附件上传失败",
                    Toast.LENGTH_LONG,
                ).show()
            } finally {
                uploading = false
            }
        }
    }

    fun submit() {
        if (!enabled) {
            notice = "当前会话不可输入"
            return
        }
        if ((value.isBlank() && attachments.isEmpty()) || uploading) return
        if (running) {
            val draftText = value.trim()
            val queuedFiles = attachments.map {
                QueuedAttachment(remotePath = it.remotePath, label = it.label, isImage = it.isImage)
            }
            if (onEnqueue(draftText, queuedFiles)) {
                value = ""
                attachments.clear()
                notice = null
            }
            focusRequester.requestFocus()
            return
        }
        if (sending) return
        val draftText = value.trim()
        val pendingFiles = attachments.toList()
        val fileLines = pendingFiles.joinToString("\n") { item ->
            if (item.remotePath.any { it.isWhitespace() }) "\"${item.remotePath}\"" else item.remotePath
        }
        val payload = when {
            draftText.isEmpty() -> fileLines
            fileLines.isEmpty() -> draftText
            else -> "$draftText\n$fileLines"
        }
        value = ""
        attachments.clear()
        notice = null
        onSend(payload) { _ ->
            if (value.isBlank()) value = draftText
            if (attachments.isEmpty()) attachments.addAll(pendingFiles)
        }
        // Sending must not steal focus: the keyboard stays up for the next turn.
        focusRequester.requestFocus()
    }

    val slashMatches = remember(value, cli) {
        if (!value.startsWith("/") || value.contains('\n')) {
            emptyList()
        } else {
            val q = value.trim().lowercase()
            slashCommandsForCli(cli).filter { it.command.lowercase().startsWith(q) }
        }
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(start = 12.dp, end = 12.dp, top = 4.dp, bottom = 10.dp),
    ) {
        if (slashMatches.isNotEmpty() && enabled) {
            Surface(
                shape = RoundedCornerShape(14.dp),
                color = MaterialTheme.colorScheme.surfaceContainerHigh,
                shadowElevation = 4.dp,
                border = BorderStroke(0.5.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f)),
                modifier = Modifier.fillMaxWidth().padding(bottom = 6.dp),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState())
                        .padding(horizontal = 8.dp, vertical = 6.dp),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    slashMatches.forEach { item ->
                        Surface(
                            onClick = {
                                if (item.command == "/model") {
                                    value = ""
                                    onOpenControls()
                                } else {
                                    value = item.command
                                }
                            },
                            shape = RoundedCornerShape(10.dp),
                            color = MaterialTheme.colorScheme.surfaceContainerLowest,
                            border = BorderStroke(0.5.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                Text(
                                    text = item.command,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontFamily = FontFamily.Monospace,
                                    color = MaterialTheme.colorScheme.primary,
                                )
                                Text(
                                    text = item.desc,
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }
            }
        }
        notice?.let { message ->
            Text(
                text = message,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.tertiary,
                modifier = Modifier.padding(start = 14.dp, bottom = 6.dp),
            )
        }
        val isDark = MaterialTheme.colorScheme.background.luminance() < 0.5f
        val composerBg = if (isDark) {
            MaterialTheme.colorScheme.surfaceContainerHigh
        } else {
            Color(0xFFF2F3F6)
        }
        val composerBorder = if (isDark) {
            MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.65f)
        } else {
            Color(0xFFDCDFE6)
        }
        val chipBg = if (isDark) {
            MaterialTheme.colorScheme.onSurface.copy(alpha = 0.10f)
        } else {
            Color.White
        }
        Surface(
            shape = RoundedCornerShape(24.dp),
            color = composerBg,
            shadowElevation = if (isDark) 8.dp else 6.dp,
            border = BorderStroke(1.dp, composerBorder),
        ) {
            Column(modifier = Modifier.fillMaxWidth()) {
                if (attachments.isNotEmpty()) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState())
                            .padding(start = 12.dp, end = 12.dp, top = 10.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        attachments.forEach { item ->
                            Surface(
                                shape = RoundedCornerShape(10.dp),
                                color = chipBg,
                                border = BorderStroke(
                                    0.5.dp,
                                    MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f),
                                ),
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    modifier = Modifier.padding(start = 8.dp, end = 4.dp, top = 4.dp, bottom = 4.dp),
                                ) {
                                    Icon(
                                        if (item.isImage) Icons.Rounded.Image else Icons.Rounded.AttachFile,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(14.dp),
                                    )
                                    Spacer(Modifier.width(4.dp))
                                    Text(
                                        text = item.label,
                                        style = MaterialTheme.typography.labelSmall,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.widthIn(max = 120.dp),
                                    )
                                    Box(
                                        contentAlignment = Alignment.Center,
                                        modifier = Modifier
                                            .padding(start = 4.dp)
                                            .size(20.dp)
                                            .clickable { attachments.remove(item) },
                                    ) {
                                        Icon(
                                            Icons.Rounded.Close,
                                            contentDescription = "移除附件",
                                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                            modifier = Modifier.size(13.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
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
                        .focusRequester(focusRequester)
                        .focusProperties { canFocus = active },
                    enabled = true,
                    readOnly = !enabled,
                    textStyle = inputStyle,
                    cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                    maxLines = 5,
                    keyboardOptions = KeyboardOptions(
                        imeAction = ImeAction.Send,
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
                            onClick = { if (!uploading) attachOpen = true },
                            enabled = enabled && !uploading,
                            shape = CircleShape,
                            color = chipBg,
                            modifier = Modifier.size(34.dp),
                        ) {
                            Box(contentAlignment = Alignment.Center) {
                                if (uploading) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(16.dp),
                                        strokeWidth = 2.dp,
                                    )
                                } else {
                                    Icon(
                                        Icons.Rounded.Add,
                                        contentDescription = "上传图片或附件",
                                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                        modifier = Modifier.size(19.dp),
                                    )
                                }
                            }
                        }
                        DropdownMenu(
                            expanded = attachOpen,
                            onDismissRequest = { attachOpen = false },
                        ) {
                            DropdownMenuItem(
                                text = { Text("上传图片") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.Image, contentDescription = null)
                                },
                                onClick = {
                                    attachOpen = false
                                    pickImage.launch("image/*")
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("上传附件") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.AttachFile, contentDescription = null)
                                },
                                onClick = {
                                    attachOpen = false
                                    pickAttachment.launch(arrayOf("*/*"))
                                },
                            )
                        }
                    }

                    Spacer(Modifier.width(6.dp))

                    // The chip takes whatever is left so attach + send
                    // always fit on a narrow phone, while keeping breathing
                    // room before the send/stop button.
                    Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                        ComposerModelChip(
                            controls = controls,
                            fallbackModel = fallbackModel,
                            onClick = onOpenControls,
                        )
                    }

                    Spacer(Modifier.width(8.dp))

                    val hasDraft = value.isNotBlank() || attachments.isNotEmpty()
                    if (running && !hasDraft) {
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
                    } else if (running) {
                        val canQueue = enabled && !uploading
                        FilledIconButton(
                            onClick = { submit() },
                            enabled = canQueue,
                            modifier = Modifier.size(34.dp),
                            shape = CircleShape,
                            colors = IconButtonDefaults.filledIconButtonColors(
                                containerColor = MaterialTheme.colorScheme.primary,
                                contentColor = MaterialTheme.colorScheme.onPrimary,
                                disabledContainerColor = chipBg,
                                disabledContentColor = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.45f),
                            ),
                        ) {
                            Icon(
                                Icons.AutoMirrored.Rounded.PlaylistAdd,
                                contentDescription = "加入队列任务",
                                modifier = Modifier.size(19.dp),
                            )
                        }
                    } else {
                        val canSend = enabled && !sending && !uploading && (value.isNotBlank() || attachments.isNotEmpty())
                        FilledIconButton(
                            onClick = { submit() },
                            enabled = canSend,
                            modifier = Modifier.size(34.dp),
                            shape = CircleShape,
                            colors = IconButtonDefaults.filledIconButtonColors(
                                containerColor = MaterialTheme.colorScheme.primary,
                                contentColor = MaterialTheme.colorScheme.onPrimary,
                                disabledContainerColor = chipBg,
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

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ComposerModelChip(
    controls: AiControls?,
    fallbackModel: String,
    onClick: () -> Unit,
) {
    val isDark = MaterialTheme.colorScheme.background.luminance() < 0.5f
    val parts = remember(controls, fallbackModel) {
        when {
            controls != null -> aiCompactModelParts(aiModelShortLabel(controls))
            fallbackModel.isNotBlank() -> aiCompactModelParts(aiModelDisplayName(fallbackModel))
            else -> AiCompactModelParts(name = "模型")
        }
    }
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(50),
        color = MaterialTheme.colorScheme.onSurface.copy(alpha = if (isDark) 0.08f else 0.055f),
        border = BorderStroke(
            0.5.dp,
            MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.3f),
        ),
        modifier = Modifier.widthIn(max = 220.dp),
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
                text = parts.name.ifBlank { "模型" },
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurface,
                maxLines = 1,
                softWrap = false,
                modifier = Modifier
                    .weight(1f, fill = false)
                    .basicMarquee(initialDelayMillis = 800, repeatDelayMillis = 1400),
            )
            if (parts.effort.isNotBlank()) {
                Spacer(Modifier.width(4.dp))
                Text(
                    text = "· ${parts.effort}",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.primary,
                    maxLines = 1,
                    softWrap = false,
                )
            }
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

private fun queryAttachmentName(context: Context, uri: Uri): String {
    runCatching {
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)
            ?.use { cursor ->
                if (cursor.moveToFirst()) {
                    val idx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                    if (idx >= 0) {
                        val name = cursor.getString(idx)?.trim().orEmpty()
                        if (name.isNotEmpty()) return name
                    }
                }
            }
    }
    return uri.lastPathSegment?.substringAfterLast('/')?.takeIf { it.isNotBlank() } ?: "attachment.bin"
}

private fun sanitizeAttachmentName(name: String): String {
    val cleaned = name.replace(Regex("[^A-Za-z0-9._-]"), "_").trim('_')
    return cleaned.takeIf { it.isNotEmpty() }?.take(80) ?: "attachment.bin"
}

private fun aiSenderName(cli: String): String = when (cli.lowercase()) {
    "codex" -> "Codex"
    "claude" -> "Claude"
    "agy", "antigravity" -> "Antigravity"
    else -> "AI"
}

private fun copyToSystemClipboard(context: Context, label: String, text: String, toastText: String) {
    val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return
    cm.setPrimaryClip(ClipData.newPlainText(label, text))
    Toast.makeText(context, toastText, Toast.LENGTH_SHORT).show()
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun MessageBubble(
    message: AiMessage,
    imageTransformer: com.mikepenz.markdown.model.ImageTransformer,
    onLink: (String) -> Unit,
    cli: String,
    senderFallback: String,
    activities: List<AiActivity> = emptyList(),
    reasoningExpansion: AiReasoningExpansionState,
    onMessageMenu: () -> Unit = {},
    animateTyping: Boolean = false,
    onTypingTick: () -> Unit = {},
    onTypingFinished: () -> Unit = {},
) {
    val context = LocalContext.current
    val isUser = message.role.equals("user", ignoreCase = true)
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
                modifier = Modifier.widthIn(max = 312.dp).combinedClickable(
                    onClick = {}, onLongClickLabel = "消息操作", onLongClick = onMessageMenu,
                ),
            ) {
                SelectionContainer {
                    AiMarkdown(
                        content = message.content,
                        textColor = MaterialTheme.colorScheme.onPrimaryContainer,
                        compact = true,
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    )
                }
            }
        }
    } else {
        val shouldAnimate = animateTyping && message.content.length <= 1_200
        var visibleChars by rememberSaveable(message.id) {
            mutableStateOf(if (shouldAnimate) 0 else message.content.length)
        }
        val latestOnTick by rememberUpdatedState(onTypingTick)
        val latestOnFinished by rememberUpdatedState(onTypingFinished)
        LaunchedEffect(message.id, message.content, shouldAnimate) {
            val total = message.content.length
            if (!shouldAnimate || total == 0) {
                if (visibleChars != total) visibleChars = total
                latestOnFinished()
                return@LaunchedEffect
            }
            if (visibleChars >= total) {
                latestOnFinished()
                return@LaunchedEffect
            }
            val step = when {
                total <= 120 -> 1
                total <= 360 -> 2
                total <= 900 -> 3
                else -> (total / 200).coerceIn(4, 12)
            }
            var tickCount = 0
            while (isActive && visibleChars < total) {
                visibleChars = (visibleChars + step).coerceAtMost(total)
                tickCount++
                if (tickCount % 6 == 0 || visibleChars == total) {
                    latestOnTick()
                }
                if (visibleChars < total) {
                    delay(28L)
                }
            }
            latestOnFinished()
        }
        val shownContent = aiMessageShownContent(message.content, visibleChars, shouldAnimate)
        val isTypingNow = shouldAnimate && visibleChars < message.content.length
        val displaySender = remember(message.model, senderFallback) {
            aiModelDisplayName(message.model).ifBlank { senderFallback }
        }
        val displayTime = remember(message.timestamp) {
            formatAiMessageTime(message.timestamp)
        }
        Column(Modifier.fillMaxWidth().padding(end = 20.dp)) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.fillMaxWidth().padding(start = 2.dp, end = 2.dp, bottom = 6.dp),
            ) {
                Surface(
                    color = aiBrandContainer(cli),
                    shape = CircleShape,
                    modifier = Modifier.size(34.dp),
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        AiBrandIcon(cli = cli, size = 20.dp)
                    }
                }
                Spacer(Modifier.width(9.dp))
                Column(Modifier.weight(1f)) {
                    Text(
                        text = displaySender,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.Medium,
                        color = MaterialTheme.colorScheme.onSurface,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (displayTime.isNotEmpty()) {
                        Text(
                            text = displayTime,
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.5.sp),
                            color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.72f),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .clickable {
                            copyToSystemClipboard(context, "ai-reply", message.content, "已复制回复")
                        }
                        .padding(horizontal = 4.dp, vertical = 2.dp),
                ) {
                    Icon(
                        Icons.Rounded.ContentCopy,
                        contentDescription = "复制回复",
                        tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                        modifier = Modifier.size(14.dp),
                    )
                }
                IconButton(onClick = onMessageMenu, modifier = Modifier.size(36.dp)) {
                    Icon(Icons.Rounded.MoreVert, contentDescription = "消息操作", modifier = Modifier.size(18.dp))
                }
            }
            Surface(
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.34f),
                shape = RoundedCornerShape(14.dp),
                border = BorderStroke(
                    0.8.dp,
                    MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.32f),
                ),
                modifier = Modifier.fillMaxWidth().combinedClickable(
                    onClick = {}, onLongClickLabel = "消息操作", onLongClick = onMessageMenu,
                ),
            ) {
                Column(modifier = Modifier.fillMaxWidth()) {
                    if (activities.isNotEmpty()) {
                        EmbeddedActivitySection(
                            activities = activities,
                            live = false,
                            reasoningExpansion = reasoningExpansion,
                            modifier = Modifier.padding(horizontal = 13.dp, vertical = 8.dp),
                        )
                        HorizontalDivider(
                            thickness = 0.5.dp,
                            color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.38f),
                        )
                    }
                    SelectionContainer {
                        if (isTypingNow) {
                            Text(
                                text = shownContent,
                                color = MaterialTheme.colorScheme.onSurface,
                                style = MaterialTheme.typography.bodyMedium.copy(lineHeight = 22.sp),
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 13.dp, vertical = 11.dp),
                            )
                        } else {
                            AiMarkdown(
                                content = shownContent,
                                textColor = MaterialTheme.colorScheme.onSurface,
                                imageTransformer = imageTransformer,
                                onLink = onLink,
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 13.dp, vertical = 11.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun LiveAssistantCard(
    cli: String,
    senderFallback: String,
    activities: List<AiActivity>,
    awaitingConfirmation: Boolean,
    onOpenConfirmation: () -> Unit,
    reasoningExpansion: AiReasoningExpansionState,
) {
    Column(Modifier.fillMaxWidth().padding(end = 20.dp)) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.fillMaxWidth().padding(start = 2.dp, end = 2.dp, bottom = 6.dp),
        ) {
            Surface(
                color = aiBrandContainer(cli),
                shape = CircleShape,
                modifier = Modifier.size(34.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    AiBrandIcon(cli = cli, size = 20.dp)
                }
            }
            Spacer(Modifier.width(9.dp))
            Text(
                text = senderFallback.ifBlank { aiSenderName(cli) },
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.Medium,
                color = MaterialTheme.colorScheme.onSurface,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
        }
        Surface(
            color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.34f),
            shape = RoundedCornerShape(14.dp),
            border = BorderStroke(
                0.8.dp,
                if (awaitingConfirmation) {
                    MaterialTheme.colorScheme.tertiary.copy(alpha = 0.55f)
                } else {
                    MaterialTheme.colorScheme.primary.copy(alpha = 0.30f)
                },
            ),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 13.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (awaitingConfirmation) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable(onClick = onOpenConfirmation)
                            .padding(vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(7.dp),
                    ) {
                        PulsingDot(MaterialTheme.colorScheme.tertiary, size = 7.dp)
                        Text(
                            text = "等待终端确认 · 点击处理",
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.Medium,
                            color = MaterialTheme.colorScheme.tertiary,
                            modifier = Modifier.weight(1f),
                        )
                        Icon(
                            imageVector = Icons.Rounded.ChevronRight,
                            contentDescription = "打开确认",
                            tint = MaterialTheme.colorScheme.tertiary,
                            modifier = Modifier.size(16.dp),
                        )
                    }
                    if (activities.isNotEmpty()) {
                        HorizontalDivider(
                            thickness = 0.5.dp,
                            color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f),
                        )
                    }
                }
                if (activities.isNotEmpty()) {
                    EmbeddedActivitySection(
                        activities = activities,
                        live = !awaitingConfirmation,
                        reasoningExpansion = reasoningExpansion,
                    )
                } else if (!awaitingConfirmation) {
                    Row(
                        modifier = Modifier.padding(vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        val transition = rememberInfiniteTransition(label = "typing")
                        val phase by transition.animateFloat(
                            initialValue = 0f,
                            targetValue = 3f,
                            animationSpec = infiniteRepeatable(tween(1200, easing = LinearEasing)),
                            label = "typing-phase",
                        )
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            repeat(3) { index ->
                                val active = phase.toInt().coerceIn(0, 2) == index
                                Box(
                                    Modifier
                                        .padding(end = if (index < 2) 5.dp else 0.dp)
                                        .size(6.dp)
                                        .alpha(if (active) 1f else 0.28f)
                                        .background(MaterialTheme.colorScheme.primary, CircleShape),
                                )
                            }
                        }
                        Text(
                            text = "正在思考中…",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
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

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun EmbeddedActivitySection(
    activities: List<AiActivity>,
    live: Boolean,
    reasoningExpansion: AiReasoningExpansionState,
    modifier: Modifier = Modifier,
) {
    val expansionKey = activityExpansionKey(activities.firstOrNull())
    val expanded = reasoningExpansion.isExpanded(expansionKey)
    val previewCount = 3
    val shown = when {
        expanded -> activities
        live -> activities.takeLast(previewCount)
        else -> emptyList()
    }
    val hiddenCount = (activities.size - shown.size).coerceAtLeast(0)
    val railColor = if (live) {
        MaterialTheme.colorScheme.primary.copy(alpha = 0.45f)
    } else {
        MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.65f)
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .combinedClickable(
                onClick = { reasoningExpansion.toggle(expansionKey) },
                onDoubleClick = { reasoningExpansion.collapse(expansionKey) },
            ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = 2.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (live) {
                PulsingDot(MaterialTheme.colorScheme.primary, size = 6.dp)
            } else {
                Icon(
                    imageVector = Icons.Rounded.Psychology,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.8f),
                    modifier = Modifier.size(14.dp),
                )
            }
            Text(
                text = if (live) {
                    "正在思考与执行 · ${activities.size} 步"
                } else {
                    "已思考与执行 ${activities.size} 步"
                },
                style = MaterialTheme.typography.labelSmall,
                fontWeight = if (live) FontWeight.Medium else FontWeight.Normal,
                color = if (live) {
                    MaterialTheme.colorScheme.primary
                } else {
                    MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.85f)
                },
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (live && hiddenCount > 0 && !expanded) {
                Text(
                    text = "· 展开全部",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.primary.copy(alpha = 0.85f),
                )
            }
            Spacer(Modifier.weight(1f))
            Icon(
                imageVector = if (expanded) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                contentDescription = if (expanded) "收起" else "展开",
                tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                modifier = Modifier.size(15.dp),
            )
        }

        if (shown.isNotEmpty()) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 6.dp, top = 4.dp, bottom = 2.dp)
                    .drawBehind {
                        drawLine(
                            color = railColor,
                            start = Offset(0f, 4f),
                            end = Offset(0f, size.height - 4f),
                            strokeWidth = 2.dp.toPx(),
                        )
                    }
                    .padding(start = 10.dp),
                verticalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                shown.forEach { item ->
                    val (icon, tint, mono) = when (item.kind) {
                        "summary" -> Triple(Icons.Rounded.Psychology, MaterialTheme.colorScheme.tertiary, false)
                        "tool" -> Triple(Icons.Rounded.Build, MaterialTheme.colorScheme.primary, true)
                        "status" -> Triple(Icons.Rounded.CheckCircleOutline, MaterialTheme.colorScheme.onSurfaceVariant, false)
                        else -> Triple(Icons.Rounded.ChatBubbleOutline, MaterialTheme.colorScheme.onSurfaceVariant, false)
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.Top,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(
                            imageVector = icon,
                            contentDescription = null,
                            tint = tint.copy(alpha = 0.85f),
                            modifier = Modifier.padding(top = 2.dp).size(12.dp),
                        )
                        Text(
                            text = item.text,
                            style = if (mono) {
                                MaterialTheme.typography.bodySmall.copy(
                                    fontFamily = FontFamily.Monospace,
                                    fontSize = 11.5.sp,
                                )
                            } else {
                                MaterialTheme.typography.bodySmall
                            },
                            color = if (item.kind == "status") {
                                MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.78f)
                            } else {
                                MaterialTheme.colorScheme.onSurfaceVariant
                            },
                            maxLines = if (expanded) 12 else 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        }
    }
}

private fun activityExpansionKey(activity: AiActivity?): String =
    activity?.turnID?.takeIf { it.isNotBlank() } ?: activity?.id.orEmpty()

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

private fun formatAiMessageTime(value: String): String {
    if (value.isBlank()) return ""
    return runCatching {
        val zone = java.time.ZoneId.systemDefault()
        val time = java.time.Instant.parse(value).atZone(zone)
        val today = java.time.LocalDate.now(zone)
        val pattern = if (time.toLocalDate() == today) "HH:mm" else "MM-dd HH:mm"
        java.time.format.DateTimeFormatter.ofPattern(pattern).format(time)
    }.getOrDefault("")
}

private fun formatElapsed(seconds: Long): String {
    val minutes = seconds / 60
    val rest = seconds % 60
    return if (minutes > 0) {
        minutes.toString() + ":" + rest.toString().padStart(2, '0')
    } else {
        rest.toString() + "s"
    }
}
