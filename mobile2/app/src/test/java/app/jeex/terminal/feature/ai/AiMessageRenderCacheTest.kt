package app.jeex.terminal.feature.ai

import android.text.Spanned
import app.jeex.terminal.core.model.AiMessage
import io.noties.markwon.Markwon
import org.junit.Assert.assertSame
import org.junit.Test
import org.mockito.Mockito.mock
import org.mockito.Mockito.never
import org.mockito.Mockito.verify
import org.mockito.Mockito.`when`

class AiMessageRenderCacheTest {
    @Test
    fun prewarmedRowsUseTheIsolatedRendererAndAreReusedByVisibleRows() {
        val ui = mock(Markwon::class.java)
        val background = mock(Markwon::class.java)
        val rendered = mock(Spanned::class.java)
        `when`(background.toMarkdown("cached body")).thenReturn(rendered)
        val cache = AiMessageRenderCache(ui, background)
        cache.prepare(AiMessage(id = "user", role = "user", content = "cached body"))
        assertSame(rendered, cache.user("user", "cached body"))
        verify(background).toMarkdown("cached body")
        verify(ui, never()).toMarkdown("cached body")
    }

    @Test
    fun visibleCacheMissUsesItsOwnRendererAndIsReusedByPrewarm() {
        val ui = mock(Markwon::class.java)
        val background = mock(Markwon::class.java)
        val rendered = mock(Spanned::class.java)
        `when`(ui.toMarkdown("new body")).thenReturn(rendered)
        val cache = AiMessageRenderCache(ui, background)
        assertSame(rendered, cache.user("user", "new body"))
        cache.prepare(AiMessage(id = "user", role = "user", content = "new body"))
        verify(ui).toMarkdown("new body")
        verify(background, never()).toMarkdown("new body")
    }
}
