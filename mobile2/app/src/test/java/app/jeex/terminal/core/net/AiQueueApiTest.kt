package app.jeex.terminal.core.net

import app.jeex.terminal.core.model.AiQueueTask
import java.net.ServerSocket
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import org.junit.Assert.*
import org.junit.Test
import org.mockito.Mockito.*

class AiQueueApiTest {
    @Test fun changingAccountDuringCsrfFetchCannotSubmitOrOverwriteNewAccountToken(): Unit = runBlocking {
        val server=ServerSocket(0,1,java.net.InetAddress.getByName("127.0.0.1"))
        val headersReceived=CountDownLatch(1);val releaseResponse=CountDownLatch(1)
        val executor=Executors.newSingleThreadExecutor()
        var username="old-account"
        val auth=mock(AuthStore::class.java)
        `when`(auth.serverUrl).thenReturn("http://127.0.0.1:${server.localPort}")
        `when`(auth.lastUsername).thenAnswer { username }
        `when`(auth.csrfToken).thenReturn("")
        `when`(auth.cookieJarJson).thenReturn("")
        val serving=executor.submit {
            server.accept().use { socket ->
                socket.soTimeout=5000
                val input=socket.getInputStream().bufferedReader()
                assertTrue(input.readLine().contains("/api/csrf"))
                while (!input.readLine().isNullOrEmpty()) { }
                headersReceived.countDown();assertTrue(releaseResponse.await(5,TimeUnit.SECONDS))
                val body="{\"token\":\"old-server-token\"}"
                socket.getOutputStream().write(("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: ${body.length}\r\nConnection: close\r\n\r\n"+body).toByteArray())
            }
        }
        try {
            val operation=async { runCatching { JeexApi(auth).enqueueAiTask("session",AiQueueTask("task-uuid","work",cli="claude",directory="/p")) } }
            assertTrue(withContext(Dispatchers.IO) { headersReceived.await(5,TimeUnit.SECONDS) })
            username="new-account";releaseResponse.countDown()
            val failure=operation.await().exceptionOrNull()
            assertTrue(failure is ApiException && failure.code=="identity_changed")
            verify(auth,never()).csrfToken="old-server-token"
            serving.get(5,TimeUnit.SECONDS)
        } finally { releaseResponse.countDown();server.close();executor.shutdownNow() }
    }
}
