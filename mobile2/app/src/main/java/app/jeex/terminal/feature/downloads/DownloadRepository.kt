package app.jeex.terminal.feature.downloads

import android.Manifest
import android.content.ContentValues
import android.content.Context
import android.content.pm.PackageManager
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.annotation.RequiresApi
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import app.jeex.terminal.core.net.JeexApi
import java.io.File
import java.io.IOException
import java.util.UUID
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.withContext

data class StoredDownload(
    val id: String,
    val displayName: String,
    val mimeType: String,
    val contentUri: String,
    val localPath: String,
    val size: Long,
    val sourcePath: String,
    val hostId: String,
    val hostName: String,
    val sessionId: String,
    val downloadedAt: Long,
)

data class DownloadRequest(
    val hostId: String,
    val remotePath: String,
    val sessionId: String? = null,
    val suggestedName: String = "",
    val hostName: String = "",
)

data class DownloadPage(
    val items: List<StoredDownload>,
    val total: Int,
)

class DownloadPermissionRequiredException : IOException("需要存储权限才能保存到手机下载目录")

class DownloadRepository(
    context: Context,
    private val api: JeexApi,
) {
    private val appContext = context.applicationContext
    private val helper = DownloadDatabase(appContext)
    private val _revision = MutableStateFlow(0L)
    val revision: StateFlow<Long> = _revision.asStateFlow()

    suspend fun downloadRemote(request: DownloadRequest): StoredDownload = withContext(Dispatchers.IO) {
        require(request.hostId.isNotBlank()) { "缺少主机信息" }
        require(request.remotePath.isNotBlank()) { "缺少远程文件路径" }
        if (needsLegacyStoragePermission(appContext)) throw DownloadPermissionRequiredException()

        val name = safeDownloadName(request.suggestedName.ifBlank {
            request.remotePath.substringAfterLast('/').ifBlank { "download" }
        })
        val mimeType = mimeTypeFor(name)
        val destination = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            prepareMediaStoreDestination(name, mimeType)
        } else {
            prepareLegacyDestination(name, mimeType)
        }

        val saved = try {
            destination.open().use { output ->
                api.sftpDownload(request.hostId, request.remotePath, request.sessionId, output)
            }
        } catch (failure: Exception) {
            destination.abort()
            throw failure
        }

        val actualName = destination.finish(saved)
        val record = StoredDownload(
            id = UUID.randomUUID().toString(),
            displayName = actualName,
            mimeType = mimeType,
            contentUri = destination.contentUri.toString(),
            localPath = destination.localPath.orEmpty(),
            size = saved,
            sourcePath = request.remotePath,
            hostId = request.hostId,
            hostName = request.hostName,
            sessionId = request.sessionId.orEmpty(),
            downloadedAt = System.currentTimeMillis(),
        )
        try {
            insert(record)
        } catch (failure: Exception) {
            destination.abort()
            throw failure
        }
        _revision.value++
        record
    }

    suspend fun page(offset: Int, limit: Int): DownloadPage = withContext(Dispatchers.IO) {
        val safeOffset = offset.coerceAtLeast(0)
        val safeLimit = limit.coerceIn(1, 100)
        val result = helper.readableDatabase.query(
            TABLE,
            COLUMNS,
            null,
            null,
            null,
            null,
            "$DOWNLOADED_AT DESC, $ID DESC",
            "$safeOffset,$safeLimit",
        ).use { cursor ->
            buildList {
                while (cursor.moveToNext()) add(cursor.toDownload())
            }
        }
        DownloadPage(result, total())
    }

    suspend fun total(): Int = withContext(Dispatchers.IO) {
        helper.readableDatabase.rawQuery("SELECT COUNT(*) FROM $TABLE", null).use { cursor ->
            if (cursor.moveToFirst()) cursor.getInt(0) else 0
        }
    }

    suspend fun delete(record: StoredDownload) = withContext(Dispatchers.IO) {
        deleteLocalFile(record)
        helper.writableDatabase.delete(TABLE, "$ID=?", arrayOf(record.id))
        _revision.value++
    }

    suspend fun clearAll() = withContext(Dispatchers.IO) {
        val records = all()
        var failed = false
        records.forEach { record -> if (!deleteLocalFile(record)) failed = true }
        if (failed) throw IOException("部分本地文件未能删除，下载记录已保留，请稍后重试")
        helper.writableDatabase.delete(TABLE, null, null)
        _revision.value++
    }

    suspend fun isAvailable(record: StoredDownload): Boolean = withContext(Dispatchers.IO) {
        if (record.localPath.isNotBlank()) return@withContext File(record.localPath).isFile
        val uri = runCatching { Uri.parse(record.contentUri) }.getOrNull() ?: return@withContext false
        runCatching {
            appContext.contentResolver.openAssetFileDescriptor(uri, "r")?.use { true } ?: false
        }.getOrDefault(false)
    }

    private fun insert(record: StoredDownload) {
        val values = ContentValues().apply {
            put(ID, record.id)
            put(DISPLAY_NAME, record.displayName)
            put(MIME_TYPE, record.mimeType)
            put(CONTENT_URI, record.contentUri)
            put(LOCAL_PATH, record.localPath)
            put(SIZE, record.size)
            put(SOURCE_PATH, record.sourcePath)
            put(HOST_ID, record.hostId)
            put(HOST_NAME, record.hostName)
            put(SESSION_ID, record.sessionId)
            put(DOWNLOADED_AT, record.downloadedAt)
        }
        val id = helper.writableDatabase.insertOrThrow(TABLE, null, values)
        if (id < 0) error("保存下载记录失败")
    }

    private fun all(): List<StoredDownload> = helper.readableDatabase.query(
        TABLE,
        COLUMNS,
        null,
        null,
        null,
        null,
        "$DOWNLOADED_AT DESC, $ID DESC",
    ).use { cursor ->
        buildList {
            while (cursor.moveToNext()) add(cursor.toDownload())
        }
    }

    private fun deleteLocalFile(record: StoredDownload): Boolean {
        var removed = true
        if (record.localPath.isNotBlank()) {
            val file = File(record.localPath)
            if (file.exists() && !file.delete()) removed = false
        }
        if (record.localPath.isBlank() && record.contentUri.startsWith("content:")) {
            val uri = runCatching { Uri.parse(record.contentUri) }.getOrNull()
            if (uri != null) {
                runCatching { appContext.contentResolver.delete(uri, null, null) }
                    .onFailure { failure ->
                        // A provider may report zero rows for an already-missing file.
                        if (failure !is SecurityException) removed = false
                    }
            }
        }
        return removed
    }

    @RequiresApi(Build.VERSION_CODES.Q)
    private fun prepareMediaStoreDestination(name: String, mimeType: String): DownloadDestination {
        val resolver = appContext.contentResolver
        val values = ContentValues().apply {
            put(MediaStore.MediaColumns.DISPLAY_NAME, name)
            put(MediaStore.MediaColumns.MIME_TYPE, mimeType)
            put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS)
            put(MediaStore.MediaColumns.IS_PENDING, 1)
        }
        val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
            ?: throw IOException("无法在手机下载目录创建文件")
        return DownloadDestination(
            contentUri = uri,
            localPath = null,
            open = { resolver.openOutputStream(uri, "w") ?: throw IOException("无法写入手机下载目录") },
            finish = { size ->
                val actualName = resolver.query(
                    uri,
                    arrayOf(MediaStore.MediaColumns.DISPLAY_NAME),
                    null,
                    null,
                    null,
                )?.use { cursor -> if (cursor.moveToFirst()) cursor.getString(0) else null } ?: name
                resolver.update(
                    uri,
                    ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) },
                    null,
                    null,
                )
                if (size <= 0) throw IOException("下载文件为空")
                actualName.ifBlank { name }
            },
            abort = { runCatching { resolver.delete(uri, null, null) } },
        )
    }

    private fun prepareLegacyDestination(name: String, mimeType: String): DownloadDestination {
        if (ContextCompat.checkSelfPermission(appContext, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED) {
            throw DownloadPermissionRequiredException()
        }
        val directory = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS)
        if (!directory.exists() && !directory.mkdirs()) throw IOException("无法创建手机下载目录")
        val file = availableLegacyFile(directory, name)
        val uri = FileProvider.getUriForFile(appContext, "${appContext.packageName}.fileprovider", file)
        return DownloadDestination(
            contentUri = uri,
            localPath = file.absolutePath,
            open = { file.outputStream() },
            finish = { size ->
                if (size <= 0) {
                    file.delete()
                    throw IOException("下载文件为空")
                }
                android.media.MediaScannerConnection.scanFile(
                    appContext,
                    arrayOf(file.absolutePath),
                    arrayOf(mimeType),
                    null,
                )
                file.name
            },
            abort = { file.delete() },
        )
    }

    private inner class DownloadDestination(
        val contentUri: Uri,
        val localPath: String?,
        val open: () -> java.io.OutputStream,
        val finish: (Long) -> String,
        val abort: () -> Unit,
    )
}

private class DownloadDatabase(context: Context) : SQLiteOpenHelper(context, "jeex-downloads.db", null, 1) {
    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            """
            CREATE TABLE $TABLE (
                $ID TEXT PRIMARY KEY NOT NULL,
                $DISPLAY_NAME TEXT NOT NULL,
                $MIME_TYPE TEXT NOT NULL,
                $CONTENT_URI TEXT NOT NULL,
                $LOCAL_PATH TEXT NOT NULL DEFAULT '',
                $SIZE INTEGER NOT NULL DEFAULT 0,
                $SOURCE_PATH TEXT NOT NULL,
                $HOST_ID TEXT NOT NULL,
                $HOST_NAME TEXT NOT NULL DEFAULT '',
                $SESSION_ID TEXT NOT NULL DEFAULT '',
                $DOWNLOADED_AT INTEGER NOT NULL
            )
            """.trimIndent(),
        )
        db.execSQL("CREATE INDEX download_history_time ON $TABLE($DOWNLOADED_AT DESC)")
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) = Unit
}

private fun android.database.Cursor.toDownload() = StoredDownload(
    id = getString(getColumnIndexOrThrow(ID)),
    displayName = getString(getColumnIndexOrThrow(DISPLAY_NAME)),
    mimeType = getString(getColumnIndexOrThrow(MIME_TYPE)),
    contentUri = getString(getColumnIndexOrThrow(CONTENT_URI)),
    localPath = getString(getColumnIndexOrThrow(LOCAL_PATH)),
    size = getLong(getColumnIndexOrThrow(SIZE)),
    sourcePath = getString(getColumnIndexOrThrow(SOURCE_PATH)),
    hostId = getString(getColumnIndexOrThrow(HOST_ID)),
    hostName = getString(getColumnIndexOrThrow(HOST_NAME)),
    sessionId = getString(getColumnIndexOrThrow(SESSION_ID)),
    downloadedAt = getLong(getColumnIndexOrThrow(DOWNLOADED_AT)),
)

internal fun needsLegacyStoragePermission(context: Context): Boolean =
    Build.VERSION.SDK_INT < Build.VERSION_CODES.Q &&
        ContextCompat.checkSelfPermission(context, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED

internal fun safeDownloadName(value: String): String {
    val cleaned = value.substringAfterLast('/').substringAfterLast('\\')
        .replace(Regex("[\\u0000-\\u001f/:*?\"<>|]"), "_")
        .trim()
        .trimEnd('.')
    return cleaned.ifBlank { "download" }.take(180)
}

internal fun availableLegacyFile(directory: File, preferred: String): File {
    val safe = safeDownloadName(preferred)
    val dot = safe.lastIndexOf('.')
    val stem = if (dot > 0) safe.substring(0, dot) else safe
    val extension = if (dot > 0) safe.substring(dot) else ""
    var candidate = File(directory, safe)
    var index = 1
    while (candidate.exists() && index < 10_000) {
        candidate = File(directory, "$stem ($index)$extension")
        index++
    }
    if (candidate.exists()) throw IOException("下载目录中同名文件过多")
    return candidate
}

internal fun mimeTypeFor(name: String): String {
    return when (name.substringAfterLast('.', "").lowercase()) {
        "apk" -> "application/vnd.android.package-archive"
        "png" -> "image/png"
        "jpg", "jpeg" -> "image/jpeg"
        "gif" -> "image/gif"
        "webp" -> "image/webp"
        "svg" -> "image/svg+xml"
        "bmp" -> "image/bmp"
        "pdf" -> "application/pdf"
        "txt", "log", "md", "markdown", "json", "xml", "yaml", "yml", "csv", "ini", "conf",
        "ts", "tsx", "js", "jsx", "vue", "go", "py", "java", "kt", "rs", "sh", "css", "html" -> "text/plain"
        "zip" -> "application/zip"
        "gz", "tgz" -> "application/gzip"
        "bz2" -> "application/x-bzip2"
        "xz" -> "application/x-xz"
        "tar" -> "application/x-tar"
        "7z" -> "application/x-7z-compressed"
        "rar" -> "application/vnd.rar"
        "mp3" -> "audio/mpeg"
        "wav" -> "audio/wav"
        "ogg" -> "audio/ogg"
        "mp4" -> "video/mp4"
        "webm" -> "video/webm"
        "doc" -> "application/msword"
        "docx" -> "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
        "xls" -> "application/vnd.ms-excel"
        "xlsx" -> "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
        else -> "application/octet-stream"
    }
}

private const val TABLE = "downloads"
private const val ID = "id"
private const val DISPLAY_NAME = "display_name"
private const val MIME_TYPE = "mime_type"
private const val CONTENT_URI = "content_uri"
private const val LOCAL_PATH = "local_path"
private const val SIZE = "size"
private const val SOURCE_PATH = "source_path"
private const val HOST_ID = "host_id"
private const val HOST_NAME = "host_name"
private const val SESSION_ID = "session_id"
private const val DOWNLOADED_AT = "downloaded_at"

private val COLUMNS = arrayOf(
    ID, DISPLAY_NAME, MIME_TYPE, CONTENT_URI, LOCAL_PATH, SIZE,
    SOURCE_PATH, HOST_ID, HOST_NAME, SESSION_ID, DOWNLOADED_AT,
)
