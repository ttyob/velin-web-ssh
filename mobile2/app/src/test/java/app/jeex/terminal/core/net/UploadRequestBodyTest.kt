package app.jeex.terminal.core.net

import java.io.ByteArrayInputStream
import java.io.IOException
import java.io.InputStream
import okhttp3.RequestBody
import okio.Buffer
import okio.blackholeSink
import okio.buffer
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.assertThrows
import org.junit.Test

class UploadRequestBodyTest {
    @Test
    fun streamsLargeProviderContentWithBoundedReads() {
        val length = 32L * 1024 * 1024
        var remaining = length
        var closed = false
        val progress = mutableListOf<Long>()
        val source = object : InputStream() {
            override fun read(): Int = error("Use buffered reads")
            override fun read(bytes: ByteArray, offset: Int, count: Int): Int {
                assertTrue(count <= 64 * 1024)
                if (remaining == 0L) return -1
                val copied = minOf(count.toLong(), remaining).toInt()
                bytes.fill(7, offset, offset + copied)
                remaining -= copied
                return copied
            }
            override fun close() { closed = true }
        }
        val body = UploadRequestBody(length, { source }, progress::add)
        blackholeSink().buffer().use { body.writeTo(it) }
        assertEquals(0L, remaining)
        assertTrue(closed)
        assertEquals(0L, progress.first())
        assertEquals(length, progress.last())
        assertTrue(progress.zipWithNext().all { (a, b) -> a <= b })
        assertEquals(length, body.contentLength())
        assertTrue(body.isOneShot())
    }

    @Test
    fun explicitRetryReopensSourceAndRestartsProgress() {
        val payload = ByteArray(150_000) { (it % 251).toByte() }
        var opens = 0
        val progress = mutableListOf<Long>()
        val body: RequestBody = UploadRequestBody(payload.size.toLong(), {
            opens++
            payload.inputStream()
        }, progress::add)
        repeat(2) {
            val sink = Buffer()
            body.writeTo(sink)
            assertArrayEquals(payload, sink.readByteArray())
        }
        assertEquals(2, opens)
        assertEquals(2, progress.count { it == 0L })
        assertEquals(payload.size.toLong(), progress.last())
    }

    @Test
    fun supportsUnknownAndEmptyLengths() {
        val sink = Buffer()
        val unknown = UploadRequestBody(-1, { "content".byteInputStream() }, {})
        assertEquals(-1L, unknown.contentLength())
        unknown.writeTo(sink)
        assertEquals("content", sink.readUtf8())
        val progress = mutableListOf<Long>()
        UploadRequestBody(0, { ByteArray(0).inputStream() }, progress::add).writeTo(sink)
        assertEquals(0L, sink.size)
        assertEquals(0L, progress.last())
    }

    @Test
    fun truncatedOrChangedSourceFailsAndClosesStream() {
        for (expected in listOf(5L, 20L)) {
            var closed = false
            val source = object : ByteArrayInputStream(ByteArray(10)) {
                override fun close() { closed = true }
            }
            assertThrows(IOException::class.java) {
                UploadRequestBody(expected, { source }, {}).writeTo(Buffer())
            }
            assertTrue(closed)
        }
    }

    @Test
    fun failedDestinationClosesProviderStream() {
        var closed = false
        val source = object : ByteArrayInputStream(ByteArray(100_000)) {
            override fun close() { closed = true }
        }
        val sink = object : okio.Sink {
            override fun write(source: Buffer, byteCount: Long) { throw IOException("Disconnected") }
            override fun flush() = Unit
            override fun close() = Unit
            override fun timeout() = okio.Timeout.NONE
        }.buffer()
        assertThrows(IOException::class.java) {
            UploadRequestBody(100_000, { source }, {}).writeTo(sink)
        }
        assertTrue(closed)
    }
}
