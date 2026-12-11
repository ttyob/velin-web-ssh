package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiModelChoice
import org.junit.Assert.assertEquals
import org.junit.Test

class AiModelLabelTest {
    @Test
    fun slugWithEffortBecomesProductName() {
        assertEquals("Gemini 4 Neon · high", aiModelDisplayName("gemini-4-neon-high"))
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
        assertEquals("Gemini 4 Carbon · high", aiModelDisplayName("gemini-4-carbon-high", choices))
    }

    @Test
    fun composerChipKeepsVendorAndGeneration() {
        assertEquals("Gemini 4 Neon · high", aiCompactModelLabel("Gemini 4 Neon · high"))
        assertEquals("GPT-5.6 Luna · max", aiCompactModelLabel("GPT-5.6 Luna · max"))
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
            AiCompactModelParts(name = "Sonnet 4.5", effort = "high"),
            aiCompactModelParts("openrouter/anthropic/Claude Sonnet 4.5 20250929 (Preview) · high"),
        )
        assertEquals(
            AiCompactModelParts(name = "DeepSeek Reasoner", effort = "max"),
            aiCompactModelParts("deepseek/DeepSeek Reasoner 2025-05-28 [1M] · max"),
        )
        assertEquals(
            AiCompactModelParts(name = "Gemini 4 Neon", effort = "xhigh"),
            aiCompactModelParts("agy-cli/Gemini 4 Neon · xhigh"),
        )
    }

    @Test
    fun modelPickerFiltersAndPrioritizesSelectedFavoritesAndRecents() {
        val models = listOf(
            AiModelChoice(id = "alpha", name = "Alpha"),
            AiModelChoice(id = "beta", name = "Beta Pro", detail = "reasoning"),
            AiModelChoice(id = "gamma", name = "Gamma"),
            AiModelChoice(id = "delta", name = "Delta Pro"),
        )
        assertEquals(
            listOf("delta", "beta"),
            filterAndOrderAiModels(models, "gamma", setOf("delta"), listOf("beta"), "pro").map { it.id },
        )
        assertEquals(
            listOf("gamma", "beta", "alpha", "delta"),
            filterAndOrderAiModels(models, "gamma", setOf("beta"), listOf("alpha"), "").map { it.id },
        )
    }
}
