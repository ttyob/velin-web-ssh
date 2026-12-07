package app.jeex.terminal.feature.files

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.Link
import androidx.compose.material.icons.rounded.Movie
import androidx.compose.material.icons.rounded.PictureAsPdf
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

private data class FileBadge(val label: String, val color: Color)

private fun fileBadge(name: String, directory: Boolean, symlink: Boolean): FileBadge? {
    if (directory) return null
    if (symlink) return FileBadge("L", Color(0xFF6FA8DC))
    val lower = name.lowercase()
    // A dotted timestamp such as "interfaces.bak.2026-12-03-132651" must not
    // turn into a "2026" badge: use the last segment that holds letters.
    val segments = lower.split('.')
    val ext = segments.asReversed().firstOrNull { part ->
        part.isNotEmpty() && part.any { it.isLetter() }
    }.orEmpty()
    if (lower == "dockerfile" || lower.startsWith("dockerfile.")) return FileBadge("D", Color(0xFF2496ED))
    if (lower == "makefile") return FileBadge("M", Color(0xFF9AA7BD))
    return when (ext) {
        "go" -> FileBadge("GO", Color(0xFF54C7EC))
        "js", "mjs", "cjs" -> FileBadge("JS", Color(0xFFE3B341))
        "ts", "tsx" -> FileBadge("TS", Color(0xFF4D91E8))
        "jsx" -> FileBadge("JX", Color(0xFFE3B341))
        "vue" -> FileBadge("V", Color(0xFF42B883))
        "kt", "kts" -> FileBadge("K", Color(0xFF9A72E8))
        "java" -> FileBadge("J", Color(0xFFE58C55))
        "py" -> FileBadge("PY", Color(0xFFCFB94A))
        "rs" -> FileBadge("RS", Color(0xFFD78A5E))
        "c", "h" -> FileBadge("C", Color(0xFF6FA9DC))
        "cpp", "cc", "hpp" -> FileBadge("C+", Color(0xFF6FA9DC))
        "cs" -> FileBadge("C#", Color(0xFF70B875))
        "rb" -> FileBadge("RB", Color(0xFFD05A5A))
        "php" -> FileBadge("P", Color(0xFF8A7BD8))
        "swift" -> FileBadge("S", Color(0xFFE58C55))
        "dart" -> FileBadge("D", Color(0xFF46C8F2))
        "sh", "bash", "zsh", "fish" -> FileBadge(">_", Color(0xFF7FBF7F))
        "json" -> FileBadge("{}", Color(0xFFCFB94A))
        "yml", "yaml" -> FileBadge("Y", Color(0xFFCFB94A))
        "toml", "ini", "conf" -> FileBadge("CFG", Color(0xFF9AA7BD))
        "md", "markdown" -> FileBadge("M", Color(0xFF7FB6E8))
        "html", "htm" -> FileBadge("H", Color(0xFFE07B54))
        "css", "scss", "less" -> FileBadge("CSS", Color(0xFF6FA9DC))
        "sql" -> FileBadge("SQL", Color(0xFFB08BD8))
        "xml" -> FileBadge("X", Color(0xFF9AA7BD))
        "zip", "tar", "gz", "tgz", "bz2", "xz", "7z", "rar" -> FileBadge("ZIP", Color(0xFFB08BD8))
        "png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "ico" -> FileBadge("IMG", Color(0xFF4FBF9F))
        "pdf" -> FileBadge("PDF", Color(0xFFD05A5A))
        "mp4", "mkv", "mov", "avi", "webm" -> FileBadge("VID", Color(0xFF6FA9DC))
        "mp3", "wav", "flac", "ogg" -> FileBadge("AUD", Color(0xFF9A72E8))
        "log" -> FileBadge("LOG", Color(0xFF9AA7BD))
        "txt" -> FileBadge("TXT", Color(0xFF9AA7BD))
        "lock" -> FileBadge("LK", Color(0xFF9AA7BD))
        "env" -> FileBadge("ENV", Color(0xFFCFB94A))
        else -> FileBadge(if (ext.isEmpty()) "FILE" else ext.uppercase().take(4), Color(0xFF8C93A8))
    }
}

@Composable
internal fun RemoteFileIcon(
    entryName: String,
    directory: Boolean,
    symlink: Boolean,
    modifier: Modifier = Modifier,
    size: Dp = 36.dp,
) {
    val badge = fileBadge(entryName, directory, symlink)
    val color = badge?.color ?: Color(0xFFE5B454)
    Surface(
        shape = RoundedCornerShape(9.dp),
        color = color.copy(alpha = if (MaterialTheme.colorScheme.background.luminance() > 0.5f) 0.16f else 0.22f),
        modifier = modifier.size(size),
    ) {
        Box(contentAlignment = Alignment.Center) {
            when {
                directory -> Icon(
                    Icons.Rounded.Folder,
                    contentDescription = null,
                    tint = color,
                    modifier = Modifier.size(size * 0.52f),
                )

                symlink -> Icon(
                    Icons.Rounded.Link,
                    contentDescription = null,
                    tint = color,
                    modifier = Modifier.size(size * 0.46f),
                )

                else -> Text(
                    text = badge?.label.orEmpty(),
                    color = color,
                    fontSize = if ((badge?.label?.length ?: 0) > 2) 9.sp else 11.sp,
                    fontWeight = FontWeight.Bold,
                )
            }
        }
    }
}

private fun Color.luminance(): Float = 0.299f * red + 0.587f * green + 0.114f * blue

