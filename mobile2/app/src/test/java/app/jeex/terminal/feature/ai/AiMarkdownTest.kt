package app.jeex.terminal.feature.ai

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class AiMarkdownTest {

    @Test
    fun parsesHeadingsListsQuotesTablesDividersAndCode() {
        val md = """
            ### 总结
            
            > 重要提示
            > 第二行引用
            
            ---
            
            - [x] 已完成
            - [ ] 待处理
            1. 第一项
            
            | 模块 | 状态 |
            | --- | --- |
            | API | 正常 |
            
            ```kotlin
            val x = 1
            ```
        """.trimIndent()

        val blocks = parseMarkdownBlocks(md)
        assertTrue(blocks[0] is MarkdownBlock.Heading)
        assertEquals(3, (blocks[0] as MarkdownBlock.Heading).level)
        assertEquals("总结", (blocks[0] as MarkdownBlock.Heading).text)

        assertTrue(blocks[1] is MarkdownBlock.Quote)
        assertEquals("重要提示\n第二行引用", (blocks[1] as MarkdownBlock.Quote).text)

        assertTrue(blocks[2] is MarkdownBlock.Divider)

        assertTrue(blocks[3] is MarkdownBlock.BulletList)
        val list = blocks[3] as MarkdownBlock.BulletList
        assertEquals(3, list.items.size)
        assertEquals(true, list.items[0].checked)
        assertEquals(false, list.items[1].checked)
        assertEquals("1.", list.items[2].marker)

        assertTrue(blocks[4] is MarkdownBlock.Table)
        val table = blocks[4] as MarkdownBlock.Table
        assertEquals(listOf("模块", "状态"), table.headers)
        assertEquals(listOf(listOf("API", "正常")), table.rows)

        assertTrue(blocks[5] is MarkdownBlock.CodeBlock)
        assertEquals("kotlin", (blocks[5] as MarkdownBlock.CodeBlock).language)
        assertEquals("val x = 1", (blocks[5] as MarkdownBlock.CodeBlock).code)
    }

    @Test
    fun rendersInlineBoldItalicStrikeCodeAndLinks() {
        val out = renderInlineMarkdown("看 **粗体** *斜体* ~~删除~~ `code` [文档](https://example.com)")
        assertEquals("看 粗体 斜体 删除 code 文档", out.text)
        assertTrue(out.spanStyles.size >= 4)
        assertEquals(1, out.getLinkAnnotations(0, out.length).size)
    }
}
