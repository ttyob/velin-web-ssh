package app.jeex.terminal.feature.ai

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.SmartToy
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import app.jeex.terminal.R

private fun normalizedAiCli(cli: String): String =
    cli.trim().lowercase().removeSuffix(".exe").substringAfterLast('/')

private fun aiBrandDrawable(cli: String): Int? = when (normalizedAiCli(cli)) {
    "codex", "openai", "codex-cli" -> R.drawable.ic_ai_brand_openai
    "claude", "anthropic", "claude-code" -> R.drawable.ic_ai_brand_claude
    "agy", "antigravity" -> R.drawable.ic_ai_brand_antigravity
    "gemini", "gemini-cli" -> R.drawable.ic_ai_brand_gemini
    "opencode" -> R.drawable.ic_ai_brand_opencode
    "aider", "aider-chat" -> R.drawable.ic_ai_brand_aider
    "goose" -> R.drawable.ic_ai_brand_goose
    "cursor", "cursor-agent" -> R.drawable.ic_ai_brand_cursor
    else -> null
}

/** Vendor colour used when a monochrome logo has no colour of its own. */
@Composable
internal fun aiBrandColor(cli: String): Color = when (normalizedAiCli(cli)) {
    "claude", "anthropic", "claude-code" -> Color(0xFFD97757)
    "agy", "antigravity" -> Color(0xFF4C8DF6)
    "gemini", "gemini-cli" -> Color(0xFF4285F4)
    "opencode" -> MaterialTheme.colorScheme.onSurface
    "goose" -> Color(0xFF7566E8)
    else -> MaterialTheme.colorScheme.onSurface
}

/**
 * Vendor mark for each supported AI CLI. OpenAI, Claude, Antigravity, Gemini,
 * OpenCode, Goose and Cursor stay as vectors; Aider ships its original square
 * green mark because that identity is part of the logo.
 */
@Composable
internal fun AiBrandIcon(
    cli: String,
    modifier: Modifier = Modifier,
    size: Dp = 18.dp,
    color: Color? = null,
    contentDescription: String? = null,
) {
    val drawable = aiBrandDrawable(cli)
    if (drawable == null) {
        Icon(
            imageVector = Icons.Rounded.SmartToy,
            contentDescription = contentDescription,
            modifier = modifier.size(size),
            tint = color ?: MaterialTheme.colorScheme.onSurfaceVariant,
        )
        return
    }
    if (normalizedAiCli(cli) in setOf("aider", "aider-chat")) {
        Image(
            painter = painterResource(drawable),
            contentDescription = contentDescription,
            modifier = modifier.size(size),
        )
    } else {
        Icon(
            painter = painterResource(drawable),
            contentDescription = contentDescription,
            modifier = modifier.size(size),
            tint = color ?: aiBrandColor(cli),
        )
    }
}

@Composable
internal fun aiBrandContainer(cli: String): Color = when (normalizedAiCli(cli)) {
    "codex", "openai", "codex-cli" -> MaterialTheme.colorScheme.primaryContainer
    "claude", "anthropic", "claude-code" -> MaterialTheme.colorScheme.tertiaryContainer
    "agy", "antigravity", "gemini", "gemini-cli" -> MaterialTheme.colorScheme.secondaryContainer
    "aider", "aider-chat" -> MaterialTheme.colorScheme.primaryContainer
    "goose" -> MaterialTheme.colorScheme.tertiaryContainer
    else -> MaterialTheme.colorScheme.surfaceVariant
}
