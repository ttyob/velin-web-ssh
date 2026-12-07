package app.jeex.terminal.feature.terminal

import android.util.Base64
import android.util.Log
import app.jeex.terminal.core.net.JeexApi
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.util.UUID
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

/**
 * Thin WebSocket transport for one remote terminal. It keeps the byte stream,
 * the resize channel and the controller handshake in one place so the Compose
 * layer only deals with a [com.termux.terminal.RemoteTerminalSession].
 */
class TerminalSocket(
    private val api: JeexApi,
    private val sessionId: String,
    private val deviceId: String,
    private val listener: Listener,
) {

    interface Listener {
        fun onOutput(data: ByteArray)
        fun onReplay(data: ByteArray)
        fun onReplayStart(cols: Int, rows: Int, alternateScreen: Boolean)
        fun onReplayEnd()
        fun onStatus(text: String)
        fun onControlled(granted: Boolean)
        fun onFinished(status: String?, message: String?)
    }

    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
    }

    private val scheduler = Executors.newSingleThreadScheduledExecutor { runnable ->
        Thread(runnable, "jeex-terminal-ws").apply { isDaemon = true }
    }

    @Volatile private var socket: WebSocket? = null
    @Volatile private var stopped = false
    @Volatile private var clientId = ""
    @Volatile private var controlled = false

    private var streamId = ""
    private var liveOffset = 0L
    private var attempt = 0
    private var pendingResize: ScheduledFuture<*>? = null
    private var pendingReconnect: ScheduledFuture<*>? = null

    private var cols = 0
    private var rows = 0

    fun start(cols: Int, rows: Int) {
        this.cols = cols
        this.rows = rows
        stopped = false
        open()
    }

    fun stop() {
        stopped = true
        pendingResize?.cancel(false)
        pendingReconnect?.cancel(false)
        socket?.close(1000, "client closed")
        socket = null
        scheduler.shutdownNow()
    }

    fun sendInput(data: ByteArray) {
        if (data.isEmpty()) return
        val payload = buildJsonObject {
            put("type", "input")
            put("data", Base64.encodeToString(data, Base64.NO_WRAP))
            put("inputID", UUID.randomUUID().toString())
        }
        send(payload.toString())
    }

    fun requestControl(force: Boolean) {
        val payload = buildJsonObject {
            put("type", "request_control")
            put("force", force)
        }
        send(payload.toString())
    }

    /** Debounced so a pinch-zoom does not flood the SSH PTY with resizes. */
    fun scheduleResize(columns: Int, lineCount: Int) {
        if (columns < 2 || lineCount < 2) return
        cols = columns
        rows = lineCount
        synchronized(this) {
            if (stopped) return
            pendingResize?.cancel(false)
            pendingResize = try {
                scheduler.schedule({
                    val payload = buildJsonObject {
                        put("type", "resize")
                        put("rows", rows)
                        put("cols", cols)
                    }
                    send(payload.toString())
                }, 280, TimeUnit.MILLISECONDS)
            } catch (error: Exception) {
                null
            }
        }
    }

    private fun send(text: String) {
        val ws = socket ?: return
        ws.send(text)
    }

    private fun open() {
        val query = StringBuilder("/ws/sessions/")
        query.append(sessionId)
        query.append("?attach=view&device=")
        query.append(deviceId)
        if (streamId.isNotEmpty()) {
            query.append("&stream=")
            query.append(streamId)
            query.append("&offset=")
            query.append(liveOffset)
        }
        listener.onStatus("连接中…")
        socket = api.openWebSocket(query.toString(), object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                listener.onStatus("已连接")
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                handle(text)
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                if (stopped) return
                Log.w("JeexTerminal", "terminal socket failed", t)
                listener.onStatus("连接中断：" + (t.message ?: "网络错误"))
                scheduleReconnect()
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                if (stopped) return
                listener.onStatus("连接已关闭")
                scheduleReconnect()
            }
        })
    }

    private fun scheduleReconnect() {
        if (stopped) return
        val delay = when (attempt) {
            0 -> 800L
            1 -> 1600L
            2 -> 3200L
            else -> 6000L
        }
        attempt = (attempt + 1).coerceAtMost(4)
        synchronized(this) {
            pendingReconnect?.cancel(false)
            pendingReconnect = try {
                scheduler.schedule({ if (!stopped) open() }, delay, TimeUnit.MILLISECONDS)
            } catch (error: Exception) {
                null
            }
        }
    }

    private fun handle(text: String) {
        val obj = try {
            json.parseToJsonElement(text).jsonObject
        } catch (error: Exception) {
            return
        }
        when (obj.string("type")) {
            "hello" -> {
                val resuming = streamId.isNotEmpty()
                clientId = obj.string("clientID").orEmpty()
                streamId = obj.string("streamID").orEmpty()
                liveOffset = obj.long("offset")
                controlled = obj.bool("controller")
                attempt = 0
                listener.onControlled(controlled)
                listener.onStatus(if (controlled) "已连接" else "只读预览")
                if (!resuming) {
                    val serverCols = obj.int("cols")
                    val serverRows = obj.int("rows")
                    if (serverCols >= 2 && serverRows >= 2) {
                        replayPending = true
                        listener.onReplayStart(serverCols, serverRows, obj.bool("alternateScreen"))
                    }
                }
                val status = obj.string("status").orEmpty()
                if (status.isNotEmpty() && status != "running" && status != "ready") {
                    listener.onStatus(status)
                }
                if (!controlled) requestControl(false)
                if (cols > 0) scheduleResize(cols, rows)
            }
            "output" -> {
                val bytes = payload(obj) ?: return
                liveOffset = maxOf(liveOffset, obj.long("offset"))
                listener.onOutput(bytes)
            }
            "replay" -> {
                val bytes = payload(obj) ?: return
                if (!replayPending) {
                    replayPending = true
                    listener.onReplayStart(cols, rows, false)
                }
                listener.onReplay(bytes)
                if (obj.bool("replayFinal")) finishReplay()
            }
            "replay_end" -> finishReplay()
            "replay_preview", "replay_live" -> {
                // Preview frames repeat bytes that the replay or output frames
                // deliver again, so only advance the resume offset here.
                liveOffset = maxOf(liveOffset, obj.long("offset"))
            }
            "input_ack" -> {
                if (obj.string("result") != "written") {
                    val code = obj.string("code").orEmpty()
                    if (code == "not_controller") {
                        controlled = false
                        listener.onControlled(false)
                        requestControl(false)
                    }
                }
            }
            "control_granted" -> {
                controlled = true
                listener.onControlled(true)
                listener.onStatus("已接管输入")
            }
            "control_pending" -> {
                listener.onStatus("等待其他设备释放控制")
            }
            "controller" -> {
                val granted = obj.string("controller") == clientId
                controlled = granted
                listener.onControlled(granted)
            }
            "control_request" -> {
                requestControl(false)
            }
            "finished", "closed" -> {
                listener.onFinished(obj.string("status"), obj.string("message"))
            }
            "geometry" -> {
                val serverCols = obj.int("cols")
                val serverRows = obj.int("rows")
                if (serverCols > 0 && serverRows > 0 && (serverCols != cols || serverRows != rows)) {
                    if (!controlled) {
                        cols = serverCols
                        rows = serverRows
                    }
                }
            }
        }
    }

    private var replayPending = false

    private fun finishReplay() {
        if (!replayPending) return
        replayPending = false
        listener.onReplayEnd()
    }

    private fun payload(obj: JsonObject): ByteArray? {
        val raw = obj.string("data") ?: return null
        val bytes = try {
            Base64.decode(raw, Base64.DEFAULT)
        } catch (error: Exception) {
            return null
        }
        return bytes.takeIf { it.isNotEmpty() }
    }

    private fun JsonObject.string(key: String): String? =
        this[key]?.jsonPrimitive?.contentOrNull

    private fun JsonObject.int(key: String): Int =
        this[key]?.jsonPrimitive?.intOrNull ?: 0

    private fun JsonObject.long(key: String): Long =
        this[key]?.jsonPrimitive?.contentOrNull?.toLongOrNull() ?: 0L

    private fun JsonObject.bool(key: String): Boolean =
        this[key]?.jsonPrimitive?.booleanOrNull ?: false
}
