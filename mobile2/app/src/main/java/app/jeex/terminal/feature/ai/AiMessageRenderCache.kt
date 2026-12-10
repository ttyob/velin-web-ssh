package app.jeex.terminal.feature.ai

import android.text.Spanned
import app.jeex.terminal.core.model.AiMessage
import io.noties.markwon.Markwon

/** Owned by one conversation/Markwon configuration, never shared across accounts. */
internal class AiMessageRenderCache(private val markwon: Markwon, private val backgroundMarkwon: Markwon) {
    private data class Key(val id: String, val role: String, val content: String)
    private sealed interface Prepared {
        data class User(val text: Spanned) : Prepared
        data class Assistant(val blocks: List<AiMarkdownBlock>) : Prepared
    }
    private val entries = LinkedHashMap<Key, Prepared>(32, .75f, true)
    private var characters = 0
    private val prepareLock = Any()

    fun prepare(message: AiMessage) {
        // HtmlPlugin keeps a mutable parser. Background jobs use their own
        // renderer serially, while a visible cache miss uses the UI renderer.
        // The UI never acquires this lock or waits for a background parse.
        synchronized(prepareLock) {
            if (message.role.equals("user", ignoreCase = true)) user(message.id, message.content, backgroundMarkwon)
            else blocks(message.id, message.content, backgroundMarkwon)
        }
    }

    fun user(id: String, content: String): Spanned = user(id, content, markwon)

    private fun user(id: String, content: String, renderer: Markwon): Spanned =
        (get(Key(id, "user", content)) { Prepared.User(renderer.toMarkdown(content)) } as Prepared.User).text

    fun blocks(id: String, content: String): List<AiMarkdownBlock> = blocks(id, content, markwon)

    private fun blocks(id: String, content: String, renderer: Markwon): List<AiMarkdownBlock> =
        (get(Key(id, "assistant", content)) {
            Prepared.Assistant(aiMarkdownBlocks(renderer.parse(content)).map { block ->
                if (block is AiMarkdownBlock.Content) block.copy(rendered = renderer.render(block.node)) else block
            })
        } as Prepared.Assistant).blocks

    private fun get(key: Key, create: () -> Prepared): Prepared {
        synchronized(entries) { entries[key]?.let { return it } }
        // Parsing/rendering can run on Dispatchers.Default. Do not hold the
        // cache lock while doing it: a visible cached row must never wait.
        val prepared = create()
        synchronized(entries) {
            entries[key]?.let { return it }
            entries[key] = prepared
            characters += key.content.length
            while (entries.size > 192 || characters > 2_000_000) {
                val oldest = entries.entries.iterator()
                val removed = oldest.next()
                characters -= removed.key.content.length
                oldest.remove()
            }
        }
        return prepared
    }
}
