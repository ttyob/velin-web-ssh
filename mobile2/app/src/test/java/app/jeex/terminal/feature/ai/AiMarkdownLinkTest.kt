package app.jeex.terminal.feature.ai

import org.junit.Assert.assertEquals
import org.junit.Test

class AiMarkdownLinkTest {
    @Test
    fun serverPathsRemainRemoteFiles() {
        val path = "/www/wwwroot/webssh.dev/dist/android/jeex-terminal-dev-debug.apk"
        assertEquals(AiMarkdownLink.RemoteFile(path, false), resolveAiMarkdownLink(path, "/project"))
        assertEquals(AiMarkdownLink.RemoteFile("/project/dist/app.apk", false), resolveAiMarkdownLink("./dist/app.apk", "/project"))
        assertEquals(AiMarkdownLink.RemoteFile("/project/a file.kt", false), resolveAiMarkdownLink("file:///project/a%20file.kt#L12", ""))
        assertEquals(AiMarkdownLink.RemoteFile("/project/file.kt", false), resolveAiMarkdownLink("jeex-remote:/project/file.kt", ""))
        assertEquals(AiMarkdownLink.RemoteFile("/dist", true), resolveAiMarkdownLink("../dist/", "/project"))
    }

    @Test
    fun browserLinksDoNotBecomeServerPaths() {
        for (url in listOf("https://example.com/a_(b)", "mailto:user@example.com", "tel:123")) {
            assertEquals(AiMarkdownLink.BrowserLink(url), resolveAiMarkdownLink(url, "/project"))
        }
        assertEquals(AiMarkdownLink.BrowserLink("https://example.com/file"), resolveAiMarkdownLink("//example.com/file", "/project"))
        assertEquals(AiMarkdownLink.Fragment("section"), resolveAiMarkdownLink("#section", "/project"))
    }

    @Test
    fun unsupportedSchemesAndUnboundRelativePathsCannotDownload() {
        for (url in listOf("javascript:alert(1)", "content://provider/file", "file://other-host/file", "./file.apk", "bad\u0000file")) {
            assertEquals(AiMarkdownLink.Unsupported, resolveAiMarkdownLink(url, ""))
        }
    }
}
