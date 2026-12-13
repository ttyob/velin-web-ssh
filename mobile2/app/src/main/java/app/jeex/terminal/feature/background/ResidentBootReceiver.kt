package app.jeex.terminal.feature.background

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.feature.ai.AiTaskMonitorService

class ResidentBootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED && intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        runCatching {
            val auth = AuthStore(context)
            if (ResidentConfig.enabled(context) && auth.aiMonitorEnabled && auth.loggedIn) {
                AiTaskMonitorService.start(context)
            }
        }
    }
}
