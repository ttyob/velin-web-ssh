package app.jeex.terminal.feature.ai

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.CheckBox
import androidx.compose.material.icons.rounded.CheckBoxOutlineBlank
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

internal sealed interface MarkdownBlock {
    data class Paragraph(val text: String) : MarkdownBlock
    data class Heading(val level: Int, val text: String) : MarkdownBlock
    data class CodeBlock(val language: String, val code: String) : MarkdownBlock
    data class Quote(val text: String) : MarkdownBlock
    data class Table(val headers: List<String>, val rows: List<List<String>>) : MarkdownBlock
    data class BulletList(val items: List<MarkdownListItem>) : MarkdownBlock
    data object Divider : MarkdownBlock
}

internal data class MarkdownListItem(
    val marker: String,       // "•", "1.", etc.
    val text: String,
    val checked: Boolean? = null, // non-null for task lists - [x] / - [ ]
    val indent: Int = 0,
)

private val HEADING_REGEX = Regex("""^(#{1,6})\s+(.+?)\s*#*\s*$""")
private val DIVIDER_REGEX = Regex("""^\s*(?:[-*_]\s*){3,}$""")
private val TABLE_SEP_REGEX = Regex("""^\s*\|?\s*:?-{3,}:?\s*(?:\|\s*:?-{3,}:?\s*)+\|?\s*$""")
private val TASK_ITEM_REGEX = Regex("""^(\s*)[-*+]\s+\[([ xX])]\s+(.*)$""")
private val UL_ITEM_REGEX = Regex("""^(\s*)[-*+]\s+(.*)$""")
private val OL_ITEM_REGEX = Regex("""^(\s*)(\d+)\.\s+(.*)$""")

internal fun parseMarkdownBlocks(content: String): List<MarkdownBlock> {
    if (content.isBlank()) return emptyList()
    val lines = content.replace("\r\n", "\n").replace('\r', '\n').split('\n')
    val blocks = mutableListOf<MarkdownBlock>()
    val paragraphBuf = StringBuilder()

    fun flushParagraph() {
        val text = paragraphBuf.toString().trim('\n')
        paragraphBuf.clear()
        if (text.isNotBlank()) blocks += MarkdownBlock.Paragraph(text)
    }

    var i = 0
    while (i < lines.size) {
        val raw = lines[i]
        val trimmed = raw.trim()

        // Blank line ends current paragraph
        if (trimmed.isEmpty()) {
            flushParagraph()
            i++
            continue
        }

        // Fenced code block (``` or ~~~)
        if (trimmed.startsWith("```") || trimmed.startsWith("~~~")) {
            flushParagraph()
            val fence = if (trimmed.startsWith("```")) "```" else "~~~"
            val lang = trimmed.removePrefix(fence).trim()
            val codeBuf = StringBuilder()
            i++
            while (i < lines.size) {
                if (lines[i].trim().startsWith(fence)) {
                    i++
                    break
                }
                if (codeBuf.isNotEmpty()) codeBuf.append('\n')
                codeBuf.append(lines[i])
                i++
            }
            blocks += MarkdownBlock.CodeBlock(lang, codeBuf.toString())
            continue
        }

        // Horizontal rule
        if (DIVIDER_REGEX.matches(trimmed)) {
            flushParagraph()
            blocks += MarkdownBlock.Divider
            i++
            continue
        }

        // Heading (# .. ######)
        val heading = HEADING_REGEX.matchEntire(trimmed)
        if (heading != null) {
            flushParagraph()
            blocks += MarkdownBlock.Heading(heading.groupValues[1].length, heading.groupValues[2])
            i++
            continue
        }

        // GFM Table (header row + separator row)
        if (raw.contains('|') && i + 1 < lines.size && TABLE_SEP_REGEX.matches(lines[i + 1])) {
            flushParagraph()
            val headers = splitTableRow(raw)
            i += 2
            val rows = mutableListOf<List<String>>()
            while (i < lines.size && lines[i].contains('|') && lines[i].isNotBlank()) {
                rows += splitTableRow(lines[i])
                i++
            }
            if (headers.isNotEmpty()) {
                blocks += MarkdownBlock.Table(headers, rows)
                continue
            }
        }

        // Blockquote (> ...)
        if (trimmed.startsWith(">")) {
            flushParagraph()
            val quoteLines = mutableListOf<String>()
            while (i < lines.size && lines[i].trim().startsWith(">")) {
                quoteLines += lines[i].trim().removePrefix(">").removePrefix(" ")
                i++
            }
            blocks += MarkdownBlock.Quote(quoteLines.joinToString("\n").trim())
            continue
        }

        // List items (task / unordered / ordered)
        val firstList = matchListItem(raw)
        if (firstList != null) {
            flushParagraph()
            val items = mutableListOf(firstList)
            i++
            while (i < lines.size) {
                val next = matchListItem(lines[i])
                if (next != null) {
                    items += next
                    i++
                } else {
                    break
                }
            }
            blocks += MarkdownBlock.BulletList(items)
            continue
        }

        // Normal paragraph line
        if (paragraphBuf.isNotEmpty()) paragraphBuf.append('\n')
        paragraphBuf.append(raw)
        i++
    }
    flushParagraph()
    return blocks
}

private fun matchListItem(line: String): MarkdownListItem? {
    TASK_ITEM_REGEX.matchEntire(line)?.let { m ->
        val indent = (m.groupValues[1].length / 2).coerceAtMost(3)
        val checked = m.groupValues[2].equals("x", ignoreCase = true)
        return MarkdownListItem(marker = "", text = m.groupValues[3], checked = checked, indent = indent)
    }
    UL_ITEM_REGEX.matchEntire(line)?.let { m ->
        val indent = (m.groupValues[1].length / 2).coerceAtMost(3)
        return MarkdownListItem(marker = "•", text = m.groupValues[2], indent = indent)
    }
    OL_ITEM_REGEX.matchEntire(line)?.let { m ->
        val indent = (m.groupValues[1].length / 2).coerceAtMost(3)
        return MarkdownListItem(marker = "${m.groupValues[2]}.", text = m.groupValues[3], indent = indent)
    }
    return null
}

private fun splitTableRow(line: String): List<String> {
    var trimmed = line.trim()
    if (trimmed.startsWith("|")) trimmed = trimmed.substring(1)
    if (trimmed.endsWith("|")) trimmed = trimmed.substring(0, trimmed.length - 1)
    return trimmed.split('|').map { it.trim() }
}

private val inlineBoldStyle = SpanStyle(fontWeight = FontWeight.SemiBold)
private val inlineItalicStyle = SpanStyle(fontStyle = FontStyle.Italic)
private val inlineBoldItalicStyle = SpanStyle(fontWeight = FontWeight.SemiBold, fontStyle = FontStyle.Italic)
private val inlineStrikeStyle = SpanStyle(textDecoration = TextDecoration.LineThrough)
private val inlineCodeStyle = SpanStyle(
    fontFamily = FontFamily.Monospace,
    background = Color(0x226F7A8A),
)

internal fun renderInlineMarkdown(
    text: String,
    linkColor: Color = Color(0xFF4C8BF5),
): AnnotatedString = buildAnnotatedString {
    appendInlineRange(text, 0, text.length, linkColor)
}

private fun AnnotatedString.Builder.appendInlineRange(
    text: String,
    start: Int,
    end: Int,
    linkColor: Color,
) {
    var i = start
    var plainStart = start
    while (i < end) {
        val ch = text[i]
        // Inline code: `...`
        if (ch == '`') {
            val close = text.indexOf('`', i + 1)
            if (close in (i + 1) until end) {
                if (plainStart < i) append(text, plainStart, i)
                pushStyle(inlineCodeStyle)
                append(text, i + 1, close)
                pop()
                i = close + 1
                plainStart = i
                continue
            }
        }
        // Link: [label](url)
        if (ch == '[') {
            val closeBracket = text.indexOf(']', i + 1)
            if (closeBracket in (i + 1) until end - 1 && text[closeBracket + 1] == '(') {
                val closeParen = text.indexOf(')', closeBracket + 2)
                if (closeParen in (closeBracket + 2) until end) {
                    val label = text.substring(i + 1, closeBracket)
                    val url = text.substring(closeBracket + 2, closeParen).trim()
                    if (url.startsWith("http://") || url.startsWith("https://")) {
                        if (plainStart < i) append(text, plainStart, i)
                        val link = LinkAnnotation.Url(
                            url = url,
                            styles = TextLinkStyles(
                                style = SpanStyle(
                                    color = linkColor,
                                    textDecoration = TextDecoration.Underline,
                                ),
                            ),
                        )
                        pushLink(link)
                        append(label.ifBlank { url })
                        pop()
                        i = closeParen + 1
                        plainStart = i
                        continue
                    }
                }
            }
        }
        // Bold + Italic: ***...***
        if (ch == '*' && i + 2 < end && text[i + 1] == '*' && text[i + 2] == '*') {
            val close = text.indexOf("***", i + 3)
            if (close in (i + 3) until end) {
                if (plainStart < i) append(text, plainStart, i)
                pushStyle(inlineBoldItalicStyle)
                appendInlineRange(text, i + 3, close, linkColor)
                pop()
                i = close + 3
                plainStart = i
                continue
            }
        }
        // Bold: **...**
        if (ch == '*' && i + 1 < end && text[i + 1] == '*') {
            val close = text.indexOf("**", i + 2)
            if (close in (i + 2) until end) {
                if (plainStart < i) append(text, plainStart, i)
                pushStyle(inlineBoldStyle)
                appendInlineRange(text, i + 2, close, linkColor)
                pop()
                i = close + 2
                plainStart = i
                continue
            }
        }
        // Strikethrough: ~~...~~
        if (ch == '~' && i + 1 < end && text[i + 1] == '~') {
            val close = text.indexOf("~~", i + 2)
            if (close in (i + 2) until end) {
                if (plainStart < i) append(text, plainStart, i)
                pushStyle(inlineStrikeStyle)
                appendInlineRange(text, i + 2, close, linkColor)
                pop()
                i = close + 2
                plainStart = i
                continue
            }
        }
        // Italic: *...* (avoid matching standalone * with spaces around it)
        if (ch == '*' && i + 1 < end && text[i + 1] != ' ' && text[i + 1] != '*') {
            val close = text.indexOf('*', i + 1)
            if (close in (i + 1) until end && text[close - 1] != ' ') {
                if (plainStart < i) append(text, plainStart, i)
                pushStyle(inlineItalicStyle)
                appendInlineRange(text, i + 1, close, linkColor)
                pop()
                i = close + 1
                plainStart = i
                continue
            }
        }
        i++
    }
    if (plainStart < end) append(text, plainStart, end)
}

@Composable
internal fun MarkdownBlockView(
    block: MarkdownBlock,
    textColor: Color,
    codeBlockRenderer: @Composable (language: String, code: String) -> Unit,
) {
    val linkColor = MaterialTheme.colorScheme.primary
    when (block) {
        is MarkdownBlock.Paragraph -> {
            val rendered = remember(block.text, linkColor) { renderInlineMarkdown(block.text, linkColor) }
            Text(
                text = rendered,
                style = MaterialTheme.typography.bodyMedium,
                color = textColor,
                lineHeight = 22.sp,
            )
        }

        is MarkdownBlock.Heading -> {
            val rendered = remember(block.text, linkColor) { renderInlineMarkdown(block.text, linkColor) }
            val style = when (block.level) {
                1 -> MaterialTheme.typography.titleLarge.copy(fontSize = 19.sp)
                2 -> MaterialTheme.typography.titleMedium.copy(fontSize = 17.sp)
                3 -> MaterialTheme.typography.titleSmall.copy(fontSize = 15.5.sp)
                else -> MaterialTheme.typography.bodyLarge.copy(fontSize = 14.5.sp)
            }
            Text(
                text = rendered,
                style = style,
                fontWeight = FontWeight.SemiBold,
                color = textColor,
                modifier = Modifier.padding(top = 4.dp, bottom = 2.dp),
            )
        }

        is MarkdownBlock.Divider -> {
            HorizontalDivider(
                modifier = Modifier.padding(vertical = 4.dp),
                color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f),
            )
        }

        is MarkdownBlock.Quote -> {
            val rendered = remember(block.text, linkColor) { renderInlineMarkdown(block.text, linkColor) }
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(IntrinsicSize.Min)
                    .background(
                        color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.45f),
                        shape = RoundedCornerShape(8.dp),
                    )
                    .padding(end = 10.dp),
            ) {
                Box(
                    modifier = Modifier
                        .width(3.dp)
                        .fillMaxHeight()
                        .background(
                            color = MaterialTheme.colorScheme.primary.copy(alpha = 0.7f),
                            shape = RoundedCornerShape(topStart = 8.dp, bottomStart = 8.dp),
                        ),
                )
                Text(
                    text = rendered,
                    style = MaterialTheme.typography.bodyMedium,
                    color = textColor.copy(alpha = 0.88f),
                    lineHeight = 21.sp,
                    modifier = Modifier.padding(start = 10.dp, top = 7.dp, bottom = 7.dp),
                )
            }
        }

        is MarkdownBlock.BulletList -> {
            Column(verticalArrangement = Arrangement.spacedBy(5.dp)) {
                block.items.forEach { item ->
                    val rendered = remember(item.text, linkColor) { renderInlineMarkdown(item.text, linkColor) }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = (item.indent * 14).dp),
                        verticalAlignment = Alignment.Top,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (item.checked != null) {
                            Icon(
                                imageVector = if (item.checked) {
                                    Icons.Rounded.CheckBox
                                } else {
                                    Icons.Rounded.CheckBoxOutlineBlank
                                },
                                contentDescription = null,
                                tint = if (item.checked) {
                                    MaterialTheme.colorScheme.primary
                                } else {
                                    MaterialTheme.colorScheme.onSurfaceVariant
                                },
                                modifier = Modifier.padding(top = 3.dp).size(16.dp),
                            )
                        } else {
                            Text(
                                text = item.marker,
                                style = MaterialTheme.typography.bodyMedium,
                                fontWeight = FontWeight.SemiBold,
                                color = MaterialTheme.colorScheme.primary,
                                modifier = Modifier.widthIn(min = 14.dp),
                            )
                        }
                        Text(
                            text = rendered,
                            style = MaterialTheme.typography.bodyMedium,
                            color = textColor,
                            lineHeight = 22.sp,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }
        }

        is MarkdownBlock.Table -> {
            val borderColor = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f)
            val colCount = maxOf(block.headers.size, block.rows.maxOfOrNull { it.size } ?: 0)
            Surface(
                shape = RoundedCornerShape(10.dp),
                color = MaterialTheme.colorScheme.surfaceContainerLow,
                border = BorderStroke(1.dp, borderColor),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(modifier = Modifier.horizontalScroll(rememberScrollState())) {
                    // Header row
                    Row(
                        modifier = Modifier
                            .background(MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.7f)),
                    ) {
                        for (c in 0 until colCount) {
                            val cell = block.headers.getOrElse(c) { "" }
                            val rendered = remember(cell, linkColor) { renderInlineMarkdown(cell, linkColor) }
                            Box(
                                modifier = Modifier
                                    .widthIn(min = 84.dp, max = 220.dp)
                                    .padding(horizontal = 10.dp, vertical = 7.dp),
                            ) {
                                Text(
                                    text = rendered,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    color = textColor,
                                )
                            }
                        }
                    }
                    block.rows.forEach { row ->
                        HorizontalDivider(color = borderColor)
                        Row {
                            for (c in 0 until colCount) {
                                val cell = row.getOrElse(c) { "" }
                                val rendered = remember(cell, linkColor) { renderInlineMarkdown(cell, linkColor) }
                                Box(
                                    modifier = Modifier
                                        .widthIn(min = 84.dp, max = 220.dp)
                                        .padding(horizontal = 10.dp, vertical = 7.dp),
                                ) {
                                    Text(
                                        text = rendered,
                                        style = MaterialTheme.typography.bodySmall,
                                        color = textColor,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }

        is MarkdownBlock.CodeBlock -> {
            codeBlockRenderer(block.language, block.code)
        }
    }
}
