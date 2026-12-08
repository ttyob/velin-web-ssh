package app.jeex.terminal.ui.theme

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.io.FileOutputStream

private const val PREFS = "jeex_terminal"
private const val KEY_BG_ENABLED = "appBgEnabled"
private const val KEY_BG_SCRIM = "appBgScrim"
private const val KEY_BG_VERSION = "appBgVersion"
private const val BG_FILENAME = "app_background.jpg"
private const val MAX_DIMENSION = 1600

const val DEFAULT_BG_SCRIM = 0.72f
const val MIN_BG_SCRIM = 0.30f
const val MAX_BG_SCRIM = 0.92f

data class AppBackgroundState(
    val path: String? = null,
    val scrimAlpha: Float = DEFAULT_BG_SCRIM,
    val version: Long = 0L,
) {
    val hasImage: Boolean get() = !path.isNullOrBlank()
}

val LocalAppBackground = compositionLocalOf { AppBackgroundState() }

private fun backgroundFile(context: Context): File = File(context.filesDir, BG_FILENAME)

fun loadAppBackground(context: Context): AppBackgroundState {
    val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    val enabled = prefs.getBoolean(KEY_BG_ENABLED, false)
    val scrim = prefs.getFloat(KEY_BG_SCRIM, DEFAULT_BG_SCRIM).coerceIn(MIN_BG_SCRIM, MAX_BG_SCRIM)
    val version = prefs.getLong(KEY_BG_VERSION, 0L)
    val file = backgroundFile(context)
    return if (enabled && file.exists() && file.length() > 0L) {
        AppBackgroundState(path = file.absolutePath, scrimAlpha = scrim, version = version)
    } else {
        AppBackgroundState(path = null, scrimAlpha = scrim, version = version)
    }
}

fun saveAppBackgroundScrim(context: Context, scrimAlpha: Float) {
    context
        .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        .edit()
        .putFloat(KEY_BG_SCRIM, scrimAlpha.coerceIn(MIN_BG_SCRIM, MAX_BG_SCRIM))
        .apply()
}

suspend fun importAppBackground(context: Context, uri: Uri, currentScrim: Float): Result<AppBackgroundState> =
    withContext(Dispatchers.IO) {
        runCatching {
            val resolver = context.contentResolver
            val srcTmp = File(context.cacheDir, "app_bg_import.tmp")
            try {
                val input = resolver.openInputStream(uri) ?: error("无法读取所选图片")
                input.use { stream ->
                    FileOutputStream(srcTmp).use { out ->
                        stream.copyTo(out)
                    }
                }
                if (!srcTmp.exists() || srcTmp.length() == 0L) {
                    error("所选图片内容为空")
                }

                val scaled = decodeScaledBitmap(srcTmp, MAX_DIMENSION)
                try {
                    val target = backgroundFile(context)
                    val outTmp = File(context.filesDir, "$BG_FILENAME.tmp")
                    FileOutputStream(outTmp).use { out ->
                        if (!scaled.compress(Bitmap.CompressFormat.JPEG, 88, out)) {
                            error("保存背景图失败")
                        }
                    }
                    if (target.exists()) target.delete()
                    if (!outTmp.renameTo(target)) {
                        outTmp.copyTo(target, overwrite = true)
                        outTmp.delete()
                    }

                    val version = System.currentTimeMillis()
                    val scrim = currentScrim.coerceIn(MIN_BG_SCRIM, MAX_BG_SCRIM)
                    context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
                        .putBoolean(KEY_BG_ENABLED, true)
                        .putFloat(KEY_BG_SCRIM, scrim)
                        .putLong(KEY_BG_VERSION, version)
                        .apply()

                    AppBackgroundState(path = target.absolutePath, scrimAlpha = scrim, version = version)
                } finally {
                    scaled.recycle()
                }
            } finally {
                runCatching { srcTmp.delete() }
            }
        }
    }

private fun decodeScaledBitmap(file: File, maxDim: Int): Bitmap {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
        val source = ImageDecoder.createSource(file)
        return ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            val w = info.size.width
            val h = info.size.height
            if (w > maxDim || h > maxDim) {
                val ratio = maxDim.toFloat() / maxOf(w, h).toFloat()
                decoder.setTargetSize(
                    (w * ratio).toInt().coerceAtLeast(1),
                    (h * ratio).toInt().coerceAtLeast(1),
                )
            }
        }
    }

    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeFile(file.absolutePath, bounds)
    if (bounds.outWidth <= 0 || bounds.outHeight <= 0) {
        error("不支持的图片格式")
    }
    var sampleSize = 1
    while (
        bounds.outWidth / sampleSize > maxDim * 2 ||
        bounds.outHeight / sampleSize > maxDim * 2
    ) {
        sampleSize *= 2
    }
    val decodeOpts = BitmapFactory.Options().apply { inSampleSize = sampleSize }
    val decoded = BitmapFactory.decodeFile(file.absolutePath, decodeOpts)
        ?: error("解码图片失败")
    val scaled = scaleDownIfNeeded(decoded, maxDim)
    if (scaled !== decoded) decoded.recycle()
    return scaled
}

suspend fun clearAppBackground(context: Context, currentScrim: Float): AppBackgroundState =
    withContext(Dispatchers.IO) {
        runCatching { backgroundFile(context).delete() }
        val version = System.currentTimeMillis()
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            .putBoolean(KEY_BG_ENABLED, false)
            .putLong(KEY_BG_VERSION, version)
            .apply()
        AppBackgroundState(
            path = null,
            scrimAlpha = currentScrim.coerceIn(MIN_BG_SCRIM, MAX_BG_SCRIM),
            version = version,
        )
    }

private fun scaleDownIfNeeded(bitmap: Bitmap, maxDim: Int): Bitmap {
    val w = bitmap.width
    val h = bitmap.height
    if (w <= maxDim && h <= maxDim) return bitmap
    val ratio = maxDim.toFloat() / maxOf(w, h).toFloat()
    val nw = (w * ratio).toInt().coerceAtLeast(1)
    val nh = (h * ratio).toInt().coerceAtLeast(1)
    return Bitmap.createScaledBitmap(bitmap, nw, nh, true)
}

@Composable
fun rememberBackgroundImageBitmap(state: AppBackgroundState): ImageBitmap? {
    var bitmap by remember(state.path, state.version) { mutableStateOf<ImageBitmap?>(null) }
    LaunchedEffect(state.path, state.version) {
        val path = state.path
        if (path.isNullOrBlank()) {
            bitmap = null
        } else {
            bitmap = withContext(Dispatchers.IO) {
                runCatching { BitmapFactory.decodeFile(path)?.asImageBitmap() }.getOrNull()
            }
        }
    }
    return bitmap
}

@Composable
fun AppBackgroundLayer(
    state: AppBackgroundState,
    modifier: Modifier = Modifier,
) {
    val image = rememberBackgroundImageBitmap(state)
    Box(modifier = modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        if (image != null) {
            Image(
                bitmap = image,
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(MaterialTheme.colorScheme.background.copy(alpha = state.scrimAlpha)),
            )
        }
    }
}
