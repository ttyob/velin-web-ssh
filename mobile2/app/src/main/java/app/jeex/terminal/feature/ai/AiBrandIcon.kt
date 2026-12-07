package app.jeex.terminal.feature.ai

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlin.math.cos
import kotlin.math.sin

/** Brand colour used for each supported CLI. */
internal fun aiBrandColor(cli: String): Color = when (cli.lowercase()) {
    "codex" -> Color(0xFF0F9D78)
    "claude" -> Color(0xFFD97757)
    "agy", "antigravity" -> Color(0xFF4C8DF6)
    else -> Color(0xFF6C7392)
}

/**
 * Vendor marks for the CLIs, drawn as vectors so no trademark bitmap ships
 * with the APK: Codex gets the interlocking knot, Claude the twelve-ray
 * starburst and Antigravity the four-point sparkle.
 */
@Composable
internal fun AiBrandIcon(
    cli: String,
    modifier: Modifier = Modifier,
    size: Dp = 18.dp,
    color: Color = aiBrandColor(cli),
) {
    Canvas(modifier.size(size)) {
        val w = this.size.width
        val h = this.size.height
        val stroke = w * 0.085f
        when (cli.lowercase()) {
            "codex" -> {
                repeat(6) { index ->
                    rotate(index * 60f) {
                        drawOval(
                            color = color,
                            topLeft = Offset(w * 0.31f, h * 0.07f),
                            size = Size(w * 0.38f, h * 0.60f),
                            style = Stroke(width = stroke, cap = StrokeCap.Round),
                        )
                    }
                }
            }

            "claude" -> {
                repeat(12) { index ->
                    val angle = Math.toRadians((index * 30).toDouble())
                    val inner = if (index % 2 == 0) 0.16f else 0.20f
                    val outer = if (index % 2 == 0) 0.47f else 0.36f
                    drawLine(
                        color = color,
                        start = Offset(
                            w / 2f + (cos(angle).toFloat() * w * inner),
                            h / 2f + (sin(angle).toFloat() * h * inner),
                        ),
                        end = Offset(
                            w / 2f + (cos(angle).toFloat() * w * outer),
                            h / 2f + (sin(angle).toFloat() * h * outer),
                        ),
                        strokeWidth = stroke,
                        cap = StrokeCap.Round,
                    )
                }
            }

            "agy", "antigravity" -> {
                val cx = w / 2f
                val cy = h / 2f
                val path = Path().apply {
                    moveTo(cx, h * 0.02f)
                    quadraticBezierTo(cx + w * 0.07f, cy - h * 0.10f, w * 0.98f, cy)
                    quadraticBezierTo(cx + w * 0.07f, cy + h * 0.10f, cx, h * 0.98f)
                    quadraticBezierTo(cx - w * 0.07f, cy + h * 0.10f, w * 0.02f, cy)
                    quadraticBezierTo(cx - w * 0.07f, cy - h * 0.10f, cx, h * 0.02f)
                    close()
                }
                drawPath(path, color)
            }

            else -> {
                repeat(8) { index ->
                    val angle = Math.toRadians((index * 45).toDouble())
                    drawLine(
                        color = color,
                        start = Offset(x = w * 0.5f, y = h * 0.5f),
                        end = Offset(
                            w / 2f + (cos(angle).toFloat() * w * 0.32f),
                            h / 2f + (sin(angle).toFloat() * h * 0.32f),
                        ),
                        strokeWidth = stroke,
                        cap = StrokeCap.Round,
                    )
                }
            }
        }
    }
}

@Composable
internal fun aiBrandContainer(cli: String): Color = when (cli.lowercase()) {
    "codex" -> MaterialTheme.colorScheme.primaryContainer
    "claude" -> MaterialTheme.colorScheme.tertiaryContainer
    "agy", "antigravity" -> MaterialTheme.colorScheme.secondaryContainer
    else -> MaterialTheme.colorScheme.surfaceVariant
}

