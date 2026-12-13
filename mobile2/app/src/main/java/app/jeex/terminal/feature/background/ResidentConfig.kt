package app.jeex.terminal.feature.background

import android.content.Context
import android.net.wifi.WifiManager
import android.os.PowerManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import java.io.File

object ResidentConfig {
    private fun prefs(context: Context) = context.getSharedPreferences("jeex_terminal", Context.MODE_PRIVATE)
    fun enabled(context: Context) = prefs(context).getBoolean("backgroundResidentEnabled", false)
    fun rootWanted(context: Context) = prefs(context).getBoolean("backgroundRootEnabled", true)
    fun setEnabled(context: Context, enabled: Boolean) { prefs(context).edit().putBoolean("backgroundResidentEnabled", enabled).apply() }
    fun setRootWanted(context: Context, enabled: Boolean) { prefs(context).edit().putBoolean("backgroundRootEnabled", enabled).apply() }
    fun rootPreviouslyGranted(context: Context) = prefs(context).getBoolean("residentRootGranted", false)
    fun setRootGranted(context: Context, granted: Boolean) { prefs(context).edit().putBoolean("residentRootGranted", granted).apply() }
    fun directory(context: Context) = File(context.noBackupFilesDir, "resident")
    fun marker(context: Context) = File(directory(context), "enabled")
    fun heartbeat(context: Context) = File(directory(context), "heartbeat")
    fun networkHeartbeat(context: Context) = File(directory(context), "network-heartbeat")
}

/** Process protection covers existing terminal sockets; it never opens or takes over a terminal. */
object ResidentRuntime {
    private val terminals = mutableSetOf<Any>()
    val hasTerminal: Boolean get() = terminals.isNotEmpty()
    var onChange: (() -> Unit)? = null
    fun changed() { onChange?.invoke() }
    fun terminal(token: Any, open: Boolean) {
        if (open) terminals.add(token) else terminals.remove(token)
        changed()
    }
}

@Composable
fun ResidentTerminalTarget() {
    DisposableEffect(Unit) {
        val token = Any()
        ResidentRuntime.terminal(token, true)
        onDispose { ResidentRuntime.terminal(token, false) }
    }
}

/** The task monitor is opt-in; while it is active in the background it must
 * keep CPU and Wi-Fi available so Doze cannot leave a stale WebSocket idle. */
internal fun needsAiMonitorPower(monitorEnabled: Boolean, foreground: Boolean) =
    monitorEnabled && !foreground

internal fun shouldStopIdleMonitor(continuous: Boolean, active: Boolean, idleMs: Long, limitMs: Long) =
    !continuous && !active && idleMs >= limitMs

/** Bounded, renewed locks only for active background work, released on every stop path. */
class ResidentPower(context: Context) {
    private val cpu = (context.getSystemService(Context.POWER_SERVICE) as PowerManager)
        .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "Jeex:resident").apply { setReferenceCounted(false) }
    @Suppress("DEPRECATION")
    private val wifi = (context.applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager)
        ?.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "Jeex:resident")
        ?.apply { setReferenceCounted(false) }

    fun update(needed: Boolean) {
        if (needed) {
            runCatching { cpu.acquire(10 * 60 * 1000L) }
            runCatching { if (wifi?.isHeld == false) wifi.acquire() }
        } else close()
    }

    fun close() {
        runCatching { if (cpu.isHeld) cpu.release() }
        runCatching { if (wifi?.isHeld == true) wifi.release() }
    }
}
