package app.jeex.terminal.feature.ai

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

    data class Target(val sessionId: String, val messageId: String = "")

    var pendingTarget by mutableStateOf<Target?>(null)
        private set

    val pendingSessionId: String?
        get() = pendingTarget?.sessionId

    fun request(sessionId: String, messageId: String = "") {
        if (sessionId.isNotBlank()) pendingTarget = Target(sessionId, messageId)
    }

    fun consume(): Target? {
        val current = pendingTarget
        pendingTarget = null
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
}

