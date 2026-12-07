package app.jeex.terminal.feature.ai

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Archive
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.DonutLarge
import androidx.compose.material.icons.rounded.Memory
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Speed
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.AiControls
import app.jeex.terminal.core.model.AiModelChoice
import kotlin.math.floor
import kotlin.math.round
import kotlin.math.roundToInt

private val aiEffortOrder = listOf("low", "medium", "high", "xhigh", "max", "ultra")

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

/**
 * Keeps the composer chip narrow: the vendor word and generation number are
 * dropped ("Gemini 4 Neon" -> "Neon"), while the reasoning tag stays visible.
 */
internal fun aiCompactModelLabel(label: String): String {
    if (label.isBlank()) return label
    val base = label.substringBefore(" · ").trim()
    val tail = label.substringAfter(" · ", "").trim()
    val tokens = base.split(' ', '/').filter { it.isNotBlank() }
    var start = 0
    val vendor = tokens.firstOrNull()?.lowercase().orEmpty()
    if (tokens.size >= 2 &&
        (vendor in setOf("gemini", "claude", "codex", "openai", "anthropic") || vendor.startsWith("gpt"))
    ) {
        start = 1
    }
    if (start < tokens.size - 1 && tokens[start].all { it.isDigit() || it == '.' }) {
        start += 1
    }
    val compact = tokens.drop(start).joinToString(" ").ifBlank { base }
    return if (tail.isBlank()) compact else compact + " · " + tail
}

internal fun aiModelShortLabel(controls: AiControls): String {
    val choice = controls.models.firstOrNull { it.id == controls.model }
    val label = choice?.let { aiModelNiceName(it.id, it.name) }?.takeIf { it.isNotBlank() }
        ?: aiModelDisplayName(controls.model).takeIf { it.isNotBlank() }
        ?: return "选择模型"
    val effort = controls.effort.takeIf { it.isNotBlank() }
    return if (effort == null) label else label + " · " + aiEffortLabel(effort)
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
    return if (effort.isEmpty()) label else label + " · " + aiEffortLabel(effort)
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
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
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
        containerColor = MaterialTheme.colorScheme.surfaceContainerLow,
        dragHandle = { BottomSheetDefaults.DragHandle() },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 20.dp, end = 20.dp, bottom = 28.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("模型与推理", style = MaterialTheme.typography.titleLarge)
                    Text(
                        text = controls?.label?.takeIf { it.isNotBlank() } ?: "当前会话",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (busy.isNotEmpty()) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                    )
                } else {
                    TextButton(onClick = onReload, enabled = !loading) {
                        Icon(
                            Icons.Rounded.Refresh,
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(Modifier.width(6.dp))
                        Text("刷新")
                    }
                }
            }

            if (running) {
                Surface(
                    color = MaterialTheme.colorScheme.tertiaryContainer.copy(alpha = 0.55f),
                    shape = RoundedCornerShape(8.dp),
                    modifier = Modifier.fillMaxWidth().padding(top = 12.dp),
                ) {
                    Text(
                        text = "任务正在执行，结束后才能切换模型或压缩上下文",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onTertiaryContainer,
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 9.dp),
                    )
                }
            }

            when {
                controls == null && loading -> Box(
                    modifier = Modifier.fillMaxWidth().height(180.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    CircularProgressIndicator()
                }

                controls == null -> Column(Modifier.padding(top = 24.dp, bottom = 12.dp)) {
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
                    Spacer(Modifier.height(6.dp))
                    SectionTitle(Icons.Rounded.Memory, "模型")
                    LazyColumn(
                        modifier = Modifier.fillMaxWidth().heightIn(max = 226.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        items(controls.models, key = { it.id }) { model ->
                            ModelRow(
                                model = model,
                                selected = model.id == controls.model,
                                enabled = thumbsEnabled,
                                onClick = { onModel(model.id) },
                            )
                        }
                    }
                    if (controls.models.isEmpty()) {
                        Text(
                            text = "没有读取到模型列表，可直接在终端里使用 /model",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }

                    HorizontalDivider(Modifier.padding(vertical = 14.dp))
                    SectionTitle(Icons.Rounded.Speed, "推理强度")
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        effortChoices(controls).forEach { level ->
                            FilterChip(
                                selected = controls.effort == level,
                                onClick = { onEffort(level) },
                                enabled = thumbsEnabled && controls.effortSupported,
                                label = { Text(aiEffortLabel(level)) },
                            )
                        }
                    }
                    Text(
                        text = if (controls.effort.isBlank()) {
                            "强度越高，思考越久；当前强度会在下一条消息生效"
                        } else {
                            "当前 " + aiEffortLabel(controls.effort) + "，强度越高思考越久"
                        },
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )

                    HorizontalDivider(Modifier.padding(vertical = 14.dp))
                    ContextSection(
                        controls = controls,
                        enabled = thumbsEnabled,
                        busy = busy == "compact",
                        onCompact = { confirmCompact = true },
                    )

                    if (error != null && error.isNotBlank()) {
                        Text(
                            text = error,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.padding(top = 12.dp),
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
private fun SectionTitle(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    text: String,
) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(bottom = 8.dp)) {
        Icon(
            icon,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.primary,
            modifier = Modifier.size(16.dp),
        )
        Spacer(Modifier.width(8.dp))
        Text(text, style = MaterialTheme.typography.titleSmall)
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
        MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.5f)
    } else {
        Color.Transparent
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .background(background)
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(18.dp), contentAlignment = Alignment.Center) {
            if (selected) {
                Icon(
                    Icons.Rounded.Check,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(17.dp),
                )
            }
        }
        Column(Modifier.weight(1f).padding(horizontal = 10.dp)) {
            Text(
                text = aiModelNiceName(model.id, model.name),
                style = MaterialTheme.typography.titleSmall,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (model.id != model.name && model.id.isNotBlank()) {
                Text(
                    text = model.id,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (model.detail.isNotBlank()) {
                Text(
                    text = model.detail,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        val window = if (model.contextWindow > 0) model.contextWindow else 0
        if (window > 0) {
            Text(
                text = formatTokens(window),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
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
    Row(verticalAlignment = Alignment.CenterVertically) {
        Icon(
            Icons.Rounded.DonutLarge,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.primary,
            modifier = Modifier.size(16.dp),
        )
        Spacer(Modifier.width(8.dp))
        Text("上下文", style = MaterialTheme.typography.titleSmall, modifier = Modifier.weight(1f))
        if (window > 0) {
            val percent = controls.used * 100.0 / window
            Text(
                text = formatTokens(controls.used) + " / " + formatTokens(window) +
                    "  ·  " + if (percent < 10) "%.1f%%".format(percent) else percent.roundToInt().toString() + "%",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
    if (window > 0) {
        val fraction = (controls.used.toFloat() / window).coerceIn(0f, 1f)
        LinearProgressIndicator(
            progress = { fraction },
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 10.dp)
                .height(6.dp)
                .clip(RoundedCornerShape(3.dp)),
            color = when {
                fraction >= 0.9f -> MaterialTheme.colorScheme.error
                fraction >= 0.7f -> MaterialTheme.colorScheme.tertiary
                else -> MaterialTheme.colorScheme.primary
            },
            trackColor = MaterialTheme.colorScheme.surfaceVariant,
            drawStopIndicator = {},
        )
    } else {
        Text(
            text = "发送第一条消息后开始统计上下文",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(top = 6.dp),
        )
    }
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().padding(top = 12.dp),
    ) {
        Text(
            text = "总结较早对话，释放窗口空间",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f).padding(end = 12.dp),
        )
        OutlinedButton(
            onClick = onCompact,
            enabled = enabled && controls.compactSupported && !busy,
        ) {
            Icon(Icons.Rounded.Archive, contentDescription = null, modifier = Modifier.size(15.dp))
            Spacer(Modifier.width(6.dp))
            Text("压缩")
        }
    }
}
