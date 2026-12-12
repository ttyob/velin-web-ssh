package app.jeex.terminal.feature.ai

import org.junit.Assert.*
import org.junit.Test

class CodexMainConversationTest {
    @Test fun sameDirectoryTerminalsNeverShareAConnectionKey() {
        val first = codexConnectionKey("http://192.168.0.100:8377", "admin", "terminal-a")
        val second = codexConnectionKey("http://192.168.0.100:8377", "admin", "terminal-b")
        val otherServer = codexConnectionKey("http://192.168.0.28:8377", "admin", "terminal-a")
        val otherUser = codexConnectionKey("http://192.168.0.100:8377", "another", "terminal-a")
        assertEquals(4, setOf(first, second, otherServer, otherUser).size)
        assertEquals(first, codexConnectionKey("http://192.168.0.100:8377", "admin", "terminal-a"))
    }

    @Test fun onlyExplicitOrAcknowledgedThreadIdsCanOpenAutomatically() {
        val previous = "01a25f59-701c-78b1-bfdc-273a42061c1d"
        val resumed = "01a262f3-e27d-7f92-8614-82377fd88472"
        assertNull(initialCodexThreadId("", null))
        assertNull(initialCodexThreadId("new", "most-recent"))
        assertEquals(previous, initialCodexThreadId("", previous))
        assertEquals(resumed, initialCodexThreadId(resumed, previous))
    }

    @Test fun oldBackendRequiresAnUpdateInsteadOfPendingIdentity() {
        for (status in listOf(404, 405)) {
            val message = codexServiceError("http://192.168.0.100:8377", status, "not found")
            assertTrue(message.contains("192.168.0.100:8377"))
            assertTrue(message.contains("更新这台服务端"))
            assertFalse(message.contains("正在确认"))
        }
        assertEquals("请重新登录", codexServiceError("server", 401, "请重新登录"))
    }
}
