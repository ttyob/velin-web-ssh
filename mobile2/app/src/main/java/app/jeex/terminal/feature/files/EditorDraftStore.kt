package app.jeex.terminal.feature.files

import android.content.Context
import java.io.File
import java.security.MessageDigest

internal class EditorDraftStore(context: Context) {
    private val directory = File(context.applicationContext.filesDir, "editor-drafts")

    @Synchronized
    fun load(scope: String): String? = runCatching {
        val file = file(scope)
        file.takeIf { it.isFile }?.readText()
    }.getOrNull()

    @Synchronized
    fun save(scope: String, text: String) {
        runCatching {
            directory.mkdirs()
            val target = file(scope)
            val temporary = File(directory, target.name + ".tmp")
            temporary.writeText(text)
            if (!temporary.renameTo(target)) {
                target.delete()
                temporary.renameTo(target)
            }
        }
    }

    @Synchronized
    fun clear(scope: String) {
        runCatching { file(scope).delete() }
    }

    private fun file(scope: String): File = File(directory, digest(scope) + ".txt")

    private fun digest(value: String): String = MessageDigest.getInstance("SHA-256")
        .digest(value.toByteArray(Charsets.UTF_8))
        .joinToString("") { "%02x".format(it) }
}
