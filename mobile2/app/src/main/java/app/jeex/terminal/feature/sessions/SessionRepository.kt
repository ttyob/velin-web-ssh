package app.jeex.terminal.feature.sessions

import app.jeex.terminal.core.model.CreateSessionRequest
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.JeexApi

class SessionRepository(private val api: JeexApi) {

    suspend fun load(): Pair<List<SessionRecord>, List<Host>> {
        val sessions = api.sessions()
        val hosts = runCatching { api.hosts() }.getOrDefault(emptyList())
        return sessions.sortedWith(compareByDescending<SessionRecord> { it.isActive }.thenBy { it.name }) to hosts
    }

    suspend fun create(hostId: String, name: String, mode: String): SessionRecord =
        if (hostId == "local") api.createLocalTerminal(name)
        else api.createSession(CreateSessionRequest(hostId = hostId, name = name, sessionMode = mode))

    suspend fun localInfo() = runCatching { api.localTerminalInfo() }.getOrNull()

    suspend fun terminate(id: String) = api.terminateSession(id)

    suspend fun rename(id: String, name: String) = api.renameSession(id, name)

    suspend fun restore(id: String) = api.restoreSession(id)

    suspend fun logout() = api.logout()

    fun serverLabel(): String = api.auth.serverUrl
}

