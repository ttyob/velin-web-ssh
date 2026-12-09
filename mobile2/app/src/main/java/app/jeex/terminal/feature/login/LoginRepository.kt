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
        val normalized = api.normalizeServer(server)
        if (normalized.isBlank()) throw ApiException(0, "bad_server", "服务器地址无法解析")
        val trimmedUser = username.trim()
        val currentUrl = auth.serverUrl.trim().trimEnd('/')
        if (!currentUrl.equals(normalized, ignoreCase = true)) {
            val existing = auth.listServers().firstOrNull {
                it.serverUrl.trim().trimEnd('/').equals(normalized, ignoreCase = true)
            }
            val target = existing ?: auth.addServer(
                name = "",
                normalizedUrl = normalized,
                username = trimmedUser,
            )
            auth.switchToServer(target.id)
            api.reloadAuthState()
        }
        api.setServer(normalized)
        return api.login(trimmedUser, password, totp.trim())
    }

    suspend fun resumeSession(): User = api.me()
}

