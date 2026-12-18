package app.jeex.terminal

import android.content.Context
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.feature.downloads.DownloadRepository

class AppContainer(context: Context) {
    val authStore: AuthStore = AuthStore(context)
    val api: JeexApi = JeexApi(authStore)
    val downloads: DownloadRepository = DownloadRepository(context, api)
}

