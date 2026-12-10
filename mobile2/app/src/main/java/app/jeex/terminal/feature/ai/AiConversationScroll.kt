package app.jeex.terminal.feature.ai

internal fun aiTranscriptNearBottom(
    totalItems: Int,
    lastVisibleIndex: Int?,
    lastVisibleEnd: Int?,
    viewportEnd: Int,
    bottomPadding: Int,
    tolerance: Int,
): Boolean {
    if (totalItems == 0) return true
    if (lastVisibleIndex != totalItems - 1 || lastVisibleEnd == null) return false
    return lastVisibleEnd.toLong() + bottomPadding <= viewportEnd.toLong() + tolerance
}

internal fun shouldFollowAiTranscript(
    initialized: Boolean,
    following: Boolean,
    scrolling: Boolean,
    forced: Boolean,
): Boolean = !scrolling && (!initialized || following || forced)
