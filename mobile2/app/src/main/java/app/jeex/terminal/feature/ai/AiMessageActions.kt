package app.jeex.terminal.feature.ai

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Chat
import androidx.compose.material.icons.rounded.Code
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.AiMessage

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AiMessageActionDialogs(
    target: AiMessageMenuTarget?,
    rawMessage: AiMessage?,
    canRetry: Boolean,
    onDismissMenu: () -> Unit,
    onDismissRaw: () -> Unit,
    onCopy: (String) -> Unit,
    onQuote: (String) -> Unit,
    onViewRaw: (AiMessage) -> Unit,
    onRetry: (String) -> Unit,
) {
    target?.let { selected ->
        ModalBottomSheet(
            onDismissRequest = onDismissMenu,
            sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        ) {
            Column(Modifier.fillMaxWidth().padding(start = 18.dp, end = 18.dp, bottom = 24.dp)) {
                Text(
                    if (selected.message.role.equals("user", true)) "你的消息" else "AI 回复",
                    style = MaterialTheme.typography.titleMedium,
                )
                Text(
                    selected.message.content.replace('\n', ' ').take(90),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(top = 4.dp, bottom = 10.dp),
                )
                HorizontalDivider()
                MessageActionRow(Icons.Rounded.ContentCopy, "复制") {
                    onCopy(selected.message.content)
                    onDismissMenu()
                }
                MessageActionRow(Icons.AutoMirrored.Rounded.Chat, "引用到输入框") {
                    onQuote(selected.message.content)
                    onDismissMenu()
                }
                MessageActionRow(Icons.Rounded.Code, "查看原始内容") {
                    onViewRaw(selected.message)
                    onDismissMenu()
                }
                if (selected.message.role.equals("assistant", true)) {
                    MessageActionRow(
                        Icons.Rounded.Refresh, "重试上一条任务",
                        enabled = canRetry && selected.previousPrompt.isNotBlank(),
                    ) {
                        onRetry(selected.previousPrompt)
                        onDismissMenu()
                    }
                }
            }
        }
    }
    rawMessage?.let { message ->
        AlertDialog(
            onDismissRequest = onDismissRaw,
            title = { Text("原始消息内容") },
            text = {
                SelectionContainer {
                    Text(
                        message.content.ifBlank { "（空内容）" },
                        style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                        modifier = Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState()),
                    )
                }
            },
            confirmButton = { TextButton(onClick = onDismissRaw) { Text("关闭") } },
        )
    }
}

@Composable
private fun MessageActionRow(icon: ImageVector, label: String, enabled: Boolean = true, onClick: () -> Unit) {
    Surface(onClick = onClick, enabled = enabled, color = Color.Transparent, modifier = Modifier.fillMaxWidth()) {
        Row(Modifier.padding(horizontal = 4.dp, vertical = 13.dp), verticalAlignment = Alignment.CenterVertically) {
            Icon(icon, contentDescription = null, modifier = Modifier.size(19.dp))
            Text(label, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(start = 12.dp))
        }
    }
}
