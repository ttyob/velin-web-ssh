package app.jeex.terminal.core.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ConnectionJoinCodeTest {
    private val normalize: (String) -> String = { value ->
        value.takeIf { it.startsWith("http://") || it.startsWith("https://") } ?: "http://$value"
    }

    @Test
    fun parsesTailnetJoinCode() {
        val profile = ConnectionJoinCode.parse(
            "jeex://join?v=1&url=http%3A%2F%2Fjeexgs.tail16313d.ts.net%3A8377&name=Jeex%20NAS&tailnet=1&node=jeex-android",
            normalize,
        )

        assertEquals("Jeex NAS", profile.name)
        assertEquals("http://jeexgs.tail16313d.ts.net:8377", profile.serverUrl)
        assertTrue(profile.tailnetEnabled)
        assertEquals("jeex-android", profile.tailnetHostname)
        assertEquals("", profile.controlURL)
    }

    @Test
    fun parsesDirectServerAndHeadscaleControlPlane() {
        val profile = ConnectionJoinCode.parse(
            "jeex://join?v=1&url=https%3A%2F%2Fnas.example.com&name=NAS&tailnet=1&node=home-phone&control=https%3A%2F%2Fheadscale.example.com",
            normalize,
        )

        assertEquals("https://nas.example.com", profile.serverUrl)
        assertEquals("home-phone", profile.tailnetHostname)
        assertEquals("https://headscale.example.com", profile.controlURL)
    }

    @Test
    fun rejectsNonJeexOrNonHTTPCodes() {
        assertIllegalArgument {
            ConnectionJoinCode.parse("https://example.com/join?v=1&url=http%3A%2F%2Fserver", normalize)
        }
        assertIllegalArgument {
            ConnectionJoinCode.parse("jeex://join?v=1&url=ftp%3A%2F%2Fserver", normalize)
        }
    }

    @Test
    fun directConnectionCodeDisablesTailnet() {
        val profile = ConnectionJoinCode.parse(
            "jeex://join?v=1&url=https%3A%2F%2Fserver.example&tailnet=0&node=ignored",
            normalize,
        )
        assertFalse(profile.tailnetEnabled)
        assertEquals("server.example", profile.name)
    }

    private fun assertIllegalArgument(block: () -> Unit) {
        try {
            block()
            throw AssertionError("expected IllegalArgumentException")
        } catch (error: IllegalArgumentException) {
            assertTrue(error.message?.isNotBlank() == true)
        }
    }
}
