package app.jeex.terminal.core.net

import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import okhttp3.Cookie
import okhttp3.CookieJar
import okhttp3.HttpUrl

@Serializable
private data class StoredCookie(
    val name: String,
    val value: String,
    val domain: String,
    val path: String,
    val expiresAt: Long,
    val secure: Boolean,
    val httpOnly: Boolean,
    val hostOnly: Boolean,
)

/**
 * Cookie storage that survives process death. The Jeex server keeps the login
 * session in an HttpOnly cookie, so the jar is the only place the credential
 * lives on the device.
 */
class PersistentCookieJar(private val store: AuthStore) : CookieJar {

    private val json = Json { ignoreUnknownKeys = true }
    private val cookies = mutableListOf<Cookie>()
    private var loaded = false

    @Synchronized
    private fun load() {
        if (loaded) return
        loaded = true
        val raw = store.cookieJarJson
        if (raw.isBlank()) return
        runCatching {
            json.decodeFromString<List<StoredCookie>>(raw)
        }.getOrNull()?.forEach { item ->
            val builder = Cookie.Builder()
                .name(item.name)
                .value(item.value)
                .path(item.path)
            if (item.hostOnly) builder.hostOnlyDomain(item.domain) else builder.domain(item.domain)
            if (item.secure) builder.secure()
            if (item.httpOnly) builder.httpOnly()
            if (item.expiresAt > 0) builder.expiresAt(item.expiresAt)
            runCatching { builder.build() }.getOrNull()?.let { cookies.add(it) }
        }
    }

    @Synchronized
    private fun persist() {
        val stored = cookies.map {
            StoredCookie(
                name = it.name,
                value = it.value,
                domain = it.domain,
                path = it.path,
                expiresAt = it.expiresAt,
                secure = it.secure,
                httpOnly = it.httpOnly,
                hostOnly = it.hostOnly,
            )
        }
        store.cookieJarJson = runCatching { json.encodeToString(ListSerializer(StoredCookie.serializer()), stored) }.getOrDefault("")
    }

    @Synchronized
    override fun saveFromResponse(url: HttpUrl, cookies: List<Cookie>) {
        load()
        val now = System.currentTimeMillis()
        cookies.forEach { incoming ->
            this.cookies.removeAll { existing ->
                existing.name == incoming.name && existing.domain == incoming.domain &&
                    existing.path == incoming.path
            }
            if (incoming.expiresAt > now) this.cookies.add(incoming)
        }
        this.cookies.removeAll { it.expiresAt in 1..now }
        persist()
    }

    @Synchronized
    override fun loadForRequest(url: HttpUrl): List<Cookie> {
        load()
        val now = System.currentTimeMillis()
        cookies.removeAll { it.expiresAt in 1..now }
        return cookies.filter { it.matches(url) }
    }

    private fun Cookie.matches(url: HttpUrl): Boolean {
        if (secure && !url.isHttps) return false
        val hostMatches = if (hostOnly) {
            url.host.equals(domain, ignoreCase = true)
        } else {
            url.host.equals(domain, ignoreCase = true) ||
                url.host.endsWith("." + domain.trimStart('.'), ignoreCase = true)
        }
        if (!hostMatches) return false
        val requestPath = url.encodedPath
        return requestPath == path || requestPath.startsWith(if (path.endsWith("/")) path else "$path/")
    }

    @Synchronized
    fun clear() {
        loaded = true
        cookies.clear()
        persist()
    }

    /**
     * Drops the in-memory cache and re-reads cookies from [AuthStore].
     * Must be called whenever the active [ServerProfile] changes.
     */
    @Synchronized
    fun reload() {
        cookies.clear()
        loaded = false
        load()
    }
}

