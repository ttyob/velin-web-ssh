package app.jeex.terminal.feature.ai

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AiConversationScrollTest {
    @Test
    fun longLastOrPenultimateMessagesAreNotTheBottom() {
        assertFalse(aiTranscriptNearBottom(20, 18, 5_000, 800, 100, 24))
        assertFalse(aiTranscriptNearBottom(20, 19, 5_000, 800, 100, 24))
        assertFalse(aiTranscriptNearBottom(1, 0, 5_000, 800, 100, 24))
    }

    @Test
    fun accountsForComposerPaddingAndSmallPixelTolerance() {
        assertFalse(aiTranscriptNearBottom(20, 19, 800, 800, 120, 24))
        assertTrue(aiTranscriptNearBottom(20, 19, 680, 800, 120, 24))
        assertTrue(aiTranscriptNearBottom(20, 19, 704, 800, 120, 24))
        assertFalse(aiTranscriptNearBottom(20, 19, 705, 800, 120, 24))
        assertTrue(aiTranscriptNearBottom(0, null, null, 800, 120, 24))
    }

    @Test
    fun neitherUpdatesNorInitialOrForcedFollowInterruptAScroll() {
        for (initialized in listOf(false, true)) {
            for (following in listOf(false, true)) {
                for (forced in listOf(false, true)) {
                    assertFalse(shouldFollowAiTranscript(initialized, following, scrolling = true, forced = forced))
                }
            }
        }
        assertFalse(shouldFollowAiTranscript(true, false, false, false))
        assertTrue(shouldFollowAiTranscript(true, true, false, false))
        assertTrue(shouldFollowAiTranscript(true, false, false, true))
        assertTrue(shouldFollowAiTranscript(false, false, false, false))
    }
}
