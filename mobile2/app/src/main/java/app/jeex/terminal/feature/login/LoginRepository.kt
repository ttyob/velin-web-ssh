package app.jeex.terminal.feature.login

import app.jeex.terminal.core.model.User
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.core.net.AuthStore

class LoginRepository(
    private val api: JeexApi,
    private val auth: AuthStore,
) {
    fun savedServer(): String = auth.serverUrl
    fun savedUsername(): String = auth.lastUsername

    fun normalize(input: String): String = api.normalizeServer(input)

    suspend fun login(server: String, username: String, password: String, totp: String): User {
        val normalized = api.setServer(server)
        if (normalized.isBlank()) throw ApiException(0, "bad_server", "服务器地址无法解析")
        return api.login(username.trim(), password, totp.trim())
    }

    suspend fun resumeSession(): User = api.me()
}

