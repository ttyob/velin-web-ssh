package app.jeex.terminal.core.net

import okhttp3.Cookie
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

private class InMemoryAuthKeyValue : AuthKeyValue {
    private val strings = mutableMapOf<String, String>()
    private val booleans = mutableMapOf<String, Boolean>()
    private val floats = mutableMapOf<String, Float>()

    override fun getString(key: String, default: String): String = strings[key] ?: default
    override fun putString(key: String, value: String) {
        strings[key] = value
    }

    override fun getBoolean(key: String, default: Boolean): Boolean = booleans[key] ?: default
    override fun putBoolean(key: String, value: Boolean) {
        booleans[key] = value
    }

    override fun getFloat(key: String, default: Float): Float = floats[key] ?: default
    override fun putFloat(key: String, value: Float) {
        floats[key] = value
    }
}

class AuthStoreServersTest {

    @Test
    fun aiNotificationCategoriesDefaultOnAndPersistIndividually() {
        val store = AuthStore(InMemoryAuthKeyValue(), nowProvider = { 1000L })
        assertTrue(store.aiNotifyAwaiting)
        assertTrue(store.aiNotifyFinished)
        assertTrue(store.aiNotifyInterrupted)

        store.aiNotifyAwaiting = false
        store.aiNotifyFinished = true
        store.aiNotifyInterrupted = false
        assertFalse(store.aiNotifyAwaiting)
        assertTrue(store.aiNotifyFinished)
        assertFalse(store.aiNotifyInterrupted)
    }

    @Test
    fun legacySingleServerMigratesAutomatically() {
        val kv = InMemoryAuthKeyValue().apply {
            putString("server_url", "https://home.example.com")
            putString("username", "alice")
            putString("csrf", "csrf-a")
            putString("cookies", "[{\"name\":\"velin_session\"}]")
            putBoolean("logged_in", true)
        }
        val store = AuthStore(kv, nowProvider = { 1000L })

        val servers = store.listServers()
        assertEquals(1, servers.size)
        val active = servers.first()
        assertEquals(store.activeServerId(), active.id)
        assertEquals("https://home.example.com", active.serverUrl)
        assertEquals("alice", active.username)
        assertEquals("csrf-a", active.csrfToken)
        assertTrue(active.loggedIn)
    }

    @Test
    fun switchingServersPreservesIsolatedSessionsAndReloadsCookieJar() {
        var clock = 1000L
        val store = AuthStore(InMemoryAuthKeyValue(), nowProvider = { clock++ })
        val jar = PersistentCookieJar(store)

        val urlA = "https://nas.example.com".toHttpUrl()
        val urlB = "https://office.example.com".toHttpUrl()

        // Sign into Server A
        store.serverUrl = "https://nas.example.com"
        store.lastUsername = "alice"
        store.csrfToken = "csrf-a"
        store.loggedIn = true
        jar.saveFromResponse(
            urlA,
            listOf(
                Cookie.Builder()
                    .name("velin_session")
                    .value("token-a")
                    .hostOnlyDomain("nas.example.com")
                    .path("/")
                    .expiresAt(System.currentTimeMillis() + 3600_000L)
                    .build(),
            ),
        )
        val profileA = store.commitCurrentSession(preferredName = "家里 NAS")
        assertNotNull(profileA)

        // Add Server B and switch to it
        val profileB = store.addServer(name = "公司", normalizedUrl = "https://office.example.com", username = "bob")
        store.switchToServer(profileB.id)
        jar.reload()

        assertEquals("https://office.example.com", store.serverUrl)
        assertEquals("bob", store.lastUsername)
        assertFalse(store.loggedIn)
        assertTrue(jar.loadForRequest(urlA).isEmpty())
        assertTrue(jar.loadForRequest(urlB).isEmpty())

        // Sign into Server B
        store.csrfToken = "csrf-b"
        store.loggedIn = true
        jar.saveFromResponse(
            urlB,
            listOf(
                Cookie.Builder()
                    .name("velin_session")
                    .value("token-b")
                    .hostOnlyDomain("office.example.com")
                    .path("/")
                    .expiresAt(System.currentTimeMillis() + 3600_000L)
                    .build(),
            ),
        )
        store.commitCurrentSession()

        // Switch back to Server A and verify Server A's session is intact
        store.switchToServer(profileA!!.id)
        jar.reload()

        assertEquals("https://nas.example.com", store.serverUrl)
        assertEquals("alice", store.lastUsername)
        assertEquals("csrf-a", store.csrfToken)
        assertTrue(store.loggedIn)
        assertEquals("token-a", jar.loadForRequest(urlA).single().value)
        assertTrue(jar.loadForRequest(urlB).isEmpty())

        // Clearing Server A's session must not wipe Server B's saved session
        jar.clear()
        store.clearSession()
        assertFalse(store.loggedIn)

        store.switchToServer(profileB.id)
        jar.reload()
        assertTrue(store.loggedIn)
        assertEquals("csrf-b", store.csrfToken)
        assertEquals("token-b", jar.loadForRequest(urlB).single().value)
    }

    @Test
    fun editAndDeleteServerProfileBehavior() {
        val store = AuthStore(InMemoryAuthKeyValue(), nowProvider = { 1000L })
        val a = store.addServer("A", "https://a.example.com", "u1")
        val b = store.addServer("B", "https://b.example.com", "u2")
        store.switchToServer(a.id)
        store.loggedIn = true
        store.csrfToken = "csrf-a"

        // Active server cannot be deleted
        assertFalse(store.deleteServer(a.id))
        assertEquals(2, store.listServers().size)

        // Renaming active server without URL change keeps session
        val renamed = store.updateServer(a.id, "主节点", "https://a.example.com", "u1")
        assertEquals("主节点", renamed?.name)
        assertTrue(store.loggedIn)
        assertEquals("csrf-a", store.csrfToken)

        // Changing active server URL clears old session
        store.updateServer(a.id, "主节点", "https://a2.example.com", "u1")
        assertEquals("https://a2.example.com", store.serverUrl)
        assertFalse(store.loggedIn)
        assertEquals("", store.csrfToken)

        // Non-active server can be deleted
        assertTrue(store.deleteServer(b.id))
        assertEquals(1, store.listServers().size)
    }
}
