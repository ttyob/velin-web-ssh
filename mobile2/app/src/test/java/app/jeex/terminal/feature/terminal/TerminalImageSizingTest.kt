package app.jeex.terminal.feature.terminal

import org.junit.Assert.assertEquals
import org.junit.Test

class TerminalImageSizingTest {
    @Test
    fun keepsSmallImagesAndSamplesLargePortraitsAndLandscapes() {
        assertEquals(1, imageDecodeSampleSize(640, 480, 2048))
        assertEquals(1, imageDecodeSampleSize(2048, 2048, 2048))
        assertEquals(2, imageDecodeSampleSize(6000, 4000, 2048))
        assertEquals(4, imageDecodeSampleSize(6000, 12000, 2048))
    }

    @Test
    fun handlesVeryLongScreenshotsWithoutOverflow() {
        assertEquals(8, imageDecodeSampleSize(1080, 20000, 2048))
        assertEquals(1 shl 30, imageDecodeSampleSize(Int.MAX_VALUE, 1, 1))
    }

    @Test(expected = IllegalArgumentException::class)
    fun rejectsInvalidDimensions() {
        imageDecodeSampleSize(0, 100, 2048)
    }
}
