package app.jeex.terminal.core.net

import okhttp3.Authenticator
import okhttp3.Credentials
import okhttp3.Request
import okhttp3.Response
import okhttp3.Route
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/** Adds the per-process capability token after the loopback proxy challenges. */
internal class TailnetProxyAuthenticator(private val auth: AuthStore) : Authenticator {
    override fun authenticate(route: Route?, response: Response): Request? {
        if (!auth.tailnetEnabled || response.code != 407) return null
        val server = auth.serverUrl.toHttpUrlOrNull() ?: return null
        if (!response.request.url.host.equals(server.host, ignoreCase = true)) return null
        val token = auth.tailnetProxyToken
        if (token.isBlank()) return null
        val credential = Credentials.basic("jeex", token)
        if (response.request.header("Proxy-Authorization") == credential) return null
        return response.request.newBuilder()
            .header("Proxy-Authorization", credential)
            .build()
    }
}
