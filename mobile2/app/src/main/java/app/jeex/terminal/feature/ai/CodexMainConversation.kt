package app.jeex.terminal.feature.ai

import android.content.Context
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.withTimeout
import java.security.MessageDigest

// Remote cwd and agent type are deliberately absent: two terminals in the
// same project may use different threads. Include the Jeex account and server.
internal fun codexConnectionKey(server: String, account: String, sessionId: String): String =
    "codexThread|" + MessageDigest.getInstance("SHA-256")
        .digest(listOf(server, account, sessionId).joinToString("\u0000").toByteArray(Charsets.UTF_8))
        .joinToString("") { "%02x".format(it) }

internal fun codexServiceError(server: String, status: Int, fallback: String): String =
    if (status == 404 || status == 405) "当前服务端 $server 尚未支持 Codex 结构化会话，请更新这台服务端后重试。仅更新安卓客户端无法启用。"
    else fallback

private val codexThreadIdPattern = Regex("(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
internal fun initialCodexThreadId(explicit: String, saved: String?): String? =
    listOfNotNull(explicit, saved).firstOrNull { codexThreadIdPattern.matches(it) }

/** Main Codex route. There is no terminal-screen identity probe on this path. */
@Composable
internal fun CodexMainConversation(
    api: JeexApi,
    session: SessionRecord,
    active: Boolean,
    sessionVerified: Boolean,
    explicitThreadId: String,
    onOpenTerminal: (() -> Unit)?,
) {
    val context = LocalContext.current
    val prefs = remember(context) { context.getSharedPreferences("jeex_terminal", Context.MODE_PRIVATE) }
    val connectionKey = remember(api.auth.serverUrl, api.auth.lastUsername, session.id) {
        codexConnectionKey(api.auth.serverUrl, api.auth.lastUsername, session.id)
    }
    var selected by rememberSaveable(connectionKey) {
        mutableStateOf(initialCodexThreadId(explicitThreadId, prefs.getString(connectionKey, null)))
    }
    var restoreTick by remember { mutableIntStateOf(0) }
    var ready by remember { mutableStateOf(false) }
    var restoring by remember { mutableStateOf(false) }
    var restoreError by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(connectionKey, explicitThreadId) {
        if (codexThreadIdPattern.matches(explicitThreadId)) selected = explicitThreadId
    }
    LaunchedEffect(api, connectionKey, active, sessionVerified, restoreTick) {
        ready = false
        if (!active || !sessionVerified) return@LaunchedEffect
        restoring = true; restoreError = null
        try {
            withTimeout(18_000) {
                if (session.status != "attached") api.restoreSession(session.id)
            }
            ready = true
        } catch (e: TimeoutCancellationException) { restoreError = "连接终端超时，请重试或打开终端检查连接。" }
        catch (e: CancellationException) { throw e }
        catch (e: Exception) { restoreError = e.message ?: "无法恢复终端连接" }
        finally { restoring = false }
    }
    Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.navigationBars.union(WindowInsets.ime))) {
        when {
            restoreError != null -> {
                Text(restoreError.orEmpty(), color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(16.dp))
                Row(Modifier.padding(horizontal = 8.dp)) {
                    TextButton(onClick = { restoreTick++ }) { Text("重试连接") }
                    if (onOpenTerminal != null) TextButton(onClick = onOpenTerminal) { Text("打开终端") }
                }
            }
            !sessionVerified || restoring -> {
                LinearProgressIndicator(Modifier.fillMaxWidth())
                Text("正在连接终端…", Modifier.padding(16.dp))
            }
            ready && active -> {
                Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp)) {
                    if (selected != null) TextButton(onClick = { selected = null }) { Text("切换 Codex 对话") }
                    else Text("选择此终端对应的 Codex 对话", style = MaterialTheme.typography.titleSmall,
                        modifier = Modifier.weight(1f).padding(start = 8.dp, top = 14.dp))
                    if (selected != null) Spacer(Modifier.weight(1f))
                    TextButton(onClick = { selected = "new" }) { Text("新建对话") }
                }
                val threadId = selected
                if (threadId == null) CodexThreadPicker(api, session.id, onSelect = { selected = it })
                else key(connectionKey, threadId) {
                    CodexTrialConversation(api, session.id, threadId, onThreadReady = { id ->
                        // Persist only an ID acknowledged by app-server. "new"
                        // is a UI action and must never become a stored binding.
                        if (codexThreadIdPattern.matches(id)) prefs.edit().putString(connectionKey, id).apply()
                    })
                }
            }
        }
    }
}
