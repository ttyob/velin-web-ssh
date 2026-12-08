package app.jeex.terminal.core.net

import java.io.InputStream
import java.io.OutputStream

/**
 * Copies [input] into [sink] and reports the byte count, failing when the body
 * is shorter than the promised Content-Length. Without the check a dropped
 * connection looks like a finished save and leaves a truncated file behind.
 */
internal fun copyDownload(input: InputStream, sink: OutputStream, expected: Long): Long {
    var copied = 0L
    val buffer = ByteArray(DEFAULT_BUFFER_SIZE)
    while (true) {
        val read = input.read(buffer)
        if (read < 0) break
        sink.write(buffer, 0, read)
        copied += read
    }
    sink.flush()
    if (expected >= 0 && copied != expected) {
        throw ApiException(0, "download_incomplete", "下载不完整，已接收 " + copied + " / " + expected + " 字节")
    }
    return copied
}
