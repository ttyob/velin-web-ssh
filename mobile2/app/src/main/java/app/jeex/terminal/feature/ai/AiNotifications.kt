package app.jeex.terminal.feature.ai

import android.Manifest
import android.annotation.SuppressLint
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.media.RingtoneManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import app.jeex.terminal.MainActivity
import app.jeex.terminal.R

internal const val AI_TASK_MONITOR_CHANNEL = "ai_task_monitor"
internal const val AI_TASK_CONFIRM_CHANNEL = "ai_task_confirm_v2"
internal const val AI_TASK_COMPLETE_CHANNEL = "ai_task_complete_v2"
internal const val AI_TASK_INTERRUPTED_CHANNEL = "ai_task_interrupted_v2"
internal const val AI_TASK_ALERT_GROUP = "jeex-ai-task-alerts"

internal fun ensureAiNotificationChannels(context: Context) {
    val manager = context.getSystemService(NotificationManager::class.java) ?: return
    manager.createNotificationChannel(
        NotificationChannel(
            AI_TASK_MONITOR_CHANNEL,
            "AI 后台监控",
            NotificationManager.IMPORTANCE_LOW,
        ).apply {
            description = "保持远程连接进程与服务器任务状态连接"
            setShowBadge(false)
        },
    )
    val sound = RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION)
    val audio = AudioAttributes.Builder()
        .setUsage(AudioAttributes.USAGE_NOTIFICATION)
        .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
        .build()
    listOf(
        Triple(AI_TASK_CONFIRM_CHANNEL, "AI 等待确认提醒", "Codex、Claude 或 agy 等待批准时提醒"),
        Triple(AI_TASK_COMPLETE_CHANNEL, "AI 任务完成提醒", "AI 任务执行完成时提醒"),
        Triple(AI_TASK_INTERRUPTED_CHANNEL, "AI 会话中断提醒", "CLI 退出、终端断开或任务中断时提醒"),
    ).forEach { (id, name, description) ->
        manager.createNotificationChannel(
            NotificationChannel(id, name, NotificationManager.IMPORTANCE_HIGH).apply {
                this.description = description
                enableVibration(true)
                vibrationPattern = longArrayOf(0, 220, 120, 220)
                enableLights(true)
                setSound(sound, audio)
                lockscreenVisibility = android.app.Notification.VISIBILITY_PRIVATE
            },
        )
    }
}

internal fun aiTaskAlertChannel(alert: AiTaskAlert): String = when (alert) {
    AiTaskAlert.AWAITING -> AI_TASK_CONFIRM_CHANNEL
    AiTaskAlert.FINISHED -> AI_TASK_COMPLETE_CHANNEL
    AiTaskAlert.EXITED -> AI_TASK_INTERRUPTED_CHANNEL
}

internal fun aiTaskNotificationTag(sessionId: String, alert: AiTaskAlert): String =
    "jeex-ai-${alert.name.lowercase()}-$sessionId"

internal fun aiNotificationsPermissionGranted(context: Context): Boolean {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
        ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
        PackageManager.PERMISSION_GRANTED
    ) {
        return false
    }
    return NotificationManagerCompat.from(context).areNotificationsEnabled()
}

internal fun aiTaskAlertChannelEnabled(context: Context, alert: AiTaskAlert): Boolean {
    if (!aiNotificationsPermissionGranted(context)) return false
    val manager = context.getSystemService(NotificationManager::class.java) ?: return false
    val channel = manager.getNotificationChannel(aiTaskAlertChannel(alert)) ?: return false
    return channel.importance != NotificationManager.IMPORTANCE_NONE
}

@SuppressLint("MissingPermission")
internal fun sendAiTestNotifications(context: Context): Result<Unit> = runCatching {
    check(aiNotificationsPermissionGranted(context)) { "没有通知权限或系统已关闭应用通知" }
    ensureAiNotificationChannels(context)
    val blocked = AiTaskAlert.entries.firstOrNull { !aiTaskAlertChannelEnabled(context, it) }
    if (blocked != null) {
        val name = when (blocked) {
            AiTaskAlert.AWAITING -> "等待确认"
            AiTaskAlert.FINISHED -> "任务完成"
            AiTaskAlert.EXITED -> "会话中断"
        }
        error("${name}提醒渠道已被系统关闭")
    }
    val open = PendingIntent.getActivity(
        context,
        9101,
        Intent(context, MainActivity::class.java).addFlags(
            Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP,
        ),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
    )
    val samples = mapOf(
        AiTaskAlert.AWAITING to ("Codex · 等待确认" to "这是一条等待确认提醒测试"),
        AiTaskAlert.FINISHED to ("Codex · 任务完成" to "这是一条任务完成提醒测试"),
        AiTaskAlert.EXITED to ("Codex · 会话中断" to "这是一条会话中断提醒测试"),
    )
    samples.forEach { (alert, text) ->
        val notification = NotificationCompat.Builder(context, aiTaskAlertChannel(alert))
            .setSmallIcon(R.drawable.ic_ai_task)
            .setContentTitle(text.first)
            .setContentText(text.second)
            .setContentIntent(open)
            .setAutoCancel(true)
            .setCategory(NotificationCompat.CATEGORY_REMINDER)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setDefaults(NotificationCompat.DEFAULT_ALL)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setGroup(AI_TASK_ALERT_GROUP)
            .build()
        NotificationManagerCompat.from(context).notify(
            aiTaskNotificationTag("test", alert), 0, notification,
        )
    }
}
