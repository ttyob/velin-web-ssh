package app.jeex.terminal.feature.files

import android.content.Context
import android.graphics.Typeface
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.viewinterop.AndroidView
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import io.github.rosemoe.sora.event.ContentChangeEvent
import io.github.rosemoe.sora.event.PublishSearchResultEvent
import io.github.rosemoe.sora.event.SelectionChangeEvent
import io.github.rosemoe.sora.langs.textmate.TextMateColorScheme
import io.github.rosemoe.sora.langs.textmate.TextMateLanguage
import io.github.rosemoe.sora.langs.textmate.registry.FileProviderRegistry
import io.github.rosemoe.sora.langs.textmate.registry.GrammarRegistry
import io.github.rosemoe.sora.langs.textmate.registry.ThemeRegistry
import io.github.rosemoe.sora.langs.textmate.registry.model.ThemeModel
import io.github.rosemoe.sora.langs.textmate.registry.provider.AssetsFileResolver
import io.github.rosemoe.sora.widget.CodeEditor
import io.github.rosemoe.sora.widget.schemes.EditorColorScheme
import kotlinx.coroutines.CancellationException
import org.eclipse.tm4e.core.registry.IThemeSource

internal object EditorLanguages {
    private var loaded = false

    @Synchronized
    fun load(context: Context) {
        if (loaded) return
        FileProviderRegistry.getInstance().addFileProvider(AssetsFileResolver(context.applicationContext.assets))
        val registry = ThemeRegistry.getInstance()
        for (name in listOf("dark", "light")) {
            val path = "editor/$name.json"
            context.assets.open(path).use { stream ->
                registry.loadTheme(ThemeModel(IThemeSource.fromInputStream(stream, path, null), name).apply {
                    isDark = name == "dark"
                })
            }
        }
        registry.setTheme("dark")
        GrammarRegistry.getInstance().loadGrammars("editor/languages.json")
        loaded = true
    }
}

@Composable
internal fun CodeEditorView(
    path: String,
    text: String,
    readOnly: Boolean,
    wordWrap: Boolean,
    onChange: (String) -> Unit,
    onReady: (CodeEditor?) -> Unit,
    onStateChange: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val colors = MaterialTheme.colorScheme
    val dark = colors.background.luminance() < 0.5f
    val change by rememberUpdatedState(onChange)
    val stateChange by rememberUpdatedState(onStateChange)
    var ready by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<String?>(null) }
    var retry by remember { mutableStateOf(0) }
    LaunchedEffect(retry) {
        failure = null
        try {
            // Sora's global TextMate registries are shared with the editor and
            // are not safe to initialize from a background coroutine. Keep the
            // one-time registration on the main thread.
            EditorLanguages.load(context)
            ready = true
        } catch (error: Exception) {
            if (error is CancellationException) throw error
            failure = error.message ?: "无法加载代码编辑器"
        }
    }
    if (!ready) {
        if (failure != null) ErrorBlock(failure.orEmpty()) { retry++ } else LoadingBlock("加载编辑器…")
        return
    }

    val language = remember(path) { codeEditorLanguage(path, text) }
    val editor = remember(context, path) {
        ThemeRegistry.getInstance().setTheme(if (dark) "dark" else "light")
        CodeEditor(context).apply {
            typefaceText = Typeface.createFromAsset(context.assets, "fonts/JetBrainsMono-Regular.ttf")
            typefaceLineNumber = typefaceText
            setTextSize(13f)
            setLineSpacing(2f, 1.15f)
            isLineNumberEnabled = true
            tabWidth = 4
            isWordwrap = wordWrap
            isEditable = !readOnly
            colorScheme = TextMateColorScheme.create(ThemeRegistry.getInstance())
            language.scope?.let { setEditorLanguage(TextMateLanguage.create(it, false)) }
            setText(text)
            subscribeEvent(ContentChangeEvent::class.java) { _, _ ->
                change(this.text.toString())
                stateChange()
            }
            subscribeEvent(SelectionChangeEvent::class.java) { _, _ -> stateChange() }
            subscribeEvent(PublishSearchResultEvent::class.java) { _, _ -> stateChange() }
        }
    }
    DisposableEffect(editor) {
        onReady(editor)
        onDispose {
            onReady(null)
            editor.release()
        }
    }
    LaunchedEffect(editor, colors, dark) {
        ThemeRegistry.getInstance().setTheme(if (dark) "dark" else "light")
        editor.colorScheme.apply {
            setColor(EditorColorScheme.WHOLE_BACKGROUND, colors.background.toArgb())
            setColor(EditorColorScheme.TEXT_NORMAL, colors.onBackground.toArgb())
            setColor(EditorColorScheme.LINE_NUMBER_BACKGROUND, colors.surfaceContainerLow.toArgb())
            setColor(EditorColorScheme.LINE_NUMBER, colors.onSurfaceVariant.toArgb())
            setColor(EditorColorScheme.LINE_NUMBER_CURRENT, colors.primary.toArgb())
            setColor(EditorColorScheme.LINE_DIVIDER, colors.outlineVariant.toArgb())
            setColor(EditorColorScheme.CURRENT_LINE, colors.surfaceContainerLow.toArgb())
            setColor(EditorColorScheme.SELECTION_INSERT, colors.primary.toArgb())
            setColor(EditorColorScheme.SELECTION_HANDLE, colors.primary.toArgb())
        }
    }
    AndroidView(
        factory = { editor },
        modifier = modifier,
        update = { view ->
            view.isEditable = !readOnly
            view.isWordwrap = wordWrap
            if (view.text.toString() != text) view.setText(text)
        },
    )
}
