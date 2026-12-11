package app.jeex.terminal.feature.ai

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.graphics.BitmapFactory
import android.widget.Toast
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.OpenInFull
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.painter.BitmapPainter
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.net.JeexApi
import com.mikepenz.markdown.compose.components.markdownComponents
import com.mikepenz.markdown.compose.elements.MarkdownCodeBlock
import com.mikepenz.markdown.compose.elements.MarkdownCodeFence
import com.mikepenz.markdown.compose.elements.MarkdownTable
import com.mikepenz.markdown.compose.elements.MarkdownTableHeader
import com.mikepenz.markdown.compose.elements.MarkdownTableRow
import com.mikepenz.markdown.m3.Markdown
import com.mikepenz.markdown.m3.markdownColor
import com.mikepenz.markdown.m3.markdownTypography
import com.mikepenz.markdown.model.ImageData
import com.mikepenz.markdown.model.ImageTransformer
import com.mikepenz.markdown.model.NoOpImageTransformerImpl
import com.mikepenz.markdown.model.markdownDimens
import com.mikepenz.markdown.model.markdownPadding
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * Renders markdown with the Compose-native renderer. Code fences keep the app's
 * copy/fullscreen controls, and remote SFTP images resolve through the session
 * link rules used elsewhere in the AI screen.
 */
@Composable
internal fun AiMarkdown(
    content: String,
    modifier: Modifier = Modifier,
    textColor: Color = MaterialTheme.colorScheme.onSurface,
    compact: Boolean = false,
    imageTransformer: ImageTransformer = NoOpImageTransformerImpl(),
    onLink: (String) -> Unit = {},
) {
    val context = LocalContext.current
    var fullscreenCode by remember { mutableStateOf<Pair<String, String>?>(null) }
    val uriHandler = remember(onLink) {
        object : UriHandler {
            override fun openUri(uri: String) = onLink(uri)
        }
    }
    val body = if (compact) {
        MaterialTheme.typography.bodySmall.copy(color = textColor, lineHeight = 20.sp)
    } else {
        MaterialTheme.typography.bodyMedium.copy(color = textColor, lineHeight = 22.sp)
    }
    val linkStyle = SpanStyle(
        color = MaterialTheme.colorScheme.primary,
        fontWeight = FontWeight.Medium,
        textDecoration = TextDecoration.Underline,
    )
    val colors = markdownColor(
        text = textColor,
        codeBackground = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.72f),
        inlineCodeBackground = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.8f),
        dividerColor = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.6f),
        tableBackground = MaterialTheme.colorScheme.surfaceContainerLow.copy(alpha = 0.55f),
    )
    val typography = markdownTypography(
        h1 = MaterialTheme.typography.titleLarge.copy(color = textColor),
        h2 = MaterialTheme.typography.titleMedium.copy(color = textColor),
        h3 = MaterialTheme.typography.titleSmall.copy(color = textColor),
        h4 = MaterialTheme.typography.labelLarge.copy(color = textColor),
        h5 = MaterialTheme.typography.labelLarge.copy(color = textColor),
        h6 = MaterialTheme.typography.labelLarge.copy(color = textColor),
        text = body,
        code = MaterialTheme.typography.bodySmall.copy(
            fontFamily = FontFamily.Monospace,
            fontSize = 12.sp,
            lineHeight = 18.sp,
            color = textColor,
        ),
        inlineCode = body.copy(
            fontFamily = FontFamily.Monospace,
            fontSize = if (compact) 11.sp else 12.sp,
            color = textColor,
        ),
        quote = body.copy(color = MaterialTheme.colorScheme.onSurfaceVariant, fontStyle = FontStyle.Italic),
        paragraph = body,
        ordered = body,
        bullet = body,
        list = body,
        link = body.copy(
            color = MaterialTheme.colorScheme.primary,
            fontWeight = FontWeight.Medium,
            textDecoration = TextDecoration.Underline,
        ),
        textLink = TextLinkStyles(style = linkStyle),
        table = body.copy(
            fontSize = if (compact) 11.sp else 12.sp,
            lineHeight = if (compact) 16.sp else 18.sp,
        ),
    )
    val padding = markdownPadding(
        block = if (compact) 1.dp else 4.dp,
        list = 3.dp,
        listItemTop = 2.dp,
        listItemBottom = 2.dp,
        listIndent = 10.dp,
        codeBlock = PaddingValues(0.dp),
        blockQuote = PaddingValues(start = 10.dp, end = 2.dp),
        blockQuoteText = PaddingValues(vertical = 2.dp),
        blockQuoteBar = PaddingValues.Absolute(left = 0.dp, top = 4.dp, right = 10.dp, bottom = 4.dp),
    )
    val dimens = markdownDimens(
        dividerThickness = 1.dp,
        codeBackgroundCornerSize = 12.dp,
        blockQuoteThickness = 3.dp,
        tableCellWidth = 140.dp,
        tableCellPadding = 10.dp,
        tableCornerSize = 10.dp,
    )
    val components = remember(textColor, compact) {
        markdownComponents(
            codeFence = { model ->
                MarkdownCodeFence(model.content, model.node, model.typography.code) { code, language, style ->
                    AiMarkdownCodeBlock(code, language.orEmpty(), style) { language, code ->
                        fullscreenCode = language to code
                    }
                }
            },
            codeBlock = { model ->
                MarkdownCodeBlock(model.content, model.node, model.typography.code) { code, language, style ->
                    AiMarkdownCodeBlock(code, language.orEmpty(), style) { language, code ->
                        fullscreenCode = language to code
                    }
                }
            },
            table = { model ->
                MarkdownTable(
                    content = model.content,
                    node = model.node,
                    style = model.typography.table,
                    headerBlock = { content, header, tableWidth, style ->
                        MarkdownTableHeader(
                            content = content,
                            header = header,
                            tableWidth = tableWidth,
                            style = style,
                            maxLines = 2,
                        )
                    },
                    rowBlock = { content, row, tableWidth, style ->
                        MarkdownTableRow(
                            content = content,
                            header = row,
                            tableWidth = tableWidth,
                            style = style,
                            maxLines = 3,
                        )
                    },
                )
            },
        )
    }
    CompositionLocalProvider(LocalUriHandler provides uriHandler) {
        Markdown(
            content = content,
            modifier = modifier,
            colors = colors,
            typography = typography,
            padding = padding,
            dimens = dimens,
            imageTransformer = imageTransformer,
            components = components,
            loading = { loadingModifier ->
                Text(
                    text = content,
                    modifier = loadingModifier,
                    style = body,
                )
            },
        )
    }
    fullscreenCode?.let { (language, code) ->
        FullScreenCodeDialog(
            language = language,
            code = code,
            onCopy = { copyAiMarkdownText(context, code, "已复制代码") },
            onDismiss = { fullscreenCode = null },
        )
    }
}

@Composable
private fun AiMarkdownCodeBlock(
    code: String,
    language: String,
    style: TextStyle,
    onFullscreen: (String, String) -> Unit,
) {
    val context = LocalContext.current
    val isDark = MaterialTheme.colorScheme.background.luminance() < 0.5f
    val highlighted = remember(code, language, isDark) {
        highlightCodeBlock(code, language, isDark)
    }
    Surface(
        color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.72f),
        shape = RoundedCornerShape(12.dp),
        border = BorderStroke(0.5.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f)),
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 2.dp),
    ) {
        Column(Modifier.fillMaxWidth()) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier
                    .fillMaxWidth()
                    .background(MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.7f))
                    .padding(start = 12.dp, end = 4.dp, top = 4.dp, bottom = 4.dp),
            ) {
                Text(
                    text = language.ifBlank { "code" },
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.weight(1f),
                )
                Text(
                    text = "复制",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.primary,
                    modifier = Modifier
                        .clip(RoundedCornerShape(6.dp))
                        .clickable { copyAiMarkdownText(context, code, "已复制代码") }
                        .padding(horizontal = 7.dp, vertical = 4.dp),
                )
                Spacer(Modifier.width(2.dp))
                Icon(
                    imageVector = Icons.Rounded.OpenInFull,
                    contentDescription = "全屏查看代码",
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier
                        .clip(RoundedCornerShape(6.dp))
                        .clickable { onFullscreen(language, code) }
                        .padding(5.dp)
                        .size(14.dp),
                )
            }
            HorizontalDivider(
                thickness = 0.5.dp,
                color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f),
            )
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 12.dp, vertical = 9.dp),
            ) {
                Text(
                    text = highlighted,
                    style = style.copy(
                        fontFamily = FontFamily.Monospace,
                        fontSize = 12.sp,
                        lineHeight = 18.sp,
                    ),
                    color = MaterialTheme.colorScheme.onSurface,
                )
            }
        }
    }
}

@Composable
internal fun rememberAiMarkdownImageTransformer(
    api: JeexApi,
    hostId: String,
    sessionId: String,
    directory: String,
): ImageTransformer = remember(api, hostId, sessionId, directory) {
    AiMarkdownRemoteImageTransformer(api, hostId, sessionId, directory)
}

private class AiMarkdownRemoteImageTransformer(
    private val api: JeexApi,
    private val hostId: String,
    private val sessionId: String,
    private val directory: String,
) : ImageTransformer {
    @Composable
    override fun transform(link: String): ImageData? {
        val remote = remember(link, directory) {
            resolveAiMarkdownLink(link, directory) as? AiMarkdownLink.RemoteFile
        } ?: return null
        val bitmap by produceState<ImageBitmap?>(
            initialValue = null,
            remote.path,
            hostId,
            sessionId,
        ) {
            value = withContext(Dispatchers.IO) {
                runCatching {
                    val bytes = api.sftpPreviewImageBytes(hostId, remote.path, sessionId)
                    BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap()
                }.getOrNull()
            }
        }
        val image = bitmap ?: return null
        return ImageData(
            painter = BitmapPainter(image),
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(10.dp)),
            contentDescription = remote.path.substringAfterLast('/'),
            contentScale = ContentScale.Fit,
        )
    }
}

private fun copyAiMarkdownText(context: Context, text: String, toastText: String) {
    val manager = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return
    manager.setPrimaryClip(ClipData.newPlainText("markdown", text))
    Toast.makeText(context, toastText, Toast.LENGTH_SHORT).show()
}
