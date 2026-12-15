package app.jeex.terminal.feature.network

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.util.UUID
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import tsnetbridge.Tsnetbridge

@RunWith(AndroidJUnit4::class)
class TailnetStartupTest {
    @Test
    fun firstStartAndRestartUsePrivateLogDirectory() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val directory = File(context.noBackupFilesDir, "tailnet-test-${UUID.randomUUID()}")
        try {
            // No public control server or real account is needed to exercise
            // NewLocalBackend, where Android previously aborted in LogsDir.
            Tsnetbridge.setAndroidNetwork("", "[]")
            repeat(2) {
                val node = Tsnetbridge.start(directory.absolutePath, "jeex-test", "http://127.0.0.1:1", "")
                try {
                    assertTrue(File(directory, "logs").isDirectory)
                    assertTrue(node.startProxy("test-proxy-token").startsWith("127.0.0.1:"))
                    val status = JSONObject(node.statusJSON())
                    assertEquals("NeedsLogin", status.getString("state"))
                } finally {
                    node.close()
                }
            }
        } finally {
            directory.deleteRecursively()
        }
    }

    @Test
    fun unwritableStatePathReturnsAnException() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val file = File(context.noBackupFilesDir, "tailnet-file-${UUID.randomUUID()}")
        try {
            file.writeText("not a directory")
            val failure = runCatching {
                Tsnetbridge.start(file.absolutePath, "jeex-test", "http://127.0.0.1:1", "")
            }.exceptionOrNull()
            assertTrue(failure is Exception)
            assertTrue(failure?.message.orEmpty().contains("日志目录"))
        } finally {
            file.delete()
        }
    }
}
