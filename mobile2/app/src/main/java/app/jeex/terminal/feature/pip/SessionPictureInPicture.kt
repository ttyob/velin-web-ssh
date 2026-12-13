package app.jeex.terminal.feature.pip

import android.app.Activity
import android.app.PictureInPictureParams
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.util.Rational
import android.view.inputmethod.InputMethodManager
import android.widget.Toast
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf

private const val PREFS = "jeex_terminal"
private const val AUTO_PIP = "autoSessionPictureInPicture"

fun autoPictureInPicture(context: Context): Boolean =
    context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getBoolean(AUTO_PIP, false)

fun saveAutoPictureInPicture(context: Context, enabled: Boolean) {
    context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putBoolean(AUTO_PIP, enabled).apply()
}

class SessionPictureInPicture(private val activity: Activity) {
    val supported = activity.packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE)
    var active by mutableStateOf(false)
        private set
    var lastError by mutableStateOf<String?>(null)
        private set
    private val targets = mutableSetOf<Any>()
    private var unlocked = false
    private val preferences = activity.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    private val preferenceListener = android.content.SharedPreferences.OnSharedPreferenceChangeListener { _, key ->
        if (key == AUTO_PIP) updateParams()
    }

    init { preferences.registerOnSharedPreferenceChangeListener(preferenceListener) }

    fun dispose() { preferences.unregisterOnSharedPreferenceChangeListener(preferenceListener) }

    fun target(token: Any, enabled: Boolean) {
        if (enabled) targets.add(token) else targets.remove(token)
        updateParams()
    }

    fun setUnlocked(value: Boolean) {
        if (unlocked != value) { unlocked = value; updateParams() }
    }

    private fun params(): PictureInPictureParams = PictureInPictureParams.Builder()
        .setAspectRatio(Rational(16, 9))
        .apply {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                setAutoEnterEnabled(targets.isNotEmpty() && unlocked && autoPictureInPicture(activity))
            }
        }.build()

    private fun updateParams() {
        if (supported) runCatching { activity.setPictureInPictureParams(params()) }
    }

    fun enter(automatic: Boolean = false): Boolean {
        if (!supported || active || targets.isEmpty() || !unlocked) return false
        if (automatic && !autoPictureInPicture(activity)) return false
        activity.currentFocus?.let { view ->
            (activity.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager)
                .hideSoftInputFromWindow(view.windowToken, 0)
            view.clearFocus()
        }
        val entered = runCatching { activity.enterPictureInPictureMode(params()) }.getOrDefault(false)
        if (entered) {
            lastError = null
        } else {
            lastError = "无法进入小窗，请检查系统画中画权限"
            if (!automatic) Toast.makeText(activity, lastError, Toast.LENGTH_SHORT).show()
        }
        return entered
    }

    fun onModeChanged(value: Boolean) {
        active = value
        if (value) lastError = null
    }
}

val LocalSessionPictureInPicture = staticCompositionLocalOf<SessionPictureInPicture?> { null }

@Composable
fun PictureInPictureTarget(enabled: Boolean = true) {
    val controller = LocalSessionPictureInPicture.current
    DisposableEffect(controller, enabled) {
        val token = Any()
        controller?.target(token, enabled)
        onDispose { controller?.target(token, false) }
    }
}

/** Keep drafts, attachment selections and transcript layout mounted while showing the preview. */
@Composable
fun Modifier.hideInPictureInPicture(hidden: Boolean): Modifier {
    val saved = remember { arrayOfNulls<Constraints>(1) }
    return layout { measurable, constraints ->
        if (!hidden) saved[0] = constraints
        val placeable = measurable.measure(if (hidden) saved[0] ?: constraints else constraints)
        if (hidden) layout(0, 0) {} else layout(placeable.width, placeable.height) { placeable.place(0, 0) }
    }
}
