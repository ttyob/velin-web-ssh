package app.jeex.terminal.feature

import android.content.Context
import android.content.SharedPreferences
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.feature.files.EditorDraftStore
import app.jeex.terminal.feature.hosts.HostsCache
import app.jeex.terminal.feature.hosts.HostsCacheSnapshot
import app.jeex.terminal.feature.sessions.SessionListCache
import app.jeex.terminal.feature.sessions.SessionListCacheSnapshot
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.mockito.ArgumentMatchers.anyInt
import org.mockito.ArgumentMatchers.anyString
import org.mockito.Mockito.`when`
import org.mockito.Mockito.mock

class MobilePersistenceTest {
    @get:Rule val temporary = TemporaryFolder()
    private val json = Json { ignoreUnknownKeys = true }

    private fun context(): Context {
        val context = mock(Context::class.java)
        `when`(context.applicationContext).thenReturn(context)
        `when`(context.filesDir).thenReturn(temporary.root)
        val stores = mutableMapOf<String, SharedPreferences>()
        `when`(context.getSharedPreferences(anyString(), anyInt())).thenAnswer { call ->
            stores.getOrPut(call.getArgument(0)) {
                val values = mutableMapOf<String, String?>()
                val prefs = mock(SharedPreferences::class.java)
                val editor = mock(SharedPreferences.Editor::class.java)
                `when`(prefs.getString(anyString(), org.mockito.ArgumentMatchers.nullable(String::class.java))).thenAnswer {
                    values[it.getArgument(0)] ?: it.getArgument<String?>(1)
                }
                `when`(prefs.edit()).thenReturn(editor)
                `when`(editor.putString(anyString(), anyString())).thenAnswer {
                    values[it.getArgument(0)] = it.getArgument(1)
                    editor
                }
                prefs
            }
        }
        return context
    }

    @Test
    fun editorDraftSurvivesRecreationAndSeparatesServerAccountHostAndPath() {
        val context = context()
        val scope = "server\u0000account\u0000host\u0000/project/main.kt"
        EditorDraftStore(context).save(scope, "未保存的修改\nsecond line")
        assertEquals("未保存的修改\nsecond line", EditorDraftStore(context).load(scope))
        for (other in listOf(
            "server2\u0000account\u0000host\u0000/project/main.kt",
            "server\u0000account2\u0000host\u0000/project/main.kt",
            "server\u0000account\u0000host2\u0000/project/main.kt",
            "server\u0000account\u0000host\u0000/project/other.kt",
        )) assertNull(EditorDraftStore(context).load(other))
        EditorDraftStore(context).save(scope, "")
        assertEquals("", EditorDraftStore(context).load(scope))
        EditorDraftStore(context).clear(scope)
        assertNull(EditorDraftStore(context).load(scope))
    }

    @Test
    fun sessionListCacheKeepsDetachedSessionsAndIsolatesServerAndAccount() {
        val context = context()
        val saved = SessionListCacheSnapshot(
            sessions = listOf(SessionRecord(id = "detached", status = "detached")),
            hosts = listOf(Host(id = "host", name = "Host")), syncedAt = 42L,
        )
        SessionListCache(context, json, "server\u0000account").save(saved)
        assertEquals(saved, SessionListCache(context, json, "server\u0000account").load())
        assertNull(SessionListCache(context, json, "server2\u0000account").load())
        assertNull(SessionListCache(context, json, "server\u0000account2").load())
    }

    @Test
    fun hostsCacheKeepsAnEmptySyncedListAndIsolatesServerAndAccount() {
        val context = context()
        val saved = HostsCacheSnapshot(hosts = listOf(Host(id = "host", name = "Host")), syncedAt = 42L)
        HostsCache(context, json, "server\u0000account").save(saved)
        assertEquals(saved, HostsCache(context, json, "server\u0000account").load())
        assertNull(HostsCache(context, json, "server2\u0000account").load())
        assertNull(HostsCache(context, json, "server\u0000account2").load())
        val empty = HostsCacheSnapshot(syncedAt = 43L)
        HostsCache(context, json, "server\u0000account").save(empty)
        assertEquals(empty, HostsCache(context, json, "server\u0000account").load())
    }
}
