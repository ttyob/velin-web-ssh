package app.jeex.terminal.feature.ai

import android.content.Context
import android.content.ContextWrapper
import androidx.activity.ComponentActivity
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalContext
import app.jeex.terminal.feature.pip.SessionPictureInPicture
import app.jeex.terminal.feature.pip.LocalSessionPictureInPicture
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.AiMessage
import app.jeex.terminal.core.model.AiStream
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.AuthKeyValue
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi
import java.io.File
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.encodeToString
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AiConversationEntryTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun cachedMessageSurvivesDelayedSessionVerificationAndLiveSnapshot() {
        val base = InstrumentationRegistry.getInstrumentation().targetContext
        val suffix = "ai-entry-test-${UUID.randomUUID()}"
        val cache = File(base.cacheDir, suffix).apply { mkdirs() }
        // Keep the phone's actual accounts, bindings and cached conversations untouched.
        val context = object : ContextWrapper(compose.activity) {
            override fun getCacheDir(): File = cache
            override fun getSharedPreferences(name: String, mode: Int) =
                base.getSharedPreferences("$suffix-$name", mode)
        }
        val auth = AuthStore(MemoryAuth())
        val api = JeexApi(auth)
        val metadata = CountDownLatch(1)
        val connected = CountDownLatch(1)
        val socket = AtomicReference<WebSocket>()
        val server = MockWebServer()
        val session = SessionRecord(id = "entry-session", hostId = "entry-host", name = "Entry", status = "attached")
        val cached = AiMessage(id = "cached", role = "assistant", content = "Cached reply must remain mounted")
        val live = AiMessage(id = "live", role = "assistant", content = "Fresh server reply")
        val info = AiInfo(available = true, inputAvailable = true, cli = "claude", label = "Claude Code", directory = "/project")
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when {
                request.path == "/api/sessions" -> {
                    check(metadata.await(15, TimeUnit.SECONDS))
                    MockResponse().setBody(api.json.encodeToString(listOf(session)))
                }
                request.path?.startsWith("/ws/") == true -> MockResponse().withWebSocketUpgrade(object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        socket.set(webSocket)
                        connected.countDown()
                    }
                })
                request.path == "/api/sessions/${session.id}/ai-conversation" ->
                    MockResponse().setBody(api.json.encodeToString(info))
                else -> MockResponse().setBody("[]")
            }
        }
        server.start()
        auth.serverUrl = server.url("/").toString().trimEnd('/')
        auth.lastUsername = "entry-test"
        auth.csrfToken = "entry-test"
        AiBindingStore(context, api.json, auth).upsert(AiBinding(
            sessionId = session.id, hostId = session.hostId, title = session.name,
            cli = info.cli, label = info.label, directory = info.directory,
        ))
        AiConversationStore(cache, api.json, auth.serverUrl + "\u0000" + auth.lastUsername).save(
            AiConversationSnapshot(sessionId = session.id, cli = info.cli, label = info.label,
                directory = info.directory, generation = "source", messages = listOf(cached)),
        )
        fun messageNodeId(text: String): Int? = compose.onAllNodesWithText(
            text, substring = true, useUnmergedTree = true,
        ).fetchSemanticsNodes().firstOrNull()?.id
        val pip = SessionPictureInPicture(compose.activity)
        try {
            compose.setContent {
                CompositionLocalProvider(LocalContext provides context, LocalSessionPictureInPicture provides pip) {
                    MaterialTheme(colorScheme = darkColorScheme()) {
                        AiScreen(api = api, onBack = {}, onOpenTerminal = {}, onOpenFiles = { _, _, _, _ -> })
                    }
                }
            }
            compose.waitUntil(10_000) { messageNodeId(cached.content) != null }
            compose.waitForIdle()
            val before = messageNodeId(cached.content)
            assertNotNull(before)
            // Metadata now enables terminal actions and changes cached -> attached.
            metadata.countDown()
            compose.waitUntil(10_000) { connected.count == 0L }
            compose.waitForIdle()
            compose.onNodeWithContentDescription("打开终端").assertExists()
            assertEquals("Verification must preserve the rendered cached node", before, messageNodeId(cached.content))

            val stream = AiStream(changed = true, replace = true, replaceScope = "all",
                generation = "source", record = "record", signature = "fresh", cli = info.cli,
                directory = info.directory, turnState = "idle", messages = listOf(cached, live))
            socket.get().send("{\"type\":\"stream\"," + api.json.encodeToString(stream).drop(1))
            compose.waitUntil(10_000) { messageNodeId(live.content) != null }
            assertEquals("Live updates must reuse unchanged cached message nodes", before, messageNodeId(cached.content))

            val draft = "Unsent draft survives picture in picture"
            compose.onNode(hasSetTextAction()).performTextInput(draft)
            compose.runOnIdle { pip.onModeChanged(true) }
            compose.waitUntil(5_000) { messageNodeId("就绪") != null }
            // Continue receiving remote output while the full conversation is hidden.
            val next = live.copy(id = "next", content = "Reply received inside the small window")
            val pipStream = stream.copy(signature = "pip-update", messages = listOf(cached, live, next))
            socket.get().send("{\"type\":\"stream\"," + api.json.encodeToString(pipStream).drop(1))
            compose.waitUntil(10_000) { messageNodeId(next.content) != null }
            compose.runOnIdle { pip.onModeChanged(false) }
            compose.onNode(hasSetTextAction()).assertTextContains(draft)
            assertEquals("PiP must keep the transcript mounted", before, messageNodeId(cached.content))

        } finally {
            pip.dispose()
            metadata.countDown()
            socket.get()?.close(1000, "test complete")
            compose.runOnIdle { compose.activity.setContentView(android.widget.FrameLayout(compose.activity)) }
            server.shutdown()
            base.deleteSharedPreferences("$suffix-jeex_terminal")
            cache.deleteRecursively()
        }
    }

    private class MemoryAuth : AuthKeyValue {
        private val values = java.util.concurrent.ConcurrentHashMap<String, Any>()
        override fun getString(key: String, default: String) = values[key] as? String ?: default
        override fun putString(key: String, value: String) { values[key] = value }
        override fun getBoolean(key: String, default: Boolean) = values[key] as? Boolean ?: default
        override fun putBoolean(key: String, value: Boolean) { values[key] = value }
        override fun getFloat(key: String, default: Float) = values[key] as? Float ?: default
        override fun putFloat(key: String, value: Float) { values[key] = value }
    }
}
