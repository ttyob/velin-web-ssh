package app.jeex.terminal.feature.ai

import android.content.Context
import androidx.compose.runtime.Immutable
import app.jeex.terminal.core.net.AuthStore
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json

/** Local recency and favorites. These preferences never gate opening a session. */
@Immutable
@Serializable
internal data class AiBinding(
    val sessionId: String = "",
    val hostId: String = "",
    val hostName: String = "",
    val title: String = "",
    val cli: String = "",
    val label: String = "",
    val directory: String = "",
    val boundAt: Long = 0L,
    val lastUsedAt: Long = 0L,
    // Existing records predate favorites, so migrate them as favorites.
    val favorite: Boolean = true,
    val pinned: Boolean = false,
)

/**
 * Bindings are scoped to the server and account, so switching accounts never
 * exposes another user's conversations.
 */
internal class AiBindingStore(
    context: Context,
    private val json: Json,
    auth: AuthStore,
) {
    private val prefs = context.getSharedPreferences("jeex_terminal", Context.MODE_PRIVATE)
    private val key = "aiBindings|" + auth.serverUrl + "|" + auth.lastUsername
    private val serializer = ListSerializer(AiBinding.serializer())

    fun load(): List<AiBinding> {
        val raw = prefs.getString(key, null) ?: return emptyList()
        return runCatching { json.decodeFromString(serializer, raw) }
            .getOrDefault(emptyList())
            .filter { it.sessionId.isNotBlank() }
    }

    fun upsert(binding: AiBinding, markUsed: Boolean = true): List<AiBinding> {
        val now = System.currentTimeMillis()
        val existing = load()
        val previous = existing.firstOrNull { it.sessionId == binding.sessionId }
        val merged = binding.copy(
            boundAt = previous?.boundAt?.takeIf { it > 0L } ?: binding.boundAt,
            lastUsedAt = if (markUsed) now else binding.lastUsedAt,
        )
        val next = existing.filterNot { it.sessionId == merged.sessionId } + merged
        save(next)
        return next.sortedByDescending { it.lastUsedAt }
    }

    fun remove(sessionId: String): List<AiBinding> {
        val next = load().filterNot { it.sessionId == sessionId }
        save(next)
        return next
    }

    /** Refreshes recency at most once a minute to avoid a write on every frame. */
    fun touch(sessionId: String): List<AiBinding> {
        val current = load()
        val target = current.firstOrNull { it.sessionId == sessionId } ?: return current
        if (System.currentTimeMillis() - target.lastUsedAt < 60_000L) return current
        val next = current.map {
            if (it.sessionId == sessionId) it.copy(lastUsedAt = System.currentTimeMillis()) else it
        }
        save(next)
        return next
    }

    private fun save(bindings: List<AiBinding>) {
        prefs.edit().putString(key, json.encodeToString(serializer, bindings)).apply()
    }
}
