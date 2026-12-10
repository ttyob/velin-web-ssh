package app.jeex.terminal.feature.ai

import android.net.Uri
import android.text.Spanned
import android.text.method.LinkMovementMethod
import android.text.util.Linkify
import android.util.TypedValue
import android.widget.TextView
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import app.jeex.terminal.core.net.JeexApi
import io.noties.markwon.AbstractMarkwonPlugin
import io.noties.markwon.Markwon
import io.noties.markwon.MarkwonConfiguration
import io.noties.markwon.core.MarkwonTheme
import io.noties.markwon.ext.strikethrough.StrikethroughPlugin
import io.noties.markwon.ext.tables.TablePlugin
import io.noties.markwon.ext.tasklist.TaskListPlugin
import io.noties.markwon.html.HtmlPlugin
import io.noties.markwon.image.AsyncDrawableScheduler
import io.noties.markwon.image.ImageItem
import io.noties.markwon.image.ImagesPlugin
import io.noties.markwon.image.SchemeHandler
import io.noties.markwon.linkify.LinkifyPlugin
import io.noties.markwon.image.destination.ImageDestinationProcessor
import kotlinx.coroutines.runBlocking
import org.commonmark.ext.gfm.tables.TableBlock
import org.commonmark.node.FencedCodeBlock
import org.commonmark.node.IndentedCodeBlock
import org.commonmark.node.Node
import org.commonmark.node.Document

internal sealed interface AiMarkdownBlock {
    data class Content(val node: Node, val rendered: Spanned? = null) : AiMarkdownBlock
    data class Code(val language: String, val code: String) : AiMarkdownBlock
}

// Keep complete nested documents in Markwon. Separate top-level code and
// tables only for copy/fullscreen controls and horizontal table scrolling.
internal fun aiMarkdownBlocks(document: Node): List<AiMarkdownBlock> {
    val blocks = mutableListOf<AiMarkdownBlock>()
    var content = Document()
    fun flush() {
        if (content.firstChild != null) blocks += AiMarkdownBlock.Content(content)
        content = Document()
    }
    var node = document.firstChild
    while (node != null) {
        val next = node.next
        node.unlink()
        when (node) {
            is FencedCodeBlock -> {
                flush()
                blocks += AiMarkdownBlock.Code(node.info.trim().substringBefore(' '), node.literal.removeSuffix("\n"))
            }
            is IndentedCodeBlock -> {
                flush()
                blocks += AiMarkdownBlock.Code("", node.literal.removeSuffix("\n"))
            }
            is TableBlock -> {
                flush()
                blocks += AiMarkdownBlock.Content(node)
            }
            else -> content.appendChild(node)
        }
        node = next
    }
    flush()
    return blocks
}

@Composable
internal fun rememberAiMarkdown(
    api: JeexApi,
    hostId: String,
    sessionId: String,
    directory: String,
    onLink: (String) -> Unit,
): Markwon {
    val context = LocalContext.current
    val colors = MaterialTheme.colorScheme
    val openLink by rememberUpdatedState(onLink)
    return remember(context, api, hostId, sessionId, directory, colors) {
        Markwon.builder(context)
            .usePlugin(TablePlugin.create { theme ->
                theme.tableBorderColor(colors.outlineVariant.toArgb())
                    .tableBorderWidth(1)
                    .tableCellPadding((8 * context.resources.displayMetrics.density).toInt())
                    .tableHeaderRowBackgroundColor(colors.surfaceContainerHigh.toArgb())
                    .tableOddRowBackgroundColor(colors.surfaceContainerLow.toArgb())
                    .tableEvenRowBackgroundColor(colors.surface.toArgb())
            })
            .usePlugin(TaskListPlugin.create(colors.primary.toArgb(), colors.onSurfaceVariant.toArgb(), colors.onPrimary.toArgb()))
            .usePlugin(StrikethroughPlugin.create())
            .usePlugin(LinkifyPlugin.create(Linkify.WEB_URLS or Linkify.EMAIL_ADDRESSES))
            .usePlugin(HtmlPlugin.create())
            .usePlugin(ImagesPlugin.create { images ->
                // File URLs in a remote transcript must never read this phone.
                images.removeSchemeHandler("file")
                images.addSchemeHandler(object : SchemeHandler() {
                    override fun supportedSchemes(): Collection<String> = listOf("jeex-remote")
                    override fun handle(raw: String, uri: Uri): ImageItem {
                        val remote = resolveAiMarkdownLink(raw, directory) as? AiMarkdownLink.RemoteFile
                            ?: error("无法定位远程图片")
                        // Markwon invokes handlers on its image-loading executor.
                        val bytes = runBlocking { api.sftpPreviewImageBytes(hostId, remote.path, sessionId) }
                        return ImageItem.withDecodingNeeded(null, bytes.inputStream())
                    }
                })
            })
            .usePlugin(object : AbstractMarkwonPlugin() {
                override fun configureTheme(builder: MarkwonTheme.Builder) {
                    builder.linkColor(colors.primary.toArgb())
                        .codeTextColor(colors.onSurface.toArgb())
                        .codeBackgroundColor(colors.surfaceContainerHigh.toArgb())
                        .blockQuoteColor(colors.primary.toArgb())
                        .headingTextSizeMultipliers(floatArrayOf(1.4f, 1.25f, 1.12f, 1.05f, 1f, 1f))
                }

                override fun configureConfiguration(builder: MarkwonConfiguration.Builder) {
                    builder.linkResolver { _, link -> openLink(link) }
                    builder.imageDestinationProcessor(object : ImageDestinationProcessor() {
                        override fun process(destination: String): String {
                            val link = resolveAiMarkdownLink(destination, directory)
                            return if (link is AiMarkdownLink.RemoteFile) {
                                Uri.Builder().scheme("jeex-remote").path(link.path).build().toString()
                            } else destination
                        }
                    })
                }
            })
            .build()
    }
}

@Composable
internal fun AiMarkdownText(
    markwon: Markwon,
    markdown: String,
    textColor: Color,
    modifier: Modifier = Modifier,
) {
    val node = remember(markwon, markdown) { markwon.parse(markdown) }
    AiMarkdownNode(markwon, node, textColor, modifier)
}

@Composable
private fun AiMarkdownNode(markwon: Markwon, node: Node, textColor: Color, modifier: Modifier = Modifier) {
    val rendered = remember(markwon, node) { markwon.render(node) }
    AiMarkdownRendered(markwon, rendered, textColor, modifier)
}

@Composable
internal fun AiMarkdownRendered(markwon: Markwon, rendered: Spanned, textColor: Color, modifier: Modifier = Modifier) {
    AndroidView(
        factory = { context ->
            TextView(context).apply {
                setTextSize(TypedValue.COMPLEX_UNIT_SP, 14f)
                setLineSpacing(0f, 1.35f)
                includeFontPadding = false
                setPadding(0, 0, 0, 0)
                setTextIsSelectable(true)
                movementMethod = LinkMovementMethod.getInstance()
            }
        },
        modifier = modifier,
        onReset = { view ->
            AsyncDrawableScheduler.unschedule(view)
            view.clearFocus()
            view.scrollTo(0, 0)
            view.text = ""
            view.tag = null
        },
        onRelease = { AsyncDrawableScheduler.unschedule(it) },
        update = { view ->
            view.setTextColor(textColor.toArgb())
            if (view.tag !== rendered) {
                markwon.setParsedMarkdown(view, rendered)
                view.tag = rendered
            }
        },
    )
}

@Composable
internal fun AiMarkdownBlockView(
    markwon: Markwon,
    block: AiMarkdownBlock,
    textColor: Color,
    codeBlockRenderer: @Composable (language: String, code: String) -> Unit,
) {
    when (block) {
        is AiMarkdownBlock.Code -> codeBlockRenderer(block.language, block.code)
        is AiMarkdownBlock.Content -> {
            if (block.node is TableBlock) {
                val cells = generateSequence(block.node.firstChild?.firstChild?.firstChild) { it.next }.count()
                BoxWithConstraints(Modifier.fillMaxWidth()) {
                    val tableWidth = maxOf(maxWidth, (cells * 110).dp)
                    Box(Modifier.horizontalScroll(rememberScrollState())) {
                        if (block.rendered != null) AiMarkdownRendered(markwon, block.rendered, textColor, Modifier.width(tableWidth))
                        else AiMarkdownNode(markwon, block.node, textColor, Modifier.width(tableWidth))
                    }
                }
            } else {
                if (block.rendered != null) AiMarkdownRendered(markwon, block.rendered, textColor, Modifier.fillMaxWidth())
                else AiMarkdownNode(markwon, block.node, textColor, Modifier.fillMaxWidth())
            }
        }
    }
}
