package app.jeex.terminal.feature.downloads

import java.nio.file.Files
import kotlin.io.path.createTempDirectory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test

class DownloadNamingTest {
    @Test
    fun stripsPathAndUnsafeCharacters() {
        assertEquals("report_name.txt", safeDownloadName("/tmp/a/report:name.txt"))
        assertEquals("download", safeDownloadName("  ///  "))
    }

    @Test
    fun choosesStableDuplicateNames() {
        val directory = createTempDirectory("downloads").toFile()
        try {
            Files.write(directory.resolve("report.txt").toPath(), byteArrayOf(1))
            Files.write(directory.resolve("report (1).txt").toPath(), byteArrayOf(2))
            assertEquals("report (2).txt", availableLegacyFile(directory, "report.txt").name)
        } finally {
            directory.deleteRecursively()
        }
    }

    @Test
    fun assignsOpenableMimeTypes() {
        assertEquals("image/png", mimeTypeFor("preview.png"))
        assertEquals("application/vnd.android.package-archive", mimeTypeFor("app.apk"))
        assertEquals("text/plain", mimeTypeFor("README.md"))
        assertNotEquals("", mimeTypeFor("unknown.bin"))
    }
}
