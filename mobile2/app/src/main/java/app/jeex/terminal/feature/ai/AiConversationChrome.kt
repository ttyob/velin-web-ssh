package app.jeex.terminal.feature.ai

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.layout.layout
import androidx.compose.ui.unit.Dp
import kotlin.math.abs

/** Only consumed touch scrolling contributes; transcript/layout updates do not. */
internal class AiChromeScrollIntent(private val thresholdPx: Float) {
    private var direction = 0
    private var distance = 0f
    private var requested: Boolean? = null
    var userScrollActive: Boolean = false
        private set

    fun beginUserScroll() {
        if (!userScrollActive) reset()
        userScrollActive = true
    }

    fun scroll(consumedY: Float): Boolean? {
        if (consumedY == 0f) return requested
        val nextDirection = if (consumedY > 0f) 1 else -1
        if (nextDirection != direction) {
            distance = 0f
            requested = null
        }
        direction = nextDirection
        distance += abs(consumedY)
        if (distance >= thresholdPx) requested = direction > 0
        return requested
    }

    fun reset() {
        direction = 0
        distance = 0f
        requested = null
        userScrollActive = false
    }
}

internal data class AiChromeViewportLayout(val height: Int, val offsetY: Int)

internal fun aiChromeViewportLayout(viewportHeight: Int, chromeHeight: Int): AiChromeViewportLayout {
    val extra = chromeHeight.coerceAtLeast(0)
    return AiChromeViewportLayout(viewportHeight + extra, -extra)
}

/** Measure the list against the fully revealed viewport, and clip the portion
 * covered by expanded chrome. As Scaffold's top padding animates, list height
 * and its screen-space origin stay constant, without issuing scroll requests.
 * Keep a fixed expanded-chrome spacer in the list's top content padding so its
 * earliest message is also reachable with the toolbar expanded. */
internal fun Modifier.aiChromeViewport(topPadding: PaddingValues, fixedTopInset: Dp): Modifier =
    clipToBounds().layout { measurable, constraints ->
        val chromeHeight = (topPadding.calculateTopPadding() - fixedTopInset).roundToPx().coerceAtLeast(0)
        if (!constraints.hasBoundedHeight) {
            val placeable = measurable.measure(constraints)
            layout(placeable.width, placeable.height) { placeable.placeRelative(0, 0) }
        } else {
            val viewport = aiChromeViewportLayout(constraints.maxHeight, chromeHeight)
            val placeable = measurable.measure(constraints.copy(
                minHeight = constraints.minHeight + chromeHeight,
                maxHeight = viewport.height,
            ))
            layout(placeable.width, placeable.height - chromeHeight) {
                placeable.placeRelative(0, viewport.offsetY)
            }
        }
    }
