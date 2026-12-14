package app.jeex.terminal.feature.background

import java.nio.file.Files
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class LegacyResidentCleanupTest {
    @Test fun validatesInputsAndProducesPortableShell() {
        assertThrows(IllegalArgumentException::class.java) {
            legacyResidentCleanupScript("bad;package", 0, "/data/adb/a", "/data/adb/b")
        }
        assertThrows(IllegalArgumentException::class.java) {
            legacyResidentCleanupScript("app.jeex.terminal", -1, "/data/adb/a", "/data/adb/b")
        }
        val script = legacyResidentCleanupScript(
            "app.jeex.terminal",
            10,
            "/data/adb/jeex-terminal/10-app.jeex.terminal",
            "/data/adb/service.d/jeex-terminal-10-app.jeex.terminal.sh",
        )
        val file = Files.createTempFile("jeex-legacy-cleanup-", ".sh").toFile()
        try {
            file.writeText(script)
            val process = ProcessBuilder("/bin/sh", "-n", file.absolutePath)
                .redirectErrorStream(true).start()
            assertEquals(process.inputStream.bufferedReader().readText(), 0, process.waitFor())
        } finally {
            file.delete()
        }
        assertTrue(script.contains("RUN_IN_BACKGROUND"))
        assertTrue(script.contains("JEEX_LEGACY_RESIDENT_CLEANED"))
        assertFalse(script.contains("MainActivity"))
    }
}
