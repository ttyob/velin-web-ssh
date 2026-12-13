package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.AiStream
import app.jeex.terminal.core.model.AiTerminalInteraction
import app.jeex.terminal.core.net.JeexApi
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.net.URLEncoder
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

/**
 * Push-based WebSocket transport for one AI CLI conversation stream.
 * Reconnects with the last seen [since]/[after]/[record] cursors so only
 * unseen deltas are transferred, nudges the server immediately after sends,
 * and falls back cleanly to HTTP polling if the server does not support WS.
 */
class AiConversationSocket(
    private val api: JeexApi,
    private val sessionId: String,
    private val listener: Listener,
) {
    interface Listener {
        fun onStream(stream: AiStream)
        fun onStatus(info: AiInfo)
        fun onInteraction(interaction: AiTerminalInteraction)
        fun onError(code: String, message: String)
        fun onNeedRestore()
        fun onFallbackToPolling()
    }

    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
    }

    private val scheduler = Executors.newSingleThreadScheduledExecutor { runnable ->
        Thread(runnable, "jeex-ai-ws").apply { isDaemon = true }
    }

    @Volatile private var socket: WebSocket? = null
    @Volatile private var stopped = false
    @Volatile private var connected = false
    @Volatile private var connecting = false
    @Volatile private var lastActivityAt = 0L

    private var reconnectGeneration = 0
    private var attempt = 0
    private var pendingReconnect: ScheduledFuture<*>? = null
    private var pingFuture: ScheduledFuture<*>? = null

    @Volatile private var cursorSince = ""
    @Volatile private var cursorAfter = ""
    @Volatile private var cursorRecord = ""
    @Volatile private var cursorGeneration = ""

    fun updateCursors(since: String, after: String, record: String, generation: String = "") {
        cursorSince = since
        cursorAfter = after
        cursorRecord = record
        cursorGeneration = generation
    }

    fun start(since: String = "", after: String = "", record: String = "", generation: String = "") {
        updateCursors(since, after, record, generation)
        stopped = false
        attempt = 0
        open()
    }

    fun nudgeSync() {
        if (stopped) return
        val ws = socket
        if (connected && ws != null) {
            ws.send("""{"type":"sync"}""")
        } else {
            ensureConnected(force = false)
        }
    }

    fun requestInteraction() {
        if (stopped) return
        val ws = socket
        if (connected && ws != null) {
            ws.send("""{"type":"interaction"}""")
        } else {
            ensureConnected(force = false)
        }
    }

    fun ensureConnected(force: Boolean = false) {
        if (stopped) return
        val shouldReconnect = synchronized(this) {
            if (stopped) return
            val stale = connected && lastActivityAt > 0L &&
                System.currentTimeMillis() - lastActivityAt > 40_000L
            force || (!connected && !connecting) || stale
        }
        if (shouldReconnect) {
            attempt = 0
            open()
        }
    }

    fun stop() {
        stopped = true
        connected = false
        connecting = false
        synchronized(this) {
            reconnectGeneration += 1
            pendingReconnect?.cancel(false)
            pendingReconnect = null
            pingFuture?.cancel(false)
            pingFuture = null
            socket?.close(1000, "client closed")
            socket = null
        }
        scheduler.shutdownNow()
    }

    private fun buildPath(): String {
        val params = buildList {
            if (cursorSince.isNotEmpty()) add("since=" + encode(cursorSince))
            if (cursorAfter.isNotEmpty()) add("after=" + encode(cursorAfter))
            if (cursorRecord.isNotEmpty()) add("record=" + encode(cursorRecord))
            if (cursorGeneration.isNotEmpty()) add("generation=" + encode(cursorGeneration))
        }
        val suffix = if (params.isEmpty()) "" else "?" + params.joinToString("&")
        return "/ws/sessions/$sessionId/ai-conversation$suffix"
    }

    private fun open() {
        val currentGen: Int
        synchronized(this) {
            if (stopped) return
            reconnectGeneration += 1
            currentGen = reconnectGeneration
            pendingReconnect?.cancel(false)
            pendingReconnect = null
            pingFuture?.cancel(false)
            pingFuture = null
            socket?.cancel()
            socket = null
            connected = false
            connecting = true
        }

        val path = buildPath()
        val ws = try {
            api.openWebSocket(path, object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    synchronized(this@AiConversationSocket) {
                        if (stopped || currentGen != reconnectGeneration) {
                            webSocket.close(1000, "stale")
                            return
                        }
                        connected = true
                        connecting = false
                        attempt = 0
                        lastActivityAt = System.currentTimeMillis()
                        pingFuture?.cancel(false)
                        pingFuture = scheduler.scheduleWithFixedDelay(
                            {
                                if (connected && !stopped && currentGen == reconnectGeneration) {
                                    socket?.send("""{"type":"ping"}""")
                                }
                            },
                            25,
                            25,
                            TimeUnit.SECONDS,
                        )
                    }
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    if (stopped || currentGen != reconnectGeneration) return
                    lastActivityAt = System.currentTimeMillis()
                    handleMessage(text)
                }

                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    webSocket.close(code, reason)
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    onDisconnect(currentGen, null, null)
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    onDisconnect(currentGen, t, response)
                }
            })
        } catch (t: Throwable) {
            onDisconnect(currentGen, t, null)
            return
        }

        synchronized(this) {
            if (stopped || currentGen != reconnectGeneration) {
                ws.close(1000, "stale")
            } else {
                socket = ws
            }
        }
    }

    private fun handleMessage(text: String) {
        val obj: JsonObject = runCatching { json.parseToJsonElement(text).jsonObject }
            .getOrNull() ?: return
        when (obj["type"]?.jsonPrimitive?.contentOrNull) {
            "pong" -> Unit
            "stream" -> {
                val stream = runCatching { json.decodeFromJsonElement<AiStream>(obj) }.getOrNull()
                    ?: return
                listener.onStream(stream)
            }
            "status" -> {
                val info = AiInfo(
                    available = obj["available"]?.jsonPrimitive?.booleanOrNull ?: false,
                    cli = obj["cli"]?.jsonPrimitive?.contentOrNull.orEmpty(),
                    label = obj["label"]?.jsonPrimitive?.contentOrNull.orEmpty(),
                    reason = obj["reason"]?.jsonPrimitive?.contentOrNull.orEmpty(),
                    directory = obj["directory"]?.jsonPrimitive?.contentOrNull.orEmpty(),
                    inputAvailable = obj["inputAvailable"]?.jsonPrimitive?.booleanOrNull ?: false,
                    supportsFiles = obj["supportsFiles"]?.jsonPrimitive?.booleanOrNull ?: false,
                    sessionDetected = false,
                    recordSelectionRequired = obj["recordSelectionRequired"]?.jsonPrimitive?.booleanOrNull ?: false,
                )
                listener.onStatus(info)
            }
            "interaction" -> {
                val interaction = runCatching { json.decodeFromJsonElement<AiTerminalInteraction>(obj) }.getOrNull()
                    ?: return
                listener.onInteraction(interaction)
            }
            "error" -> {
                val code = obj["code"]?.jsonPrimitive?.contentOrNull.orEmpty()
                val msg = obj["message"]?.jsonPrimitive?.contentOrNull.orEmpty()
                if (code == "session_not_attached") {
                    listener.onNeedRestore()
                } else {
                    listener.onError(code, msg)
                }
            }
        }
    }

    private fun onDisconnect(gen: Int, error: Throwable?, response: Response?) {
        val statusCode = response?.code
        synchronized(this) {
            if (stopped || gen != reconnectGeneration) return
            connected = false
            connecting = false
            pingFuture?.cancel(false)
            pingFuture = null
            socket = null
        }
        if (statusCode == 404 || statusCode == 405 || statusCode == 501) {
            // Older backend without AI WS endpoint: fall back to HTTP polling.
            listener.onFallbackToPolling()
            return
        }
        if (statusCode == 409) {
            listener.onNeedRestore()
        } else if (error != null && attempt >= 1) {
            listener.onError("ws_disconnected", error.message ?: "连接中断，正在重连")
        }
        scheduleReconnect(gen)
    }

    private fun scheduleReconnect(gen: Int) {
        synchronized(this) {
            if (stopped || gen != reconnectGeneration) return
            val delaySec = when (attempt) {
                0 -> 1L
                1 -> 2L
                2 -> 4L
                3 -> 8L
                else -> 12L
            }
            attempt += 1
            pendingReconnect?.cancel(false)
            pendingReconnect = scheduler.schedule(
                {
                    if (!stopped && gen == reconnectGeneration) {
                        open()
                    }
                },
                delaySec,
                TimeUnit.SECONDS,
            )
        }
    }

    private fun encode(value: String): String = URLEncoder.encode(value, "UTF-8")
}
