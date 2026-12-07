package app.jeex.terminal.ui.theme

import android.content.Context

/** User-facing appearance choice; the terminal page stays dark regardless. */
enum class ThemeMode(val label: String) {
    System("跟随系统"),
    Light("浅色"),
    Dark("深色"),
}

private const val PREFS = "jeex_terminal"
private const val KEY = "themeMode"

fun loadThemeMode(context: Context): ThemeMode {
    val raw = context
        .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        .getString(KEY, "system")
    return ThemeMode.entries.firstOrNull { it.name.equals(raw, ignoreCase = true) }
        ?: ThemeMode.System
}

fun saveThemeMode(context: Context, mode: ThemeMode) {
    context
        .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        .edit()
        .putString(KEY, mode.name.lowercase())
        .apply()
}
