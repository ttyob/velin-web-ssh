package app.jeex.terminal.feature.terminal

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.net.Uri
import android.widget.Toast
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Link
import androidx.compose.material.icons.rounded.OpenInBrowser
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi
import com.termux.terminal.TerminalColors
import com.termux.terminal.TerminalEmulator
import com.termux.terminal.TextStyle
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json

internal data class TerminalPalette(
    val id: String,
    val name: String,
    val background: Int,
    val foreground: Int,
    val cursor: Int,
    val ansi16: IntArray,
) {
    val bgColor: Color get() = Color(background)
    val fgColor: Color get() = Color(foreground)
}

internal val terminalPalettes = listOf(
    TerminalPalette(
        id = "jeex",
        name = "深空暗夜",
        background = 0xFF0E0F14.toInt(),
        foreground = 0xFFE7E9F3.toInt(),
        cursor = 0xFF6EA8FE.toInt(),
        ansi16 = intArrayOf(
            0xFF1A1D27.toInt(), 0xFFFF6B6B.toInt(), 0xFF5AD786.toInt(), 0xFFFFC46B.toInt(),
            0xFF6EA8FE.toInt(), 0xFFC792EA.toInt(), 0xFF56D4DD.toInt(), 0xFFD8DEE9.toInt(),
            0xFF5C677D.toInt(), 0xFFFF8A80.toInt(), 0xFF7CE8A4.toInt(), 0xFFFFD68A.toInt(),
            0xFF8AB4FF.toInt(), 0xFFD9B3FF.toInt(), 0xFF7BE3EC.toInt(), 0xFFFFFFFF.toInt(),
        ),
    ),
    TerminalPalette(
        id = "tokyo_night",
        name = "Tokyo Night",
        background = 0xFF1A1B26.toInt(),
        foreground = 0xFFC0CAF5.toInt(),
        cursor = 0xFF7AA2F7.toInt(),
        ansi16 = intArrayOf(
            0xFF15161E.toInt(), 0xFFF7768E.toInt(), 0xFF9ECE6A.toInt(), 0xFFE0AF68.toInt(),
            0xFF7AA2F7.toInt(), 0xFFBB9AF7.toInt(), 0xFF7DCFFF.toInt(), 0xFFA9B1D6.toInt(),
            0xFF414868.toInt(), 0xFFF7768E.toInt(), 0xFF9ECE6A.toInt(), 0xFFE0AF68.toInt(),
            0xFF7AA2F7.toInt(), 0xFFBB9AF7.toInt(), 0xFF7DCFFF.toInt(), 0xFFC0CAF5.toInt(),
        ),
    ),
    TerminalPalette(
        id = "dracula",
        name = "Dracula",
        background = 0xFF282A36.toInt(),
        foreground = 0xFFF8F8F2.toInt(),
        cursor = 0xFFBD93F9.toInt(),
        ansi16 = intArrayOf(
            0xFF21222C.toInt(), 0xFFFF5555.toInt(), 0xFF50FA7B.toInt(), 0xFFF1FA8C.toInt(),
            0xFFBD93F9.toInt(), 0xFFFF79C6.toInt(), 0xFF8BE9FD.toInt(), 0xFFF8F8F2.toInt(),
            0xFF6272A4.toInt(), 0xFFFF6E6E.toInt(), 0xFF69FF94.toInt(), 0xFFFFFFA5.toInt(),
            0xFFD6ACFF.toInt(), 0xFFFF92DF.toInt(), 0xFFA4FFFF.toInt(), 0xFFFFFFFF.toInt(),
        ),
    ),
    TerminalPalette(
        id = "one_dark",
        name = "One Dark",
        background = 0xFF1E2127.toInt(),
        foreground = 0xFFABB2BF.toInt(),
        cursor = 0xFF528BFF.toInt(),
        ansi16 = intArrayOf(
            0xFF1E2127.toInt(), 0xFFE06C75.toInt(), 0xFF98C379.toInt(), 0xFFD19A66.toInt(),
            0xFF61AFEF.toInt(), 0xFFC678DD.toInt(), 0xFF56B6C2.toInt(), 0xFFABB2BF.toInt(),
            0xFF5C6370.toInt(), 0xFFE06C75.toInt(), 0xFF98C379.toInt(), 0xFFE5C07B.toInt(),
            0xFF61AFEF.toInt(), 0xFFC678DD.toInt(), 0xFF56B6C2.toInt(), 0xFFFFFFFF.toInt(),
        ),
    ),
)

internal fun findTerminalPalette(id: String?): TerminalPalette =
    terminalPalettes.firstOrNull { it.id == id } ?: terminalPalettes.first()

internal fun applyTerminalPalette(palette: TerminalPalette, emulator: TerminalEmulator?) {
    val defaults = TerminalColors.COLOR_SCHEME.mDefaultColors
    for (i in 0 until 16) {
        defaults[i] = palette.ansi16[i]
    }
    defaults[TextStyle.COLOR_INDEX_FOREGROUND] = palette.foreground
    defaults[TextStyle.COLOR_INDEX_BACKGROUND] = palette.background
    defaults[TextStyle.COLOR_INDEX_CURSOR] = palette.cursor
    emulator?.mColors?.reset()
}

@Serializable
internal data class TerminalSnippet(
    val id: String = "",
    val label: String = "",
    val command: String = "",
)

private val snippetJson = Json { ignoreUnknownKeys = true }
private val snippetSerializer = ListSerializer(TerminalSnippet.serializer())

private val defaultSnippets = listOf(
    TerminalSnippet("codex-resume", "继续 Codex", "codex resume"),
    TerminalSnippet("claude", "启动 Claude", "claude"),
    TerminalSnippet("git-status", "Git 状态", "git status -sb"),
    TerminalSnippet("docker-ps", "Docker 容器", "docker ps"),
    TerminalSnippet("ls-la", "列出目录", "ls -la"),
)

internal fun loadTerminalSnippets(prefs: SharedPreferences): List<TerminalSnippet> {
    val raw = prefs.getString("terminalSnippets", null) ?: return defaultSnippets
    return runCatching { snippetJson.decodeFromString(snippetSerializer, raw) }
        .getOrDefault(defaultSnippets)
        .ifEmpty { defaultSnippets }
}

internal fun saveTerminalSnippets(prefs: SharedPreferences, items: List<TerminalSnippet>) {
    prefs.edit().putString("terminalSnippets", snippetJson.encodeToString(snippetSerializer, items)).apply()
}

private val urlPattern = Regex("""https?://[^\s<>'"`\]\[){}]+""")

internal fun extractTerminalLinks(screenText: String): List<String> {
    if (screenText.isBlank()) return emptyList()
    return urlPattern.findAll(screenText)
        .map { match -> match.value.trimEnd('.', ',', ';', ':', ')', ']', '}') }
        .filter { it.length > 8 }
        .distinct()
        .toList()
}

/** The http(s) link covering [column] on one rendered row, if any. */
internal fun urlAtColumn(line: String, column: Int): String? {
    if (line.isBlank() || column < 0) return null
    return urlPattern.findAll(line).firstNotNullOfOrNull { match ->
        if (column in match.range) {
            match.value.trimEnd('.', ',', ';', ':', ')', ']', '}')
                .takeIf { it.length > 8 }
        } else {
            null
        }
    }
}

internal data class TerminalSearchHit(val row: Int, val text: String)

/**
 * Newest-first search over the emulator scrollback. Rows use external
 * coordinates: -historyRows is the oldest kept line and screenRows - 1 is the
 * bottom line of the visible screen.
 */
internal fun searchTerminalRows(
    historyRows: Int,
    screenRows: Int,
    query: String,
    limit: Int = 200,
    lineAt: (Int) -> String,
): List<TerminalSearchHit> {
    val needle = query.trim()
    if (needle.isEmpty() || screenRows <= 0 || limit <= 0) return emptyList()
    val hits = mutableListOf<TerminalSearchHit>()
    var row = screenRows - 1
    val lowest = -historyRows.coerceAtLeast(0)
    while (row >= lowest && hits.size < limit) {
        val line = runCatching { lineAt(row) }.getOrNull().orEmpty()
        if (line.contains(needle, ignoreCase = true)) {
            hits.add(TerminalSearchHit(row = row, text = line.trimEnd()))
        }
        row--
    }
    return hits
}

internal fun terminalWidthLabel(cols: Int): String = when (cols) {
    0 -> "自适应"
    else -> "${cols} 列"
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TerminalWidthSheet(
    currentCols: Int,
    onSelect: (Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val options = listOf(
        0 to "按手机屏幕实际宽度排版（适合纯命令行）",
        80 to "标准终端宽度，适合 vim / htop / 常规 TUI",
        100 to "推荐宽度，适合 Codex / Claude Code 全屏对话",
        120 to "桌面宽屏，适合宽表格与多栏 TUI",
    )
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = Color(0xFF171B24),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 18.dp, end = 18.dp, bottom = 26.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text("虚拟屏宽度", style = MaterialTheme.typography.titleMedium, color = Color(0xFFE7E9F3))
            Text(
                text = "固定虚拟列数后，双指缩放仅缩放画布而不重排文字，可彻底避免 TUI 错位",
                color = Color(0xFF98A2B3),
                fontSize = 12.sp,
                modifier = Modifier.padding(bottom = 4.dp),
            )
            options.forEach { (cols, desc) ->
                val selected = currentCols == cols
                Surface(
                    onClick = { onSelect(cols) },
                    shape = RoundedCornerShape(14.dp),
                    color = if (selected) Color(0xFF1D2433) else Color(0xFF12151E),
                    border = BorderStroke(
                        width = if (selected) 1.5.dp else 0.5.dp,
                        color = if (selected) Color(0xFF6EA8FE) else Color(0xFF232936),
                    ),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(
                                text = terminalWidthLabel(cols),
                                color = Color(0xFFE7E9F3),
                                fontWeight = FontWeight.SemiBold,
                                fontSize = 14.sp,
                            )
                            Text(
                                text = desc,
                                color = Color(0xFF98A2B3),
                                fontSize = 11.sp,
                                modifier = Modifier.padding(top = 2.dp),
                            )
                        }
                        if (selected) {
                            Icon(
                                Icons.Rounded.Check,
                                contentDescription = null,
                                tint = Color(0xFF6EA8FE),
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TerminalPaletteSheet(
    currentId: String,
    onSelect: (TerminalPalette) -> Unit,
    onDismiss: () -> Unit,
) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = Color(0xFF171B24),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 18.dp, end = 18.dp, bottom = 26.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text("终端配色", style = MaterialTheme.typography.titleMedium, color = Color(0xFFE7E9F3))
            Spacer(Modifier.height(2.dp))
            terminalPalettes.forEach { palette ->
                val selected = palette.id == currentId
                Surface(
                    onClick = { onSelect(palette) },
                    shape = RoundedCornerShape(14.dp),
                    color = palette.bgColor,
                    border = BorderStroke(
                        width = if (selected) 1.5.dp else 0.5.dp,
                        color = if (selected) Color(0xFF6EA8FE) else Color(0xFF2B3242),
                    ),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(
                                text = palette.name,
                                color = palette.fgColor,
                                fontWeight = FontWeight.SemiBold,
                                fontSize = 14.sp,
                            )
                            Row(
                                modifier = Modifier.padding(top = 6.dp),
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                listOf(1, 2, 3, 4, 5, 6).forEach { idx ->
                                    Box(
                                        Modifier
                                            .size(12.dp)
                                            .clip(CircleShape)
                                            .background(Color(palette.ansi16[idx])),
                                    )
                                }
                            }
                        }
                        if (selected) {
                            Icon(
                                Icons.Rounded.Check,
                                contentDescription = null,
                                tint = Color(0xFF6EA8FE),
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TerminalSnippetsSheet(
    snippets: List<TerminalSnippet>,
    onRun: (String) -> Unit,
    onFill: (String) -> Unit,
    onAdd: (label: String, command: String) -> Unit,
    onDelete: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    var adding by remember { mutableStateOf(false) }
    var newLabel by remember { mutableStateOf("") }
    var newCommand by remember { mutableStateOf("") }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = Color(0xFF171B24),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 18.dp, end = 18.dp, bottom = 26.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = "常用命令",
                    style = MaterialTheme.typography.titleMedium,
                    color = Color(0xFFE7E9F3),
                    modifier = Modifier.weight(1f),
                )
                TextButton(onClick = { adding = !adding }) {
                    Icon(Icons.Rounded.Add, contentDescription = null, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.width(4.dp))
                    Text(if (adding) "收起" else "新增")
                }
            }

            if (adding) {
                Surface(
                    shape = RoundedCornerShape(12.dp),
                    color = Color(0xFF11141C),
                    border = BorderStroke(0.5.dp, Color(0xFF2B3242)),
                    modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
                ) {
                    Column(
                        modifier = Modifier.padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        OutlinedTextField(
                            value = newLabel,
                            onValueChange = { newLabel = it },
                            label = { Text("名称（如 重启服务）") },
                            singleLine = true,
                            modifier = Modifier.fillMaxWidth(),
                        )
                        OutlinedTextField(
                            value = newCommand,
                            onValueChange = { newCommand = it },
                            label = { Text("命令内容") },
                            singleLine = true,
                            modifier = Modifier.fillMaxWidth(),
                        )
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                            TextButton(
                                enabled = newCommand.isNotBlank(),
                                onClick = {
                                    val cmd = newCommand.trim()
                                    val lbl = newLabel.trim().ifBlank { cmd.take(18) }
                                    onAdd(lbl, cmd)
                                    newLabel = ""
                                    newCommand = ""
                                    adding = false
                                },
                            ) {
                                Text("保存")
                            }
                        }
                    }
                }
            }

            LazyColumn(
                modifier = Modifier.fillMaxWidth().heightIn(max = 320.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                items(snippets, key = { it.id }) { item ->
                    Surface(
                        shape = RoundedCornerShape(12.dp),
                        color = Color(0xFF12151E),
                        border = BorderStroke(0.5.dp, Color(0xFF232936)),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable { onRun(item.command) }
                                .padding(start = 12.dp, end = 4.dp, top = 8.dp, bottom = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text(
                                    text = item.label,
                                    color = Color(0xFFE7E9F3),
                                    fontSize = 13.sp,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Text(
                                    text = item.command,
                                    color = Color(0xFF98A2B3),
                                    fontSize = 11.sp,
                                    fontFamily = FontFamily.Monospace,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            IconButton(onClick = { onFill(item.command) }, modifier = Modifier.size(34.dp)) {
                                Icon(
                                    Icons.Rounded.Edit,
                                    contentDescription = "填入输入框",
                                    tint = Color(0xFF98A2B3),
                                    modifier = Modifier.size(16.dp),
                                )
                            }
                            IconButton(onClick = { onRun(item.command) }, modifier = Modifier.size(34.dp)) {
                                Icon(
                                    Icons.Rounded.PlayArrow,
                                    contentDescription = "直接发送",
                                    tint = Color(0xFF6EA8FE),
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                            IconButton(onClick = { onDelete(item.id) }, modifier = Modifier.size(34.dp)) {
                                Icon(
                                    Icons.Rounded.DeleteOutline,
                                    contentDescription = "删除",
                                    tint = Color(0xFF98A2B3),
                                    modifier = Modifier.size(16.dp),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TerminalLinksSheet(
    links: List<String>,
    onDismiss: () -> Unit,
) {
    val context = LocalContext.current
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = Color(0xFF171B24),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 18.dp, end = 18.dp, bottom = 26.dp),
        ) {
            Text(
                text = "当前屏幕链接",
                style = MaterialTheme.typography.titleMedium,
                color = Color(0xFFE7E9F3),
                modifier = Modifier.padding(bottom = 10.dp),
            )
            if (links.isEmpty()) {
                Text(
                    text = "当前屏幕未识别到 http/https 链接",
                    color = Color(0xFF98A2B3),
                    fontSize = 13.sp,
                    modifier = Modifier.padding(vertical = 12.dp),
                )
            } else {
                LazyColumn(
                    modifier = Modifier.fillMaxWidth().heightIn(max = 280.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    items(links) { url ->
                        Surface(
                            shape = RoundedCornerShape(12.dp),
                            color = Color(0xFF12151E),
                            border = BorderStroke(0.5.dp, Color(0xFF232936)),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable {
                                        runCatching {
                                            context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)))
                                        }.onFailure {
                                            Toast.makeText(context, "无法打开链接", Toast.LENGTH_SHORT).show()
                                        }
                                        onDismiss()
                                    }
                                    .padding(start = 12.dp, end = 6.dp, top = 8.dp, bottom = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Icon(
                                    Icons.Rounded.Link,
                                    contentDescription = null,
                                    tint = Color(0xFF6EA8FE),
                                    modifier = Modifier.size(16.dp),
                                )
                                Text(
                                    text = url,
                                    color = Color(0xFFE7E9F3),
                                    fontSize = 12.sp,
                                    fontFamily = FontFamily.Monospace,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f).padding(horizontal = 10.dp),
                                )
                                IconButton(
                                    onClick = {
                                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
                                        cm?.setPrimaryClip(ClipData.newPlainText("url", url))
                                        Toast.makeText(context, "已复制链接", Toast.LENGTH_SHORT).show()
                                        onDismiss()
                                    },
                                    modifier = Modifier.size(34.dp),
                                ) {
                                    Icon(
                                        Icons.Rounded.ContentCopy,
                                        contentDescription = "复制链接",
                                        tint = Color(0xFF98A2B3),
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                                Icon(
                                    Icons.Rounded.OpenInBrowser,
                                    contentDescription = "浏览器打开",
                                    tint = Color(0xFF6EA8FE),
                                    modifier = Modifier.padding(end = 6.dp).size(18.dp),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TerminalSearchSheet(
    query: String,
    results: List<TerminalSearchHit>,
    onQueryChange: (String) -> Unit,
    onSelect: (TerminalSearchHit) -> Unit,
    onDismiss: () -> Unit,
) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = Color(0xFF171B24),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 18.dp, end = 18.dp, bottom = 24.dp),
        ) {
            Text(
                text = "搜索输出",
                style = MaterialTheme.typography.titleMedium,
                color = Color(0xFFE7E9F3),
            )
            Text(
                text = "支持回滚缓冲区，最多显示 200 条匹配",
                color = Color(0xFF98A2B3),
                fontSize = 12.sp,
                modifier = Modifier.padding(top = 4.dp, bottom = 12.dp),
            )
            OutlinedTextField(
                value = query,
                onValueChange = onQueryChange,
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                placeholder = { Text("输入关键字") },
                leadingIcon = {
                    Icon(
                        Icons.Rounded.Search,
                        contentDescription = null,
                        tint = Color(0xFF98A2B3),
                    )
                },
                textStyle = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace),
            )
            when {
                query.isBlank() -> Unit
                results.isEmpty() -> Text(
                    text = "没有匹配",
                    color = Color(0xFF98A2B3),
                    fontSize = 12.sp,
                    modifier = Modifier.padding(top = 10.dp),
                )
                else -> Text(
                    text = "${results.size} 处匹配，点击定位",
                    color = Color(0xFF98A2B3),
                    fontSize = 12.sp,
                    modifier = Modifier.padding(top = 10.dp),
                )
            }
            if (results.isNotEmpty()) {
                LazyColumn(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = 360.dp)
                        .padding(top = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    items(results) { hit ->
                        Surface(
                            shape = RoundedCornerShape(12.dp),
                            color = Color(0xFF12151E),
                            border = BorderStroke(0.5.dp, Color(0xFF232936)),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable { onSelect(hit) }
                                    .padding(horizontal = 12.dp, vertical = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = if (hit.row >= 0) "屏幕" else "上 ${-hit.row} 行",
                                    color = Color(0xFF6EA8FE),
                                    fontSize = 11.sp,
                                    fontFamily = FontFamily.Monospace,
                                    modifier = Modifier.width(64.dp),
                                )
                                Text(
                                    text = hit.text.trim().ifEmpty { " " },
                                    color = Color(0xFFE7E9F3),
                                    fontSize = 12.sp,
                                    fontFamily = FontFamily.Monospace,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TerminalSessionSwitcherSheet(
    api: JeexApi,
    currentSessionId: String,
    onSelect: (SessionRecord) -> Unit,
    onDismiss: () -> Unit,
) {
    var sessions by remember { mutableStateOf<List<SessionRecord>>(emptyList()) }
    var loading by remember { mutableStateOf(true) }

    LaunchedEffect(Unit) {
        sessions = runCatching {
            api.sessions().filter { it.isActive }.sortedByDescending { it.updatedAt }
        }.getOrDefault(emptyList())
        loading = false
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = Color(0xFF171B24),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 18.dp, end = 18.dp, bottom = 26.dp),
        ) {
            Text(
                text = "切换终端会话",
                style = MaterialTheme.typography.titleMedium,
                color = Color(0xFFE7E9F3),
                modifier = Modifier.padding(bottom = 10.dp),
            )
            when {
                loading -> Box(
                    Modifier.fillMaxWidth().height(100.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    CircularProgressIndicator(strokeWidth = 2.dp, modifier = Modifier.size(22.dp))
                }

                sessions.isEmpty() -> Text(
                    text = "没有其他活跃会话",
                    color = Color(0xFF98A2B3),
                    fontSize = 13.sp,
                )

                else -> LazyColumn(
                    modifier = Modifier.fillMaxWidth().heightIn(max = 300.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    items(sessions, key = { it.id }) { item ->
                        val isCurrent = item.id == currentSessionId
                        Surface(
                            onClick = {
                                onDismiss()
                                if (!isCurrent) onSelect(item)
                            },
                            shape = RoundedCornerShape(12.dp),
                            color = if (isCurrent) Color(0xFF1D2433) else Color(0xFF12151E),
                            border = BorderStroke(
                                0.5.dp,
                                if (isCurrent) Color(0xFF6EA8FE) else Color(0xFF232936),
                            ),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 11.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Icon(
                                    Icons.Rounded.Terminal,
                                    contentDescription = null,
                                    tint = if (isCurrent) Color(0xFF6EA8FE) else Color(0xFF98A2B3),
                                    modifier = Modifier.size(18.dp),
                                )
                                Column(Modifier.weight(1f).padding(horizontal = 10.dp)) {
                                    Text(
                                        text = item.name.ifBlank { item.id },
                                        color = Color(0xFFE7E9F3),
                                        fontSize = 14.sp,
                                        fontWeight = if (isCurrent) FontWeight.SemiBold else FontWeight.Normal,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Text(
                                        text = item.sessionMode.ifBlank { "tmux" },
                                        color = Color(0xFF98A2B3),
                                        fontSize = 11.sp,
                                    )
                                }
                                if (isCurrent) {
                                    Icon(
                                        Icons.Rounded.Check,
                                        contentDescription = null,
                                        tint = Color(0xFF6EA8FE),
                                        modifier = Modifier.size(18.dp),
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
