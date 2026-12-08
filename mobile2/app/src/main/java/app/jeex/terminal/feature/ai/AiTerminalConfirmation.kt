package app.jeex.terminal.feature.ai

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ArrowDownward
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.AiTerminalInteraction
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.time.Instant

internal fun supportsAiTerminalConfirmation(cli: String): Boolean = cli in setOf("agy", "codex", "claude")

internal class AiTerminalConfirmationState(
    private val api: JeexApi,
    private val sessionId: String,
    private val scope: CoroutineScope,
    private val onResolved: () -> Unit,
) {
    var snapshot by mutableStateOf<AiTerminalInteraction?>(null)
        private set
    var visible by mutableStateOf(false)
        private set
    var fresh by mutableStateOf(false)
        private set
    var busy by mutableStateOf(false)
        private set
    var reading by mutableStateOf(false)
        private set
    var error by mutableStateOf<String?>(null)
        private set
    var supported = true
        private set
    private var dismissed = false
    private var revision = 0
    val waiting: Boolean get() = snapshot?.awaitingInput == true

    fun open() {
        visible = true
        supported = true
        scope.launch { refresh() }
    }

    fun dismiss() {
        if (busy) return
        visible = false
        dismissed = true
    }

    fun invalidate() { fresh = false }

    suspend fun refresh() {
        if (reading || busy) return
        reading = true
        val version = revision
        try {
            val next = api.aiInteraction(sessionId)
            if (version != revision) return
            val wasWaiting = waiting
            snapshot = next
            fresh = true
            if (next.awaitingInput && !dismissed) visible = true
            if (!next.awaitingInput) {
                dismissed = false
                if (wasWaiting) visible = false
            }
            error = null
        } catch (failure: Exception) {
            if (failure is CancellationException) throw failure
            if (version != revision) return
            fresh = false
            if (failure is ApiException && failure.code == "ai_cli_not_running") {
                snapshot = null
                visible = false
            }
            supported = !(failure is ApiException && failure.status == 404)
            error = if (!supported) "服务端尚未支持终端确认，请更新服务端" else failure.message ?: "无法读取终端确认画面"
        } finally {
            reading = false
        }
    }

    fun reply(displayed: AiTerminalInteraction, action: String) {
        if (!fresh || busy || displayed.fingerprint != snapshot?.fingerprint || action !in displayed.actions) return
        val notExpired = runCatching { Instant.parse(displayed.expiresAt).isAfter(Instant.now()) }.getOrDefault(false)
        if (!notExpired) {
            fresh = false
            scope.launch { refresh() }
            return
        }
        busy = true
        fresh = false
        revision++
        scope.launch {
            try {
                api.aiInteractionReply(sessionId, displayed, action)
                error = null
                onResolved()
            } catch (failure: Exception) {
                if (failure is CancellationException) throw failure
                error = failure.message ?: "操作结果未确认，请检查终端"
            } finally {
                // Never retry a key, even when the server response was lost.
                busy = false
                refresh()
            }
        }
    }
}

@Composable
internal fun rememberAiTerminalConfirmation(
    api: JeexApi,
    sessionId: String,
    cli: String,
    active: Boolean,
    onResolved: () -> Unit,
): AiTerminalConfirmationState {
    val scope = rememberCoroutineScope()
    val resolved = rememberUpdatedState(onResolved)
    val state = remember(api, sessionId) { AiTerminalConfirmationState(api, sessionId, scope) { resolved.value() } }
    LaunchedEffect(state, active, cli) {
        state.invalidate()
        if (!active || !supportsAiTerminalConfirmation(cli)) return@LaunchedEffect
        while (state.supported) {
            state.refresh()
            delay(2000)
        }
    }
    return state
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AiTerminalConfirmationDialog(state: AiTerminalConfirmationState, onOpenTerminal: (() -> Unit)?) {
    if (!state.visible) return
    val displayed = state.snapshot
    AlertDialog(
        onDismissRequest = { state.dismiss() },
        title = { Text(if (state.waiting) "终端需要确认" else "终端确认") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (state.reading || state.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                Text(
                    displayed?.text.orEmpty().ifBlank { if (state.reading) "正在读取终端…" else "暂无终端画面" },
                    fontFamily = FontFamily.Monospace,
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.fillMaxWidth().heightIn(max = 320.dp).verticalScroll(rememberScrollState()),
                )
                state.error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                    listOf(
                        Triple("up", Icons.Rounded.ArrowUpward, "上一项"),
                        Triple("down", Icons.Rounded.ArrowDownward, "下一项"),
                        Triple("enter", Icons.Rounded.Check, "确认当前选项"),
                        Triple("escape", Icons.Rounded.Close, "发送 Esc 取消"),
                    ).forEach { (action, icon, label) ->
                        TooltipBox(
                            positionProvider = TooltipDefaults.rememberPlainTooltipPositionProvider(),
                            tooltip = { PlainTooltip { Text(label) } },
                            state = rememberTooltipState(),
                        ) {
                            IconButton(
                                enabled = displayed != null && state.fresh && !state.busy && action in displayed.actions,
                                onClick = { displayed?.let { state.reply(it, action) } },
                            ) { Icon(icon, contentDescription = label) }
                        }
                    }
                }
            }
        },
        confirmButton = {
            TextButton(enabled = !state.busy && !state.reading, onClick = { state.open() }) {
                Icon(Icons.Rounded.Refresh, contentDescription = null, modifier = Modifier.size(18.dp))
                Text("刷新")
            }
        },
        dismissButton = {
            Row {
                onOpenTerminal?.let { open -> TextButton(enabled = !state.busy, onClick = { state.dismiss(); open() }) {
                    Icon(Icons.Rounded.Terminal, contentDescription = null, modifier = Modifier.size(18.dp))
                    Text("终端")
                } }
                TextButton(enabled = !state.busy, onClick = { state.dismiss() }) { Text("收起") }
            }
        },
    )
}
