package app.jeex.terminal

import android.content.Context
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi

class AppContainer(context: Context) {
    val authStore: AuthStore = AuthStore(context)
    val api: JeexApi = JeexApi(authStore)
}

