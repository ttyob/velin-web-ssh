package app.jeex.terminal.core.net

import okhttp3.Protocol
import okhttp3.Credentials
import okhttp3.Request
import okhttp3.Response
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class TailnetProxyAuthenticatorTest {
    @Test fun addsCapabilityTokenForConfiguredServerOnly() {
        val auth = AuthStore(MemoryAuthKeyValue()).apply {
            serverUrl = "http://velin:8377"
            tailnetEnabled = true
            tailnetProxyToken = "secret-token"
        }
        val authenticator = TailnetProxyAuthenticator(auth)
        val server = response("http://velin:8377/api/health")
        val other = response("https://api.github.com/repos")
        assertEquals(
            Credentials.basic("jeex", "secret-token"),
            authenticator.authenticate(null, server)!!.header("Proxy-Authorization"),
        )
        assertNull(authenticator.authenticate(null, other))
    }

    @Test fun doesNotRetryTheSameCredential() {
        val auth = AuthStore(MemoryAuthKeyValue()).apply {
            serverUrl = "http://velin:8377"
            tailnetEnabled = true
            tailnetProxyToken = "secret-token"
        }
        val authenticator = TailnetProxyAuthenticator(auth)
        val request = authenticator.authenticate(null, response("http://velin:8377/api/health"))!!
        assertNull(authenticator.authenticate(null, response("http://velin:8377/api/health", request)))
    }

    private fun response(url: String, previous: Request? = null): Response = Response.Builder()
        .request(previous ?: Request.Builder().url(url).build())
        .protocol(Protocol.HTTP_1_1)
        .code(407)
        .message("Proxy Authentication Required")
        .build()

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
