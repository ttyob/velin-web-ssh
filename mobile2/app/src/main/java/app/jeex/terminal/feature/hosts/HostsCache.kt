package app.jeex.terminal.feature.hosts

import android.content.Context
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.WebService
import java.security.MessageDigest
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

@Serializable
internal data class HostsCacheSnapshot(
    val version: Int = 1,
    val hosts: List<Host> = emptyList(),
    val webServices: List<WebService> = emptyList(),
    val syncedAt: Long = 0L,
)

internal class HostsCache(
    context: Context,
    private val json: Json,
    scope: String,
) {
    private val prefs = context.applicationContext
        .getSharedPreferences("jeex_hosts_cache", Context.MODE_PRIVATE)
    private val key = "snapshot_" + digest(scope)

    fun load(): HostsCacheSnapshot? = runCatching {
        prefs.getString(key, null)
            ?.let { json.decodeFromString(HostsCacheSnapshot.serializer(), it) }
            ?.takeIf { it.version == 1 }
    }.getOrNull()

    fun save(snapshot: HostsCacheSnapshot) {
        runCatching {
            prefs.edit().putString(
                key,
                json.encodeToString(HostsCacheSnapshot.serializer(), snapshot.copy(version = 1)),
            ).apply()
        }
    }

    private fun digest(value: String): String = MessageDigest.getInstance("SHA-256")
        .digest(value.toByteArray(Charsets.UTF_8))
        .joinToString("") { "%02x".format(it) }
}
