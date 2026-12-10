package app.jeex.terminal.feature.update

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AppUpdaterTest {

    @Test
    fun comparesSemanticVersionsProperly() {
        assertTrue(compareSemanticVersions("0.1.0", "v0.3.76") < 0)
        assertTrue(compareSemanticVersions("0.3.9", "0.3.10") < 0)
        assertEquals(0, compareSemanticVersions("v0.3.76", "0.3.76"))
        assertTrue(compareSemanticVersions("1.0.0", "0.9.9") > 0)
    }

    @Test
    fun prefersNewestStableReleaseWithApkAsset() {
        val releases = listOf(
            GitHubReleaseDto(
                tagName = "v0.3.77",
                name = "v0.3.77",
                assets = listOf(GitHubReleaseAsset("checksums.txt", 100, "https://example/c.txt")),
            ),
            GitHubReleaseDto(
                tagName = "v0.3.76",
                name = "v0.3.76",
                body = "优化移动端性能",
                assets = listOf(
                    GitHubReleaseAsset("app-debug.apk.sha256", 64, "https://example/a.sha256"),
                    GitHubReleaseAsset("app-debug.apk", 18_500_000, "https://example/app-debug.apk"),
                ),
            ),
        )
        val info = selectBestRelease(releases, currentVersion = "0.1.0")
        assertNotNull(info)
        info!!
        assertEquals("0.3.76", info.latestVersion)
        assertEquals("app-debug.apk", info.apkName)
        assertEquals("https://example/app-debug.apk", info.apkUrl)
        assertTrue(info.hasUpdate)
    }

    @Test
    fun reportsUpToDateWhenVersionMatches() {
        val releases = listOf(
            GitHubReleaseDto(
                tagName = "v0.3.76",
                assets = listOf(GitHubReleaseAsset("jeex-release.apk", 12_000_000, "https://example/r.apk")),
            ),
        )
        val info = selectBestRelease(releases, currentVersion = "0.3.76")
        assertNotNull(info)
        assertFalse(info!!.hasUpdate)
    }

    @Test
    fun prefersAndroidReleaseLineOverNewerServerRelease() {
        val releases = listOf(
            GitHubReleaseDto(
                tagName = "v0.3.90",
                name = "v0.3.90",
                assets = listOf(GitHubReleaseAsset("checksums.txt", 100, "https://example/c.txt")),
            ),
            GitHubReleaseDto(
                tagName = "android-v0.3.87",
                name = "Android v0.3.87",
                assets = listOf(
                    GitHubReleaseAsset("jeex-terminal-0.3.87-release.apk", 5_700_000, "https://example/a.apk"),
                ),
            ),
        )
        val info = selectBestRelease(releases, currentVersion = "0.3.86")
        assertNotNull(info)
        info!!
        assertEquals("0.3.87", info.latestVersion)
        assertEquals("https://example/a.apk", info.apkUrl)
        assertTrue(info.hasUpdate)
    }

    @Test
    fun treatsAndroidTagAndPlainVersionAsSameRelease() {
        val releases = listOf(
            GitHubReleaseDto(
                tagName = "android-v0.3.87",
                assets = listOf(GitHubReleaseAsset("jeex-terminal-0.3.87-release.apk", 100, "https://example/a.apk")),
            ),
        )
        val info = selectBestRelease(releases, currentVersion = "0.3.87")
        assertNotNull(info)
        assertEquals("0.3.87", info!!.latestVersion)
        assertFalse(info.hasUpdate)
    }

    @Test
    fun fallsBackToCombinedReleaseWhenNoAndroidTagExists() {
        val releases = listOf(
            GitHubReleaseDto(
                tagName = "v0.3.85",
                assets = listOf(GitHubReleaseAsset("checksums.txt", 100, "https://example/c.txt")),
            ),
            GitHubReleaseDto(
                tagName = "v0.3.84",
                assets = listOf(
                    GitHubReleaseAsset("jeex-terminal-0.3.84-release.apk", 5_744_183, "https://example/legacy.apk"),
                ),
            ),
        )
        val info = selectBestRelease(releases, currentVersion = "0.3.83")
        assertNotNull(info)
        info!!
        assertEquals("0.3.84", info.latestVersion)
        assertEquals("https://example/legacy.apk", info.apkUrl)
    }
}
