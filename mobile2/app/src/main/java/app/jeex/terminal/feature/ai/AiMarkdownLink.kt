package app.jeex.terminal.feature.ai

import java.net.URI
import java.nio.file.Paths

internal sealed interface AiMarkdownLink {
    data class BrowserLink(val url: String) : AiMarkdownLink
    data class RemoteFile(val path: String, val directory: Boolean) : AiMarkdownLink
    data class Fragment(val name: String) : AiMarkdownLink
    data object Unsupported : AiMarkdownLink
}

internal fun resolveAiMarkdownLink(destination: String, directory: String): AiMarkdownLink {
    val url = destination.trim()
    if (url.isEmpty() || url.any { it == '\u0000' || it == '\n' || it == '\r' }) return AiMarkdownLink.Unsupported
    if (url.startsWith("#")) return AiMarkdownLink.Fragment(url.drop(1))
    if (url.startsWith("//")) return AiMarkdownLink.BrowserLink("https:$url")
    val uri = runCatching { URI(url) }.getOrNull()
    val scheme = uri?.scheme?.lowercase()
    if (scheme in setOf("http", "https", "mailto", "tel")) return AiMarkdownLink.BrowserLink(url)
    if (scheme != null && scheme !in setOf("file", "jeex-remote")) return AiMarkdownLink.Unsupported
    if (uri?.rawAuthority != null) return AiMarkdownLink.Unsupported
    val remote = (uri?.path ?: url.substringBefore('#').substringBefore('?'))
        .replace(Regex(":\\d+(?::\\d+)?$"), "")
    if (remote.isEmpty()) return AiMarkdownLink.Unsupported
    val path = when {
        remote.startsWith("/") -> remote
        directory.startsWith("/") -> "$directory/$remote"
        else -> return AiMarkdownLink.Unsupported
    }
    val normalized = runCatching { Paths.get(path).normalize().toString() }.getOrNull()
        ?: return AiMarkdownLink.Unsupported
    return AiMarkdownLink.RemoteFile(normalized, remote.endsWith('/'))
}
