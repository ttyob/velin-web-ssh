package app.jeex.terminal.feature.network

import android.app.Notification
import android.app.NotificationChannel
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
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import app.jeex.terminal.MainActivity
import app.jeex.terminal.R
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.feature.ai.AiMonitorProcessBridge
import app.jeex.terminal.feature.ai.AiTaskMonitorService
import java.io.File
import java.security.SecureRandom
import java.security.MessageDigest
import java.util.Base64
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import tsnetbridge.Node
import tsnetbridge.Tsnetbridge
import org.json.JSONArray
import org.json.JSONObject

class TailnetService : Service() {
    companion object {
        internal const val ACTION_START = "app.jeex.terminal.action.TAILNET_START"
        internal const val ACTION_RESTART = "app.jeex.terminal.action.TAILNET_RESTART"
        internal const val ACTION_STOP = "app.jeex.terminal.action.TAILNET_STOP"
        private const val CHANNEL = "tailnet_connection"
        private const val NOTIFICATION_ID = 8451
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val generation = AtomicLong(0)
    private val lifecycleMutex = Mutex()
    private var startJob: Job? = null
    private var node: Node? = null
    private var fingerprint = ""
    private var activeNetwork: Network? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    override fun onCreate() {
        super.onCreate()
        createChannel()
        startForeground("正在准备 Tailnet")
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            AuthStore(this).tailnetEnabled = false
            shutdown()
            stopSelf()
            return START_NOT_STICKY
        }
        val auth = AuthStore(this)
        val tailnet = auth.activeTailnetProfile()
        if (!tailnet.enabled) {
            shutdown()
            stopSelf()
            return START_NOT_STICKY
        }
        startForeground("正在连接 Tailnet")
        val requestedFingerprint = listOf(
            auth.activeServerId(),
            tailnet.hostname,
            tailnet.controlURL,
            tailnet.authKey,
        ).joinToString("\u0000")
        if (intent?.action != ACTION_RESTART && requestedFingerprint == fingerprint && startJob?.isActive == true) {
            return START_STICKY
        }
        startJob?.cancel()
        val request = generation.incrementAndGet()
        val serverId = auth.activeServerId()
        fingerprint = requestedFingerprint
        startJob = scope.launch {
            // A cancelled JNI call can still be running. Serialize even rapid
            // switches/retries until the previous native operation returns.
            lifecycleMutex.withLock {
                if (request != generation.get()) return@launch
                closeNode(auth)
                TailnetRuntime.starting(serverId)
                var created: Node? = null
                try {
                    val networkKey = listOf(tailnet.controlURL, tailnet.hostname)
                        .joinToString("\u0000")
                        .sha256()
                        .take(20)
                    val stateDir = File(noBackupFilesDir, "tailnet/$networkKey").apply { mkdirs() }
                    val bootstrap = networkPayload(null)
                    Tsnetbridge.setAndroidNetwork(bootstrap.first, bootstrap.second)
                    val started = Tsnetbridge.start(
                        stateDir.absolutePath,
                        tailnet.hostname.ifBlank { "jeex-android" },
                        tailnet.controlURL,
                        tailnet.authKey,
                    )
                    created = started
                    if (request != generation.get() || !auth.activeTailnetProfile().enabled) {
                        started.close()
                        return@launch
                    }
                    val proxyToken = ByteArray(32).also(SecureRandom()::nextBytes).base64Url()
                    val proxy = started.startProxy(proxyToken)
                    node = started
                    auth.tailnetProxyAddress = proxy
                    auth.tailnetProxyToken = proxyToken
                    AiMonitorProcessBridge.syncAuth(this@TailnetService)
                    AiTaskMonitorService.syncTailnetProxy(this@TailnetService, proxy, proxyToken)
                    registerNetworkChanges(started)
                    monitor(started, proxy, request, serverId, auth.serverUrl)
                } catch (failure: CancellationException) {
                    throw failure
                } catch (failure: LinkageError) {
                    if (request != generation.get()) return@launch
                    runCatching { created?.close() }
                    failTailnetStart(
                        auth,
                        "Tailnet 原生库加载失败：${failure.message ?: failure.javaClass.simpleName}",
                        serverId,
                    )
                } catch (failure: Exception) {
                    if (request != generation.get()) return@launch
                    runCatching { created?.close() }
                    failTailnetStart(
                        auth,
                        "Tailnet 启动失败：${failure.message ?: failure.javaClass.simpleName}",
                        serverId,
                    )
                }
            }
        }
        return START_STICKY
    }

    override fun onDestroy() {
        generation.incrementAndGet()
        startJob?.cancel()
        startJob = null
        closeNode(AuthStore(this))
        scope.cancel()
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private suspend fun monitor(
        created: Node,
        proxy: String,
        request: Long,
        serverId: String,
        serverUrl: String,
    ) {
        while (scope.isActive && request == generation.get()) {
            val status = TailnetRuntime.parseStatus(created.statusJSON())
            TailnetRuntime.update(
                status,
                running = true,
                proxyAddress = proxy,
                serverId = serverId,
                serverUrl = serverUrl,
            )
            val route = matchingPeer(status.peers, serverUrl)?.routeLabel()
            val text = when {
                status.error.isNotBlank() -> status.error
                status.connected() -> listOfNotNull(
                    "Tailnet",
                    route,
                    status.ips.firstOrNull(),
                ).joinToString(" · ")
                status.authUrl.isNotBlank() -> "等待 Tailnet 登录授权"
                status.state.isNotBlank() -> "Tailnet ${status.state}"
                else -> "正在连接 Tailnet"
            }
            updateNotification(text, authUrl = status.authUrl)
            delay(if (status.connected()) 5_000 else 1_000)
        }
    }

    private fun failTailnetStart(auth: AuthStore, message: String, serverId: String) {
        closeNode(auth)
        TailnetRuntime.failure(message, serverId)
        updateNotification(message, error = true)
    }

    private fun NativeTailnetStatus.connected() = state.equals("Running", ignoreCase = true)

    private fun closeNode(auth: AuthStore) {
        unregisterNetworkChanges()
        val old = node
        node = null
        runCatching { old?.close() }
        TailnetRuntime.clear()
        auth.tailnetProxyAddress = ""
        auth.tailnetProxyToken = ""
        AiMonitorProcessBridge.syncAuth(this)
        AiTaskMonitorService.syncTailnetProxy(this, "", "")
    }

    private fun registerNetworkChanges(created: Node) {
        unregisterNetworkChanges()
        val manager = getSystemService(ConnectivityManager::class.java) ?: return
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                activeNetwork = network
                val payload = networkPayload(network)
                created.networkChanged(payload.first, payload.second)
            }

            override fun onLinkPropertiesChanged(network: Network, linkProperties: android.net.LinkProperties) {
                val payload = networkPayload(network)
                created.networkChanged(payload.first, payload.second)
            }

            override fun onLost(network: Network) {
                if (activeNetwork == network) {
                    activeNetwork = null
                    created.networkChanged("", "[]")
                }
            }
        }
        if (runCatching { manager.registerDefaultNetworkCallback(callback) }.isSuccess) {
            networkCallback = callback
        }
    }

    private fun networkPayload(preferred: Network?): Pair<String, String> {
        val manager = getSystemService(ConnectivityManager::class.java) ?: return "" to "[]"
        val network = preferred ?: manager.activeNetwork ?: return "" to "[]"
        val properties = manager.getLinkProperties(network) ?: return "" to "[]"
        val name = properties.interfaceName.orEmpty()
        if (name.isBlank()) return "" to "[]"
        val addresses = JSONArray()
        properties.linkAddresses.forEach { linkAddress ->
            val host = linkAddress.address.hostAddress?.substringBefore('%') ?: return@forEach
            addresses.put("$host/${linkAddress.prefixLength}")
        }
        val item = JSONObject().apply {
            put("name", name)
            put("addresses", addresses)
            put("up", true)
            // LinkProperties.getMtu() was added in API 29. Android 8/9 still
            // receive the standard Ethernet/Wi-Fi MTU used by userspace tsnet.
            put("mtu", if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) properties.mtu else 1500)
        }
        return name to JSONArray().put(item).toString()
    }

    private fun unregisterNetworkChanges() {
        val callback = networkCallback ?: return
        networkCallback = null
        activeNetwork = null
        runCatching { getSystemService(ConnectivityManager::class.java)?.unregisterNetworkCallback(callback) }
    }

    private fun shutdown() {
        generation.incrementAndGet()
        startJob?.cancel()
        startJob = null
        closeNode(AuthStore(this))
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
    }

    private fun startForeground(text: String) {
        val type = when {
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE -> ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q -> ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
            else -> 0
        }
        ServiceCompat.startForeground(this, NOTIFICATION_ID, notification(text), type)
    }

    private fun updateNotification(text: String, error: Boolean = false, authUrl: String = "") {
        runCatching {
            getSystemService(NotificationManager::class.java).notify(
                NOTIFICATION_ID,
                notification(text, error, authUrl),
            )
        }
    }

    private fun notification(text: String, error: Boolean = false, authUrl: String = ""): Notification {
        val open = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val content = if (authUrl.isNotBlank()) {
            PendingIntent.getActivity(
                this,
                1,
                Intent(Intent.ACTION_VIEW, Uri.parse(authUrl)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
        } else open
        val stop = PendingIntent.getService(
            this,
            2,
            Intent(this, TailnetService::class.java).setAction(ACTION_STOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_ai_task)
            .setContentTitle(if (error) "Jeex Tailnet 连接异常" else "Jeex Tailnet")
            .setContentText(text)
            .setContentIntent(content)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .addAction(0, "停止 Tailnet", stop)
            .build()
    }

    private fun createChannel() {
        val manager = getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(
            NotificationChannel(CHANNEL, "Tailnet 私网连接", NotificationManager.IMPORTANCE_LOW).apply {
                description = "无公网服务器通过 Tailscale 私网保持连接"
                setShowBadge(false)
            },
        )
    }

    private fun ByteArray.base64Url(): String =
        Base64.getUrlEncoder().withoutPadding().encodeToString(this)

    private fun String.sha256(): String =
        MessageDigest.getInstance("SHA-256")
            .digest(toByteArray(Charsets.UTF_8))
            .joinToString("") { "%02x".format(it) }
}
