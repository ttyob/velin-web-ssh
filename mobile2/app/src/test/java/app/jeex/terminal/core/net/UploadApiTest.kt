package app.jeex.terminal.core.net

import java.net.ServerSocket
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.mockito.Mockito.mock
import org.mockito.Mockito.`when`
import org.mockito.Mockito.verify

class UploadApiTest {
    private fun auth(serverUrl: String): AuthStore = mock(AuthStore::class.java).also {
        `when`(it.serverUrl).thenReturn(serverUrl)
        `when`(it.cookieJarJson).thenReturn("")
        `when`(it.csrfToken).thenReturn("old-token", "new-token")
    }

    @Test
    fun csrfRetryReopensSourceAndPreservesDestinationAndSession() = runBlocking {
        val server = ServerSocket(0, 3, java.net.InetAddress.getByName("127.0.0.1"))
        server.soTimeout = 5000
        val executor = Executors.newSingleThreadExecutor()
        val payload = "provider content".toByteArray()
        val received = mutableListOf<ByteArray>()
        val destinations = mutableListOf<String>()
        val tokens = mutableListOf<String?>()
        val serving = executor.submit {
            repeat(3) { attempt ->
                server.accept().use { socket ->
                    socket.soTimeout = 5000
                    val input = socket.getInputStream().bufferedReader(Charsets.US_ASCII)
                    val requestLine = input.readLine()
                    val headers = mutableMapOf<String, String>()
                    while (true) {
                        val line = input.readLine() ?: error("Unexpected EOF")
                        if (line.isEmpty()) break
                        headers[line.substringBefore(':').lowercase()] = line.substringAfter(':').trim()
                    }
                    val length = headers["content-length"]?.toInt() ?: 0
                    val body = CharArray(length)
                    var count = 0
                    while (count < length) {
                        val read = input.read(body, count, length - count)
                        check(read > 0)
                        count += read
                    }
                    if (attempt != 1) {
                        destinations += requestLine
                        tokens += headers["x-csrf-token"]
                        received += String(body).toByteArray()
                    } else {
                        assertTrue(requestLine.startsWith("GET /api/csrf "))
                    }
                    val response = when (attempt) {
                        0 -> "{\"code\":\"csrf_rejected\"}"
                        1 -> "{\"token\":\"new-token\"}"
                        else -> "{}"
                    }
                    val status = if (attempt == 0) "403 Forbidden" else "200 OK"
                    socket.getOutputStream().write(
                        "HTTP/1.1 $status\r\nContent-Length: ${response.length}\r\nConnection: close\r\n\r\n$response".toByteArray(),
                    )
                }
            }
        }
        try {
            val auth = auth("http://127.0.0.1:${server.localPort}")
            var opens = 0
            withTimeout(5000) {
                JeexApi(auth).sftpUpload("host", "/chosen/a & b.txt", payload.size.toLong(), {
                    opens++
                    payload.inputStream()
                }, "session&1")
            }
            withContext(Dispatchers.IO) { serving.get(5, TimeUnit.SECONDS) }
            assertEquals(2, opens)
            assertEquals(2, received.size)
            received.forEach { assertArrayEquals(payload, it) }
            assertEquals(destinations[0], destinations[1])
            assertTrue(destinations[0].contains("path=%2Fchosen%2Fa+%26+b.txt"))
            assertTrue(destinations[0].contains("session=session%261"))
            assertEquals(listOf("old-token", "new-token"), tokens)
            verify(auth).csrfToken = "new-token"
        } finally {
            server.close()
            executor.shutdownNow()
        }
    }

    @Test
    fun cancellingCoroutineClosesTheInFlightHttpCall() = runBlocking {
        val server = ServerSocket(0, 1, java.net.InetAddress.getByName("127.0.0.1"))
        val executor = Executors.newSingleThreadExecutor()
        val headersReceived = CountDownLatch(1)
        val disconnected = executor.submit<Int> {
            server.accept().use { socket ->
                socket.soTimeout = 5000
                val input = socket.getInputStream().bufferedReader()
                while (true) {
                    val line = input.readLine() ?: return@submit -2
                    if (line.isEmpty()) break
                }
                headersReceived.countDown()
                // No response: the client must close this connection when cancelled.
                input.read()
            }
        }
        try {
            val api = JeexApi(auth("http://127.0.0.1:${server.localPort}"))
            val upload = launch {
                api.sftpUpload("host", "/chosen/empty.txt", 0, { ByteArray(0).inputStream() })
            }
            try {
                assertTrue(withContext(Dispatchers.IO) { headersReceived.await(5, TimeUnit.SECONDS) })
                withTimeout(1000) { upload.cancelAndJoin() }
                assertEquals(-1, withContext(Dispatchers.IO) { disconnected.get(5, TimeUnit.SECONDS) })
            } finally {
                upload.cancelAndJoin()
            }
        } finally {
            server.close()
            executor.shutdownNow()
        }
    }
}
