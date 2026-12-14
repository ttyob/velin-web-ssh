package app.jeex.terminal.feature.ai

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Message
import android.os.Messenger
import android.os.RemoteException
import app.jeex.terminal.core.net.AuthStore

/**
 * Runtime bridge between the UI process and the persistent :monitor process.
 * The service owns the socket; the UI owns Activity visibility and the selected
 * conversation. Messenger keeps that boundary explicit across process death.
 */
internal object AiMonitorProcessBridge {
    private const val STARTER_PROCESS_SUFFIX = ":monitor"

    private val handler = Handler(Looper.getMainLooper())
    private val reply = Messenger(object : Handler(Looper.getMainLooper()) {
        override fun handleMessage(msg: Message) {
            if (msg.what != AiTaskMonitorService.MSG_STATE) return
            AiMonitorState.applyRemote(msg.data)
            if (msg.data?.getBoolean(AiTaskMonitorService.KEY_RUNNING) != false) return
            handler.post {
                if (!shouldBind) return@post
                val app = context ?: return@post
                // A bound client normally keeps a Service object alive even
                // after stopSelf(). Leave the intentional-stop path to stop(),
                // but release an unexpected shutdown so a later start creates
                // a fresh service instance instead of reusing a cancelled one.
                runCatching { AuthStore(app).aiMonitorEnabled = false }
                release(app)
            }
        }
    })

    private var context: Context? = null
    private var remote: Messenger? = null
    private var bindRequested = false
    private var connected = false
    private var shouldBind = false
    private var foreground = false
    private var visibleSession: String? = null
    private var pendingAuth: Bundle? = null

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, binder: IBinder?) {
            bindRequested = true
            connected = true
            remote = binder?.let(::Messenger)
            publishAuth()
            requestState()
            publishVisibility()
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            remote = null
            connected = false
            // The binding itself stays registered and Android reconnects it
            // when the sticky service process returns.
        }

        override fun onBindingDied(name: ComponentName?) {
            invalidateBinding()
            scheduleRebind()
        }

        override fun onNullBinding(name: ComponentName?) {
            invalidateBinding()
            scheduleRebind()
        }
    }

    fun ensureBound(context: Context) {
        val app = context.applicationContext
        if (app.applicationInfo.processName?.endsWith(STARTER_PROCESS_SUFFIX) == true) return
        shouldBind = true
        this.context = app
        syncAuth(app)
        if (bindRequested) {
            if (connected) {
                requestState()
                publishVisibility()
            }
            return
        }
        val intent = Intent(app, AiTaskMonitorService::class.java)
        bindRequested = runCatching {
            app.bindService(intent, connection, Context.BIND_AUTO_CREATE)
        }.getOrDefault(false)
        if (!bindRequested) scheduleRebind()
    }

    fun release(context: Context) {
        setForeground(false)
        setVisibleSession(null)
        shouldBind = false
        invalidateBinding()
        this.context = null
    }

    fun setForeground(value: Boolean) {
        foreground = value
        publishVisibility()
    }

    fun setVisibleSession(sessionId: String?) {
        visibleSession = sessionId?.takeIf { it.isNotBlank() }
        publishVisibility()
    }

    fun syncAuth(context: Context) {
        val auth = AuthStore(context.applicationContext)
        pendingAuth = Bundle().apply {
            putString("serverUrl", auth.serverUrl)
            putString("cookies", auth.cookieJarJson)
            putString("csrf", auth.csrfToken)
            putBoolean("loggedIn", auth.loggedIn)
            putString("username", auth.lastUsername)
            putBoolean("monitorEnabled", auth.aiMonitorEnabled)
            putBoolean("notifyAwaiting", auth.aiNotifyAwaiting)
            putBoolean("notifyFinished", auth.aiNotifyFinished)
            putBoolean("notifyInterrupted", auth.aiNotifyInterrupted)
            putBoolean("tailnetEnabled", auth.tailnetEnabled)
            putString("tailnetProxyAddress", auth.tailnetProxyAddress)
            putString("tailnetProxyToken", auth.tailnetProxyToken)
        }
        publishAuth()
    }

    private fun requestState() {
        sendControl(AiTaskMonitorService.MSG_REQUEST_STATE)
    }

    private fun publishVisibility() {
        sendControl(AiTaskMonitorService.MSG_VISIBILITY)
    }

    private fun publishAuth() {
        sendControl(AiTaskMonitorService.MSG_AUTH)
    }

    private fun sendControl(what: Int) {
        val target = remote ?: return
        val message = Message.obtain(null, what).apply {
            replyTo = reply
            data = if (what == AiTaskMonitorService.MSG_AUTH) {
                Bundle(pendingAuth ?: Bundle())
            } else {
                Bundle().apply {
                    putBoolean("foreground", foreground)
                    putString("visibleSession", visibleSession)
                }
            }
        }
        try {
            target.send(message)
        } catch (_: RemoteException) {
            remote = null
            connected = false
            scheduleRebind()
        }
    }

    private fun scheduleRebind() {
        val app = context ?: return
        if (!shouldBind) return
        handler.postDelayed({
            if (shouldBind && !bindRequested) ensureBound(app)
        }, 1_000L)
    }

    private fun invalidateBinding() {
        remote = null
        connected = false
        if (bindRequested) {
            context?.let { app -> runCatching { app.unbindService(connection) } }
        }
        bindRequested = false
    }
}
