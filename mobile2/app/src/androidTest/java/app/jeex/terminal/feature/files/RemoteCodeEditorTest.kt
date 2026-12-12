package app.jeex.terminal.feature.files

import android.graphics.Bitmap
import android.view.View
import android.view.ViewGroup
import androidx.activity.ComponentActivity
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.jeex.terminal.core.model.RemoteTextFile
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi
import io.github.rosemoe.sora.langs.textmate.registry.GrammarRegistry
import io.github.rosemoe.sora.widget.CodeEditor
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

@RunWith(AndroidJUnit4::class)
class RemoteCodeEditorTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun allBundledGrammarsLoadAndTokenize() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        EditorLanguages.load(context)
        val definitions = JSONObject(context.assets.open("editor/languages.json").bufferedReader().use { it.readText() })
            .getJSONArray("languages")
        for (index in 0 until definitions.length()) {
            val scope = definitions.getJSONObject(index).getString("scopeName")
            val grammar = GrammarRegistry.getInstance().findGrammar(scope)
            assertNotNull(scope, grammar)
            assertTrue(scope, grammar!!.tokenizeLine("const message = \"hello\"; // comment").tokens.isNotEmpty())
        }
        val javascript = GrammarRegistry.getInstance().findGrammar("source.js")!!
        val tokens = javascript.tokenizeLine("const message = \"hello\";").tokens
        assertTrue(tokens.any { token -> token.scopes.any { it.startsWith("string") } })
        assertTrue(tokens.any { token -> token.scopes.any { it.startsWith("storage") || it.startsWith("keyword") } })
    }

    @Test
    fun editorSupportsLineNumbersHighlightUndoSearchAndVersionedSave() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val original = "// Jeex Terminal\nconst message = \"hello\";\nfunction greet(name) {\n    return message + name;\n}\n"
        val auth = AuthStore(context)
        val server = MockWebServer()
        var saved = ""
        var savedVersion: String? = null
        val api = JeexApi(auth)
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                if (request.path == "/api/csrf") return MockResponse().setBody("{\"token\":\"editor-test\"}")
                if (request.method == "PUT") {
                    saved = request.body.readUtf8()
                    savedVersion = request.getHeader("If-Match")
                }
                return MockResponse().setBody(api.json.encodeToString(RemoteTextFile(
                    path = "/project/example.js", content = saved.ifEmpty { original },
                    version = if (saved.isEmpty()) "v1" else "v2",
                )))
            }
        }
        server.start()
        auth.serverUrl = server.url("/").toString()
        auth.csrfToken = "editor-test"
        try {
            compose.setContent {
                MaterialTheme(colorScheme = darkColorScheme()) {
                    RemoteEditorScreen(api, "host-test", "Development", null, "/project/example.js", {})
                }
            }
            var native: CodeEditor? = null
            compose.waitUntil(30_000) {
                compose.runOnIdle { native = findEditor(compose.activity.window.decorView) }
                native != null
            }
            compose.runOnIdle {
                // Opening a file must not ask Sora for match counts before a
                // query exists (EditorSearcher throws "pattern not set").
                assertFalse(native!!.searcher.hasQuery())
                assertTrue(native!!.isLineNumberEnabled)
                assertEquals(6, native!!.text.lineCount)
                native!!.setSelection(1, 0)
                native!!.insertText("// note\n", 8)
            }
            compose.onNodeWithContentDescription("撤销").performClick()
            compose.runOnIdle { assertEquals(original, native!!.text.toString()) }
            compose.onNodeWithContentDescription("重做").performClick()
            compose.runOnIdle { assertTrue(native!!.text.toString().contains("// note")) }
            compose.onNodeWithContentDescription("查找").performClick()
            compose.onNodeWithText("查找").performTextInput("message")
            compose.waitUntil(10_000) {
                var count = 0
                compose.runOnIdle { count = if (native!!.searcher.hasQuery()) native!!.searcher.matchedPositionCount else 0 }
                count == 2
            }
            compose.onNodeWithContentDescription("下一个匹配").performClick()
            compose.onNodeWithText("message").performTextClearance()
            compose.waitUntil(10_000) {
                var hasQuery = true
                compose.runOnIdle { hasQuery = native!!.searcher.hasQuery() }
                !hasQuery
            }
            compose.onNodeWithText("查找").performTextInput("message")
            compose.waitUntil(10_000) {
                var count = 0
                compose.runOnIdle { count = if (native!!.searcher.hasQuery()) native!!.searcher.matchedPositionCount else 0 }
                count == 2
            }
            compose.onNodeWithContentDescription("关闭查找").performClick()
            compose.waitUntil(10_000) {
                var hasQuery = true
                compose.runOnIdle { hasQuery = native!!.searcher.hasQuery() }
                !hasQuery
            }
            compose.onNodeWithContentDescription("保存").performClick()
            compose.waitUntil(10_000) { savedVersion != null }
            assertEquals("v1", savedVersion)
            assertTrue(saved.contains("// note"))
            compose.waitForIdle()
            val screenshot = compose.onRoot().captureToImage().asAndroidBitmap()
            File(context.getExternalFilesDir(null), "editor-test.png").outputStream().use {
                screenshot.compress(Bitmap.CompressFormat.PNG, 100, it)
            }
        } finally {
            server.shutdown()
        }
    }

    private fun findEditor(view: View): CodeEditor? {
        if (view is CodeEditor) return view
        if (view is ViewGroup) for (index in 0 until view.childCount) {
            findEditor(view.getChildAt(index))?.let { return it }
        }
        return null
    }
}
