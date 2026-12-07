package app.jeex.terminal.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

// Neutral graphite surfaces with a soft blue accent. Earlier builds used a
// green-tinted palette that read as murky on OLED panels.
private val LightScheme = lightColorScheme(
    primary = Color(0xFF2F5FD0),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFDCE6FF),
    onPrimaryContainer = Color(0xFF001944),
    secondary = Color(0xFF4A5568),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFE1E6F0),
    onSecondaryContainer = Color(0xFF111927),
    tertiary = Color(0xFF7A4FBF),
    onTertiary = Color(0xFFFFFFFF),
    tertiaryContainer = Color(0xFFEEDCFF),
    onTertiaryContainer = Color(0xFF240C46),
    error = Color(0xFFB3261E),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFF9DEDC),
    onErrorContainer = Color(0xFF410E0B),
    background = Color(0xFFF7F8FB),
    onBackground = Color(0xFF191C22),
    surface = Color(0xFFF7F8FB),
    onSurface = Color(0xFF191C22),
    surfaceVariant = Color(0xFFE2E6EF),
    onSurfaceVariant = Color(0xFF464D5C),
    outline = Color(0xFF767E8D),
    outlineVariant = Color(0xFFCDD3DF),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFF1F3F8),
    surfaceContainer = Color(0xFFEAEDF4),
    surfaceContainerHigh = Color(0xFFE2E6EF),
    surfaceContainerHighest = Color(0xFFDCE1EB),
)

private val DarkScheme = darkColorScheme(
    primary = Color(0xFF6EA8FE),
    onPrimary = Color(0xFF07142E),
    primaryContainer = Color(0xFF1E3A6B),
    onPrimaryContainer = Color(0xFFD9E6FF),
    secondary = Color(0xFFA9B6CC),
    onSecondary = Color(0xFF101828),
    secondaryContainer = Color(0xFF2A3444),
    onSecondaryContainer = Color(0xFFDCE4F2),
    tertiary = Color(0xFFC6A7F0),
    onTertiary = Color(0xFF241436),
    tertiaryContainer = Color(0xFF3D2A5C),
    onTertiaryContainer = Color(0xFFEBDCFF),
    error = Color(0xFFFF8A80),
    onError = Color(0xFF3A0906),
    errorContainer = Color(0xFF5C1A16),
    onErrorContainer = Color(0xFFFFDAD5),
    background = Color(0xFF0D0F14),
    onBackground = Color(0xFFE4E7EE),
    surface = Color(0xFF0D0F14),
    onSurface = Color(0xFFE4E7EE),
    surfaceVariant = Color(0xFF2A2F3A),
    onSurfaceVariant = Color(0xFFA7AEBD),
    outline = Color(0xFF7C8494),
    outlineVariant = Color(0xFF2E3440),
    surfaceContainerLowest = Color(0xFF08090C),
    surfaceContainerLow = Color(0xFF12151B),
    surfaceContainer = Color(0xFF171A21),
    surfaceContainerHigh = Color(0xFF1D212A),
    surfaceContainerHighest = Color(0xFF242935),
)

@Composable
fun JeexTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit,
) {
    MaterialTheme(
        colorScheme = if (darkTheme) DarkScheme else LightScheme,
        content = content,
    )
}
