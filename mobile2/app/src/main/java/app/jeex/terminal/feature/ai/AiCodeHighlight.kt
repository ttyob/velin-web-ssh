package app.jeex.terminal.feature.ai

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties

private val codeKeywords = setOf(
    "fun", "val", "var", "class", "object", "interface", "data", "sealed", "enum", "override", "private", "public",
    "internal", "protected", "return", "if", "else", "when", "for", "while", "do", "try", "catch", "finally",
    "throw", "import", "package", "suspend", "companion", "true", "false", "null", "this", "super", "in", "is", "as",
    "func", "type", "struct", "map", "chan", "go", "defer", "select", "case", "default", "switch", "range", "const",
    "def", "lambda", "async", "await", "yield", "from", "with", "pass", "None", "True", "False", "and", "or", "not",
    "function", "let", "export", "new", "typeof", "undefined", "extends", "implements", "static", "final", "void",
    "SELECT", "FROM", "WHERE", "INSERT", "UPDATE", "DELETE", "JOIN", "ORDER", "GROUP", "BY", "LIMIT", "CREATE", "TABLE",
    "select", "from", "where", "insert", "update", "delete", "join", "order", "group", "by", "limit", "create", "table",
)

private val tokenRegex = Regex(
    """(//[^\n]*|#[^\n]*|/\*[\s\S]*?\*/|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`[^`]*`|\b\d+(?:\.\d+)?\b|\b[A-Za-z_][A-Za-z0-9_]*\b)""",
)

internal fun highlightCodeBlock(code: String, language: String, isDark: Boolean): AnnotatedString {
    val lang = language.trim().lowercase()
    val kwColor = if (isDark) Color(0xFFC792EA) else Color(0xFF7C3AED)
    val strColor = if (isDark) Color(0xFFC3E88D) else Color(0xFF15803D)
    val numColor = if (isDark) Color(0xFFF78C6C) else Color(0xFFC2410C)
    val commentColor = if (isDark) Color(0xFF7F8C98) else Color(0xFF6B7280)
    val diffAddColor = if (isDark) Color(0xFF86EFAC) else Color(0xFF15803D)
    val diffDelColor = if (isDark) Color(0xFFFCA5A5) else Color(0xFFB91C1C)
    val diffHunkColor = if (isDark) Color(0xFF93C5FD) else Color(0xFF1D4ED8)

    if (lang == "diff" || lang == "patch") {
        return buildAnnotatedString {
            val lines = code.split('\n')
            lines.forEachIndexed { idx, line ->
                val start = length
                append(line)
                val end = length
                when {
                    line.startsWith("+++") || line.startsWith("---") || line.startsWith("@@") ->
                        addStyle(SpanStyle(color = diffHunkColor, fontWeight = FontWeight.Medium), start, end)
                    line.startsWith("+") ->
                        addStyle(SpanStyle(color = diffAddColor), start, end)
                    line.startsWith("-") ->
                        addStyle(SpanStyle(color = diffDelColor), start, end)
                }
                if (idx < lines.lastIndex) append('\n')
            }
        }
    }

    // Bound highlighting to 12 KB so huge pastes stay instant on mobile.
    if (code.length > 12_000) return AnnotatedString(code)

    return buildAnnotatedString {
        append(code)
        tokenRegex.findAll(code).forEach { m ->
            val token = m.value
            val style = when {
                token.startsWith("//") || token.startsWith("/*") ||
                    (token.startsWith("#") && lang in setOf("sh", "bash", "zsh", "shell", "py", "python", "yaml", "yml", "toml", "conf", "dockerfile", "")) ->
                    SpanStyle(color = commentColor)
                token.startsWith("\"") || token.startsWith("'") || token.startsWith("`") ->
                    SpanStyle(color = strColor)
                token.first().isDigit() ->
                    SpanStyle(color = numColor)
                token in codeKeywords ->
                    SpanStyle(color = kwColor, fontWeight = FontWeight.Medium)
                else -> null
            }
            if (style != null) {
                addStyle(style, m.range.first, m.range.last + 1)
            }
        }
    }
}

@Composable
internal fun FullScreenCodeDialog(
    language: String,
    code: String,
    onCopy: () -> Unit,
    onDismiss: () -> Unit,
) {
    val isDark = MaterialTheme.colorScheme.background.luminance() < 0.5f
    val highlighted = remember(code, language, isDark) {
        highlightCodeBlock(code, language, isDark)
    }
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            color = MaterialTheme.colorScheme.surface,
            modifier = Modifier.fillMaxSize().statusBarsPadding(),
        ) {
            Column(Modifier.fillMaxSize()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(MaterialTheme.colorScheme.surfaceContainer)
                        .padding(horizontal = 8.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(onClick = onDismiss) {
                        Icon(Icons.Rounded.Close, contentDescription = "关闭")
                    }
                    Text(
                        text = language.ifBlank { "code" },
                        style = MaterialTheme.typography.titleSmall,
                        fontFamily = FontFamily.Monospace,
                        modifier = Modifier.weight(1f),
                    )
                    TextButton(onClick = onCopy) {
                        Icon(Icons.Rounded.ContentCopy, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(4.dp))
                        Text("复制")
                    }
                }
                HorizontalDivider(thickness = 0.5.dp, color = MaterialTheme.colorScheme.outlineVariant)
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .verticalScroll(rememberScrollState())
                        .horizontalScroll(rememberScrollState())
                        .padding(14.dp),
                ) {
                    SelectionContainer {
                        Text(
                            text = highlighted,
                            fontFamily = FontFamily.Monospace,
                            fontSize = 12.5.sp,
                            lineHeight = 19.sp,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                    }
                }
            }
        }
    }
}

internal data class AiSlashCommand(val command: String, val desc: String)

internal fun slashCommandsForCli(cli: String): List<AiSlashCommand> = when (cli.lowercase()) {
    "codex" -> listOf(
        AiSlashCommand("/compact", "压缩上下文"),
        AiSlashCommand("/model", "切换模型"),
        AiSlashCommand("/status", "查看会话状态"),
        AiSlashCommand("/diff", "查看当前变更"),
        AiSlashCommand("/new", "开始新对话"),
    )
    "claude" -> listOf(
        AiSlashCommand("/compact", "压缩上下文"),
        AiSlashCommand("/clear", "清空上下文"),
        AiSlashCommand("/model", "切换模型"),
        AiSlashCommand("/cost", "查看费用统计"),
        AiSlashCommand("/status", "查看会话状态"),
    )
    "agy", "antigravity" -> listOf(
        AiSlashCommand("/compact", "压缩上下文"),
        AiSlashCommand("/plan", "制定执行计划"),
        AiSlashCommand("/grill-me", "交互式对齐方案"),
        AiSlashCommand("/goal", "深度执行模式"),
    )
    else -> listOf(
        AiSlashCommand("/compact", "压缩上下文"),
        AiSlashCommand("/clear", "清空对话"),
        AiSlashCommand("/help", "查看帮助"),
    )
}
