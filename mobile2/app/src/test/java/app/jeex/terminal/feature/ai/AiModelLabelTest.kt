package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiModelChoice
import org.junit.Assert.assertEquals
import org.junit.Test

class AiModelLabelTest {
    @Test
    fun slugWithEffortBecomesProductName() {
        assertEquals("Gemini 4 Neon · 高", aiModelDisplayName("gemini-4-neon-high"))
        assertEquals("Claude Sonnet 5.5", aiModelDisplayName("claude-sonnet-5-5"))
    }

    @Test
    fun providerPrefixedSlugKeepsReadableModel() {
        assertEquals("Gemini 4 Neon", aiModelDisplayName("agy-cli/gemini-4-neon"))
        assertEquals("GPT-5.6 Luna", aiModelDisplayName("gpt-5.6-luna"))
    }

    @Test
    fun catalogNameWinsOverSlug() {
        val choices = listOf(
            AiModelChoice(id = "gemini-4-carbon", name = "Gemini 4 Carbon"),
        )
        assertEquals("Gemini 4 Carbon · 高", aiModelDisplayName("gemini-4-carbon-high", choices))
    }

    @Test
    fun composerChipDropsVendorAndGeneration() {
        assertEquals("Neon · 高", aiCompactModelLabel("Gemini 4 Neon · 高"))
        assertEquals("Luna · 最大", aiCompactModelLabel("GPT-5.6 Luna · 最大"))
        assertEquals("Orchestrator", aiCompactModelLabel("Orchestrator"))
    }

    @Test
    fun slugLikeCatalogNameIsPrettified() {
        assertEquals("GPT-5.6 Luna", aiModelNiceName("gpt-5.6-luna", "gpt-5.6-luna"))
        assertEquals("Gemini 4 Neon", aiModelNiceName("gemini-4-neon", "Gemini 4 Neon"))
    }

    @Test
    fun compactPartsStripProviderDatesNotesAndKeepEffortSeparate() {
        assertEquals(
            AiCompactModelParts(name = "Sonnet 4.5", effort = "高"),
            aiCompactModelParts("openrouter/anthropic/Claude Sonnet 4.5 20250929 (Preview) · 高"),
        )
        assertEquals(
            AiCompactModelParts(name = "DeepSeek Reasoner", effort = "最大"),
            aiCompactModelParts("deepseek/DeepSeek Reasoner 2025-05-28 [1M] · 最大"),
        )
    }
}
