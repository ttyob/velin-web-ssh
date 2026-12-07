package app.jeex.terminal.feature.terminal

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Typeface
import android.graphics.fonts.FontFamily
import android.graphics.fonts.Font as TypefaceFont
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.view.View
import android.view.inputmethod.InputMethodManager
import android.widget.Toast
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.rounded.ContentPaste
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.Keyboard
import androidx.compose.material.icons.rounded.PanTool
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.TextDecrease
import androidx.compose.material.icons.rounded.TextIncrease
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import com.termux.terminal.RemoteTerminalSession
import com.termux.view.TerminalView
import java.io.ByteArrayOutputStream
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TerminalScreen(
    api: JeexApi,
    session: SessionRecord,
    onBack: () -> Unit,
    onOpenFiles: () -> Unit,
) {
    val context = androidx.compose.ui.platform.LocalContext.current
    val prefs = remember { context.getSharedPreferences("jeex_terminal", android.content.Context.MODE_PRIVATE) }
    val handler = remember { Handler(Looper.getMainLooper()) }
    val keyboard = remember {
        context.getSystemService(android.content.Context.INPUT_METHOD_SERVICE) as InputMethodManager
    }

    var epoch by remember { mutableIntStateOf(0) }
    var fontSize by remember { mutableIntStateOf(prefs.getInt("fontSize", 14)) }
    var fontAccum by remember { mutableFloatStateOf(prefs.getInt("fontSize", 14).toFloat()) }
    var status by remember { mutableStateOf("连接中…") }
    var controlled by remember { mutableStateOf(true) }
    var termView by remember { mutableStateOf<TerminalView?>(null) }
    var socket by remember(epoch) { mutableStateOf<TerminalSocket?>(null) }
    var remote by remember(epoch) { mutableStateOf<RemoteTerminalSession?>(null) }
    var showMenu by remember { mutableStateOf(false) }

    val bindings = remember(epoch) { TerminalBindings(context) }
    val scope = rememberCoroutineScope()
    var uploadingImage by remember { mutableStateOf(false) }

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
                val remote = "/tmp/jeex-image-" + System.currentTimeMillis() + ".png"
                api.sftpUpload(session.hostId, remote, bytes, session.id)
                val term = bindings.session
                    ?: throw IllegalStateException("终端尚未连接")
                term.paste(remote)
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
        var suppressReplay = false
        val transport = TerminalSocket(
            api = api,
            sessionId = session.id,
            deviceId = api.auth.deviceId,
            listener = object : TerminalSocket.Listener {
                override fun onOutput(data: ByteArray) {
                    handler.post { term.append(data, data.size) }
                }

                override fun onReplayStart(cols: Int, rows: Int, alternateScreen: Boolean) {
                    handler.post {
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
            if (Looper.myLooper() == Looper.getMainLooper()) {
                view.onScreenUpdated()
            } else {
                handler.post { view.onScreenUpdated() }
            }
        }
    }

    BackHandler { onBack() }

    Scaffold(
        containerColor = Color(0xFF0E0F14),
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = Color(0xFF12131A),
                    titleContentColor = Color(0xFFE7E9F3),
                    navigationIconContentColor = Color(0xFFE7E9F3),
                    actionIconContentColor = Color(0xFFE7E9F3),
                ),
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回")
                    }
                },
                title = {
                    Text(
                        text = session.name.ifBlank { "终端" },
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        style = MaterialTheme.typography.titleSmall,
                    )
                },
                actions = {
                    Box {
                        IconButton(onClick = { showMenu = true }) {
                            Icon(Icons.Default.MoreVert, contentDescription = "更多")
                        }
                        DropdownMenu(expanded = showMenu, onDismissRequest = { showMenu = false }) {
                            DropdownMenuItem(
                                text = { Text("粘贴文字") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.ContentPaste, contentDescription = null)
                                },
                                onClick = {
                                    showMenu = false
                                    bindings.pasteClipboard()
                                },
                            )
                            DropdownMenuItem(
                                text = { Text(if (uploadingImage) "发送图片…" else "发送图片") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.Image, contentDescription = null)
                                },
                                enabled = !uploadingImage,
                                onClick = {
                                    showMenu = false
                                    pickImage.launch("image/*")
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("文件管理") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.Folder, contentDescription = null)
                                },
                                onClick = { showMenu = false; onOpenFiles() },
                            )
                            DropdownMenuItem(
                                text = { Text("字号 +") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.TextIncrease, contentDescription = null)
                                },
                                onClick = {
                                    showMenu = false
                                    val next = (fontSize + 1).coerceAtMost(30)
                                    fontSize = next
                                    fontAccum = next.toFloat()
                                    termView?.setTextSize(next)
                                    prefs.edit().putInt("fontSize", next).apply()
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("字号 -") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.TextDecrease, contentDescription = null)
                                },
                                onClick = {
                                    showMenu = false
                                    val next = (fontSize - 1).coerceAtLeast(7)
                                    fontSize = next
                                    fontAccum = next.toFloat()
                                    termView?.setTextSize(next)
                                    prefs.edit().putInt("fontSize", next).apply()
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("重新连接") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.Refresh, contentDescription = null)
                                },
                                onClick = { showMenu = false; epoch += 1 },
                            )
                            DropdownMenuItem(
                                text = { Text("接管输入") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.PanTool, contentDescription = null)
                                },
                                onClick = { showMenu = false; socket?.requestControl(true) },
                            )
                            DropdownMenuItem(
                                text = { Text("键盘") },
                                leadingIcon = {
                                    Icon(Icons.Rounded.Keyboard, contentDescription = null)
                                },
                                onClick = {
                                    showMenu = false
                                    termView?.let { keyboard.showSoftInput(it, InputMethodManager.SHOW_IMPLICIT) }
                                },
                            )
                        }
                    }
                },
            )
        },
    ) { padding ->
        // Paint the full window, including the navigation bar inset, before
        // applying the Scaffold padding; otherwise a light band shows below
        // the dark terminal on gesture-navigation devices.
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(Color(0xFF0E0F14))
                .padding(padding),
        ) {
            key(epoch) {
                // Keep the grid off the screen edges; TUIs draw their own
                // frame and look scrambled when clipped. The fit below targets
                // the width left after this inset.
                Box(
                    Modifier
                        .fillMaxSize()
                        .navigationBarsPadding()
                        .padding(horizontal = 6.dp, vertical = 4.dp),
                ) {
                    AndroidView(
                        modifier = Modifier.fillMaxSize(),
                        factory = { ctx ->
                            TerminalView(ctx, null).apply {
                                setTerminalViewClient(bindings)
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
            // Overlays keep the terminal viewport size stable. Inserting rows
            // here would resize the PTY on every status change and desync the
            // replayed TUI from the live one.
            Column(Modifier.fillMaxWidth().align(Alignment.TopCenter)) {
                if (status != "已连接" && status != "已接管输入") {
                    StatusBar(text = status)
                }
                if (!controlled) {
                    Surface(
                        color = Color(0xFF2B3A55),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 12.dp, vertical = 8.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = "当前为只读预览",
                                color = Color(0xFFD6E2FF),
                                style = MaterialTheme.typography.labelMedium,
                            )
                            Text(
                                text = "点击接管",
                                color = Color(0xFF8AB4FF),
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier
                                    .padding(start = 8.dp)
                                    .clickable { socket?.requestControl(true) },
                            )
                        }
                    }
                }
            }
        }
    }

}

// DejaVu covers box drawing and most terminal symbols; the Symbols 2 fallback
// provides braille spinners and the black triangles Claude Code uses for its
// status line. CJK and emoji still come from the system fallback chain.
private fun terminalTypeface(context: Context): Typeface {
    val assets = context.assets
    val mono = runCatching {
        Typeface.createFromAsset(assets, "fonts/DejaVuSansMono.ttf")
    }.getOrDefault(Typeface.MONOSPACE)
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return mono
    return runCatching {
        val base = FontFamily.Builder(
            TypefaceFont.Builder(assets, "fonts/DejaVuSansMono.ttf").build(),
        ).build()
        val symbols = FontFamily.Builder(
            TypefaceFont.Builder(assets, "fonts/NotoSansSymbols2-Regular.ttf").build(),
        ).build()
        Typeface.CustomFallbackBuilder(base).addCustomFallback(symbols).build()
    }.getOrDefault(mono)
}

@Composable
private fun StatusBar(text: String, modifier: Modifier = Modifier) {
    Surface(color = Color(0xFF1D2030), modifier = modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Surface(
                color = Color(0xFF52D08A),
                modifier = Modifier.size(6.dp),
            ) {}
            Text(
                text = text,
                color = Color(0xFFB9C0D4),
                fontSize = 11.sp,
                modifier = Modifier.padding(start = 8.dp),
            )
        }
    }
}
