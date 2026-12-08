package app.jeex.terminal.core.net

import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.IOException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class DownloadStreamTest {
    @Test
    fun copiesEveryByteWhenLengthMatches() {
        val payload = ByteArray(200_000) { (it % 251).toByte() }
        val sink = ByteArrayOutputStream()
        val copied = copyDownload(ByteArrayInputStream(payload), sink, payload.size.toLong())
        assertEquals(payload.size.toLong(), copied)
        assertEquals(payload.size, sink.size())
        assertFalse(payload.indices.any { payload[it] != sink.toByteArray()[it] })
    }

    @Test
    fun unknownLengthIsAccepted() {
        val payload = "apk".toByteArray()
        val sink = ByteArrayOutputStream()
        assertEquals(3L, copyDownload(ByteArrayInputStream(payload), sink, -1))
    }

    @Test
    fun truncatedBodyThrowsInsteadOfSaving() {
        val sink = ByteArrayOutputStream()
        val failure = try {
            copyDownload(ByteArrayInputStream(ByteArray(10)), sink, 4096)
            null
        } catch (error: IOException) {
            error
        }
        assertEquals("download_incomplete", (failure as ApiException?)?.code)
        assertEquals(10, sink.size())
    }
}
