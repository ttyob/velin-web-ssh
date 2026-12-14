package app.jeex.terminal.core.net

import java.io.IOException
import java.net.InetSocketAddress
import java.net.Proxy
import java.net.ProxySelector
import java.net.SocketAddress
import java.net.URI
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * Routes only traffic for the configured Jeex server through the local HTTP
 * proxy owned by TailnetService. Other hosts, including GitHub updates and
 * unrelated server profiles, continue to use the normal Android network.
 */
internal class TailnetProxySelector(private val auth: AuthStore) : ProxySelector() {
    override fun select(uri: URI): List<Proxy> {
        if (!auth.tailnetEnabled || uri.host.isNullOrBlank()) return DIRECT
        val proxy = parseProxy(auth.tailnetProxyAddress) ?: return DIRECT
        val server = auth.serverUrl.toHttpUrlOrNull() ?: return DIRECT
        return if (uri.host.equals(server.host, ignoreCase = true)) listOf(proxy) else DIRECT
    }

    override fun connectFailed(uri: URI?, sa: SocketAddress?, ioe: IOException?) = Unit

    private fun parseProxy(value: String): Proxy? {
        val host = value.substringBeforeLast(':', "").trim()
        val port = value.substringAfterLast(':', "").toIntOrNull() ?: return null
        if (host != "127.0.0.1" || port !in 1..65535) return null
        return Proxy(Proxy.Type.HTTP, InetSocketAddress(host, port))
    }

    private companion object {
        val DIRECT: List<Proxy> = listOf(Proxy.NO_PROXY)
    }
}
