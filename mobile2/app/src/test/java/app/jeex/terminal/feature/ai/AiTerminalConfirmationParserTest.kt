package app.jeex.terminal.feature.ai

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AiTerminalConfirmationParserTest {

    @Test
    fun parsesClaudeCodeBashConfirmation() {
        val screen = """
            ╭──────────────────────────────────────────────╮
            │ Bash command                                 │
            │                                              │
            │   rm -rf build && ./gradlew test             │
            │   Clean build and run unit tests             │
            │                                              │
            │ Do you want to proceed?                      │
            │ ❯ 1. Yes                                     │
            │   2. Yes, and don't ask again for rm commands│
            │   3. No, and tell Claude what to do          │
            ╰──────────────────────────────────────────────╯
            Esc to cancel · Tab to add additional instructions
        """.trimIndent()

        val parsed = parseTerminalConfirmation(screen)
        assertNotNull(parsed)
        parsed!!
        assertEquals("请求执行命令", parsed.title)
        assertTrue(parsed.detail.contains("rm -rf build && ./gradlew test"))
        assertEquals(3, parsed.options.size)
        assertEquals("1", parsed.options[0].action)
        assertEquals("同意", parsed.options[0].label)
        assertEquals(ConfirmationOptionKind.Allow, parsed.options[0].kind)
        assertEquals("2", parsed.options[1].action)
        assertEquals(ConfirmationOptionKind.AllowAlways, parsed.options[1].kind)
        assertTrue(parsed.options[1].label.startsWith("一直同意"))
        assertEquals("3", parsed.options[2].action)
        assertEquals("拒绝", parsed.options[2].label)
        assertEquals(ConfirmationOptionKind.Deny, parsed.options[2].kind)
    }

    @Test
    fun parsesCodexCommandConfirmation() {
        val screen = """
            Would you like to run the following command?

            $ git status && git diff --stat

            › 1. Yes, proceed (y)
              2. Yes, and don't ask again for commands that start with `git status` (p)
              3. No, and tell Codex what to do differently (esc)

            Press enter to confirm or esc to cancel
        """.trimIndent()

        val parsed = parseTerminalConfirmation(screen)
        assertNotNull(parsed)
        parsed!!
        assertEquals("请求执行命令", parsed.title)
        assertEquals("$ git status && git diff --stat", parsed.detail)
        assertEquals(3, parsed.options.size)
        assertEquals("同意", parsed.options[0].label)
        assertEquals("一直同意（git status）", parsed.options[1].label)
        assertEquals("拒绝", parsed.options[2].label)
    }

    @Test
    fun parsesDirectoryTrustPrompt() {
        val screen = """
            Do you trust the contents of this directory?
            /www/wwwroot/webssh.dev
            ❯ 1. Yes, continue
              2. No, quit
        """.trimIndent()

        val parsed = parseTerminalConfirmation(screen)
        assertNotNull(parsed)
        parsed!!
        assertEquals("请求信任目录", parsed.title)
        assertEquals("/www/wwwroot/webssh.dev", parsed.detail)
        assertEquals(2, parsed.options.size)
        assertEquals(ConfirmationOptionKind.Allow, parsed.options[0].kind)
        assertEquals(ConfirmationOptionKind.Deny, parsed.options[1].kind)
    }

    @Test
    fun returnsNullForPlainTerminalOutput() {
        val screen = """
            user@host:~/project$ ls -la
            total 16
            drwxr-xr-x 3 user user 4096 Dec 8 10:00 .
        """.trimIndent()

        assertNull(parseTerminalConfirmation(screen))
    }
}
