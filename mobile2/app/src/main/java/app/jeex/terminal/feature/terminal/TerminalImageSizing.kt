package app.jeex.terminal.feature.terminal

/** Decode large photos near their upload size instead of allocating the full camera image. */
internal fun imageDecodeSampleSize(width: Int, height: Int, maxSide: Int): Int {
    require(width > 0 && height > 0 && maxSide > 0)
    val longest = maxOf(width, height)
    var sample = 1
    while (longest / sample / 2 >= maxSide) sample *= 2
    return sample
}
