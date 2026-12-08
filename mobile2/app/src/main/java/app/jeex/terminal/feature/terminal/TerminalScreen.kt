package app.jeex.terminal.feature.terminal

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.SharedPreferences
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Typeface
import android.graphics.fonts.Font as TypefaceFont
import android.graphics.fonts.FontFamily as TypefaceFamily
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.view.View
import android.view.inputmethod.InputMethodManager
import android.widget.Toast
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.ArrowDownward
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ContentPaste
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.Fullscreen
import androidx.compose.material.icons.rounded.FullscreenExit
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.Keyboard
import androidx.compose.material.icons.rounded.KeyboardCommandKey
import androidx.compose.material.icons.rounded.KeyboardHide
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.PanTool
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.SelectAll
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material.icons.rounded.TextDecrease
import androidx.compose.material.icons.rounded.TextIncrease
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import app.jeex.terminal.core.net.ObserveNetworkRecovery
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.ui.theme.JeexTheme
import com.termux.terminal.RemoteTerminalSession
import com.termux.view.TerminalView
import java.io.ByteArrayOutputStream
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private val TerminalBackground = Color(0xFF0E0F14)
private val BarBackground = Color(0xFF12141B)
private val HairLine = Color(0xFF232936)
private val RaisedBackground = Color(0xFF171B24)
private val AccentBlue = Color(0xFF6EA8FE)
private val AccentSoft = Color(0xFF8AB4FF)
private val TerminalText = Color(0xFFE7E9F3)
private val MutedText = Color(0xFF98A2B3)
private val DangerText = Color(0xFFFF8A80)
private val WarningText = Color(0xFFFFC46B)

private data class TerminalKey(val label: String, val bytes: ByteArray)

private val terminalKeys = listOf(
    TerminalKey("Esc", byteArrayOf(27)),
    TerminalKey("Tab", byteArrayOf(9)),
    TerminalKey("Enter", byteArrayOf(13)),
    TerminalKey("Ctrl+C", byteArrayOf(3)),
    TerminalKey("Ctrl+D", byteArrayOf(4)),
    TerminalKey("Ctrl+Z", byteArrayOf(26)),
    TerminalKey("Ctrl+A", byteArrayOf(1)),
    TerminalKey("Ctrl+E", byteArrayOf(5)),
    TerminalKey("Ctrl+U", byteArrayOf(21)),
    TerminalKey("Ctrl+K", byteArrayOf(11)),
    TerminalKey("Ctrl+W", byteArrayOf(23)),
    TerminalKey("↑", byteArrayOf(27, 91, 65)),
    TerminalKey("↓", byteArrayOf(27, 91, 66)),
    TerminalKey("←", byteArrayOf(27, 91, 68)),
    TerminalKey("→", byteArrayOf(27, 91, 67)),
)

private val defaultPinnedKeys = listOf("Esc", "Tab", "Ctrl+C", "↑", "↓", "←", "→")

private fun loadPinnedTerminalKeys(prefs: SharedPreferences): List<String> {
    val raw = prefs.getString("terminalShortcuts", null) ?: return defaultPinnedKeys
    val wanted = raw.split(',').map { it.trim() }.toSet()
    return terminalKeys.map { it.label }.filter { it in wanted }
}

@Composable
fun TerminalScreen(
    api: JeexApi,
    session: SessionRecord,
    onBack: () -> Unit,
    onOpenFiles: () -> Unit,
) {
    // The terminal page is always dark; keep menus, dialogs and sheets on the
    // same scheme even when the app itself uses the light appearance.
    JeexTheme(darkTheme = true) {
        TerminalScreenContent(api, session, onBack, onOpenFiles)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun TerminalScreenContent(
    api: JeexApi,
    session: SessionRecord,
    onBack: () -> Unit,
    onOpenFiles: () -> Unit,
) {
    val context = LocalContext.current
    val prefs = remember { context.getSharedPreferences("jeex_terminal", Context.MODE_PRIVATE) }
    val handler = remember { Handler(Looper.getMainLooper()) }
    val keyboard = remember {
        context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
    }
    val clipboard = remember {
        context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    }
    val focusManager = LocalFocusManager.current
    val rootView = LocalView.current
    val scope = rememberCoroutineScope()
    val composerFocus = remember { FocusRequester() }

    var epoch by remember { mutableIntStateOf(0) }
    var selecting by remember { mutableStateOf(false) }
    var selectionChars by remember { mutableIntStateOf(0) }
    val bindings = remember(epoch) { TerminalBindings(context) }
    bindings.onCopyModeChanged = { active -> handler.post { selecting = active } }
    var fontSize by remember { mutableIntStateOf(prefs.getInt("fontSize", 14)) }
    var fontAccum by remember { mutableFloatStateOf(fontSize.toFloat()) }
    var status by remember { mutableStateOf("连接中…") }
    var controlled by remember { mutableStateOf(true) }
    var termView by remember { mutableStateOf<TerminalView?>(null) }
    var socket by remember(epoch) { mutableStateOf<TerminalSocket?>(null) }
    var remote by remember(epoch) { mutableStateOf<RemoteTerminalSession?>(null) }
    var showMenu by remember { mutableStateOf(false) }
    var immersive by remember { mutableStateOf(false) }
    var composerOpen by remember { mutableStateOf(false) }
    val draftState = remember { mutableStateOf("") }
    var enterSends by remember { mutableStateOf(prefs.getBoolean("terminalEnterSends", true)) }
    var pinnedKeys by remember { mutableStateOf(loadPinnedTerminalKeys(prefs)) }
    val activePinnedKeys = remember(pinnedKeys) {
        terminalKeys.filter { it.label in pinnedKeys }
    }
    var shortcutsOpen by remember { mutableStateOf(false) }
    var infoOpen by remember { mutableStateOf(false) }
    var confirmSend by remember { mutableStateOf<String?>(null) }
    var following by remember { mutableStateOf(true) }
    var uploadingImage by remember { mutableStateOf(false) }

    fun toast(message: String) {
        Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
    }

    fun hideKeyboard() {
        val token = rootView.windowToken ?: return
        keyboard.hideSoftInputFromWindow(token, 0)
    }

    fun closeComposer() {
        composerOpen = false
        focusManager.clearFocus()
        hideKeyboard()
    }

    fun openComposer(text: String? = null) {
        termView?.takeIf { it.isSelectingText }?.stopTextSelectionMode()
        if (text != null) {
            draftState.value = if (draftState.value.isBlank()) text else draftState.value + text
        }
        immersive = false
        composerOpen = true
    }

    fun sendKey(key: TerminalKey) {
        if (!controlled) {
            toast("只读预览，先点顶栏“接管”")
            return
        }
        val transport = socket
        if (transport == null) {
            toast("终端尚未连接")
            return
        }
        transport.sendInput(key.bytes)
    }

    fun performSend(text: String) {
        val term = bindings.session
        if (term == null) {
            toast("终端尚未连接")
            return
        }
        term.paste(text)
        socket?.sendInput(byteArrayOf(13))
        draftState.value = ""
        confirmSend = null
    }

    fun submitDraft() {
        val text = draftState.value
        if (text.isBlank()) return
        if (!controlled) {
            toast("只读预览，先点顶栏“接管”")
            return
        }
        if (bindings.session == null) {
            toast("终端尚未连接")
            return
        }
        val bracketed = termView?.mEmulator?.isBracketedPasteMode ?: false
        if (text.contains('\n') && !bracketed) {
            confirmSend = text
            return
        }
        performSend(text)
    }

    fun pasteIntoComposer() {
        val item = clipboard.primaryClip
        val text = if (item != null && item.itemCount > 0) {
            item.getItemAt(0).coerceToText(context)?.toString().orEmpty()
        } else {
            ""
        }
        if (text.isEmpty()) {
            toast("剪贴板没有文本")
            return
        }
        openComposer(text)
    }

    fun copyVisibleScreen() {
        val text = termView?.visibleText.orEmpty()
        if (text.isEmpty()) {
            toast("终端尚未连接")
            return
        }
        clipboard.setPrimaryClip(ClipData.newPlainText("terminal", text))
        toast("已复制当前屏幕")
    }

    fun toggleSelectionMode() {
        val view = termView ?: return
        closeComposer()
        if (view.isSelectingText) {
            view.stopTextSelectionMode()
        } else {
            view.startTextSelectionAtCenter()
        }
    }

    fun copySelection() {
        val view = termView ?: return
        val text = view.selectedText
        if (text.isBlank()) {
            toast("没有选中文本")
            return
        }
        clipboard.setPrimaryClip(ClipData.newPlainText("terminal", text))
        view.stopTextSelectionMode()
        toast("已复制 " + text.length + " 个字符")
    }

    fun pasteSelection() {
        termView?.takeIf { it.isSelectingText }?.stopTextSelectionMode()
        if (!controlled) {
            toast("只读预览，先接管")
            return
        }
        bindings.pasteClipboard()
    }

    fun toggleFullscreen() {
        immersive = !immersive
        if (immersive) {
            closeComposer()
        }
    }

    fun reconnect() {
        closeComposer()
        status = "连接中…"
        epoch += 1
    }

    fun changeFontSize(delta: Int) {
        val next = (fontSize + delta).coerceIn(7, 30)
        if (next == fontSize) return
        fontSize = next
        fontAccum = next.toFloat()
        termView?.setTextSize(next)
        prefs.edit().putInt("fontSize", next).apply()
    }

    // Codex's Ctrl+V reads the remote system clipboard, which does not exist on
    // a headless SSH host. Pick a local image, upload it beside the session and
    // paste the path: Codex attaches regular image paths without X11.
    val pickImage = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            uploadingImage = true
            try {
                val resolver = context.contentResolver
                val bitmap = withContext(Dispatchers.IO) {
                    resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it) }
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
                val bytes = withContext(Dispatchers.IO) {
                    ByteArrayOutputStream().use { out ->
                        scaled.compress(Bitmap.CompressFormat.PNG, 100, out)
                        out.toByteArray()
                    }
                }
                if (scaled !== bitmap) scaled.recycle()
                bitmap.recycle()
                if (bytes.size > 25 * 1024 * 1024) {
                    throw IllegalStateException("图片超过 25 MB，请先裁剪")
                }
                val remotePath = "/tmp/jeex-image-" + System.currentTimeMillis() + ".png"
                api.sftpUpload(session.hostId, remotePath, bytes, session.id)
                val term = bindings.session
                    ?: throw IllegalStateException("终端尚未连接")
                term.paste(remotePath)
                Toast.makeText(context, "图片已发送", Toast.LENGTH_SHORT).show()
            } catch (error: Exception) {
                Toast.makeText(
                    context,
                    error.message ?: "图片发送失败",
                    Toast.LENGTH_LONG,
                ).show()
            } finally {
                uploadingImage = false
            }
        }
    }

    // History replay is only faithful when the emulator already has the same
    // rows/columns the TUI painted with, so the socket must not start before
    // the view has been measured and the session is created at that size.
    var connecting by remember(epoch) { mutableStateOf(false) }

    fun startTerminalSocket(connectCols: Int, connectRows: Int) {
        if (remote != null || socket != null) return
        val term = RemoteTerminalSession(connectCols, connectRows, 6000, bindings, bindings)
        bindings.session = term
        remote = term
        termView?.attachSession(term)
        // A full-screen TUI only paints correctly at the grid it was laid out
        // for. Replaying it at another size and then reflowing to the phone
        // leaves a scrambled half-old frame, so for alternate-screen sessions
        // a mismatched replay is skipped and the TUI repaints after SIGWINCH.
        // Coalesce bursty WebSocket output into ~60fps batches so high-throughput
        // CLI streaming does not flood the main looper with per-packet invalidates.
        val outputLock = Any()
        val pendingOutput = ByteArrayOutputStream(4096)
        var flushScheduled = false
        val flushOutput = Runnable {
            val chunk = synchronized(outputLock) {
                flushScheduled = false
                if (pendingOutput.size() == 0) {
                    null
                } else {
                    val bytes = pendingOutput.toByteArray()
                    pendingOutput.reset()
                    bytes
                }
            }
            if (chunk != null) term.append(chunk, chunk.size)
        }
        var suppressReplay = false
        val transport = TerminalSocket(
            api = api,
            sessionId = session.id,
            deviceId = api.auth.deviceId,
            listener = object : TerminalSocket.Listener {
                override fun onOutput(data: ByteArray) {
                    val shouldSchedule = synchronized(outputLock) {
                        pendingOutput.write(data)
                        if (!flushScheduled) {
                            flushScheduled = true
                            true
                        } else {
                            false
                        }
                    }
                    if (shouldSchedule) handler.postDelayed(flushOutput, 16L)
                }

                override fun onReplayStart(cols: Int, rows: Int, alternateScreen: Boolean) {
                    handler.post {
                        flushOutput.run()
                        suppressReplay = alternateScreen && (cols != connectCols || rows != connectRows)
                        // Only full-screen apps need their original grid: shell
                        // history stays wrapped for the phone so re-entry looks
                        // the same as the first visit.
                        if (alternateScreen) term.resizeForReplay(cols, rows)
                    }
                }

                override fun onReplay(data: ByteArray) {
                    handler.post { if (!suppressReplay) term.appendReplay(data, data.size) }
                }

                override fun onReplayEnd() {
                    handler.post {
                        flushOutput.run()
                        suppressReplay = false
                        termView?.updateSize()
                    }
                }

                override fun onStatus(text: String) {
                    handler.post { status = text }
                }

                override fun onControlled(granted: Boolean) {
                    handler.post { controlled = granted }
                }

                override fun onFinished(state: String?, message: String?) {
                    handler.post { status = message ?: state ?: "会话已结束" }
                }
            },
        )
        socket = transport
        transport.start(connectCols, connectRows)
    }

    fun connectTerminal(connectCols: Int, connectRows: Int) {
        if (remote != null || socket != null || connecting) return
        connecting = true
        scope.launch {
            try {
                // A restart drops the in-memory terminal while the tmux session
                // survives; restore reattaches it before the websocket, so a tap
                // on the session resumes the real CLI instead of a 409.
                api.restoreSession(session.id)
            } catch (_: Exception) {
                // The attach below reports the authoritative state.
            }
            connecting = false
            startTerminalSocket(connectCols, connectRows)
        }
    }

    DisposableEffect(session.id, epoch) {
        onDispose {
            socket?.stop()
            socket = null
        }
    }

    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner, socket) {
        var backgroundedAt = 0L
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_STOP -> backgroundedAt = System.currentTimeMillis()
                Lifecycle.Event.ON_START -> {
                    if (backgroundedAt > 0L) {
                        val awayMs = System.currentTimeMillis() - backgroundedAt
                        backgroundedAt = 0L
                        // Backgrounding for >10s often leaves a half-open TCP socket;
                        // force a seamless resume from streamId/liveOffset.
                        socket?.ensureConnected(force = awayMs > 10_000L)
                    }
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    ObserveNetworkRecovery(enabled = socket != null) {
        socket?.ensureConnected(force = true)
    }

    bindings.sendBytes = { data -> socket?.sendInput(data) }
    bindings.resizeTerminal = { cols, rows -> socket?.scheduleResize(cols, rows) }
    bindings.zoomTerminal = { scale ->
        val next = (fontAccum * scale).coerceIn(7f, 30f)
        fontAccum = next
        val rounded = next.roundToInt()
        if (rounded != fontSize) {
            fontSize = rounded
            termView?.setTextSize(rounded)
            prefs.edit().putInt("fontSize", rounded).apply()
        }
    }
    bindings.onTapped = {
        termView?.let { view ->
            view.requestFocus()
            keyboard.showSoftInput(view, InputMethodManager.SHOW_IMPLICIT)
        }
    }
    bindings.onScreenUpdate = {
        val view = termView
        if (view != null) {
            val update = {
                if (view.isSelectingText) {
                    view.onScreenUpdated()
                } else {
                    // Keep the user's scroll position when output arrives.
                    // Frame the transcript shift so a scrolled-up viewport
                    // stays on the same lines instead of jumping.
                    val emulator = view.mEmulator
                    if (emulator != null) {
                        val scrolled = emulator.scrollCounter
                        if (scrolled != 0) {
                            if (view.topRow < 0) view.setTopRow(view.topRow - scrolled)
                            emulator.clearScrollCounter()
                        }
                        val history = emulator.screen.activeTranscriptRows
                        if (view.topRow < -history) view.setTopRow(-history)
                    }
                    view.invalidate()
                }
            }
            if (Looper.myLooper() == Looper.getMainLooper()) {
                update()
            } else {
                handler.post(update)
            }
        }
    }

    LaunchedEffect(termView) {
        while (true) {
            val view = termView
            if (view != null && !view.isSelectingText) {
                val atBottom = view.topRow == 0
                if (atBottom != following) following = atBottom
            }
            delay(350)
        }
    }

    LaunchedEffect(selecting) {
        if (!selecting) {
            selectionChars = 0
            return@LaunchedEffect
        }
        while (true) {
            val count = runCatching { termView?.selectedText?.length }.getOrNull() ?: 0
            if (count != selectionChars) selectionChars = count
            delay(250)
        }
    }

    LaunchedEffect(composerOpen) {
        if (composerOpen) {
            delay(80)
            runCatching { composerFocus.requestFocus() }
        }
    }

    BackHandler {
        when {
            confirmSend != null -> confirmSend = null
            shortcutsOpen -> shortcutsOpen = false
            infoOpen -> infoOpen = false
            showMenu -> showMenu = false
            selecting -> termView?.stopTextSelectionMode()
            immersive -> immersive = false
            composerOpen -> closeComposer()
            else -> onBack()
        }
    }

    val reconnecting = status.contains("重连中")
    val failure = when {
        reconnecting -> null
        status.startsWith("连接中断") -> status
        status.startsWith("连接已关闭") -> "连接已断开，可重新连接"
        status == "会话已结束" -> "会话已结束"
        else -> null
    }
    val statusText = if (!controlled && !reconnecting) "只读预览 · 点击接管" else status
    val statusColor = when {
        reconnecting || !controlled -> WarningText
        failure != null -> DangerText
        else -> AccentSoft
    }

    Scaffold(
        modifier = Modifier.fillMaxSize().imePadding(),
        containerColor = TerminalBackground,
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        topBar = {
            if (!immersive) {
                TerminalTopBar(
                    title = session.name.ifBlank { "终端" },
                    status = statusText,
                    statusColor = statusColor,
                    controlled = controlled,
                    onBack = onBack,
                    onTakeControl = { socket?.requestControl(true) },
                ) {
                    Box {
                        IconButton(onClick = { showMenu = true }) {
                            Icon(
                                Icons.Rounded.MoreVert,
                                contentDescription = "终端菜单",
                                tint = TerminalText,
                            )
                        }
                        DropdownMenu(
                            expanded = showMenu,
                            onDismissRequest = { showMenu = false },
                        ) {
                            TerminalMenuContent(
                                controlled = controlled,
                                uploadingImage = uploadingImage,
                                immersive = immersive,
                                onDismiss = { showMenu = false },
                                onPasteComposer = { pasteIntoComposer() },
                                onPasteTerminal = {
                                    if (controlled) bindings.pasteClipboard() else toast("只读预览，先接管")
                                },
                                onSendImage = { pickImage.launch("image/*") },
                                onFiles = onOpenFiles,
                                onSelectText = { toggleSelectionMode() },
                                onCopyVisible = { copyVisibleScreen() },
                                onShortcuts = { shortcutsOpen = true },
                                onFontIncrease = { changeFontSize(1) },
                                onFontDecrease = { changeFontSize(-1) },
                                onReconnect = { reconnect() },
                                onTakeControl = { socket?.requestControl(true) },
                                onToggleImmersive = { toggleFullscreen() },
                                onInfo = { infoOpen = true },
                            )
                        }
                    }
                }
            }
        },
        bottomBar = {
            if (!immersive) {
                if (composerOpen) {
                    TerminalComposer(
                        draftState = draftState,
                        keys = activePinnedKeys,
                        onKey = { sendKey(it) },
                        enterSends = enterSends,
                        onToggleEnterSends = {
                            enterSends = !enterSends
                            prefs.edit().putBoolean("terminalEnterSends", enterSends).apply()
                        },
                        onSend = { submitDraft() },
                        onCollapse = { closeComposer() },
                        onPaste = { pasteIntoComposer() },
                        onShortcuts = { shortcutsOpen = true },
                        onImage = { pickImage.launch("image/*") },
                        enabled = controlled,
                        focusRequester = composerFocus,
                    )
                } else if (selecting) {
                    TerminalSelectionBar(
                        onExit = { termView?.stopTextSelectionMode() },
                        onCopy = { copySelection() },
                        onPaste = { pasteSelection() },
                        charCount = selectionChars,
                    )
                } else {
                    TerminalDock(
                        keys = activePinnedKeys,
                        onKey = { sendKey(it) },
                        onKeyboard = { openComposer() },
                        onShortcuts = { shortcutsOpen = true },
                        onSelect = { toggleSelectionMode() },
                        onFullscreen = { toggleFullscreen() },
                        keysEnabled = controlled,
                    )
                }
            }
        },
    ) { padding ->
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(TerminalBackground)
                .padding(padding),
        ) {
            key(epoch) {
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .then(
                            if (immersive) {
                                Modifier.statusBarsPadding().navigationBarsPadding()
                            } else {
                                Modifier
                            },
                        )
                        .padding(horizontal = 4.dp, vertical = 2.dp),
                ) {
                    AndroidView(
                        modifier = Modifier.fillMaxSize(),
                        factory = { ctx ->
                            TerminalView(ctx, null).apply {
                                setTerminalViewClient(bindings)
                                setTextSelectionActionModeEnabled(false)
                                setTextSize(fontSize)
                                setTypeface(terminalTypeface(ctx))
                                isFocusable = true
                                isFocusableInTouchMode = true
                                requestFocus()
                                termView = this
                                bindings.view = this
                                // 14sp on a 1080px phone leaves ~43 columns; a
                                // full-screen TUI then wraps its own chrome.
                                // Fit the grid once so Codex / Claude Code get a
                                // desktop-like width, then honour user zoom.
                                addOnLayoutChangeListener(object : View.OnLayoutChangeListener {
                                    override fun onLayoutChange(
                                        view: View,
                                        left: Int,
                                        top: Int,
                                        right: Int,
                                        bottom: Int,
                                        oldLeft: Int,
                                        oldTop: Int,
                                        oldRight: Int,
                                        oldBottom: Int,
                                    ) {
                                        var size = getTerminalSize() ?: return
                                        // 56 columns keeps Codex / Claude Code from wrapping
                                        // their own layout while the glyphs stay readable.
                                        val fitColumns = 56
                                        if (prefs.getInt("fontFitColumns", 0) != fitColumns) {
                                            // Columns scale inversely with the font size, so
                                            // this also grows a size a previous fit left small.
                                            val fitted = (size[0].toFloat() * fontSize / fitColumns)
                                                .toInt()
                                                .coerceIn(8, 20)
                                            if (fitted != fontSize) {
                                                fontSize = fitted
                                                fontAccum = fitted.toFloat()
                                                setTextSize(fitted)
                                                prefs.edit().putInt("fontSize", fitted).apply()
                                                size = getTerminalSize() ?: return
                                            }
                                            prefs.edit().putInt("fontFitColumns", fitColumns).apply()
                                        }
                                        view.removeOnLayoutChangeListener(this)
                                        connectTerminal(size[0], size[1])
                                    }
                                })
                            }
                        },
                    )
                }
            }

            if (!following) {
                Surface(
                    onClick = {
                        termView?.let { view ->
                            view.setTopRow(0)
                            view.invalidate()
                            following = true
                        }
                    },
                    shape = RoundedCornerShape(50),
                    color = BarBackground.copy(alpha = 0.94f),
                    border = BorderStroke(1.dp, HairLine),
                    modifier = Modifier
                        .align(Alignment.BottomEnd)
                        .padding(end = 12.dp, bottom = 12.dp),
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 11.dp, vertical = 7.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            Icons.Rounded.ArrowDownward,
                            contentDescription = null,
                            tint = AccentSoft,
                            modifier = Modifier.size(15.dp),
                        )
                        Text(
                            text = "回到底部",
                            color = AccentSoft,
                            fontSize = 12.sp,
                            modifier = Modifier.padding(start = 5.dp),
                        )
                    }
                }
            }

            if (immersive) {
                Row(
                    modifier = Modifier
                        .align(Alignment.TopEnd)
                        .statusBarsPadding()
                        .padding(8.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    FloatIconButton(Icons.Rounded.Keyboard, "打开输入") { openComposer() }
                    Box {
                        FloatIconButton(Icons.Rounded.MoreVert, "终端菜单") { showMenu = true }
                        DropdownMenu(
                            expanded = showMenu,
                            onDismissRequest = { showMenu = false },
                        ) {
                            TerminalMenuContent(
                                controlled = controlled,
                                uploadingImage = uploadingImage,
                                immersive = immersive,
                                onDismiss = { showMenu = false },
                                onPasteComposer = { pasteIntoComposer() },
                                onPasteTerminal = {
                                    if (controlled) bindings.pasteClipboard() else toast("只读预览，先接管")
                                },
                                onSendImage = { pickImage.launch("image/*") },
                                onFiles = onOpenFiles,
                                onSelectText = { toggleSelectionMode() },
                                onCopyVisible = { copyVisibleScreen() },
                                onShortcuts = { shortcutsOpen = true },
                                onFontIncrease = { changeFontSize(1) },
                                onFontDecrease = { changeFontSize(-1) },
                                onReconnect = { reconnect() },
                                onTakeControl = { socket?.requestControl(true) },
                                onToggleImmersive = { toggleFullscreen() },
                                onInfo = { infoOpen = true },
                            )
                        }
                    }
                }
            }

            failure?.let { message ->
                Surface(
                    color = RaisedBackground,
                    shape = RoundedCornerShape(14.dp),
                    border = BorderStroke(1.dp, HairLine),
                    modifier = Modifier
                        .align(Alignment.Center)
                        .padding(24.dp),
                ) {
                    Column(
                        modifier = Modifier.padding(horizontal = 18.dp, vertical = 16.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Text(
                            text = message,
                            color = DangerText,
                            fontSize = 13.sp,
                            textAlign = TextAlign.Center,
                        )
                        Row(Modifier.padding(top = 6.dp)) {
                            TextButton(onClick = { reconnect() }) { Text("重新连接") }
                            TextButton(onClick = onBack) { Text("返回") }
                        }
                    }
                }
            }
        }
    }

    if (shortcutsOpen) {
        ShortcutSheet(
            pinned = pinnedKeys.toSet(),
            onToggle = { label ->
                val next = if (label in pinnedKeys) {
                    pinnedKeys - label
                } else {
                    pinnedKeys + label
                }
                val ordered = terminalKeys.map { it.label }.filter { it in next }
                pinnedKeys = ordered
                prefs.edit().putString("terminalShortcuts", ordered.joinToString(",")).apply()
            },
            onDismiss = { shortcutsOpen = false },
        )
    }

    confirmSend?.let { text ->
        AlertDialog(
            onDismissRequest = { confirmSend = null },
            title = { Text("确认发送多行内容") },
            text = {
                Text(
                    "远端没有启用粘贴保护，换行会被当成回车逐行执行。请确认内容：\n\n" +
                        text.take(800) + if (text.length > 800) "\n…（预览已截断）" else "",
                    fontSize = 13.sp,
                )
            },
            confirmButton = {
                TextButton(onClick = { performSend(text) }) { Text("发送") }
            },
            dismissButton = {
                TextButton(onClick = { confirmSend = null }) { Text("取消") }
            },
        )
    }

    if (infoOpen) {
        AlertDialog(
            onDismissRequest = { infoOpen = false },
            title = { Text("会话信息") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    InfoLine("名称", session.name.ifBlank { "终端" })
                    InfoLine("会话", session.id)
                    InfoLine("模式", session.sessionMode.ifBlank { "tmux" })
                    InfoLine("用户", session.remoteUser.ifBlank { "-" })
                    InfoLine("状态", status)
                }
            },
            confirmButton = {
                TextButton(onClick = { infoOpen = false }) { Text("关闭") }
            },
        )
    }
}

@Composable
private fun TerminalTopBar(
    title: String,
    status: String,
    statusColor: Color,
    controlled: Boolean,
    onBack: () -> Unit,
    onTakeControl: () -> Unit,
    menu: @Composable () -> Unit,
) {
    Surface(color = BarBackground) {
        Column {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .height(54.dp)
                    .padding(start = 2.dp, end = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(onClick = onBack, modifier = Modifier.size(46.dp)) {
                    Icon(
                        Icons.AutoMirrored.Filled.ArrowBack,
                        contentDescription = "返回",
                        tint = TerminalText,
                        modifier = Modifier.size(21.dp),
                    )
                }
                Column(
                    modifier = Modifier
                        .weight(1f)
                        .padding(start = 2.dp, end = 4.dp),
                    verticalArrangement = Arrangement.Center,
                ) {
                    Text(
                        text = title,
                        color = TerminalText,
                        style = MaterialTheme.typography.titleSmall.copy(
                            fontSize = 15.sp,
                            lineHeight = 18.sp,
                            fontWeight = FontWeight.Medium,
                        ),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.padding(top = 1.dp),
                    ) {
                        Surface(color = statusColor, shape = CircleShape, modifier = Modifier.size(5.dp)) {}
                        Text(
                            text = status,
                            color = statusColor,
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontSize = 11.sp,
                                lineHeight = 14.sp,
                                fontFamily = FontFamily.Monospace,
                            ),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.padding(start = 5.dp),
                        )
                    }
                }
                if (!controlled) {
                    TextButton(
                        onClick = onTakeControl,
                        contentPadding = PaddingValues(horizontal = 10.dp),
                    ) {
                        Text("接管", color = AccentSoft, fontSize = 12.sp)
                    }
                }
                menu()
            }
            HorizontalDivider(color = HairLine, thickness = 1.dp)
        }
    }
}

@Composable
private fun TerminalDock(
    keys: List<TerminalKey>,
    onKey: (TerminalKey) -> Unit,
    onKeyboard: () -> Unit,
    onShortcuts: () -> Unit,
    onSelect: () -> Unit,
    onFullscreen: () -> Unit,
    keysEnabled: Boolean,
) {
    Surface(color = BarBackground) {
        Column(Modifier.navigationBarsPadding()) {
            HorizontalDivider(color = HairLine, thickness = 1.dp)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(56.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                DockIcon(
                    icon = Icons.Rounded.Keyboard,
                    description = "输入",
                    onClick = onKeyboard,
                    tint = AccentSoft,
                )
                Box(Modifier.weight(1f).fillMaxHeight()) {
                    Row(
                        modifier = Modifier
                            .fillMaxSize()
                            .horizontalScroll(rememberScrollState())
                            .padding(horizontal = 4.dp),
                        horizontalArrangement = Arrangement.spacedBy(2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        keys.forEach { key ->
                            KeyButton(key.label, enabled = keysEnabled) { onKey(key) }
                        }
                    }
                    // Soft edge so a partially visible key reads as scrollable
                    // instead of chopped by the next icon.
                    Box(
                        modifier = Modifier
                            .align(Alignment.CenterEnd)
                            .fillMaxHeight()
                            .width(22.dp)
                            .background(
                                Brush.horizontalGradient(
                                    0f to Color.Transparent,
                                    1f to BarBackground,
                                ),
                            ),
                    )
                }
                DockIcon(Icons.Rounded.SelectAll, "选择文本", onSelect)
                DockIcon(Icons.Rounded.KeyboardCommandKey, "快捷键", onShortcuts)
                DockIcon(Icons.Rounded.Fullscreen, "全屏", onFullscreen)
            }
        }
    }
}

@Composable
private fun TerminalSelectionBar(
    onExit: () -> Unit,
    onCopy: () -> Unit,
    onPaste: () -> Unit,
    charCount: Int,
) {
    Surface(color = BarBackground) {
        Column(Modifier.navigationBarsPadding()) {
            HorizontalDivider(color = HairLine, thickness = 1.dp)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(56.dp)
                    .padding(horizontal = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                DockIcon(Icons.Rounded.Close, "退出选择", onExit)
                Text(
                    text = if (charCount > 0) "已选择 " + charCount + " 个字符" else "长按或拖动选择文本",
                    color = MutedText,
                    fontSize = 12.sp,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f).padding(horizontal = 6.dp),
                )
                TextButton(onClick = onCopy, enabled = charCount > 0) {
                    Text(
                        text = "复制",
                        color = if (charCount > 0) AccentSoft else MutedText.copy(alpha = 0.5f),
                        fontSize = 13.sp,
                    )
                }
                TextButton(onClick = onPaste) {
                    Text("粘贴", color = AccentSoft, fontSize = 13.sp)
                }
            }
        }
    }
}

@Composable
private fun DockIcon(
    icon: ImageVector,
    description: String,
    onClick: () -> Unit,
    tint: Color = MutedText,
) {
    IconButton(onClick = onClick, modifier = Modifier.size(44.dp)) {
        Icon(
            icon,
            contentDescription = description,
            tint = tint,
            modifier = Modifier.size(20.dp),
        )
    }
}

@Composable
private fun KeyButton(
    label: String,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    val shape = RoundedCornerShape(9.dp)
    Box(
        modifier = Modifier
            .height(36.dp)
            .clip(shape)
            .background(if (enabled) RaisedBackground else RaisedBackground.copy(alpha = 0.45f))
            .border(1.dp, HairLine.copy(alpha = if (enabled) 1f else 0.5f), shape)
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = if (enabled) AccentSoft else MutedText.copy(alpha = 0.45f),
            fontSize = 12.sp,
            fontFamily = FontFamily.Monospace,
            maxLines = 1,
        )
    }
}

@Composable
private fun FloatIconButton(icon: ImageVector, description: String, onClick: () -> Unit) {
    Surface(
        onClick = onClick,
        shape = CircleShape,
        color = BarBackground.copy(alpha = 0.9f),
        border = BorderStroke(1.dp, HairLine),
        modifier = Modifier.size(38.dp),
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                icon,
                contentDescription = description,
                tint = TerminalText,
                modifier = Modifier.size(19.dp),
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun TerminalComposer(
    draftState: MutableState<String>,
    keys: List<TerminalKey>,
    onKey: (TerminalKey) -> Unit,
    enterSends: Boolean,
    onToggleEnterSends: () -> Unit,
    onSend: () -> Unit,
    onCollapse: () -> Unit,
    onPaste: () -> Unit,
    onShortcuts: () -> Unit,
    onImage: () -> Unit,
    enabled: Boolean,
    focusRequester: FocusRequester,
) {
    val draft = draftState.value
    var optionsOpen by remember { mutableStateOf(false) }

    Surface(color = BarBackground) {
        Column(Modifier.navigationBarsPadding()) {
            HorizontalDivider(color = HairLine, thickness = 1.dp)
            if (keys.isNotEmpty()) {
                Box(Modifier.fillMaxWidth().height(52.dp)) {
                    Row(
                        modifier = Modifier
                            .fillMaxSize()
                            .horizontalScroll(rememberScrollState())
                            .padding(horizontal = 10.dp),
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        keys.forEach { key ->
                            KeyButton(key.label, enabled = enabled) { onKey(key) }
                        }
                    }
                    Box(
                        modifier = Modifier
                            .align(Alignment.CenterEnd)
                            .fillMaxHeight()
                            .width(24.dp)
                            .background(
                                Brush.horizontalGradient(
                                    0f to Color.Transparent,
                                    1f to BarBackground,
                                ),
                            ),
                    )
                }
            }
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 2.dp, end = 8.dp, bottom = 8.dp),
                verticalAlignment = Alignment.Bottom,
            ) {
                IconButton(onClick = onCollapse, modifier = Modifier.size(40.dp)) {
                    Icon(
                        Icons.Rounded.KeyboardHide,
                        contentDescription = "收起输入",
                        tint = MutedText,
                        modifier = Modifier.size(20.dp),
                    )
                }
                OutlinedTextField(
                    value = draft,
                    onValueChange = { draftState.value = it },
                    modifier = Modifier
                        .weight(1f)
                        .padding(horizontal = 4.dp)
                        .focusRequester(focusRequester),
                    enabled = true,
                    placeholder = {
                        Text(
                            text = if (enabled) "输入内容…" else "只读 · 接管后可发送",
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    },
                    maxLines = 4,
                    textStyle = TextStyle(
                        fontSize = 14.sp,
                        lineHeight = 20.sp,
                        fontFamily = FontFamily.Monospace,
                    ),
                    shape = RoundedCornerShape(14.dp),
                    singleLine = false,
                    keyboardOptions = KeyboardOptions(
                        imeAction = if (enterSends) ImeAction.Send else ImeAction.Default,
                    ),
                    keyboardActions = KeyboardActions(onSend = { onSend() }),
                    trailingIcon = {
                        Box {
                            IconButton(
                                onClick = { optionsOpen = true },
                                modifier = Modifier.size(34.dp),
                            ) {
                                Icon(
                                    Icons.Rounded.Add,
                                    contentDescription = "输入选项",
                                    tint = MutedText,
                                    modifier = Modifier.size(19.dp),
                                )
                            }
                            DropdownMenu(
                                expanded = optionsOpen,
                                onDismissRequest = { optionsOpen = false },
                            ) {
                                DropdownMenuItem(
                                    text = { Text("粘贴剪贴板") },
                                    leadingIcon = { Icon(Icons.Rounded.ContentPaste, contentDescription = null) },
                                    onClick = {
                                        optionsOpen = false
                                        onPaste()
                                    },
                                )
                                DropdownMenuItem(
                                    text = {
                                        Text(if (enterSends) "回车发送 · 点击改为换行" else "回车换行 · 点击改为发送")
                                    },
                                    leadingIcon = { Icon(Icons.Rounded.Keyboard, contentDescription = null) },
                                    onClick = {
                                        optionsOpen = false
                                        onToggleEnterSends()
                                    },
                                )
                                DropdownMenuItem(
                                    text = { Text("快捷键设置") },
                                    leadingIcon = { Icon(Icons.Rounded.Terminal, contentDescription = null) },
                                    onClick = {
                                        optionsOpen = false
                                        onShortcuts()
                                    },
                                )
                                DropdownMenuItem(
                                    text = { Text("发送图片") },
                                    leadingIcon = { Icon(Icons.Rounded.Image, contentDescription = null) },
                                    onClick = {
                                        optionsOpen = false
                                        onImage()
                                    },
                                )
                            }
                        }
                    },
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedBorderColor = AccentBlue.copy(alpha = 0.75f),
                        unfocusedBorderColor = HairLine,
                        focusedContainerColor = Color(0xFF141821),
                        unfocusedContainerColor = Color(0xFF141821),
                        disabledContainerColor = Color(0xFF141821),
                        cursorColor = AccentBlue,
                        focusedTextColor = TerminalText,
                        unfocusedTextColor = TerminalText,
                        focusedPlaceholderColor = MutedText,
                        unfocusedPlaceholderColor = MutedText,
                    ),
                )
                FilledIconButton(
                    onClick = onSend,
                    enabled = enabled && draft.isNotBlank(),
                    modifier = Modifier
                        .padding(start = 4.dp)
                        .size(46.dp),
                    shape = RoundedCornerShape(12.dp),
                    colors = IconButtonDefaults.filledIconButtonColors(
                        containerColor = AccentBlue,
                        contentColor = Color(0xFF0B1220),
                        disabledContainerColor = Color(0xFF1D2433),
                        disabledContentColor = MutedText,
                    ),
                ) {
                    Icon(
                        Icons.Rounded.ArrowUpward,
                        contentDescription = "发送",
                        modifier = Modifier.size(20.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun TerminalMenuContent(
    controlled: Boolean,
    uploadingImage: Boolean,
    immersive: Boolean,
    onDismiss: () -> Unit,
    onPasteComposer: () -> Unit,
    onPasteTerminal: () -> Unit,
    onSendImage: () -> Unit,
    onFiles: () -> Unit,
    onSelectText: () -> Unit,
    onCopyVisible: () -> Unit,
    onShortcuts: () -> Unit,
    onFontIncrease: () -> Unit,
    onFontDecrease: () -> Unit,
    onReconnect: () -> Unit,
    onTakeControl: () -> Unit,
    onToggleImmersive: () -> Unit,
    onInfo: () -> Unit,
) {
    DropdownMenuItem(
        text = { Text("粘贴到输入框") },
        leadingIcon = { Icon(Icons.Rounded.ContentPaste, contentDescription = null) },
        onClick = {
            onDismiss()
            onPasteComposer()
        },
    )
    DropdownMenuItem(
        text = { Text("直接粘贴到终端") },
        leadingIcon = { Icon(Icons.Rounded.Terminal, contentDescription = null) },
        onClick = {
            onDismiss()
            onPasteTerminal()
        },
    )
    DropdownMenuItem(
        text = { Text(if (uploadingImage) "发送图片…" else "发送图片") },
        leadingIcon = { Icon(Icons.Rounded.Image, contentDescription = null) },
        enabled = !uploadingImage,
        onClick = {
            onDismiss()
            onSendImage()
        },
    )
    DropdownMenuItem(
        text = { Text("文件管理") },
        leadingIcon = { Icon(Icons.Rounded.Folder, contentDescription = null) },
        onClick = {
            onDismiss()
            onFiles()
        },
    )
    HorizontalDivider()
    DropdownMenuItem(
        text = { Text("选择文本") },
        leadingIcon = { Icon(Icons.Rounded.SelectAll, contentDescription = null) },
        onClick = {
            onDismiss()
            onSelectText()
        },
    )
    DropdownMenuItem(
        text = { Text("复制当前屏幕") },
        leadingIcon = { Icon(Icons.Rounded.ContentCopy, contentDescription = null) },
        onClick = {
            onDismiss()
            onCopyVisible()
        },
    )
    DropdownMenuItem(
        text = { Text("快捷键设置") },
        leadingIcon = { Icon(Icons.Rounded.Keyboard, contentDescription = null) },
        onClick = {
            onDismiss()
            onShortcuts()
        },
    )
    HorizontalDivider()
    DropdownMenuItem(
        text = { Text("字号 +") },
        leadingIcon = { Icon(Icons.Rounded.TextIncrease, contentDescription = null) },
        onClick = {
            onDismiss()
            onFontIncrease()
        },
    )
    DropdownMenuItem(
        text = { Text("字号 -") },
        leadingIcon = { Icon(Icons.Rounded.TextDecrease, contentDescription = null) },
        onClick = {
            onDismiss()
            onFontDecrease()
        },
    )
    DropdownMenuItem(
        text = { Text("重新连接") },
        leadingIcon = { Icon(Icons.Rounded.Refresh, contentDescription = null) },
        onClick = {
            onDismiss()
            onReconnect()
        },
    )
    if (!controlled) {
        DropdownMenuItem(
            text = { Text("接管输入") },
            leadingIcon = { Icon(Icons.Rounded.PanTool, contentDescription = null) },
            onClick = {
                onDismiss()
                onTakeControl()
            },
        )
    }
    DropdownMenuItem(
        text = { Text(if (immersive) "退出全屏" else "全屏终端") },
        leadingIcon = {
            Icon(
                if (immersive) Icons.Rounded.FullscreenExit else Icons.Rounded.Fullscreen,
                contentDescription = null,
            )
        },
        onClick = {
            onDismiss()
            onToggleImmersive()
        },
    )
    DropdownMenuItem(
        text = { Text("会话信息") },
        leadingIcon = { Icon(Icons.Rounded.Info, contentDescription = null) },
        onClick = {
            onDismiss()
            onInfo()
        },
    )
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
private fun ShortcutSheet(
    pinned: Set<String>,
    onToggle: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = RaisedBackground,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 20.dp, end = 20.dp, bottom = 28.dp),
        ) {
            Text("终端快捷键", style = MaterialTheme.typography.titleMedium, color = TerminalText)
            Text(
                text = "选中的键会固定在输入条上方，随时发送给远端",
                fontSize = 12.sp,
                color = MutedText,
                modifier = Modifier.padding(top = 4.dp),
            )
            FlowRow(
                modifier = Modifier.padding(top = 14.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                terminalKeys.forEach { key ->
                    FilterChip(
                        selected = key.label in pinned,
                        onClick = { onToggle(key.label) },
                        label = { Text(key.label) },
                    )
                }
            }
            TextButton(
                onClick = onDismiss,
                modifier = Modifier
                    .align(Alignment.End)
                    .padding(top = 8.dp),
            ) {
                Text("完成")
            }
        }
    }
}

@Composable
private fun InfoLine(label: String, value: String) {
    Row(Modifier.fillMaxWidth()) {
        Text(
            text = label,
            fontSize = 12.sp,
            color = MutedText,
            modifier = Modifier.width(52.dp),
        )
        Text(
            text = value,
            fontSize = 12.sp,
            color = TerminalText,
            modifier = Modifier.weight(1f),
        )
    }
}

// Cache the fallback typeface process-wide so entering a terminal never blocks
// the main thread re-parsing two TTF assets from disk.
@Volatile
private var cachedTerminalTypeface: Typeface? = null
private val terminalTypefaceLock = Any()

// DejaVu covers box drawing and most terminal symbols; the Symbols 2 fallback
// provides braille spinners and the black triangles Claude Code uses for its
// status line. CJK and emoji still come from the system fallback chain.
private fun terminalTypeface(context: Context): Typeface {
    cachedTerminalTypeface?.let { return it }
    return synchronized(terminalTypefaceLock) {
        cachedTerminalTypeface?.let { return it }
        val assets = context.applicationContext.assets
        val mono = runCatching {
            Typeface.createFromAsset(assets, "fonts/DejaVuSansMono.ttf")
        }.getOrDefault(Typeface.MONOSPACE)
        val built = if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            mono
        } else {
            runCatching {
                val base = TypefaceFamily.Builder(
                    TypefaceFont.Builder(assets, "fonts/DejaVuSansMono.ttf").build(),
                ).build()
                val symbols = TypefaceFamily.Builder(
                    TypefaceFont.Builder(assets, "fonts/NotoSansSymbols2-Regular.ttf").build(),
                ).build()
                Typeface.CustomFallbackBuilder(base).addCustomFallback(symbols).build()
            }.getOrDefault(mono)
        }
        cachedTerminalTypeface = built
        built
    }
}
