package app.jeex.terminal.core.net

import kotlinx.serialization.Serializable

/**
 * Saved Jeex server instance with its own isolated login session (cookies + CSRF).
 * Stored inside [AuthStore]'s encrypted preferences so credentials stay protected at rest.
 */
@Serializable
data class ServerProfile(
    val id: String,
    val name: String = "",
    val serverUrl: String,
    val username: String = "",
    val cookieJarJson: String = "",
    val csrfToken: String = "",
    val loggedIn: Boolean = false,
    val lastUsedAt: Long = 0L,
) {
    fun displayAddress(): String = serverUrl
        .removePrefix("https://")
        .removePrefix("http://")
        .trimEnd('/')
        .ifBlank { serverUrl }

    fun displayName(): String = name.trim().ifBlank { displayAddress() }
}

interface AuthKeyValue {
    fun getString(key: String, default: String = ""): String
    fun putString(key: String, value: String)
    fun getBoolean(key: String, default: Boolean = false): Boolean
    fun putBoolean(key: String, value: Boolean)
    fun getFloat(key: String, default: Float = 0f): Float
    fun putFloat(key: String, value: Float)
}
