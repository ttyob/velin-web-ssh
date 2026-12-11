package app.jeex.terminal.feature.sessions

import android.content.Context
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.LocalTerminalInfo
import app.jeex.terminal.core.model.SessionRecord
import java.security.MessageDigest
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

@Serializable
internal data class SessionListCacheSnapshot(
    val version: Int = 1,
    val sessions: List<SessionRecord> = emptyList(),
    val hosts: List<Host> = emptyList(),
    val localTerminal: LocalTerminalInfo? = null,
    val syncedAt: Long = 0L,
)

internal class SessionListCache(
    context: Context,
    private val json: Json,
    scope: String,
) {
    private val prefs = context.applicationContext
        .getSharedPreferences("jeex_session_list_cache", Context.MODE_PRIVATE)
    private val key = "snapshot_" + digest(scope)

    fun load(): SessionListCacheSnapshot? = runCatching {
        prefs.getString(key, null)
            ?.let { json.decodeFromString(SessionListCacheSnapshot.serializer(), it) }
            ?.takeIf { it.version == 1 }
    }.getOrNull()

    fun save(snapshot: SessionListCacheSnapshot) {
        runCatching {
            prefs.edit().putString(
                key,
                json.encodeToString(SessionListCacheSnapshot.serializer(), snapshot.copy(version = 1)),
            ).apply()
        }
    }

    private fun digest(value: String): String = MessageDigest.getInstance("SHA-256")
        .digest(value.toByteArray(Charsets.UTF_8))
        .joinToString("") { "%02x".format(it) }
}
