package app.jeex.terminal.feature.ai

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Archive
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.DonutLarge
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.AiAccountUsage
import app.jeex.terminal.core.model.AiControls
import app.jeex.terminal.core.model.AiModelChoice
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.abs
import kotlin.math.floor
import kotlin.math.round
import kotlin.math.roundToInt

private val aiEffortOrder = listOf("low", "medium", "high", "xhigh", "max", "ultra")
private val aiCompactVendorWords = setOf("gemini", "claude", "codex", "openai", "anthropic")

internal fun aiEffortLabel(level: String): String = when (level) {
    "low" -> "低"
    "medium" -> "中"
    "high" -> "高"
    "xhigh" -> "极高"
    "max" -> "最大"
    "ultra" -> "极限"
    else -> level
}

internal fun aiEffortFromModelID(id: String): String {
    val lower = id.lowercase()
    return aiEffortOrder.firstOrNull { lower.endsWith("-" + it) }.orEmpty()
}

internal data class AiCompactModelParts(
    val name: String,
    val effort: String = "",
)

private val aiParenNoteRegex = Regex("""\s*[\(\[（【][^\)\]）】]*[\)\]）】]""")
private val aiDateStampRegex = Regex("""(?:^|[\s._-])20\d{2}(?:[-.]?\d{2}){2}(?=$|[\s._-])""")

/**
 * Splits a model display label into a compact model name and an optional
 * reasoning-effort tag so the composer chip can marquee long model names
 * without ever hiding the effort level. Provider prefixes, date stamps and
 * parenthetical notes are removed; vendor words and generation numbers stay
 * readable ("gpt-5.6-luna" -> "GPT-5.6 Luna").
 */
internal fun aiCompactModelParts(label: String): AiCompactModelParts {
    if (label.isBlank()) return AiCompactModelParts(name = label)
    val rawBase = label.substringBefore(" · ").trim()
    val tail = label.substringAfter(" · ", "").trim()
    val cleanedBase = rawBase
        .substringAfterLast('/')
        .replace(aiParenNoteRegex, " ")
        .replace(aiDateStampRegex, " ")
        .trim()
        .ifBlank { rawBase }
    val tokens = cleanedBase.split(' ').filter { it.isNotBlank() }
    var start = 0
    if (tokens.size >= 2) {
        val vendor = tokens[0].lowercase()
        val gptFamily = vendor == "gpt" || vendor.startsWith("gpt-") || vendor.startsWith("gpt.")
        // Keep the vendor when a generation number follows, otherwise
        // "Gemini 4 Neon" would read as "4 Neon".
        if (!gptFamily && vendor in aiCompactVendorWords && tokens[1].firstOrNull()?.isDigit() != true) start = 1
    }
    val compact = tokens.drop(start).joinToString(" ").ifBlank { cleanedBase }
    return AiCompactModelParts(name = compact, effort = tail)
}

/**
 * Keeps the composer chip readable: provider prefixes, date stamps and
 * parenthetical notes are dropped, while vendor words, generation numbers and
 * the raw reasoning tag stay visible ("Gemini 4 Neon · high").
 */
internal fun aiCompactModelLabel(label: String): String {
    val parts = aiCompactModelParts(label)
    return if (parts.effort.isBlank()) parts.name else parts.name + " · " + parts.effort
}

internal fun aiModelShortLabel(controls: AiControls): String {
    val choice = controls.models.firstOrNull { it.id == controls.model }
    val label = choice?.let { aiModelNiceName(it.id, it.name) }?.takeIf { it.isNotBlank() }
        ?: aiModelDisplayName(controls.model).takeIf { it.isNotBlank() }
        ?: return "选择模型"
    val effort = controls.effort.takeIf { it.isNotBlank() }
    return if (effort == null) label else label + " · " + effort
}

/**
 * Some catalogs only report a slug in the display-name field. Prettify those
 * so the sheet and composer never show "gpt-5.6-luna" as a product name.
 */
internal fun aiModelNiceName(id: String, name: String): String {
    val trimmed = name.trim()
    if (trimmed.isEmpty()) return prettifyAiModelId(id)
    val looksLikeSlug = trimmed == id ||
        (trimmed.none { it.isWhitespace() } && trimmed.none { it.isUpperCase() } &&
            trimmed.contains('-') && trimmed.any { it.isDigit() })
    return if (looksLikeSlug) prettifyAiModelId(id.ifBlank { trimmed }) else trimmed
}

private fun prettifyAiModelId(id: String): String {
    val tokens = id.substringAfterLast('/')
        .split('-', '_', ' ')
        .filter { it.isNotBlank() }
    if (tokens.isEmpty()) return id
    val parts = mutableListOf<String>()
    var index = 0
    while (index < tokens.size) {
        val token = tokens[index]
        if (token.all { it.isDigit() }) {
            val numbers = mutableListOf(token)
            var next = index + 1
            while (next < tokens.size && tokens[next].all { it.isDigit() }) {
                numbers += tokens[next]
                next += 1
            }
            parts += numbers.joinToString(".")
            index = next
            continue
        }
        parts += when (token.lowercase()) {
            "gpt" -> "GPT"
            "ai" -> "AI"
            else -> token.replaceFirstChar { it.uppercase() }
        }
        index += 1
    }
    return if (parts.size >= 2 && parts[0] == "GPT" && parts[1].firstOrNull()?.isDigit() == true) {
        "GPT-" + parts.drop(1).joinToString(" ")
    } else {
        parts.joinToString(" ")
    }
}

/**
 * Turns CLI slugs into a label that reads like a product name. Antigravity
 * embeds the reasoning level in the id (gemini-4-neon-high), so the suffix is
 * shown as a short effort tag instead of leaking into the name.
 */
internal fun aiModelDisplayName(id: String, choices: List<AiModelChoice> = emptyList()): String {
    val trimmed = id.trim()
    if (trimmed.isEmpty()) return ""
    val effort = aiEffortFromModelID(trimmed)
    val base = if (effort.isEmpty()) trimmed else trimmed.dropLast(effort.length + 1)
    val known = choices.firstOrNull { it.id == trimmed }
        ?.let { aiModelNiceName(it.id, it.name) }?.takeIf { it.isNotBlank() }
        ?: choices.firstOrNull { it.id == base }
            ?.let { aiModelNiceName(it.id, it.name) }?.takeIf { it.isNotBlank() }
    val label = known ?: prettifyAiModelId(base)
    return if (effort.isEmpty()) label else label + " · " + effort
}

private fun trimNumber(value: Double): String {
    val rounded = round(value * 10) / 10
    return if (rounded == floor(rounded)) rounded.toInt().toString() else "%.1f".format(rounded)
}

private fun formatTokens(value: Long): String = when {
    value <= 0 -> "0"
    value >= 1_000_000 -> trimNumber(value / 1_000_000.0) + "M"
    value >= 1_000 -> trimNumber(value / 1_000.0) + "K"
    else -> value.toString()
}

private fun effortChoices(controls: AiControls): List<String> {
    val selected = controls.models.firstOrNull { it.id == controls.model }
    val supported = selected?.efforts.orEmpty().ifEmpty { controls.efforts }
    val known = aiEffortOrder.filter { it in supported }
    return if (known.isNotEmpty()) known else aiEffortOrder
}

/**
 * Model, reasoning effort and context controls for the bound CLI. Every action
 * is forwarded to the server, which writes the matching slash command into the
 * terminal so the live process (not a copy) changes.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AiControlsSheet(
    controls: AiControls?,
    loading: Boolean,
    error: String?,
    running: Boolean,
    busy: String,
    onDismiss: () -> Unit,
    onReload: () -> Unit,
    onModel: (String) -> Unit,
    onEffort: (String) -> Unit,
    onCompact: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var confirmCompact by remember { mutableStateOf(false) }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        containerColor = MaterialTheme.colorScheme.surfaceContainerLow,
        dragHandle = {
            BottomSheetDefaults.DragHandle(
                width = 36.dp,
                height = 4.dp,
                color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.6f),
            )
        },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 16.dp, end = 16.dp, bottom = 22.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp),
            ) {
                Text(
                    text = "模型与推理",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                )
                val badge = controls?.label?.takeIf { it.isNotBlank() }
                if (badge != null) {
                    Spacer(Modifier.width(8.dp))
                    Surface(
                        shape = RoundedCornerShape(50),
                        color = MaterialTheme.colorScheme.surfaceContainerHigh,
                    ) {
                        Text(
                            text = badge,
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                        )
                    }
                }
                Spacer(Modifier.weight(1f))
                if (busy.isNotEmpty() || loading) {
                    CircularProgressIndicator(
                        modifier = Modifier.padding(8.dp).size(16.dp),
                        strokeWidth = 2.dp,
                    )
                } else {
                    IconButton(
                        onClick = onReload,
                        modifier = Modifier.size(34.dp),
                    ) {
                        Icon(
                            Icons.Rounded.Refresh,
                            contentDescription = "刷新",
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                }
            }

            if (running) {
                Surface(
                    color = MaterialTheme.colorScheme.tertiaryContainer.copy(alpha = 0.55f),
                    shape = RoundedCornerShape(10.dp),
                    modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                ) {
                    Text(
                        text = "任务执行中，结束后可切换模型或压缩上下文",
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onTertiaryContainer,
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                    )
                }
            }

            when {
                controls == null && loading -> Box(
                    modifier = Modifier.fillMaxWidth().height(140.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    CircularProgressIndicator(strokeWidth = 2.5.dp)
                }

                controls == null -> Column(Modifier.padding(top = 18.dp, bottom = 8.dp, start = 4.dp)) {
                    Text(
                        text = error?.takeIf { it.isNotBlank() } ?: "当前终端没有可切换的 AI 会话",
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    TextButton(onClick = onReload, modifier = Modifier.padding(top = 4.dp)) {
                        Text("重新读取")
                    }
                }

                else -> {
                    val thumbsEnabled = !running && busy.isEmpty()

                    // Model card group
                    Spacer(Modifier.height(10.dp))
                    Surface(
                        shape = RoundedCornerShape(16.dp),
                        color = MaterialTheme.colorScheme.surfaceContainer,
                        border = BorderStroke(
                            0.5.dp,
                            MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f),
                        ),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        if (controls.models.isEmpty()) {
                            Text(
                                text = "未读取到模型列表，可直接在终端使用 /model",
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(14.dp),
                            )
                        } else {
                            val selectedIndex = controls.models.indexOfFirst { it.id == controls.model }
                                .coerceAtLeast(0)
                            val modelListState = rememberLazyListState(
                                initialFirstVisibleItemIndex = (selectedIndex - 1).coerceAtLeast(0),
                            )
                            // Prevent ModalBottomSheet's vertical drag handler from stealing
                            // scroll gestures inside the model list.
                            val isolateScroll = remember {
                                object : NestedScrollConnection {
                                    override fun onPostScroll(
                                        consumed: Offset,
                                        available: Offset,
                                        source: NestedScrollSource,
                                    ): Offset = Offset(0f, available.y)

                                    override suspend fun onPostFling(
                                        consumed: Velocity,
                                        available: Velocity,
                                    ): Velocity = Velocity(0f, available.y)
                                }
                            }
                            LazyColumn(
                                state = modelListState,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .heightIn(max = 300.dp)
                                    .nestedScroll(isolateScroll),
                            ) {
                                itemsIndexed(controls.models, key = { _, it -> it.id }) { index, model ->
                                    ModelRow(
                                        model = model,
                                        selected = model.id == controls.model,
                                        enabled = thumbsEnabled,
                                        onClick = { onModel(model.id) },
                                    )
                                    if (index < controls.models.lastIndex) {
                                        HorizontalDivider(
                                            thickness = 0.5.dp,
                                            color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f),
                                            modifier = Modifier.padding(horizontal = 14.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }

                    // Single-row segmented reasoning effort picker
                    val choices = remember(controls.model, controls.models, controls.efforts) {
                        effortChoices(controls)
                    }
                    if (choices.isNotEmpty()) {
                        Spacer(Modifier.height(14.dp))
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 2.dp),
                        ) {
                            Text(
                                text = "推理强度",
                                style = MaterialTheme.typography.labelMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            if (controls.effort.isNotBlank()) {
                                Spacer(Modifier.weight(1f))
                                Text(
                                    text = aiEffortLabel(controls.effort) + when {
                                        controls.cli != "claude" -> ""
                                        controls.effortConfirmed -> " · CLI 已确认"
                                        controls.effortSource == "last_turn" -> " · 最近一轮"
                                        else -> " · 未确认"
                                    },
                                    style = MaterialTheme.typography.labelMedium,
                                    color = MaterialTheme.colorScheme.primary,
                                    fontWeight = FontWeight.Medium,
                                )
                            }
                        }
                        Spacer(Modifier.height(6.dp))
                        EffortSegmentedBar(
                            choices = choices,
                            selected = controls.effort,
                            enabled = thumbsEnabled && controls.effortSupported,
                            onSelect = onEffort,
                        )
                    }

                    if (controls.reason.isNotBlank()) {
                        Text(
                            text = controls.reason,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(top = 10.dp, start = 4.dp, end = 4.dp),
                        )
                    }

                    // Compact single-card context usage & compact button
                    Spacer(Modifier.height(14.dp))
                    ContextSection(
                        controls = controls,
                        enabled = thumbsEnabled,
                        busy = busy == "compact",
                        onCompact = { confirmCompact = true },
                    )

                    if (controls.cli == "agy"
                        && (controls.accountUsage != null || controls.accountUsageError.isNotBlank())
                    ) {
                        Spacer(Modifier.height(14.dp))
                        AccountQuotaSection(
                            usage = controls.accountUsage,
                            error = controls.accountUsageError,
                        )
                    }

                    if (!error.isNullOrBlank()) {
                        Text(
                            text = error,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.padding(top = 10.dp, start = 4.dp),
                        )
                    }
                }
            }
        }
    }

    if (confirmCompact) {
        AlertDialog(
            onDismissRequest = { confirmCompact = false },
            title = { Text("压缩上下文？") },
            text = {
                Text(
                    "CLI 会把较早的对话总结成摘要，然后带着摘要继续。压缩进行期间请不要关闭终端。",
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        confirmCompact = false
                        onCompact()
                    },
                ) { Text("开始压缩") }
            },
            dismissButton = {
                TextButton(onClick = { confirmCompact = false }) { Text("取消") }
            },
        )
    }
}

@Composable
private fun AccountQuotaSection(
    usage: AiAccountUsage?,
    error: String,
) {
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surfaceContainer,
        border = BorderStroke(
            0.5.dp,
            MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f),
        ),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    text = "账号额度",
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                )
                Spacer(Modifier.weight(1f))
                Text(
                    text = "agy usage",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (usage == null) {
                Text(
                    text = error.ifBlank { "暂时无法读取账号额度" },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(top = 9.dp),
                )
                return@Column
            }
            usage.groups.forEachIndexed { groupIndex, group ->
                if (groupIndex > 0) {
                    HorizontalDivider(
                        color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f),
                        modifier = Modifier.padding(vertical = 10.dp),
                    )
                } else {
                    Spacer(Modifier.height(10.dp))
                }
                Text(
                    text = group.name,
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Medium,
                )
                group.buckets.forEach { bucket ->
                    val fraction = bucket.remainingFraction.toFloat().coerceIn(0f, 1f)
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                    ) {
                        Text(
                            text = accountQuotaBucketLabel(bucket.window, bucket.name),
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.weight(1f),
                        )
                        Text(
                            text = if (bucket.disabled) "当前不适用" else formatQuotaPercent(fraction),
                            style = MaterialTheme.typography.labelMedium,
                            color = when {
                                bucket.disabled -> MaterialTheme.colorScheme.onSurfaceVariant
                                fraction <= 0.1f -> MaterialTheme.colorScheme.error
                                fraction <= 0.3f -> MaterialTheme.colorScheme.tertiary
                                else -> MaterialTheme.colorScheme.primary
                            },
                            fontWeight = FontWeight.Medium,
                        )
                    }
                    LinearProgressIndicator(
                        progress = { if (bucket.disabled) 0f else fraction },
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(top = 5.dp)
                            .height(4.dp)
                            .clip(RoundedCornerShape(2.dp)),
                        color = when {
                            fraction <= 0.1f -> MaterialTheme.colorScheme.error
                            fraction <= 0.3f -> MaterialTheme.colorScheme.tertiary
                            else -> MaterialTheme.colorScheme.primary
                        },
                        trackColor = MaterialTheme.colorScheme.surfaceContainerHighest,
                        drawStopIndicator = {},
                    )
                    if (bucket.resetTime.isNotBlank()) {
                        Text(
                            text = "重置 " + formatQuotaReset(bucket.resetTime),
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(top = 4.dp),
                        )
                    }
                }
            }
            if (error.isNotBlank()) {
                Text(
                    text = "本次刷新失败，显示上次额度：" + error,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(top = 8.dp),
                )
            }
        }
    }
}

internal fun accountQuotaBucketLabel(window: String, fallback: String): String = when (window) {
    "weekly" -> "每周剩余额度"
    "5h" -> "5 小时剩余额度"
    else -> fallback.ifBlank { "剩余额度" }
}

internal fun formatQuotaPercent(fraction: Float): String {
    val percent = fraction.coerceIn(0f, 1f) * 100f
    return if (abs(percent - percent.roundToInt()) < 0.05f) {
        percent.roundToInt().toString() + "%"
    } else {
        String.format(Locale.ROOT, "%.1f%%", percent)
    }
}

internal fun formatQuotaReset(value: String): String = runCatching {
    DateTimeFormatter.ofPattern("MM-dd HH:mm")
        .withZone(ZoneId.systemDefault())
        .format(Instant.parse(value))
}.getOrElse { value }

@Composable
private fun EffortSegmentedBar(
    choices: List<String>,
    selected: String,
    enabled: Boolean,
    onSelect: (String) -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(12.dp),
        color = MaterialTheme.colorScheme.surfaceContainerHigh,
        border = BorderStroke(
            0.5.dp,
            MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f),
        ),
        modifier = Modifier
            .fillMaxWidth()
            .alpha(if (enabled) 1f else 0.5f),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(3.dp),
            horizontalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            choices.forEach { level ->
                val isSelected = selected == level
                Box(
                    contentAlignment = Alignment.Center,
                    modifier = Modifier
                        .weight(1f)
                        .clip(RoundedCornerShape(9.dp))
                        .background(
                            if (isSelected) MaterialTheme.colorScheme.primary else Color.Transparent,
                        )
                        .clickable(enabled = enabled) { onSelect(level) }
                        .padding(vertical = 8.dp),
                ) {
                    Text(
                        text = aiEffortLabel(level),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Normal,
                        color = if (isSelected) {
                            MaterialTheme.colorScheme.onPrimary
                        } else {
                            MaterialTheme.colorScheme.onSurfaceVariant
                        },
                        maxLines = 1,
                        textAlign = TextAlign.Center,
                    )
                }
            }
        }
    }
}

@Composable
private fun ModelRow(
    model: AiModelChoice,
    selected: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val background = if (selected) {
        MaterialTheme.colorScheme.primary.copy(alpha = 0.10f)
    } else {
        Color.Transparent
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(background)
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f).padding(end = 10.dp)) {
            Text(
                text = aiModelNiceName(model.id, model.name),
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (model.detail.isNotBlank()) {
                Text(
                    text = model.detail,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(top = 1.dp),
                )
            }
        }
        val window = if (model.contextWindow > 0) model.contextWindow else 0L
        if (window > 0) {
            Text(
                text = formatTokens(window),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.width(10.dp))
        }
        Box(Modifier.size(20.dp), contentAlignment = Alignment.Center) {
            if (selected) {
                Surface(
                    shape = CircleShape,
                    color = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(18.dp),
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(
                            Icons.Rounded.Check,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.onPrimary,
                            modifier = Modifier.size(13.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ContextSection(
    controls: AiControls,
    enabled: Boolean,
    busy: Boolean,
    onCompact: () -> Unit,
) {
    val window = controls.window.takeIf { it > 0 }
        ?: controls.models.firstOrNull { it.id == controls.model }?.contextWindow
        ?: 0L
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surfaceContainer,
        border = BorderStroke(
            0.5.dp,
            MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f),
        ),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 11.dp),
        ) {
            Column(Modifier.weight(1f).padding(end = 12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(
                        Icons.Rounded.DonutLarge,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.size(15.dp),
                    )
                    Spacer(Modifier.width(6.dp))
                    Text(
                        text = "上下文",
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.Medium,
                    )
                    Spacer(Modifier.width(8.dp))
                    Text(
                        text = if (window > 0) {
                            val percent = controls.used * 100.0 / window
                            formatTokens(controls.used) + " / " + formatTokens(window) + " · " +
                                if (percent < 10) "%.1f%%".format(percent) else percent.roundToInt().toString() + "%"
                        } else {
                            "暂无统计"
                        },
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (window > 0) {
                    val fraction = (controls.used.toFloat() / window).coerceIn(0f, 1f)
                    LinearProgressIndicator(
                        progress = { fraction },
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(top = 7.dp)
                            .height(4.dp)
                            .clip(RoundedCornerShape(2.dp)),
                        color = when {
                            fraction >= 0.9f -> MaterialTheme.colorScheme.error
                            fraction >= 0.7f -> MaterialTheme.colorScheme.tertiary
                            else -> MaterialTheme.colorScheme.primary
                        },
                        trackColor = MaterialTheme.colorScheme.surfaceContainerHighest,
                        drawStopIndicator = {},
                    )
                }
            }
            val canCompact = enabled && controls.compactSupported && !busy
            Surface(
                onClick = onCompact,
                enabled = canCompact,
                shape = RoundedCornerShape(50),
                color = if (canCompact) {
                    MaterialTheme.colorScheme.secondaryContainer
                } else {
                    MaterialTheme.colorScheme.surfaceContainerHighest
                },
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                ) {
                    Icon(
                        Icons.Rounded.Archive,
                        contentDescription = null,
                        tint = if (canCompact) {
                            MaterialTheme.colorScheme.onSecondaryContainer
                        } else {
                            MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.5f)
                        },
                        modifier = Modifier.size(14.dp),
                    )
                    Spacer(Modifier.width(5.dp))
                    Text(
                        text = if (busy) "压缩中" else "压缩",
                        style = MaterialTheme.typography.labelMedium,
                        color = if (canCompact) {
                            MaterialTheme.colorScheme.onSecondaryContainer
                        } else {
                            MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.5f)
                        },
                    )
                }
            }
        }
    }
}
