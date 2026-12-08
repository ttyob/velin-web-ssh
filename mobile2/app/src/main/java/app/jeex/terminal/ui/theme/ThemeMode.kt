package app.jeex.terminal.ui.theme

import android.content.Context

/** User-facing appearance choice; the terminal page stays dark regardless. */
enum class ThemeMode(val label: String) {
    System("跟随系统"),
    Light("浅色"),
    Dark("深色"),
}

enum class ThemePalette(val label: String, val subtitle: String) {
    Graphite("石墨蓝", "经典中性"),
    Sakura("樱花萌粉", "动漫粉嫩"),
    TokyoNight("东京夜", "赛博霓虹"),
    Emerald("极客翠绿", "黑客矩阵"),
    Amber("复古琥珀", "暖阳咖啡"),
    Nord("北欧冰川", "冷冽极光"),
}

private const val PREFS = "jeex_terminal"
private const val KEY_MODE = "themeMode"
private const val KEY_PALETTE = "themePalette"

fun loadThemeMode(context: Context): ThemeMode {
    val raw = context
        .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        .getString(KEY_MODE, "system")
    return ThemeMode.entries.firstOrNull { it.name.equals(raw, ignoreCase = true) }
        ?: ThemeMode.System
}

fun saveThemeMode(context: Context, mode: ThemeMode) {
    context
        .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        .edit()
        .putString(KEY_MODE, mode.name.lowercase())
        .apply()
}

fun loadThemePalette(context: Context): ThemePalette {
    val raw = context
        .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        .getString(KEY_PALETTE, "graphite")
    return ThemePalette.entries.firstOrNull { it.name.equals(raw, ignoreCase = true) }
        ?: ThemePalette.Graphite
}

fun saveThemePalette(context: Context, palette: ThemePalette) {
    context
        .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        .edit()
        .putString(KEY_PALETTE, palette.name.lowercase())
        .apply()
}
