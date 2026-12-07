package app.jeex.terminal.core.net

import android.content.Context
import android.content.SharedPreferences
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import java.util.UUID

/**
 * Small persistence surface for the client: server address, cookies, CSRF token
 * and a stable device id used by the terminal input acknowledgement protocol.
 */
class AuthStore(context: Context) {

    private val prefs: SharedPreferences = createPreferences(context)

    private fun createPreferences(context: Context): SharedPreferences {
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

    var serverUrl: String
        get() = prefs.getString(KEY_SERVER, "") ?: ""
        set(value) = prefs.edit().putString(KEY_SERVER, value).apply()

    var cookieJarJson: String
        get() = prefs.getString(KEY_COOKIES, "") ?: ""
        set(value) = prefs.edit().putString(KEY_COOKIES, value).apply()

    var csrfToken: String
        get() = prefs.getString(KEY_CSRF, "") ?: ""
        set(value) = prefs.edit().putString(KEY_CSRF, value).apply()

    var loggedIn: Boolean
        get() = prefs.getBoolean(KEY_LOGGED_IN, false)
        set(value) = prefs.edit().putBoolean(KEY_LOGGED_IN, value).apply()

    var lastUsername: String
        get() = prefs.getString(KEY_USERNAME, "") ?: ""
        set(value) = prefs.edit().putString(KEY_USERNAME, value).apply()

    var terminalFontSize: Float
        get() = prefs.getFloat(KEY_FONT_SIZE, 0f)
        set(value) = prefs.edit().putFloat(KEY_FONT_SIZE, value).apply()

    val deviceId: String
        get() {
            val existing = prefs.getString(KEY_DEVICE, null)
            if (!existing.isNullOrBlank()) return existing
            val created = UUID.randomUUID().toString()
            prefs.edit().putString(KEY_DEVICE, created).apply()
            return created
        }

    fun clearSession() {
        loggedIn = false
        cookieJarJson = ""
        csrfToken = ""
    }

    private companion object {
        const val KEY_SERVER = "server_url"
        const val KEY_COOKIES = "cookies"
        const val KEY_CSRF = "csrf"
        const val KEY_LOGGED_IN = "logged_in"
        const val KEY_USERNAME = "username"
        const val KEY_DEVICE = "device_id"
        const val KEY_FONT_SIZE = "terminal_font_size"
    }
}

