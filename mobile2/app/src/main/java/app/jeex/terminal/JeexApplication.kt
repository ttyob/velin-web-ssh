package app.jeex.terminal

import android.app.Application
import android.os.Build
import app.jeex.terminal.feature.background.LegacyResidentCleanup
import app.jeex.terminal.feature.network.TailnetRuntime

class JeexApplication : Application() {

    lateinit var container: AppContainer
        private set

    override fun onCreate() {
        super.onCreate()
        val processName = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            Application.getProcessName()
        } else {
            runCatching {
                Class.forName("android.app.ActivityThread")
                    .getMethod("currentProcessName")
                    .invoke(null) as? String
            }.getOrNull().orEmpty()
        }
        // The persistent monitor has its own process and a reduced runtime.
        // Do not initialize the Compose/API/cache graph there a second time.
        if (!processName.endsWith(":monitor")) {
            container = AppContainer(this)
            LegacyResidentCleanup.schedule(this)
            TailnetRuntime.ensureStarted(this)
        }
    }
}

