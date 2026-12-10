package app.jeex.terminal.core.net

import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody
import okio.BufferedSink
import java.io.IOException
import java.io.InputStream

/** Reopens provider content on explicit retry, with bounded memory and throttled progress. */
internal class UploadRequestBody(
    private val size: Long,
    private val openSource: () -> InputStream,
    private val onProgress: (Long) -> Unit,
) : RequestBody() {
    override fun contentType() = "application/octet-stream".toMediaType()
    override fun contentLength() = size.takeIf { it >= 0 } ?: -1L

    // Only the API's explicit CSRF retry may replay a provider stream.
    override fun isOneShot() = true

    override fun writeTo(sink: BufferedSink) {
        var sent = 0L
        var lastUpdate = System.nanoTime()
        onProgress(0)
        openSource().use { input ->
            val buffer = ByteArray(64 * 1024)
            while (true) {
                val count = input.read(buffer)
                if (count < 0) break
                if (count == 0) continue
                if (size >= 0 && count > size - sent) throw IOException("文件大小已变化，请重新选择文件")
                sink.write(buffer, 0, count)
                sent += count
                val now = System.nanoTime()
                if (now - lastUpdate >= 100_000_000L) {
                    onProgress(sent)
                    lastUpdate = now
                }
            }
        }
        if (size >= 0 && sent != size) throw IOException("文件读取不完整，请重新选择文件")
        onProgress(sent)
    }
}
