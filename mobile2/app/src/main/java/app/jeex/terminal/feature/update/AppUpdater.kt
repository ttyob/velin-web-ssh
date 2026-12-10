package app.jeex.terminal.feature.update

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.core.content.FileProvider
import app.jeex.terminal.BuildConfig
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.File
import java.io.FileOutputStream
import java.util.concurrent.TimeUnit

const val GITHUB_REPO = "ttyob/velin-web-ssh"
const val GITHUB_RELEASES_PAGE = "https://github.com/$GITHUB_REPO/releases"
private const val GITHUB_RELEASES_API = "https://api.github.com/repos/$GITHUB_REPO/releases?per_page=10"

/** Android artifacts ship on their own `android-v<version>` tag line. */
private const val ANDROID_TAG_PREFIX = "android-"

@Serializable
internal data class GitHubReleaseAsset(
    val name: String = "",
    val size: Long = 0L,
    @SerialName("browser_download_url") val downloadUrl: String = "",
)

@Serializable
internal data class GitHubReleaseDto(
    @SerialName("tag_name") val tagName: String = "",
    val name: String = "",
    val body: String = "",
    @SerialName("html_url") val htmlUrl: String = "",
    @SerialName("published_at") val publishedAt: String = "",
    val draft: Boolean = false,
    val prerelease: Boolean = false,
    val assets: List<GitHubReleaseAsset> = emptyList(),
)

data class UpdateInfo(
    val currentVersion: String,
    val latestVersion: String,
    val releaseTitle: String,
    val releaseNotes: String,
    val publishedAt: String,
    val htmlUrl: String,
    val apkName: String?,
    val apkUrl: String?,
    val apkSize: Long,
    val hasUpdate: Boolean,
)

enum class InstallLaunchResult {
    Started,
    NeedsPermission,
    Failed,
}

private val updateJson = Json {
    ignoreUnknownKeys = true
    isLenient = true
}

private val updateClient: OkHttpClient by lazy {
    OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .followRedirects(true)
        .followSslRedirects(true)
        .build()
}

internal fun normalizeVersion(raw: String): String {
    val trimmed = raw.trim()
    val withoutStream = if (trimmed.startsWith(ANDROID_TAG_PREFIX, ignoreCase = true)) {
        trimmed.substring(ANDROID_TAG_PREFIX.length)
    } else {
        trimmed
    }
    return withoutStream.removePrefix("v").removePrefix("V")
}

/**
 * Compares two semantic version strings (e.g. "0.1.0" vs "v0.3.76").
 * Returns negative if [a] < [b], zero if equal, positive if [a] > [b].
 */
internal fun compareSemanticVersions(a: String, b: String): Int {
    val pa = parseVersionParts(a)
    val pb = parseVersionParts(b)
    val len = maxOf(pa.size, pb.size)
    for (i in 0 until len) {
        val va = pa.getOrElse(i) { 0 }
        val vb = pb.getOrElse(i) { 0 }
        if (va != vb) return va.compareTo(vb)
    }
    return 0
}

private fun parseVersionParts(raw: String): List<Int> {
    val core = normalizeVersion(raw).substringBefore('-').substringBefore('+')
    if (core.isBlank()) return listOf(0)
    return core.split('.').map { seg -> seg.filter(Char::isDigit).toIntOrNull() ?: 0 }
}

internal fun selectBestRelease(
    releases: List<GitHubReleaseDto>,
    currentVersion: String,
): UpdateInfo? {
    val stable = releases.filter { !it.draft && !it.prerelease && it.tagName.isNotBlank() }
    if (stable.isEmpty()) return null

    // Android has its own release line; fall back to any release carrying an APK so
    // older combined releases keep working, then to the newest release.
    val chosen = stable.firstOrNull { isAndroidRelease(it) }
        ?: stable.firstOrNull { pickApkAsset(it.assets) != null }
        ?: stable.first()
    val apk = pickApkAsset(chosen.assets)
    val latest = normalizeVersion(chosen.tagName)
    val current = normalizeVersion(currentVersion)
    val hasUpdate = compareSemanticVersions(current, latest) < 0

    return UpdateInfo(
        currentVersion = current,
        latestVersion = latest,
        releaseTitle = chosen.name.ifBlank { chosen.tagName },
        releaseNotes = chosen.body.trim(),
        publishedAt = chosen.publishedAt.replace('T', ' ').take(16),
        htmlUrl = chosen.htmlUrl.ifBlank { GITHUB_RELEASES_PAGE },
        apkName = apk?.name,
        apkUrl = apk?.downloadUrl?.takeIf { it.isNotBlank() },
        apkSize = apk?.size ?: 0L,
        hasUpdate = hasUpdate,
    )
}

private fun isAndroidRelease(release: GitHubReleaseDto): Boolean =
    release.tagName.startsWith(ANDROID_TAG_PREFIX, ignoreCase = true) &&
        pickApkAsset(release.assets) != null

internal fun pickApkAsset(assets: List<GitHubReleaseAsset>): GitHubReleaseAsset? {
    val apks = assets.filter { asset ->
        val lower = asset.name.lowercase()
        lower.endsWith(".apk") && asset.downloadUrl.isNotBlank()
    }
    if (apks.isEmpty()) return null
    return apks.firstOrNull { it.name.contains("release", ignoreCase = true) }
        ?: apks.firstOrNull { it.name.contains("android", ignoreCase = true) }
        ?: apks.first()
}

suspend fun checkGitHubUpdate(
    currentVersion: String = BuildConfig.VERSION_NAME,
): Result<UpdateInfo> = withContext(Dispatchers.IO) {
    runCatching {
        val request = Request.Builder()
            .url(GITHUB_RELEASES_API)
            .header("Accept", "application/vnd.github+json")
            .header("User-Agent", "Jeex-Terminal-Android/$currentVersion")
            .get()
            .build()

        updateClient.newCall(request).execute().use { response ->
            val body = response.body?.string().orEmpty()
            if (!response.isSuccessful) {
                if (response.code == 403) error("GitHub API 请求受限，请稍后再试或直接前往 Releases 页面")
                error("检查更新失败（HTTP ${response.code}）")
            }
            val releases = updateJson.decodeFromString<List<GitHubReleaseDto>>(body)
            selectBestRelease(releases, currentVersion)
                ?: error("未找到已发布的版本")
        }
    }
}

suspend fun downloadApkUpdate(
    context: Context,
    apkUrl: String,
    apkName: String,
    onProgress: (downloaded: Long, total: Long) -> Unit,
): Result<File> = withContext(Dispatchers.IO) {
    runCatching {
        val dir = File(context.cacheDir, "updates").apply { mkdirs() }
        // Clean previous cached APKs so cache doesn't grow unbounded.
        dir.listFiles()?.forEach { old -> runCatching { old.delete() } }

        val safeName = apkName.replace(Regex("""[^A-Za-z0-9._-]"""), "_").ifBlank { "jeex-update.apk" }
        val tmp = File(dir, "$safeName.tmp")
        val target = File(dir, safeName)

        val request = Request.Builder()
            .url(apkUrl)
            .header("User-Agent", "Jeex-Terminal-Android/${BuildConfig.VERSION_NAME}")
            .get()
            .build()

        updateClient.newCall(request).execute().use { response ->
            if (!response.isSuccessful) {
                error("下载失败（HTTP ${response.code}）")
            }
            val body = response.body ?: error("响应内容为空")
            val total = body.contentLength()
            var downloaded = 0L
            var lastEmit = 0L

            body.byteStream().use { input ->
                FileOutputStream(tmp).use { output ->
                    val buffer = ByteArray(16 * 1024)
                    while (true) {
                        val read = input.read(buffer)
                        if (read < 0) break
                        output.write(buffer, 0, read)
                        downloaded += read
                        val now = System.currentTimeMillis()
                        if (now - lastEmit >= 120L) {
                            lastEmit = now
                            onProgress(downloaded, total)
                        }
                    }
                }
            }
            onProgress(downloaded, total)
        }

        if (!tmp.exists() || tmp.length() == 0L) {
            error("下载的安装包为空")
        }
        if (target.exists()) target.delete()
        if (!tmp.renameTo(target)) {
            tmp.copyTo(target, overwrite = true)
            tmp.delete()
        }
        target
    }
}

fun installDownloadedApk(context: Context, apkFile: File): InstallLaunchResult {
    if (!context.packageManager.canRequestPackageInstalls()) {
        val settingsIntent = Intent(
            Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
            Uri.parse("package:${context.packageName}"),
        ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        runCatching { context.startActivity(settingsIntent) }
        return InstallLaunchResult.NeedsPermission
    }
    return runCatching {
        val uri = FileProvider.getUriForFile(
            context,
            "${context.packageName}.fileprovider",
            apkFile,
        )
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        context.startActivity(intent)
        InstallLaunchResult.Started
    }.getOrElse { InstallLaunchResult.Failed }
}

fun formatApkSize(bytes: Long): String {
    if (bytes <= 0L) return ""
    val mb = bytes.toDouble() / (1024.0 * 1024.0)
    return if (mb >= 1.0) String.format("%.1f MB", mb)
    else String.format("%.0f KB", bytes.toDouble() / 1024.0)
}
