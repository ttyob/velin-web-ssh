package app.jeex.terminal.core.net

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.platform.LocalContext

/**
 * Invokes [onNetworkRestored] whenever the default network recovers after a
 * disconnect or switches transports (for example Wi-Fi <-> cellular). The
 * initial registration callback is ignored so opening a screen does not double
 * trigger a connection.
 */
@Composable
fun ObserveNetworkRecovery(
    enabled: Boolean = true,
    onNetworkRestored: () -> Unit,
) {
    val context = LocalContext.current
    val callbackState by rememberUpdatedState(onNetworkRestored)

    DisposableEffect(context, enabled) {
        if (!enabled) return@DisposableEffect onDispose {}
        val manager = context.applicationContext
            .getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            ?: return@DisposableEffect onDispose {}

        var initialized = false
        var activeNetwork: Network? = null
        val networkCallback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                val previous = activeNetwork
                activeNetwork = network
                if (!initialized) {
                    initialized = true
                    return
                }
                if (previous != network) {
                    callbackState()
                }
            }

            override fun onLost(network: Network) {
                if (activeNetwork == network) {
                    activeNetwork = null
                }
            }
        }

        val registered = runCatching {
            manager.registerDefaultNetworkCallback(networkCallback)
            true
        }.getOrDefault(false)

        onDispose {
            if (registered) {
                runCatching { manager.unregisterNetworkCallback(networkCallback) }
            }
        }
    }
}
