package app.jeex.terminal.feature.ai

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.SystemClock
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import app.jeex.terminal.MainActivity
import app.jeex.terminal.R
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi
import kotlinx.serialization.json.Json
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener

/**
 * Opt-in foreground service that keeps one WebSocket to /ws/ai/tasks alive
 * while the app is in the background. Android tears ordinary sockets down as
 * soon as the activity stops, and this self-hosted server has no push
 * infrastructure, so a persistent notification is the price of learning that
 * Codex or Claude is waiting for approval.
 *
 * It stops itself after 30 minutes without a running task or a transition, and
 * never starts unless the user flipped the switch in Settings.
 */
class AiTaskMonitorService : Service() {

    companion object {
        private const val ACTION_START = "app.jeex.terminal.action.AI_MONITOR_START"
        private const val ACTION_STOP = "app.jeex.terminal.action.AI_MONITOR_STOP"
        private const val ACTION_MUTE = "app.jeex.terminal.action.AI_MONITOR_MUTE"
        private const val EXTRA_SESSION = "sessionID"
        private const val EXTRA_STATE = "state"

        private const val SERVICE_CHANNEL = "ai_task_monitor"
        private const val ALERT_CHANNEL = "ai_task_alerts"
        private const val SERVICE_NOTIFICATION_ID = 8401
        private const val BACKGROUND_IDLE_LIMIT = 30 * 60 * 1000L
        private const val IDLE_TICK = 60_000L

        fun start(context: Context) {
            AuthStore(context).aiMonitorEnabled = true
            AiMonitorState.error.value = null
            val intent = Intent(context, AiTaskMonitorService::class.java).setAction(ACTION_START)
            runCatching { ContextCompat.startForegroundService(context, intent) }
                .onFailure {
                    AuthStore(context).aiMonitorEnabled = false
                    AiMonitorState.error.value = it.message ?: "无法启动后台监控"
                }
        }

        fun stop(context: Context) {
            AuthStore(context).aiMonitorEnabled = false
            AiMonitorState.error.value = null
            context.stopService(Intent(context, AiTaskMonitorService::class.java))
            AiMonitorState.running.value = false
            AiMonitorState.clearStates()
        }
    }

    private val handler = Handler(Looper.getMainLooper())
    private val json = Json { ignoreUnknownKeys = true; isLenient = true }
    private val tasks = mutableMapOf<String, MonitorTask>()
    private val notificationState = AiTaskNotificationState()
    private val postedAlerts = mutableSetOf<String>()
    private var lastServiceText: String? = null
    private val api: JeexApi by lazy { JeexApi(AuthStore(this)) }

    private var socket: WebSocket? = null
    private var connecting = false
    private var stopping = false
    private var attempt = 0
    private var lastEventAt = 0L
    private var backgroundSince = 0L

    private val reconnectRunnable = Runnable {
        if (!stopping) connect()
    }

    // JeexApi's OkHttp client already provides protocol-level ping/pong and
    // detects dead sockets. A second application-level heartbeat adds no liveness.

    private val idleRunnable = object : Runnable {
        override fun run() {
            if (stopping) return
            val now = SystemClock.elapsedRealtime()
            if (AppVisibility.foreground) {
                backgroundSince = 0L
            } else {
                if (backgroundSince == 0L) backgroundSince = now
                // A live turn is exactly what the monitor exists for; only stop
                // when nothing runs and no transition happened for 30 minutes.
                val active = tasks.values.any {
                    it.state == "running" || it.state == "awaiting_input" || it.state == "pending"
                }
                val anchor = maxOf(backgroundSince, lastEventAt)
                if (!active && now - anchor >= BACKGROUND_IDLE_LIMIT) {
                    AuthStore(this@AiTaskMonitorService).aiMonitorEnabled = false
                    AiMonitorState.error.value = "后台 30 分钟没有任务活动，监控已自动停止"
                    shutdown()
                    return
                }
            }
            handler.postDelayed(this, IDLE_TICK)
        }
    }

    override fun onCreate() {
        super.onCreate()
        stopping = false
        AiMonitorState.running.value = true
        AiMonitorState.error.value = null
        lastEventAt = SystemClock.elapsedRealtime()
        createChannels()
        if (!startForegroundCompat(serviceNotification("正在连接服务器…"))) {
            AiMonitorState.error.value = "系统不允许后台监控，请检查通知权限"
            AuthStore(this).aiMonitorEnabled = false
            shutdown()
            return
        }
        handler.postDelayed(idleRunnable, IDLE_TICK)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                AuthStore(this).aiMonitorEnabled = false
                shutdown()
                return START_NOT_STICKY
            }
            ACTION_MUTE -> muteTask(intent)
        }
        val auth = AuthStore(this)
        if (!auth.aiMonitorEnabled) {
            shutdown()
            return START_NOT_STICKY
        }
        if (auth.serverUrl.isBlank() || !auth.loggedIn) {
            auth.aiMonitorEnabled = false
            AiMonitorState.error.value = "请先登录服务器再开启后台监控"
            shutdown()
            return START_NOT_STICKY
        }
        connect()
        return START_STICKY
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        stopping = true
        handler.removeCallbacksAndMessages(null)
        socket?.close(1000, "service stopped")
        socket = null
        AiMonitorState.running.value = false
        cancelAlerts()
        NotificationManagerCompat.from(this).cancel(SERVICE_NOTIFICATION_ID)
        super.onDestroy()
    }

    /**
     * Android 15 caps dataSync foreground services at six hours. Ending
     * cleanly beats letting the system kill the process mid-alert.
     */
    override fun onTimeout(startId: Int, fgsType: Int) {
        AiMonitorState.error.value = "系统限制了后台运行时长，监控已停止"
        AuthStore(this).aiMonitorEnabled = false
        shutdown()
    }

    private fun shutdown() {
        stopping = true
        handler.removeCallbacksAndMessages(null)
        socket?.close(1000, "service stopped")
        socket = null
        AiMonitorState.running.value = false
        AiMonitorState.clearStates()
        cancelAlerts()
        NotificationManagerCompat.from(this).cancel(SERVICE_NOTIFICATION_ID)
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    private fun cancelAlerts() {
        val manager = NotificationManagerCompat.from(this)
        postedAlerts.forEach { manager.cancel(it, 0) }
        postedAlerts.clear()
    }

    private fun cancelAlert(id: String) {
        if (postedAlerts.remove(id)) NotificationManagerCompat.from(this).cancel(id, 0)
    }

    private fun createChannels() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val manager = getSystemService(NotificationManager::class.java) ?: return
        manager.createNotificationChannel(
            NotificationChannel(SERVICE_CHANNEL, "AI 后台监控", NotificationManager.IMPORTANCE_LOW).apply {
                description = "保持与服务器的任务状态连接"
                setShowBadge(false)
            },
        )
        manager.createNotificationChannel(
            NotificationChannel(ALERT_CHANNEL, "AI 任务提醒", NotificationManager.IMPORTANCE_HIGH).apply {
                description = "Codex、Claude 或 agy 等待确认或完成任务"
                enableVibration(true)
            },
        )
    }

    private fun startForegroundCompat(notification: Notification): Boolean {
        val type = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
        } else {
            0
        }
        return runCatching {
            ServiceCompat.startForeground(this, SERVICE_NOTIFICATION_ID, notification, type)
        }.isSuccess
    }

    private fun serviceNotification(text: String): Notification {
        val open = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java).addFlags(
                Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP,
            ),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val stop = PendingIntent.getService(
            this,
            1,
            Intent(this, AiTaskMonitorService::class.java).setAction(ACTION_STOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Builder(this, SERVICE_CHANNEL)
            .setSmallIcon(R.drawable.ic_ai_task)
            .setContentTitle("AI 后台监控")
            .setContentText(text)
            .setContentIntent(open)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .addAction(0, "停止监控", stop)
            .build()
    }

    private fun updateServiceNotification(text: String) {
        if (stopping || text == lastServiceText) return
        runCatching {
            NotificationManagerCompat.from(this).notify(SERVICE_NOTIFICATION_ID, serviceNotification(text))
            lastServiceText = text
        }
    }

    private fun connect() {
        if (stopping || connecting || socket != null) return
        val auth = AuthStore(this)
        if (!auth.aiMonitorEnabled) {
            shutdown()
            return
        }
        handler.removeCallbacks(reconnectRunnable)
        connecting = true
        val listener = object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                handler.post {
                    if (stopping || socket !== webSocket) {
                        webSocket.close(1000, "service stopped")
                        return@post
                    }
                    socket = webSocket
                    connecting = false
                    attempt = 0
                    AiMonitorState.error.value = null
                    updateServiceNotification("已连接，等待任务状态")
                }
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                handler.post { if (socket === webSocket) handleFrame(text) }
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                handler.post {
                    if (socket !== webSocket) return@post
                    socket = null
                    connecting = false
                    if (stopping) return@post
                    if (response?.code == 401 || response?.code == 403) {
                        AuthStore(this@AiTaskMonitorService).aiMonitorEnabled = false
                        AiMonitorState.error.value = "登录已失效，后台监控已停止"
                        shutdown()
                        return@post
                    }
                    scheduleReconnect()
                }
            }

            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(code, reason)
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                handler.post {
                    if (socket !== webSocket) return@post
                    socket = null
                    connecting = false
                    if (!stopping) scheduleReconnect()
                }
            }
        }
        val opened = runCatching { api.openWebSocket("/ws/ai/tasks", listener) }
            .onFailure {
                connecting = false
                AiMonitorState.error.value = it.message ?: "无法连接任务中心"
                scheduleReconnect()
            }
            .getOrNull()
        if (opened != null) socket = opened
    }

    private fun scheduleReconnect() {
        if (stopping) return
        val delay = (2_000L shl attempt.coerceIn(0, 5)).coerceAtMost(60_000L)
        attempt += 1
        updateServiceNotification("连接中断，${delay / 1000} 秒后重试")
        handler.removeCallbacks(reconnectRunnable)
        handler.postDelayed(reconnectRunnable, delay)
    }

    private fun handleFrame(text: String) {
        if (stopping) return
        when (val frame = parseAiTaskFrame(json, text)) {
            is AiTaskFrame.Snapshot -> {
                val next = frame.tasks.associateBy { it.id }
                postedAlerts.toList().filter { id ->
                    val task = next[id]
                    task == null || tasks[id]?.state != task.state || aiTaskAlert(task.state) == null
                }.forEach { cancelAlert(it) }
                notificationState.retainTasks(next.keys)
                // Identical reconnect snapshots are not new activity.
                if (tasks != next) lastEventAt = SystemClock.elapsedRealtime()
                tasks.clear()
                tasks.putAll(next)
                tasks.values.forEach { notificationState.observe(it) }
                updateServiceNotification(serviceText())
                // A task already waiting when the monitor starts is still worth
                // one alert; old completions are not.
                tasks.values.filter { it.state == "awaiting_input" }
                    .forEach { notifyAlert(it) }
            }
            is AiTaskFrame.Update -> {
                val task = frame.task
                if (tasks[task.id]?.state != task.state || aiTaskAlert(task.state) == null) {
                    cancelAlert(task.id)
                }
                notificationState.observe(task)
                if (tasks[task.id] != task) lastEventAt = SystemClock.elapsedRealtime()
                tasks[task.id] = task
                updateServiceNotification(serviceText())
                handleTransition(task, frame.previous)
            }
            null -> Unit
        }
    }

    private fun handleTransition(task: MonitorTask, previous: String) {
        if (aiTaskAlert(task.state) == null) return
        if (previous == task.state) {
            // Same state with a new approval prompt: refresh silently rather
            // than buzzing twice for one question.
            if (task.state == "awaiting_input") notifyAlert(task)
            return
        }
        notifyAlert(task)
    }

    private fun notifyAlert(task: MonitorTask) {
        val allowed = notificationState.shouldPost(
            task = task,
            appForeground = AppVisibility.foreground,
            visibleSessionId = AiVisibleSession.sessionId,
        )
        if (!allowed) return
        val title = aiTaskAlertTitle(task)
        val body = aiTaskAlertBody(task)
        val open = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java)
                .setData(taskIntentUri(task.id, "open"))
                .putExtra(AiTaskNavigation.EXTRA_SESSION, task.id)
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val mute = PendingIntent.getService(
            this,
            0,
            Intent(this, AiTaskMonitorService::class.java)
                .setData(taskIntentUri(task.id, "mute/${task.state}"))
                .setAction(ACTION_MUTE)
                .putExtra(EXTRA_SESSION, task.id)
                .putExtra(EXTRA_STATE, task.state),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val where = listOf(task.name, task.hostName).filter { it.isNotBlank() }.joinToString(" · ")
        val notification = NotificationCompat.Builder(this, ALERT_CHANNEL)
            .setSmallIcon(R.drawable.ic_ai_task)
            .setContentTitle(title)
            .setContentText(body.lineSequence().filter { it.isNotBlank() }.joinToString(" · "))
            .setStyle(NotificationCompat.BigTextStyle().bigText(body.ifBlank { where }))
            .setContentIntent(open)
            .setAutoCancel(true)
            .setOnlyAlertOnce(true)
            .setCategory(NotificationCompat.CATEGORY_REMINDER)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .addAction(0, "打开会话", open)
            .addAction(0, "静音本次", mute)
            .build()
        runCatching {
            NotificationManagerCompat.from(this).notify(task.id, 0, notification)
            postedAlerts.add(task.id)
            notificationState.markPosted(task)
        }
    }

    private fun muteTask(intent: Intent) {
        val id = intent.getStringExtra(EXTRA_SESSION) ?: return
        val state = intent.getStringExtra(EXTRA_STATE) ?: return
        if (notificationState.mute(id, state)) cancelAlert(id)
    }

    private fun serviceText(): String {
        val stateMap = tasks.mapValues { it.value.state }
        AiMonitorState.updateStates(stateMap)
        val awaiting = stateMap.values.count { it == "awaiting_input" }
        return when {
            awaiting > 0 -> "${awaiting} 个会话等待确认"
            tasks.isNotEmpty() -> "监控 ${tasks.size} 个会话"
            else -> "已连接，等待任务状态"
        }
    }

    // Extras are not part of PendingIntent identity. Use the complete session
    // ID in encoded URI segments so even hash-colliding IDs open their own task.
    private fun taskIntentUri(sessionId: String, action: String): Uri = Uri.Builder()
        .scheme("jeex-ai-task")
        .authority("notification")
        .appendPath(sessionId)
        .appendPath(action)
        .build()
}

