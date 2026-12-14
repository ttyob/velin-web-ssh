package app.jeex.terminal.feature.ai

import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Bundle
import android.os.Message
import android.os.Messenger
import android.os.RemoteException
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import app.jeex.terminal.MainActivity
import app.jeex.terminal.R
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.AuthKeyValue
import app.jeex.terminal.core.net.JeexApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener

private class MonitorMemoryAuthKeyValue : AuthKeyValue {
    private val strings = java.util.concurrent.ConcurrentHashMap<String, String>()
    private val booleans = java.util.concurrent.ConcurrentHashMap<String, Boolean>()
    private val floats = java.util.concurrent.ConcurrentHashMap<String, Float>()
    override fun getString(key: String, default: String): String = strings[key] ?: default
    override fun putString(key: String, value: String) { strings[key] = value }
    override fun getBoolean(key: String, default: Boolean): Boolean = booleans[key] ?: default
    override fun putBoolean(key: String, value: Boolean) { booleans[key] = value }
    override fun getFloat(key: String, default: Float): Float = floats[key] ?: default
    override fun putFloat(key: String, value: Float) { floats[key] = value }
}

/**
 * Opt-in foreground service that keeps one WebSocket to /ws/ai/tasks alive
 * while the app is in the background. Android tears ordinary sockets down as
 * soon as the activity stops, and this self-hosted server has no push
 * infrastructure, so a persistent notification is the price of learning that
 * Codex or Claude is waiting for approval.
 *
 * This is deliberately a plain foreground service: no root process, AppOps
 * changes, wake locks, boot hooks or other device-wide maintenance. START_STICKY
 * and the ongoing notification provide best-effort persistence within the
 * background limits enforced by Android and the device vendor.
 */
class AiTaskMonitorService : Service() {

    companion object {
        internal const val ACTION_START = "app.jeex.terminal.action.AI_MONITOR_START"
        private const val ACTION_STOP = "app.jeex.terminal.action.AI_MONITOR_STOP"
        private const val ACTION_MUTE = "app.jeex.terminal.action.AI_MONITOR_MUTE"
        private const val ACTION_TAILNET_PROXY = "app.jeex.terminal.action.AI_MONITOR_TAILNET_PROXY"
        private const val ACTION_RESTORE_NOTIFICATION = "app.jeex.terminal.action.AI_MONITOR_RESTORE_NOTIFICATION"
        internal const val MSG_REQUEST_STATE = 200
        internal const val MSG_VISIBILITY = 201
        internal const val MSG_AUTH = 202
        internal const val MSG_STATE = 100
        internal const val KEY_RUNNING = "running"
        private const val EXTRA_SESSION = "sessionID"
        private const val EXTRA_STATE = "state"
        private const val EXTRA_ALERT = "alert"

        private const val SERVICE_NOTIFICATION_ID = 8401
        private const val TASK_POLL_INTERVAL = 15_000L
        private const val NOTIFICATION_GUARD_INTERVAL = 5_000L
        private val stateObservers = mutableSetOf<Messenger>()
        private val observerDeaths = mutableMapOf<Messenger, IBinder.DeathRecipient>()
        @Volatile private var activeService: AiTaskMonitorService? = null

        internal fun handleControlMessage(msg: Message) {
            synchronized(stateObservers) {
                when (msg.what) {
                    MSG_REQUEST_STATE -> msg.replyTo?.let(::registerObserver)
                    MSG_VISIBILITY -> applyVisibility(msg.data)
                    MSG_AUTH -> activeService?.applyAuth(msg.data)
                }
                stateObservers.toList().forEach { observer ->
                    runCatching { observer.send(Message.obtain(null, MSG_STATE).apply { data = stateBundle() }) }
                        .onFailure { removeObserver(observer) }
                }
            }
        }

        private fun stateBundle(): Bundle = Bundle().apply {
            putBoolean(KEY_RUNNING, AiMonitorState.running.value)
            putBoolean("connected", AiMonitorState.connected.value)
            putInt("awaiting", AiMonitorState.awaiting.value)
            putInt("active", AiMonitorState.activeRunning.value)
            putString("error", AiMonitorState.error.value)
            putSerializable("states", HashMap(AiMonitorState.sessionStates.value))
        }

        private fun registerObserver(observer: Messenger) {
            val added = synchronized(stateObservers) { stateObservers.add(observer) }
            if (!added) return
            val death = IBinder.DeathRecipient { removeObserver(observer) }
            val linked = runCatching { observer.binder.linkToDeath(death, 0) }.isSuccess
            if (!linked) {
                removeObserver(observer)
                return
            }
            synchronized(stateObservers) {
                if (observer in stateObservers) observerDeaths[observer] = death
            }
        }

        private fun removeObserver(observer: Messenger) {
            val death = synchronized(stateObservers) {
                stateObservers.remove(observer)
                observerDeaths.remove(observer)
            }
            death?.let { runCatching { observer.binder.unlinkToDeath(it, 0) } }
            val noneLeft = synchronized(stateObservers) { stateObservers.isEmpty() }
            if (noneLeft) {
                AppVisibility.foreground = false
                AiVisibleSession.sessionId = null
            }
        }

        private fun applyVisibility(data: Bundle?) {
            data ?: return
            AppVisibility.foreground = data.getBoolean("foreground")
            AiVisibleSession.sessionId = data.getString("visibleSession")?.takeIf { it.isNotBlank() }
        }

        fun start(context: Context) {
            AuthStore(context).aiMonitorEnabled = true
            AiMonitorState.error.value = null
            AiMonitorProcessBridge.ensureBound(context)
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
            AiMonitorProcessBridge.release(context)
            AiMonitorState.running.value = false
            AiMonitorState.connected.value = false
            AiMonitorState.clearStates()
        }

        fun sendTestNotifications(context: Context): Result<Unit> = sendAiTestNotifications(context)

        internal fun syncTailnetProxy(context: Context, proxyAddress: String, proxyToken: String) {
            val auth = AuthStore(context)
            if (!auth.aiMonitorEnabled || !auth.loggedIn) return
            runCatching {
                ContextCompat.startForegroundService(
                    context.applicationContext,
                    Intent(context.applicationContext, AiTaskMonitorService::class.java)
                        .setAction(ACTION_TAILNET_PROXY)
                        .putExtra("tailnetProxyAddress", proxyAddress)
                        .putExtra("tailnetProxyToken", proxyToken),
                )
            }
        }
    }

    private val handler = Handler(Looper.getMainLooper())
    private val messenger = Messenger(object : Handler(Looper.getMainLooper()) {
        override fun handleMessage(msg: Message) {
            handleControlMessage(msg)
        }
    })
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val json = Json { ignoreUnknownKeys = true; isLenient = true }
    private val tasks = mutableMapOf<String, MonitorTask>()
    private val notificationState = AiTaskNotificationState()
    private val postedAlerts = mutableMapOf<String, MutableSet<AiTaskAlert>>()
    private var lastServiceText: String? = null
    private val processAuth by lazy { monitorAuthStore() }
    private val api: JeexApi by lazy { JeexApi(processAuth) }

    private var socket: WebSocket? = null
    private var connecting = false
    private var stopping = false
    private var attempt = 0
    private var receivedTaskSnapshot = false
    private var taskFrameVersion = 0L
    private var polling = false
    private var activeNetwork: Network? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    private val reconnectRunnable = Runnable {
        if (!stopping) connect()
    }

    private val pollRunnable = object : Runnable {
        override fun run() {
            if (stopping) return
            pollTaskCenter()
            handler.postDelayed(this, TASK_POLL_INTERVAL)
        }
    }

    // Some OEM task cleaners remove the foreground notification while leaving
    // :monitor alive. The old text cache then prevented it from ever returning.
    private val notificationGuardRunnable = object : Runnable {
        override fun run() {
            if (stopping) return
            val notificationPresent = runCatching {
                getSystemService(NotificationManager::class.java)
                    ?.activeNotifications
                    ?.any { it.id == SERVICE_NOTIFICATION_ID && it.packageName == packageName }
            }.getOrNull()
            if (notificationPresent == false) reassertForegroundNotification()
            handler.postDelayed(this, NOTIFICATION_GUARD_INTERVAL)
        }
    }

    // JeexApi's OkHttp client already provides protocol-level ping/pong and
    // detects dead sockets. A second application-level heartbeat adds no liveness.

    override fun onCreate() {
        super.onCreate()
        activeService = this
        stopping = false
        AiMonitorState.running.value = true
        AiMonitorState.error.value = null
        ensureAiNotificationChannels(this)
        if (!startForegroundCompat(serviceNotification("正在连接服务器…"))) {
            AiMonitorState.error.value = "系统不允许后台监控，请检查通知权限"
            disableMonitorPreference()
            shutdown()
            return
        }
        if (!aiNotificationsPermissionGranted(this)) {
            AiMonitorState.error.value = "通知权限或应用通知总开关未开启，后台提醒无法显示"
            disableMonitorPreference()
            shutdown()
            return
        }
        registerNetworkRecovery()
        scope.launch { AiMonitorState.running.collect { broadcastState() } }
        scope.launch { AiMonitorState.connected.collect { broadcastState() } }
        scope.launch { AiMonitorState.awaiting.collect { broadcastState() } }
        scope.launch { AiMonitorState.activeRunning.collect { broadcastState() } }
        scope.launch { AiMonitorState.sessionStates.collect { broadcastState() } }
        scope.launch { AiMonitorState.error.collect { broadcastState() } }
        handler.postDelayed(pollRunnable, 3_000L)
        handler.postDelayed(notificationGuardRunnable, NOTIFICATION_GUARD_INTERVAL)
    }

    override fun onBind(intent: Intent?): IBinder = messenger.binder

    private fun monitorAuthStore(): AuthStore {
        val target = AuthStore(MonitorMemoryAuthKeyValue())
        val source = AuthStore(this)
        target.serverUrl = source.serverUrl
        target.cookieJarJson = source.cookieJarJson
        target.csrfToken = source.csrfToken
        target.loggedIn = source.loggedIn
        target.lastUsername = source.lastUsername
        target.aiMonitorEnabled = source.aiMonitorEnabled
        target.aiNotifyAwaiting = source.aiNotifyAwaiting
        target.aiNotifyFinished = source.aiNotifyFinished
        target.aiNotifyInterrupted = source.aiNotifyInterrupted
        target.tailnetEnabled = source.tailnetEnabled
        target.tailnetProxyAddress = source.tailnetProxyAddress
        target.tailnetProxyToken = source.tailnetProxyToken
        return target
    }

    private fun applyAuth(data: Bundle?) {
        data ?: return
        val oldServer = processAuth.serverUrl
        val oldUser = processAuth.lastUsername
        processAuth.serverUrl = data.getString("serverUrl").orEmpty()
        processAuth.cookieJarJson = data.getString("cookies").orEmpty()
        processAuth.csrfToken = data.getString("csrf").orEmpty()
        processAuth.loggedIn = data.getBoolean("loggedIn")
        processAuth.lastUsername = data.getString("username").orEmpty()
        processAuth.aiMonitorEnabled = data.getBoolean("monitorEnabled")
        processAuth.aiNotifyAwaiting = data.getBoolean("notifyAwaiting", true)
        processAuth.aiNotifyFinished = data.getBoolean("notifyFinished", true)
        processAuth.aiNotifyInterrupted = data.getBoolean("notifyInterrupted", true)
        processAuth.tailnetEnabled = data.getBoolean("tailnetEnabled", false)
        processAuth.tailnetProxyAddress = data.getString("tailnetProxyAddress").orEmpty()
        processAuth.tailnetProxyToken = data.getString("tailnetProxyToken").orEmpty()
        if (!processAuth.aiMonitorEnabled) {
            shutdown()
            return
        }
        runCatching { api.reloadAuthState() }
        if (oldServer != processAuth.serverUrl || oldUser != processAuth.lastUsername) reconnectSocket()
    }

    private fun disableMonitorPreference() {
        processAuth.aiMonitorEnabled = false
        runCatching { AuthStore(this).aiMonitorEnabled = false }
    }

    internal fun broadcastState() {
        handleControlMessage(Message.obtain(null, MSG_REQUEST_STATE))
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_TAILNET_PROXY) {
            val proxy = intent.getStringExtra("tailnetProxyAddress").orEmpty()
            val proxyToken = intent.getStringExtra("tailnetProxyToken").orEmpty()
            val changed = processAuth.tailnetProxyAddress != proxy || processAuth.tailnetProxyToken != proxyToken
            processAuth.tailnetEnabled = proxy.isNotBlank()
            processAuth.tailnetProxyAddress = proxy
            processAuth.tailnetProxyToken = proxyToken
            if (changed && proxy.isNotBlank() && processAuth.aiMonitorEnabled && processAuth.loggedIn) {
                reconnectSocket()
                pollTaskCenter()
            }
            return START_STICKY
        }
        when (intent?.action) {
            ACTION_STOP -> {
                disableMonitorPreference()
                shutdown()
                return START_NOT_STICKY
            }
            ACTION_MUTE -> muteTask(intent)
        }
        val auth = processAuth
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
        if (intent?.action == ACTION_START || intent?.action == ACTION_RESTORE_NOTIFICATION) {
            reassertForegroundNotification()
        }
        connect()
        return START_STICKY
    }

    override fun onTaskRemoved(rootIntent: Intent?) {
        super.onTaskRemoved(rootIntent)
        if (stopping || !processAuth.aiMonitorEnabled) return
        handler.postDelayed({
            if (!stopping) reassertForegroundNotification()
        }, 300L)
    }

    override fun onDestroy() {
        if (activeService === this) activeService = null
        stopping = true
        handler.removeCallbacksAndMessages(null)
        unregisterNetworkRecovery()
        scope.cancel()
        socket?.close(1000, "service stopped")
        socket = null
        AiMonitorState.running.value = false
        AiMonitorState.connected.value = false
        NotificationManagerCompat.from(this).cancel(SERVICE_NOTIFICATION_ID)
        super.onDestroy()
    }

    private fun shutdown() {
        stopping = true
        handler.removeCallbacksAndMessages(null)
        socket?.close(1000, "service stopped")
        socket = null
        AiMonitorState.running.value = false
        AiMonitorState.connected.value = false
        AiMonitorState.clearStates()
        cancelAlerts()
        NotificationManagerCompat.from(this).cancel(SERVICE_NOTIFICATION_ID)
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    private fun cancelAlerts() {
        val manager = NotificationManagerCompat.from(this)
        postedAlerts.forEach { (sessionId, alerts) ->
            alerts.forEach { manager.cancel(aiTaskNotificationTag(sessionId, it), 0) }
        }
        postedAlerts.clear()
    }

    private fun cancelAlert(id: String) {
        val alerts = postedAlerts.remove(id) ?: return
        val manager = NotificationManagerCompat.from(this)
        alerts.forEach { manager.cancel(aiTaskNotificationTag(id, it), 0) }
    }

    private fun alertPreferences(): AiTaskAlertPreferences {
        val auth = processAuth
        return AiTaskAlertPreferences(
            awaiting = auth.aiNotifyAwaiting,
            finished = auth.aiNotifyFinished,
            interrupted = auth.aiNotifyInterrupted,
        )
    }

    private fun startForegroundCompat(notification: Notification): Boolean {
        val type = when {
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE ->
                ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q -> ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
            else -> 0
        }
        return runCatching {
            ServiceCompat.startForeground(this, SERVICE_NOTIFICATION_ID, notification, type)
        }.isSuccess
    }

    private fun reassertForegroundNotification() {
        if (stopping) return
        val text = serviceText()
        if (startForegroundCompat(serviceNotification(text))) {
            lastServiceText = text
        } else {
            AiMonitorState.error.value = "系统移除了后台通知，正在尝试恢复"
        }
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
        val restore = PendingIntent.getForegroundService(
            this,
            2,
            Intent(this, AiTaskMonitorService::class.java)
                .setData(Uri.parse("jeex://ai-monitor/restore"))
                .setAction(ACTION_RESTORE_NOTIFICATION),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Builder(this, AI_TASK_MONITOR_CHANNEL)
            .setSmallIcon(R.drawable.ic_ai_task)
            .setContentTitle("AI 后台监控")
            .setContentText(text)
            .setContentIntent(open)
            .setDeleteIntent(restore)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .addAction(0, "停止监控", stop)
            .build()
    }

    @SuppressLint("MissingPermission")
    private fun updateServiceNotification(text: String) {
        if (stopping || text == lastServiceText) return
        runCatching {
            NotificationManagerCompat.from(this).notify(SERVICE_NOTIFICATION_ID, serviceNotification(text))
            lastServiceText = text
        }
    }

    private fun registerNetworkRecovery() {
        val manager = getSystemService(ConnectivityManager::class.java) ?: return
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                handler.post {
                    val previous = activeNetwork
                    activeNetwork = network
                    if (previous != null && previous != network) reconnectSocket()
                    pollTaskCenter()
                }
            }

            override fun onLost(network: Network) {
                handler.post {
                    if (activeNetwork == network) activeNetwork = null
                    AiMonitorState.connected.value = false
                    AiMonitorState.error.value = "网络已断开，等待恢复"
                    updateServiceNotification("网络已断开，等待恢复")
                }
            }
        }
        if (runCatching { manager.registerDefaultNetworkCallback(callback) }.isSuccess) {
            networkCallback = callback
        }
    }

    private fun unregisterNetworkRecovery() {
        val callback = networkCallback ?: return
        networkCallback = null
        runCatching {
            getSystemService(ConnectivityManager::class.java)?.unregisterNetworkCallback(callback)
        }
    }

    private fun reconnectSocket() {
        if (stopping) return
        handler.removeCallbacks(reconnectRunnable)
        socket?.cancel()
        socket = null
        connecting = false
        connect()
    }

    private fun pollTaskCenter() {
        if (stopping || polling) return
        polling = true
        val requestVersion = taskFrameVersion
        scope.launch {
            try {
                val snapshot = withContext(Dispatchers.IO) { api.aiTasks().map { it.toMonitorTask() } }
                if (stopping) return@launch
                if (requestVersion == taskFrameVersion) handleTaskSnapshot(snapshot)
                AiMonitorState.connected.value = true
                AiMonitorState.error.value = null
                if (socket == null && !connecting) connect()
            } catch (failure: CancellationException) {
                throw failure
            } catch (failure: ApiException) {
                if (failure.status == 401 || failure.status == 403) {
                    disableMonitorPreference()
                    AiMonitorState.error.value = "登录已失效，后台监控已停止"
                    shutdown()
                    return@launch
                }
                if (socket == null) AiMonitorState.connected.value = false
                AiMonitorState.error.value = "任务中心网络不可用，等待恢复"
                updateServiceNotification("网络不可用，等待恢复")
            } catch (failure: Exception) {
                if (failure is CancellationException) throw failure
                if (socket == null) AiMonitorState.connected.value = false
                AiMonitorState.error.value = "任务中心网络不可用，等待恢复"
                updateServiceNotification("网络不可用，等待恢复")
            } finally {
                polling = false
            }
        }
    }

    private fun connect() {
        if (stopping || connecting || socket != null) return
        AiMonitorState.connected.value = false
        val auth = processAuth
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
                    AiMonitorState.connected.value = true
                    AiMonitorState.error.value = null
                    updateServiceNotification("已连接，等待任务状态")
                }
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                handler.post {
                    if (socket === webSocket) {
                        handleFrame(text)
                    }
                }
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                handler.post {
                    if (socket !== webSocket) return@post
                    socket = null
                    connecting = false
                    AiMonitorState.connected.value = false
                    if (stopping) return@post
                    if (response?.code == 401 || response?.code == 403) {
                        disableMonitorPreference()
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
                    AiMonitorState.connected.value = false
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
                taskFrameVersion += 1
                handleTaskSnapshot(frame.tasks)
            }
            is AiTaskFrame.Update -> {
                taskFrameVersion += 1
                val task = frame.task
                if (tasks[task.id]?.state != task.state || aiTaskAlert(task.state) == null) {
                    cancelAlert(task.id)
                }
                notificationState.observe(task)
                tasks[task.id] = task
                updateServiceNotification(serviceText())
                handleTransition(task, frame.previous)
            }
            null -> Unit
        }
    }

    private fun handleTaskSnapshot(taskList: List<MonitorTask>) {
        val next = taskList.associateBy { it.id }
        val alerts = aiTaskSnapshotAlerts(tasks, taskList, firstSnapshot = !receivedTaskSnapshot)
        postedAlerts.keys.toList().filter { id ->
            val task = next[id]
            task == null || tasks[id]?.state != task.state || aiTaskAlert(task.state) == null
        }.forEach { cancelAlert(it) }
        notificationState.retainTasks(next.keys)
        // Identical reconnect snapshots are not new activity.
        tasks.clear()
        tasks.putAll(next)
        tasks.values.forEach { notificationState.observe(it) }
        receivedTaskSnapshot = true
        updateServiceNotification(serviceText())
        alerts.forEach { handleTransition(it.task, it.previous) }
    }

    private fun handleTransition(task: MonitorTask, previous: String) {
        if (aiTaskAlert(task.state) == null) return
        if (previous == task.state) {
            // Content fingerprints suppress identical prompts, while a changed
            // approval title is a new question and should alert again.
            if (task.state == "awaiting_input") notifyAlert(task)
            return
        }
        notifyAlert(task)
    }

    @SuppressLint("MissingPermission")
    private fun notifyAlert(task: MonitorTask) {
        val alert = aiTaskAlert(task.state) ?: return
        val allowed = notificationState.shouldPost(
            task = task,
            appForeground = AppVisibility.foreground,
            visibleSessionId = AiVisibleSession.sessionId,
            preferences = alertPreferences(),
        )
        if (!allowed) return
        if (!aiTaskAlertChannelEnabled(this, alert)) {
            AiMonitorState.error.value = "通知权限或对应提醒渠道已被系统关闭"
            return
        }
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
                .putExtra(EXTRA_STATE, task.state)
                .putExtra(EXTRA_ALERT, alert.name),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val where = listOf(task.name, task.hostName).filter { it.isNotBlank() }.joinToString(" · ")
        val notification = NotificationCompat.Builder(this, aiTaskAlertChannel(alert))
            .setSmallIcon(R.drawable.ic_ai_task)
            .setContentTitle(title)
            .setContentText(body.lineSequence().filter { it.isNotBlank() }.joinToString(" · "))
            .setStyle(NotificationCompat.BigTextStyle().bigText(body.ifBlank { where }))
            .setContentIntent(open)
            .setAutoCancel(true)
            .setCategory(NotificationCompat.CATEGORY_REMINDER)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setDefaults(NotificationCompat.DEFAULT_ALL)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setGroup(AI_TASK_ALERT_GROUP)
            .addAction(0, "打开会话", open)
            .addAction(0, "静音本次", mute)
            .build()
        runCatching {
            val tag = aiTaskNotificationTag(task.id, alert)
            NotificationManagerCompat.from(this).notify(tag, 0, notification)
            postedAlerts.getOrPut(task.id) { mutableSetOf() }.add(alert)
            notificationState.markPosted(task)
            AiMonitorState.error.value = null
        }.onFailure {
            AiMonitorState.error.value = it.message ?: "发送 AI 任务提醒失败"
        }
    }

    private fun muteTask(intent: Intent) {
        val id = intent.getStringExtra(EXTRA_SESSION) ?: return
        val state = intent.getStringExtra(EXTRA_STATE) ?: return
        if (!notificationState.mute(id, state)) return
        val alert = intent.getStringExtra(EXTRA_ALERT)?.let { name ->
            runCatching { AiTaskAlert.valueOf(name) }.getOrNull()
        }
        if (alert == null) {
            cancelAlert(id)
            return
        }
        NotificationManagerCompat.from(this).cancel(aiTaskNotificationTag(id, alert), 0)
        postedAlerts[id]?.remove(alert)
        if (postedAlerts[id].isNullOrEmpty()) postedAlerts.remove(id)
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

