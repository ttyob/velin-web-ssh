package app.jeex.terminal.core.net

import java.net.Proxy
import java.net.URI
import org.junit.Assert.assertEquals
import org.junit.Test

class TailnetProxySelectorTest {
    @Test fun routesOnlyConfiguredServerWhileTailnetIsEnabled() {
        val auth = AuthStore(MemoryAuthKeyValue()).apply {
            serverUrl = "http://velin.tailnet.example:8377"
            tailnetEnabled = true
            tailnetProxyAddress = "127.0.0.1:41234"
        }
        val selector = TailnetProxySelector(auth)
        val routed = selector.select(URI("https://velin.tailnet.example/ws/sessions/1"))
        val other = selector.select(URI("https://api.github.com/repos"))
        assertEquals(Proxy.Type.HTTP, routed.single().type())
        assertEquals(41234, (routed.single().address() as java.net.InetSocketAddress).port)
        assertEquals(Proxy.NO_PROXY, other.single())
    }

    @Test fun malformedOrDisabledProxyFallsBackToDirect() {
        val auth = AuthStore(MemoryAuthKeyValue()).apply {
            serverUrl = "http://velin:8377"
            tailnetEnabled = true
            tailnetProxyAddress = "0.0.0.0:bad"
        }
        val selector = TailnetProxySelector(auth)
        assertEquals(Proxy.NO_PROXY, selector.select(URI("http://velin:8377/api/health")).single())
        auth.tailnetEnabled = false
        auth.tailnetProxyAddress = "127.0.0.1:41234"
        assertEquals(Proxy.NO_PROXY, selector.select(URI("http://velin:8377/api/health")).single())
    }

    private class MemoryAuthKeyValue : AuthKeyValue {
        private val strings = mutableMapOf<String, String>()
        private val booleans = mutableMapOf<String, Boolean>()
        override fun getString(key: String, default: String) = strings[key] ?: default
        override fun putString(key: String, value: String) { strings[key] = value }
        override fun getBoolean(key: String, default: Boolean) = booleans[key] ?: default
        override fun putBoolean(key: String, value: Boolean) { booleans[key] = value }
        override fun getFloat(key: String, default: Float) = default
        override fun putFloat(key: String, value: Float) = Unit
    }
}
