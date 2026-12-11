package app.jeex.terminal.feature.ai

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AiConversationChromeTest {
    @Test
    fun keepsReadingPositionAndBottomFixedAtEveryAnimationFrame() {
        val screenBottom = 900
        val permanentHeader = 80
        val firstMessageInList = -420
        for (chromeHeight in listOf(64, 60, 49, 32, 15, 1, 0, 8, 24, 48, 64)) {
            val containerTop = permanentHeader + chromeHeight
            val viewport = aiChromeViewportLayout(screenBottom - containerTop, chromeHeight)
            assertEquals(820, viewport.height)
            assertEquals(80, containerTop + viewport.offsetY)
            // Even a long message starting above the viewport stays at the
            // same physical coordinate; only the clipping boundary moves.
            assertEquals(-340, containerTop + viewport.offsetY + firstMessageInList)
            assertEquals(screenBottom, containerTop + viewport.offsetY + viewport.height)
        }
    }

    @Test
    fun oldestMessageIsReachableWithExpandedToolbar() {
        val chromeHeight = 64
        val header = 80
        val historyButtonSpace = 48
        val viewport = aiChromeViewportLayout(756, chromeHeight)
        val fixedListTopPadding = chromeHeight + historyButtonSpace
        val firstMessageY = header + chromeHeight + viewport.offsetY + fixedListTopPadding
        assertEquals(header + chromeHeight + historyButtonSpace, firstMessageY)
    }

    @Test
    fun zeroHeightViewportDuringLayoutRemainsValid() {
        assertEquals(AiChromeViewportLayout(64, -64), aiChromeViewportLayout(0, 64))
        assertEquals(AiChromeViewportLayout(300, 0), aiChromeViewportLayout(300, 0))
    }

    @Test
    fun smallMovementsDoNotTriggerJustBecauseTheyCrossMessageBoundaries() {
        val intent = AiChromeScrollIntent(28f)
        assertNull(intent.scroll(-3f))
        assertNull(intent.scroll(-12f))
        assertNull(intent.scroll(-12f))
        assertEquals(false, intent.scroll(-1f))
    }

    @Test
    fun upwardAndDownwardGesturesKeepExistingShowHideDirections() {
        val intent = AiChromeScrollIntent(28f)
        assertFalse(intent.scroll(-30f)!!)
        intent.reset()
        assertTrue(intent.scroll(30f)!!)
    }

    @Test
    fun reversingDirectionClearsThePreviousPendingAction() {
        val intent = AiChromeScrollIntent(28f)
        assertEquals(false, intent.scroll(-40f))
        assertNull(intent.scroll(2f))
        assertNull(intent.scroll(20f))
        assertEquals(true, intent.scroll(6f))
        assertNull(intent.scroll(-1f))
    }

    @Test
    fun userDragAndItsFlingShareOneIntentUntilSettled() {
        val intent = AiChromeScrollIntent(28f)
        assertFalse(intent.userScrollActive)
        intent.beginUserScroll()
        assertTrue(intent.userScrollActive)
        assertNull(intent.scroll(-8f))
        intent.beginUserScroll()
        assertNull(intent.scroll(-8f))
        // Later consumed pixels from the same fling finish the threshold.
        assertEquals(false, intent.scroll(-12f))
        intent.reset()
        assertFalse(intent.userScrollActive)
    }

    @Test
    fun endingOneGestureDoesNotCarryItsDistanceIntoAnother() {
        val intent = AiChromeScrollIntent(28f)
        intent.scroll(-20f)
        intent.reset()
        assertNull(intent.scroll(-10f))
        assertEquals(false, intent.scroll(-18f))
        intent.reset()
        assertNull(intent.scroll(0f))
    }
}
