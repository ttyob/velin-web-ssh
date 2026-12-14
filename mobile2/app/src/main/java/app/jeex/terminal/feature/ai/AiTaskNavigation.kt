package app.jeex.terminal.feature.ai

import android.os.Bundle
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.flow.MutableStateFlow

/**
 * In-process hand-off between a notification tap and the Compose tree. The
 * activity sits in singleTop mode, so a tap on an alert either creates the app
 * or calls onNewIntent; both paths land here.
 */
object AiTaskNavigation {
    const val EXTRA_SESSION = "app.jeex.terminal.extra.AI_SESSION"

    var pendingSessionId by mutableStateOf<String?>(null)
        private set

    fun request(sessionId: String) {
        if (sessionId.isNotBlank()) pendingSessionId = sessionId
    }

    fun consume(): String? {
        val current = pendingSessionId
        pendingSessionId = null
        return current
    }
}

/**
 * Whether any activity is visible. The monitor uses it to stay quiet while the
 * user is already looking at the app, and to start the idle countdown only
 * after the app goes to the background.
 */
object AppVisibility {
    @Volatile
    var foreground: Boolean = false
}

/**
 * The conversation currently painted on screen, if any. Alerts are suppressed
 * only for that session, so a task finishing while the user reads another tab
 * still reaches the notification shade.
 */
object AiVisibleSession {
    @Volatile
    var sessionId: String? = null
}

/** Observable mirror of the foreground service for the settings screen and tab badges. */
object AiMonitorState {
    val running = MutableStateFlow(false)
    val connected = MutableStateFlow(false)
    val awaiting = MutableStateFlow(0)
    val activeRunning = MutableStateFlow(0)
    val sessionStates = MutableStateFlow<Map<String, String>>(emptyMap())
    val error = MutableStateFlow<String?>(null)

    fun updateStates(states: Map<String, String>) {
        sessionStates.value = states
        awaiting.value = states.values.count { it == "awaiting_input" }
        activeRunning.value = states.values.count { it == "running" || it == "pending" }
    }

    fun clearStates() {
        sessionStates.value = emptyMap()
        awaiting.value = 0
        activeRunning.value = 0
    }

    private const val MSG_STATE = 100
    private const val KEY_RUNNING = "running"
    private const val KEY_CONNECTED = "connected"
    private const val KEY_AWAITING = "awaiting"
    private const val KEY_ACTIVE = "active"
    private const val KEY_ERROR = "error"
    private const val KEY_STATES = "states"

    /** Called from the :monitor process to publish its state to the UI process. */
    fun applyRemote(bundle: Bundle?) {
        bundle ?: return
        running.value = bundle.getBoolean(KEY_RUNNING)
        connected.value = bundle.getBoolean(KEY_CONNECTED)
        awaiting.value = bundle.getInt(KEY_AWAITING)
        activeRunning.value = bundle.getInt(KEY_ACTIVE)
        error.value = bundle.getString(KEY_ERROR)?.takeIf { it.isNotBlank() }
        @Suppress("DEPRECATION")
        val states = bundle.getSerializable(KEY_STATES) as? HashMap<*, *>
        sessionStates.value = states?.entries?.mapNotNull { (key, value) ->
            (key as? String)?.takeIf { it.isNotBlank() }?.let { it to value.toString() }
        }?.toMap().orEmpty()
    }

}

