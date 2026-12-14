package app.jeex.terminal.core.net

import android.content.Context
import android.content.SharedPreferences
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import java.util.UUID

private class SharedPreferencesAuthKeyValue(
    private val prefs: SharedPreferences,
) : AuthKeyValue {
    override fun getString(key: String, default: String): String =
        prefs.getString(key, default) ?: default

    override fun putString(key: String, value: String) {
        prefs.edit().putString(key, value).apply()
    }

    override fun getBoolean(key: String, default: Boolean): Boolean =
        prefs.getBoolean(key, default)

    override fun putBoolean(key: String, value: Boolean) {
        prefs.edit().putBoolean(key, value).apply()
    }

    override fun getFloat(key: String, default: Float): Float =
        prefs.getFloat(key, default)

    override fun putFloat(key: String, value: Float) {
        prefs.edit().putFloat(key, value).apply()
    }
}

/**
 * Small persistence surface for the client: active server address, cookies,
 * CSRF token, saved multi-server profiles and a stable device id used by the
 * terminal input acknowledgement protocol.
 */
class AuthStore internal constructor(
    private val prefs: AuthKeyValue,
    private val nowProvider: () -> Long = { System.currentTimeMillis() },
) {
    constructor(context: Context) : this(SharedPreferencesAuthKeyValue(createPreferences(context)))

    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
    }

    var serverUrl: String
        get() = prefs.getString(KEY_SERVER, "")
        set(value) {
            prefs.putString(KEY_SERVER, value)
        }

    var cookieJarJson: String
        get() = prefs.getString(KEY_COOKIES, "")
        set(value) {
            prefs.putString(KEY_COOKIES, value)
            syncActiveProfileSessionOnly()
        }

    var csrfToken: String
        get() = prefs.getString(KEY_CSRF, "")
        set(value) {
            prefs.putString(KEY_CSRF, value)
            syncActiveProfileSessionOnly()
        }

    var loggedIn: Boolean
        get() = prefs.getBoolean(KEY_LOGGED_IN, false)
        set(value) {
            prefs.putBoolean(KEY_LOGGED_IN, value)
            syncActiveProfileSessionOnly()
        }

    var lastUsername: String
        get() = prefs.getString(KEY_USERNAME, "")
        set(value) {
            prefs.putString(KEY_USERNAME, value)
            syncActiveProfileSessionOnly()
        }

    var terminalFontSize: Float
        get() = prefs.getFloat(KEY_FONT_SIZE, 0f)
        set(value) = prefs.putFloat(KEY_FONT_SIZE, value)

    /**
     * Opt-in for the foreground AI task monitor. Default off: the service keeps
     * a WebSocket and a persistent notification alive, so it must be a choice.
     */
    var aiMonitorEnabled: Boolean
        get() = prefs.getBoolean(KEY_AI_MONITOR, false)
        set(value) = prefs.putBoolean(KEY_AI_MONITOR, value)

    var aiNotifyAwaiting: Boolean
        get() = prefs.getBoolean(KEY_AI_NOTIFY_AWAITING, true)
        set(value) = prefs.putBoolean(KEY_AI_NOTIFY_AWAITING, value)

    var aiNotifyFinished: Boolean
        get() = prefs.getBoolean(KEY_AI_NOTIFY_FINISHED, true)
        set(value) = prefs.putBoolean(KEY_AI_NOTIFY_FINISHED, value)

    var aiNotifyInterrupted: Boolean
        get() = prefs.getBoolean(KEY_AI_NOTIFY_INTERRUPTED, true)
        set(value) = prefs.putBoolean(KEY_AI_NOTIFY_INTERRUPTED, value)

    /** Opt-in userspace Tailscale node for private servers without a public IP. */
    var tailnetEnabled: Boolean
        get() = activeTailnetProfile().enabled
        set(value) = saveActiveTailnet(activeTailnetProfile().copy(enabled = value))

    var tailnetHostname: String
        get() = activeTailnetProfile().hostname
        set(value) = saveActiveTailnet(activeTailnetProfile().copy(hostname = value.trim()))

    var tailnetControlURL: String
        get() = activeTailnetProfile().controlURL
        set(value) = saveActiveTailnet(activeTailnetProfile().copy(controlURL = value.trim().trimEnd('/')))

    var tailnetAuthKey: String
        get() = activeTailnetProfile().authKey
        set(value) = saveActiveTailnet(activeTailnetProfile().copy(authKey = value.trim()))

    /** Runtime endpoint published by TailnetService for every app process. */
    var tailnetProxyAddress: String
        get() = prefs.getString(KEY_TAILNET_PROXY_ADDRESS, "")
        set(value) = prefs.putString(KEY_TAILNET_PROXY_ADDRESS, value.trim())

    var tailnetProxyToken: String
        get() = prefs.getString(KEY_TAILNET_PROXY_TOKEN, "")
        set(value) = prefs.putString(KEY_TAILNET_PROXY_TOKEN, value.trim())

    @Synchronized
    fun activeTailnetProfile(): TailnetProfile {
        ensureMigrated()
        val activeId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
        val profile = loadProfilesRaw().firstOrNull { it.id == activeId }
        return profile?.tailnet ?: loadPendingTailnet()
    }

    @Synchronized
    fun saveActiveTailnet(profile: TailnetProfile) {
        ensureMigrated()
        val normalized = normalizeTailnet(profile)
        val activeId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
        if (activeId.isBlank() || loadProfilesRaw().none { it.id == activeId }) {
            savePendingTailnet(normalized)
            return
        }
        val list = loadProfilesRaw().toMutableList()
        val index = list.indexOfFirst { it.id == activeId }
        if (index < 0) {
            savePendingTailnet(normalized)
            return
        }
        list[index] = list[index].copy(tailnet = normalized)
        saveProfilesRaw(list)
    }

    @Synchronized
    fun saveTailnetForServer(
        normalizedUrl: String,
        profile: TailnetProfile,
        activate: Boolean = false,
    ): ServerProfile? {
        val url = normalizedUrl.trim().trimEnd('/')
        if (url.isBlank()) return null
        ensureMigrated()
        val list = loadProfilesRaw().toMutableList()
        val activeId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
        val index = list.indexOfFirst { sameUrl(it.serverUrl, url) }
        val saved = if (index >= 0) {
            list[index] = list[index].copy(tailnet = normalizeTailnet(profile))
            list[index]
        } else {
            ServerProfile(
                id = UUID.randomUUID().toString(),
                serverUrl = url,
                lastUsedAt = nowProvider(),
                tailnet = normalizeTailnet(profile),
            ).also(list::add)
        }
        saveProfilesRaw(list)
        if (activate) return switchToServer(saved.id) ?: saved
        if (activeId.isBlank() || sameUrl(prefs.getString(KEY_SERVER, ""), url)) {
            prefs.putString(KEY_ACTIVE_SERVER_ID, saved.id)
            prefs.putString(KEY_SERVER, saved.serverUrl)
        }
        return saved
    }

    val deviceId: String
        get() {
            val existing = prefs.getString(KEY_DEVICE, "")
            if (existing.isNotBlank()) return existing
            val created = UUID.randomUUID().toString()
            prefs.putString(KEY_DEVICE, created)
            return created
        }

    fun clearSession() {
        prefs.putBoolean(KEY_LOGGED_IN, false)
        prefs.putString(KEY_COOKIES, "")
        prefs.putString(KEY_CSRF, "")
        syncActiveProfileSessionOnly()
    }

    @Synchronized
    fun activeServerId(): String {
        ensureMigrated()
        return prefs.getString(KEY_ACTIVE_SERVER_ID, "")
    }

    @Synchronized
    fun listServers(): List<ServerProfile> {
        ensureMigrated()
        val activeId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
        return loadProfilesRaw().sortedWith(
            compareByDescending<ServerProfile> { it.id == activeId }
                .thenByDescending { it.lastUsedAt }
                .thenBy { it.displayName().lowercase() },
        )
    }

    @Synchronized
    fun activeServer(): ServerProfile? {
        ensureMigrated()
        val activeId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
        return loadProfilesRaw().firstOrNull { it.id == activeId }
    }

    /**
     * Saves the active login session (URL, username, cookies, CSRF, loggedIn)
     * into the profile list. Reuses the active profile when the server URL
     * matches, or matches an existing profile with the same URL; otherwise
     * creates a new profile and marks it active.
     */
    @Synchronized
    fun commitCurrentSession(preferredName: String? = null): ServerProfile? {
        val url = serverUrl.trim().trimEnd('/')
        if (url.isEmpty()) return null
        ensureMigrated()
        val list = loadProfilesRaw().toMutableList()
        val activeId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
        val now = nowProvider()

        val existingIndex = list.indexOfFirst { it.id == activeId && sameUrl(it.serverUrl, url) }
            .takeIf { it >= 0 }
            ?: list.indexOfFirst { sameUrl(it.serverUrl, url) }

        val updated = if (existingIndex >= 0) {
            val old = list[existingIndex]
            val next = old.copy(
                name = preferredName?.trim()?.takeIf { it.isNotEmpty() } ?: old.name,
                serverUrl = url,
                username = lastUsername.trim(),
                cookieJarJson = cookieJarJson,
                csrfToken = csrfToken,
                loggedIn = loggedIn,
                lastUsedAt = now,
            )
            list[existingIndex] = next
            next
        } else {
            val created = ServerProfile(
                id = UUID.randomUUID().toString(),
                name = preferredName?.trim().orEmpty(),
                serverUrl = url,
                username = lastUsername.trim(),
                cookieJarJson = cookieJarJson,
                csrfToken = csrfToken,
                loggedIn = loggedIn,
                lastUsedAt = now,
                tailnet = loadPendingTailnet(),
            )
            list.add(created)
            clearPendingTailnet()
            created
        }

        saveProfilesRaw(list)
        prefs.putString(KEY_ACTIVE_SERVER_ID, updated.id)
        return updated
    }

    @Synchronized
    fun addServer(
        name: String,
        normalizedUrl: String,
        username: String = "",
        tailnet: TailnetProfile = TailnetProfile(),
    ): ServerProfile {
        val url = normalizedUrl.trim().trimEnd('/')
        require(url.isNotEmpty()) { "服务器地址不能为空" }
        ensureMigrated()
        val list = loadProfilesRaw().toMutableList()
        val now = nowProvider()
        val created = ServerProfile(
            id = UUID.randomUUID().toString(),
            name = name.trim(),
            serverUrl = url,
            username = username.trim(),
            lastUsedAt = now,
            tailnet = normalizeTailnet(tailnet),
        )
        list.add(created)
        saveProfilesRaw(list)
        if (prefs.getString(KEY_ACTIVE_SERVER_ID, "").isBlank()) {
            prefs.putString(KEY_ACTIVE_SERVER_ID, created.id)
        }
        return created
    }

    @Synchronized
    fun updateServer(
        id: String,
        name: String,
        normalizedUrl: String,
        username: String,
        tailnet: TailnetProfile? = null,
    ): ServerProfile? {
        val url = normalizedUrl.trim().trimEnd('/')
        require(url.isNotEmpty()) { "服务器地址不能为空" }
        ensureMigrated()
        val list = loadProfilesRaw().toMutableList()
        val index = list.indexOfFirst { it.id == id }
        if (index < 0) return null
        val old = list[index]
        val urlChanged = !sameUrl(old.serverUrl, url)
        val updated = old.copy(
            name = name.trim(),
            serverUrl = url,
            username = username.trim(),
            // Changing the server URL invalidates cookies bound to the old host.
            cookieJarJson = if (urlChanged) "" else old.cookieJarJson,
            csrfToken = if (urlChanged) "" else old.csrfToken,
            loggedIn = if (urlChanged) false else old.loggedIn,
            tailnet = tailnet?.let(::normalizeTailnet) ?: old.tailnet,
        )
        list[index] = updated
        saveProfilesRaw(list)

        if (prefs.getString(KEY_ACTIVE_SERVER_ID, "") == id) {
            prefs.putString(KEY_SERVER, updated.serverUrl)
            prefs.putString(KEY_USERNAME, updated.username)
            if (urlChanged) {
                prefs.putString(KEY_COOKIES, "")
                prefs.putString(KEY_CSRF, "")
                prefs.putBoolean(KEY_LOGGED_IN, false)
            }
        }
        return updated
    }

    @Synchronized
    fun deleteServer(id: String): Boolean {
        ensureMigrated()
        val activeId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
        if (id == activeId) return false
        val list = loadProfilesRaw().toMutableList()
        val removed = list.removeAll { it.id == id }
        if (removed) saveProfilesRaw(list)
        return removed
    }

    /**
     * Switches the active server profile. Snapshots the current active session
     * back into its profile first, then loads the target profile's URL,
     * username, cookies, CSRF token and login flag into the active slots.
     */
    @Synchronized
    fun switchToServer(id: String): ServerProfile? {
        ensureMigrated()
        val list = loadProfilesRaw().toMutableList()
        val targetIndex = list.indexOfFirst { it.id == id }
        if (targetIndex < 0) return null

        val currentId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
        if (currentId.isNotBlank() && currentId != id) {
            val currentIndex = list.indexOfFirst { it.id == currentId }
            if (currentIndex >= 0) {
                val cur = list[currentIndex]
                list[currentIndex] = cur.copy(
                    serverUrl = prefs.getString(KEY_SERVER, cur.serverUrl).ifBlank { cur.serverUrl },
                    username = prefs.getString(KEY_USERNAME, cur.username),
                    cookieJarJson = prefs.getString(KEY_COOKIES, cur.cookieJarJson),
                    csrfToken = prefs.getString(KEY_CSRF, cur.csrfToken),
                    loggedIn = prefs.getBoolean(KEY_LOGGED_IN, cur.loggedIn),
                )
            }
        }

        val target = list[targetIndex].copy(lastUsedAt = nowProvider())
        list[targetIndex] = target
        saveProfilesRaw(list)

        prefs.putString(KEY_ACTIVE_SERVER_ID, target.id)
        prefs.putString(KEY_SERVER, target.serverUrl)
        prefs.putString(KEY_USERNAME, target.username)
        prefs.putString(KEY_COOKIES, target.cookieJarJson)
        prefs.putString(KEY_CSRF, target.csrfToken)
        prefs.putBoolean(KEY_LOGGED_IN, target.loggedIn)
        return target
    }

    @Synchronized
    private fun ensureMigrated() {
        val existing = loadProfilesRaw().toMutableList()
        if (existing.isNotEmpty()) {
            val activeId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
            if (activeId.isBlank() || existing.none { it.id == activeId }) {
                val currentUrl = prefs.getString(KEY_SERVER, "")
                val matched = existing.firstOrNull { sameUrl(it.serverUrl, currentUrl) } ?: existing.first()
                prefs.putString(KEY_ACTIVE_SERVER_ID, matched.id)
            }
            val selectedId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
            val legacy = legacyTailnetProfile()
            val selectedIndex = existing.indexOfFirst { it.id == selectedId }
            if (legacy != null && selectedIndex >= 0 && existing[selectedIndex].tailnet == TailnetProfile()) {
                existing[selectedIndex] = existing[selectedIndex].copy(tailnet = legacy)
                saveProfilesRaw(existing)
            }
            if (legacy != null) clearLegacyTailnetProfile()
            return
        }
        val legacyUrl = prefs.getString(KEY_SERVER, "").trim().trimEnd('/')
        if (legacyUrl.isEmpty()) return
        val migrated = ServerProfile(
            id = UUID.randomUUID().toString(),
            name = "",
            serverUrl = legacyUrl,
            username = prefs.getString(KEY_USERNAME, "").trim(),
            cookieJarJson = prefs.getString(KEY_COOKIES, ""),
            csrfToken = prefs.getString(KEY_CSRF, ""),
            loggedIn = prefs.getBoolean(KEY_LOGGED_IN, false),
            lastUsedAt = nowProvider(),
            tailnet = legacyTailnetProfile() ?: TailnetProfile(),
        )
        saveProfilesRaw(listOf(migrated))
        clearLegacyTailnetProfile()
        prefs.putString(KEY_ACTIVE_SERVER_ID, migrated.id)
    }

    @Synchronized
    private fun syncActiveProfileSessionOnly() {
        val activeId = prefs.getString(KEY_ACTIVE_SERVER_ID, "")
        if (activeId.isBlank()) return
        val list = loadProfilesRaw().toMutableList()
        val index = list.indexOfFirst { it.id == activeId }
        if (index < 0) return
        val current = list[index]
        val activeUrl = prefs.getString(KEY_SERVER, "").trim().trimEnd('/')
        if (activeUrl.isNotEmpty() && !sameUrl(current.serverUrl, activeUrl)) {
            return
        }
        list[index] = current.copy(
            username = prefs.getString(KEY_USERNAME, current.username),
            cookieJarJson = prefs.getString(KEY_COOKIES, ""),
            csrfToken = prefs.getString(KEY_CSRF, ""),
            loggedIn = prefs.getBoolean(KEY_LOGGED_IN, false),
        )
        saveProfilesRaw(list)
    }

    private fun loadProfilesRaw(): List<ServerProfile> {
        val raw = prefs.getString(KEY_SERVERS, "")
        if (raw.isBlank()) return emptyList()
        return runCatching {
            json.decodeFromString(ListSerializer(ServerProfile.serializer()), raw)
        }.getOrDefault(emptyList())
    }

    private fun saveProfilesRaw(profiles: List<ServerProfile>) {
        val encoded = runCatching {
            json.encodeToString(ListSerializer(ServerProfile.serializer()), profiles)
        }.getOrDefault("[]")
        prefs.putString(KEY_SERVERS, encoded)
    }

    private fun loadPendingTailnet(): TailnetProfile {
        val raw = prefs.getString(KEY_PENDING_TAILNET, "")
        if (raw.isBlank()) return TailnetProfile()
        return runCatching { json.decodeFromString(TailnetProfile.serializer(), raw) }
            .getOrDefault(TailnetProfile())
            .let(::normalizeTailnet)
    }

    private fun savePendingTailnet(profile: TailnetProfile) {
        prefs.putString(KEY_PENDING_TAILNET, json.encodeToString(TailnetProfile.serializer(), profile))
    }

    private fun clearPendingTailnet() {
        prefs.putString(KEY_PENDING_TAILNET, "")
    }

    private fun normalizeTailnet(profile: TailnetProfile): TailnetProfile = profile.copy(
        hostname = profile.hostname.trim().ifBlank { "jeex-android" },
        controlURL = profile.controlURL.trim().trimEnd('/'),
        authKey = profile.authKey.trim(),
    )

    private fun legacyTailnetProfile(): TailnetProfile? {
        val enabled = prefs.getBoolean(KEY_TAILNET_ENABLED, false)
        val hostname = prefs.getString(KEY_TAILNET_HOSTNAME, "")
        val controlURL = prefs.getString(KEY_TAILNET_CONTROL_URL, "")
        val authKey = prefs.getString(KEY_TAILNET_AUTH_KEY, "")
        if (!enabled && hostname.isBlank() && controlURL.isBlank() && authKey.isBlank()) return null
        return normalizeTailnet(TailnetProfile(enabled, hostname, controlURL, authKey))
    }

    private fun clearLegacyTailnetProfile() {
        prefs.putBoolean(KEY_TAILNET_ENABLED, false)
        prefs.putString(KEY_TAILNET_HOSTNAME, "")
        prefs.putString(KEY_TAILNET_CONTROL_URL, "")
        prefs.putString(KEY_TAILNET_AUTH_KEY, "")
    }

    private fun sameUrl(a: String, b: String): Boolean =
        a.trim().trimEnd('/').equals(b.trim().trimEnd('/'), ignoreCase = true)

    private companion object {
        const val KEY_SERVER = "server_url"
        const val KEY_COOKIES = "cookies"
        const val KEY_CSRF = "csrf"
        const val KEY_LOGGED_IN = "logged_in"
        const val KEY_USERNAME = "username"
        const val KEY_DEVICE = "device_id"
        const val KEY_FONT_SIZE = "terminal_font_size"
        const val KEY_AI_MONITOR = "ai_monitor_enabled"
        private const val KEY_AI_NOTIFY_AWAITING = "ai_notify_awaiting"
        private const val KEY_AI_NOTIFY_FINISHED = "ai_notify_finished"
        private const val KEY_AI_NOTIFY_INTERRUPTED = "ai_notify_interrupted"
        private const val KEY_TAILNET_ENABLED = "tailnet_enabled"
        private const val KEY_TAILNET_HOSTNAME = "tailnet_hostname"
        private const val KEY_TAILNET_CONTROL_URL = "tailnet_control_url"
        private const val KEY_TAILNET_AUTH_KEY = "tailnet_auth_key"
        private const val KEY_TAILNET_PROXY_ADDRESS = "tailnet_proxy_address"
        private const val KEY_TAILNET_PROXY_TOKEN = "tailnet_proxy_token"
        private const val KEY_PENDING_TAILNET = "tailnet_pending_profile"
        const val KEY_SERVERS = "server_profiles"
        const val KEY_ACTIVE_SERVER_ID = "active_server_id"

        fun createPreferences(context: Context): SharedPreferences {
            return try {
                val key = MasterKey.Builder(context)
                    .setKeyScheme(MasterKey.KeyScheme.AES256_GCM)
                    .build()
                EncryptedSharedPreferences.create(
                    context,
                    "jeex_auth",
                    key,
                    EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
                    EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
                )
            } catch (error: Throwable) {
                context.getSharedPreferences("jeex_auth_plain", Context.MODE_PRIVATE)
            }
        }
    }
}
