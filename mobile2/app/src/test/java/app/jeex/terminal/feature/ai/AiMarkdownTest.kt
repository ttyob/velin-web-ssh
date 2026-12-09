package app.jeex.terminal.feature.ai

import io.noties.markwon.ext.tasklist.TaskListItem
import android.graphics.drawable.Drawable
import android.text.TextUtils
import io.noties.markwon.ext.tasklist.TaskListPlugin
import org.commonmark.ext.gfm.strikethrough.Strikethrough
import org.commonmark.ext.gfm.strikethrough.StrikethroughExtension
import org.commonmark.ext.gfm.tables.TableBlock
import org.commonmark.ext.gfm.tables.TablesExtension
import org.commonmark.node.*
import org.commonmark.parser.Parser
import org.junit.Assert.*
import org.junit.Test
import org.junit.Before
import org.junit.After
import org.mockito.Mockito.mock
import org.mockito.Mockito.mockStatic
import org.mockito.MockedStatic
import org.mockito.ArgumentMatchers.nullable

class AiMarkdownTest {
    private lateinit var textUtils: MockedStatic<TextUtils>

    @Before
    fun androidTextHelpers() {
        textUtils = mockStatic(TextUtils::class.java)
        textUtils.`when`<Boolean> { TextUtils.isEmpty(nullable(CharSequence::class.java)) }
            .thenAnswer { it.getArgument<CharSequence?>(0).isNullOrEmpty() }
    }

    @After
    fun closeAndroidTextHelpers() { textUtils.close() }

    private val parser = Parser.builder()
        .extensions(listOf(TablesExtension.create(), StrikethroughExtension.create()))
        .also { TaskListPlugin.create(mock(Drawable::class.java)).configureParser(it) }
        .build()

    private fun descendants(node: Node): Sequence<Node> = sequence {
        yield(node)
        var child = node.firstChild
        while (child != null) {
            yieldAll(descendants(child))
            child = child.next
        }
    }

    @Test
    fun parsesNestedListsQuotesTasksTablesAndStrikethrough() {
        val document = parser.parse("""
            # Summary

            > **Important**
            >
            > - nested list

            - parent
              - child
            - [x] done
            - [ ] pending

            | Name | State |
            | :--- | ---: |
            | API | ~~old~~ |
        """.trimIndent())
        val nodes = descendants(document).toList()
        assertTrue(nodes.any { it is Heading })
        assertTrue(nodes.any { it is BlockQuote })
        assertTrue(nodes.any { it is StrongEmphasis })
        assertTrue(nodes.filterIsInstance<BulletList>().size >= 3)
        assertTrue(nodes.any { it is TableBlock })
        assertTrue(nodes.any { it is Strikethrough })
        val tasks = nodes.filterIsInstance<TaskListItem>()
        assertEquals(listOf(true, false), tasks.map { it.isDone })
    }

    @Test
    fun resolvesAbsoluteRelativeReferenceAndParenthesizedLinks() {
        val document = parser.parse("""
            [Download APK](/www/wwwroot/webssh.dev/dist/android/jeex-terminal-dev-debug.apk)
            [Relative](./dist/app.apk) [Site](https://example.com/a_(b))
            [Build][apk]

            [apk]: /project/dist/app.apk "Build output"
        """.trimIndent())
        val links = descendants(document).filterIsInstance<Link>().toList()
        assertEquals(4, links.size)
        assertEquals("/www/wwwroot/webssh.dev/dist/android/jeex-terminal-dev-debug.apk", links[0].destination)
        assertEquals("./dist/app.apk", links[1].destination)
        assertEquals("https://example.com/a_(b)", links[2].destination)
        assertEquals("/project/dist/app.apk", links[3].destination)
        assertEquals("Build output", links[3].title)
    }

    @Test
    fun preservesCodeControlsWithoutFlatteningNestedMarkdown() {
        val blocks = aiMarkdownBlocks(parser.parse("""
            paragraph

            ````kotlin
            val fence = "```"
            ````

                indented code

            - item

              ```sh
              echo nested
              ```
        """.trimIndent()))
        assertTrue(blocks[0] is AiMarkdownBlock.Content)
        assertEquals(AiMarkdownBlock.Code("kotlin", "val fence = \"```\""), blocks[1])
        assertEquals(AiMarkdownBlock.Code("", "indented code"), blocks[2])
        val list = (blocks[3] as AiMarkdownBlock.Content).node.firstChild
        assertTrue(list is BulletList)
        assertTrue(descendants(list).any { it is FencedCodeBlock })
    }

    @Test
    fun supportsImagesHtmlEntitiesAndEscapedMarkup() {
        val document = parser.parse("![preview](./clipboard/screenshot.png)\n\nA &amp; B <sub>2</sub> \\*literal\\*")
        val nodes = descendants(document).toList()
        assertEquals("./clipboard/screenshot.png", nodes.filterIsInstance<Image>().single().destination)
        assertTrue(nodes.any { it is HtmlInline })
        assertTrue(nodes.filterIsInstance<Text>().any { it.literal.contains("A & B") })
        assertFalse(nodes.any { it is Emphasis })
    }
}
