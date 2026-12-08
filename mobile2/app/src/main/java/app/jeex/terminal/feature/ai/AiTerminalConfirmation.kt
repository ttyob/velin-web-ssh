package app.jeex.terminal.feature.ai

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ArrowDownward
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.model.AiTerminalInteraction
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.time.Instant

internal fun supportsAiTerminalConfirmation(cli: String): Boolean = cli in setOf("agy", "codex", "claude")

internal enum class ConfirmationOptionKind { Allow, AllowAlways, Deny, Neutral }

internal data class ParsedConfirmationOption(
    val action: String,
    val label: String,
    val rawLabel: String,
    val kind: ConfirmationOptionKind,
    val selected: Boolean,
)

internal data class ParsedTerminalConfirmation(
    val title: String,
    val question: String,
    val detail: String,
    val options: List<ParsedConfirmationOption>,
)

private val BORDER_CHARS = charArrayOf('│', '┃', '╭', '╮', '╰', '╯', '─', '━', '═', '┌', '┐', '└', '┘', '├', '┤', '┬', '┴', '┼')
private val PURE_BORDER_REGEX = Regex("""^[\s│┃╭╮╰╯─━═┌┐└┘├┤┬┴┼]+$""")
private val OPTION_LINE_REGEX = Regex("""^\s*([>›❯•*]\s*)?([1-9])[.)]\s+(.+)$""")
private val SHORTCUT_SUFFIX_REGEX = Regex("""\s*\((?:y|n|p|a|esc|enter)\)\s*$""", RegexOption.IGNORE_CASE)

internal fun parseTerminalConfirmation(rawText: String): ParsedTerminalConfirmation? {
    if (rawText.isBlank()) return null

    // Clean box borders while preserving empty lines as block separators
    val rawLines = rawText.replace("\r\n", "\n").replace('\r', '\n').split('\n')
    val cleaned = rawLines.map { line ->
        if (PURE_BORDER_REGEX.matches(line)) ""
        else line.trim(*BORDER_CHARS).trimEnd()
    }

    // Find the last contiguous numbered option block (1., 2., 3. ...)
    val optionIndices = mutableListOf<Int>()
    val options = mutableListOf<ParsedConfirmationOption>()
    var idx = cleaned.lastIndex
    while (idx >= 0) {
        val line = cleaned[idx].trim()
        if (line.isEmpty() || isControlHintLine(line)) {
            if (options.isNotEmpty()) break
            idx--
            continue
        }
        val match = OPTION_LINE_REGEX.matchEntire(line)
        if (match != null) {
            val selected = !match.groupValues[1].isNullOrBlank()
            val num = match.groupValues[2]
            val rawLabel = match.groupValues[3].trim()
            val (kind, friendly) = classifyOption(rawLabel)
            options.add(0, ParsedConfirmationOption(num, friendly, rawLabel, kind, selected))
            optionIndices.add(0, idx)
            idx--
            continue
        }
        if (options.isNotEmpty()) break
        idx--
    }

    if (options.size < 2 || options.first().action != "1") return null
    val firstOptionIdx = optionIndices.first()

    // Search backwards before firstOptionIdx for the question heading & detail lines
    var questionIdx = -1
    for (i in (firstOptionIdx - 1) downTo maxOf(0, firstOptionIdx - 25)) {
        val t = cleaned[i].trim()
        if (t.isNotEmpty() && isQuestionHeading(t)) {
            questionIdx = i
            break
        }
    }

    val question = if (questionIdx >= 0) cleaned[questionIdx].trim() else ""

    // Extract detail block (command / file / path)
    val detailLines = if (questionIdx >= 0 && firstOptionIdx - questionIdx > 1) {
        // Format like Codex: Question -> Command -> Options
        cleaned.subList(questionIdx + 1, firstOptionIdx)
            .map { it.trim() }
            .filter { it.isNotEmpty() && !isControlHintLine(it) }
    } else {
        // Format like Claude Code: Tool header -> Command -> Question -> Options
        val endIdx = if (questionIdx >= 0) questionIdx else firstOptionIdx
        val startIdx = maxOf(0, endIdx - 14)
        val collected = mutableListOf<String>()
        for (i in (endIdx - 1) downTo startIdx) {
            val rawLine = rawLines[i]
            val t = cleaned[i].trim()
            if (t.isEmpty()) {
                if (collected.isNotEmpty() && (rawLine.contains('╭') || rawLine.contains('┌') || rawLine.contains('─'))) {
                    break
                }
                if (collected.size >= 6) break
                continue
            }
            if (isControlHintLine(t)) continue
            collected.add(0, t)
            if (isToolHeader(t)) break
        }
        collected
    }

    // Remove redundant tool header from detail if we can use it for title
    val headerHint = detailLines.firstOrNull { isToolHeader(it) }.orEmpty()
    val filteredDetail = detailLines
        .filterNot { it == headerHint && detailLines.size > 1 }
        .take(10)
        .joinToString("\n")
        .trim()

    val title = inferChineseTitle(question, headerHint, filteredDetail)
    return ParsedTerminalConfirmation(
        title = title,
        question = question,
        detail = filteredDetail,
        options = options,
    )
}

private fun isControlHintLine(line: String): Boolean {
    val lower = line.lowercase()
    return lower.contains("esc to cancel") ||
        lower.contains("press enter to confirm") ||
        lower.contains("enter to confirm") ||
        lower.contains("enter to select") ||
        (lower.contains("navigate") && (lower.contains("↑") || lower.contains("↓"))) ||
        lower.startsWith("tab to add")
}

private fun isToolHeader(line: String): Boolean {
    val lower = line.lowercase()
    return lower in setOf(
        "bash command", "run command", "shell command",
        "edit file", "write file", "create file", "read file",
        "permission required", "tool call",
    ) || lower.startsWith("bash(") || lower.startsWith("edit(") || lower.startsWith("write(")
}

private fun isQuestionHeading(line: String): Boolean {
    val lower = line.lowercase()
    return lower.startsWith("do you want to ") ||
        lower.startsWith("would you like to ") ||
        lower.startsWith("do you trust ") ||
        lower.startsWith("allow ") ||
        lower == "run this command?" ||
        lower == "apply this change?" ||
        lower == "permission required" ||
        lower.startsWith("quick safety check") ||
        lower.startsWith("is this a project you created")
}

private fun inferChineseTitle(question: String, headerHint: String, detail: String): String {
    val combined = "$question $headerHint".lowercase()
    return when {
        combined.contains("command") || combined.contains("bash") || combined.contains("shell") ||
            detail.trimStart().startsWith("$ ") -> "请求执行命令"
        combined.contains("edit") || combined.contains("write") || combined.contains("create") ||
            combined.contains("change") -> "请求修改文件"
        combined.contains("trust") -> "请求信任目录"
        combined.contains("url") || combined.contains("fetch") -> "请求访问网络"
        combined.contains("file") || combined.contains("folder") || combined.contains("directory") -> "请求访问文件"
        combined.contains("tool") -> "请求调用工具"
        else -> "请求权限确认"
    }
}

private fun classifyOption(rawLabel: String): Pair<ConfirmationOptionKind, String> {
    val clean = rawLabel.replace(SHORTCUT_SUFFIX_REGEX, "").trim()
    val lower = clean.lowercase()

    if (lower.startsWith("no") || lower.startsWith("deny") || lower.startsWith("cancel") || lower.startsWith("reject")) {
        return ConfirmationOptionKind.Deny to "拒绝"
    }

    if (lower.startsWith("yes") || lower.startsWith("allow") || lower.startsWith("approve")) {
        val isAlways = lower.contains("don't ask again") ||
            lower.contains("do not ask again") ||
            lower.contains("always") ||
            lower.contains("for this session") ||
            lower.contains("all edits") ||
            lower.contains("for this project")
        if (isAlways) {
            val scopeHint = extractAlwaysScope(clean)
            val label = if (scopeHint.isNotEmpty()) "一直同意（$scopeHint）" else "一直同意"
            return ConfirmationOptionKind.AllowAlways to label
        }
        return ConfirmationOptionKind.Allow to "同意"
    }

    return ConfirmationOptionKind.Neutral to clean
}

private fun extractAlwaysScope(clean: String): String {
    val lower = clean.lowercase()
    val markers = listOf("for commands that start with ", "for ", "in ")
    for (marker in markers) {
        val pos = lower.indexOf(marker)
        if (pos >= 0) {
            val scope = clean.substring(pos + marker.length).trim().trim('`', '"', '\'', '.')
            if (scope.isNotEmpty()) {
                return if (scope.length > 26) scope.take(26) + "…" else scope
            }
        }
    }
    return ""
}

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

    fun applyPush(next: AiTerminalInteraction) {
        if (busy) return
        val wasWaiting = waiting
        snapshot = next
        fresh = true
        supported = true
        if (next.awaitingInput && !dismissed) visible = true
        if (!next.awaitingInput) {
            dismissed = false
            if (wasWaiting) visible = false
        }
        error = null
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
    wsActive: Boolean,
    onResolved: () -> Unit,
): AiTerminalConfirmationState {
    val scope = rememberCoroutineScope()
    val resolved = rememberUpdatedState(onResolved)
    val state = remember(api, sessionId) { AiTerminalConfirmationState(api, sessionId, scope) { resolved.value() } }
    LaunchedEffect(state, active, cli, wsActive) {
        state.invalidate()
        // When the AI conversation WebSocket is active, confirmation snapshots are pushed
        // over that socket; only fall back to HTTP polling on legacy servers without WS.
        if (!active || wsActive || !supportsAiTerminalConfirmation(cli)) return@LaunchedEffect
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
    val actions = displayed?.actions.orEmpty()
    val canAct = displayed != null && state.fresh && !state.busy
    val parsed = remember(displayed?.text) {
        displayed?.text?.let { parseTerminalConfirmation(it) }
    }
    val hasStructuredOptions = parsed != null && parsed.options.all { it.action in actions }
    var showRaw by remember(displayed?.fingerprint) { mutableStateOf(false) }

    AlertDialog(
        onDismissRequest = { state.dismiss() },
        shape = RoundedCornerShape(18.dp),
        title = {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(36.dp)
                        .background(
                            color = MaterialTheme.colorScheme.primary.copy(alpha = 0.13f),
                            shape = RoundedCornerShape(10.dp),
                        ),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Rounded.Shield,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.size(20.dp),
                    )
                }
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = parsed?.title
                            ?: displayed?.pending?.title?.takeIf { it.isNotBlank() }
                            ?: "请求权限确认",
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                    if (!parsed?.question.isNullOrBlank()) {
                        Text(
                            text = parsed!!.question,
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                if (state.reading || state.busy) {
                    LinearProgressIndicator(Modifier.fillMaxWidth())
                }

                if (hasStructuredOptions) {
                    val info = parsed!!
                    if (info.detail.isNotBlank()) {
                        Surface(
                            shape = RoundedCornerShape(10.dp),
                            color = Color(0xFF0E1117),
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .heightIn(max = 180.dp)
                                    .verticalScroll(rememberScrollState())
                                    .horizontalScroll(rememberScrollState())
                                    .padding(horizontal = 12.dp, vertical = 10.dp),
                            ) {
                                Text(
                                    text = info.detail,
                                    fontFamily = FontFamily.Monospace,
                                    fontSize = 12.sp,
                                    lineHeight = 17.sp,
                                    softWrap = false,
                                    color = Color(0xFFE2ECF7),
                                )
                            }
                        }
                    }

                    // Direct approval / deny buttons
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        info.options.forEach { option ->
                            StructuredOptionButton(
                                option = option,
                                enabled = canAct,
                                onClick = { displayed?.let { state.reply(it, option.action) } },
                            )
                        }
                    }

                    // Collapsible raw terminal snapshot for inspection
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable { showRaw = !showRaw }
                            .padding(vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Icon(
                            imageVector = if (showRaw) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.size(16.dp),
                        )
                        Text(
                            text = if (showRaw) "收起原始终端画面" else "查看原始终端画面",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    if (showRaw) {
                        RawTerminalBox(displayed?.text.orEmpty(), state.reading)
                    }
                } else {
                    // Fallback when CLI shows a non-numbered custom prompt
                    RawTerminalBox(displayed?.text.orEmpty(), state.reading)
                    if (state.waiting || actions.isNotEmpty()) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            ConfirmationKeyButton(
                                icon = Icons.Rounded.ArrowUpward,
                                label = "上移",
                                enabled = canAct && "up" in actions,
                                primary = false,
                                onClick = { displayed?.let { state.reply(it, "up") } },
                                modifier = Modifier.weight(1f),
                            )
                            ConfirmationKeyButton(
                                icon = Icons.Rounded.ArrowDownward,
                                label = "下移",
                                enabled = canAct && "down" in actions,
                                primary = false,
                                onClick = { displayed?.let { state.reply(it, "down") } },
                                modifier = Modifier.weight(1f),
                            )
                            ConfirmationKeyButton(
                                icon = Icons.Rounded.Check,
                                label = "确认",
                                enabled = canAct && "enter" in actions,
                                primary = true,
                                onClick = { displayed?.let { state.reply(it, "enter") } },
                                modifier = Modifier.weight(1f),
                            )
                            ConfirmationKeyButton(
                                icon = Icons.Rounded.Close,
                                label = "取消",
                                enabled = canAct && "escape" in actions,
                                primary = false,
                                onClick = { displayed?.let { state.reply(it, "escape") } },
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }

                state.error?.let { err ->
                    Surface(
                        shape = RoundedCornerShape(8.dp),
                        color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.6f),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = err,
                            color = MaterialTheme.colorScheme.onErrorContainer,
                            style = MaterialTheme.typography.labelSmall,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                        )
                    }
                }
            }
        },
        confirmButton = {
            TextButton(enabled = !state.busy, onClick = { state.dismiss() }) {
                Text("收起")
            }
        },
        dismissButton = {
            Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                TextButton(enabled = !state.busy && !state.reading, onClick = { state.open() }) {
                    Icon(Icons.Rounded.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.width(4.dp))
                    Text("刷新")
                }
                onOpenTerminal?.let { open ->
                    TextButton(enabled = !state.busy, onClick = { state.dismiss(); open() }) {
                        Icon(Icons.Rounded.Terminal, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(4.dp))
                        Text("切到终端")
                    }
                }
            }
        },
    )
}

@Composable
private fun StructuredOptionButton(
    option: ParsedConfirmationOption,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val bg = when {
        !enabled -> MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.35f)
        option.kind == ConfirmationOptionKind.Allow -> MaterialTheme.colorScheme.primary
        option.kind == ConfirmationOptionKind.AllowAlways -> MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
        option.kind == ConfirmationOptionKind.Deny -> MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.45f)
        else -> MaterialTheme.colorScheme.surfaceContainerHigh
    }
    val fg = when {
        !enabled -> MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.4f)
        option.kind == ConfirmationOptionKind.Allow -> MaterialTheme.colorScheme.onPrimary
        option.kind == ConfirmationOptionKind.AllowAlways -> MaterialTheme.colorScheme.primary
        option.kind == ConfirmationOptionKind.Deny -> MaterialTheme.colorScheme.error
        else -> MaterialTheme.colorScheme.onSurface
    }
    val border = when {
        !enabled -> null
        option.kind == ConfirmationOptionKind.AllowAlways ->
            BorderStroke(1.dp, MaterialTheme.colorScheme.primary.copy(alpha = 0.35f))
        option.kind == ConfirmationOptionKind.Deny ->
            BorderStroke(1.dp, MaterialTheme.colorScheme.error.copy(alpha = 0.35f))
        else -> null
    }
    Surface(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(12.dp),
        color = bg,
        contentColor = fg,
        border = border,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 11.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center,
        ) {
            Text(
                text = option.label,
                style = MaterialTheme.typography.labelLarge.copy(fontSize = 14.sp),
                fontWeight = if (option.kind == ConfirmationOptionKind.Allow) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun RawTerminalBox(rawText: String, reading: Boolean) {
    Surface(
        shape = RoundedCornerShape(10.dp),
        color = Color(0xFF0E1117),
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 90.dp, max = 220.dp)
                .verticalScroll(rememberScrollState())
                .horizontalScroll(rememberScrollState())
                .padding(10.dp),
        ) {
            Text(
                text = rawText.trim('\n').ifBlank {
                    if (reading) "正在读取终端…" else "暂无终端画面"
                },
                fontFamily = FontFamily.Monospace,
                fontSize = 11.sp,
                lineHeight = 15.sp,
                softWrap = false,
                color = Color(0xFFD8E6F3),
            )
        }
    }
}

@Composable
private fun ConfirmationKeyButton(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    label: String,
    enabled: Boolean,
    primary: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val bg = when {
        !enabled -> MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.35f)
        primary -> MaterialTheme.colorScheme.primary
        else -> MaterialTheme.colorScheme.surfaceContainerHigh
    }
    val fg = when {
        !enabled -> MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.4f)
        primary -> MaterialTheme.colorScheme.onPrimary
        else -> MaterialTheme.colorScheme.onSurface
    }
    Surface(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(10.dp),
        color = bg,
        contentColor = fg,
        modifier = modifier,
    ) {
        Column(
            modifier = Modifier.padding(vertical = 8.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Icon(icon, contentDescription = label, modifier = Modifier.size(17.dp))
            Text(
                text = label,
                style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.5.sp),
                fontWeight = if (primary) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
            )
        }
    }
}
