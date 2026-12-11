package app.jeex.terminal.feature.ai

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AttachFile
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.VerticalAlignTop
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

@Composable
internal fun AiQueuedTasksStrip(
    tasks: List<QueuedAiTask>,
    paused: Boolean,
    onResume: () -> Unit,
    onPause: () -> Unit = {},
    onEdit: (QueuedAiTask) -> Unit,
    onRemove: (QueuedAiTask) -> Unit,
    onClearAll: () -> Unit,
    modifier: Modifier = Modifier,
) {
    if (tasks.isEmpty()) return
    val isDark = MaterialTheme.colorScheme.background.luminance() < 0.5f
    val cardBg = if (isDark) {
        MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.94f)
    } else {
        Color.White.copy(alpha = 0.96f)
    }
    val normalBorder = if (isDark) {
        MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f)
    } else {
        Color(0xFFDCDFE6)
    }

    LazyRow(
        modifier = modifier.fillMaxWidth(),
        contentPadding = PaddingValues(horizontal = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (paused) {
            item(key = "queue_resume") {
                Surface(
                    onClick = onResume,
                    shape = RoundedCornerShape(14.dp),
                    color = MaterialTheme.colorScheme.primaryContainer,
                    border = BorderStroke(
                        0.75.dp,
                        MaterialTheme.colorScheme.primary.copy(alpha = 0.45f),
                    ),
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.PlayArrow,
                            contentDescription = "继续执行队列",
                            tint = MaterialTheme.colorScheme.onPrimaryContainer,
                            modifier = Modifier.size(15.dp),
                        )
                        Text(
                            text = "继续队列",
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.Medium,
                            color = MaterialTheme.colorScheme.onPrimaryContainer,
                        )
                    }
                }
            }
        }

        if (!paused) item(key = "queue_pause") {
            Surface(onClick = onPause, shape = RoundedCornerShape(14.dp), color = cardBg) {
                Row(Modifier.padding(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Rounded.Pause, contentDescription = "暂停服务端队列", modifier = Modifier.size(15.dp))
                    Text("暂停", style = MaterialTheme.typography.labelSmall)
                }
            }
        }
        itemsIndexed(tasks, key = { _, item -> item.id }) { index, item ->
            val isNext = index == 0 && !paused
            Surface(
                onClick = { onEdit(item) },
                shape = RoundedCornerShape(14.dp),
                color = cardBg,
                shadowElevation = if (isDark) 3.dp else 2.dp,
                border = BorderStroke(
                    width = if (isNext) 1.dp else 0.75.dp,
                    color = if (isNext) {
                        MaterialTheme.colorScheme.primary.copy(alpha = 0.55f)
                    } else {
                        normalBorder
                    },
                ),
            ) {
                Row(
                    modifier = Modifier.padding(start = 7.dp, end = 4.dp, top = 5.dp, bottom = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(
                        modifier = Modifier
                            .background(
                                color = if (isNext) {
                                    MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
                                } else {
                                    MaterialTheme.colorScheme.onSurface.copy(alpha = 0.08f)
                                },
                                shape = RoundedCornerShape(6.dp),
                            )
                            .padding(horizontal = 5.dp, vertical = 1.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = "#${index + 1}",
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.sp),
                            fontWeight = FontWeight.SemiBold,
                            color = if (isNext) {
                                MaterialTheme.colorScheme.primary
                            } else {
                                MaterialTheme.colorScheme.onSurfaceVariant
                            },
                        )
                    }
                    Spacer(Modifier.width(6.dp))
                    Text(
                        text = when(item.status) { "submitting" -> "待提交 · " ; "dispatching" -> "投递中 · "; "unknown" -> "待核对 · "; "failed" -> "失败 · "; "failed_local" -> "未提交 · "; else -> "" } + item.previewLabel(),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.widthIn(max = 164.dp),
                    )
                    if (item.attachments.isNotEmpty()) {
                        Spacer(Modifier.width(4.dp))
                        Icon(
                            imageVector = Icons.Rounded.AttachFile,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.size(12.dp),
                        )
                        Text(
                            text = "${item.attachments.size}",
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.sp),
                            color = MaterialTheme.colorScheme.primary,
                        )
                    }
                    Box(
                        contentAlignment = Alignment.Center,
                        modifier = Modifier
                            .padding(start = 4.dp)
                            .size(22.dp)
                            .clickable(enabled = item.status != "dispatching" && item.status != "submitting") { onRemove(item) },
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Close,
                            contentDescription = "移出队列",
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.size(13.dp),
                        )
                    }
                }
            }
        }

        if (tasks.size >= 2) {
            item(key = "queue_clear_all") {
                Surface(
                    onClick = onClearAll,
                    shape = RoundedCornerShape(14.dp),
                    color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.8f),
                ) {
                    Text(
                        text = "清空",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 9.dp, vertical = 6.dp),
                    )
                }
            }
        }
    }
}

@Composable
internal fun AiQueuedTaskEditDialog(
    task: QueuedAiTask,
    index: Int,
    canSendNow: Boolean,
    onDismiss: () -> Unit,
    onSave: (String) -> Unit,
    onMoveToFront: () -> Unit,
    onSendNow: (String) -> Unit,
    onDelete: () -> Unit,
) {
    var text by remember(task.id) { mutableStateOf(task.text) }
    val valid = text.isNotBlank() || task.attachments.isNotEmpty()

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("队列任务 #${index + 1}") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                if (task.status == "unknown") Text("投递结果未确认，任务可能已发送。请核对终端后删除此记录，不会自动重发。", color = MaterialTheme.colorScheme.error)
                if (task.error.isNotBlank()) Text(task.error, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
                OutlinedTextField(
                    value = text,
                    enabled = task.status in setOf("queued", "failed", "failed_local"),
                    onValueChange = { text = it },
                    label = { Text("任务内容") },
                    minLines = 2,
                    maxLines = 5,
                    modifier = Modifier.fillMaxWidth(),
                )
                if (task.attachments.isNotEmpty()) {
                    Text(
                        text = "附带 ${task.attachments.size} 个已上传附件：" +
                            task.attachments.joinToString("、") { it.label },
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (index > 0 || canSendNow) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        if (index > 0 && task.status == "queued") {
                            OutlinedButton(
                                onClick = onMoveToFront,
                                shape = RoundedCornerShape(10.dp),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                            ) {
                                Icon(
                                    Icons.Rounded.VerticalAlignTop,
                                    contentDescription = null,
                                    modifier = Modifier.size(15.dp),
                                )
                                Spacer(Modifier.width(4.dp))
                                Text("移到队头", style = MaterialTheme.typography.labelMedium)
                            }
                        }
                        if (canSendNow) {
                            OutlinedButton(
                                onClick = { if (valid) onSendNow(text) },
                                enabled = valid && (task.status in setOf("queued", "failed", "failed_local")),
                                shape = RoundedCornerShape(10.dp),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                            ) {
                                Text("立即发送", style = MaterialTheme.typography.labelMedium)
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                TextButton(onClick = onDelete) {
                    Text("删除", color = MaterialTheme.colorScheme.error)
                }
                Button(
                    onClick = { onSave(text) },
                    enabled = valid && (task.status in setOf("queued", "failed", "failed_local")),
                ) {
                    Text("保存")
                }
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text("取消")
            }
        },
    )
}
